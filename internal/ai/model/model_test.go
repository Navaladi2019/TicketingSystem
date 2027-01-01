package model_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

func validRequest() model.ChatRequest {
	return model.ChatRequest{
		Model:    model.ModelRef{Origin: model.OriginTenant, BaseURL: "https://models.example.com/v1", Name: "m"},
		Messages: []model.Message{{Role: model.RoleUser, Text: "hello"}},
	}
}

func codeOf(t *testing.T, err error) model.ErrorCode {
	t.Helper()
	if err == nil {
		return ""
	}
	pe, ok := errors.AsType[*model.ProviderError](err)
	if !ok {
		t.Fatalf("error %T is not a *ProviderError", err)
	}
	return pe.Code
}

func TestRetryable(t *testing.T) {
	t.Parallel()
	for code, want := range map[model.ErrorCode]bool{
		model.CodeTimeout: true, model.CodeUpstream: true,
		model.CodeRateLimited: false, model.CodeAuth: false, model.CodeBadRequest: false,
		model.CodeSchema: false, model.CodeTooLarge: false, "": false,
	} {
		if got := model.NewError(code, nil).Retryable(); got != want {
			t.Errorf("%q: Retryable = %v, want %v", code, got, want)
		}
	}
	if model.NewError(model.CodeTimeout, context.Canceled).Retryable() {
		t.Error("a cancelled call is retryable")
	}
	if !model.NewError(model.CodeTimeout, context.DeadlineExceeded).Retryable() {
		t.Error("a call past its deadline is not retryable")
	}
}

// The text of a cause may quote the provider, so it is unreachable even by
// unwrapping; only the known sentinels are kept.
func TestErrorKeepsNoCauseText(t *testing.T) {
	t.Parallel()
	const secret = "PROVIDER-TEXT"
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded, model.ErrEndpointRefused} {
		err := error(model.NewError(model.CodeUpstream, fmt.Errorf("%s: %w", secret, sentinel)))
		if !errors.Is(err, sentinel) {
			t.Errorf("errors.Is(%v) = false", sentinel)
		}
		for e := err; e != nil; e = errors.Unwrap(e) {
			if strings.Contains(fmt.Sprintf("%v %+v %#v", e, e, e), secret) {
				t.Errorf("cause text reachable: %v", e)
			}
		}
	}
	err := model.NewError(model.CodeUpstream, errors.New(secret))
	if got := err.Error(); got != "model provider: upstream" {
		t.Errorf("Error() = %q", got)
	}
	if errors.Unwrap(err) != nil {
		t.Error("an unknown cause was kept")
	}
}

