package telemetry

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/exemplar"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"
)

// The nava.* span attribute keys. Each one is a platform-generated id, never
// a value a client or the IdP supplies and never one that identifies a person
// (TICK-94 item 3 span id policy). Principal ids, emails and names go in logs
// only. A key is exported only if it is declared here and listed in
// spanAttributeAllowed, so a new nava.* key is a reviewed change to this file.
const (
	// TenantIDKey is the tenant the work runs for, as resolved server-side.
	TenantIDKey = attribute.Key("nava.tenant_id")
	// RequestIDKey is the server-generated request id (package requestid).
	RequestIDKey = attribute.Key("nava.request_id")
	// OutboxIDKey is the id of an outbox row the platform created.
	OutboxIDKey = attribute.Key("nava.outbox_id")
	// ModelConfigIDKey and ModelConfigVersionKey name the ai_model_config row
	// that an agent's turn used. Never the model's name: a tenant types it.
	ModelConfigIDKey      = attribute.Key("nava.ai_model_config_id")
	ModelConfigVersionKey = attribute.Key("nava.ai_model_config_version")
)

// The Temporal SDK's own keys for the workflow and run ids. The workflow id
// is built only by the relay (t:<tenant>:<target_key>), the run id by Temporal.
const (
	temporalWorkflowIDKey = attribute.Key("temporalWorkflowID")
	temporalRunIDKey      = attribute.Key("temporalRunID")
)

// The OpenTelemetry GenAI keys of a model call (RFC-030 D30). The keys of the
// same convention that hold prompts and answers are not declared.
const (
	// GenAIModelKey is the model's name. Only internal/ai/model/openaicompat
	// sets it, and only for a model the operator configured: a tenant types its
	// model's name, and no pattern tells a name from a pasted key. A GenAI
	// instrumentation library would set it from tenant input, so adding one is
	// a cross-cutting choice (review-standard-core, rule 2).
	GenAIModelKey = attribute.Key("gen_ai.request.model")
	// GenAIInputTokensKey and GenAIOutputTokensKey are counts, exported only
	// as integers.
	GenAIInputTokensKey  = attribute.Key("gen_ai.usage.input_tokens")
	GenAIOutputTokensKey = attribute.Key("gen_ai.usage.output_tokens")
)

// spanAttributeAllowed is the span attribute allow-list, applied to span,
// event and link attributes. Any other key is dropped, so a key a new library
// or a library upgrade emits never leaves the process until someone adds it
// here.
//
// The semconv keys are the ones the httpobs golden key-set test pins for the
// server span, the error keys, and the otelpgx db.* keys below.
// exception.message is not listed: instrumentation fills it with err.Error(),
// which can quote input values. The error and exception keys are exported
// only as bounded tokens (boundAttribute).
//
// Each db.* key was checked against the TICK-94 item 3 span id policy; none is
// an id, a client-supplied value or a person:
//   - db.system.name: the constant "postgresql".
//   - db.namespace: the database name from the server's own config.
//   - db.operation.name: a SQL keyword, bounded by DBSpanName.
//   - db.operation.batch.size: a count.
//
// db.query.text and pgx.query.parameters stay out, as do user.name (the
// database role) and the pgx.* keys.
func spanAttributeAllowed(kv attribute.KeyValue) bool {
	switch kv.Key {
	case "server.address", // nava-core (otelhttp.WithServerName), or the database host from config; see filteredSpan.Attributes
		"http.request.method", // standard methods, else _OTHER
		"http.response.status_code",
		"http.response.body.size",
		"http.route", // the ServeMux pattern's path, never the raw path
		"url.scheme",
		"error.type",
		"exception.type",
		"exception.stacktrace",
		"db.system.name",
		"db.namespace",
		"db.operation.name",
		"db.operation.batch.size",
		TenantIDKey, RequestIDKey, OutboxIDKey, ModelConfigIDKey,
		GenAIModelKey,
		temporalWorkflowIDKey, temporalRunIDKey:
		return true
	case GenAIInputTokensKey, GenAIOutputTokensKey, ModelConfigVersionKey:
		return kv.Value.Type() == attribute.INT64
	}
	return false
}

// otherValue replaces a value outside the expected set, as semconv spells it.
const otherValue = "_OTHER"

