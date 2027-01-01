//go:build integration

// Booking a retry (ADR-024 D9, TICK-1968): cascade.ClaimRetryStart and
// outbox.EnqueueRetryStart as nava_app under RLS, then the real relay and the
// real interpreter on what they wrote.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
	"go.temporal.io/sdk/client"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/relay"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// defined gives r the definition and version that the relay and NextStep save.
func (r stepRun) defined(t *testing.T) stepRun {
	t.Helper()
	mustExec(t, r.e.super, `UPDATE workflow_ref SET definition_id = $2, definition_version_id = gen_random_uuid(),
		starter_version_ids = '{}', starter_step_ids = '{}' WHERE outbox_id = $1`, r.run, workflowDefinition(t, r.e, r.f))
	return r
}

// book claims and enqueues a retry of the run in one transaction of the tenant.
func book(e env, tenant, run uuid.UUID) (id uuid.UUID, c cascade.RetryClaim, err error) {
	ctx := context.Background()
	err = tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error {
		if c, err = cascade.ClaimRetryStart(ctx, tx, run); err != nil {
			return err
		}
		id, err = outbox.EnqueueRetryStart(ctx, tx, c)
		return err
	})
	return id, c, err
}

// booked is a retry of r that book wrote.
func (r stepRun) booked(t *testing.T) stepRun {
	t.Helper()
	next := r
	id, c, err := book(r.e, r.f.id, r.run)
	if err != nil {
		t.Fatalf("book a retry: %v", err)
	}
	next.run = id
	next.origin, _ = c.Causation()
	return next
}

// retryRows is how many rows of each table a booked retry adds to.
func (r stepRun) retryRows(t *testing.T) [4]int {
	t.Helper()
	var n [4]int
	for i, table := range []string{"outbox", "workflow_ref", "workflow_cause", "cascade_start"} {
		n[i] = count(t, r.e.super, "SELECT count(*) FROM "+table+" WHERE tenant_id = $1", r.f.id)
	}
	return n
}

