package telemetry_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// newExported builds the providers with an in-memory exporter behind the real
// filteringExporter, so every assertion reads spans as they are exported.
func newExported(t *testing.T) (*telemetry.Telemetry, *tracetest.InMemoryExporter) {
	t.Helper()
	exp := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), load(t, nil), telemetry.WithSpanExporter(exp))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	return tel, exp
}

// TestSpikeFilterBypass is the TICK-94 case: client and IdP values written
// into a span by each route a library uses (attributes, RecordError, the
// status, an event, a link) never reach the exported span, while the platform
// ids and exception.type survive.
func TestSpikeFilterBypass(t *testing.T) {
	t.Parallel()
	tel, exp := newExported(t)

	_, span := tel.TracerProvider.Tracer("spike").Start(t.Context(), "op",
		trace.WithLinks(trace.Link{
			SpanContext: span0(),
			Attributes:  []attribute.KeyValue{attribute.String("url.full", "https://kc/users?email=bob@x")},
		}),
	)
	span.SetAttributes(
		attribute.String("url.full", "https://api.test/users?email=alice@tenant-a.test"),
		attribute.String("temporalWorkflowID", "t:tenant-a:ticket-1"),
	)
	// What otelpgx records for a PostgreSQL 22P02 error.
	span.RecordError(fmt.Errorf("invalid input syntax for type uuid: %q", "alice@tenant-a.test"))
	span.SetStatus(codes.Error, "lookup failed for alice@tenant-a.test")
	span.AddEvent("idp call", trace.WithAttributes(attribute.String("url.full", "https://kc/users?email=bob@x")))
	span.End()

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("exported %d spans, want 1", len(spans))
	}
	s := spans[0]
	for _, l := range leaks(s, "alice@", "bob@") {
		t.Errorf("exported span leaks %s", l)
	}
	if got := attrMap(s.Attributes)["temporalWorkflowID"]; got != "t:tenant-a:ticket-1" {
		t.Errorf("temporalWorkflowID = %q, want it kept", got)
	}
	var exceptionType string
	for _, ev := range s.Events {
		if ev.Name == "exception" {
			exceptionType = attrMap(ev.Attributes)["exception.type"]
		}
	}
	if exceptionType == "" {
		t.Error("the exception event lost exception.type")
	}

	// The same 22P02 as otelpgx itself records it on a failed query: the
	// exception event, the status description from err.Error() and
	// pgx.sql_state, on a span named by otelpgx.
	t.Run("otelpgx 22P02", func(t *testing.T) {
		t.Parallel()
		tel, exp := newExported(t)
		tracer := otelpgx.NewTracer(
			otelpgx.WithTracerProvider(tel.TracerProvider),
			otelpgx.WithMeterProvider(tel.MeterProvider),
			otelpgx.WithFullSQLInSpanName(), // the worst case: the statement as the name
		)
		// otelpgx traces only inside a recording span.
		ctx, parent := tel.TracerProvider.Tracer("spike").Start(t.Context(), "parent")
		sql := "SELECT id FROM users WHERE id = 'alice@tenant-a.test'::uuid"
		ctx = tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: sql, Args: []any{"alice@tenant-a.test"}})
		tracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: &pgconn.PgError{
			Severity: "ERROR",
			Code:     "22P02",
			Message:  `invalid input syntax for type uuid: "alice@tenant-a.test"`,
		}})
		parent.End()

		var db *tracetest.SpanStub
		for _, s := range exp.GetSpans() {
			for _, l := range leaks(s, "alice@") {
				t.Errorf("span %q leaks %s", s.Name, l)
			}
			if s.InstrumentationScope.Name == "github.com/exaring/otelpgx" {
				db = &s
			}
		}
		if db == nil {
			t.Fatal("otelpgx exported no span")
		}
		if db.Name != "_OTHER" {
			t.Errorf("otelpgx span name = %q, want _OTHER", db.Name)
		}
		if db.Status.Code != codes.Error {
			t.Errorf("status code = %v, want Error", db.Status.Code)
		}
		var exceptionType string
		for _, ev := range db.Events {
			if ev.Name == "exception" {
				exceptionType = attrMap(ev.Attributes)["exception.type"]
			}
		}
		if exceptionType != "*pgconn.PgError" {
			t.Errorf("exception.type = %q, want *pgconn.PgError", exceptionType)
		}
	})
}

