package workerguard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// InTenantTx runs fn in a transaction scoped to the tenant the activity guard
// verified from the activity's nava-tenant header. Activities reach the
// database only through it. With no verified tenant on ctx (the guard did not
// run) it returns tenancy.ErrNoTenant and opens no transaction.
func InTenantTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error, opts ...tenancy.TxOption) error {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return tenancy.ErrNoTenant
	}
	return tenancy.InTenantTx(ctx, pool, tenant, fn, opts...)
}

// CloseWorkflowRefActivity is the registered name of the activity that closes
// a run's workflow_ref row.
const CloseWorkflowRefActivity = "nava.workflow_ref.Close"

// ErrTypeWorkflowRef is the ApplicationError type when the workflow has no
// workflow_ref row to close. It is not retryable.
const ErrTypeWorkflowRef = "nava.WorkflowRefNotFound"

// closeWorkflowRefSQL closes the row only while it is open: the first close
// wins for all four columns. RLS limits it to the transaction's tenant.
const closeWorkflowRefSQL = `UPDATE workflow_ref
SET closed_at = now(), outcome = $4, failed_step_id = $5, failure_code = $6
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = $3 AND closed_at IS NULL`

// workflowRefExistsSQL tells a row closed before from no row, in a statement
// after closeWorkflowRefSQL, so it sees a close that one waited for.
const workflowRefExistsSQL = `SELECT EXISTS (SELECT 1 FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = $3)`

// startStepSQL reads the step id of a definition version's start step. A text,
// so a map entry that is no UUID leaves the step empty instead of failing the
// close for good.
const startStepSQL = `SELECT step_ids ->> (body ->> 'start') FROM workflow_definition_versions
WHERE tenant_id = $1 AND id = $2`

// Activities are the workflow_ref activities. Register them on the worker with
// Register.
type Activities struct {
	Pool *pgxpool.Pool
}

// Register adds the activities to r under their fixed names.
func (a *Activities) Register(r worker.ActivityRegistry) {
	r.RegisterActivityWithOptions(a.CloseWorkflowRef, activity.RegisterOptions{Name: CloseWorkflowRefActivity})
}

// CloseWorkflowRef closes the workflow_ref row of the workflow that scheduled
// it (ADR-001 A.3) and writes how the run ended (ADR-024 D7):
//
//   - no input: completed. The interpreter's end step, every other workflow
//     kind, and an activity scheduled before the input existed;
//   - an input with the code "canceled": stopped, with no step or code;
//   - any other input: failed, with its step and the word of its code. An empty
//     step becomes the start step of the input's definition version, if the
//     tenant has one.
//
// The row is found from the workflow id, which the relay built as
// t:<tenant>:<kind>:<start outbox id>, never from the input. It runs in
// InTenantTx with the header tenant. A row that is closed already keeps all it
// has, and the activity succeeds. A nava.agent run is refused: its row never
// closes without its agent_run row (ADR-024-E1 E1-1).
func (a *Activities) CloseWorkflowRef(ctx context.Context, in *CloseInput) error {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return temporal.NewNonRetryableApplicationError("workflow_ref: no verified tenant", ErrTypeTenantGuard, nil)
	}
	kind, outboxID, err := startRef(activity.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil {
		return temporal.NewNonRetryableApplicationError("workflow_ref: "+err.Error(), ErrTypeWorkflowRef, nil)
	}
	if kind == outbox.AgentKind {
		return temporal.NewNonRetryableApplicationError("workflow_ref: an agent's run closes with its agent_run row", ErrTypeWorkflowRef, nil)
	}
	found := true
	err = InTenantTx(ctx, a.Pool, func(tx pgx.Tx) error {
		outcome, step, code, err := ending(ctx, tx, tenant, in)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, closeWorkflowRefSQL, tenant, outboxID, kind, outcome, step, code)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		return tx.QueryRow(ctx, workflowRefExistsSQL, tenant, outboxID, kind).Scan(&found)
	})
	if err != nil {
		return err
	}
	if !found {
		return temporal.NewNonRetryableApplicationError("workflow_ref: no row for this workflow", ErrTypeWorkflowRef, nil)
	}
	return nil
}

// ending is what in says about how the run ended, as the row's columns: nil
// is NULL.
func ending(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, in *CloseInput) (outcome string, step *uuid.UUID, code *string, err error) {
	if in == nil {
		return outcomeCompleted, nil, nil, nil
	}
	word := codeWord(in.Code)
	if word == codeCanceled {
		return outcomeStopped, nil, nil, nil
	}
	if in.Step != uuid.Nil {
		return outcomeFailed, &in.Step, &word, nil
	}
	step, err = startStep(ctx, tx, tenant, in.Version)
	return outcomeFailed, step, &word, err
}

// startStep is the step id of version's start step, or nil if the tenant has
// no such version or the version no such step.
func startStep(ctx context.Context, tx pgx.Tx, tenant, version uuid.UUID) (*uuid.UUID, error) {
	var text *string
	switch err := tx.QueryRow(ctx, startStepSQL, tenant, version).Scan(&text); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil //nolint:nilnil // no start step, as documented
	case err != nil:
		return nil, fmt.Errorf("workerguard: read start step: %w", err)
	}
	if text == nil {
		return nil, nil //nolint:nilnil // no start step, as documented
	}
	id, err := uuid.Parse(*text)
	if err != nil {
		return nil, nil //nolint:nilnil,nilerr // no usable start step, as documented
	}
	return &id, nil
}

// WorkflowID is the Temporal id t:<tenant>:<kind>:<start> of the workflow that
// the outbox row start began (ADR-001 A.2). The relay starts and signals a
// workflow under it, and startRef reads it back.
func WorkflowID(tenant uuid.UUID, kind string, start uuid.UUID) string {
	return workflowIDPrefix + tenant.String() + ":" + kind + ":" + start.String()
}

// startRef splits a relay-built id t:<tenant>:<kind>:<outbox id> into the
// kind and the start row's outbox id. The kind may itself contain colons; the
// outbox id is the last segment.
func startRef(workflowID string) (kind string, outboxID uuid.UUID, err error) {
	if _, err := TenantOf(workflowID); err != nil {
		return "", uuid.Nil, err
	}
	_, targetKey, _ := strings.Cut(strings.TrimPrefix(workflowID, workflowIDPrefix), ":")
	i := strings.LastIndexByte(targetKey, ':')
	if i <= 0 {
		return "", uuid.Nil, errors.New("workflow id has no <kind>:<outbox id> target key")
	}
	outboxID, err = uuid.Parse(targetKey[i+1:])
	if err != nil {
		return "", uuid.Nil, errors.New("workflow id target key does not end in an outbox id")
	}
	return targetKey[:i], outboxID, nil
}

// CloseWorkflowRef runs the CloseWorkflowRefActivity with no input: the run
// completed. A relay-started workflow calls it as its final activity, before
// it returns.
func CloseWorkflowRef(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
	})
	return workflow.ExecuteActivity(ctx, CloseWorkflowRefActivity).Get(ctx, nil)
}
