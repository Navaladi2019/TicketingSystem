package interp

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// activityStartToClose bounds one NextStep or ApplyStep attempt. The P3-24
// contract caps it at 10 s (TICK-387): an attempt on a worker that died is
// retried only when it expires, so it sets how fast a crash recovers.
const activityStartToClose = 10 * time.Second

// The retry bounds of NextStep and ApplyStep (TICK-384 review): the SDK
// default retries forever, so a persistent retryable adapter fault would hold
// a run open with no end. With these, it fails the run after
// ActivityMaxAttempts attempts, about six minutes of backoff. A Rejection is
// non-retryable and ends the retries at once.
const (
	ActivityMaxAttempts        = 10
	activityInitialInterval    = time.Second
	activityMaximumInterval    = time.Minute
	activityBackoffCoefficient = 2.0
)

// ActivityRetryPolicy is the explicit RetryPolicy of NextStep and ApplyStep.
func ActivityRetryPolicy() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval:    activityInitialInterval,
		BackoffCoefficient: activityBackoffCoefficient,
		MaximumInterval:    activityMaximumInterval,
		MaximumAttempts:    ActivityMaxAttempts,
	}
}

// RegisterWorkflow adds Workflow to r as WorkflowType.
func RegisterWorkflow(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(Workflow, workflow.RegisterOptions{Name: WorkflowType})
}

// startPayload is the relay's start payload (D-3-12): both UUIDs, nothing
// else. The definition version is pinned here; the workflow never reads
// "latest".
type startPayload struct {
	DefinitionVersionID uuid.UUID `json:"definition_version_id"`
	RecordID            uuid.UUID `json:"record_id"`
}

// signalPayload is the payload of a delivery on SignalName.
type signalPayload struct {
	Signal uuid.UUID `json:"signal"`
}

// runRefs is RunInput.Refs, carried to the next run on continue-as-new: the
// step to resume at, and the deliveries this run received but did not act on
// yet, as two arrays of the same length (outbox id, signal id). UUIDs only,
// so outbox.ValidatePayload, and so the guard, accepts it.
//
// Cause is StepRef.Cause at the continue-as-new; a run continued before it
// existed has none and takes its start's outbox id.
type runRefs struct {
	Step          uuid.UUID   `json:"step"`
	Cause         uuid.UUID   `json:"cause,omitzero"`
	PendingOutbox []uuid.UUID `json:"pending_outbox,omitempty"`
	PendingSignal []uuid.UUID `json:"pending_signal,omitempty"`
}

// delivered is one signal delivery: its outbox id (the dedupe key, I7) and
// the signal id from its payload.
type delivered struct{ outbox, signal uuid.UUID }

// decodeStrict decodes raw into v, refusing unknown fields and trailing data.
func decodeStrict(raw json.RawMessage, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil {
		return false
	}
	return !dec.More()
}

// Workflow is nava.interpreter. Its input is the relay's outbox.Delivery
// (embedded in workerguard.RunInput) with payload {definition_version_id,
// record_id}; after a continue-as-new, Refs holds the step to resume at.
//
// It acts only on the Directive NextStep returns:
//   - timer: a timer of WaitSeconds, then NextStep for Next;
//   - wait_signal: the SignalName channel, deduped on the outbox id, with a
//     WaitSeconds timeout; on the signal NextStep for Next with Signal set, on
//     the timeout NextStep for OnTimeout;
//   - update_record: ApplyStep, then NextStep for Next;
//   - apply: ApplyStep, then NextStep for the step it answers, with the way out
//     it answers as FromExit;
//   - agent: the step's agent runs as a child workflow; once it has ended,
//     NextStep for the step its outcome names (agentstep.go);
//   - agent_wait: a wake or a timer until DueAt, then NextStep for the same step;
//   - end: CloseWorkflowRef, then return.
//
// A run that fails or is cancelled closes its workflow_ref row too, with the
// step and a code, and then returns its own error (closeFailed).
//
// Either activity refused because the tenant is suspended is run again after
// reactivation (executeStep, hold.go).
//
// It continues as new, when the server suggests it, only between steps: after
// NextStep returns and before the Directive's wait starts, never during one,
// because Refs carries only the step and a new run would restart the wait. The
// wait for an agent is the exception: the new run finds the same agent.
func Workflow(ctx workflow.Context, in workerguard.RunInput) error {
	var at position
	err := interpret(ctx, in, &at)
	if err == nil || at.closing || workflow.IsContinueAsNewError(err) {
		return err
	}
	closeFailed(ctx, at, err)
	return err
}

// position is where a run is, for the close of one that fails.
type position struct {
	// version is the run's definition version; uuid.Nil until its input is
	// known to be good.
	version uuid.UUID
	// step is the step a NextStep call began at while it runs (uuid.Nil is the
	// start step), then the step of the Directive it returned.
	step uuid.UUID
	// closing: every step succeeded and the run is closing its row. If that
	// fails, the run is not marked failed.
	closing bool
}

