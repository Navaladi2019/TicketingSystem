// Package agentruntest writes the rows of an AI agent's run for tests, as
// ADR-024-E1 describes them, in any state: ended, 2 hours old, or without a
// workflow_ref row. agent.Runs.Create creates a real run, always a new one.
package agentruntest

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// Run is one agent run. Its zero status is an open, waiting run.
type Run struct {
	Tenant uuid.UUID
	// Parent is the interpreter run that started it, and Step its AI step.
	Parent, Step uuid.UUID
	Status       string // default "waiting"
	// Applied is applied_count, of a run that succeeded or failed.
	Applied int
	// Actions are the statuses of its agent_action rows.
	Actions []string
	// NoRef leaves out its workflow_ref row, as for an outside agent.
	NoRef bool
}

// WorkflowID is the Temporal id of the interpreter run.
func WorkflowID(tenant, run uuid.UUID) string {
	return workerguard.WorkflowID(tenant, outbox.InterpreterKind, run)
}

// RunSQL inserts an open agent_run row: $1 tenant, $2 its id, $3 the parent's
// workflow id, $4 the step.
const RunSQL = `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
    model_config_id, model_config_version, autonomy, status)
VALUES ($1, $2, 'wf:' || $3::text || ':' || $4::uuid::text, $3, $4, $2, 'triage', 1, $2, 1, 'suggest', 'starting')`

// RefSQL inserts the open workflow_ref row of an agent: $1 tenant, $2 its id.
const RefSQL = `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at)
VALUES ($1, $2, $2, '` + outbox.AgentKind + `', now() - interval '2 hours')`

// Insert writes the run as the superuser, 2 hours old, and returns its id.
// Triggers and foreign keys are off, so it needs no agent, model or record.
func Insert(ctx context.Context, super *pgx.Conn, r Run) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	if r.Status == "" {
		r.Status = "waiting"
	}
	err = pgx.BeginFunc(ctx, super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, RunSQL, r.Tenant, id, WorkflowID(r.Tenant, r.Parent), r.Step); err != nil {
			return err
		}
		var exit, applied any
		switch r.Status {
		case "succeeded":
			exit, applied = "next", r.Applied
		case "failed":
			exit, applied = "on_error", r.Applied
		}
		if _, err := tx.Exec(ctx, `UPDATE agent_run SET status = $3, exit = $4, applied_count = $5,
			closed_at = CASE WHEN $3 IN ('succeeded', 'failed', 'cancelled') THEN now() END
			WHERE tenant_id = $1 AND id = $2`, r.Tenant, id, r.Status, exit, applied); err != nil {
			return err
		}
		for i, status := range r.Actions {
			if _, err := tx.Exec(ctx, `INSERT INTO agent_action (tenant_id, run_id, call_no, kind, policy, status, idempotency_key)
				VALUES ($1, $2::uuid, $3::int, 'record.update', 'auto', $4, $2::uuid::text || ':' || $3::int::text)`, r.Tenant, id, i, status); err != nil {
				return err
			}
		}
		if r.NoRef {
			return nil
		}
		if _, err := tx.Exec(ctx, RefSQL, r.Tenant, id); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE workflow_ref w SET closed_at = a.closed_at,
			outcome = CASE a.status WHEN 'succeeded' THEN 'completed' WHEN 'failed' THEN 'failed' WHEN 'cancelled' THEN 'stopped' END
			FROM agent_run a WHERE a.tenant_id = w.tenant_id AND a.id = w.outbox_id AND w.tenant_id = $1 AND w.outbox_id = $2`, r.Tenant, id)
		return err
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("agentruntest: insert a run: %w", err)
	}
	return id, nil
}

// State is what the agent's two rows say, "" for NULL and "none" for no row:
// "<workflow_ref> <outcome> | <agent_run.status> <exit> <applied_count>".
func State(ctx context.Context, super *pgx.Conn, id uuid.UUID) (string, error) {
	var s string
	err := super.QueryRow(ctx, `SELECT
		coalesce((SELECT CASE WHEN closed_at IS NULL THEN 'open' ELSE 'closed ' || coalesce(outcome, '-') END FROM workflow_ref WHERE outbox_id = $1), 'none')
		|| ' | ' ||
		coalesce((SELECT concat_ws(' ', status, exit, applied_count) FROM agent_run WHERE id = $1), 'none')`, id).Scan(&s)
	if err != nil {
		return "", fmt.Errorf("agentruntest: read a run: %w", err)
	}
	return s, nil
}
