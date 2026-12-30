package interp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp/interptest"
)

// A run that fails closes its workflow_ref row with the step, the code and its
// definition version, and still fails with its own error (TICK-1676, ADR-024
// D7). What the activity then writes is in internal/workerguard.

// failsAfter is a RecordReader that reads the file records n times and then
// fails with errAdapterDown.
type failsAfter struct {
	interptest.FileRecords
	n    int32
	seen *atomic.Int32
}

func (r failsAfter) Read(ctx context.Context, tenant, record uuid.UUID) (map[string]any, int64, error) {
	if r.seen.Add(1) > r.n {
		return nil, 0, errAdapterDown
	}
	return r.FileRecords.Read(ctx, tenant, record)
}

// wantCloseOptions: the close of a failed run is bounded like the steps, so a
// database that stays down cannot hold the run open for good.
func (h *harness) wantCloseOptions() {
	h.t.Helper()
	for _, s := range h.scheduledOptions() {
		if s.activity != workerguard.CloseWorkflowRefActivity {
			continue
		}
		if s.options.StartToCloseTimeout != 10*time.Second || !reflect.DeepEqual(s.options.RetryPolicy, interp.ActivityRetryPolicy()) {
			h.t.Errorf("the close ran with timeout %v and policy %+v, want 10s and ActivityRetryPolicy", s.options.StartToCloseTimeout, s.options.RetryPolicy)
		}
	}
}

// CI-5: ApplyStep refused. Every refusal has its own word.
func TestRefusedApplyStepClosesTheRun(t *testing.T) {
	for word, tc := range map[string]struct {
		err  error
		want workerguard.Rejection
	}{
		"not_found":          {interp.ErrNotFound, workerguard.RejectNotFound},
		"validation":         {interp.ErrValidation, workerguard.RejectValidation},
		"illegal_transition": {interp.ErrIllegalTransition, workerguard.RejectTransition},
		"forbidden":          {interp.ErrForbidden, workerguard.RejectForbidden},
		"loop_limit":         {interp.ErrLoopLimit, workerguard.RejectLoopLimit},
		"run_closed":         {interp.ErrRunClosed, workerguard.RejectRunClosed},
	} {
		t.Run(word, func(t *testing.T) {
			h, f, version, record := v1(t, "high")
			h.writer.Fail = fmt.Errorf("adapter: %w", tc.err)
			h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
			h.start(version, record)
			wantRejected(t, h.env.GetWorkflowError(), tc.want)
			h.wantClosedAsFailed(f.id(t, "mark_approved"), word, version)
			h.wantCloseOptions()
			h.wantNoDenies()
		})
	}
}

// CI-5: a NextStep call fails at the step it began at. At the start step that
// is no step: the activity looks the start step up.
func TestFailedNextStepClosesTheRun(t *testing.T) {
	t.Run("refused at the start step", func(t *testing.T) {
		h := newHarness(t, tenantA)
		version, record := uuid.New(), uuid.New() // no such record
		h.install(tenantA, version, fixtureV1(t))
		h.start(version, record)
		wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectNotFound)
		h.wantClosedAsFailed(uuid.Nil, "not_found", version)
		h.wantNoDenies()
	})
	t.Run("out of attempts at a later step", func(t *testing.T) {
		var seen atomic.Int32
		h := newHarness(t, tenantA, withRecords(func(root string) interp.RecordReader {
			return failsAfter{interptest.FileRecords{Root: root}, 1, &seen}
		}))
		f := fixtureV1(t)
		version, record := uuid.New(), uuid.New()
		h.install(tenantA, version, f)
		h.putRecord(tenantA, record, map[string]any{"priority": "high"})
		h.start(version, record)
		wantOpaque(t, h.env.GetWorkflowError())
		if got := seen.Load(); got != 1+interp.ActivityMaxAttempts {
			t.Errorf("%d reads, want 1 and then %d attempts", got, interp.ActivityMaxAttempts)
		}
		// The call began at is_high, the step after the timer.
		h.wantClosedAsFailed(f.id(t, "is_high"), "other", version)
	})
}

