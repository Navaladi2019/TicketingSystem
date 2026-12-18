package datesweep

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// WorkflowType is the sweep's registered workflow type: the outbox kind the
// relay starts it as, on nava-tq, with id t:<tenant>:date.sweep:<o>. The
// Authorizer allows only its start (annex 2, "Authorizer").
const WorkflowType = outbox.DateSweepKind

// The activity bounds (TICK-1577). Book is one short transaction. Sweep
// settles at most DefaultLimit records and heartbeats after each page and
// every 50 records, so SweepHeartbeatTimeout bounds a stuck page or record,
// and an attempt on a worker that died is retried after it.
const (
	BookStartToClose      = 10 * time.Second
	SweepStartToClose     = 50 * time.Minute
	SweepHeartbeatTimeout = time.Minute
	// SweepMaxAttempts bounds Sweep's retries. A run that runs out leaves
	// the next run, which Book has already committed, to sweep again.
	SweepMaxAttempts = 3
)

// BookRetryPolicy has no attempt limit: Book commits the next run, so a
// capped Book that ran out during an outage would end the tenant's chain.
// Book is idempotent (a retry after commit finds the head moved on and books
// nothing). NoRun and HeadNotFound are non-retryable.
func BookRetryPolicy() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval:    time.Second,
		BackoffCoefficient: 2,
		MaximumInterval:    time.Minute,
		MaximumAttempts:    0, // unlimited
	}
}

// SweepRetryPolicy is Sweep's, capped at SweepMaxAttempts.
func SweepRetryPolicy() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval:    time.Second,
		BackoffCoefficient: 2,
		MaximumInterval:    time.Minute,
		MaximumAttempts:    SweepMaxAttempts,
	}
}

// RegisterWorkflow adds Workflow to r as WorkflowType.
func RegisterWorkflow(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(Workflow, workflow.RegisterOptions{Name: WorkflowType})
}

// Workflow is date.sweep, run o of the tenant's chain. Its input is the
// relay's outbox.Delivery, which it does not read: Book takes o from the
// workflow id, and the tenant comes only from the guard.
//
//   - Book books the next run first, so a run that fails afterwards still
//     has a successor;
//   - Sweep then runs whatever Book did: a retry of a Book that had
//     committed books nothing, and that run must still sweep. Two sweeps of
//     one tenant may overlap; the record lock and the fired row let each
//     date fire once.
//
// It returns nothing, starts no child and never continues as new: the only
// way to the next run is Book's outbox row, which the head fences.
// TestWorkflowBooksThenSweepsAndStartsNothing enforces that.
func Workflow(ctx workflow.Context, _ outbox.Delivery) error {
	book := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: BookStartToClose,
		RetryPolicy:         BookRetryPolicy(),
	})
	if err := workflow.ExecuteActivity(book, BookActivity).Get(book, nil); err != nil {
		return err
	}
	sweep := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: SweepStartToClose,
		HeartbeatTimeout:    SweepHeartbeatTimeout,
		RetryPolicy:         SweepRetryPolicy(),
	})
	return workflow.ExecuteActivity(sweep, SweepActivity).Get(sweep, nil)
}
