package agent

import (
	"context"
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// RunRef names an agent's run: its tenant and its id. The host takes both from
// the agent's own workflow id, never from the model.
type RunRef = workerguard.AgentRun

// The contract C3 of PLAN-013 between the host, the checks and the tools. The
// host never applies anything itself: each output of the model goes through
// Gate, and each tool call through Executor. Every method runs in an activity.
//
// An error is a fault of ours, such as a database that can't be reached. It is
// retried, except nava.RunClosed. What the model did wrong is never an error,
// because workflow code sees only an error's type.
type (
	// Gate checks what the model answered.
	Gate interface {
		// Check decides on one output. The same output always gets the same
		// answer. A refused output ends the step with on_error, and the model
		// isn't asked again (RFC-030 D18).
		Check(ctx context.Context, run RunRef, out ModelOutput) (Decision, error)
	}

	// Executor offers and runs the step's tools.
	Executor interface {
		// Offered is the names of the step's actions that the model may propose
		// now, in the step's order. leftOut is set if the step lists one that is
		// missing here; the step then only suggests (ADR-012-A3). The host asks
		// once per run and stores the answer.
		Offered(ctx context.Context, run RunRef) (actions []string, leftOut bool, err error)
		// Call runs one tool call. A repeat with the same No does nothing again
		// and returns the first result. An action that needs a person runs only
		// if its stored suggestion is accepted, which the write itself checks,
		// in the same statement.
		Call(ctx context.Context, run RunRef, call ToolCall) (ToolResult, error)
	}
)

// ModelOutput is one answer of the model. Exactly one of its fields is set.
type ModelOutput struct {
	// Answer is the final answer, JSON that should match the agent's output
	// schema.
	Answer json.RawMessage
	// Proposal is an action that the model asks for.
	Proposal *ToolCall
}

// ToolCall is one call the model asks for.
type ToolCall struct {
	// No is agent_action.call_no: the host's count of the run's tool calls.
	// Every write is keyed on it, never on the id that the model gave the call.
	No   int
	Name string
	// Arguments is a JSON object. It is the model's text: never log it.
	Arguments json.RawMessage
}

// Decision is what a Gate says. Anything but DecisionSuggest and DecisionRun,
// the zero value too, means refuse.
type Decision string

// The decisions.
const (
	DecisionRefuse  Decision = "refuse"
	DecisionSuggest Decision = "suggest" // store it and ask a person
	DecisionRun     Decision = "run"     // go on without a person
)

// ToolStatus is how a tool call ended.
type ToolStatus string

// The tool statuses. Like Decision, anything else means ToolFailed.
const (
	// ToolAnswered: a tool that only reads has answered.
	ToolAnswered ToolStatus = "answered"
	// ToolApplied: the action ran, now or in an earlier attempt.
	ToolApplied ToolStatus = "applied"
	// ToolRefused: the call isn't allowed or its arguments are wrong. Content
	// tells the model why, and it may go on.
	ToolRefused ToolStatus = "refused"
	// ToolFailed: the action can't run any more. The step takes on_error.
	ToolFailed ToolStatus = "failed"
)

// ToolResult is what a call came to.
type ToolResult struct {
	Status ToolStatus
	// Content is JSON for the model. Never log it.
	Content json.RawMessage
}

// RefuseAll is the Gate and Executor of this release: it refuses every output
// and offers no action, so no agent can change anything.
type RefuseAll struct{}

var (
	_ Gate     = RefuseAll{}
	_ Executor = RefuseAll{}
)

// Check refuses.
func (RefuseAll) Check(context.Context, RunRef, ModelOutput) (Decision, error) {
	return DecisionRefuse, nil
}

// Offered offers nothing.
func (RefuseAll) Offered(context.Context, RunRef) ([]string, bool, error) { return nil, true, nil }

// Call runs nothing.
func (RefuseAll) Call(context.Context, RunRef, ToolCall) (ToolResult, error) {
	return ToolResult{Status: ToolFailed, Content: json.RawMessage(`{"error":"not_available"}`)}, nil
}
