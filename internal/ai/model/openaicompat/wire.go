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
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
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

type wireSchema struct {
	Name   string          `json:"name"`
	Strict bool            `json:"strict"`
	Schema json.RawMessage `json:"schema"`
}

type wireResponse struct {
	Choices []struct {
		Message      wireMessage `json:"message"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int64 `json:"prompt_tokens"`
		CompletionTokens int64 `json:"completion_tokens"`
	} `json:"usage"`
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
			wc := wireToolCall{ID: c.ID, Type: "function"}
			wc.Function.Name, wc.Function.Arguments = c.Name, string(c.Arguments)
			wm.ToolCalls = append(wm.ToolCalls, wc)
		}
		out.Messages = append(out.Messages, wm)
	}
	for _, t := range req.Tools {
		out.Tools = append(out.Tools, wireTool{Type: "function", Function: wireFunction(t)})
	}
	if req.OutputSchema != nil {
		out.ResponseFormat = &responseFormat{Type: "json_schema", JSONSchema: wireSchema{Name: "output", Strict: true, Schema: req.OutputSchema}}
	}
	return json.Marshal(out)
}

// decode reads a 200 body. ok is false when it is not a chat completion.
func decode(body []byte, req model.ChatRequest) (resp model.ChatResponse, ok bool) {
	var in wireResponse
	if json.Unmarshal(body, &in) != nil || len(in.Choices) == 0 {
		return resp, false
	}
	choice := in.Choices[0]
	resp.Message.Role = model.RoleAssistant
	if choice.Message.Content != nil {
		resp.Message.Text = *choice.Message.Content
	}
	outputBytes := len(resp.Message.Text)
	for _, c := range choice.Message.ToolCalls {
		call := model.ToolCall{ID: c.ID, Name: c.Function.Name, Arguments: json.RawMessage(c.Function.Arguments)}
		if len(call.Arguments) == 0 { // how some servers spell "no arguments"
			call.Arguments = json.RawMessage(`{}`)
		}
		outputBytes += len(call.Name) + len(call.Arguments)
		resp.Message.ToolCalls = append(resp.Message.ToolCalls, call)
	}
	resp.ToolCalls = resp.Message.ToolCalls
	resp.Finish = finish(choice.FinishReason, len(resp.ToolCalls) > 0)

	// A provider that reports nothing must not look free to the cost cap.
	u := model.Usage{InputTokens: int64(req.EstimateInputTokens()), OutputTokens: int64(model.EstimateTokens(outputBytes)), Estimated: true}
	if in.Usage != nil && (in.Usage.PromptTokens != 0 || in.Usage.CompletionTokens != 0) {
		u = model.Usage{InputTokens: in.Usage.PromptTokens, OutputTokens: in.Usage.CompletionTokens}
		if !plausible(u.InputTokens) || !plausible(u.OutputTokens) {
			return model.ChatResponse{}, false
		}
	}
	u.CostMicros = req.Model.Price.Cost(u.InputTokens, u.OutputTokens)
	resp.Usage = u
	return resp, true
}

func plausible(tokens int64) bool { return tokens >= 0 && tokens <= model.MaxReportedTokens }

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
