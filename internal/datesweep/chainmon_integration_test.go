//go:build integration

package datesweep_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep/chainmon"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// headOf gives tenant a chain whose next run is due at offset from now
// (a Postgres interval); "" ends the chain.
func headOf(t *testing.T, e itEnv, f tenantFx, offset string) {
	t.Helper()
	publishDue(t, e, f, "P0D", "", nil)
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}
	if offset == "" {
		mustExec(t, e.super, `UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`, f.id)
		return
	}
	mustExec(t, e.super, `UPDATE date_sweep_head SET next_at = now() + $2::interval WHERE tenant_id = $1`, f.id, offset)
}

// CI-14, level "dead-chain gauge": two dead tenants read 2, with a log line
// each naming the tenant; a live chain, an ended one and no head read 0.
// The other tenants of the shared database are parked first.
func TestCI14DeadChainGauge(t *testing.T) {
	e := migrated(t)
	mustExec(t, e.super, `UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL`)
	reader := sdkmetric.NewManualReader()
	var buf bytes.Buffer
	m, err := chainmon.NewMonitor(e.purge, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)), slog.New(slog.NewTextHandler(&buf, nil)), 0)
	if err != nil {
		t.Fatal(err)
	}
	read := func() int64 {
		t.Helper()
		if err := m.Once(context.Background()); err != nil {
			t.Fatal(err)
		}
		n, ok := m.Value()
		if !ok {
			t.Fatal("gauge withdrawn after a successful read")
		}
		return n
	}

	live, ended := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	newTenant(t, e, "UTC") // a tenant with no head
	headOf(t, e, live, "-9 minutes")
	headOf(t, e, ended, "")
	if n := read(); n != 0 {
		t.Fatalf("a live chain, an ended one and no head: gauge %d, want 0", n)
	}

	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	headOf(t, e, a, "-11 minutes")
	headOf(t, e, b, "-3 hours")
	buf.Reset()
	if n := read(); n != 2 {
		t.Fatalf("two dead tenants: gauge %d, want 2", n)
	}
	for _, id := range []uuid.UUID{a.id, b.id} {
		if !strings.Contains(buf.String(), "date sweep chain dead") || !strings.Contains(buf.String(), id.String()) {
			t.Errorf("no log line names tenant %s:\n%s", id, buf.String())
		}
	}
	if strings.Contains(buf.String(), live.id.String()) {
		t.Errorf("the live tenant is on a dead-chain line:\n%s", buf.String())
	}
	// The gauge and the restart route agree: a restart of a dead chain works.
	if _, err := restart(e, a.id); err != nil {
		t.Fatalf("restart of a chain the gauge counts: %v", err)
	}
	if n := read(); n != 1 {
		t.Errorf("after one restart: gauge %d, want 1", n)
	}

	// A failed read withdraws the gauge.
	failing, err := chainmon.NewMonitor(failedQuerier{}, sdkmetric.NewMeterProvider(), slog.New(slog.DiscardHandler), 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := failing.Once(context.Background()); err == nil {
		t.Fatal("a failed read returned nil")
	}
	if _, ok := failing.Value(); ok {
		t.Error("the gauge is still reported after a failed read")
	}
}

// CI-14, level "stuck gauge": every record of a definition fails while Book
// works, and last_completed_at is four hours back: the gauge is above 10,800.
func TestCI14StuckGauge(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	mustExec(t, e.super, `UPDATE date_sweep_state SET last_completed_at = now() - interval '4 hours' WHERE definition_id = $1`, d.id)
	if err := ensureChain(e, f.id); err != nil {
		t.Fatal(err)
	}

	reader := sdkmetric.NewManualReader()
	m, err := datesweep.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	acts := &datesweep.Activities{Pool: e.worker, Records: failingRecords{}, Metrics: m, Log: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return at("2027-03-31") }}
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: asTenant(f.id)})
	env.RegisterActivityWithOptions(acts.Sweep, activity.RegisterOptions{Name: datesweep.SweepActivity})
	if _, err := env.ExecuteActivity(datesweep.SweepActivity); err != nil {
		t.Fatalf("a sweep whose records fail still completes: %v", err)
	}
	// Booking works: the chain's next run is booked.
	if err := datesweep.Book(asTenant(f.id), e.worker, *readHead(t, e, f.id).next); err != nil {
		t.Fatalf("Book while records fail: %v", err)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var got float64
	for _, sm := range rm.ScopeMetrics {
		for _, mm := range sm.Metrics {
			if g, ok := mm.Data.(metricdata.Gauge[float64]); ok && mm.Name == datesweep.OldestCompletedMetric && len(g.DataPoints) == 1 {
				got = g.DataPoints[0].Value
			}
		}
	}
	if got <= 10800 {
		t.Errorf("gauge %v s, want above 10800 (DateSweepStuck)", got)
	}
	if recordsCompleted(t, e, d.id) {
		t.Error("a sweep whose records all fail moved last_completed_at")
	}
}

func recordsCompleted(t *testing.T, e itEnv, def uuid.UUID) bool {
	t.Helper()
	return count(t, e.super, `SELECT count(*) FROM date_sweep_state WHERE definition_id = $1 AND last_completed_at > now() - interval '1 hour'`, def) > 0
}

// failingRecords is a Records port whose every read fails, so each record
// fails while booking, which does not use it, works.
type failingRecords struct{}

func (failingRecords) Effective(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (map[string]any, bool, error) {
	return nil, false, errors.New("read refused")
}

func (failingRecords) AuditSuppressed(context.Context, pgx.Tx, cascade.Claim) error {
	return errors.New("audit refused")
}

// failedQuerier fails every read.
type failedQuerier struct{}

func (failedQuerier) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("connection refused")
}
