package backfill

import (
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
)

// FieldIndexPromote and FieldIndexDemote (ADR-006-A3 A3-5, I4, I6, I7;
// TICK-1220) move a field between its side table and its slot, px_<s>. The
// operator's request (internal/fieldindex/promote, T2b) has already done step
// 1 in its own transaction: promote assigned the slot and set promoting,
// demote set demoting. Both states turn the dual write on (A3-4): every
// record write fills both the side rows and px_<s>. The relay delivers the
// field_index.promote / field_index.demote outbox row to the tenant's
// coordinator, which runs the matching child, one at a time per tenant
// (PLAN-007 D-7-12), under t:<tenant>:<type>:<field>:<requested_version>.
//
// Promote: (2) barrier; (3) sweep, one batch at a time, with D10's pause;
// (4) storage = slot, barrier; (5) state = ready, barrier; (6) purge the
// field's side rows.
//
// Demote: (1) barrier; (2) rebuild the side rows (D10); (3) storage = side,
// barrier; (4) state = ready, barrier; (5) px_<s> = NULL in batches; (6)
// clear slot once no row of the type holds a value in it.
//
// Every step reads the field, its slot and its state from the registry row,
// and the field and tenant from the workflow id: nothing an activity acts on
// comes from an argument except a keyset cursor. A step acts only while the
// row is in the state it expects and otherwise changes nothing, so a replayed
// outbox row, a retried activity or a second child is a no-op, and a removal
// or another transition that got there first stops it.

// The transitions' activity names.
const (
	PromoteSweepActivity   = "field_index.PromoteSweep"
	PromoteStorageActivity = "field_index.PromoteStorage"
	PromoteReadyActivity   = "field_index.PromoteReady"
	PurgeSideActivity      = "field_index.PurgeSide"
	DemoteRebuildActivity  = "field_index.DemoteRebuild"
	DemoteStorageActivity  = "field_index.DemoteStorage"
	DemoteReadyActivity    = "field_index.DemoteReady"
	ClearSlotActivity      = "field_index.ClearSlot"
	FreeSlotActivity       = "field_index.FreeSlot"
)

// SlotInput is FieldIndexPromote's and FieldIndexDemote's input: the field,
// and on a continued run where it resumes. Cursor is the last record id the
// sweep (promote) or rebuild (demote) has done; Tail, when set, is the field
// id again and says both flips are done, so the run resumes at the last step
// (the purge, or the NULL sweep). References only (CI-7): the guard admits
// UUID values and nothing else, so the phase is told by which field is set.
type SlotInput struct {
	FieldID uuid.UUID  `json:"field_id"`
	Cursor  *uuid.UUID `json:"cursor,omitempty"`
	Tail    *uuid.UUID `json:"tail,omitempty"`
}

// Promote is FieldIndexPromote. Zero fields take the defaults.
type Promote struct {
	// MaxBatchesPerRun is how many batches one run takes before it continues
	// as new; 0 is DefaultMaxBatchesPerRun.
	MaxBatchesPerRun int
}

// Register adds p.Run to r as fieldindex.PromoteWorkflowType.
func (p *Promote) Register(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(p.Run, workflow.RegisterOptions{Name: fieldindex.PromoteWorkflowType})
}

func promoteRun(ctx workflow.Context, in SlotInput) error { return (&Promote{}).Run(ctx, in) }

// Run promotes one field (A3-5 steps 2 to 6). A run continued during the
// sweep skips the first barrier, which its first run ran; one continued
// during the purge skips to it.
func (p *Promote) Run(ctx workflow.Context, in SlotInput) error {
	if err := checkSlotInput(ctx, fieldindex.PromoteWorkflowType, in); err != nil {
		return err
	}
	maxBatches := orDefault(p.MaxBatchesPerRun)
	if in.Tail == nil {
		next, err := sweep(ctx, PromoteSweepActivity, in, maxBatches)
		if err != nil || next != nil {
			return orContinue(ctx, fieldindex.PromoteWorkflowType, next, err)
		}
		if err := flip(ctx, PromoteStorageActivity); err != nil {
			return err
		}
		if err := flip(ctx, PromoteReadyActivity); err != nil {
			return err
		}
	}
	return tail(ctx, fieldindex.PromoteWorkflowType, in.FieldID, maxBatches, PurgeSideActivity, "")
}

// Demote is FieldIndexDemote. Zero fields take the defaults.
type Demote struct {
	// MaxBatchesPerRun is how many batches one run takes before it continues
	// as new; 0 is DefaultMaxBatchesPerRun.
	MaxBatchesPerRun int
}

// Register adds d.Run to r as fieldindex.DemoteWorkflowType.
func (d *Demote) Register(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(d.Run, workflow.RegisterOptions{Name: fieldindex.DemoteWorkflowType})
}

