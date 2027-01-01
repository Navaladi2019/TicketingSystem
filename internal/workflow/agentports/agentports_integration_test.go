//go:build integration

// The interpreter's AI step against the real rows of an agent, as nava_worker
// under RLS. As in internal/workerguard, the package recreates the cluster's
// databases and roles.

package agentports

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

func as(tenant uuid.UUID) context.Context {
	return workerguard.ContextWithTenant(context.Background(), tenant)
}

// inActivity runs fn where the adapter runs: it logs through the activity.
func inActivity(t *testing.T, fn func(context.Context)) {
	t.Helper()
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.RegisterActivityWithOptions(func(ctx context.Context) error {
		fn(workerguard.ContextWithTenant(ctx, aitest.TenantA))
		return nil
	}, activity.RegisterOptions{Name: "test"})
	if _, err := env.ExecuteActivity("test"); err != nil {
		t.Fatal(err)
	}
}

func TestAgents(t *testing.T) {
	db := aitest.Migrated(t)
	db.Seed()
	db.Unchecked("INSERT INTO records (tenant_id, id) VALUES ($1, $1), ($2, $2)", aitest.TenantA, aitest.TenantB)
	a := Agents{Runs: agent.Runs{Pool: db.Worker, Models: &settings.Installation{}, Pin: workerguard.AgentPin}}
	step := &def.Step{Key: "ai", Type: def.TypeAgent, Agent: &def.AgentRef{Key: "triage", Version: 1}}
	parent := func() string {
		ref := uuid.New()
		db.Exec("INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id) VALUES ($1, $2, $1, $3, gen_random_uuid())", aitest.TenantA, ref, outbox.InterpreterKind)
		return workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, ref)
	}
	ctx := as(aitest.TenantA)

	// An agent whose workflow can't end it ends as failed, in both of its rows, and
	// a repeat finds the stored way out.
	p, id := parent(), uuid.New()
	run, err := a.Create(ctx, p, id, step)
	if err != nil {
		t.Fatal(err)
	}
	if n := db.Count("SELECT count(*) FROM agent_run WHERE id = $1 AND autonomy = 'suggest' AND loop_pin = $2", run, workerguard.AgentPin); n != 1 {
		t.Error("the run has not the step's default autonomy and this pin")
	}
	if _, err := a.Outcome(ctx, p, id); !errors.Is(err, interp.ErrAgentOpen) {
		t.Errorf("outcome of an open agent: %v, want ErrAgentOpen", err)
	}
	if exit, err := a.End(as(aitest.TenantB), p, id); err == nil {
		t.Errorf("another tenant ended the agent by %q", exit)
	}
	for range 2 {
		if exit, err := a.End(ctx, p, id); err != nil || exit != workerguard.ExitOnError {
			t.Errorf("end: %q, %v; want on_error", exit, err)
		}
	}
	if n := db.Count(`SELECT count(*) FROM agent_run r JOIN workflow_ref w ON w.tenant_id = r.tenant_id AND w.outbox_id = r.id
		WHERE r.id = $1 AND r.status = 'failed' AND r.exit = 'on_error' AND w.outcome = 'failed' AND r.closed_at IS NOT NULL AND w.closed_at IS NOT NULL`, run); n != 1 {
		t.Error("the two rows are not closed as failed")
	}
	if _, err := a.Create(ctx, p, id, step); !workerguard.IsRunClosed(err) {
		t.Errorf("create for an ended agent: %v, want nava.RunClosed", err)
	}

	// An agent that has ended by itself keeps its own way out.
	p = parent()
	if run, err = a.Create(ctx, p, id, step); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Runs.Finish(ctx, agent.RunRef{Tenant: aitest.TenantA, ID: run}, false); err != nil {
		t.Fatal(err)
	}
	if exit, err := a.End(ctx, p, id); err != nil || exit != workerguard.ExitNext {
		t.Errorf("end: %q, %v; want the stored next", exit, err)
	}

	// No row, or no interpreter run: an error that isn't retried.
	for _, bad := range []string{parent(), "t:" + aitest.TenantA.String() + ":other:" + uuid.NewString()} {
		if exit, err := a.End(ctx, bad, id); !workerguard.IsNoRow(err) {
			t.Errorf("end without an agent: %q, %v; want no row", exit, err)
		}
	}

	// No agent can run: no rows, and the interpreter's own error.
	gone := *step
	gone.Agent = &def.AgentRef{Key: "gone", Version: 1}
	p = parent()
	inActivity(t, func(ctx context.Context) {
		if _, err := a.Create(ctx, p, id, &gone); !errors.Is(err, interp.ErrAgentCantStart) {
			t.Errorf("create of an unknown agent: %v, want ErrAgentCantStart", err)
		}
	})
	if _, err := a.Create(ctx, p, id, &def.Step{Key: "other"}); err == nil {
		t.Error("created an agent for a step that isn't an AI step")
	}
	if n := db.Count("SELECT count(*) FROM agent_run WHERE run_key = $1", workerguard.AgentRunKey(p, id)); n != 0 {
		t.Errorf("%d rows for an agent that can't run, want 0", n)
	}
}
