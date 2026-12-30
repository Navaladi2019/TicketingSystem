//go:build integration

// The engine half of a retried run (ADR-024 D9, CI-7, TICK-1884): it begins at
// the failed step, and that step's write uses the first run's key. The real
// interpreter and ports on a real PostgreSQL, as nava_worker under RLS. Nothing
// creates such a start yet (S88), so the tests insert its rows.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// retryDefinition has a step of each kind a retry can start at. On
// pausedDefinition's type, close is refused until somebody opens the record.
const retryDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "begin", "steps": [
    {"key": "begin", "type": "timer", "duration": "PT1H", "next": "pause"},
    {"key": "pause", "type": "timer", "duration": "PT1H", "next": "check"},
    {"key": "check", "type": "condition", "field": "/priority", "op": "eq", "value": "low", "then": "ask", "else": "close"},
    {"key": "ask", "type": "wait_signal", "name": "record_changed", "timeout": "PT2H", "next": "apply", "on_timeout": "apply"},
    {"key": "apply", "type": "update_record", "set": {"summary": "applied"}, "next": "done"},
    {"key": "close", "type": "update_record", "set": {"status": "closed"}, "next": "done", "on_rejected": "note"},
    {"key": "note", "type": "update_record", "set": {"summary": "not closed"}, "next": "done"},
    {"key": "done", "type": "end"}]}`

// retryFixture is a tenant with a worker and the published retryDefinition.
type retryFixture struct {
	e env
	f tenantFixture
	w worker
	v *interp.Version
}

func newRetryFixture(t *testing.T) retryFixture {
	t.Helper()
	e := migrated(t)
	return retryFixture{e: e, f: seedTenantWith(t, e, pausedDefinition()), w: newWorker(t, e), v: interpVersion(t, retryDefinition)}
}

// stepRun is one run on a record.
type stepRun struct {
	retryFixture
	record, run, origin uuid.UUID
}

// firstRun is a normal run on a new record.
func (x retryFixture) firstRun(t *testing.T) stepRun {
	t.Helper()
	r := stepRun{retryFixture: x, record: mustCreate(t, x.e, newPipeline(x.e, nil), x.f, map[string]any{"title": "printer"}).RecordID}
	r.run, r.origin = startRowsOf(t, x, r.record, nil)
	return r
}

// retryRow is what a retry's workflow_ref row says.
type retryRow struct{ of, keyRun, step uuid.UUID }

// startRowsOf writes a start as its transaction does: the outbox row, the run's
// row and the cause, all under one id.
func startRowsOf(t *testing.T, x retryFixture, record uuid.UUID, retry *retryRow) (id, origin uuid.UUID) {
	t.Helper()
	id, origin = uuid.Must(uuid.NewV7()), uuid.New()
	payload := map[string]uuid.UUID{"definition_version_id": uuid.New(), "record_id": record}
	var of, keyRun, step *uuid.UUID
	if retry != nil {
		of, keyRun, step = &retry.of, &retry.keyRun, &retry.step
		payload["start_step"] = retry.step
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, x.e.super, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, causation_id, causation_depth, payload, dispatched_at)
		VALUES ($1::uuid, $2, $3::text, $3::text || ':' || $1::uuid::text, $3::text || ':' || $1::uuid::text, 0, $4, 0, $5, now())`, id, x.f.id, outbox.InterpreterKind, origin, string(raw))
	mustExec(t, x.e.super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, retry_of, write_key_run_id, start_step_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, x.f.id, id, record, outbox.InterpreterKind, of, keyRun, step)
	mustExec(t, x.e.super, `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth)
		VALUES ($1, $2, $2, $3, 0)`, x.f.id, id, origin)
	return id, origin
}

