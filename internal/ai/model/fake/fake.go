// Package fake is a scripted, deterministic model.Provider for tests
// (PLAN-013 contract C2), in process (New) and as an OpenAI-compatible HTTP
// server (NewServer, served by cmd/fake-model). It answers each request with
// the next step of its script and never calls a model.
package fake

import (
	"context"
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// Step is one expected request and its answer.
type Step struct {
	Expect Expect `json:"expect"`
	Reply  Reply  `json:"reply"`
}

// Expect is what the request must look like. A zero field matches anything.
type Expect struct {
	Model string `json:"model,omitempty"`
	// LastRole and LastContains are about the last message.
	LastRole     model.Role `json:"last_role,omitempty"`
	LastContains string     `json:"last_contains,omitempty"`
	// Tools are the names of the offered tools, in order.
	Tools []string `json:"tools,omitempty"`
}

// Reply is the scripted answer: Error, or else Text and ToolCalls. A zero
// Finish follows from ToolCalls, and zero tokens are reported as estimates.
type Reply struct {
	Text         string             `json:"text,omitempty"`
	ToolCalls    []ToolCall         `json:"tool_calls,omitempty"`
	InputTokens  int64              `json:"input_tokens,omitempty"`
	OutputTokens int64              `json:"output_tokens,omitempty"`
	Finish       model.FinishReason `json:"finish,omitempty"`
	Error        model.ErrorCode    `json:"error,omitempty"`
}

// ToolCall is model.ToolCall in a script file.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// TB is the part of testing.TB the fake uses.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Cleanup(f func())
}

// Provider is the in-process fake.
type Provider struct{}

// New returns a Provider.
func New(TB, ...Step) *Provider { return &Provider{} }

// Chat implements model.Provider.
func (p *Provider) Chat(context.Context, model.ChatRequest) (model.ChatResponse, error) {
	return model.ChatResponse{}, nil
}
