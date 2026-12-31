// Package agenttest has test doubles for the contract C3 of internal/ai/agent.
package agenttest

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// Tools is a Gate and Executor in memory that allows what its fields say and records
// what it was asked. Safe for concurrent use; set the fields before.
type Tools struct {
	Decision agent.Decision
	// Gate is the word in each Verdict.
	Gate    string
	Actions []string
	// Reads are the agent's reading tools.
	Reads   []string
	LeftOut bool
	Result  agent.ToolResult

	mu      sync.Mutex
	outputs []agent.ModelOutput
	calls   []agent.ToolCall
	applied map[key]bool
}

// key is one call of one run.
type key struct {
	run agent.RunRef
	no  int
}

var (
	_ agent.Gate     = (*Tools)(nil)
	_ agent.Executor = (*Tools)(nil)
)

// Check returns Decision, and accepts every Answer unless Decision refuses.
func (t *Tools) Check(_ context.Context, _ agent.RunRef, out agent.ModelOutput) (agent.Verdict, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.outputs = append(t.outputs, out)
	v := agent.Verdict{Decision: t.Decision, Gate: t.Gate}
	if out.Proposal == nil && v.Decision == agent.DecisionSuggest {
		v.Decision = agent.DecisionRun
	}
	return v, nil
}

// Offered returns Actions and LeftOut.
func (t *Tools) Offered(context.Context, agent.RunRef) ([]string, bool, error) {
	return t.Actions, t.LeftOut, nil
}

// Tools are Reads, and a proposal for each of Actions.
func (t *Tools) Tools(context.Context, agent.RunRef) ([]model.ToolSpec, error) {
	var out []model.ToolSpec
	for _, name := range t.Reads {
		out = append(out, model.ToolSpec{Name: name})
	}
	for _, name := range t.Actions {
		out = append(out, model.ToolSpec{Name: agent.ProposePrefix + name})
	}
	return out, nil
}

// Call returns Result. If it is not set, a reading tool has answered and a
// proposal is applied.
func (t *Tools) Call(_ context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, call)
	res := t.Result
	switch {
	case res.Status != "":
	case !strings.HasPrefix(call.Name, agent.ProposePrefix):
		res = agent.ToolResult{Status: agent.ToolAnswered, Content: json.RawMessage(`{"status":"answered"}`)}
	default:
		res = agent.ToolResult{Status: agent.ToolApplied, Content: json.RawMessage(`{"status":"applied"}`)}
	}
	if res.Status == agent.ToolApplied {
		if t.applied == nil {
			t.applied = map[key]bool{}
		}
		t.applied[key{run, call.No}] = true
	}
	return res, nil
}

// Outputs is every output that Check got.
func (t *Tools) Outputs() []agent.ModelOutput {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]agent.ModelOutput(nil), t.outputs...)
}

// Calls is every call that Call got, repeats too.
func (t *Tools) Calls() []agent.ToolCall {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]agent.ToolCall(nil), t.calls...)
}

// Applied is how many different actions ran.
func (t *Tools) Applied() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.applied)
}