// TestGenAIAttributes: a model call's token counts are exported, and its model
// name only in the shape of a model name (TICK-1349).
// Message content under the same convention never is.
func TestGenAIAttributes(t *testing.T) {
	t.Parallel()
	const key = attribute.Key("gen_ai.request.model")
	for _, tc := range []struct {
		name  string
		model attribute.KeyValue
		want  string
	}{
		{"tag", key.String("llama3:8b"), "llama3:8b"},
		{"path", key.String("meta-llama/Llama-3.1_8B@v1"), "meta-llama/Llama-3.1_8B@v1"},
		{"128 characters", key.String(strings.Repeat("m", 128)), strings.Repeat("m", 128)},
		{"129 characters", key.String(strings.Repeat("m", 129)), "_OTHER"},
		{"empty", key.String(""), "_OTHER"},
		{"free text", key.String("ask alice about it"), "_OTHER"},
		{"trailing newline", key.String("llama3\n"), "_OTHER"},
		{"not a string", key.Int(7), "_OTHER"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tel, exp := newExported(t)
			_, span := tel.TracerProvider.Tracer("ai").Start(t.Context(), "ai.model.chat")
			span.SetAttributes(tc.model,
				attribute.Int64("gen_ai.usage.input_tokens", 12), attribute.Int64("gen_ai.usage.output_tokens", 3),
				attribute.String("gen_ai.input.messages", "alice@tenant-a.test"), attribute.String("gen_ai.output.messages", "alice@tenant-a.test"))
			span.End()
			want := []attribute.KeyValue{key.String(tc.want),
				attribute.Int64("gen_ai.usage.input_tokens", 12), attribute.Int64("gen_ai.usage.output_tokens", 3)}
			if got := exp.GetSpans()[0].Attributes; !slices.Equal(got, want) {
				t.Errorf("exported %v, want %v", got, want)
			}
		})
	}
}

// The model config of an agent's turn is named by its id and version
// (TICK-1354); the id is exported only if it has the shape of one.
func TestModelConfigAttributes(t *testing.T) {
	t.Parallel()
	const id, version = attribute.Key("nava.ai_model_config_id"), attribute.Key("nava.ai_model_config_version")
	const uuid = "0190d3c4-1111-7000-8000-000000000001"
	for _, tc := range []struct {
		model attribute.KeyValue
		want  string
	}{
		{id.String(uuid), uuid},
		{id.String("gpt-alice@tenant-a.test"), "_OTHER"},
		{id.StringSlice([]string{uuid}), "_OTHER"},
	} {
		tel, exp := newExported(t)
		_, span := tel.TracerProvider.Tracer("ai").Start(t.Context(), "op")
		span.SetAttributes(tc.model, version.Int(3))
		span.End()
		if got, want := exp.GetSpans()[0].Attributes, []attribute.KeyValue{id.String(tc.want), version.Int64(3)}; !slices.Equal(got, want) {
			t.Errorf("exported %v, want %v", got, want)
		}
	}
}

// A token key is exported only as an integer, so no library can put text under
// a key the allow-list lets through.
func TestGenAITokenKeysOnlyAsIntegers(t *testing.T) {
	t.Parallel()
	for _, key := range []attribute.Key{"gen_ai.usage.input_tokens", "gen_ai.usage.output_tokens", "nava.ai_model_config_version"} {
		tel, exp := newExported(t)
		_, span := tel.TracerProvider.Tracer("ai").Start(t.Context(), "op")
		span.SetAttributes(key.String("alice@tenant-a.test"))
		span.End()
		_, span = tel.TracerProvider.Tracer("ai").Start(t.Context(), "op")
		span.SetAttributes(key.StringSlice([]string{"alice@tenant-a.test"}))
		span.End()
		for _, s := range exp.GetSpans() {
			if len(s.Attributes) != 0 {
				t.Errorf("exported %v, want nothing", s.Attributes)
			}
		}
	}
}