// closeFailed closes the row of a run that is about to fail with err
// (TICK-1676, ADR-024 D7). It runs on a disconnected context, so a cancelled
// run closes too, and is bounded like the steps. What becomes of it changes
// nothing: the run fails with err.
//
// Runs that failed before this existed have no close in their history, so it
// is behind workflow.GetVersion: without it they no longer replay
// (failed-apply.json, failed-next.json).
func closeFailed(ctx workflow.Context, at position, err error) {
	if workflow.GetVersion(ctx, "interp-close-on-failure", workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return
	}
	dctx, cancel := workflow.NewDisconnectedContext(ctx)
	defer cancel()
	dctx = workflow.WithActivityOptions(dctx, workflow.ActivityOptions{
		StartToCloseTimeout: activityStartToClose,
		RetryPolicy:         ActivityRetryPolicy(),
	})
	in := workerguard.CloseInput{Step: at.step, Code: workerguard.FailureCode(err), Version: at.version}
	if cerr := workflow.ExecuteActivity(dctx, workerguard.CloseWorkflowRefActivity, in).Get(dctx, nil); cerr != nil {
		// The guard already withheld any text of the adapter's.
		workflow.GetLogger(ctx).Warn("a failed run could not close its workflow_ref row", "error", cerr)
	}
}

// interpret is Workflow without the close of a run that fails. It keeps at up
// to date.
func interpret(ctx workflow.Context, in workerguard.RunInput, at *position) error {
	var start startPayload
	if !decodeStrict(in.Payload, &start) || start.DefinitionVersionID == uuid.Nil || start.RecordID == uuid.Nil {
		return workerguard.Rejected(workerguard.RejectInput)
	}
	var refs runRefs
	if len(in.Refs) > 0 && (!decodeStrict(in.Refs, &refs) || len(refs.PendingOutbox) != len(refs.PendingSignal)) {
		return workerguard.Rejected(workerguard.RejectInput)
	}
	at.version = start.DefinitionVersionID
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: activityStartToClose,
		RetryPolicy:         ActivityRetryPolicy(),
	})
	r := &run{
		in:      in,
		ch:      workflow.GetSignalChannel(ctx, SignalName),
		pending: make([]delivered, 0, len(refs.PendingOutbox)),
	}
	for i := range refs.PendingOutbox {
		r.pending = append(r.pending, delivered{outbox: refs.PendingOutbox[i], signal: refs.PendingSignal[i]})
	}
	// The cause is the start delivery until a signal resumes the run
	// (D-3-29): a reference, resolved under RLS by whoever writes.
	cause := refs.Cause
	if cause == uuid.Nil {
		cause = in.OutboxID
	}
	ref := StepRef{DefinitionVersionID: start.DefinitionVersionID, RecordID: start.RecordID, Step: refs.Step, Cause: cause}
	for {
		var d workerguard.Directive
		at.step = ref.Step
		if err := executeStep(ctx, NextStepActivity, ref, &d); err != nil {
			return err
		}
		at.step = d.Step
		if workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			return r.continueAsNew(ctx, d.Step, ref.Cause)
		}
		// What the next NextStep says about the step just returned
		// (TICK-1589). waitSignal sets Taken, and FromExit on a timeout;
		// apply sets FromExit to what ApplyStep answered.
		from, exit := d.Step, workerguard.ExitID(workerguard.ExitNext)
		ref.Signal, ref.Taken, ref.From, ref.FromExit = nil, nil, &from, &exit
		var (
			next uuid.UUID
			err  error
		)
		switch d.Kind {
		case workerguard.KindTimer:
			if err = workflow.NewTimer(ctx, seconds(d.WaitSeconds)).Get(ctx, nil); err == nil {
				next, err = follow(d.Next)
			}
		case workerguard.KindWaitSignal:
			next, err = r.waitSignal(ctx, d, &ref)
		case workerguard.KindUpdateRecord:
			apply := StepRef{DefinitionVersionID: ref.DefinitionVersionID, RecordID: ref.RecordID, Step: d.Step, Cause: ref.Cause}
			if err = executeStep(ctx, ApplyStepActivity, apply, nil); err == nil {
				next, err = follow(d.Next)
			}
		case workerguard.KindApply:
			apply := StepRef{DefinitionVersionID: ref.DefinitionVersionID, RecordID: ref.RecordID, Step: d.Step, Cause: ref.Cause}
			var res ApplyResult
			if err = executeStep(ctx, ApplyStepActivity, apply, &res); err == nil {
				ref.FromExit = &res.Exit
				next, err = follow(&res.Next)
			}
		case workerguard.KindAgent:
			step := StepRef{DefinitionVersionID: ref.DefinitionVersionID, RecordID: ref.RecordID, Step: d.Step, Cause: ref.Cause}
			var res ApplyResult
			if res, err = r.agent(ctx, step); err == nil {
				ref.FromExit = &res.Exit
				next, err = follow(&res.Next)
			}
		case workerguard.KindAgentWait:
			// The rows decide, so the run asks again at the same step, which it
			// has not left.
			if err = r.agentWait(ctx, d.DueAt); err == nil {
				ref.From, ref.FromExit = nil, nil
				next = d.Step
			}
		case workerguard.KindEnd:
			at.closing = true
			// Every step is done, so a cancel that arrives now does not end the
			// run before its row is closed (TICK-1946). No GetVersion: before,
			// a cancel here ended the run in the same workflow task, so no open
			// run has one behind it in its history.
			dctx, cancel := workflow.NewDisconnectedContext(ctx)
			defer cancel()
			return workerguard.CloseWorkflowRef(dctx)
		default:
			// The guard refuses any other Kind in a recorded result, so this
			// is a backstop: a fixed failure, never a panic (AR-042).
			return workerguard.Rejected(workerguard.RejectDirective)
		}
		if err != nil {
			return err
		}
		ref.Step = next
	}
}

