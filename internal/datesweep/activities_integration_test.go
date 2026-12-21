//go:build integration

package datesweep_test

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

// The Sweep activity as the worker runs it: the tenant from the guard's
// context, heartbeats with no details, the gauge measured at the end of the
// run, the counters, and no date in any log line.
func TestSweepActivity(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	for range 3 {
		create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	}
	reader := sdkmetric.NewManualReader()
	m, err := datesweep.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	acts := &datesweep.Activities{Pool: e.worker, Records: recordports.DateSweepRecords{}, Metrics: m, Log: logs.logger(), Now: func() time.Time { return at("2027-03-31") }}
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: asTenant(f.id)})
	heartbeats, withDetails := 0, 0
	env.SetOnActivityHeartbeatListener(func(_ *activity.Info, details converter.EncodedValues) {
		heartbeats++
		if details != nil && details.HasValues() {
			withDetails++
		}
	})
	env.RegisterActivityWithOptions(acts.Sweep, activity.RegisterOptions{Name: datesweep.SweepActivity})
	if _, err := env.ExecuteActivity(datesweep.SweepActivity); err != nil {
		t.Fatal(err)
	}
	if heartbeats == 0 || withDetails != 0 {
		t.Errorf("%d heartbeats, %d with details; want some, none with details", heartbeats, withDetails)
	}
	if n := starts(t, e, d.version, uuid.Nil); n != 3 {
		t.Errorf("%d starts, want 3", n)
	}
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, mm := range sm.Metrics {
			found[mm.Name] = true
			if g, ok := mm.Data.(metricdata.Gauge[float64]); ok && mm.Name == datesweep.OldestCompletedMetric {
				if len(g.DataPoints) != 1 || g.DataPoints[0].Value > 60 {
					t.Errorf("gauge %+v, want one point under a minute (just completed)", g.DataPoints)
				}
			}
		}
	}
	for _, name := range []string{datesweep.OldestCompletedMetric, datesweep.FiredMetric, datesweep.RecordFailuresMetric} {
		if !found[name] {
			t.Errorf("metric %s not reported", name)
		}
	}
	if regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).MatchString(logs.text()) {
		t.Errorf("a log line carries a date:\n%s", logs.text())
	}
}

// The Book activity takes its run from the workflow id: an id that is not a
// date.sweep run's fails without a retry, and the failure carries no text
// the guard would have to withhold beyond its type.
func TestBookActivityNeedsARun(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	acts := &datesweep.Activities{Pool: e.worker, Records: recordports.DateSweepRecords{}}
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: asTenant(f.id)})
	env.RegisterActivityWithOptions(acts.Book, activity.RegisterOptions{Name: datesweep.BookActivity})
	_, err := env.ExecuteActivity(datesweep.BookActivity)
	var app *temporal.ApplicationError
	if !errors.As(err, &app) || !app.NonRetryable() || app.Type() != datesweep.ErrTypeNoRun {
		t.Fatalf("Book with no run = %v, want a non-retryable %s", err, datesweep.ErrTypeNoRun)
	}
}
