//go:build integration

// CI-11 (ADR-024, ADR-021-E1, TICK-1589): a NextStep attempt that walked and
// stalled just before its position statement, and commits only after a later
// attempt or walk did. It runs the real interpreter over the real ports on a
// real PostgreSQL, as nava_worker under RLS and behind the worker guard. The
// late statement is the attempt's own, held back and sent later: it reaches
// the database exactly as a stalled worker would send it.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// positionDefinition has a walk of each kind: pause to itself (the first
// walk), pause through a condition to ask, ask to apply, and apply to done.
const positionDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "pause", "steps": [
    {"key": "pause", "type": "timer", "duration": "PT1H", "next": "check"},
    {"key": "check", "type": "condition", "field": "/priority", "op": "eq", "value": "low", "then": "ask", "else": "done"},
    {"key": "ask", "type": "wait_signal", "name": "record_changed", "timeout": "PT2H", "next": "apply", "on_timeout": "apply"},
    {"key": "apply", "type": "update_record", "set": {"summary": "applied"}, "next": "done"},
    {"key": "done", "type": "end"}]}`

// refRow is every column of the run's workflow_ref row, by name.
func refRow(t *testing.T, e env, tenant, ref uuid.UUID) map[string]any {
	t.Helper()
	var raw []byte
	if err := e.super.QueryRow(context.Background(), `SELECT to_jsonb(r) FROM workflow_ref r
		WHERE tenant_id = $1 AND outbox_id = $2`, tenant, ref).Scan(&raw); err != nil {
		t.Error(err)
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Error(err)
	}
	return m
}

// lateAttempt is the real WaitTracker, but the first attempt of the walk that
// begins at step stalls before its position statement: Temporal sees it fail
// and tries again. The statement is sent once releaseAfter more saves have
// committed (1 is the same walk's next attempt).
type lateAttempt struct {
	t            *testing.T
	real         interp.WaitTracker
	step         uuid.UUID
	releaseAfter int
	// onStall runs when the attempt stalls.
	onStall func()
	// row reads the run's row.
	row func() map[string]any

	mu     sync.Mutex
	held   func() error
	saves  int // committed since the stall
	sent   bool
	err    error // what the late statement returned
	before map[string]any
	after  map[string]any
}

// errStalled is retried, and of a type the guard records as it is: any other
// text would raise the guard's alert.
var errStalled = temporal.NewApplicationError("the attempt stalled", workerguard.ErrTypeWorkflowRef)

func (l *lateAttempt) SavePosition(ctx context.Context, tenant, record uuid.UUID, p workerguard.Position) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held == nil && p.Walk.Step == l.step {
		if p.Walk.Attempt != 1 {
			l.t.Errorf("the walk's first save is attempt %d, want 1", p.Walk.Attempt)
		}
		late := context.WithoutCancel(ctx)
		l.held = func() error { return l.real.SavePosition(late, tenant, record, p) }
		if l.onStall != nil {
			l.onStall()
		}
		return errStalled
	}
	if err := l.real.SavePosition(ctx, tenant, record, p); err != nil {
		return err
	}
	if l.held == nil || l.sent {
		return nil
	}
	if l.saves++; l.saves == l.releaseAfter {
		l.before = l.row()
		l.err = l.held()
		l.after = l.row()
		l.sent = true
	}
	return nil
}

// continuedInput is what the run continued as new with.
func continuedInput(t *testing.T, err error) workerguard.RunInput {
	t.Helper()
	var can *workflow.ContinueAsNewError
	if !errors.As(err, &can) {
		t.Fatalf("workflow ended with %v, want a continue-as-new", err)
	}
	var in workerguard.RunInput
	if err := converter.GetDefaultDataConverter().FromPayloads(can.Input, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestCI11_LateAttemptCannotMoveThePositionBack(t *testing.T) {
	e := migrated(t)
	w := newWorker(t, e)
	onboard := newPool(t, serverPoolConfig(t, rolePoolDSN(t, e, "nava_onboard")))
	v := interpVersion(t, positionDefinition)

	const never, atStart, duringPause = 0, 1, 2
	for _, c := range []struct {
		name string
		// step is where the stalled walk begins.
		step         string
		releaseAfter int
		suspend      bool
		// continueAsNew is when the server suggests a continue-as-new.
		continueAsNew int
		// accepted: one of the two known exceptions (TICK-1589).
		accepted bool
	}{
		{name: "first walk, after its next attempt", step: "pause", releaseAfter: 1},
		{name: "first walk, after the next walk", step: "pause", releaseAfter: 2},
		{name: "later walk, after its next attempt", step: "check", releaseAfter: 1},
		{name: "later walk, after the next walk", step: "check", releaseAfter: 2},
		{name: "walk to one step, after its next attempt", step: "apply", releaseAfter: 1},
		{name: "walk to one step, after the next walk", step: "apply", releaseAfter: 2},

		{name: "suspended: known exception, the first walk scheduled again", step: "pause", releaseAfter: 1, suspend: true, accepted: true},
		{name: "suspended: first walk, after the next walk", step: "pause", releaseAfter: 2, suspend: true},
		{name: "suspended: later walk scheduled again", step: "check", releaseAfter: 1, suspend: true},
		{name: "suspended: later walk, after the next walk", step: "check", releaseAfter: 2, suspend: true},
		{name: "suspended: walk to one step scheduled again", step: "apply", releaseAfter: 1, suspend: true},
		{name: "suspended: walk to one step, after the next walk", step: "apply", releaseAfter: 2, suspend: true},

		{name: "continued: first walk, before the new run", step: "pause", releaseAfter: 1, continueAsNew: atStart},
		{name: "continued: known exception, the new run saved the first step", step: "pause", releaseAfter: 2, continueAsNew: atStart, accepted: true},
		{name: "continued: first walk, after the new run's next walk", step: "pause", releaseAfter: 3, continueAsNew: atStart},
		{name: "continued: later walk, before the new run", step: "check", releaseAfter: 1, continueAsNew: duringPause},
		{name: "continued: later walk, after the new run's first", step: "check", releaseAfter: 2, continueAsNew: duringPause},
		{name: "continued: later walk, after the new run's next", step: "check", releaseAfter: 3, continueAsNew: duringPause},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := seedTenant(t, e)
			setState := func(state string) {
				if err := platformtest.SetTenantState(context.Background(), onboard, f.id, state); err != nil {
					t.Errorf("%s: %v", state, err)
				}
			}
			run := newInterpRun(t, e, w, f, v)
			late := &lateAttempt{
				t: t, real: w.waits, step: v.StepIDs[c.step], releaseAfter: c.releaseAfter,
				row: func() map[string]any { return refRow(t, e, f.id, run.ref) },
			}
			run.acts.Waits = late
			if c.suspend {
				late.onStall = func() {
					setState("suspended")
					// Short, so that the hold polls a few times only: the test
					// environment ends the run when one poll takes 10 real seconds.
					run.env.RegisterDelayedCallback(func() { setState("active") }, 5*time.Minute)
				}
			}
			switch c.continueAsNew {
			case never:
				run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
			case atStart:
				run.env.SetContinueAsNewSuggested(true)
				run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
			case duringPause:
				run.env.RegisterDelayedCallback(func() { run.env.SetContinueAsNewSuggested(true) }, 30*time.Minute)
				run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
			}
			if c.continueAsNew != never {
				in, at := continuedInput(t, run.env.GetWorkflowError()), run.env.Now()
				run.wire(t)
				run.acts.Waits = late
				run.env.SetStartTime(at.Add(time.Second))
				run.env.ExecuteWorkflow(interp.WorkflowType, in)
			}

			if !late.sent {
				t.Fatalf("the late attempt was never sent (%d saves after it stalled); the workflow ended with %v\n%s", late.saves, run.env.GetWorkflowError(), run.logs.b.String())
			}
			want := maps.Clone(late.before)
			if c.accepted {
				// Only the note of the walk goes back.
				if late.err != nil {
					t.Errorf("late attempt: %v, want it accepted (known exception)", late.err)
				}
				if late.after["walk_scheduled_at"] == late.before["walk_scheduled_at"] {
					t.Error("walk_scheduled_at did not move: this is not the known exception")
				}
				want["walk_scheduled_at"], want["walk_attempt"] = late.after["walk_scheduled_at"], late.after["walk_attempt"]
			} else if !errors.Is(late.err, workerguard.ErrLateAttempt) {
				t.Errorf("late attempt: %v, want ErrLateAttempt", late.err)
			}
			if !reflect.DeepEqual(late.after, want) {
				t.Errorf("the late attempt changed the row\nbefore %v\nafter  %v", late.before, late.after)
			}
			// The run's own later walks were accepted.
			run.wantCompletedOnce(t, e)
			if got := refRow(t, e, f.id, run.ref)["step_id"]; got != v.StepIDs["done"].String() {
				t.Errorf("the run ended at step %v, want done (%s)", got, v.StepIDs["done"])
			}
		})
	}
}

// savedRows keeps the run's row as every accepted save left it.
type savedRows struct {
	real interp.WaitTracker
	row  func() map[string]any
	mu   sync.Mutex
	rows []map[string]any
}

func (s *savedRows) SavePosition(ctx context.Context, tenant, record uuid.UUID, p workerguard.Position) error {
	err := s.real.SavePosition(ctx, tenant, record, p)
	if err == nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.rows = append(s.rows, s.row())
	}
	return err
}

// saving starts recording run's saved rows.
func saving(t *testing.T, e env, w worker, run *interpRun) *savedRows {
	t.Helper()
	s := &savedRows{real: w.waits, row: func() map[string]any { return refRow(t, e, run.tenant, run.ref) }}
	run.acts.Waits = s
	return s
}

// signalToRun is a dispatched signal numbered seq to the run, with its cause,
// as the relay has it to deliver.
func signalToRun(t *testing.T, e env, r *interpRun, seq int64, signal uuid.UUID) outbox.Delivery {
	t.Helper()
	id := seedCauseRow(t, e, r.tenant, r.ref, uuid.New(), 0, time.Now().Add(time.Duration(seq)*time.Second))
	payload, err := json.Marshal(map[string]uuid.UUID{"signal": signal})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.super, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, payload, dispatched_at)
		VALUES ($1, $2, $3, gen_random_uuid()::text, $4, $5, $6, now())`,
		id, r.tenant, outbox.InterpreterSignalKind, outbox.InterpreterKind+":"+r.ref.String(), seq, string(payload))
	return outbox.Delivery{OutboxID: id, KindVersion: 1, Payload: payload}
}

