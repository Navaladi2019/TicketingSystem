//go:build integration

package workerguard

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// seedAgent inserts the agent that the interpreter run workflowID started at
// step, open. Its agent version and model are left out: nothing here reads them.
func seedAgent(t *testing.T, conn *pgx.Conn, tenant uuid.UUID, workflowID string, step uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, conn, "SET session_replication_role = replica") // no foreign keys
	defer mustExec(t, conn, "RESET session_replication_role")
	mustExec(t, conn, `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id,
		agent_key, agent_version, model_config_id, model_config_version, autonomy)
		VALUES ($1, $2, $3, $4, $5, gen_random_uuid(), 'triage', 1, gen_random_uuid(), 1, 'suggest')`,
		tenant, id, AgentRunKey(workflowID, step), workflowID, step)
	return id
}

const endAgent = "UPDATE agent_run SET status = $2, exit = $3, applied_count = $4, closed_at = now() WHERE id = $1"

// ADR-012-A3 P15, P16: the run's own agent decides, then the copy of the run it
// retries, then "no". An answer that isn't known is an error, never "no".
func TestADR012A3AppliedReadsTheRunsOwnRows(t *testing.T) {
	conn, pool := migrated(t)
	a := AppliedActions{Pool: pool}
	ctx := ContextWithTenant(context.Background(), tenantA)
	step := uuid.New()
	// run is an interpreter run of tenant A whose copy says copied, "" for none.
	run := func(copied string) string {
		id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
		if copied != "" {
			mustExec(t, conn, "UPDATE workflow_ref SET retry_of = gen_random_uuid(), write_key_run_id = gen_random_uuid(), start_step_id = gen_random_uuid(), ai_applied = $2 WHERE outbox_id = $1", ref, copied)
		}
		return id
	}
	copyOf := func(n string) string { return `{"` + step.String() + `": ` + n + `}` }
	for _, c := range []struct {
		name, copied string
		// the run's own agent; status "" for none
		status, exit string
		count        int
		want         bool
	}{
		{name: "the run did not pass the step"},
		{name: "own, an action ran", status: "succeeded", exit: "next", count: 1, want: true},
		{name: "own, nothing ran", status: "succeeded", exit: "next"},
		{name: "own, an action ran and then it failed", status: "failed", exit: "on_error", count: 2, want: true},
		{name: "own, it failed first", status: "failed", exit: "on_error"},
		{name: "copy, an action ran", copied: copyOf("3"), want: true},
		{name: "copy, nothing ran", copied: copyOf("0")},
		{name: "copy without the step", copied: `{"` + uuid.NewString() + `": 1}`},
		{name: "own wins over the copy", copied: copyOf("1"), status: "succeeded", exit: "on_rejected"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := run(c.copied)
			if c.status != "" {
				mustExec(t, conn, endAgent, seedAgent(t, conn, tenantA, id, step), c.status, c.exit, c.count)
			}
			if got, err := a.applied(ctx, id, tenantA, step); err != nil || got != c.want {
				t.Errorf("applied = %v, %v; want %v", got, err, c.want)
			}
		})
	}

	t.Run("an open agent is asked again", func(t *testing.T) {
		id := run(copyOf("1"))
		seedAgent(t, conn, tenantA, id, step)
		if got, err := a.applied(ctx, id, tenantA, step); got || !errors.Is(err, errAgentOpen) {
			t.Errorf("applied = %v, %v", got, err)
		}
	})
	t.Run("a stopped agent has no answer", func(t *testing.T) {
		id := run("")
		mustExec(t, conn, endAgent, seedAgent(t, conn, tenantA, id, step), "cancelled", nil, nil)
		got, err := a.applied(ctx, id, tenantA, step)
		if app, ok := errors.AsType[*temporal.ApplicationError](err); got || !ok || !app.NonRetryable() || err.Error() != Rejected(RejectRunClosed).Error() {
			t.Errorf("applied = %v, %v; want %v", got, err, Rejected(RejectRunClosed))
		}
	})
	t.Run("another run's agent is not the run's", func(t *testing.T) {
		mustExec(t, conn, endAgent, seedAgent(t, conn, tenantA, run(""), step), "succeeded", "next", 1)
		if got, err := a.applied(ctx, run(""), tenantA, step); err != nil || got {
			t.Errorf("applied = %v, %v", got, err)
		}
	})
	t.Run("another tenant", func(t *testing.T) {
		id := run("")
		// Tenant B has an agent under the very same key.
		seedRef(t, conn, tenantB, outbox.InterpreterKind)
		mustExec(t, conn, endAgent, seedAgent(t, conn, tenantB, id, step), "succeeded", "next", 1)
		if got, err := a.applied(ctx, id, tenantA, step); err != nil || got {
			t.Errorf("tenant B's agent answered for tenant A: %v, %v", got, err)
		}
		// B can't read A's run, nor can the tenant differ from the verified one.
		wantType := func(err error, typ string) {
			t.Helper()
			if app, ok := errors.AsType[*temporal.ApplicationError](err); !ok || app.Type() != typ || !app.NonRetryable() {
				t.Errorf("error %v, want a non-retryable %s", err, typ)
			}
		}
		_, err := a.applied(ContextWithTenant(context.Background(), tenantB), id, tenantB, step)
		wantType(err, ErrTypeWorkflowRef)
		_, err = a.applied(ctx, id, tenantB, step)
		wantType(err, ErrTypeTenantGuard)
		_, err = a.applied(context.Background(), id, tenantA, step)
		wantType(err, ErrTypeTenantGuard)
	})
}