// CI-5: with bad input there is no version to name, so no step either.
func TestBadInputClosesTheRun(t *testing.T) {
	good := startInput(t, uuid.New(), uuid.New())
	bad := good
	bad.Payload = json.RawMessage(`{"definition_version_id":"` + uuid.NewString() + `"}`)
	for name, in := range map[string]workerguard.RunInput{
		"payload": {Delivery: bad},
		"refs":    {Delivery: good, Refs: json.RawMessage(`{"stage":"` + uuid.NewString() + `"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, tenantA)
			h.env.ExecuteWorkflow(interp.WorkflowType, in)
			wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectInput)
			h.wantClosedAsFailed(uuid.Nil, "bad_input", uuid.Nil)
			h.wantCloseOptions()
			h.wantNoDenies()
		})
	}
}

// An error of neither activity has the step of the last Directive.
func TestBadDirectiveClosesTheRunAtItsStep(t *testing.T) {
	h := newHarness(t, tenantA, withoutGuard())
	step, version := uuid.New(), uuid.New()
	h.env.RegisterActivityWithOptions(func(context.Context, interp.StepRef) (workerguard.Directive, error) {
		return workerguard.Directive{Step: step, Kind: "close_ticket"}, nil
	}, activity.RegisterOptions{Name: interp.NextStepActivity})
	h.start(version, uuid.New())
	wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectDirective)
	h.wantClosedAsFailed(step, "directive_invalid", version)
}

// A step whose worker never answers ends as a Temporal timeout.
func TestTimedOutStepClosesTheRunAsTimeout(t *testing.T) {
	h, f, version, record := v1(t, "high")
	h.env.RegisterActivityWithOptions(func(context.Context, interp.StepRef) error {
		return temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, nil)
	}, activity.RegisterOptions{Name: interp.ApplyStepActivity})
	h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
	h.start(version, record)
	if err := h.env.GetWorkflowError(); !temporal.IsTimeoutError(err) {
		t.Fatalf("error %v, want a timeout", err)
	}
	h.wantClosedAsFailed(f.id(t, "mark_approved"), "timeout", version)
}

// CI-5: a run that fails while its tenant is suspended still closes: the
// close is not held, and reads no tenant state.
func TestRunThatFailsWhileSuspendedStillCloses(t *testing.T) {
	states := &tenantStates{script: []string{stateActive}, state: map[uuid.UUID]string{tenantA: stateSuspended}}
	h := newHarness(t, tenantA, withTenants(states))
	version, record := uuid.New(), uuid.New() // no such record
	h.install(tenantA, version, fixtureV1(t))
	h.start(version, record)
	wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectNotFound)
	h.wantClosedAsFailed(uuid.Nil, "not_found", version)
	if n := h.count(interp.AwaitTenantActiveActivity); n != 0 || states.reads != 1 {
		t.Errorf("%d holds and %d state reads, want none and the step's own", n, states.reads)
	}
}

// The run fails with its own error, whatever its close did.
func TestRunFailsWithItsOwnErrorWhenTheCloseFailsToo(t *testing.T) {
	for name, tc := range map[string]struct {
		err   error
		calls int
	}{
		"no row":        {temporal.NewNonRetryableApplicationError("workflow_ref: no row for this workflow", workerguard.ErrTypeWorkflowRef, nil), 1},
		"database down": {errAdapterDown, interp.ActivityMaxAttempts},
	} {
		t.Run(name, func(t *testing.T) {
			h, f, version, record := v1(t, "high")
			h.writer.Fail, h.closeErr = interp.ErrValidation, tc.err
			h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
			h.start(version, record)
			wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectValidation)
			if n := h.closeCount(); n != tc.calls {
				t.Errorf("CloseWorkflowRef ran %d times, want %d", n, tc.calls)
			}
		})
	}
}

// A run whose steps all succeeded, but whose last close failed, is not marked
// failed: the close's error is returned as before, and there is no second one.
func TestFailedCloseAtTheEndIsNotAFailedRun(t *testing.T) {
	h, _, version, record := v1(t, "low")
	h.closeErr = temporal.NewNonRetryableApplicationError("workflow_ref: no row for this workflow", workerguard.ErrTypeWorkflowRef, nil)
	h.start(version, record)
	var app *temporal.ApplicationError
	if err := h.env.GetWorkflowError(); !errors.As(err, &app) || app.Type() != workerguard.ErrTypeWorkflowRef {
		t.Fatalf("error %v, want the close's own", err)
	}
	if got := h.closeInputs(); len(got) != 1 || got[0] != nil {
		t.Errorf("CloseWorkflowRef inputs %v, want one call with no input", got)
	}
}

// A run cancelled in Temporal still closes, as cancelled, although its own
// context is done.
func TestCancelledHoldCloses(t *testing.T) {
	h, _, version, record := held(t, tenantA, &tenantStates{state: map[uuid.UUID]string{tenantA: stateSuspended}})
	h.env.RegisterDelayedCallback(h.env.CancelWorkflow, 2*time.Hour)
	h.start(version, record)
	if err := h.env.GetWorkflowError(); !temporal.IsCanceledError(err) {
		t.Fatalf("error %v, want cancelled", err)
	}
	h.wantClosedAsFailed(uuid.Nil, "canceled", version)
}

// A run cancelled while it closes at its end step has done all its steps: the
// close is not cancelled with it, and the run completes (TICK-1946). Before,
// the run ended as cancelled and its row could stay open for good.
func TestCancelDuringTheLastCloseCompletes(t *testing.T) {
	h, _, version, record := v1(t, "low")
	h.onClose = h.env.CancelWorkflow
	h.start(version, record)
	h.wantCompleted()
	if got := h.closeInputs(); len(got) != 1 || got[0] != nil {
		t.Errorf("CloseWorkflowRef inputs %v, want one call with no input", got)
	}
}

// A run that continues as new is not over: its row stays open.
func TestContinueAsNewDoesNotClose(t *testing.T) {
	h, _, version, record := v1(t, "high")
	h.env.SetContinueAsNewSuggested(true)
	h.start(version, record)
	h.continued()
	if n := h.closeCount(); n != 0 {
		t.Errorf("CloseWorkflowRef ran %d times, want 0", n)
	}
}