// TestOutboundHostNotExported: a tenant or a third party can choose the host
// of an outbound call, so no client span, metric label or exemplar holds it,
// whatever the client's egress policy (TICK-1349).
func TestOutboundHostNotExported(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(srv.Close)
	spans := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), load(t, nil), telemetry.WithSpanExporter(spans), telemetry.WithSampler(sdktrace.AlwaysSample()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	c, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(telemetry.WithRoute(t.Context(), "/x"), http.MethodPost, srv.URL+"/x", strings.NewReader("body"))
	if err != nil {
		t.Fatal(err)
	}
	if err := doErr(c, req); err != nil {
		t.Fatal(err)
	}

	got := spans.GetSpans()
	if len(got) != 1 || got[0].Name != "POST /x" {
		t.Fatalf("spans = %v, want one client span", got)
	}
	if host, ok := attrMap(got[0].Attributes)["server.address"]; ok {
		t.Errorf("the client span holds server.address = %q", host)
	}

	families, err := tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	seen, exemplars := 0, 0
	for _, f := range families {
		if !strings.HasPrefix(f.GetName(), "http_client_") {
			continue
		}
		seen++
		for _, m := range f.GetMetric() {
			for _, l := range m.GetLabel() {
				switch l.GetName() {
				case "http_request_method", "http_response_status_code", "url_scheme", "network_protocol_name", "error_type",
					"otel_scope_name", "otel_scope_version", "otel_scope_schema_url":
				default:
					t.Errorf("%s has the label %s=%q", f.GetName(), l.GetName(), l.GetValue())
				}
			}
			for _, b := range m.GetHistogram().GetBucket() {
				if b.GetExemplar() == nil {
					continue
				}
				exemplars++
				for _, l := range b.GetExemplar().GetLabel() {
					if n := l.GetName(); n != "trace_id" && n != "span_id" {
						t.Errorf("an exemplar of %s has the label %s=%q", f.GetName(), n, l.GetValue())
					}
				}
			}
		}
	}
	if seen == 0 || exemplars == 0 {
		t.Errorf("%d http_client metrics and %d exemplars, want some of each", seen, exemplars)
	}
}