func (r *interpRun) deliverAt(d time.Duration, s outbox.Delivery) {
	r.env.RegisterDelayedCallback(func() { r.env.SignalWorkflow(interp.SignalName, s) }, d)
}

// The position after each kind of step: a timer, a signal wait behind a
// condition, an update_record and the end.
func TestPosition_AfterEachStep(t *testing.T) {
	e := migrated(t)
	w, f, v := newWorker(t, e), seedTenant(t, e), interpVersion(t, positionDefinition)
	run := newInterpRun(t, e, w, f, v)
	saves := saving(t, e, w, run)
	signal := signalToRun(t, e, run, 1, v.StepIDs["signal:record_changed"])
	run.deliverAt(90*time.Minute, signal)
	run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
	run.wantCompletedOnce(t, e)

	start, sig := run.start.OutboxID.String(), signal.OutboxID.String()
	want := []struct {
		step, walk, cause string
		waits, notified   bool
		taken             float64
	}{
		{"pause", "pause", start, true, false, 0},
		{"ask", "check", start, true, true, 0},
		{"apply", "apply", sig, false, false, 1},
		{"done", "done", sig, false, false, 1},
	}
	if len(saves.rows) != len(want) {
		t.Fatalf("%d saves, want %d: %v", len(saves.rows), len(want), saves.rows)
	}
	for i, x := range want {
		r := saves.rows[i]
		if r["step_id"] != v.StepIDs[x.step].String() || r["walk_step_id"] != v.StepIDs[x.walk].String() || r["cause"] != x.cause ||
			(r["wait_until"] != nil) != x.waits || (r["record_changed_signal_id"] != nil) != x.notified || r["signal_taken_seq"] != x.taken ||
			r["definition_version_id"] == nil || r["walk_scheduled_at"] == nil || r["walk_attempt"] != 1.0 {
			t.Errorf("save %d: %v\nwant %+v", i, r, x)
		}
	}
}