// fail closes r as failed at the step key.
func (r stepRun) fail(t *testing.T, key string) {
	t.Helper()
	mustExec(t, r.e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'failed', failed_step_id = $2, failure_code = 'other'
		WHERE outbox_id = $1`, r.run, r.v.StepIDs[key])
}

// retry starts a retry of r at the step key, which writes under keyRun's key.
func (r stepRun) retry(t *testing.T, key string, keyRun uuid.UUID) stepRun {
	t.Helper()
	next := r
	next.run, next.origin = startRowsOf(t, r.retryFixture, r.record, &retryRow{of: r.run, keyRun: keyRun, step: r.v.StepIDs[key]})
	return next
}

// step runs ApplyStep of the step key with the worker w.
func (r stepRun) step(t *testing.T, w worker, key string) (res *interp.ApplyResult, err error) {
	t.Helper()
	acts := &interp.Activities{Tenants: workerguard.TenantStates{Pool: w.pool}, Definitions: hookedDefinitions{v: r.v},
		Records: w.reader, Writer: w.writer, Causes: workerguard.CauseTracker{Pool: w.pool}}
	err = asRun(t, r.f.id, r.run, func(ctx context.Context) (err error) {
		res, err = acts.ApplyStep(ctx, interp.StepRef{DefinitionVersionID: uuid.New(), RecordID: r.record, Step: r.v.StepIDs[key], Cause: r.run})
		return err
	})
	return res, err
}

// wantStep runs the step and wants it to go on at to; "" is a step that answers
// nothing.
func (r stepRun) wantStep(t *testing.T, key, to string) {
	t.Helper()
	res, err := r.step(t, r.w, key)
	if err != nil {
		t.Fatalf("ApplyStep of %s: %v", key, err)
	}
	if got := res != nil; got != (to != "") || got && res.Next != r.v.StepIDs[to] {
		t.Errorf("ApplyStep of %s answered %+v, want %q", key, res, to)
	}
}

// keyOf is the key of the step key of the run run in r's tenant.
func (r stepRun) keyOf(run uuid.UUID, key string) string {
	return interp.IdempotencyKey("t:"+r.f.id.String()+":nava.interpreter:"+run.String(), r.v.StepIDs[key])
}

// keyRows is how many write key rows of r's tenant hold the key of run's step.
func (r stepRun) keyRows(t *testing.T, run uuid.UUID, key string) int {
	t.Helper()
	return count(t, r.e.super, `SELECT count(*) FROM record_write_keys WHERE tenant_id = $1 AND record_id = $2 AND idempotency_key = $3`,
		r.f.id, r.record, r.keyOf(run, key))
}

func (r stepRun) footprint(t *testing.T) footprint {
	t.Helper()
	return footprintOf(t, r.e, r.f.id, r.record)
}

// open moves the record from paused to open, as a person would.
func (r stepRun) open(t *testing.T) { closingRun{f: r.f, record: r.record}.open(t, r.e) }

func wantRejection(t *testing.T, what string, err error, want workerguard.Rejection) {
	t.Helper()
	if err == nil || err.Error() != workerguard.Rejected(want).Error() {
		t.Errorf("%s = %v, want the rejection %q", what, err, want)
	}
}

// CI-7: the first run saved its write and failed. The retry writes nothing and
// goes on where the first run would have.
func TestRetryAfterASavedWriteWritesNothing(t *testing.T) {
	x := newRetryFixture(t)
	for name, tc := range map[string]struct {
		step, first, to string
		// before runs before the first run's step, between before the retry.
		before, between func(t *testing.T, r stepRun)
	}{
		"a step without on_rejected": {step: "apply"},
		"saved":                      {step: "close", first: "done", to: "done", before: func(t *testing.T, r stepRun) { r.open(t) }},
		"saved before ways out were stored": {step: "close", first: "done", to: "done",
			before: func(t *testing.T, r stepRun) { r.open(t) },
			between: func(t *testing.T, r stepRun) {
				mustExec(t, r.e.super, `UPDATE record_write_keys SET way_out = NULL WHERE idempotency_key = $1`, r.keyOf(r.run, "close"))
			}},
		// Somebody opened the record since: the step would be saved now.
		"refused": {step: "close", first: "note", to: "note", between: func(t *testing.T, r stepRun) { r.open(t) }},
	} {
		t.Run(name, func(t *testing.T) {
			first := x.firstRun(t)
			if tc.before != nil {
				tc.before(t, first)
			}
			first.wantStep(t, tc.step, tc.first)
			first.fail(t, tc.step)
			if tc.between != nil {
				tc.between(t, first)
			}
			before := first.footprint(t)
			first.retry(t, tc.step, first.run).wantStep(t, tc.step, tc.to)
			if got := first.footprint(t); got != before {
				t.Errorf("after the retry %+v, want %+v", got, before)
			}
		})
	}
}

// CI-7: the first run did not save its write. The retry saves it once, under
// the first run's key, and names its own start as the cause. A later step uses
// the retry's own key.
func TestRetryAfterAnUnsavedWrite(t *testing.T) {
	x := newRetryFixture(t)
	first := x.firstRun(t)
	first.fail(t, "apply")
	retry := first.retry(t, "apply", first.run)
	before := first.footprint(t)
	retry.wantStep(t, "apply", "")
	retry.wantStep(t, "apply", "")
	got := first.footprint(t)
	if got.version != before.version+1 || got.summary != "applied" || got.writeKeys != before.writeKeys+1 {
		t.Errorf("after the retry and its repeat %+v, before %+v: want one write", got, before)
	}
	if a, b := retry.keyRows(t, first.run, "apply"), retry.keyRows(t, retry.run, "apply"); a != 1 || b != 0 {
		t.Errorf("%d rows under the first run's key and %d under the retry's, want 1 and 0", a, b)
	}
	hist := historyOf(t, x.e, x.f.id, first.record)
	if last := hist[len(hist)-1]; last.Source != "workflow" || last.Origin == nil || *last.Origin != retry.origin || last.Depth != 1 {
		t.Errorf("history entry %+v, want the retry's own start (%s) as its cause, at depth 1", last, retry.origin)
	}

	retry.wantStep(t, "note", "")
	if a, b := retry.keyRows(t, first.run, "note"), retry.keyRows(t, retry.run, "note"); a != 0 || b != 1 {
		t.Errorf("the second step: %d rows under the first run's key and %d under the retry's, want 0 and 1", a, b)
	}
}

// CI-7: a retry that failed at the same step is retried. The key is still the
// first run's, so there is one write in total, whoever made it.
func TestRetryOfARetryWritesOnce(t *testing.T) {
	x := newRetryFixture(t)
	for name, saved := range map[string]bool{"the first run saved it": true, "the second run saved it": false} {
		t.Run(name, func(t *testing.T) {
			first := x.firstRun(t)
			version := first.footprint(t).version
			if saved {
				first.wantStep(t, "apply", "")
			}
			first.fail(t, "apply")
			second := first.retry(t, "apply", first.run)
			second.wantStep(t, "apply", "")
			second.fail(t, "apply")
			third := second.retry(t, "apply", first.run)
			third.wantStep(t, "apply", "")
			if got := first.footprint(t); got.version != version+1 || got.writeKeys != 1 {
				t.Errorf("after two retries %+v, want one write", got)
			}
			if n := third.keyRows(t, first.run, "apply"); n != 1 {
				t.Errorf("%d rows under the first run's key, want 1", n)
			}
		})
	}
}

// interpreterRun is r as a workflow, with the input the relay sends.
func (r stepRun) interpreterRun(t *testing.T) (*interpRun, workerguard.RunInput) {
	t.Helper()
	var raw json.RawMessage
	if err := r.e.super.QueryRow(context.Background(), `SELECT payload FROM outbox WHERE id = $1`, r.run).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := outbox.ValidateKindPayload(outbox.InterpreterKind, raw); err != nil {
		t.Fatal(err)
	}
	payload, step, err := outbox.SplitRetryStart(raw)
	if err != nil {
		t.Fatal(err)
	}
	run := &interpRun{logs: &guardLog{}, tenant: r.f.id, record: r.record, ref: r.run, w: r.w, v: r.v}
	run.wire(t)
	return run, workerguard.RunInput{Delivery: outbox.Delivery{OutboxID: r.run, KindVersion: 1, Payload: payload},
		Refs: json.RawMessage(`{"step":"` + step.String() + `"}`)}
}

// CI-7: a retry starts at a step of each kind and saves its position from there.
func TestRetryStartsAtEachStepType(t *testing.T) {
	x := newRetryFixture(t)
	for start, at := range map[string]string{"check": "ask", "pause": "pause", "ask": "ask", "apply": "apply"} {
		t.Run(start, func(t *testing.T) {
			first := x.firstRun(t)
			first.fail(t, start)
			retry := first.retry(t, start, first.run)
			run, in := retry.interpreterRun(t)
			saves := saving(t, x.e, x.w, run)
			run.env.ExecuteWorkflow(interp.WorkflowType, in)
			run.wantCompletedOnce(t, x.e)
			if len(saves.rows) == 0 {
				t.Fatal("no position was saved")
			}
			if r := saves.rows[0]; r["step_id"] != x.v.StepIDs[at].String() || r["walk_step_id"] != x.v.StepIDs[start].String() || r["cause"] != retry.run.String() {
				t.Errorf("the first saved position is %v, want %s from a walk that began at %s, caused by the retry's start", r, at, start)
			}
			// Only the start step borrows: apply is a later step of the others.
			keyRun := retry.run
			if start == "apply" {
				keyRun = first.run
			}
			if n := retry.keyRows(t, keyRun, "apply"); n != 1 {
				t.Errorf("%d rows under the key of run %s, want 1", n, keyRun)
			}
			if r := refRow(t, x.e, x.f.id, retry.run); r["outcome"] != "completed" || r["step_id"] != x.v.StepIDs["done"].String() {
				t.Errorf("the retry's row %v, want completed at done", r)
			}
		})
	}
}

// A start step the version does not have fails the run.
func TestRetryAtAnUnknownStepFails(t *testing.T) {
	x := newRetryFixture(t)
	first := x.firstRun(t)
	first.fail(t, "apply")
	unknown := first
	unknown.run, _ = startRowsOf(t, x, first.record, &retryRow{of: first.run, keyRun: first.run, step: uuid.New()})
	before := first.footprint(t)
	run, in := unknown.interpreterRun(t)
	run.env.ExecuteWorkflow(interp.WorkflowType, in)
	if run.env.GetWorkflowError() == nil {
		t.Error("the run completed")
	}
	if r := refRow(t, x.e, x.f.id, unknown.run); r["closed_at"] == nil || r["outcome"] != "failed" || r["failure_code"] != "not_found" {
		t.Errorf("row %v, want it closed as failed, not_found", r)
	}
	if got := first.footprint(t); got != before {
		t.Errorf("record %+v, want %+v", got, before)
	}
}

// heldWorker is a worker whose step stops after it looked its key up and before
// it locks the record.
func heldWorker(t *testing.T, e env) (worker, heldDefinitions) {
	t.Helper()
	defs := heldDefinitions{held: make(chan struct{}), release: make(chan struct{})}
	w := newWorker(t, e)
	w.writer.Pipeline = pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, defs,
		pipeline.NoopSink{}, pipeline.PoolRunner{Pool: w.pipePool}, pipeline.SystemClock{})
	return w, defs
}

// CI-7: an attempt of the failed run is still under way when the run is closed
// and retried. It finds its run closed if it goes on first; if the retry was
// first, it answers what the retry stored.
func TestLateAttemptOfTheFailedRun(t *testing.T) {
	x := newRetryFixture(t)
	for name, retryFirst := range map[string]bool{"the late attempt goes on first": false, "the retry is first": true} {
		t.Run(name, func(t *testing.T) {
			first := x.firstRun(t)
			first.open(t)
			before := first.footprint(t)
			late, defs := heldWorker(t, x.e)
			type answer struct {
				res *interp.ApplyResult
				err error
			}
			done := make(chan answer, 1)
			go func() {
				res, err := first.step(t, late, "close")
				done <- answer{res, err}
			}()
			select {
			case <-defs.held:
			case a := <-done:
				t.Fatalf("the late attempt ended before it was held: %+v", a)
			}
			first.fail(t, "close")
			retry := first.retry(t, "close", first.run)
			if retryFirst {
				retry.wantStep(t, "close", "done")
				close(defs.release)
				if a := <-done; a.err != nil || a.res == nil || a.res.Next != x.v.StepIDs["done"] {
					t.Errorf("the late attempt = %+v, %v; want the stored way out", a.res, a.err)
				}
			} else {
				close(defs.release)
				wantRejection(t, "the late attempt", (<-done).err, workerguard.RejectRunClosed)
				if got := first.footprint(t); got != before {
					t.Errorf("after the late attempt %+v, want %+v", got, before)
				}
				retry.wantStep(t, "close", "done")
			}
			if got := first.footprint(t); got.version != before.version+1 || got.writeKeys != before.writeKeys+1 {
				t.Errorf("%+v, before %+v: want one write", got, before)
			}
		})
	}
}

// CI-7, both at once: the late attempt and the retry's each looked their key up,
// found nothing, and go on together. There is one write and no deadlock. In every
// other round the run is closed at the same moment; in the rest it stays open, so
// that nothing but the key keeps the two apart.
func TestLateAttemptAndRetryAtOnce(t *testing.T) {
	x := newRetryFixture(t)
	for i := range 6 {
		closes := i%2 == 0
		t.Run(fmt.Sprintf("%d, closed %t", i, closes), func(t *testing.T) {
			first := x.firstRun(t)
			first.open(t)
			before := first.footprint(t)
			runs := []stepRun{first, first.retry(t, "close", first.run)}
			errs := make([]error, len(runs))
			var (
				wg   sync.WaitGroup
				held []heldDefinitions
			)
			for i, r := range runs {
				w, defs := heldWorker(t, x.e)
				held = append(held, defs)
				wg.Go(func() {
					// As Temporal runs it: a moved record is tried again.
					for range interp.ActivityMaxAttempts {
						if _, errs[i] = r.step(t, w, "close"); !errors.Is(errs[i], pipeline.ErrVersionConflict) {
							return
						}
					}
				})
				<-defs.held
			}
			for _, defs := range held {
				close(defs.release)
			}
			if closes {
				first.fail(t, "close")
			}
			wg.Wait()
			if errs[1] != nil {
				t.Errorf("the retry = %v", errs[1])
			}
			if errs[0] != nil && closes {
				wantRejection(t, "the late attempt", errs[0], workerguard.RejectRunClosed)
			} else if errs[0] != nil {
				t.Errorf("the late attempt of an open run = %v", errs[0])
			}
			if got := first.footprint(t); got.version != before.version+1 || got.writeKeys != before.writeKeys+1 {
				t.Errorf("%+v, before %+v: want one write", got, before)
			}
		})
	}
}

// CI-7: a tenant suspended for longer than the outbox keeps sent rows. The start
// rows are gone when the retry goes on, and it still finds the borrowed key.
func TestRetryAfterALongSuspension(t *testing.T) {
	x := newRetryFixture(t)
	onboard := newPool(t, serverPoolConfig(t, rolePoolDSN(t, x.e, "nava_onboard")))
	setState := func(state string) {
		t.Helper()
		if err := platformtest.SetTenantState(context.Background(), onboard, x.f.id, state); err != nil {
			t.Fatal(err)
		}
	}
	first := x.firstRun(t)
	first.wantStep(t, "apply", "")
	first.fail(t, "apply")
	retry := first.retry(t, "apply", first.run)
	before := first.footprint(t)
	setState("suspended")
	if _, err := retry.step(t, x.w, "apply"); err == nil {
		t.Error("a suspended tenant's step ran")
	}
	mustExec(t, x.e.super, `DELETE FROM outbox WHERE tenant_id = $1`, x.f.id)
	setState("active")
	retry.wantStep(t, "apply", "")
	if got := first.footprint(t); got != before {
		t.Errorf("after the retry %+v, want %+v", got, before)
	}
}

// A run whose row is gone may not write, and is refused before the key lookup.
func TestStepOfARunWithoutARowIsRefused(t *testing.T) {
	x := newRetryFixture(t)
	r := x.firstRun(t)
	r.wantStep(t, "apply", "")
	saved := r.footprint(t)
	mustExec(t, x.e.super, `DELETE FROM workflow_ref WHERE outbox_id = $1`, r.run)
	_, err := r.step(t, x.w, "apply")
	wantRejection(t, "a repeat of a saved step", err, workerguard.RejectRunClosed)
	if got := r.footprint(t); got != saved {
		t.Errorf("after the repeat %+v, want %+v", got, saved)
	}
}

// Isolation: a retry's row names tenant B's run as the one whose key it uses.
// The key is built with the verified tenant, so B's saved write is not found and
// A's step writes once, to A's record.
func TestRetryCannotBorrowAnotherTenantsKey(t *testing.T) {
	x := newRetryFixture(t)
	ofB := x
	ofB.f = seedTenantWith(t, x.e, pausedDefinition())
	victim := ofB.firstRun(t)
	victim.wantStep(t, "apply", "")
	beforeB := victim.footprint(t)

	first := x.firstRun(t)
	first.fail(t, "apply")
	before := first.footprint(t)
	retry := first.retry(t, "apply", victim.run)
	retry.wantStep(t, "apply", "")
	retry.wantStep(t, "apply", "")
	if got := first.footprint(t); got.version != before.version+1 || got.summary != "applied" || got.writeKeys != before.writeKeys+1 {
		t.Errorf("tenant A's record %+v, before %+v: want one write", got, before)
	}
	if n := retry.keyRows(t, victim.run, "apply"); n != 1 {
		t.Errorf("%d rows of tenant A under the key with its own tenant, want 1", n)
	}
	if got := victim.footprint(t); got != beforeB {
		t.Errorf("tenant B's record %+v, want %+v", got, beforeB)
	}
	if n := count(t, x.e.super, `SELECT count(*) FROM record_write_keys WHERE tenant_id = $1`, ofB.f.id); n != 1 {
		t.Errorf("%d write keys of tenant B, want 1", n)
	}
}

// The step is refused, and a user's change is committed before the no_write row
// is written: nothing is stored for the version that was refused, and the retry
// judges the new one.
func TestRefusalOfAnOldVersionIsNotStored(t *testing.T) {
	x := newRetryFixture(t)
	r := x.firstRun(t)
	ctx := context.Background()
	done := make(chan error, 1)
	inTx(t, x.e, x.f.id, func(tx pgx.Tx) error {
		// FOR UPDATE makes the no_write row's FOR KEY SHARE wait. The refusal
		// itself waits for no lock.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM records WHERE id = $1 FOR UPDATE`, r.record); err != nil {
			return err
		}
		if _, err := newPipeline(x.e, nil).Write(ctx, tx, updateCmd(x.f, r.record, 1, map[string]any{"status": "open"})); err != nil {
			return err
		}
		go func() {
			_, err := r.step(t, x.w, "close")
			done <- err
		}()
		waitForWorkerLockWait(t, x.e, 1)
		return nil
	})
	if err := <-done; !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("the refused attempt = %v, want a version conflict, which is retried", err)
	}
	if n := r.keyRows(t, r.run, "close"); n != 0 {
		t.Fatalf("%d rows stored for the refused version, want 0", n)
	}
	r.wantStep(t, "close", "done")
	if got := versionOf(t, x.e, r.record); got != 3 {
		t.Errorf("record at version %d, want the user's change and the step's", got)
	}
}

