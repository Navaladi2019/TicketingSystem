package schemabackfill

import (
	"encoding/json"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// Defaults of the workflow.
const (
	// DefaultAdmitWait is the first wait of a job whose tenant has another
	// job active; each wait doubles, up to DefaultAdmitWaitMax (P10-06
	// item 2).
	DefaultAdmitWait    = 10 * time.Second
	DefaultAdmitWaitMax = 60 * time.Second
	// DefaultR6After is how long a failed_records job waits before its R6
	// check (D-10-3).
	DefaultR6After = 7 * 24 * time.Hour
	// DefaultAdmittedPoll is how often the workflow asks whether its Slot
	// admitted the job (TICK-1208).
	DefaultAdmittedPoll = time.Second
)

// Activity bounds. Every activity retries without an attempt cap, backing
// off to a minute; only ErrTypeNoJob is non-retryable. A page is 100
// records of a few milliseconds each; the fill is the heaviest statement.
const (
	shortStartToClose   = 30 * time.Second
	pageStartToClose    = 5 * time.Minute
	fillStartToClose    = 30 * time.Minute
	barrierStartToClose = 24 * time.Hour
	barrierHeartbeat    = 30 * time.Second
	// A held slot lives as long as the job runs; its heartbeat (every
	// DefaultSlotBeat) is what frees it, through a retry elsewhere, when a
	// worker dies.
	slotStartToClose = 30 * 24 * time.Hour
	// DefaultSlotHeartbeat is the Slot's heartbeat timeout. The SDK sends a
	// heartbeat at most every 0.8 of it, and a release or cancel reaches a
	// held Slot on such a heartbeat; a dead worker's slot is retried after
	// it.
	DefaultSlotHeartbeat = 10 * time.Second
)

// Workflow is schema.backfill. Zero fields take the defaults.
type Workflow struct {
	AdmitWait, AdmitWaitMax time.Duration
	R6After                 time.Duration
	AdmittedPoll            time.Duration
	SlotHeartbeat           time.Duration
	// PauseStart is the pause controller's start value and floor between
	// pages (NAVA_SCHEMA_BACKFILL_PAUSE_START, TICK-927); 0 turns the pause
	// off. Nil: fieldindex.InitialPause. A run records the value once, as a
	// side effect, so a worker restarted with another value replays it
	// unchanged.
	PauseStart *time.Duration
}

// pauseStartChange gates the recorded pause start: runs started before it
// replay with the default pacer and no marker (TICK-927).
const pauseStartChange = "pause-start"

// pacer is the run's pause controller. The configured start value is read
// once through a side effect, so a replay on a worker with another
// NAVA_SCHEMA_BACKFILL_PAUSE_START, where a 0 pause starts no timer, stays
// deterministic.
func (w *Workflow) pacer(ctx workflow.Context) (fieldindex.Pacer, error) {
	if workflow.GetVersion(ctx, pauseStartChange, workflow.DefaultVersion, 1) == workflow.DefaultVersion {
		return fieldindex.Pacer{}, nil
	}
	conf := int64(-1)
	if w.PauseStart != nil {
		conf = int64(*w.PauseStart)
	}
	var start int64
	if err := workflow.SideEffect(ctx, func(workflow.Context) any { return conf }).Get(&start); err != nil {
		return fieldindex.Pacer{}, err
	}
	if start < 0 {
		return fieldindex.Pacer{}, nil
	}
	return fieldindex.NewPacer(time.Duration(start)), nil
}

// RegisterWorkflow adds schema.backfill to r with the defaults. It is the
// form the handbook build parses (docs/handbook/build/build.py
// GO_REGISTER_FUNCS).
func RegisterWorkflow(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(run, workflow.RegisterOptions{Name: WorkflowType})
}

func run(ctx workflow.Context, in outbox.Delivery) error { return (&Workflow{}).Run(ctx, in) }

// Register adds w.Run to r as WorkflowType.
func (w *Workflow) Register(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(w.Run, workflow.RegisterOptions{Name: WorkflowType})
}

func retryForever() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute,
		NonRetryableErrorTypes: []string{ErrTypeNoJob}}
}

func withActivity(ctx workflow.Context, startToClose, heartbeat time.Duration) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: startToClose, HeartbeatTimeout: heartbeat, RetryPolicy: retryForever()})
}

