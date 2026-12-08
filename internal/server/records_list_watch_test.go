package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// AC 1: the exporter names the one instrument
// nava_records_list_data_filter_seconds (no doubled unit suffix) with the
// A1-4 edges and TICK-1306's finer ones; the TICK-1008 alert reads le="0.35".
func TestMetricName(t *testing.T) {
	reg := prometheus.NewRegistry()
	reader, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo(), otelprom.WithoutTargetInfo())
	if err != nil {
		t.Fatal(err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	hist, err := newDataFilterHistogram(mp)
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers{listDataFilter: hist}
	h.observeDataFilterList(t.Context(), 10*time.Millisecond, &dataFilterList{rowACL: true})
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(mfs) != 1 {
		names := make([]string, 0, len(mfs))
		for _, mf := range mfs {
			names = append(names, mf.GetName())
		}
		t.Fatalf("instruments %v, want exactly one", names)
	}
	mf := mfs[0]
	if mf.GetName() != "nava_records_list_data_filter_seconds" {
		t.Errorf("exported name %q, want nava_records_list_data_filter_seconds", mf.GetName())
	}
	m := mf.GetMetric()
	if len(m) != 1 {
		t.Fatalf("%d series, want 1", len(m))
	}
	var edges []float64
	for _, b := range m[0].GetHistogram().GetBucket() {
		edges = append(edges, b.GetUpperBound())
	}
	// TICK-1306: 25 ms steps from 50 to 200 ms, where the 150 ms cells sit.
	if want := []float64{0.025, 0.05, 0.075, 0.1, 0.125, 0.15, 0.175, 0.2, 0.25, 0.35, 0.5, 1, 2}; !slices.Equal(edges, want) {
		t.Errorf("bucket edges %v, want %v", edges, want)
	}
	var labels []string
	for _, l := range m[0].GetLabel() {
		labels = append(labels, l.GetName()+"="+l.GetValue())
	}
	if !slices.Equal(labels, []string{"phase=request", "row_acl=true"}) {
		t.Errorf("labels %v, want only phase=request and row_acl=true", labels)
	}
}

func TestDataFilterOps(t *testing.T) {
	data := func(prop, op string) listFilter { return listFilter{prop: prop, op: op} }
	for _, tc := range []struct {
		name    string
		filters []listFilter
		want    string
	}{
		{"none", nil, ""},
		{"eq", []listFilter{data("a", "eq")}, "eq"},
		{"in", []listFilter{data("a", "in")}, "in"},
		{"one bound", []listFilter{data("a", "gte")}, "gte"},
		{"range", []listFilter{data("a", "gte"), data("a", "lt")}, "range"},
		{"two bounds on two fields are not a range", []listFilter{data("a", "gt"), data("b", "lte")}, "gt,lte"},
		{"several, sorted and once each", []listFilter{data("b", "in"), data("a", "eq"), data("c", "eq"), data("d", "gt"), data("d", "lte")}, "eq,in,range"},
		{"fixed columns are not data filters", []listFilter{{prop: "state", col: "state", op: "eq"}, data("a", "lt")}, "lt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := dataFilterOps(tc.filters); got != tc.want {
				t.Errorf("ops %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsDataFilterList(t *testing.T) {
	for _, tc := range []struct {
		name string
		pl   listPlan
		want bool
	}{
		{"no filter", listPlan{}, false},
		{"system column only", listPlan{filters: []listFilter{{prop: "state", col: "state", op: "eq"}}}, false},
		{"indexed", listPlan{filters: []listFilter{{prop: "a", op: "eq", idx: &pipeline.IndexField{}}}}, true},
	} {
		if got := tc.pl.isDataFilterList(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// slowLines runs observeDataFilterList once and returns the JSON log lines.
func slowLines(t *testing.T, after *time.Duration, d time.Duration, l *dataFilterList) []map[string]any {
	t.Helper()
	var buf bytes.Buffer
	h := &handlers{log: slog.New(slog.NewJSONHandler(&buf, nil)), slowListAfter: after}
	h.observeDataFilterList(t.Context(), d, l)
	var out []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func keysOf(m map[string]any) []string {
	var keys []string
	for k := range m {
		if k != "time" && k != "level" && k != "msg" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func TestSlowListLine(t *testing.T) {
	tenant, def := uuid.New(), uuid.New()
	n := int64(1001)
	l := &dataFilterList{tenantID: tenant, definitionID: def, ops: "eq,range", rowACL: true, count: &n}

	t.Run("over 350 ms: one line with the seven attributes", func(t *testing.T) {
		lines := slowLines(t, nil, 351*time.Millisecond, l)
		if len(lines) != 1 {
			t.Fatalf("%d lines, want 1", len(lines))
		}
		got := lines[0]
		if got["level"] != "WARN" || got["msg"] != "records list slow" {
			t.Errorf("level %v msg %v, want WARN records list slow", got["level"], got["msg"])
		}
		if want := []string{"count", "duration_ms", "entity_definition_id", "op", "row_acl", "storage", "tenant_id"}; !slices.Equal(keysOf(got), want) {
			t.Errorf("attributes %v, want exactly %v", keysOf(got), want)
		}
		if got["tenant_id"] != tenant.String() || got["entity_definition_id"] != def.String() || got["op"] != "eq,range" ||
			got["row_acl"] != true || got["count"] != float64(1001) || got["duration_ms"] != float64(351) {
			t.Errorf("line %v", got)
		}
	})
	t.Run("at 350 ms: no line", func(t *testing.T) {
		if lines := slowLines(t, nil, slowDataFilterList, l); len(lines) != 0 {
			t.Errorf("%d lines at the threshold, want none", len(lines))
		}
	})
	t.Run("no count (timeout): count omitted", func(t *testing.T) {
		lines := slowLines(t, nil, 2*time.Second, &dataFilterList{tenantID: tenant, definitionID: def, ops: "lt"})
		if len(lines) != 1 {
			t.Fatalf("%d lines, want 1", len(lines))
		}
		if want := []string{"duration_ms", "entity_definition_id", "op", "row_acl", "storage", "tenant_id"}; !slices.Equal(keysOf(lines[0]), want) {
			t.Errorf("attributes %v, want %v", keysOf(lines[0]), want)
		}
		if lines[0]["row_acl"] != false {
			t.Errorf("row_acl %v, want false", lines[0]["row_acl"])
		}
	})
	t.Run("threshold seam", func(t *testing.T) {
		zero := time.Duration(0)
		if lines := slowLines(t, &zero, time.Millisecond, l); len(lines) != 1 {
			t.Errorf("%d lines with the threshold at 0, want 1", len(lines))
		}
	})
}

func storageFilter(prop string, s fieldindex.Storage) listFilter {
	return listFilter{prop: prop, op: "eq", idx: &pipeline.IndexField{Storage: s}}
}

// TICK-1226: the slow line says whether the data filters were on a side table
// or a slot, and never which field.
func TestStorageOf(t *testing.T) {
	for _, tc := range []struct {
		name    string
		filters []listFilter
		want    string
	}{
		{"one side field", []listFilter{storageFilter("a", fieldindex.StorageSide)}, "side"},
		{"unset storage is side", []listFilter{storageFilter("a", "")}, "side"},
		{"one slot field", []listFilter{storageFilter("a", fieldindex.StorageSlot)}, "slot"},
		{"every filter on a slot", []listFilter{storageFilter("a", fieldindex.StorageSlot), storageFilter("b", fieldindex.StorageSlot)}, "slot"},
		{"two side fields", []listFilter{storageFilter("a", fieldindex.StorageSide), storageFilter("b", fieldindex.StorageSide)}, "side"},
		{"slot and side", []listFilter{storageFilter("a", fieldindex.StorageSlot), storageFilter("b", fieldindex.StorageSide)}, "mixed"},
		{"fixed column ignored", []listFilter{{prop: "state", col: "state", op: "eq"}, storageFilter("a", fieldindex.StorageSlot)}, "slot"},
		{"none", nil, "side"},
	} {
		if got := storageOf(tc.filters); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestSlowListLineStorage(t *testing.T) {
	canary := "canary_field_name"
	for _, s := range []string{"slot", "side", "mixed"} {
		pl := &listPlan{filters: []listFilter{storageFilter(canary, fieldindex.StorageSide)}}
		l := newDataFilterList(uuid.New(), uuid.New(), pl, false, nil)
		l.storage = s
		var raw bytes.Buffer
		h := &handlers{log: slog.New(slog.NewJSONHandler(&raw, nil))}
		h.observeDataFilterList(t.Context(), time.Second, l)
		lines := slowLines(t, nil, time.Second, l)
		if len(lines) != 1 || lines[0]["storage"] != s {
			t.Errorf("storage %q: line %v", s, lines)
		}
		if bytes.Contains(raw.Bytes(), []byte(canary)) {
			t.Errorf("slow line names the field: %s", raw.Bytes())
		}
	}
}

func TestNewDataFilterListStorage(t *testing.T) {
	pl := &listPlan{filters: []listFilter{storageFilter("a", fieldindex.StorageSlot)}}
	if got := newDataFilterList(uuid.New(), uuid.New(), pl, false, nil).storage; got != "slot" {
		t.Errorf("storage %q, want slot", got)
	}
}

func TestNewDataFilterListCount(t *testing.T) {
	pl := &listPlan{filters: []listFilter{{prop: "a", op: "in"}}}
	for _, tc := range []struct {
		name string
		page *pipeline.ListPage
		want *int64
	}{
		{"store failed", nil, nil},
		{"count out of budget", &pipeline.ListPage{TotalState: pipeline.TotalUnknown}, nil},
		{"exact", &pipeline.ListPage{Total: 7, TotalState: pipeline.TotalExact}, new(int64(7))},
		{"capped", &pipeline.ListPage{Total: 1001, TotalCapped: true, TotalState: pipeline.TotalCapped}, new(int64(1001))},
	} {
		l := newDataFilterList(uuid.New(), uuid.New(), pl, false, tc.page)
		if (l.count == nil) != (tc.want == nil) || (l.count != nil && *l.count != *tc.want) {
			t.Errorf("%s: count %v, want %v", tc.name, l.count, tc.want)
		}
		if l.ops != "in" {
			t.Errorf("%s: ops %q", tc.name, l.ops)
		}
	}
}

// ADR-006-A4 A4-5: a list the store ran records one request, one page and,
// when a count ran, one count observation, with phase and row_acl as the only
// labels; no count phase when none ran.
func TestPhaseObservations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		l      dataFilterList
		phases []string
	}{
		{"counted", dataFilterList{rowACL: false, page: 30 * time.Millisecond, countDur: 20 * time.Millisecond, counted: true}, []string{"count", "page", "request"}},
		{"no count ran", dataFilterList{rowACL: true, page: 30 * time.Millisecond}, []string{"page", "request"}},
		{"store never ran", dataFilterList{rowACL: true}, []string{"request"}},
		// TICK-1099 C6: a count beside the page adds its acquire; one that fell
		// back to the page's transaction is observed as count_serial instead.
		{"side count", dataFilterList{page: 30 * time.Millisecond, countDur: 20 * time.Millisecond, counted: true, countAcquire: 2 * time.Millisecond}, []string{"count", "count_acquire", "page", "request"}},
		{"serial fallback", dataFilterList{page: 30 * time.Millisecond, countDur: 20 * time.Millisecond, counted: true, countSerial: true}, []string{"count", "count_serial", "page", "request"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := prometheus.NewRegistry()
			reader, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo(), otelprom.WithoutTargetInfo())
			if err != nil {
				t.Fatal(err)
			}
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
			hist, err := newDataFilterHistogram(mp)
			if err != nil {
				t.Fatal(err)
			}
			h := &handlers{listDataFilter: hist}
			h.observeDataFilterList(t.Context(), 100*time.Millisecond, &tc.l)
			mfs, err := reg.Gather()
			if err != nil || len(mfs) != 1 {
				t.Fatalf("gather: %v, %d families", err, len(mfs))
			}
			var phases []string
			for _, m := range mfs[0].GetMetric() {
				var names []string
				for _, l := range m.GetLabel() {
					names = append(names, l.GetName())
					if l.GetName() == "phase" {
						phases = append(phases, l.GetValue())
					}
				}
				slices.Sort(names)
				if !slices.Equal(names, []string{"phase", "row_acl"}) {
					t.Errorf("label names %v, want phase and row_acl only", names)
				}
				if m.GetHistogram().GetSampleCount() != 1 {
					t.Errorf("%v: %d samples, want 1", m.GetLabel(), m.GetHistogram().GetSampleCount())
				}
			}
			slices.Sort(phases)
			if !slices.Equal(phases, tc.phases) {
				t.Errorf("phases %v, want %v", phases, tc.phases)
			}
		})
	}
}

// ADR-006-A4 A4-1: the driven count is selected only when every condition holds.
func TestDrivenCountSelector(t *testing.T) {
	idx := func(id string, st fieldindex.Storage) *pipeline.IndexField {
		return &pipeline.IndexField{ID: uuid.MustParse(id), ValueType: fieldindex.TypeNum, Storage: st}
	}
	const f1 = "00000000-0000-4000-8000-000000000001"
	const f2 = "00000000-0000-4000-8000-000000000002"
	eq := listFilter{prop: "p", op: "eq", values: []any{1.0}, idx: idx(f1, fieldindex.StorageSide)}
	lo := listFilter{prop: "p", op: "gte", values: []any{1.0}, idx: idx(f1, fieldindex.StorageSide)}
	hi := listFilter{prop: "p", op: "lt", values: []any{5.0}, idx: idx(f1, fieldindex.StorageSide)}
	in := listFilter{prop: "p", op: "in", values: []any{1.0, 2.0}, idx: idx(f1, fieldindex.StorageSide)}
	in1 := listFilter{prop: "p", op: "in", values: []any{1.0}, idx: idx(f1, fieldindex.StorageSide)}
	// TICK-1299: the shape of the dedupe and the driver's order, by operator.
	shapes := map[string]pipeline.DrivenShape{"in": pipeline.DrivenIn, "range": pipeline.DrivenRange}
	other := listFilter{prop: "q", op: "eq", values: []any{1.0}, idx: idx(f2, fieldindex.StorageSide)}
	fixed := listFilter{prop: "state", col: "state", op: "eq", values: []any{"new"}}
	slot := listFilter{prop: "p", op: "eq", values: []any{1.0}, idx: idx(f1, fieldindex.StorageSlot)}
	base := pipeline.ListQuery{BudgetCount: true}
	with := func(f func(*pipeline.ListQuery)) pipeline.ListQuery { q := base; f(&q); return q }
	for _, tc := range []struct {
		name    string
		filters []listFilter
		q       pipeline.ListQuery
		allRows bool
		win     *filterWindow
		want    bool
	}{
		{"in of one value", []listFilter{in1}, base, true, nil, true},
		{"eq and a range", []listFilter{lo, eq}, base, true, nil, true},
		{"eq", []listFilter{eq}, base, true, nil, true},
		{"in", []listFilter{in}, base, true, nil, true},
		{"range", []listFilter{lo, hi}, base, true, nil, true},
		{"all rows false", []listFilter{eq}, base, false, nil, false},
		{"two data filters", []listFilter{eq, other}, base, true, nil, false},
		{"data plus fixed column", []listFilter{eq, fixed}, base, true, nil, false},
		{"fixed column only", []listFilter{fixed}, base, true, nil, false},
		{"slot storage", []listFilter{slot}, base, true, nil, false},
		{"branches", []listFilter{eq}, with(func(q *pipeline.ListQuery) { q.Branches = []string{"a", "b"} }), true, nil, false},
		{"count drivers", []listFilter{eq}, with(func(q *pipeline.ListQuery) { q.CountDrivers = []pipeline.CountDriver{{From: "x", Key: "y"}} }), true, nil, false},
		// TICK-1099: an unsplit read's one empty driver is no driver.
		{"empty count driver", []listFilter{eq}, with(func(q *pipeline.ListQuery) { q.CountDrivers = []pipeline.CountDriver{{}} }), true, nil, true},
		{"union where", []listFilter{eq}, with(func(q *pipeline.ListQuery) { q.UnionWhere = "x" }), true, nil, false},
		{"not budgeted", []listFilter{eq}, with(func(q *pipeline.ListQuery) { q.BudgetCount = false }), true, nil, false},
		{"backfill window", []listFilter{eq}, base, true, &filterWindow{}, false},
		{"no filters", nil, base, true, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pl := &listPlan{filters: tc.filters, win: tc.win}
			got := pl.drivenCount(tc.q, tc.allRows, 4)
			if (got != nil) != tc.want {
				t.Fatalf("drivenCount = %+v, want set=%v", got, tc.want)
			}
			if got == nil {
				return
			}
			if got.Shape != shapes[tc.name] {
				t.Errorf("shape %d, want %d", got.Shape, shapes[tc.name])
			}
			// S3, S5: the driver reuses the EXISTS's own placeholders and operators.
			if got.Table != "rfv_num" || got.FieldArg != "$5::uuid" {
				t.Errorf("table %q field %q", got.Table, got.FieldArg)
			}
			if strings.ReplaceAll(got.DedupeCmp, "w.value", "v.value") != got.Cmp {
				t.Errorf("dedupe %q differs from %q", got.DedupeCmp, got.Cmp)
			}
			n := 0
			args := func(_ any, cast string) string { n++; return "$" + strconv.Itoa(5+n) + "::" + cast }
			if want := fieldCmps(tc.filters, "v.value", args); want != got.Cmp {
				t.Errorf("cmp %q, D7 renders %q", got.Cmp, want)
			}
		})
	}
}

// TICK-1310: a list with no filter at all records the same A4-5 phases into
// nava_records_list_no_data_filter_seconds, with the data-filter buckets and
// labels, nothing into the data-filter histogram, and never a slow line.
func TestNoDataFilterObservations(t *testing.T) {
	reg := prometheus.NewRegistry()
	reader, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo(), otelprom.WithoutTargetInfo())
	if err != nil {
		t.Fatal(err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	hist, err := newDataFilterHistogram(mp)
	if err != nil {
		t.Fatal(err)
	}
	noHist, err := newNoDataFilterHistogram(mp)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	zero := time.Duration(0)
	h := &handlers{listDataFilter: hist, listNoDataFilter: noHist, slowListAfter: &zero,
		log: slog.New(slog.NewJSONHandler(&logs, nil))}
	h.observeDataFilterList(t.Context(), time.Second, &dataFilterList{
		noFilter: true, rowACL: true, page: 30 * time.Millisecond, countDur: 20 * time.Millisecond, counted: true})
	mfs, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	if len(mfs) != 1 || mfs[0].GetName() != "nava_records_list_no_data_filter_seconds" {
		names := make([]string, 0, len(mfs))
		for _, mf := range mfs {
			names = append(names, mf.GetName())
		}
		t.Fatalf("instruments %v, want only nava_records_list_no_data_filter_seconds", names)
	}
	var phases []string
	for _, m := range mfs[0].GetMetric() {
		var labels []string
		for _, l := range m.GetLabel() {
			labels = append(labels, l.GetName())
			if l.GetName() == "phase" {
				phases = append(phases, l.GetValue())
			}
			if l.GetName() == "row_acl" && l.GetValue() != "true" {
				t.Errorf("row_acl %q, want true", l.GetValue())
			}
		}
		if !slices.Equal(labels, []string{"phase", "row_acl"}) {
			t.Errorf("labels %v, want phase and row_acl only", labels)
		}
		var edges []float64
		for _, b := range m.GetHistogram().GetBucket() {
			edges = append(edges, b.GetUpperBound())
		}
		if !slices.Equal(edges, dataFilterBuckets()) {
			t.Errorf("bucket edges %v, want the data-filter ones %v", edges, dataFilterBuckets())
		}
	}
	slices.Sort(phases)
	if want := []string{"count", "page", "request"}; !slices.Equal(phases, want) {
		t.Errorf("phases %v, want %v", phases, want)
	}
	if logs.Len() != 0 {
		t.Errorf("a list with no filter wrote a log line: %s", logs.String())
	}
}

// ADR-006-A6 A6-7: every list whose count was started beside its page adds
// one to nava_records_list_count_path_total under the path it took, labelled
// by path alone (no tenant, field or value label, A2-7); a list with no side
// count adds nothing.
func TestCountPathCounter(t *testing.T) {
	reg := prometheus.NewRegistry()
	reader, err := otelprom.New(otelprom.WithRegisterer(reg), otelprom.WithoutScopeInfo(), otelprom.WithoutTargetInfo())
	if err != nil {
		t.Fatal(err)
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = mp.Shutdown(context.Background()) })
	c, err := newCountPathCounter(mp)
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers{listCountPath: c}
	for _, p := range []pipeline.CountPath{pipeline.CountPathLeg, pipeline.CountPathLeg, pipeline.CountPathFallback, pipeline.CountPathCancelled, ""} {
		h.observeCountPath(t.Context(), &pipeline.ListPage{CountPath: p})
	}
	h.observeCountPath(t.Context(), nil) // a failed list
	(&handlers{}).observeCountPath(t.Context(), &pipeline.ListPage{CountPath: pipeline.CountPathLeg})

	mfs, err := reg.Gather()
	if err != nil || len(mfs) != 1 {
		t.Fatalf("gather: %v, %d families, want 1", err, len(mfs))
	}
	if got := mfs[0].GetName(); got != "nava_records_list_count_path_total" {
		t.Errorf("exported name %q, want nava_records_list_count_path_total", got)
	}
	got := map[string]float64{}
	for _, m := range mfs[0].GetMetric() {
		if len(m.GetLabel()) != 1 || m.GetLabel()[0].GetName() != "path" {
			t.Errorf("labels %v, want path only", m.GetLabel())
			continue
		}
		got[m.GetLabel()[0].GetValue()] = m.GetCounter().GetValue()
	}
	if want := map[string]float64{"leg": 2, "fallback": 1, "cancelled": 1}; !maps.Equal(got, want) {
		t.Errorf("counts %v, want %v", got, want)
	}
}
