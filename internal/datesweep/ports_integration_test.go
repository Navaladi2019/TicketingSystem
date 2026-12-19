//go:build integration

package datesweep_test

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

// EnqueueDateSweep's refusals and its idempotency, in the transaction a
// booking runs in.
func TestEnqueueDateSweep(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	inTenant := func(tenant uuid.UUID, fn func(tx pgx.Tx) error) error {
		return tenancy.InTenantTx(ctx, e.app, tenant, fn)
	}

	t.Run("no tenant in the transaction", func(t *testing.T) {
		tx, err := e.super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := outbox.EnqueueDateSweep(ctx, tx, 1); !errors.Is(err, outbox.ErrDateSweepHeadNotFound) {
			t.Errorf("no tenant: %v, want ErrDateSweepHeadNotFound", err)
		}
	})

	t.Run("no head", func(t *testing.T) {
		ten := newTenant(t, e, "UTC")
		err := inTenant(ten.id, func(tx pgx.Tx) error {
			_, err := outbox.EnqueueDateSweep(ctx, tx, 1)
			return err
		})
		if !errors.Is(err, outbox.ErrDateSweepHeadNotFound) {
			t.Errorf("no head row: %v, want ErrDateSweepHeadNotFound", err)
		}
	})

	ten := newTenant(t, e, "UTC")
	publishDue(t, e, ten, "P0D", "", nil)
	if err := ensureChain(e, ten.id); err != nil {
		t.Fatal(err)
	}
	h := readHead(t, e, ten.id)

	t.Run("version mismatch", func(t *testing.T) {
		for _, v := range []int64{h.version - 1, h.version + 1} {
			if v < 1 {
				continue
			}
			err := inTenant(ten.id, func(tx pgx.Tx) error {
				_, err := outbox.EnqueueDateSweep(ctx, tx, v)
				return err
			})
			if !errors.Is(err, outbox.ErrVersionMismatch) {
				t.Errorf("head at %d, given %d: %v, want ErrVersionMismatch", h.version, v, err)
			}
		}
	})

	t.Run("a second enqueue at the version returns the first row", func(t *testing.T) {
		var got uuid.UUID
		err := inTenant(ten.id, func(tx pgx.Tx) error {
			var err error
			got, err = outbox.EnqueueDateSweep(ctx, tx, h.version, outbox.DateSweepDelay(time.Minute))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != *h.next || pending(t, e, ten.id) != 1 {
			t.Errorf("second enqueue at version %d = %s with %d pending, want the head's %s and one row",
				h.version, got, pending(t, e, ten.id), *h.next)
		}
	})
}

// recordports.DateSweepRecords is the port the worker gives the sweep: it
// reads a record's effective values in the sweep's transaction, reports a
// record the tenant does not have (another tenant's included) as not found,
// and audits a suppressed start.
func TestDateSweepRecordsPort(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	d := publishDue(t, e, a, "P0D", "", nil)
	ra := create(t, e, a, map[string]any{"end_date": "2027-03-31"})
	rb := create(t, e, b, map[string]any{"end_date": "2027-03-31"})
	port := recordports.DateSweepRecords{}

	err := tenancy.InTenantTx(ctx, e.worker, a.id, func(tx pgx.Tx) error {
		values, found, err := port.Effective(ctx, tx, a.id, ra)
		if err != nil || !found || values["end_date"] != "2027-03-31" {
			t.Errorf("Effective(own record) = %v, %v, %v; want its end_date", values, found, err)
		}
		for name, id := range map[string]uuid.UUID{"missing": uuid.New(), "tenant B's": rb} {
			if values, found, err := port.Effective(ctx, tx, a.id, id); err != nil || found || values != nil {
				t.Errorf("Effective(%s record) = %v, %v, %v; want not found", name, values, found, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A start already claimed under the record's origin is claimed again:
	// the second claim is the suppressed one the port audits.
	before := count(t, e.super, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'cascade_cycle'`, a.id)
	err = tenancy.InTenantTx(ctx, e.worker, a.id, func(tx pgx.Tx) error {
		k := cascade.Key{RecordID: ra, DefinitionID: d.id}
		if _, claimed, err := cascade.ClaimStart(ctx, tx, k); err != nil || !claimed {
			t.Fatalf("first claim: %v, claimed %v", err, claimed)
		}
		c, claimed, err := cascade.ClaimStart(ctx, tx, k)
		if err != nil || claimed {
			t.Fatalf("second claim: %v, claimed %v; want unclaimed", err, claimed)
		}
		if err := port.AuditSuppressed(ctx, tx, c); err != nil {
			return err
		}
		// A claim that holds its key is not a suppressed start.
		if err := port.AuditSuppressed(ctx, tx, cascade.Claim{}); !errors.Is(err, cascade.ErrInvalidKey) {
			t.Errorf("AuditSuppressed(no claim) = %v, want ErrInvalidKey", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.super, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'cascade_cycle'`, a.id); n != before+1 {
		t.Errorf("%d cascade_cycle entries, want %d", n, before+1)
	}
}

// The Book activity as the worker runs it, inside the workflow: a tenant
// with no head fails without a retry as ErrTypeHeadNotFound, and logs the
// failure with no record data; with no Interval set the next run is booked
// an hour on.
func TestBookActivity(t *testing.T) {
	e := migrated(t)
	run := func(t *testing.T, tenant, o uuid.UUID, acts *datesweep.Activities) error {
		t.Helper()
		var s testsuite.WorkflowTestSuite
		env := s.NewTestWorkflowEnvironment()
		env.SetWorkerOptions(worker.Options{BackgroundActivityContext: asTenant(tenant)})
		env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "t:" + tenant.String() + ":date.sweep:" + o.String()})
		datesweep.RegisterWorkflow(env)
		acts.Register(env)
		env.ExecuteWorkflow(datesweep.WorkflowType, outbox.Delivery{OutboxID: o, KindVersion: 1, Payload: []byte(`{}`)})
		if !env.IsWorkflowCompleted() {
			t.Fatal("the workflow did not complete")
		}
		return env.GetWorkflowError()
	}

	t.Run("no head", func(t *testing.T) {
		ten := newTenant(t, e, "UTC")
		logs := &logBuffer{}
		err := run(t, ten.id, uuid.Must(uuid.NewV7()),
			&datesweep.Activities{Pool: e.worker, Records: recordports.DateSweepRecords{}, Log: logs.logger()})
		var app *temporal.ApplicationError
		if !errors.As(err, &app) || !app.NonRetryable() || app.Type() != datesweep.ErrTypeHeadNotFound {
			t.Fatalf("Book with no head = %v, want a non-retryable %s", err, datesweep.ErrTypeHeadNotFound)
		}
		if text := logs.text(); !strings.Contains(text, "booking the next run failed") || !strings.Contains(text, datesweep.ErrHeadNotFound.Error()) {
			t.Errorf("log %q, want the booking failure with its sentinel", text)
		}
	})

	t.Run("default interval", func(t *testing.T) {
		ten := newTenant(t, e, "UTC")
		publishDue(t, e, ten, "P0D", "", nil)
		if err := ensureChain(e, ten.id); err != nil {
			t.Fatal(err)
		}
		o := *readHead(t, e, ten.id).next
		dispatch(t, e, o)
		if err := run(t, ten.id, o, &datesweep.Activities{Pool: e.worker, Records: recordports.DateSweepRecords{}}); err != nil {
			t.Fatal(err)
		}
		h := readHead(t, e, ten.id)
		if h.next == nil || *h.next == o || h.nextAt == nil {
			t.Fatalf("head %+v, want the next run booked", h)
		}
		if in := time.Until(*h.nextAt); in < datesweep.DefaultInterval-5*time.Minute || in > datesweep.DefaultInterval {
			t.Errorf("next run in %v, want about %v", in, datesweep.DefaultInterval)
		}
	})
}

// A current version whose trigger the code cannot read (here: no field) is
// not swept and its swept_through stays, so the stuck-sweep alert reports
// it; the tenant's other date triggers are still swept.
func TestUnreadableTriggerIsNotSwept(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	ok := publishDue(t, e, f, "P0D", "", nil)
	// Saved first: the save's own check refuses the unreadable version too.
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	bad := dueDef{id: newWorkflowDefinition(t, e, f)}
	bad.version = publishVersion(t, superExec{e.super}, f, bad.id, 1, "date.due",
		`{"on": "date.due", "entity": "`+entityKey+`", "offset": "P0D"}`)
	mustExec(t, e.super, `INSERT INTO date_sweep_state (tenant_id, definition_id) VALUES ($1, $2)`, f.id, bad.id)
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, bad.version, r); n != 0 || sweptThrough(t, e, f, bad) != "" {
		t.Errorf("unreadable trigger: %d starts, swept_through %q; want none, unchanged", n, sweptThrough(t, e, f, bad))
	}
	if n := starts(t, e, ok.version, r); n != 1 || sweptThrough(t, e, f, ok) != "2027-03-31" {
		t.Errorf("readable trigger beside it: %d starts, swept_through %q; want 1, 2027-03-31", n, sweptThrough(t, e, f, ok))
	}
}

// A Sweep activity that fails returns the error and logs only its class; a
// lag that cannot be measured withdraws the gauge and logs the same way.
func TestSweepActivityFailure(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	closed, err := pgxpool.NewWithConfig(context.Background(), e.workerCfg.Copy())
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	m, err := datesweep.NewMetrics(sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	logs := &logBuffer{}
	acts := &datesweep.Activities{Pool: closed, Metrics: m, Log: logs.logger()} // no Records
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: asTenant(f.id)})
	env.RegisterActivityWithOptions(acts.Sweep, activity.RegisterOptions{Name: datesweep.SweepActivity})
	if _, err := env.ExecuteActivity(datesweep.SweepActivity); err == nil || !strings.Contains(err.Error(), datesweep.ErrNoRecords.Error()) {
		t.Fatalf("Sweep with no Records port = %v, want ErrNoRecords", err)
	}
	text := logs.text()
	for _, want := range []string{"date sweep failed", "date sweep lag not measured", datesweep.ErrNoRecords.Error()} {
		if !strings.Contains(text, want) {
			t.Errorf("log %q, want %q", text, want)
		}
	}
}

// EnsureChain in a transaction with no tenant refuses: the tenant is
// checked against the transaction's, never taken from the argument.
func TestEnsureChainNeedsATenantTransaction(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	ctx := context.Background()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := datesweep.EnsureChain(ctx, tx, f.id); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("EnsureChain with no tenant in tx = %v, want ErrNoTenant", err)
	}
}

// A record that fails with a database error is logged with the step and
// SQLSTATE only, never the database's message (which can quote a value);
// a Sweeper with no logger fails the same record silently.
func TestRecordFailureLogsSQLStateOnly(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	pgErr := &pgconn.PgError{Code: "40001", Message: "could not serialize: end_date 2027-03-31"}
	fail := func(id uuid.UUID) error {
		if id == r {
			return pgErr
		}
		return nil
	}
	logs := &logBuffer{}
	for _, log := range []*slog.Logger{logs.logger(), nil} {
		s := sweeper(e, at("2027-03-31"), log)
		datesweep.SetFailRecord(s, fail)
		res, err := s.Sweep(asTenant(f.id))
		if err != nil || res.Failed != 1 {
			t.Fatalf("logger %v: sweep %+v, %v; want one failed record", log != nil, res, err)
		}
	}
	text := logs.text()
	if !strings.Contains(text, `"reason":"injected: SQLSTATE 40001"`) || strings.Contains(text, "serialize") ||
		regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).MatchString(text) {
		t.Errorf("failure log %q, want reason \"injected: SQLSTATE 40001\" and no message or date", text)
	}
	if n := starts(t, e, d.version, r); n != 0 || sweptThrough(t, e, f, d) != "" {
		t.Errorf("failed record: %d starts, swept_through %q; want none, unchanged", n, sweptThrough(t, e, f, d))
	}
}
