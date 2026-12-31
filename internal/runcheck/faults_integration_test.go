//go:build integration

package runcheck_test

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
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/runchecktest"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/temporalstatus"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// runsFunc is a runcheck.Runs.
type runsFunc func(ctx context.Context, run uuid.UUID) (runcheck.Answer, error)

func (f runsFunc) Status(ctx context.Context, run uuid.UUID) (runcheck.Answer, error) {
	return f(ctx, run)
}

// ownPool is a worker pool of this test's own, which it may close to lose the
// database.
func (e itEnv) ownPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.NewWithConfig(context.Background(), e.worker.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// hide makes every statement on table fail until the returned func, or the end
// of the test, brings it back.
func (e itEnv) hide(t *testing.T, table string) (restore func()) {
	t.Helper()
	name, away := pgx.Identifier{table}.Sanitize(), pgx.Identifier{table + "_away"}.Sanitize()
	e.exec(t, "ALTER TABLE "+name+" RENAME TO "+away)
	hidden := true
	restore = func() {
		if hidden {
			hidden = false
			e.exec(t, "ALTER TABLE "+away+" RENAME TO "+name)
		}
	}
	t.Cleanup(restore)
	return restore
}

// A check that loses the database, the port or its time in any phase returns
// an error, so that its activity is retried, and leaves the run as it was.
func TestACheckThatFailsLeavesTheRun(t *testing.T) {
	e := migrated(t)
	portErr := errors.New("the port failed")
	for name, tc := range map[string]struct {
		early bool // lose the database before the page is read
		// status replies, and may first break something.
		status  func(t *testing.T, lose, cancel func()) (runcheck.Answer, error)
		is      error
		message string
		asked   int
	}{
		"the page cannot be read": {early: true, message: "find the runs to ask about"},
		"the port fails": {status: func(*testing.T, func(), func()) (runcheck.Answer, error) {
			return runcheck.Answer{}, portErr
		}, is: portErr, message: "ask about a run"},
		"the close cannot be written": {status: func(_ *testing.T, lose, _ func()) (runcheck.Answer, error) {
			lose()
			return runcheck.Answer{Status: runcheck.Stopped}, nil
		}, message: "close a run", asked: 1},
		"the saved step cannot be read": {status: func(t *testing.T, _, _ func()) (runcheck.Answer, error) {
			e.hide(t, "workflow_definition_versions")
			return runcheck.Answer{Status: runcheck.Failed}, nil
		}, message: "close a run", asked: 1},
		"the flag cannot be written": {status: func(_ *testing.T, lose, _ func()) (runcheck.Answer, error) {
			lose()
			return runcheck.Answer{Status: runcheck.Running, WorkflowTaskAttempt: 6}, nil
		}, message: "flag a run", asked: 1},
		"the flagged runs cannot be counted": {status: func(_ *testing.T, lose, _ func()) (runcheck.Answer, error) {
			lose()
			return runcheck.Answer{}, runcheck.ErrRunNotFound
		}, message: "count the runs"},
		"the activity is cancelled between two runs": {status: func(_ *testing.T, _, cancel func()) (runcheck.Answer, error) {
			cancel()
			return runcheck.Answer{Reason: "Canceled"}, nil
		}, is: context.Canceled, message: "canceled", asked: 1},
	} {
		t.Run(name, func(t *testing.T) {
			tenant := e.newTenant(t)
			runs := []uuid.UUID{e.stale(t, tenant), e.stale(t, tenant)}
			pool := e.ownPool(t)
			if tc.early {
				pool.Close()
			}
			ctx, cancel := context.WithCancel(workerguard.ContextWithTenant(context.Background(), tenant))
			defer cancel()
			calls := 0
			c := &runcheck.Checker{Pool: pool, Runs: runsFunc(func(context.Context, uuid.UUID) (runcheck.Answer, error) {
				if calls++; calls > 1 { // only after a run that was purged
					return runcheck.Answer{}, runcheck.ErrRunNotFound
				}
				return tc.status(t, pool.Close, cancel)
			})}
			res, err := c.Check(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.message) || (tc.is != nil && !errors.Is(err, tc.is)) {
				t.Errorf("error %v, want one that says %q", err, tc.message)
			}
			if res.Asked != tc.asked || res.Closed != 0 || res.Flagged != 0 {
				t.Errorf("result %+v, want %d asked and nothing changed", res, tc.asked)
			}
			for _, run := range runs {
				if got := e.state(t, run); got != (state{}) {
					t.Errorf("run %+v, want it as it was", got)
				}
			}
		})
	}
}

// A run that is purged after the page was read is no error and is not counted.
func TestARunPurgedMeanwhileIsSkipped(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	purged, other := e.stale(t, tenant), e.stale(t, tenant)
	c := &runcheck.Checker{Pool: e.worker, Runs: runsFunc(func(_ context.Context, run uuid.UUID) (runcheck.Answer, error) {
		if run == purged {
			return runcheck.Answer{}, runcheck.ErrRunNotFound
		}
		return runcheck.Answer{Status: runcheck.Stopped}, nil
	})}
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1, Closed: 1}) {
		t.Errorf("result %+v, want the other run asked about and closed", res)
	}
	if got := e.state(t, other); got != (state{closed: true, outcome: "stopped"}) {
		t.Errorf("the other run %+v", got)
	}
}

