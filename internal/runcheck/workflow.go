package runcheck

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// WorkflowType is the check's registered workflow type: the outbox kind the
// relay starts it as, on nava-tq, with id t:<tenant>:run.check:<o>. The
// Authorizer allows only its start (temporal-server/authz).
const WorkflowType = outbox.RunCheckKind

// The activity bounds. Book is one short transaction. Check heartbeats before
// every run it asks about, and one call to Temporal takes at most 10 seconds,
// so CheckHeartbeatTimeout bounds a stuck one.
const (
	BookStartToClose      = 10 * time.Second
	CheckStartToClose     = 50 * time.Minute
	CheckHeartbeatTimeout = time.Minute
	// CheckMaxAttempts bounds Check's retries. A check that runs out leaves
	// the next one, which Book has already committed, to ask again.
	CheckMaxAttempts = 3
)

// retryPolicy has no attempt limit with attempts 0, as Book needs: it commits
// the next check, so a Book that gave up during an outage would end the
// tenant's chain. Booking twice changes nothing.
func retryPolicy(attempts int32) *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval:    time.Second,
		BackoffCoefficient: 2,
		MaximumInterval:    time.Minute,
		MaximumAttempts:    attempts,
	}
}

// RegisterWorkflow adds Workflow to r as WorkflowType.
func RegisterWorkflow(r worker.WorkflowRegistry) {
	r.RegisterWorkflowWithOptions(Workflow, workflow.RegisterOptions{Name: WorkflowType})
}

// Workflow is run.check, one check of one tenant (ADR-024 D7). It books the
// next check first, so that one that fails afterwards still has a successor,
// and then checks. Its input is the relay's outbox.Delivery, which it does not
// read: the tenant comes only from the guard. It returns nothing, starts no
// child and never continues as new.
func Workflow(ctx workflow.Context, _ outbox.Delivery) error {
	b := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: BookStartToClose,
		RetryPolicy:         retryPolicy(0),
	})
	if err := workflow.ExecuteActivity(b, BookActivity).Get(b, nil); err != nil {
		return err
	}
	c := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: CheckStartToClose,
		HeartbeatTimeout:    CheckHeartbeatTimeout,
		RetryPolicy:         retryPolicy(CheckMaxAttempts),
	})
	return workflow.ExecuteActivity(c, CheckActivity).Get(c, nil)
}