// TestDBSpanNames: an otelpgx span keeps a SQL keyword or one of otelpgx's
// fixed names; any other name becomes _OTHER. Other libraries' span names are
// left alone.
func TestDBSpanNames(t *testing.T) {
	t.Parallel()
	tests := []struct {
		scope, name, want string
	}{
		{"github.com/exaring/otelpgx", "SELECT", "SELECT"},
		{"github.com/exaring/otelpgx", "pool.acquire", "pool.acquire"},
		{"github.com/exaring/otelpgx", "connect", "connect"},
		{"github.com/exaring/otelpgx", "batch start", "batch start"},
		{"github.com/exaring/otelpgx", "UNKNOWN", "UNKNOWN"},
		{"github.com/exaring/otelpgx", "SELECT * FROM users WHERE email = 'alice@tenant-a.test'", "_OTHER"},
		{"github.com/exaring/otelpgx", `copy_from "tickets"`, "_OTHER"},
		{"github.com/exaring/otelpgx", "query SELECT", "_OTHER"},
		{"github.com/exaring/otelpgx", "select", "_OTHER"},
		{"other", "GET /api/v1/tickets/{id}", "GET /api/v1/tickets/{id}"},
	}
	for _, tc := range tests {
		t.Run(tc.scope+" "+tc.name, func(t *testing.T) {
			t.Parallel()
			tel, exp := newExported(t)
			_, span := tel.TracerProvider.Tracer(tc.scope).Start(t.Context(), tc.name)
			span.End()
			if got := exp.GetSpans()[0].Name; got != tc.want {
				t.Errorf("exported name = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestOutboundSpanNames: an outbound client span is exported only under a
// method and a route template; a real path in its place becomes _OTHER.
// Server spans of the same scope keep their names.
func TestOutboundSpanNames(t *testing.T) {
	t.Parallel()
	const scope = "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	tests := []struct {
		kind       trace.SpanKind
		name, want string
	}{
		{trace.SpanKindClient, "GET /realms/{realm}/protocol/openid-connect/certs", "GET /realms/{realm}/protocol/openid-connect/certs"},
		{trace.SpanKindClient, "GET /realms/{realm}/.well-known/openid-configuration", "GET /realms/{realm}/.well-known/openid-configuration"},
		{trace.SpanKindClient, "POST /api/v1/users/{id}", "POST /api/v1/users/{id}"},
		{trace.SpanKindClient, "GET ", "GET "},
		{trace.SpanKindClient, "GET /users/6f1c2a7e-0000-4000-8000-000000000001", "_OTHER"},
		{trace.SpanKindClient, "GET /users/42", "_OTHER"},
		{trace.SpanKindClient, "GET /users/alice@tenant-a.test", "_OTHER"},
		{trace.SpanKindClient, "GET /ping?email=a", "_OTHER"},
		{trace.SpanKindClient, "GET /Realms/Nava", "_OTHER"},
		{trace.SpanKindClient, "FETCH /ping", "_OTHER"},
		{trace.SpanKindClient, "https://idp.test/realms/nava", "_OTHER"},
		{trace.SpanKindServer, "GET /users/42", "GET /users/42"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tel, exp := newExported(t)
			_, span := tel.TracerProvider.Tracer(scope).Start(t.Context(), tc.name, trace.WithSpanKind(tc.kind))
			span.End()
			if got := exp.GetSpans()[0].Name; got != tc.want {
				t.Errorf("exported name = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestBoundedTokens: error.type, exception.type and exception.stacktrace pass
// only as a bounded token, and the status description copied from error.type
// with them; db.operation.name only as a known keyword.
func TestBoundedTokens(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kv   attribute.KeyValue
		want string
	}{
		{"type name", attribute.String("error.type", "*pgconn.PgError"), "*pgconn.PgError"},
		{"status code", attribute.String("error.type", "500"), "500"},
		{"generic type", attribute.String("error.type", "*errors.joinError[]"), "*errors.joinError[]"},
		{"message as error.type", attribute.String("error.type", "lookup failed for alice@tenant-a.test"), "_OTHER"},
		{"too long", attribute.String("error.type", strings.Repeat("a", 65)), "_OTHER"},
		{"empty", attribute.String("error.type", ""), "_OTHER"},
		{"not a string", attribute.Int("error.type", 22), "_OTHER"},
		{"exception.type message", attribute.String("exception.type", "bad: alice@tenant-a.test"), "_OTHER"},
		{"string stack trace", attribute.String("exception.stacktrace", "goroutine 1 [running]:\nmain.lookup(\"alice@tenant-a.test\")"), "_OTHER"},
		{"db keyword", attribute.String("db.operation.name", "SELECT"), "SELECT"},
		{"db statement", attribute.String("db.operation.name", "SELECT 'alice@tenant-a.test'"), "_OTHER"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tel, exp := newExported(t)
			_, span := tel.TracerProvider.Tracer("lib").Start(t.Context(), "op", trace.WithAttributes(tc.kv))
			span.SetStatus(codes.Error, "lookup failed for alice@tenant-a.test")
			span.End()

			s := exp.GetSpans()[0]
			if got := attrMap(s.Attributes)[tc.kv.Key]; got != tc.want {
				t.Errorf("%s = %q, want %q", tc.kv.Key, got, tc.want)
			}
			if tc.kv.Key == "error.type" && s.Status.Description != tc.want {
				t.Errorf("status description = %q, want %q", s.Status.Description, tc.want)
			}
		})
	}
}

// TestDBAttributes: the otelpgx db.* keys on the allow-list are kept; the
// statement, its parameters, the role and the pgx.* keys are dropped.
func TestDBAttributes(t *testing.T) {
	t.Parallel()
	tel, exp := newExported(t)
	_, span := tel.TracerProvider.Tracer("github.com/exaring/otelpgx").Start(t.Context(), "SELECT", trace.WithAttributes(
		attribute.String("db.system.name", "postgresql"),
		attribute.String("db.namespace", "nava"),
		attribute.String("db.operation.name", "SELECT"),
		attribute.Int("db.operation.batch.size", 3),
		attribute.String("db.query.text", "SELECT $1"),
		attribute.StringSlice("pgx.query.parameters", []string{"alice@tenant-a.test"}),
		attribute.String("user.name", "nava_app"),
		attribute.String("pgx.sql_state", "22P02"),
		attribute.Int64("pgx.rows_affected", 1),
	))
	span.End()
	want := []string{"db.namespace", "db.operation.batch.size", "db.operation.name", "db.system.name"}
	if got := sortedKeys(exp.GetSpans()[0].Attributes); !slices.Equal(got, want) {
		t.Errorf("attribute keys = %v, want %v", got, want)
	}
}

// TestUnlistedKeysAreDropped: a key not on the allow-list, such as one a new
// library emits, is dropped from span, event and link attributes; the platform
// ids are kept in all three.
func TestUnlistedKeysAreDropped(t *testing.T) {
	t.Parallel()
	tel, exp := newExported(t)

	attrs := []attribute.KeyValue{
		attribute.String("foo.bar", "x"),
		attribute.String("db.query.text", "SELECT 1"), // the SQL statement: never exported
		attribute.String("nava.principal_id", "p-1"),  // nava.* but not declared: dropped
		telemetry.TenantIDKey.String("tenant-a"),
		attribute.String("temporalWorkflowID", "t:tenant-a:ticket-1"),
		attribute.String("temporalRunID", "run-1"),
	}
	want := []string{"nava.tenant_id", "temporalRunID", "temporalWorkflowID"}

	_, span := tel.TracerProvider.Tracer("lib").Start(t.Context(), "op",
		trace.WithAttributes(attrs...),
		trace.WithLinks(trace.Link{SpanContext: span0(), Attributes: attrs}),
	)
	span.AddEvent("ev", trace.WithAttributes(attrs...))
	span.End()

	s := exp.GetSpans()[0]
	if len(s.Events) != 1 || len(s.Links) != 1 {
		t.Fatalf("exported %d events and %d links, want 1 and 1", len(s.Events), len(s.Links))
	}
	for where, kvs := range map[string][]attribute.KeyValue{
		"span":  s.Attributes,
		"event": s.Events[0].Attributes,
		"link":  s.Links[0].Attributes,
	} {
		if got := sortedKeys(kvs); !slices.Equal(got, want) {
			t.Errorf("%s attribute keys = %v, want %v", where, got, want)
		}
	}
}

// TestStatusDescriptionIsErrorType: the exported description is the span's
// error.type, or empty without one; the status code is kept either way.
func TestStatusDescriptionIsErrorType(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		attrs []attribute.KeyValue
		want  string
	}{
		{"with error.type", []attribute.KeyValue{attribute.String("error.type", "*pgconn.PgError")}, "*pgconn.PgError"},
		{"without error.type", nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tel, exp := newExported(t)
			_, span := tel.TracerProvider.Tracer("test").Start(t.Context(), "op", trace.WithAttributes(tc.attrs...))
			span.SetStatus(codes.Error, "lookup failed for alice@tenant-a.test")
			span.End()

			st := exp.GetSpans()[0].Status
			if st.Description != tc.want {
				t.Errorf("status description = %q, want %q", st.Description, tc.want)
			}
			if st.Code != codes.Error {
				t.Errorf("status code = %v, want Error", st.Code)
			}
		})
	}
}

// leaks lists every place in an exported span where a marker survives.
func leaks(s tracetest.SpanStub, markers ...string) []string {
	var out []string
	check := func(where, v string) {
		for _, m := range markers {
			if strings.Contains(v, m) {
				out = append(out, fmt.Sprintf("%s = %q", where, v))
			}
		}
	}
	for _, kv := range s.Attributes {
		check("attr "+string(kv.Key), kv.Value.String())
	}
	for _, ev := range s.Events {
		for _, kv := range ev.Attributes {
			check("event "+ev.Name+" "+string(kv.Key), kv.Value.String())
		}
	}
	for _, l := range s.Links {
		check("link tracestate", l.SpanContext.TraceState().String())
		for _, kv := range l.Attributes {
			check("link "+string(kv.Key), kv.Value.String())
		}
	}
	check("status", s.Status.Description)
	check("name", s.Name)
	return out
}

func attrMap(kvs []attribute.KeyValue) map[attribute.Key]string {
	m := make(map[attribute.Key]string, len(kvs))
	for _, kv := range kvs {
		m[kv.Key] = kv.Value.String()
	}
	return m
}

func sortedKeys(kvs []attribute.KeyValue) []string {
	keys := make([]string, 0, len(kvs))
	for _, kv := range kvs {
		keys = append(keys, string(kv.Key))
	}
	slices.Sort(keys)
	return keys
}
