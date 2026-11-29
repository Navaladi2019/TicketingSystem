package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// AC 1: the exporter names the one instrument
// nava_records_list_data_filter_seconds (no doubled unit suffix) with the nine
// A1-4 edges; the TICK-1008 alert reads le="0.35".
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
	if want := []float64{0.025, 0.05, 0.1, 0.15, 0.25, 0.35, 0.5, 1, 2}; !slices.Equal(edges, want) {
		t.Errorf("bucket edges %v, want %v", edges, want)
	}
	var labels []string
	for _, l := range m[0].GetLabel() {
		labels = append(labels, l.GetName()+"="+l.GetValue())
	}
	if !slices.Equal(labels, []string{"row_acl=true"}) {
		t.Errorf("labels %v, want only row_acl=true", labels)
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
		{"legacy scan", listPlan{filters: []listFilter{{prop: "a", op: "eq", legacy: true}}}, true},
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

	t.Run("over 350 ms: one line with the six attributes", func(t *testing.T) {
		lines := slowLines(t, nil, 351*time.Millisecond, l)
		if len(lines) != 1 {
			t.Fatalf("%d lines, want 1", len(lines))
		}
		got := lines[0]
		if got["level"] != "WARN" || got["msg"] != "records list slow" {
			t.Errorf("level %v msg %v, want WARN records list slow", got["level"], got["msg"])
		}
		if want := []string{"count", "duration_ms", "entity_definition_id", "op", "row_acl", "tenant_id"}; !slices.Equal(keysOf(got), want) {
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
		if want := []string{"duration_ms", "entity_definition_id", "op", "row_acl", "tenant_id"}; !slices.Equal(keysOf(lines[0]), want) {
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