// Both activities return the database's error, so Temporal retries them, count
// a failed check, and log only the error's code. Once the database is well
// again, Book books the next check one interval ahead.
func TestTheActivitiesReportAFailure(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	reader := sdkmetric.NewManualReader()
	m, err := runcheck.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	acts := &runcheck.Activities{Pool: e.worker, Interval: 15 * time.Minute, Metrics: m, Log: slog.New(slog.NewJSONHandler(&log, nil))}
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: workerguard.ContextWithTenant(context.Background(), tenant)})
	env.RegisterActivity(acts.Book)
	env.RegisterActivity(acts.Check)

	restore := e.hide(t, "outbox")
	for message, act := range map[string]func(context.Context) error{
		"run check: booking the next check failed": acts.Book, "run check failed": acts.Check,
	} {
		log.Reset()
		if _, err := env.ExecuteActivity(act); err == nil {
			t.Errorf("%s: no error", message)
		}
		if got := log.String(); !strings.Contains(got, `"msg":"`+message+`"`) || !strings.Contains(got, `"reason":"SQLSTATE 42P01"`) ||
			!strings.Contains(got, `"workflow_id"`) || strings.Contains(got, "does not exist") {
			t.Errorf("log %s\nwant %q with the SQLSTATE and without the database's text", got, message)
		}
	}
	if n := failures(t, reader); n != 1 {
		t.Errorf("%d failed checks counted, want 1", n)
	}

	restore()
	if _, err := env.ExecuteActivity(acts.Book); err != nil {
		t.Fatal(err)
	}
	var booked, inTime int
	if err := e.super.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE available_at > now() AND available_at <= now() + interval '15 minutes')
		FROM outbox WHERE tenant_id = $1 AND kind = 'run.check'`, tenant).Scan(&booked, &inTime); err != nil {
		t.Fatal(err)
	}
	if booked != 1 || inTime != 1 {
		t.Errorf("%d checks booked, %d of them within the interval; want 1 and 1", booked, inTime)
	}
}

func failures(t *testing.T, r *sdkmetric.ManualReader) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := r.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	var n int64
	for _, sm := range rm.ScopeMetrics {
		for _, x := range sm.Metrics {
			if d, ok := x.Data.(metricdata.Sum[int64]); ok && x.Name == runcheck.FailuresMetric {
				for _, p := range d.DataPoints {
					n += p.Value
				}
			}
		}
	}
	return n
}

// Without a tenant EnsureChain books nothing and fails, and so does the
// publish or the switch-on whose transaction it is in.
func TestEnsureChainNeedsATenant(t *testing.T) {
	e := migrated(t)
	err := pgx.BeginFunc(context.Background(), e.app, func(tx pgx.Tx) error {
		return runcheck.EnsureChain(context.Background(), tx)
	})
	if !errors.Is(err, outbox.ErrInvalidEntry) {
		t.Errorf("%v, want ErrInvalidEntry", err)
	}
}

// Without the run's row the port asks Temporal nothing: a database that is
// away is an error, never "Temporal does not know the run".
func TestThePortNeedsTheRunsRow(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	run := e.newRun(t, tenant, outbox.InterpreterKind)
	pool := e.ownPool(t)
	pool.Close()
	f := &runchecktest.Frontend{}
	got, err := (temporalstatus.Runs{Pool: pool, Client: runchecktest.Dial(t, f)}).Status(workerguard.ContextWithTenant(context.Background(), tenant), run)
	if err == nil || errors.Is(err, runcheck.ErrRunNotFound) || got != (runcheck.Answer{}) {
		t.Errorf("%+v, %v; want an error that is not ErrRunNotFound", got, err)
	}
	if n := len(f.Asks()); n != 0 {
		t.Errorf("%d questions, want none", n)
	}
}
