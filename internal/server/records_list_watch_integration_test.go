//go:build integration

// ADR-006-A1 A1-4 (TICK-1007, T-A1-1): every list with a data filter adds one
// observation to nava_records_list_data_filter_seconds{row_acl}, and one over
// 350 ms writes one "records list slow" line naming the tenant and the type,
// never the field or the value.
//
// Map to the acceptance criteria:
//
//   - TestDataFilterWatchObservations: AC 2 (and the 2 s timeout).
//   - TestDataFilterWatchSlowLine: AC 3.
//   - TestDataFilterWatchNoFieldOrValue: AC 4 (adversarial canaries).
//   - TestDataFilterWatchTenantInLine: AC 5.
//   - TestDataFilterWatchSeededACL: TICK-1231, row_acl under the seeded ACL shape.
//
// AC 1 is TestMetricName (records_list_watch_test.go); AC 6 is the existing
// list suites, unchanged.

package server_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const (
	canaryField    = "zq_canary_field"
	canaryValue    = "zq_canary_value_7f3"
	canaryValue2   = "zq_canary_value_8e4"
	canaryNumField = "zq_canary_num"
	canaryLow      = "7301.25"
	canaryHigh     = "7309.75"
	dataFilterName = "nava_records_list_data_filter_seconds"
	// noDataFilterName times lists with no filter at all (TICK-1310).
	noDataFilterName = "nava_records_list_no_data_filter_seconds"
)

// newWatchEnv is tenant A and B with an "asset" type that has the two canary
// fields, both flagged ready, and three records each.
func newWatchEnv(t *testing.T) *etEnv {
	t.Helper()
	e := newETEnv(t)
	body := strings.Replace(assetTypeBody("asset", "AST"), `"requester": {"type": "string", "format": "uuid"},`,
		`"requester": {"type": "string", "format": "uuid"},
    "`+canaryField+`": {"type": "string"},
    "`+canaryNumField+`": {"type": "number"},`, 1)
	for _, c := range []struct {
		tok, key string
		tenant   uuid.UUID
	}{{"admin-a", "wa", e.a.id}, {"admin-b", "wb", e.b.id}} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", c.tok, c.key, body); rec.Code != http.StatusCreated {
			t.Fatalf("seed asset = %d: %s", rec.Code, rec.Body)
		}
		for i, v := range []string{canaryValue, canaryValue2, "other"} {
			e.mustCreateRec(t, c.tok, "asset", fmt.Sprintf("w-%s-%d", c.tok, i),
				fmt.Sprintf(`{"short_description": "w%d", %q: %q, %q: %s}`, i, canaryField, v, canaryNumField, []string{"7302", "7305", "1"}[i]))
		}
		e.flagField(t, c.tenant, "asset", canaryField, "text", "ready", 100)
		e.flagField(t, c.tenant, "asset", canaryNumField, "num", "ready", 100)
	}
	return e
}