// twoWaitsDefinition waits twice for the same signal.
const twoWaitsDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "first", "steps": [
    {"key": "first", "type": "wait_signal", "name": "record_changed", "timeout": "PT2H", "next": "second", "on_timeout": "done"},
    {"key": "second", "type": "wait_signal", "name": "record_changed", "timeout": "PT2H", "next": "done", "on_timeout": "done"},
    {"key": "done", "type": "end"}]}`

// signal_taken_seq covers every delivery the run received, used or dropped,
// also when the wait then timed out; one carried over a continue-as-new counts
// once a wait takes it, not before.
func TestPosition_CountsEverySignalTaken(t *testing.T) {
	e := migrated(t)
	w, f, v := newWorker(t, e), seedTenant(t, e), interpVersion(t, twoWaitsDefinition)
	type sent struct {
		seq   int64
		other bool // not the signal the run waits for
	}
	for _, c := range []struct {
		name          string
		sent          []sent
		continueAsNew bool
		// atContinue is the count when the run continues as new.
		atContinue, want float64
	}{
		{name: "used", sent: []sent{{1, false}}, want: 1},
		{name: "dropped, then the timeout", sent: []sent{{1, true}}, want: 1},
		{name: "dropped, then one used", sent: []sent{{1, true}, {2, false}}, want: 2},
		{name: "taken out of order", sent: []sent{{2, false}, {1, false}}, want: 2},
		{name: "carried and used", sent: []sent{{1, false}, {2, false}}, continueAsNew: true, atContinue: 1, want: 2},
		{name: "carried and dropped", sent: []sent{{1, false}, {2, true}}, continueAsNew: true, atContinue: 1, want: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := newInterpRun(t, e, w, f, v)
			for _, s := range c.sent {
				id := v.StepIDs["signal:record_changed"]
				if s.other {
					id = uuid.New()
				}
				// All at one time, in this order.
				run.deliverAt(time.Hour, signalToRun(t, e, run, s.seq, id))
			}
			if c.continueAsNew {
				run.env.RegisterDelayedCallback(func() { run.env.SetContinueAsNewSuggested(true) }, 30*time.Minute)
			}
			run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
			if c.continueAsNew {
				in, at := continuedInput(t, run.env.GetWorkflowError()), run.env.Now()
				if got := refRow(t, e, f.id, run.ref)["signal_taken_seq"]; got != c.atContinue {
					t.Errorf("%v signals taken when the run continued as new, want %v", got, c.atContinue)
				}
				run.wire(t)
				run.env.SetStartTime(at)
				run.env.ExecuteWorkflow(interp.WorkflowType, in)
			}
			if err := run.env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			row := refRow(t, e, f.id, run.ref)
			if row["signal_taken_seq"] != c.want || row["step_id"] != v.StepIDs["done"].String() {
				t.Errorf("%v signals taken at step %v, want %v at done (%s)", row["signal_taken_seq"], row["step_id"], c.want, v.StepIDs["done"])
			}
		})
	}
}

// CI-12: a run that continues as new again and again at a wait keeps its
// position. Only the note of the walk moves.
func TestCI12_ContinueAsNewKeepsThePosition(t *testing.T) {
	e := migrated(t)
	w, f, v := newWorker(t, e), seedTenant(t, e), interpVersion(t, positionDefinition)
	run := newInterpRun(t, e, w, f, v)
	run.env.RegisterDelayedCallback(func() { run.env.SetContinueAsNewSuggested(true) }, 30*time.Minute)
	run.env.ExecuteWorkflow(interp.WorkflowType, run.start)
	first := refRow(t, e, f.id, run.ref)
	if first["step_id"] != v.StepIDs["ask"].String() || first["wait_until"] == nil {
		t.Fatalf("the run continued as new at %v, want ask (%s) with the end of its wait", first["step_id"], v.StepIDs["ask"])
	}
	// again starts the next run of the chain; the server suggests that it
	// continues as new too, unless it is the last.
	again := func(last bool) {
		in, at := continuedInput(t, run.env.GetWorkflowError()), run.env.Now()
		run.wire(t)
		run.env.SetStartTime(at.Add(time.Second))
		run.env.SetContinueAsNewSuggested(!last)
		run.env.ExecuteWorkflow(interp.WorkflowType, in)
	}
	for i := 2; i <= 5; i++ {
		again(false)
		row, want := refRow(t, e, f.id, run.ref), maps.Clone(first)
		if row["walk_scheduled_at"] == first["walk_scheduled_at"] {
			t.Errorf("run %d did not save its first walk", i)
		}
		for _, k := range []string{"walk_step_id", "walk_scheduled_at", "walk_attempt"} {
			want[k] = row[k]
		}
		if !reflect.DeepEqual(row, want) {
			t.Errorf("run %d moved the position\nfrom %v\nto   %v", i, first, row)
		}
	}
	again(true)
	run.wantCompletedOnce(t, e)
}