// run is one run's signal state.
type run struct {
	in      workerguard.RunInput
	ch      workflow.ReceiveChannel
	pending []delivered
}

func seconds(n int32) time.Duration { return time.Duration(n) * time.Second }

// follow dereferences a Directive edge; the guard makes a nil one
// unreachable, and it fails the run rather than panic.
func follow(id *uuid.UUID) (uuid.UUID, error) {
	if id == nil || *id == uuid.Nil {
		return uuid.Nil, workerguard.Rejected(workerguard.RejectDirective)
	}
	return *id, nil
}

// waitSignal waits for the Directive's signal, or its timeout. One timer runs
// for the whole wait. A delivery is applied only if its signal is the one
// awaited and its outbox id is new (AppliedSignals, I7); others are dropped.
// On the signal it sets ref.Signal and returns Next, on the timeout OnTimeout.
//
// Every delivery it takes, dropped ones too, becomes ref.Taken: the run will
// never look at it again (ADR-021 "Saving workflow positions").
func (r *run) waitSignal(ctx workflow.Context, d workerguard.Directive, ref *StepRef) (uuid.UUID, error) {
	if d.Signal == nil {
		return uuid.Nil, workerguard.Rejected(workerguard.RejectDirective)
	}
	want := *d.Signal
	// Deliveries carried from the previous run come first, in arrival order.
	for len(r.pending) > 0 {
		p := r.pending[0]
		r.pending = r.pending[1:]
		ref.take(p.outbox)
		if p.signal == want && r.in.Seen.TryApply(ctx, p.outbox) {
			ref.Signal, ref.Cause = &want, p.outbox
			return follow(d.Next)
		}
	}
	timerCtx, cancel := workflow.WithCancel(ctx)
	defer cancel()
	timer := workflow.NewTimer(timerCtx, seconds(d.WaitSeconds))
	for {
		var (
			got      outbox.Delivery
			received bool
			timerErr error
			fired    bool
		)
		sel := workflow.NewSelector(ctx)
		sel.AddReceive(r.ch, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, &got)
			received = true
		})
		sel.AddFuture(timer, func(f workflow.Future) {
			fired = true
			timerErr = f.Get(ctx, nil)
		})
		sel.Select(ctx)
		if fired {
			if timerErr != nil {
				return uuid.Nil, timerErr
			}
			exit := workerguard.ExitID(workerguard.ExitOnTimeout)
			ref.FromExit = &exit
			return follow(d.OnTimeout)
		}
		if !received {
			continue
		}
		ref.take(got.OutboxID)
		if sig, ok := signalOf(got); ok && sig == want && r.in.Seen.TryApply(ctx, got.OutboxID) {
			ref.Signal, ref.Cause = &want, got.OutboxID
			return follow(d.Next)
		}
	}
}

// take records the delivery id as the last one taken. uuid.Nil names none.
func (s *StepRef) take(id uuid.UUID) {
	if id != uuid.Nil {
		s.Taken = &id
	}
}

// signalOf reads the signal id from a delivery's payload.
func signalOf(d outbox.Delivery) (uuid.UUID, bool) {
	var p signalPayload
	if !decodeStrict(d.Payload, &p) || p.Signal == uuid.Nil {
		return uuid.Nil, false
	}
	return p.Signal, true
}

// keep puts a delivery that arrived during another wait behind the ones a later
// waitSignal looks at first. One that names no signal can answer no wait.
func (r *run) keep(got outbox.Delivery) {
	if sig, ok := signalOf(got); ok && got.OutboxID != uuid.Nil {
		r.pending = append(r.pending, delivered{outbox: got.OutboxID, signal: sig})
	}
}

// continueAsNew carries step, the applied-signal set and every delivery not
// yet acted on (carried, and still buffered on the channel) to a new run.
func (r *run) continueAsNew(ctx workflow.Context, step, cause uuid.UUID) error {
	for {
		var got outbox.Delivery
		if !r.ch.ReceiveAsync(&got) {
			break
		}
		r.keep(got)
	}
	refs := runRefs{Step: step, Cause: cause}
	for _, p := range r.pending {
		refs.PendingOutbox = append(refs.PendingOutbox, p.outbox)
		refs.PendingSignal = append(refs.PendingSignal, p.signal)
	}
	b, err := json.Marshal(refs)
	if err != nil {
		return workerguard.Rejected(workerguard.RejectInput)
	}
	in := r.in
	in.Refs = b
	return workflow.NewContinueAsNewError(ctx, WorkflowType, in)
}