func demoteRun(ctx workflow.Context, in SlotInput) error { return (&Demote{}).Run(ctx, in) }

// Run demotes one field (A3-5 demote steps 1 to 6).
func (d *Demote) Run(ctx workflow.Context, in SlotInput) error {
	if err := checkSlotInput(ctx, fieldindex.DemoteWorkflowType, in); err != nil {
		return err
	}
	maxBatches := orDefault(d.MaxBatchesPerRun)
	if in.Tail == nil {
		next, err := sweep(ctx, DemoteRebuildActivity, in, maxBatches)
		if err != nil || next != nil {
			return orContinue(ctx, fieldindex.DemoteWorkflowType, next, err)
		}
		if err := flip(ctx, DemoteStorageActivity); err != nil {
			return err
		}
		if err := flip(ctx, DemoteReadyActivity); err != nil {
			return err
		}
	}
	return tail(ctx, fieldindex.DemoteWorkflowType, in.FieldID, maxBatches, ClearSlotActivity, FreeSlotActivity)
}

// checkSlotInput refuses a run whose id is not a wt child's, or whose input
// names another field, or a tail that is not the field.
func checkSlotInput(ctx workflow.Context, wt string, in SlotInput) error {
	c, err := parseChildID(workflow.GetInfo(ctx).WorkflowExecution.ID, wt)
	if err != nil || c.field != in.FieldID || (in.Tail != nil && *in.Tail != in.FieldID) {
		return temporal.NewNonRetryableApplicationError("field index: input does not match the workflow id", ErrTypeNoChild, nil)
	}
	return nil
}

func orDefault(n int) int {
	if n <= 0 {
		return DefaultMaxBatchesPerRun
	}
	return n
}

// orContinue is err, or the continue-as-new of wt with next.
func orContinue(ctx workflow.Context, wt string, next *SlotInput, err error) error {
	if err != nil {
		return err
	}
	return workflow.NewContinueAsNewError(ctx, wt, *next)
}

func batchActivity(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: batchStartToClose, RetryPolicy: retryForever(time.Minute)})
}

// sweep runs the barrier, unless in resumes a sweep, then batches of act by
// keyset until the cursor runs out, with the adaptive pause between them
// (D10.4). It returns the input to continue as new with after maxBatches
// batches, or nil once the sweep is done.
func sweep(ctx workflow.Context, act string, in SlotInput, maxBatches int) (*SlotInput, error) {
	cursor := in.Cursor
	if cursor == nil {
		if err := barrier(ctx); err != nil {
			return nil, err
		}
	}
	bctx := batchActivity(ctx)
	var p fieldindex.Pacer
	for n := 0; ; n++ {
		if n == maxBatches && cursor != nil {
			return &SlotInput{FieldID: in.FieldID, Cursor: cursor}, nil
		}
		start := workflow.Now(ctx)
		var out Cursor
		if err := workflow.ExecuteActivity(bctx, act, Cursor{Cursor: cursor}).Get(bctx, &out); err != nil {
			return nil, err
		}
		if out.Cursor == nil {
			return nil, nil
		}
		cursor = out.Cursor
		if err := workflow.Sleep(ctx, p.Next(workflow.Now(ctx).Sub(start))); err != nil {
			return nil, err
		}
	}
}

// flip runs one registry flip, then the barrier: every writer that read the
// row before the flip has ended before the next step.
func flip(ctx workflow.Context, act string) error {
	sctx := shortActivity(ctx)
	if err := workflow.ExecuteActivity(sctx, act).Get(sctx, nil); err != nil {
		return err
	}
	return barrier(ctx)
}

// tail runs the last step: batches of act while one reports work left, with
// the adaptive pause between them, then, when final is set, final, which
// sends the run back to the batches while it finds work left. After
// maxBatches steps the run continues as new at its tail.
func tail(ctx workflow.Context, wt string, field uuid.UUID, maxBatches int, act, final string) error {
	bctx := batchActivity(ctx)
	var p fieldindex.Pacer
	for n := 0; ; n++ {
		if n == maxBatches {
			f := field
			return workflow.NewContinueAsNewError(ctx, wt, SlotInput{FieldID: field, Tail: &f})
		}
		start := workflow.Now(ctx)
		var out Pending
		if err := workflow.ExecuteActivity(bctx, act).Get(bctx, &out); err != nil {
			return err
		}
		if out.Field == nil && final != "" {
			if err := workflow.ExecuteActivity(bctx, final).Get(bctx, &out); err != nil {
				return err
			}
		}
		if out.Field == nil {
			return nil
		}
		if err := workflow.Sleep(ctx, p.Next(workflow.Now(ctx).Sub(start))); err != nil {
			return err
		}
	}
}