// The rows of a retry: the start step (ADR-024-E3 E3-5), whose write key it
// uses, and what it copies from the failed run.
func TestRetryClaimRows(t *testing.T) {
	x := newRetryFixture(t)
	versions, steps := []uuid.UUID{uuid.New(), uuid.New()}, []uuid.UUID{uuid.New(), uuid.New()}
	for name, tc := range map[string]struct {
		walk, step, failed string
		// before is the start step of the failed run if that was a retry.
		before  string
		start   string
		sameKey bool // the key of the run that the failed run borrowed from
		chain   any  // SQL of the chain, nil for the two starters above
	}{
		"the failed walk saved nothing":         {walk: "pause", step: "pause", failed: "check", start: "check"},
		"the failed walk had saved":             {walk: "check", step: "ask", failed: "check", start: "ask"},
		"a write at the saved step failed":      {walk: "check", step: "apply", failed: "apply", start: "apply"},
		"the walk saved the step it began at":   {walk: "apply", step: "apply", failed: "apply", start: "apply"},
		"nothing was ever saved":                {failed: "begin", start: "begin"},
		"a retry that failed at the same step":  {walk: "apply", step: "apply", failed: "apply", before: "apply", start: "apply", sameKey: true},
		"a retry that failed at a later step":   {walk: "apply", step: "apply", failed: "apply", before: "ask", start: "apply"},
		"a retry whose failed walk had saved":   {walk: "check", step: "apply", failed: "check", before: "check", start: "apply"},
		"a chain that was not recorded":         {failed: "begin", start: "begin", chain: "NULL"},
		"a run that no other run's write began": {failed: "begin", start: "begin", chain: "'{}'"},
	} {
		t.Run(name, func(t *testing.T) {
			r := x.firstRun(t).defined(t)
			id := func(key string) any {
				if key == "" {
					return nil
				}
				return x.v.StepIDs[key]
			}
			keyRun := r.run
			var of, borrowed any
			if tc.before != "" {
				of, borrowed = uuid.New(), uuid.New()
				if tc.sameKey {
					keyRun = borrowed.(uuid.UUID)
				}
			}
			mustExec(t, x.e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'failed', failure_code = 'other', failed_step_id = $2, walk_step_id = $3, step_id = $4,
				retry_of = $5, write_key_run_id = $6, start_step_id = $7, starter_version_ids = $8, starter_step_ids = $9 WHERE outbox_id = $1`,
				r.run, id(tc.failed), id(tc.walk), id(tc.step), of, borrowed, id(tc.before), versions, steps)
			if sql, ok := tc.chain.(string); ok {
				mustExec(t, x.e.super, "UPDATE workflow_ref SET starter_version_ids = "+sql+", starter_step_ids = "+sql+" WHERE outbox_id = $1", r.run)
			}
			old, before := refRow(t, x.e, x.f.id, r.run), r.retryRows(t)

			retry := r.booked(t)
			if got, want := r.retryRows(t), [4]int{before[0] + 1, before[1] + 1, before[2] + 1, before[3] + 1}; got != want {
				t.Errorf("rows %v, want one more in each: %v", got, want)
			}
			row := refRow(t, x.e, x.f.id, retry.run)
			for col, want := range map[string]any{
				"retry_of": r.run.String(), "write_key_run_id": keyRun.String(), "start_step_id": x.v.StepIDs[tc.start].String(),
				"record_id": r.record.String(), "kind": outbox.InterpreterKind, "position_tracked": true, "step_id": nil, "closed_at": nil,
				"definition_id": old["definition_id"], "definition_version_id": old["definition_version_id"],
				"starter_version_ids": old["starter_version_ids"], "starter_step_ids": old["starter_step_ids"],
			} {
				if !reflect.DeepEqual(row[col], want) {
					t.Errorf("%s = %v, want %v", col, row[col], want)
				}
			}
			var payload map[string]string
			var raw []byte
			var origin, cause, claim uuid.UUID
			var depth int
			if err := x.e.super.QueryRow(t.Context(), `SELECT o.payload, o.causation_id, o.causation_depth + c.causation_depth, c.causation_origin_id, s.causation_origin_id
				FROM outbox o JOIN workflow_cause c ON c.outbox_id = o.id AND c.ref_outbox_id = o.id JOIN cascade_start s ON s.outbox_id = o.id
				WHERE o.id = $1`, retry.run).Scan(&raw, &origin, &depth, &cause, &claim); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatal(err)
			}
			if want := map[string]string{"record_id": r.record.String(), "definition_version_id": old["definition_version_id"].(string), "start_step": row["start_step_id"].(string)}; !reflect.DeepEqual(payload, want) {
				t.Errorf("payload %v, want %v", payload, want)
			}
			if depth != 0 || origin != retry.origin || cause != origin || claim != origin || origin == r.origin || origin == uuid.Nil {
				t.Errorf("origin %s, cause %s, claim %s at depth %d; want one new origin at depth 0", origin, cause, claim, depth)
			}
		})
	}
}

// Each check of the claim, and that a refusal writes nothing.
func TestRetryClaimRefusals(t *testing.T) {
	x := newRetryFixture(t)
	other := x
	other.f = seedTenantWith(t, x.e, pausedDefinition())
	failed := func(t *testing.T) stepRun {
		r := x.firstRun(t).defined(t)
		r.fail(t, "apply")
		return r
	}
	set := func(sql string) func(*testing.T, stepRun) {
		return func(t *testing.T, r stepRun) {
			mustExec(t, x.e.super, "UPDATE workflow_ref SET "+sql+" WHERE outbox_id = $1", r.run)
		}
	}
	for name, tc := range map[string]struct {
		change func(*testing.T, stepRun)
		tenant uuid.UUID
		want   error
	}{
		"open":            {change: set("closed_at = NULL, outcome = NULL, failed_step_id = NULL, failure_code = NULL"), want: cascade.ErrNotRetryable},
		"stopped":         {change: set("outcome = 'stopped', failed_step_id = NULL, failure_code = NULL"), want: cascade.ErrNotRetryable},
		"no failed step":  {change: set("failed_step_id = NULL"), want: cascade.ErrNotRetryable},
		"no definition":   {change: set("definition_id = NULL"), want: cascade.ErrNotRetryable},
		"no version":      {change: set("definition_version_id = NULL"), want: cascade.ErrNotRetryable},
		"a loop stop":     {change: set("failure_code = 'loop_limit'"), want: cascade.ErrNotRetryable},
		"retried":         {change: func(t *testing.T, r stepRun) { r.booked(t) }, want: cascade.ErrAlreadyRetried},
		"a run of a kind": {change: set("kind = 'ticket.approval'"), want: cascade.ErrRecordNotFound},
		"purged": {change: func(t *testing.T, r stepRun) {
			mustExec(t, x.e.super, "DELETE FROM workflow_ref WHERE outbox_id = $1", r.run)
		}, want: cascade.ErrRecordNotFound},
		"switched off": {change: func(t *testing.T, r stepRun) {
			mustExec(t, x.e.super, `WITH d AS (
    UPDATE workflow_definitions SET enabled = false, switched_off_at = now()
    WHERE id = (SELECT definition_id FROM workflow_ref WHERE outbox_id = $1) RETURNING tenant_id, id
)
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
SELECT tenant_id, gen_random_uuid(), 'config', 'disable', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM d`, r.run)
		}, want: cascade.ErrWorkflowOff},
		"of another tenant": {tenant: other.f.id, want: cascade.ErrRecordNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			r := failed(t)
			if tc.change != nil {
				tc.change(t, r)
			}
			tenant := tc.tenant
			if tenant == uuid.Nil {
				tenant = x.f.id
			}
			before, beforeB := r.retryRows(t), stepRun{retryFixture: other}.retryRows(t)
			if _, c, err := book(x.e, tenant, r.run); !errors.Is(err, tc.want) || c.Claimed() {
				t.Errorf("claimed %t, %v; want %v", c.Claimed(), err, tc.want)
			}
			if got, gotB := r.retryRows(t), (stepRun{retryFixture: other}).retryRows(t); got != before || gotB != beforeB {
				t.Errorf("a refusal wrote: %v to %v, %v to %v", before, got, beforeB, gotB)
			}
		})
	}
	t.Run("no tenant", func(t *testing.T) {
		tx, err := x.e.app.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, err := cascade.ClaimRetryStart(t.Context(), tx, failed(t).run); !errors.Is(err, cascade.ErrRecordNotFound) {
			t.Errorf("without a tenant: %v, want ErrRecordNotFound", err)
		}
	})
}

// The unique index holds even if two claims get past the check, as they would if
// a later change forgot the record's lock.
func TestTheIndexLetsOneRetryIn(t *testing.T) {
	x := newRetryFixture(t)
	r := x.firstRun(t).defined(t)
	r.fail(t, "apply")
	before := r.retryRows(t)
	ctx := context.Background()
	err := tenancy.InTenantTx(ctx, x.e.app, x.f.id, func(tx pgx.Tx) error {
		var claims [2]cascade.RetryClaim
		for i := range claims {
			c, err := cascade.ClaimRetryStart(ctx, tx, r.run)
			if err != nil {
				return fmt.Errorf("claim %d: %w", i, err)
			}
			claims[i] = c
		}
		if _, err := outbox.EnqueueRetryStart(ctx, tx, claims[0]); err != nil {
			return fmt.Errorf("the first: %w", err)
		}
		_, err := outbox.EnqueueRetryStart(ctx, tx, claims[1])
		if !errors.Is(err, cascade.ErrAlreadyRetried) {
			t.Errorf("the second = %v, want ErrAlreadyRetried", err)
		}
		return err
	})
	if !errors.Is(err, cascade.ErrAlreadyRetried) {
		t.Errorf("the transaction = %v, want ErrAlreadyRetried", err)
	}
	if got := r.retryRows(t); got != before {
		t.Errorf("rows %v, want %v: it is rolled back", got, before)
	}
}

func TestEnqueueRetryStartNeedsAClaim(t *testing.T) {
	x := newRetryFixture(t)
	err := tenancy.InTenantTx(context.Background(), x.e.app, x.f.id, func(tx pgx.Tx) error {
		_, err := outbox.EnqueueRetryStart(context.Background(), tx, cascade.RetryClaim{})
		return err
	})
	if !errors.Is(err, outbox.ErrInvalidEntry) {
		t.Errorf("without a claim = %v, want ErrInvalidEntry", err)
	}
}

// CI-7: a late attempt of the failed run and the claim of its retry both wait for
// the record, in either order. The late attempt finds its run closed, there is no
// deadlock, and the retry writes once.
func TestLateAttemptAndClaimAtOnce(t *testing.T) {
	x := newRetryFixture(t)
	for name, claimFirst := range map[string]bool{"the claim is first": true, "the late attempt is first": false} {
		t.Run(name, func(t *testing.T) {
			first := x.firstRun(t).defined(t)
			first.open(t)
			before := first.footprint(t)
			late, defs := heldWorker(t, x.e)
			lateErr := make(chan error, 1)
			go func() {
				_, err := first.step(t, late, "close")
				lateErr <- err
			}()
			<-defs.held // it looked its key up and found nothing
			first.fail(t, "close")

			type booking struct {
				id  uuid.UUID
				err error
			}
			claim := make(chan booking, 1)
			goClaim := func() {
				go func() {
					id, _, err := book(x.e, x.f.id, first.run)
					claim <- booking{id, err}
				}()
			}
			tx := holder(t, x.e)
			if _, err := tx.Exec(t.Context(), "SELECT 1 FROM records WHERE id = $1 FOR UPDATE", first.record); err != nil {
				t.Fatal(err)
			}
			for i, claims := range []bool{claimFirst, !claimFirst} {
				if claims {
					goClaim()
				} else {
					close(defs.release)
				}
				waitForLockWaits(t, x.e, i+1)
			}
			if err := tx.Rollback(t.Context()); err != nil {
				t.Fatal(err)
			}
			b := <-claim
			if b.err != nil {
				t.Fatalf("the claim = %v", b.err)
			}
			wantRejection(t, "the late attempt", <-lateErr, workerguard.RejectRunClosed)
			if got := first.footprint(t); got != before {
				t.Errorf("after the late attempt %+v, want %+v", got, before)
			}
			retry := first
			retry.run = b.id
			retry.wantStep(t, "close", "done")
			retry.wantStep(t, "close", "done")
			if got := first.footprint(t); got.version != before.version+1 || got.writeKeys != before.writeKeys+1 {
				t.Errorf("%+v, before %+v: want one write", got, before)
			}
		})
	}
}

// waitForLockWaits returns when n sessions of the app and the worker wait for a
// lock.
func waitForLockWaits(t *testing.T, e env, n int) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for count(t, e.super, `SELECT count(*) FROM pg_stat_activity WHERE usename IN ('nava_app', 'nava_worker') AND wait_event_type = 'Lock'`) < n {
		if time.Now().After(deadline) {
			t.Fatalf("fewer than %d sessions wait for a lock", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// startedWorkflow is a relay.Temporal that keeps the input of the workflow id.
type startedWorkflow struct {
	id    string
	input []any
}

func (s *startedWorkflow) ExecuteWorkflow(_ context.Context, o client.StartWorkflowOptions, _ any, args ...any) (client.WorkflowRun, error) {
	if o.ID == s.id {
		s.input = args
	}
	return nil, nil //nolint:nilnil // the dispatcher ignores the run
}

func (*startedWorkflow) SignalWorkflow(context.Context, string, string, string, any) error {
	return errors.New("no signal was expected")
}

func (*startedWorkflow) SignalWithStartWorkflow(context.Context, string, string, any, client.StartWorkflowOptions, any, ...any) (client.WorkflowRun, error) {
	return nil, errors.New("no signal was expected")
}

// relayed runs r as the relay starts it: from its outbox row, as nava_relay.
func (r stepRun) relayed(t *testing.T) *interpRun {
	t.Helper()
	log, mp := slog.New(slog.DiscardHandler), metricnoop.NewMeterProvider()
	rl, err := relay.New(rolePool(t, r.e, "nava_relay"), mp, log, relay.Options{})
	if err != nil {
		t.Fatal(err)
	}
	started := &startedWorkflow{id: "t:" + r.f.id.String() + ":" + outbox.InterpreterKind + ":" + r.run.String()}
	d, err := relay.NewDispatcher(rl, started, tracenoop.NewTracerProvider(), mp, log, relay.DispatcherOptions{Concurrency: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(started.input) != 1 {
		t.Fatalf("the relay started the run with %d inputs, want 1", len(started.input))
	}
	run := &interpRun{logs: &guardLog{}, tenant: r.f.id, record: r.record, ref: r.run, w: r.w, v: r.v}
	run.wire(t)
	run.env.ExecuteWorkflow(interp.WorkflowType, started.input[0])
	return run
}

// CI-7, the whole path: a run fails after or before its write was saved, a retry
// is booked, sent and run to its end.
func TestARetryFromBookingToEnd(t *testing.T) {
	x := newRetryFixture(t)
	for name, tc := range map[string]struct {
		saved bool
		// summary and writes are what the retry adds.
		summary string
		writes  int64
	}{
		// close was refused and that was stored. Somebody opened the record since,
		// so close would be saved now: the retry must take the stored way out.
		"after the write was saved": {saved: true, summary: "not closed", writes: 1},
		"before it":                 {writes: 1},
	} {
		t.Run(name, func(t *testing.T) {
			first := x.firstRun(t).defined(t)
			if tc.saved {
				first.wantStep(t, "close", "note")
			}
			first.fail(t, "close")
			first.open(t)
			before := first.footprint(t)
			retry := first.booked(t)
			retry.relayed(t).wantCompletedOnce(t, x.e)

			got := first.footprint(t)
			if got.version != before.version+tc.writes {
				t.Errorf("record at version %d, was %d; want %d more", got.version, before.version, tc.writes)
			}
			if tc.summary != "" && got.summary != tc.summary {
				t.Errorf("summary %v, want %q: the stored way out", got.summary, tc.summary)
			}
			if a, b := retry.keyRows(t, first.run, "close"), retry.keyRows(t, retry.run, "close"); a != 1 || b != 0 {
				t.Errorf("%d rows of close under the first run's key and %d under the retry's, want 1 and 0", a, b)
			}
			if r := refRow(t, x.e, x.f.id, retry.run); r["outcome"] != "completed" || !strings.EqualFold(fmt.Sprint(r["step_id"]), x.v.StepIDs["done"].String()) {
				t.Errorf("the retry's row %v, want completed at done", r)
			}
		})
	}
}
