package workerguard

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// AgentRunKey is agent_run.run_key of the agent that the AI step step of the
// interpreter run workflowID starts (ADR-012 D4). The workflow id stays the same
// across continue-as-new, so a run has one agent for each step.
func AgentRunKey(workflowID string, step uuid.UUID) string {
	return "wf:" + workflowID + ":" + step.String()
}

// AppliedActions is interp.AppliedSource over agent_run and workflow_ref
// (ADR-012-A3 P15, P16).
type AppliedActions struct {
	Pool *pgxpool.Pool
}

// appliedSQL reads, for the run and one of its AI steps: whether the run has an
// agent of its own there, whether that has ended and how many actions it ran,
// and the number copied from the run it retries, 0 for a step not in the copy.
const appliedSQL = `SELECT a.id IS NOT NULL, a.closed_at IS NOT NULL, a.applied_count,
       coalesce((r.ai_applied ->> $4::text)::bigint, 0)
FROM workflow_ref r
LEFT JOIN agent_run a ON a.tenant_id = r.tenant_id AND a.run_key = $5::text
WHERE r.tenant_id = $1::uuid AND r.outbox_id = $2::uuid AND r.kind = $3::text`

// Applied reports whether at least one action of the AI step step ran. The
// calling run's own agent at that step decides; without one, the number copied
// at the Retry; without that, no: the run did not pass the step. It returns
//   - Rejected(RejectRunClosed) if the agent was stopped, which leaves no number:
//     only a stop of the run itself does that;
//   - a retryable error while the agent is open;
//   - a non-retryable ErrTypeWorkflowRef if the workflow has no row.
//
// The run comes from the activity's workflow id and the tenant is the
// activity's verified one. It must run inside an activity.
func (a AppliedActions) Applied(ctx context.Context, tenantID, step uuid.UUID) (bool, error) {
	return a.applied(ctx, activity.GetInfo(ctx).WorkflowExecution.ID, tenantID, step)
}

// errAgentOpen is retryable: a plain error, which the guard withholds.
var errAgentOpen = errors.New("workerguard: the step's agent has not ended")

// applied is Applied for the workflow id workflowID.
func (a AppliedActions) applied(ctx context.Context, workflowID string, tenantID, step uuid.UUID) (bool, error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok || tenant != tenantID {
		return false, temporal.NewNonRetryableApplicationError("workflow_ref: no verified tenant", ErrTypeTenantGuard, nil)
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind {
		return false, temporal.NewNonRetryableApplicationError("workflow_ref: not an interpreter run", ErrTypeWorkflowRef, nil)
	}
	var (
		own, ended bool
		count      *int16
		copied     int64
	)
	err = InTenantTx(ctx, a.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, appliedSQL, tenant, ref, kind, step.String(), AgentRunKey(workflowID, step)).Scan(&own, &ended, &count, &copied)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, temporal.NewNonRetryableApplicationError("workflow_ref: no row for this workflow", ErrTypeWorkflowRef, nil)
	case err != nil:
		return false, fmt.Errorf("workerguard: read what the AI step did: %w", err)
	case !own:
		return copied > 0, nil
	case count != nil:
		return *count > 0, nil
	case ended:
		return false, Rejected(RejectRunClosed)
	}
	return false, errAgentOpen
}

// InterpreterRunOf parses the workflow id of an interpreter run: its tenant and
// its start row's outbox id. ok is false for any other id.
func InterpreterRunOf(workflowID string) (tenant, ref uuid.UUID, ok bool) {
	tenant, err := TenantOf(workflowID)
	if err != nil {
		return uuid.Nil, uuid.Nil, false
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind || WorkflowID(tenant, kind, ref) != workflowID {
		return uuid.Nil, uuid.Nil, false
	}
	return tenant, ref, true
}
