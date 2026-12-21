package datesweep

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func collect(t *testing.T, r *sdkmetric.ManualReader) map[string]metricdata.Aggregation {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]metricdata.Aggregation{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = m.Data
		}
	}
	return out
}

// gauge is the oldest-completed gauge's one point, and whether it has one.
func gauge(t *testing.T, r *sdkmetric.ManualReader) (float64, bool) {
	t.Helper()
	g, ok := collect(t, r)[OldestCompletedMetric].(metricdata.Gauge[float64])
	if !ok || len(g.DataPoints) == 0 {
		return 0, false
	}
	if len(g.DataPoints) != 1 || g.DataPoints[0].Attributes.Len() != 0 {
		t.Fatalf("gauge points %+v, want one with no attributes (no tenant label)", g.DataPoints)
	}
	return g.DataPoints[0].Value, true
}

// date_sweep_oldest_completed_seconds: the highest age, over the tenants
// this worker swept in the last 2 hours, of each one's oldest
// last_completed_at as measured at the end of its run; 0 with none; withdrawn
// while a read fails.
func TestOldestCompletedGauge(t *testing.T) {
	now := time.Date(2027, 3, 31, 12, 0, 0, 0, time.UTC)
	r := sdkmetric.NewManualReader()
	m, err := newMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(r)), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := gauge(t, r); !ok || v != 0 {
		t.Fatalf("no tenant swept: %v, %v; want 0", v, ok)
	}
	a, b := uuid.New(), uuid.New()
	m.observeCompleted(a, now.Add(-30*time.Minute), true, nil)
	m.observeCompleted(b, now.Add(-4*time.Hour), true, nil)
	if v, ok := gauge(t, r); !ok || v != (4*time.Hour).Seconds() {
		t.Errorf("two tenants: %v, %v; want %v (the older)", v, ok, (4 * time.Hour).Seconds())
	}
	// It keeps aging between runs.
	now = now.Add(time.Hour)
	if v, _ := gauge(t, r); v != (5 * time.Hour).Seconds() {
		t.Errorf("an hour later: %v, want %v", v, (5 * time.Hour).Seconds())
	}
	// A failed read withdraws the gauge until that tenant reads again.
	m.observeCompleted(a, time.Time{}, false, errors.New("connection lost"))
	if v, ok := gauge(t, r); ok {
		t.Errorf("after a failed read: %v, want no point", v)
	}
	m.observeCompleted(a, now.Add(-time.Minute), true, nil)
	if _, ok := gauge(t, r); !ok {
		t.Error("after the next good read: no point")
	}
	// A tenant not swept for more than 2 hours drops out.
	now = now.Add(2*time.Hour + time.Second)
	if v, ok := gauge(t, r); !ok || v != 0 {
		t.Errorf("both tenants swept over 2 hours ago: %v, %v; want 0", v, ok)
	}
	// A tenant with no state rows has nothing to report.
	m.observeCompleted(b, time.Time{}, false, nil)
	if v, _ := gauge(t, r); v != 0 {
		t.Errorf("a tenant with no definition: %v, want 0", v)
	}
}

// The counters carry no tenant, start at 0 for every outcome, and count.
func TestSweepCounters(t *testing.T) {
	r := sdkmetric.NewManualReader()
	m, err := NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(r)))
	if err != nil {
		t.Fatal(err)
	}
	m.fired(context.Background(), Started)
	m.fired(context.Background(), Started)
	m.fired(context.Background(), Skipped)
	m.recordFailed(context.Background())
	data := collect(t, r)
	fired, ok := data[FiredMetric].(metricdata.Sum[int64])
	if !ok {
		t.Fatalf("%s: %T", FiredMetric, data[FiredMetric])
	}
	got := map[string]int64{}
	for _, p := range fired.DataPoints {
		if p.Attributes.Len() != 1 {
			t.Errorf("attributes %v, want outcome only", p.Attributes.ToSlice())
		}
		o, _ := p.Attributes.Value("outcome")
		got[o.AsString()] = p.Value
	}
	if want := map[string]int64{"started": 2, "skipped": 1, "refused": 0}; len(got) != 3 ||
		got["started"] != want["started"] || got["skipped"] != want["skipped"] || got["refused"] != 0 {
		t.Errorf("fired %v, want %v", got, want)
	}
	f, ok := data[RecordFailuresMetric].(metricdata.Sum[int64])
	if !ok || len(f.DataPoints) != 1 || f.DataPoints[0].Value != 1 || f.DataPoints[0].Attributes.Len() != 0 {
		t.Errorf("%s: %+v, want one point of 1 with no attributes", RecordFailuresMetric, data[RecordFailuresMetric])
	}
	for name := range data {
		if strings.Contains(name, "tenant") {
			t.Errorf("metric %s names a tenant", name)
		}
	}
	var nilM *Metrics
	nilM.fired(context.Background(), Started)
	nilM.recordFailed(context.Background())
	nilM.observeCompleted(uuid.New(), time.Now(), true, nil)
}
