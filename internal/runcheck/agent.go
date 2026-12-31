package runcheck

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

const (
	agentRunSQL = `SELECT workflow_id, closed_at IS NULL FROM agent_run WHERE tenant_id = $1 AND id = $2`
	// parentSQL takes no lock: whoever holds an agent's row never locks its
	// parent's (ADR-024-E1 E1-4).
	parentSQL = `SELECT closed_at IS NULL, outcome IS NOT DISTINCT FROM 'stopped' FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` + outbox.InterpreterKind + `'`
	closeAgentRefSQL = `UPDATE workflow_ref SET closed_at = now(), outcome = $3
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` + outbox.AgentKind + `' AND closed_at IS NULL`
	// lockAgentRunSQL waits for a write of the agent, which holds the row FOR
	// SHARE. failAgentRunSQL counts in a statement after it, so that it counts
	// that write.
	lockAgentRunSQL = `SELECT FROM agent_run WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL FOR UPDATE`
	failAgentRunSQL = `UPDATE agent_run SET closed_at = now(), status = 'failed', exit = 'on_error',
    applied_count = (SELECT count(*) FROM agent_action a WHERE a.tenant_id = $1 AND a.run_id = $2 AND a.status = 'applied')
WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`
	cancelAgentRunSQL = `UPDATE agent_run SET closed_at = now(), status = 'cancelled'
WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`
)

// agentRun is what the check knows of an agent's run besides its open
// workflow_ref row. A parent whose row is gone is closed and not stopped.
type agentRun struct {
	open                      bool // it has an open agent_run row
	parentOpen, parentStopped bool
}

// agentEnd is what the check writes for an agent's run.
type agentEnd struct {
	outcome   string // workflow_ref.outcome
	cancelled bool   // agent_run.status: cancelled, or else failed
	alert     bool
}

// endOf is the table of ADR-024-E1 "What the hourly check writes", as
// ADR-012-A3 changed it. ok is false if the rows are left as they are: Temporal
// may not know the agent yet, because its parent is about to start it.
//
// An open workflow_ref row whose agent_run has ended or is missing should not
// exist, so it closes in every case, with the alert.
func endOf(s Status, r agentRun) (end agentEnd, ok bool) {
	switch s {
	case Failed, TimedOut:
		end = agentEnd{outcome: failed, alert: true}
	case Stopped:
		if r.parentOpen {
			end = agentEnd{outcome: failed, alert: true} // the parent needs a way to go on
		} else {
			end = agentEnd{outcome: stopped, cancelled: true}
		}
	case Completed:
		end = agentEnd{outcome: notRecorded, alert: true}
	case Unknown:
		if r.open && r.parentOpen {
			return agentEnd{}, false
		}
		end = agentEnd{outcome: notRecorded, cancelled: r.parentStopped, alert: !r.parentStopped}
	default:
		return agentEnd{}, false
	}
	end.alert = end.alert || !r.open
	return end, true
}

// closeAgent closes an agent's workflow_ref row and its agent_run row in one
// transaction (ADR-024-E1 E1-1), in the lock order of E1-4. If the first was
// closed meanwhile it writes nothing.
func (c *Checker) closeAgent(ctx context.Context, tenant, run uuid.UUID, a Answer, log *slog.Logger, res *Result) error {
	var (
		end    agentEnd
		closed bool
	)
	err := workerguard.InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		r, err := readAgentRun(ctx, tx, tenant, run)
		if err != nil {
			return err
		}
		var ok bool
		if end, ok = endOf(a.Status, r); !ok {
			return nil
		}
		var outcome *string
		if end.outcome != notRecorded {
			outcome = &end.outcome
		}
		tag, err := tx.Exec(ctx, closeAgentRefSQL, tenant, run, outcome)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		closed = true
		if !r.open {
			return nil
		}
		if _, err := tx.Exec(ctx, lockAgentRunSQL, tenant, run); err != nil {
			return err
		}
		sql := failAgentRunSQL
		if end.cancelled {
			sql = cancelAgentRunSQL
		}
		_, err = tx.Exec(ctx, sql, tenant, run)
		return err
	})
	if err != nil {
		return fmt.Errorf("runcheck: close an agent's run: %w", err)
	}
	if !closed {
		return nil
	}
	res.Closed++
	c.Metrics.closed(ctx, end.outcome)
	attrs := []any{slog.String("temporal_status", a.Status.String()), slog.String("outcome", end.outcome)}
	if end.alert {
		c.Metrics.agentFailed(ctx)
		log.ErrorContext(ctx, "run check: closed the run of an AI agent that had ended without closing itself", attrs...)
		return nil
	}
	log.WarnContext(ctx, "run check: closed the run of an AI agent whose workflow had ended", attrs...)
	return nil
}

func readAgentRun(ctx context.Context, tx pgx.Tx, tenant, run uuid.UUID) (r agentRun, err error) {
	var workflow string
	switch err := tx.QueryRow(ctx, agentRunSQL, tenant, run).Scan(&workflow, &r.open); {
	case errors.Is(err, pgx.ErrNoRows):
		return agentRun{}, nil
	case err != nil:
		return agentRun{}, err
	}
	parent, err := uuid.Parse(workflow[strings.LastIndexByte(workflow, ':')+1:])
	if err != nil || workflow != workerguard.WorkflowID(tenant, outbox.InterpreterKind, parent) {
		return r, nil // no interpreter run of this tenant, so no parent
	}
	err = tx.QueryRow(ctx, parentSQL, tenant, parent).Scan(&r.parentOpen, &r.parentStopped)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	return r, err
}
