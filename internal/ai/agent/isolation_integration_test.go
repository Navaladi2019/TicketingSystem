//go:build integration

package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// spy is a Gate, an Executor and a Provider that must never be reached.
type spy struct {
	RefuseAll
	t *testing.T
}

func (s spy) Chat(context.Context, model.ChatRequest) (model.ChatResponse, error) {
	s.t.Error("the model was asked")
	return model.ChatResponse{}, model.NewError(model.CodeBadRequest, nil)
}

func (s spy) Check(context.Context, RunRef, ModelOutput) (Verdict, error) {
	s.t.Error("the gate was asked")
	return Verdict{Decision: DecisionRun}, nil
}

func (s spy) Offered(context.Context, RunRef) ([]string, bool, error) {
	return []string{"triage"}, false, nil
}

func (s spy) Call(context.Context, RunRef, ToolCall) (ToolResult, error) {
	s.t.Error("a tool ran")
	return ToolResult{Status: ToolApplied, Content: json.RawMessage(`{}`)}, nil
}

// A worker that verified tenant A reaches no row of B's run, by any method of
// Runs, Calls and Turns: neither under B's tenant nor under its own.
func TestEveryMethodKeepsTenantsApart(t *testing.T) {
	w := newWorld(t)
	run, n := w.start(aitest.TenantB)
	w.stage(run, n, 0, 60)
	// What B's run said, so that a read across tenants would find something.
	w.Unchecked(`INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash)
		VALUES ($1, $2, 0, 'assistant', '{"messages":[],"reply":{"role":"assistant","text":"B","tool_calls":[{"id":"x","name":"get_subject","arguments":{}}]}}',
		decode(repeat('00', 32), 'hex'), decode(repeat('00', 32), 'hex'), decode(repeat('00', 32), 'hex'))`, run.Tenant, run.ID)
	s := spy{t: t}
	c := Calls{Runs: w.runs, Gate: s, Tools: s}
	turns := Turns{Runs: w.runs, Provider: s, Tools: s}
	const rows = `SELECT count(*) FROM agent_run r JOIN workflow_ref f ON f.outbox_id = r.id JOIN ai_suggestion s ON s.run_id = r.id
		WHERE r.id = $1 AND r.status = 'starting' AND r.offered_actions IS NULL AND r.usage = '{}' AND f.closed_at IS NULL AND s.status = 'pending'
		AND (SELECT count(*) FROM agent_action a WHERE a.run_id = r.id) = 1 AND (SELECT count(*) FROM agent_turn t WHERE t.run_id = r.id) = 1`

	for name, do := range map[string]func(context.Context, RunRef) (any, error){
		"begin":   func(ctx context.Context, r RunRef) (any, error) { return nil, c.Begin(ctx, r) },
		"prepare": func(ctx context.Context, r RunRef) (any, error) { return c.Prepare(ctx, r) },
		"offer":   func(ctx context.Context, r RunRef) (any, error) { return c.Offer(ctx, r, s) },
		"read": func(ctx context.Context, r RunRef) (any, error) {
			out, _, err := c.Read(ctx, r, 0, "x")
			return out, err
		},
		"propose": func(ctx context.Context, r RunRef) (any, error) { return c.Propose(ctx, r, 0, "x") },
		"apply": func(ctx context.Context, r RunRef) (any, error) {
			out, _, err := c.Apply(ctx, r, 0)
			return out, err
		},
		"answer":  func(ctx context.Context, r RunRef) (any, error) { return c.Answer(ctx, r) },
		"expire":  func(ctx context.Context, r RunRef) (any, error) { return c.Expire(ctx, r) },
		"finish":  func(ctx context.Context, r RunRef) (any, error) { return c.Finish(ctx, r, true) },
		"ask":     func(ctx context.Context, r RunRef) (any, error) { return turns.Ask(ctx, r, Question{}) },
		"ask 2nd": func(ctx context.Context, r RunRef) (any, error) { return turns.Ask(ctx, r, Question{No: 1}) },
		"outcome": func(ctx context.Context, _ RunRef) (any, error) { return c.Outcome(ctx, n.ParentID, n.Step) },
		"end":     func(ctx context.Context, _ RunRef) (any, error) { return c.End(ctx, n.ParentID, n.Step) },
	} {
		for who, named := range map[string]RunRef{"B's tenant": run, "its own tenant": {Tenant: aitest.TenantA, ID: run.ID}} {
			out, err := do(as(aitest.TenantA), named)
			if err == nil {
				t.Errorf("%s of B's run under %s: no error, %v", name, who, out)
			}
			if named == run && !workerguard.IsTenantGuard(err) {
				t.Errorf("%s under %s: %v, want the guard's denial", name, who, err)
			}
			if w.Count(rows, run.ID) != 1 {
				t.Fatalf("%s under %s changed B's rows", name, who)
			}
		}
	}

	// These two read without a lock, so a foreign run is one without rows.
	mine := RunRef{Tenant: aitest.TenantA, ID: run.ID}
	if got, err := c.Decisions(as(aitest.TenantA), mine); err != nil || len(got) != 0 {
		t.Errorf("decisions: %v, %v", got, err)
	}
	if got, err := c.Left(as(aitest.TenantA), mine); err != nil || got.Found {
		t.Errorf("left: %v, %v", got, err)
	}
	if _, err := c.Decisions(as(aitest.TenantA), run); !workerguard.IsTenantGuard(err) {
		t.Errorf("decisions under B's tenant: %v", err)
	}
	if _, err := c.Left(as(aitest.TenantA), run); !workerguard.IsTenantGuard(err) {
		t.Errorf("left under B's tenant: %v", err)
	}
}