// Run is one job, t:<tenant>:schema.backfill:<entity_definition_id>:<target_version>
// (D2). Its input is the relay's outbox.Delivery, references only, with no
// tenant: the job is the workflow id's, and a start payload naming another
// definition is refused before anything runs. Then:
//
//  1. admission: the Slot activity takes one of the pool-wide slots
//     (D7, TICK-1208) and admits the job, then holds the slot; the workflow
//     sees the admission through Admitted. While no slot is free or another
//     job of the tenant is active, the job stays pending and the workflow
//     waits on a timer, 10 s backing off to 60 s (P10-06), and asks again;
//  2. the barrier (D9 of ADR-006);
//  3. the fill and the flip to running, one transaction;
//  4. pages until the queue is empty, with the ADR-006 D10 pause between
//     them; a page that finds the job superseded ends the run;
//  5. the end, done or failed_records, then the slot is released; after
//     failed_records, a timer of R6After and the R6 check. While it waits
//     the job holds no filling/running state and no slot, so it blocks no
//     admission.
//
// The slot is released on every way the run ends after admission: the end,
// a supersede, an error and a cancel (see slot.release).
func (w *Workflow) Run(ctx workflow.Context, in outbox.Delivery) error {
	j, err := ParseWorkflowID(workflow.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil {
		return noJob("workflow id is not a job's")
	}
	if !payloadMatches(in.Payload, j) {
		return noJob("start payload names another entity definition")
	}
	short := withActivity(ctx, shortStartToClose, 0)

	held, err := w.admit(ctx, short)
	if err != nil || held == nil {
		return err
	}
	defer held.release(ctx)

	bctx := withActivity(ctx, barrierStartToClose, barrierHeartbeat)
	if err := workflow.ExecuteActivity(bctx, BarrierActivity).Get(ctx, nil); err != nil {
		return err
	}
	var f FillResult
	if err := workflow.ExecuteActivity(withActivity(ctx, fillStartToClose, 0), FillActivity).Get(ctx, &f); err != nil {
		return err
	}
	if f.Ended != nil {
		return nil
	}

	pctx := withActivity(ctx, pageStartToClose, 0)
	p, err := w.pacer(ctx)
	if err != nil {
		return err
	}
	var cursor Cursor
	for {
		start := workflow.Now(ctx)
		var out PageResult
		if err := workflow.ExecuteActivity(pctx, PageActivity, cursor).Get(ctx, &out); err != nil {
			return err
		}
		if out.Ended != nil {
			return nil
		}
		if out.Next == nil {
			break
		}
		cursor = Cursor{After: out.Next}
		if err := workflow.Sleep(ctx, p.Next(workflow.Now(ctx).Sub(start))); err != nil {
			return err
		}
	}

	var e EndResult
	if err := workflow.ExecuteActivity(short, EndActivity).Get(ctx, &e); err != nil {
		return err
	}
	held.release(ctx)
	if e.FailedRecords == nil {
		return nil
	}
	if err := workflow.Sleep(ctx, w.r6After()); err != nil {
		return err
	}
	return workflow.ExecuteActivity(short, R6Activity).Get(ctx, nil)
}

// heldSlot is a running Slot activity that admitted the job.
type heldSlot struct {
	f        workflow.Future
	cancel   workflow.CancelFunc
	released bool
}

// release cancels the Slot and waits, on a disconnected context so a
// cancelled run waits too, until it has closed its connection and so freed
// the slot. A second call does nothing.
func (h *heldSlot) release(ctx workflow.Context) {
	if h.released {
		return
	}
	h.released = true
	h.cancel()
	dctx, _ := workflow.NewDisconnectedContext(ctx)
	_ = h.f.Get(dctx, nil)
}

// admit runs Slot until it admits the job (a held slot is returned) or
// reports it ended (nil, nil). A Slot that returns with neither left the job
// pending: the workflow waits, backing off, and starts another.
func (w *Workflow) admit(ctx workflow.Context, short workflow.Context) (*heldSlot, error) {
	wait := w.admitWait()
	for {
		sctx, cancel := workflow.WithCancel(ctx)
		f := workflow.ExecuteActivity(workflow.WithActivityOptions(sctx, workflow.ActivityOptions{
			StartToCloseTimeout: slotStartToClose, HeartbeatTimeout: w.slotHeartbeat(),
			WaitForCancellation: true, RetryPolicy: retryForever()}), SlotActivity)
		admitted, err := w.awaitAdmission(ctx, short, f)
		if err != nil {
			cancel()
			return nil, err
		}
		if admitted {
			return &heldSlot{f: f, cancel: cancel}, nil
		}
		cancel()
		var r SlotResult
		if err := f.Get(ctx, &r); err != nil {
			return nil, err
		}
		if r.Ended != nil {
			return nil, nil
		}
		if err := workflow.Sleep(ctx, wait); err != nil {
			return nil, err
		}
		wait = min(wait*2, w.admitWaitMax())
	}
}

// awaitAdmission waits until Slot f returns (false) or Admitted reports the
// job admitted (true), asking every AdmittedPoll.
func (w *Workflow) awaitAdmission(ctx, short workflow.Context, f workflow.Future) (bool, error) {
	for {
		done := false
		tctx, cancelTimer := workflow.WithCancel(ctx)
		sel := workflow.NewSelector(ctx)
		sel.AddFuture(f, func(workflow.Future) { done = true })
		sel.AddFuture(workflow.NewTimer(tctx, w.admittedPoll()), func(workflow.Future) {})
		sel.Select(ctx)
		cancelTimer()
		if done {
			return false, nil
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var a AdmittedResult
		if err := workflow.ExecuteActivity(short, AdmittedActivity).Get(ctx, &a); err != nil {
			return false, err
		}
		if a.Admitted != nil {
			return true, nil
		}
	}
}

// payloadMatches reports whether a start payload is the job's: absent or {}
// (a test start), or {"entity_definition_id": the id's definition}. The
// relay refuses any other row before Temporal (contract C3).
func payloadMatches(p json.RawMessage, j Job) bool {
	if len(p) == 0 || string(p) == "{}" || string(p) == "null" {
		return true
	}
	var v map[string]string
	if json.Unmarshal(p, &v) != nil {
		return false
	}
	d, ok := v["entity_definition_id"]
	return ok && len(v) == 1 && d == j.Definition.String()
}

func (w *Workflow) admitWait() time.Duration {
	if w.AdmitWait > 0 {
		return w.AdmitWait
	}
	return DefaultAdmitWait
}

func (w *Workflow) admitWaitMax() time.Duration {
	if w.AdmitWaitMax > 0 {
		return w.AdmitWaitMax
	}
	return DefaultAdmitWaitMax
}

func (w *Workflow) admittedPoll() time.Duration {
	if w.AdmittedPoll > 0 {
		return w.AdmittedPoll
	}
	return DefaultAdmittedPoll
}

func (w *Workflow) slotHeartbeat() time.Duration {
	if w.SlotHeartbeat > 0 {
		return w.SlotHeartbeat
	}
	return DefaultSlotHeartbeat
}

func (w *Workflow) r6After() time.Duration {
	if w.R6After > 0 {
		return w.R6After
	}
	return DefaultR6After
}