// boundedToken is the shape error.type and the exception keys must have to be
// exported: a type or code name such as *pgconn.PgError, 500 or
// context.DeadlineExceeded. A library that writes err.Error() or a formatted
// stack trace there produces something else, which becomes _OTHER.
var boundedToken = regexp.MustCompile(`^[A-Za-z0-9_.*/\[\]-]{1,64}$`)

// modelName is the shape a model name must have to be exported, a backstop to
// the rule at GenAIModelKey. It is wider than boundedToken: names hold ':'
// (llama3:8b) and can pass 64 characters.
var modelName = regexp.MustCompile(`^[A-Za-z0-9_.:/@-]{1,128}$`)

// boundAttribute returns an allowed attribute with any value that must be a
// bounded token, and is not, replaced by _OTHER.
func boundAttribute(kv attribute.KeyValue) attribute.KeyValue {
	switch kv.Key {
	case semconv.ErrorTypeKey, semconv.ExceptionTypeKey, semconv.ExceptionStacktraceKey:
		if kv.Value.Type() == attribute.STRING && boundedToken.MatchString(kv.Value.AsString()) {
			return kv
		}
		return kv.Key.String(otherValue)
	case GenAIModelKey:
		if kv.Value.Type() == attribute.STRING && modelName.MatchString(kv.Value.AsString()) {
			return kv
		}
		return kv.Key.String(otherValue)
	case ModelConfigIDKey:
		if kv.Value.Type() == attribute.STRING {
			if _, err := uuid.Parse(kv.Value.AsString()); err == nil {
				return kv
			}
		}
		return kv.Key.String(otherValue)
	case semconv.DBOperationNameKey:
		return kv.Key.String(DBSpanName(kv.Value.String()))
	}
	return kv
}

func filterAttributes(kvs []attribute.KeyValue) []attribute.KeyValue {
	out := kvs[:0:0]
	for _, kv := range kvs {
		if spanAttributeAllowed(kv) {
			out = append(out, boundAttribute(kv))
		}
	}
	return out
}

// DBSpanName returns op if it is a known SQL keyword, else _OTHER. The pool
// constructor (internal/platform/db) names otelpgx spans with it, so a span
// name never carries SQL text.
func DBSpanName(op string) string {
	switch op {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "MERGE", "WITH", "VALUES",
		"BEGIN", "COMMIT", "ROLLBACK", "SAVEPOINT", "RELEASE",
		"SET", "SHOW", "RESET", "CALL", "COPY", "LOCK", "TRUNCATE",
		"UNKNOWN": // otelpgx's name for a statement with no keyword
		return op
	}
	return otherValue
}

// otelpgxScope is the instrumentation scope name of otelpgx's tracer.
const otelpgxScope = "github.com/exaring/otelpgx"

// dbSpanName is the exported name of an otelpgx span: one of the fixed names
// otelpgx uses for connect, acquire and batch spans, or a DBSpanName keyword.
// otelpgx names a span with the whole statement under WithFullSQLInSpanName,
// and with the table under copy_from; both become _OTHER.
func dbSpanName(name string) string {
	switch name {
	case "connect", "pool.acquire", "batch start":
		return name
	}
	return DBSpanName(name)
}

// otelhttpScope is the instrumentation scope name of otelhttp, whose client
// spans OutboundClient names "<method> <route template>" (WithRoute).
const otelhttpScope = "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

// routeTemplate is the shape of a WithRoute template: segments that are
// lowercase words or {params}, plus vN versions. A digit anywhere else, an
// @ or a query means a real path (ids, emails) was passed instead.
var routeTemplate = regexp.MustCompile(`^(/([a-z._-]+|v[0-9]+|\{[a-z_]+\})?)*$`)

// outboundSpanName is the exported name of an outbound client span: the name
// if it is a standard method and a route template, else _OTHER. JWKS,
// discovery and Keycloak calls are named this way (T15 carry-over).
func outboundSpanName(name string) string {
	method, route, _ := strings.Cut(name, " ")
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		if routeTemplate.MatchString(route) {
			return name
		}
	}
	return otherValue
}

// filteringExporter applies the allow-list at export, so it holds however the
// data reached the span: start options, SetAttributes, events (RecordError),
// links or the status. Every exporter, test ones included, sits behind it.
type filteringExporter struct {
	next sdktrace.SpanExporter
}