// EnqueueStart refuses the start of a retried run on a claim it would take a
// normal start of, and writes nothing.
func TestEnqueueStartRefusesARetryStart(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	d := workflowDefinition(t, e, f)
	record := mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "printer"}).RecordID
	enqueue := func(payload json.RawMessage) error {
		return tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
			c, claimed, err := cascade.ClaimStart(context.Background(), tx, cascade.Key{RecordID: record, DefinitionID: d})
			if err != nil || !claimed {
				t.Fatalf("ClaimStart = %t, %v", claimed, err)
			}
			entry := outbox.InterpreterStart(c, uuid.New())
			if payload != nil {
				entry.Payload = payload
			}
			_, err = outbox.EnqueueStart(context.Background(), tx, c, uuid.Nil, entry)
			return err
		})
	}
	three := json.RawMessage(fmt.Sprintf(`{"definition_version_id":%q,"record_id":%q,"start_step":%q}`, uuid.New(), record, uuid.New()))
	if err := enqueue(three); !errors.Is(err, outbox.ErrInvalidEntry) {
		t.Errorf("EnqueueStart with a start step = %v, want ErrInvalidEntry", err)
	}
	if n := startRows(t, e, f.id); n != 0 {
		t.Errorf("%d start rows, want 0", n)
	}
	if err := enqueue(nil); err != nil {
		t.Errorf("a normal start on the same key = %v", err)
	}
}
