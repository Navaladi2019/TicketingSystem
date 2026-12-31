// Package agenttest has test doubles for the contract C3 of internal/ai/agent.
package agenttest

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
)

// Tools is a Gate and Executor that allows what its fields say and records
// what it was asked. Safe for concurrent use; set the fields before.
type Tools struct {
	Decision agent.Decision
	Actions  []string
	LeftOut  bool
	Result   agent.ToolResult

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

// Check returns Decision.
func (t *Tools) Check(_ context.Context, _ agent.RunRef, out agent.ModelOutput) (agent.Decision, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.outputs = append(t.outputs, out)
	return t.Decision, nil
}

// Offered returns Actions and LeftOut.
func (t *Tools) Offered(context.Context, agent.RunRef) ([]string, bool, error) {
	return t.Actions, t.LeftOut, nil
}

// Call returns Result, or ToolApplied if it is not set.
func (t *Tools) Call(_ context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.calls = append(t.calls, call)
	res := t.Result
	if res.Status == "" {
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
