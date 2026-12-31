package openaicompat

import (
	"encoding/json"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

type wireRequest struct {
	Model          string          `json:"model"`
	Messages       []wireMessage   `json:"messages"`
	Tools          []wireTool      `json:"tools,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
	// max_tokens, not max_completion_tokens: self-hosted servers know the
	// older name.
	MaxTokens int `json:"max_tokens"`
}

type wireMessage struct {
	Role       string         `json:"role,omitempty"`
	Content    *string        `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type wireToolCall struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// ExtraContent is where Gemini puts the thought signature it wants back.
	ExtraContent json.RawMessage `json:"extra_content,omitempty"`
	Function     struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // JSON in a string
	} `json:"function"`
}

type wireTool struct {
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type wireFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema wireSchema `json:"json_schema"`
}

// wireSchema leaves strict off: strict mode takes only a subset of JSON Schema,
// and ChatRequest.CheckResponse checks the answer anyway.
type wireSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type wireResponse struct {
	Model             string `json:"model"`
	SystemFingerprint string `json:"system_fingerprint"`
	Choices           []struct {
		Message      wireMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
		TotalTokens      int64 `json:"total_tokens"`
	} `json:"usage"`
}

// outputTokens includes thinking tokens. Gemini bills them as output but shows
// them only in the total (measured in TICK-1342).
func (r wireResponse) outputTokens() int64 {
	u := r.Usage
	if u.PromptTokens > 0 && model.PlausibleTokens(u.TotalTokens) {
		return max(u.CompletionTokens, u.TotalTokens-u.PromptTokens)
	}
	return u.CompletionTokens
}

func encode(req model.ChatRequest) ([]byte, error) {
	out := wireRequest{Model: req.Model.Name, MaxTokens: req.MaxOutputTokens}
	if out.MaxTokens == 0 {
		out.MaxTokens = model.MaxOutputTokens
	}
	for _, m := range req.Messages {
		wm := wireMessage{Role: string(m.Role), ToolCallID: m.ToolCallID}
		if m.Text != "" || len(m.ToolCalls) == 0 {
			wm.Content = &m.Text
		}
		for _, c := range m.ToolCalls {
			wc := wireToolCall{ID: c.ID, Type: "function", ExtraContent: model.ObjectOrNil(c.ProviderData)}
			wc.Function.Name, wc.Function.Arguments = c.Name, string(c.Arguments)
			wm.ToolCalls = append(wm.ToolCalls, wc)
		}
		out.Messages = append(out.Messages, wm)
	}
	for _, t := range req.Tools {
		out.Tools = append(out.Tools, wireTool{Type: "function", Function: wireFunction(t)})
	}
	if req.OutputSchema != nil {
		out.ResponseFormat = &responseFormat{Type: "json_schema", JSONSchema: wireSchema{Name: "output", Strict: false, Schema: req.OutputSchema}}
	}
	return json.Marshal(out)
}

// decode reads a 200 body. ok is false when it is not a chat completion; resp
// then holds only Usage.
func decode(body []byte, req model.ChatRequest) (resp model.ChatResponse, ok bool) {
	var in wireResponse
	err := json.Unmarshal(body, &in)
	if len(in.Choices) > 0 {
		choice := in.Choices[0]
		resp.Message.Role = model.RoleAssistant
		if choice.Message.Content != nil {
			resp.Message.Text = *choice.Message.Content
		}
		for _, c := range choice.Message.ToolCalls {
			call := model.ToolCall{
				ID: c.ID, Name: c.Function.Name, Arguments: json.RawMessage(c.Function.Arguments),
				ProviderData: model.ObjectOrNil(c.ExtraContent),
			}
			if len(call.Arguments) == 0 { // how some servers spell "no arguments"
				call.Arguments = json.RawMessage(`{}`)
			}
			resp.Message.ToolCalls = append(resp.Message.ToolCalls, call)
		}
		resp.ToolCalls = resp.Message.ToolCalls
		resp.Model, resp.SystemFingerprint = in.Model, in.SystemFingerprint
		resp.Finish = finish(choice.FinishReason, len(resp.ToolCalls) > 0)
	}
	resp.Usage = req.Usage(in.Usage.PromptTokens, in.outputTokens(), resp.Message.Size())
	if err != nil || len(in.Choices) == 0 ||
		!model.PlausibleTokens(in.Usage.PromptTokens) || !model.PlausibleTokens(in.Usage.CompletionTokens) {
		return model.ChatResponse{Usage: resp.Usage}, false
	}
	return resp, true
}

func finish(reason string, calls bool) model.FinishReason {
	if calls { // some servers say "stop"
		return model.FinishToolCalls
	}
	switch f := model.FinishReason(reason); f {
	case model.FinishStop, model.FinishLength, model.FinishContentFilter:
		return f
	}
	return model.FinishOther
}