// withThreshold is a copy of e whose handler writes the slow line past d,
// logging at Warn to its own buffer, with e's telemetry and pool.
func (e *etEnv) withThreshold(t *testing.T, d time.Duration, extra ...server.Option) *etEnv {
	t.Helper()
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: bytes.Repeat([]byte("s"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	c := *e
	c.logs = &etLogBuf{}
	opts := append([]server.Option{server.WithLimiter(e.lim), server.WithPool(e.pool), server.WithAllocatorPool(etAllocPool(t, e.pool)),
		server.WithAuditReader(etAuditReader(t, e.pool)), server.WithCursors(kr), server.WithSlowListThreshold(d)}, extra...)
	if c.h, err = server.NewHandler(slog.New(slog.NewTextHandler(testLogWriter{t, c.logs}, &slog.HandlerOptions{Level: slog.LevelWarn})),
		e.tel, e.tokens, stubPaths{}, opts...); err != nil {
		t.Fatal(err)
	}
	return &c
}

// observations is the count of whole-request observations (phase="request")
// of the data-filter histogram by row_acl.
func observations(t *testing.T, e *etEnv) map[string]uint64 {
	t.Helper()
	return phaseObservations(t, e)["request"]
}

// phaseObservations is the data-filter histogram's observation count by
// phase, then by row_acl.
func phaseObservations(t *testing.T, e *etEnv) map[string]map[string]uint64 {
	t.Helper()
	return histObservations(t, e, dataFilterName)
}

// countPaths is nava_records_list_count_path_total by path (ADR-006-A6
// A6-7); the path label is the only one it may carry.
func countPaths(t *testing.T, e *etEnv) map[string]float64 {
	t.Helper()
	mfs, err := e.tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for _, mf := range mfs {
		if mf.GetName() != "nava_records_list_count_path_total" {
			continue
		}
		for _, m := range mf.GetMetric() {
			var path string
			for _, l := range m.GetLabel() {
				switch l.GetName() {
				case "path":
					path = l.GetValue()
				case "otel_scope_name", "otel_scope_version", "otel_scope_schema_url":
				default:
					t.Errorf("label %q on the count path counter, want path only", l.GetName())
				}
			}
			out[path] = m.GetCounter().GetValue()
		}
	}
	return out
}

// histObservations is the observation count of histogram name by phase, then
// by row_acl.
func histObservations(t *testing.T, e *etEnv, name string) map[string]map[string]uint64 {
	t.Helper()
	mfs, err := e.tel.Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]uint64{}
	for _, mf := range mfs {
		if mf.GetName() != name {
			continue
		}
		for _, m := range mf.GetMetric() {
			var phase, acl string
			for _, l := range m.GetLabel() {
				switch l.GetName() {
				case "phase":
					phase = l.GetValue()
				case "row_acl":
					acl = l.GetValue()
				case "otel_scope_name", "otel_scope_version", "otel_scope_schema_url":
				default:
					t.Errorf("label %q on the histogram, want phase and row_acl only", l.GetName())
				}
			}
			if out[phase] == nil {
				out[phase] = map[string]uint64{}
			}
			out[phase][acl] += m.GetHistogram().GetSampleCount()
		}
	}
	return out
}

// ADR-006-A4 A4-5: a counted data-filter list is observed once as a request,
// once as a page and once as a count; a list that needs no count has no count
// observation. The edge phases serve, auth and write are observed once each
// (TICK-1306).
func TestDataFilterWatchPhases(t *testing.T) {
	e := newWatchEnv(t)
	for _, tc := range []struct {
		name, query string
		want        map[string]uint64
	}{
		// Three matches, one per page: the page holds two rows, so the count runs.
		{"counted", filterQuery(canaryNumField, "gte", "1") + "&limit=1", map[string]uint64{"request": 1, "page": 1, "count": 1, "serve": 1, "auth": 1, "write": 1}},
		// One match, one per page fetch of two: the first-page shortcut, no count.
		{"first page shortcut", filterQuery(canaryField, "eq", canaryValue) + "&limit=5", map[string]uint64{"request": 1, "page": 1, "serve": 1, "auth": 1, "write": 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := phaseObservations(t, e)
			if rec, _ := e.list(t, "admin-a", "asset", tc.query); rec.Code != http.StatusOK {
				t.Fatalf("list = %d: %s", rec.Code, rec.Body)
			}
			after := phaseObservations(t, e)
			// TICK-1306: the edge phases, once each. acquire is not asserted:
			// this pool is not built by db.NewPool, so no acquire is timed.
			for _, phase := range []string{"request", "page", "count", "serve", "auth", "write"} {
				if d := after[phase]["false"] - before[phase]["false"]; d != tc.want[phase] {
					t.Errorf("phase %q: %d new observations, want %d", phase, d, tc.want[phase])
				}
			}
		})
	}
}

// TICK-1099: with WithCountPool a counted data-filter list starts its count
// on the count pool, beside its page. Each list is observed once as a count
// and once as either count_acquire (it ran beside the page) or count_serial
// (its page, a few rows here, was read before the count had its connection),
// and its total is the one RLS lets through (tenant A's three matches, not
// tenant B's as well). Within a few lists at least one counts beside its page.
func TestDataFilterWatchCountPool(t *testing.T) {
	e := newWatchEnv(t)
	countPool := etAllocPool(t, e.pool)
	if c, err := countPool.Acquire(t.Context()); err != nil { // warm, as MinConns does in nava-core
		t.Fatal(err)
	} else {
		c.Release()
	}
	side := e.withThreshold(t, time.Hour, server.WithCountPool(countPool))
	beside := uint64(0)
	for i := 0; i < 10 && beside == 0; i++ {
		before, pathsBefore := phaseObservations(t, side), countPaths(t, side)
		rec, _ := side.list(t, "admin-a", "asset", filterQuery(canaryNumField, "gte", "1")+"&limit=1")
		if rec.Code != http.StatusOK {
			t.Fatalf("list = %d: %s", rec.Code, rec.Body)
		}
		if body := rec.Body.String(); !strings.Contains(body, `"total":3`) || !strings.Contains(body, `"total_state":"exact"`) {
			t.Errorf("list body %s, want an exact total of 3", body)
		}
		after := phaseObservations(t, side)
		d := func(phase string) uint64 { return after[phase]["false"] - before[phase]["false"] }
		if d("request") != 1 || d("page") != 1 || d("count") != 1 || d("count_acquire")+d("count_serial") != 1 {
			t.Errorf("list %d: request %d, page %d, count %d, count_acquire %d, count_serial %d; want 1 each and one of the last two",
				i, d("request"), d("page"), d("count"), d("count_acquire"), d("count_serial"))
		}
		beside += d("count_acquire")
		// A6-7: one path per list, matching the phase it was observed under.
		paths := countPaths(t, side)
		leg, fallback := paths["leg"]-pathsBefore["leg"], paths["fallback"]-pathsBefore["fallback"]
		if leg != float64(d("count_acquire")) || fallback != float64(d("count_serial")) || paths["cancelled"] != pathsBefore["cancelled"] {
			t.Errorf("list %d: count_path leg +%v, fallback +%v, cancelled %v -> %v; want leg = count_acquire (%d), fallback = count_serial (%d)",
				i, leg, fallback, pathsBefore["cancelled"], paths["cancelled"], d("count_acquire"), d("count_serial"))
		}
	}
	if beside == 0 {
		t.Error("no list in 10 counted beside its page")
	}
	if got := countPool.Stat().AcquireCount(); got < 2 {
		t.Errorf("the count pool was acquired %d times, want the warm-up and at least one count", got)
	}
}

// TICK-1099 (Postgres specialist's fixes 1 and 2): an admin's list with one
// side-table filter goes through ReadListShaped -> ListRecords and takes the
// ADR-006-A4 driven count. Before the fix the unsplit read's one empty
// RegionDriver reached CountDrivers and turned the driven count off. The list
// transaction also runs its page with parallel workers off.
func TestAdminListTakesDrivenCount(t *testing.T) {
	e := newWatchEnv(t)
	trace := &execTrace{}
	cfg := e.pool.Config().Copy()
	cfg.ConnConfig.Tracer = trace
	traced, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	h := e.withThreshold(t, time.Hour, server.WithPool(traced))
	rec, _ := h.list(t, "admin-a", "asset", filterQuery(canaryNumField, "gte", "1")+"&limit=1")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"total":3`) || !strings.Contains(body, `"total_state":"exact"`) {
		t.Errorf("list body %s, want an exact total of 3", body)
	}
	trace.mu.Lock()
	stmts := slices.Clone(trace.stmt)
	trace.mu.Unlock()
	driven, serialAt, pageAt := 0, -1, -1
	for i, s := range stmts {
		if strings.Contains(s, "AS driven, count(*) AS passed") {
			driven++
		}
		if s == "SET LOCAL max_parallel_workers_per_gather = 0" && serialAt < 0 {
			serialAt = i
		}
		if strings.Contains(s, " ORDER BY r.") && strings.Contains(s, " LIMIT $") && pageAt < 0 {
			pageAt = i
		}
	}
	if driven != 1 {
		t.Errorf("%d driven count statements, want 1 (the admin's unsplit read takes A4's driven count)", driven)
	}
	if serialAt < 0 || pageAt < 0 || serialAt > pageAt {
		t.Errorf("workers-off SET LOCAL at statement %d, page at %d; want the SET LOCAL before the page", serialAt, pageAt)
	}
}

// TICK-1310: a list with no filter at all (the kit's no-filter control) is
// timed into its own histogram with the A4-5 and edge phases and the actor's
// row_acl; a list with only a system-column filter is in neither histogram,
// and neither is in the data-filter one the R-a alert reads.
func TestNoDataFilterWatchPhases(t *testing.T) {
	e := newWatchEnv(t)
	narrowUser(t, e)
	for _, tc := range []struct {
		name, token, query, acl string
		want                    map[string]uint64
	}{
		// Three records, limit 1: the page has a next row, so the count runs.
		{"agent, narrowing ACL", "user-a", "limit=1", "true", map[string]uint64{"request": 1, "page": 1, "count": 1, "serve": 1, "auth": 1, "write": 1}},
		{"admin, allow-all", "admin-a", "limit=1", "false", map[string]uint64{"request": 1, "page": 1, "count": 1, "serve": 1, "auth": 1, "write": 1}},
		{"system column only", "user-a", "filter[state]=new", "true", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, beforeDF := histObservations(t, e, noDataFilterName), phaseObservations(t, e)
			if rec, _ := e.list(t, tc.token, "asset", tc.query); rec.Code != http.StatusOK {
				t.Fatalf("list = %d: %s", rec.Code, rec.Body)
			}
			after, afterDF := histObservations(t, e, noDataFilterName), phaseObservations(t, e)
			for _, phase := range []string{"request", "page", "count", "serve", "auth", "write"} {
				for _, acl := range []string{"true", "false"} {
					want := uint64(0)
					if acl == tc.acl {
						want = tc.want[phase]
					}
					if d := after[phase][acl] - before[phase][acl]; d != want {
						t.Errorf("no-data-filter phase %q row_acl=%s: %d new observations, want %d", phase, acl, d, want)
					}
					if d := afterDF[phase][acl] - beforeDF[phase][acl]; d != 0 {
						t.Errorf("data-filter phase %q row_acl=%s: %d new observations, want 0", phase, acl, d)
					}
				}
			}
		})
	}
}

// metricsBody is the whole /metrics body of e's registry.
func metricsBody(t *testing.T, e *etEnv) string {
	t.Helper()
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(e.tel.Registry, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	b, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var logAttrRE = regexp.MustCompile(`(\w+)=("(?:[^"\\]|\\.)*"|\S+)`)

// slowLinesOf parses the "records list slow" lines of a text log into their
// attributes (time, level and msg dropped).
func slowLinesOf(logs string) []map[string]string {
	var out []map[string]string
	for line := range strings.SplitSeq(logs, "\n") {
		if !strings.Contains(line, `msg="records list slow"`) {
			continue
		}
		m := map[string]string{}
		for _, kv := range logAttrRE.FindAllStringSubmatch(line, -1) {
			switch kv[1] {
			case "time", "level", "msg":
			default:
				m[kv[1]] = kv[2]
			}
		}
		out = append(out, m)
	}
	return out
}

func attrKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// definitionIDs is each tenant's asset definition id.
func definitionIDs(t *testing.T, e *etEnv) map[uuid.UUID]uuid.UUID {
	t.Helper()
	out := map[uuid.UUID]uuid.UUID{}
	for _, tenant := range []uuid.UUID{e.a.id, e.b.id} {
		var id uuid.UUID
		if err := e.super.QueryRow(t.Context(), `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = 'asset'`, tenant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		out[tenant] = id
	}
	return out
}

// AC 2: one observation per data-filter list, row_acl from the actor's ACL;
// none for a list without a data filter or one refused before any SQL; one
// for a list that ends in the data-filter timeout.
func TestDataFilterWatchObservations(t *testing.T) {
	e := newWatchEnv(t)
	e.flagField(t, e.a.id, "asset", "due", "ts", "backfilling", 40)
	narrowUser(t, e)
	eq := filterQuery(canaryField, "eq", canaryValue)

	for _, tc := range []struct {
		name, token, query string
		code               int
		problem            string
		want               map[string]uint64
	}{
		{"agent, narrowing ACL", "user-a", eq, http.StatusOK, "", map[string]uint64{"true": 1}},
		{"admin, allow-all", "admin-a", eq, http.StatusOK, "", map[string]uint64{"false": 1}},
		{"agent, range", "user-a", filterQuery(canaryNumField, "gte", canaryLow) + "&" + filterQuery(canaryNumField, "lt", canaryHigh), http.StatusOK, "", map[string]uint64{"true": 1}},
		{"no filter", "user-a", "", http.StatusOK, "", nil},
		{"system column only", "user-a", "filter[state]=new", http.StatusOK, "", nil},
		{"field_not_filterable", "user-a", "filter[name]=alpha", http.StatusBadRequest, "field_not_filterable", nil},
		{"field_not_ready", "user-a", "filter[due][gt]=2026-01-01", http.StatusUnprocessableEntity, "field_not_ready", nil},
		{"invalid value", "user-a", filterQuery(canaryNumField, "eq", "notanumber"), http.StatusBadRequest, "validation_failed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := observations(t, e)
			rec, _ := e.list(t, tc.token, "asset", tc.query)
			if tc.problem != "" {
				listCode(t, rec, tc.code, tc.problem)
			} else if rec.Code != tc.code {
				t.Fatalf("list = %d: %s", rec.Code, rec.Body)
			}
			after := observations(t, e)
			for _, acl := range []string{"true", "false"} {
				if d := after[acl] - before[acl]; d != tc.want[acl] {
					t.Errorf("row_acl=%q: %d new observations, want %d", acl, d, tc.want[acl])
				}
			}
		})
	}
}

// AC 3: with the threshold at 0, one line with exactly the seven attributes;
// below the threshold, no line.
func TestDataFilterWatchSlowLine(t *testing.T) {
	e := newWatchEnv(t)
	narrowUser(t, e)
	defs := definitionIDs(t, e)
	slow := e.withThreshold(t, 0)
	eq := filterQuery(canaryField, "eq", canaryValue)

	for _, tc := range []struct {
		token, rowACL string
	}{{"user-a", "true"}, {"admin-a", "false"}} {
		t.Run(tc.token, func(t *testing.T) {
			from := len(slow.logs.String())
			slow.mustList(t, tc.token, "asset", eq)
			lines := slowLinesOf(slow.logs.String()[from:])
			if len(lines) != 1 {
				t.Fatalf("%d slow lines, want 1", len(lines))
			}
			got := lines[0]
			if want := []string{"count", "duration_ms", "entity_definition_id", "op", "row_acl", "storage", "tenant_id"}; !slices.Equal(attrKeys(got), want) {
				t.Errorf("attributes %v, want exactly %v", attrKeys(got), want)
			}
			if got["tenant_id"] != e.a.id.String() || got["entity_definition_id"] != defs[e.a.id].String() ||
				got["op"] != "eq" || got["storage"] != "side" || got["row_acl"] != tc.rowACL || got["count"] != "1" {
				t.Errorf("line %v; want tenant %s, definition %s, op eq, row_acl %s, count 1", got, e.a.id, defs[e.a.id], tc.rowACL)
			}
		})
	}
	t.Run("the level is WARN", func(t *testing.T) {
		if !strings.Contains(slow.logs.String(), `level=WARN msg="records list slow"`) {
			t.Errorf("no WARN slow line in %s", slow.logs)
		}
	})
	t.Run("below the threshold, no line", func(t *testing.T) {
		from := len(e.logs.String())
		e.mustList(t, "user-a", "asset", eq)
		if lines := slowLinesOf(e.logs.String()[from:]); len(lines) != 0 {
			t.Errorf("%d slow lines under 350 ms, want none: %v", len(lines), lines)
		}
	})
	t.Run("no data filter, no line", func(t *testing.T) {
		from := len(slow.logs.String())
		slow.mustList(t, "user-a", "asset", "filter[state]=new")
		if lines := slowLinesOf(slow.logs.String()[from:]); len(lines) != 0 {
			t.Errorf("%d slow lines for a list with no data filter, want none", len(lines))
		}
	})
}

// AC 4 (adversarial): neither the log output of a request nor the whole
// /metrics body holds the canary field names or values, for eq, a two-value
// in and a range.
func TestDataFilterWatchNoFieldOrValue(t *testing.T) {
	e := newWatchEnv(t)
	narrowUser(t, e)
	slow := e.withThreshold(t, 0)
	canaries := []string{canaryField, canaryValue, canaryValue2, canaryNumField, canaryLow, canaryHigh, "zq_canary"}
	for _, tc := range []struct{ name, query, op string }{
		{"eq", filterQuery(canaryField, "eq", canaryValue), "eq"},
		{"in of two values", filterQuery(canaryField, "in", canaryValue, canaryValue2), "in"},
		{"range", filterQuery(canaryNumField, "gte", canaryLow) + "&" + filterQuery(canaryNumField, "lte", canaryHigh), "range"},
	} {
		for _, token := range []string{"user-a", "admin-a"} {
			t.Run(tc.name+" as "+token, func(t *testing.T) {
				from := len(slow.logs.String())
				slow.mustList(t, token, "asset", tc.query)
				logs := slow.logs.String()[from:]
				lines := slowLinesOf(logs)
				if len(lines) != 1 || lines[0]["op"] != tc.op {
					t.Fatalf("slow lines %v, want one with op %s (is the canary request watched?)", lines, tc.op)
				}
				body := metricsBody(t, slow)
				if !strings.Contains(body, dataFilterName+"_bucket") || !strings.Contains(body, `le="0.35"`) {
					t.Fatalf("/metrics has no %s le=\"0.35\" bucket", dataFilterName)
				}
				for _, c := range canaries {
					if strings.Contains(logs, c) {
						t.Errorf("the request's log output holds %q:\n%s", c, logs)
					}
					if strings.Contains(body, c) {
						t.Errorf("/metrics holds %q", c)
					}
				}
			})
		}
	}
}

// AC 5: concurrent slow lists of tenants A and B; every line names one
// tenant and that tenant's own definition, and B's requests give B's lines.
func TestDataFilterWatchTenantInLine(t *testing.T) {
	e := newWatchEnv(t)
	defs := definitionIDs(t, e)
	slow := e.withThreshold(t, 0)
	eq := filterQuery(canaryField, "eq", canaryValue)
	const n = 8
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		codes []int
	)
	for i := range 2 * n {
		wg.Go(func() {
			token := "admin-a"
			if i%2 == 1 {
				token = "admin-b"
			}
			// do, not list: list may t.Fatal, which is not allowed off the test goroutine.
			rec := slow.do(t, http.MethodGet, "/api/v1/records/asset?"+eq, token, "", "")
			mu.Lock()
			codes = append(codes, rec.Code)
			mu.Unlock()
		})
	}
	wg.Wait()
	for _, c := range codes {
		if c != http.StatusOK {
			t.Fatalf("a concurrent list answered %d", c)
		}
	}
	byTenant := map[string]int{}
	for _, l := range slowLinesOf(slow.logs.String()) {
		tenant, err := uuid.Parse(l["tenant_id"])
		if err != nil {
			t.Fatalf("tenant_id %q: %v", l["tenant_id"], err)
		}
		def, ok := defs[tenant]
		if !ok || l["entity_definition_id"] != def.String() {
			t.Errorf("line %v: tenant and definition do not belong together", l)
		}
		for other, od := range defs {
			if other != tenant && (strings.Contains(fmt.Sprint(l), other.String()) || strings.Contains(fmt.Sprint(l), od.String())) {
				t.Errorf("line %v names the other tenant", l)
			}
		}
		byTenant[l["tenant_id"]]++
	}
	if byTenant[e.a.id.String()] != n || byTenant[e.b.id.String()] != n {
		t.Errorf("lines per tenant %v, want %d for A and %d for B", byTenant, n, n)
	}
}

