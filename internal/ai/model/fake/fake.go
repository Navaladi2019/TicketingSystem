// Package fake is a scripted, deterministic model.Provider for tests
// (PLAN-013 contract C2), in process (New) and as an OpenAI-compatible HTTP
// server (NewServer, served by cmd/fake-model). It answers each request with
// the next step of its script and never calls a model.
package fake

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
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
// Finish follows from ToolCalls, and a zero token count becomes an estimate.
type Reply struct {
	Text         string             `json:"text,omitempty"`
	ToolCalls    []ToolCall         `json:"tool_calls,omitempty"`
	InputTokens  int64              `json:"input_tokens,omitempty"`
	OutputTokens int64              `json:"output_tokens,omitempty"`
	Finish       model.FinishReason `json:"finish,omitempty"`
	Error        model.ErrorCode    `json:"error,omitempty"`
	// Model is the name in the response, the requested one if empty.
	Model             string `json:"model,omitempty"`
	SystemFingerprint string `json:"system_fingerprint,omitempty"`
}

// ToolCall is model.ToolCall in a script file.
//
// After a reply whose call has ProviderData, a request that names the call must
// carry the same JSON values with it, or it is unexpected, as Gemini has it.
// From then on every call in a request must be one the script made, so that data
// lost together with the call's id is noticed. The ids of calls with
// ProviderData must be unique in the script.
type ToolCall struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Arguments    json.RawMessage `json:"arguments"`
	ProviderData json.RawMessage `json:"provider_data,omitempty"`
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
	// data is the provider data of the calls answered so far, by call id.
	data map[string]json.RawMessage
	// made has the id of every call answered so far.
	made map[string]bool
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
	if why := s.dataMismatch(req); why != "" {
		s.unexpected = append(s.unexpected, why)
		return Reply{}, false
	}
	r := s.steps[0].Reply
	s.steps = s.steps[1:]
	if r.Error == "" {
		for _, c := range r.ToolCalls {
			s.made[c.ID] = true
			if d := model.ObjectOrNil(c.ProviderData); d != nil {
				s.data[c.ID] = d
			}
		}
	}
	return r, true
}

// dataMismatch says which call of the request lacks the provider data it was
// answered with, or has an id the script never gave. It does not quote the data.
func (s *script) dataMismatch(req model.ChatRequest) string {
	present := map[string]bool{}
	for _, m := range req.Messages {
		for _, c := range m.ToolCalls {
			present[c.ID] = true
			if len(s.data) > 0 && !s.made[c.ID] {
				return fmt.Sprintf("call %q is not one the script made, and an earlier call has provider data", c.ID)
			}
			if want, ok := s.data[c.ID]; ok && !sameJSON(want, c.ProviderData) {
				return fmt.Sprintf("call %q came back with missing or altered provider data", c.ID)
			}
		}
		if _, ok := s.data[m.ToolCallID]; ok && m.Role == model.RoleTool && !present[m.ToolCallID] {
			return fmt.Sprintf("a result for call %q came without the call, which has provider data", m.ToolCallID)
		}
	}
	return ""
}

// sameJSON compares values, so spacing, key order and 1 or 1.0 do not matter.
// Numbers are compared exactly, not as float64.
func sameJSON(a, b json.RawMessage) bool {
	return json.Valid(a) && json.Valid(b) && reflect.DeepEqual(exact(a), exact(b))
}

// exact decodes valid JSON with each number in one exact form.
func exact(raw json.RawMessage) any {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var v any
	_ = d.Decode(&v) // the caller checked that raw is valid
	return normalize(v)
}

func normalize(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k := range v {
			v[k] = normalize(v[k])
		}
	case []any:
		for i := range v {
			v[i] = normalize(v[i])
		}
	case json.Number:
		// SetString refuses a huge exponent; such a number stays as written.
		if n, ok := new(big.Rat).SetString(v.String()); ok {
			return json.Number(n.RatString())
		}
	}
	return v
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
	s.data, s.made = map[string]json.RawMessage{}, map[string]bool{}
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

func (r Reply) model(requested string) string {
	if r.Model != "" {
		return r.Model
	}
	return requested
}

func (r Reply) response(req model.ChatRequest) model.ChatResponse {
	resp := model.ChatResponse{Message: model.Message{Role: model.RoleAssistant, Text: r.Text}, Finish: r.Finish, Model: r.model(req.Model.Name), SystemFingerprint: r.SystemFingerprint}
	for _, c := range r.ToolCalls {
		c.ProviderData = model.ObjectOrNil(c.ProviderData)
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, model.ToolCall(c))
	}
	resp.ToolCalls = resp.Message.ToolCalls
	if resp.Finish == "" {
		resp.Finish = model.FinishStop
		if len(r.ToolCalls) > 0 {
			resp.Finish = model.FinishToolCalls
		}
	}
	resp.Usage = req.Usage(r.InputTokens, r.OutputTokens, resp.Message.Size())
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
	none := model.ChatResponse{Usage: req.Unbilled()}
	if err := req.Validate(); err != nil {
		return none, err
	}
	if err := ctx.Err(); err != nil {
		return none, model.NewError(model.CodeTimeout, err)
	}
	reply, ok := p.script.next(req)
	if !ok {
		seen := p.script.report().Unexpected
		p.t.Errorf("fake model: unexpected request: %s", seen[len(seen)-1])
		return none, model.NewError(model.CodeBadRequest, nil)
	}
	resp := reply.response(req)
	switch reply.Error {
	case "":
	case model.CodeSchema: // an answer came, but a malformed one
		return model.ChatResponse{Usage: resp.Usage}, model.NewError(reply.Error, nil)
	default:
		return none, model.NewError(reply.Error, nil)
	}
	if err := req.CheckResponse(resp); err != nil {
		return model.ChatResponse{Usage: resp.Usage}, err
	}
	return resp, nil
}