func callWithData(data string) []model.ToolCall {
	return []model.ToolCall{{ID: "1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(data)}}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		edit func(*model.ChatRequest)
		want model.ErrorCode
	}{
		"valid":          {func(*model.ChatRequest) {}, ""},
		"installation":   {func(r *model.ChatRequest) { r.Model.Origin = model.OriginInstallation }, ""},
		"no origin":      {func(r *model.ChatRequest) { r.Model.Origin = "" }, model.CodeBadRequest},
		"unknown origin": {func(r *model.ChatRequest) { r.Model.Origin = "x" }, model.CodeBadRequest},
		"no model name":  {func(r *model.ChatRequest) { r.Model.Name = "" }, model.CodeBadRequest},
		"negative price": {func(r *model.ChatRequest) { r.Model.Price = &model.Price{Output: -1} }, model.CodeBadRequest},
		"no price":       {func(r *model.ChatRequest) { r.Model.Price = nil }, ""},
		"highest price": {func(r *model.ChatRequest) {
			r.Model.Price = &model.Price{Input: model.MaxPrice, Output: model.MaxPrice}
		}, ""},
		"absurd price":    {func(r *model.ChatRequest) { r.Model.Price = &model.Price{Input: model.MaxPrice + 1} }, model.CodeBadRequest},
		"no messages":     {func(r *model.ChatRequest) { r.Messages = nil }, model.CodeBadRequest},
		"unknown role":    {func(r *model.ChatRequest) { r.Messages[0].Role = "root" }, model.CodeBadRequest},
		"tool without id": {func(r *model.ChatRequest) { r.Messages[0].Role = model.RoleTool }, model.CodeBadRequest},
		"bad call arguments": {func(r *model.ChatRequest) {
			r.Messages[0].ToolCalls = []model.ToolCall{{ID: "1", Name: "t", Arguments: json.RawMessage(`{`)}}
		}, model.CodeBadRequest},
		"provider data":      {func(r *model.ChatRequest) { r.Messages[0].ToolCalls = callWithData(`{"a":1}`) }, ""},
		"null provider data": {func(r *model.ChatRequest) { r.Messages[0].ToolCalls = callWithData(`null`) }, ""},
		"bad provider data":  {func(r *model.ChatRequest) { r.Messages[0].ToolCalls = callWithData(`"a"`) }, model.CodeBadRequest},
		"output at cap":      {func(r *model.ChatRequest) { r.MaxOutputTokens = 4096 }, ""},
		"output over cap":    {func(r *model.ChatRequest) { r.MaxOutputTokens = 4097 }, model.CodeBadRequest},
		"negative output":    {func(r *model.ChatRequest) { r.MaxOutputTokens = -1 }, model.CodeBadRequest},
		"tool without name":  {func(r *model.ChatRequest) { r.Tools = []model.ToolSpec{{}} }, model.CodeBadRequest},
		"tool bad schema":    {func(r *model.ChatRequest) { r.Tools = []model.ToolSpec{{Name: "t", Parameters: json.RawMessage(`[]`)}} }, model.CodeBadRequest},
		"tool no parameters": {func(r *model.ChatRequest) { r.Tools = []model.ToolSpec{{Name: "t"}} }, ""},
		"schema not JSON":    {func(r *model.ChatRequest) { r.OutputSchema = json.RawMessage(`{`) }, model.CodeBadRequest},
		"schema invalid":     {func(r *model.ChatRequest) { r.OutputSchema = json.RawMessage(`{"type":"nope"}`) }, model.CodeBadRequest},
		"schema reads file":  {func(r *model.ChatRequest) { r.OutputSchema = json.RawMessage(`{"$ref":"file:///etc/passwd"}`) }, model.CodeBadRequest},
		"input over cap":     {func(r *model.ChatRequest) { r.Messages[0].Text = strings.Repeat("a", 4*32*1024) }, model.CodeTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := validRequest()
			c.edit(&r)
			if got := codeOf(t, r.Validate()); got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

// Everything that is sent counts towards the estimate, and the limit itself
// is allowed.
func TestEstimateInputTokens(t *testing.T) {
	t.Parallel()
	base := validRequest()
	kb := strings.Repeat("a", 4000)
	raw := json.RawMessage(`{"x":"` + kb + `"}`)
	for name, edit := range map[string]func(*model.ChatRequest){
		"text": func(r *model.ChatRequest) { r.Messages = []model.Message{{Role: model.RoleUser, Text: kb}} },
		"call": func(r *model.ChatRequest) {
			r.Messages = []model.Message{{ToolCalls: []model.ToolCall{{Arguments: raw}}}}
		},
		"provider data": func(r *model.ChatRequest) {
			r.Messages = []model.Message{{ToolCalls: []model.ToolCall{{ProviderData: raw}}}}
		},
		"tool":          func(r *model.ChatRequest) { r.Tools = []model.ToolSpec{{Description: kb}} },
		"tool schema":   func(r *model.ChatRequest) { r.Tools = []model.ToolSpec{{Parameters: raw}} },
		"output schema": func(r *model.ChatRequest) { r.OutputSchema = raw },
	} {
		r := base
		edit(&r)
		if got := r.EstimateInputTokens(); got < 1000 || got > 1100 {
			t.Errorf("%s: 4000 bytes estimated at %d tokens, want about 1000", name, got)
		}
	}
	r := validRequest()
	r.Messages[0].Text = ""
	r.Messages[0].Text = strings.Repeat("a", 4*(model.MaxInputTokens-r.EstimateInputTokens()))
	if n := r.EstimateInputTokens(); n != model.MaxInputTokens {
		t.Fatalf("estimate = %d, want exactly the limit", n)
	}
	if err := r.Validate(); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	r.Messages[0].Text += "a"
	if got := codeOf(t, r.Validate()); got != model.CodeTooLarge {
		t.Errorf("one byte over: code = %q, want too_large", got)
	}
}

func TestCheckResponse(t *testing.T) {
	t.Parallel()
	schema := json.RawMessage(`{"type":"object","required":["n"],"properties":{"n":{"type":"integer"}},"additionalProperties":false}`)
	call := func(id, name, args string) []model.ToolCall {
		return []model.ToolCall{{ID: id, Name: name, Arguments: json.RawMessage(args)}}
	}
	for name, c := range map[string]struct {
		schema json.RawMessage
		resp   model.ChatResponse
		want   model.ErrorCode
	}{
		"free text":        {nil, model.ChatResponse{Message: model.Message{Text: "hi"}}, ""},
		"matches":          {schema, model.ChatResponse{Message: model.Message{Text: `{"n":1}`}}, ""},
		"wrong type":       {schema, model.ChatResponse{Message: model.Message{Text: `{"n":"1"}`}}, model.CodeSchema},
		"not JSON":         {schema, model.ChatResponse{Message: model.Message{Text: "Sure! {\"n\":1}"}}, model.CodeSchema},
		"trailing text":    {schema, model.ChatResponse{Message: model.Message{Text: `{"n":1} done`}}, model.CodeSchema},
		"truncated":        {schema, model.ChatResponse{Message: model.Message{Text: `{"n":`}, Finish: model.FinishLength}, model.CodeSchema},
		"empty":            {schema, model.ChatResponse{}, model.CodeSchema},
		"tool call":        {schema, model.ChatResponse{ToolCalls: call("1", "t", `{}`)}, ""},
		"call without id":  {nil, model.ChatResponse{ToolCalls: call("", "t", `{}`)}, model.CodeSchema},
		"call no name":     {nil, model.ChatResponse{ToolCalls: call("1", "", `{}`)}, model.CodeSchema},
		"call bad JSON":    {nil, model.ChatResponse{ToolCalls: call("1", "t", `{`)}, model.CodeSchema},
		"call not objects": {nil, model.ChatResponse{ToolCalls: call("1", "t", `[1]`)}, model.CodeSchema},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := validRequest()
			r.OutputSchema = c.schema
			if got := codeOf(t, r.CheckResponse(c.resp)); got != c.want {
				t.Errorf("code = %q, want %q", got, c.want)
			}
		})
	}
}

func TestCost(t *testing.T) {
	t.Parallel()
	p := model.Price{Input: 3_000_000, Output: 15_000_000}
	for _, c := range []struct{ in, out, want int64 }{{0, 0, 0}, {1000, 100, 4500}, {1, 0, 3}} {
		if got := p.Cost(c.in, c.out); got != c.want {
			t.Errorf("Cost(%d, %d) = %d, want %d", c.in, c.out, got, c.want)
		}
	}
	if got := (model.Price{Input: 1}).Cost(1, 0); got != 1 {
		t.Errorf("a fraction of a micro-unit = %d, want 1 (rounded up)", got)
	}
}