// seededShapeACL publishes tenant A's asset ACL in the shape of the default
// incident ACL seed.sh publishes: admins read every row, and the requester
// policies (every record, and while new) render a requester_id term for
// every caller, the admin included (TICK-1231).
func seededShapeACL(t *testing.T, e *etEnv) {
	t.Helper()
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "asset", []authz.Rule{
			{ID: "default_admins", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID}}},
			{ID: "default_requester", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}},
			{ID: "default_requester_new", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true},
				Where: []authz.Cond{{Column: "state", Op: authz.CondEq, Values: []string{"new"}}}},
		}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// TICK-1231: under the seeded ACL shape, the admin, whose read admits every
// row, is recorded row_acl="false" in the histogram and the slow line; a
// requester-only agent is recorded row_acl="true".
func TestDataFilterWatchSeededACL(t *testing.T) {
	e := newWatchEnv(t)
	seededShapeACL(t, e)
	slow := e.withThreshold(t, 0)
	eq := filterQuery(canaryField, "eq", canaryValue)
	for _, tc := range []struct{ token, rowACL, other string }{{"admin-a", "false", "true"}, {"user-a", "true", "false"}} {
		t.Run(tc.token, func(t *testing.T) {
			before, from := observations(t, slow), len(slow.logs.String())
			slow.mustList(t, tc.token, "asset", eq)
			after := observations(t, slow)
			if d := after[tc.rowACL] - before[tc.rowACL]; d != 1 {
				t.Errorf("row_acl=%q: %d new observations, want 1", tc.rowACL, d)
			}
			if d := after[tc.other] - before[tc.other]; d != 0 {
				t.Errorf("row_acl=%q: %d new observations, want 0", tc.other, d)
			}
			lines := slowLinesOf(slow.logs.String()[from:])
			if len(lines) != 1 || lines[0]["row_acl"] != tc.rowACL {
				t.Errorf("slow lines %v, want one with row_acl %s", lines, tc.rowACL)
			}
		})
	}
}