func (e filteringExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	out := make([]sdktrace.ReadOnlySpan, len(spans))
	for i, s := range spans {
		out[i] = filteredSpan{ReadOnlySpan: s}
	}
	return e.next.ExportSpans(ctx, out)
}

func (e filteringExporter) Shutdown(ctx context.Context) error { return e.next.Shutdown(ctx) }

// filteredSpan is the exported view of a span: only allowed attributes, no
// link tracestate, error.type as the status description, and for otelpgx
// spans only a known name.
type filteredSpan struct {
	sdktrace.ReadOnlySpan
}

// Name keeps every span name except an otelpgx one outside dbSpanName and
// an outbound client one outside outboundSpanName.
func (s filteredSpan) Name() string {
	name := s.ReadOnlySpan.Name()
	switch scope := s.InstrumentationScope().Name; {
	case scope == otelpgxScope:
		return dbSpanName(name)
	case s.outboundClient():
		return outboundSpanName(name)
	}
	return name
}

// Attributes drops server.address from an outbound client span as well: a
// tenant or a third party can choose that host. The route in the span's name
// says which call it was.
func (s filteredSpan) Attributes() []attribute.KeyValue {
	kvs := filterAttributes(s.ReadOnlySpan.Attributes())
	if s.outboundClient() {
		kvs = slices.DeleteFunc(kvs, func(kv attribute.KeyValue) bool { return kv.Key == semconv.ServerAddressKey })
	}
	return kvs
}

func (s filteredSpan) outboundClient() bool {
	return s.InstrumentationScope().Name == otelhttpScope && s.SpanKind() == trace.SpanKindClient
}

func (s filteredSpan) Events() []sdktrace.Event {
	events := s.ReadOnlySpan.Events()
	out := make([]sdktrace.Event, len(events))
	for i, ev := range events {
		ev.Attributes = filterAttributes(ev.Attributes)
		out[i] = ev
	}
	return out
}

// Links keeps only the trace and span id of each link, with filtered
// attributes. A linked inbound traceparent arrives with the client's
// tracestate, which must not be exported.
func (s filteredSpan) Links() []sdktrace.Link {
	links := s.ReadOnlySpan.Links()
	out := make([]sdktrace.Link, len(links))
	for i, l := range links {
		l.SpanContext = l.SpanContext.WithTraceState(trace.TraceState{})
		l.Attributes = filterAttributes(l.Attributes)
		out[i] = l
	}
	return out
}

// Status keeps the code and replaces the description with the span's
// error.type as a bounded token, or empty if it has none. Instrumentation fills the description
// with err.Error(), and a *url.Error, for one, quotes the full URL with its
// query; a PostgreSQL 22P02 quotes the bad input. Only an Error status carries
// a description, as in the OTel API.
func (s filteredSpan) Status() sdktrace.Status {
	st := sdktrace.Status{Code: s.ReadOnlySpan.Status().Code}
	if st.Code == codes.Error {
		for _, kv := range s.ReadOnlySpan.Attributes() {
			if kv.Key == semconv.ErrorTypeKey {
				st.Description = boundAttribute(kv).Value.AsString()
			}
		}
	}
	return st
}

// httpServerMetricsView keeps only bounded attributes on the otelhttp server
// metrics. otelhttp also records server.address and server.port, taken from
// the client's Host header; any client could then add a series per request.
func httpServerMetricsView() sdkmetric.View {
	return sdkmetric.NewView(
		sdkmetric.Instrument{Name: "http.server.*"},
		sdkmetric.Stream{
			AttributeFilter: attribute.NewAllowKeysFilter(
				"http.request.method", // standard methods, else _OTHER
				"http.response.status_code",
				"http.route", // the ServeMux pattern's path, never the raw path
				"url.scheme",
				"network.protocol.name", // network.protocol.version is client-chosen (HTTP/1.0 to 1.9)
				"error.type",
			),
			ExemplarReservoirProviderSelector: traceOnlyExemplars,
		},
	)
}

