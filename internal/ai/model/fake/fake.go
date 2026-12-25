// Package fake is a scripted, deterministic model.Provider for tests
// (PLAN-013 contract C2), in process (New) and as an OpenAI-compatible HTTP
// server (NewServer, served by cmd/fake-model). It answers each request with
// the next step of its script and never calls a model.
package fake

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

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

// script plays its steps in order. A request that does not match the next
// step is recorded and leaves the step in place.
type script struct {
	mu         sync.Mutex
	steps      []Step
	unexpected []string
}

func (s *script) next(req model.ChatRequest) (Reply, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.steps) == 0 {
		s.unexpected = append(s.unexpected, "a request after the last step")
		return Reply{}, false
	}
	if why := s.steps[0].Expect.mismatch(req); why != "" {
		s.unexpected = append(s.unexpected, why)
		return Reply{}, false
	}
	r := s.steps[0].Reply
	s.steps = s.steps[1:]
	return r, true
}

func (s *script) refuse(why string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unexpected = append(s.unexpected, why)
}

func (s *script) load(steps []Step) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps, s.unexpected = slices.Clone(steps), nil
}

func (s *script) report() Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Report{Remaining: len(s.steps), Unexpected: append([]string{}, s.unexpected...)}
}

func (e Expect) mismatch(req model.ChatRequest) string {
	var last model.Message
	if n := len(req.Messages); n > 0 {
		last = req.Messages[n-1]
	}
	tools := make([]string, len(req.Tools))
	for i, t := range req.Tools {
		tools[i] = t.Name
	}
	switch {
	case e.Model != "" && e.Model != req.Model.Name:
		return fmt.Sprintf("model is %q, want %q", req.Model.Name, e.Model)
	case e.LastRole != "" && e.LastRole != last.Role:
		return fmt.Sprintf("last message is from %q, want %q", last.Role, e.LastRole)
	case !strings.Contains(last.Text, e.LastContains):
		return fmt.Sprintf("last message does not contain %q", e.LastContains)
	case e.Tools != nil && !slices.Equal(e.Tools, tools):
		return fmt.Sprintf("tools are %q, want %q", tools, e.Tools)
	}
	return ""
}

func (r Reply) response(req model.ChatRequest) model.ChatResponse {
	resp := model.ChatResponse{Message: model.Message{Role: model.RoleAssistant, Text: r.Text}, Finish: r.Finish}
	n := len(r.Text)
	for _, c := range r.ToolCalls {
		n += len(c.Name) + len(c.Arguments)
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, model.ToolCall(c))
	}
	resp.ToolCalls = resp.Message.ToolCalls
	if resp.Finish == "" {
		resp.Finish = model.FinishStop
		if len(r.ToolCalls) > 0 {
			resp.Finish = model.FinishToolCalls
		}
	}
	u := model.Usage{InputTokens: r.InputTokens, OutputTokens: r.OutputTokens}
	if u == (model.Usage{}) {
		u = model.Usage{InputTokens: int64(req.EstimateInputTokens()), OutputTokens: int64(model.EstimateTokens(n)), Estimated: true}
	}
	u.CostMicros = req.Model.Price.Cost(u.InputTokens, u.OutputTokens)
	resp.Usage = u
	return resp
}

// Provider is the in-process fake.
type Provider struct {
	t      TB
	script script
}

var _ model.Provider = (*Provider)(nil)

// New returns a Provider that plays steps. It fails t on a request the next
// step does not expect, and at the end of the test on a step never played.
func New(t TB, steps ...Step) *Provider {
	t.Helper()
	p := &Provider{t: t}
	p.script.load(steps)
	t.Cleanup(func() {
		if n := p.script.report().Remaining; n > 0 {
			t.Errorf("fake model: %d scripted step(s) never played", n)
		}
	})
	return p
}

// Chat implements model.Provider.
func (p *Provider) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	p.t.Helper()
	if err := req.Validate(); err != nil {
		return model.ChatResponse{}, err
	}
	if err := ctx.Err(); err != nil {
		return model.ChatResponse{}, model.NewError(model.CodeTimeout, err)
	}
	reply, ok := p.script.next(req)
	if !ok {
		seen := p.script.report().Unexpected
		p.t.Errorf("fake model: unexpected request: %s", seen[len(seen)-1])
		return model.ChatResponse{}, model.NewError(model.CodeBadRequest, nil)
	}
	if reply.Error != "" {
		return model.ChatResponse{}, model.NewError(reply.Error, nil)
	}
	resp := reply.response(req)
	if err := req.CheckResponse(resp); err != nil {
		return model.ChatResponse{Usage: resp.Usage}, err
	}
	return resp, nil
}
