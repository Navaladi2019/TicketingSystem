package runcheck

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// points is every point of the metrics by name and outcome.
func points(t *testing.T, r *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			var ps []metricdata.DataPoint[int64]
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				ps = d.DataPoints
			case metricdata.Gauge[int64]:
				ps = d.DataPoints
			}
			for _, p := range ps {
				name := m.Name
				for _, kv := range p.Attributes.ToSlice() {
					name += " " + string(kv.Key) + "=" + kv.Value.AsString()
				}
				out[name] = p.Value
			}
		}
	}
	return out
}

// Every series exists at 0 before the first check, so an alert sees the first
// increase, and none carries a tenant.
func TestMetrics(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 0, 0, 0, time.UTC)
	r := sdkmetric.NewManualReader()
	m, err := newMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(r)), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{NeedAttentionMetric: 0, NoAnswerMetric: 0, FailuresMetric: 0, AgentFailedMetric: 0,
		ClosedMetric + " outcome=completed": 0, ClosedMetric + " outcome=failed": 0,
		ClosedMetric + " outcome=stopped": 0, ClosedMetric + " outcome=not_recorded": 0}
	compare := func(when string) {
		t.Helper()
		got := points(t, r)
		for k, v := range want {
			if g, ok := got[k]; !ok || g != v {
				t.Errorf("%s: %s = %d (reported %v), want %d", when, k, g, ok, v)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: series %v, want exactly %v", when, got, want)
		}
	}
	compare("before the first check")

	ctx, a, b := context.Background(), uuid.New(), uuid.New()
	m.checked(ctx, a, 2, nil)
	now = now.Add(time.Hour)
	m.checked(ctx, b, 1, nil)
	m.checked(ctx, b, 0, errors.New("connection lost")) // keeps b's 1
	m.closed(ctx, stopped)
	m.noAnswer(ctx)
	m.agentFailed(ctx)
	want[AgentFailedMetric] = 1
	want[NeedAttentionMetric], want[FailuresMetric], want[NoAnswerMetric], want[ClosedMetric+" outcome=stopped"] = 3, 1, 1, 1
	compare("after two tenants")

	now = now.Add(time.Hour + time.Second) // a was checked over 2 hours ago
	want[NeedAttentionMetric] = 1
	compare("two hours later")

	var none *Metrics
	none.checked(ctx, a, 1, nil)
	none.closed(ctx, failed)
	none.noAnswer(ctx)
}