// httpClientMetricsView is the same for the otelhttp client metrics. It leaves
// out server.address and server.port: a tenant or a third party can choose
// them, so they could hold a secret, and each new host would add series.
func httpClientMetricsView() sdkmetric.View {
	return sdkmetric.NewView(
		sdkmetric.Instrument{Name: "http.client.*"},
		sdkmetric.Stream{
			AttributeFilter: attribute.NewAllowKeysFilter(
				"http.request.method",
				"http.response.status_code",
				"url.scheme",
				"network.protocol.name", // network.protocol.version is the server's choice
				"error.type",
			),
			ExemplarReservoirProviderSelector: traceOnlyExemplars,
		},
	)
}

// traceOnlyExemplars wraps the default reservoir so an exemplar keeps only its
// trace and span id. The SDK otherwise attaches the attributes the View
// dropped (server.port from the Host header, network.protocol.version) to each
// exemplar, which puts client-chosen values back on /metrics as exemplar
// labels; OpenMetrics also rejects an exemplar whose labels pass 128
// characters, and these push it over.
func traceOnlyExemplars(agg sdkmetric.Aggregation) exemplar.ReservoirProvider {
	next := sdkmetric.DefaultExemplarReservoirProviderSelector(agg)
	return func(attr attribute.Set) exemplar.Reservoir { return attributelessReservoir{next(attr)} }
}

type attributelessReservoir struct{ exemplar.Reservoir }

func (r attributelessReservoir) Offer(ctx context.Context, t time.Time, val exemplar.Value, _ []attribute.KeyValue) {
	r.Reservoir.Offer(ctx, t, val, nil)
}

// deniedLogAttributeKeys and deniedLogAttributePrefix are the log attribute
// keys that never leave the process. They are the Collector's attributes/deny
// list (deploy/compose/otel-collector/config.yaml), applied here as well
// because the Collector only sees top-level keys, not those inside a group.
// TestLogDenyListMatchesCollector fails when the two drift.
const deniedLogAttributePrefix = "http.request.header."

//nolint:gochecknoglobals // read-only table
var deniedLogAttributeKeys = map[string]struct{}{
	"url.path": {}, "url.query": {}, "url.full": {},
	"http.url": {}, "http.target": {},
	"user_agent.original": {}, "http.user_agent": {},
	"client.address": {}, "client.port": {}, "http.client_ip": {},
	"network.peer.address": {}, "network.peer.port": {}, "net.sock.peer.addr": {}, "net.peer.ip": {},
	"server.port":                  {},
	"http.request.method_original": {},
	"network.protocol.version":     {},
	"db.query.text":                {}, "db.statement": {},
	"exception.message": {},
}

func logAttributeDenied(key string) bool {
	if _, ok := deniedLogAttributeKeys[key]; ok {
		return true
	}
	return strings.HasPrefix(key, deniedLogAttributePrefix)
}

// denyAttrs returns attrs without denied keys, at any depth of slog.Group.
// path is the dotted group path so far; a key is denied by its own name or by
// its full dotted path, so both slog.Group("http", "url.path") and a flat
// "url.path" are caught. A group left empty is dropped.
func denyAttrs(path string, attrs []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		full := a.Key
		if path != "" && a.Key != "" {
			full = path + "." + a.Key
		}
		if logAttributeDenied(a.Key) || logAttributeDenied(full) {
			continue
		}
		a.Value = a.Value.Resolve() // a LogValuer may expand to a group
		if a.Value.Kind() == slog.KindGroup {
			sub := path
			if a.Key != "" {
				sub = full
			}
			kept := denyAttrs(sub, a.Value.Group())
			if len(kept) == 0 {
				continue
			}
			a = slog.Attr{Key: a.Key, Value: slog.GroupValue(kept...)}
		}
		out = append(out, a)
	}
	return out
}

// denyHandler removes denied attributes from every record before next sees it.
type denyHandler struct {
	next slog.Handler
	path string // dotted path of the groups opened with WithGroup
}

func (h denyHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h denyHandler) Handle(ctx context.Context, r slog.Record) error {
	var attrs []slog.Attr
	r.Attrs(func(a slog.Attr) bool { attrs = append(attrs, a); return true })
	out := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	out.AddAttrs(denyAttrs(h.path, attrs)...)
	return h.next.Handle(ctx, out)
}

func (h denyHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return denyHandler{next: h.next.WithAttrs(denyAttrs(h.path, attrs)), path: h.path}
}

func (h denyHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	path := name
	if h.path != "" {
		path = h.path + "." + name
	}
	return denyHandler{next: h.next.WithGroup(name), path: path}
}
