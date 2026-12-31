// Package contracttest is the suite every model.Provider must pass.
package contracttest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
)

// Factory returns a provider that answers with the scripted steps, and the
// model to call through it.
type Factory func(t *testing.T, steps ...fake.Step) (model.Provider, model.ModelRef)

// Run runs the suite.
func Run(t *testing.T, newProvider Factory) {
	t.Helper()
	request := func(ref model.ModelRef) model.ChatRequest {
		ref.Price = &model.Price{Input: 1_000_000, Output: 2_000_000}
		return model.ChatRequest{Model: ref, Messages: []model.Message{
			{Role: model.RoleSystem, Text: "Triage the ticket."},
			{Role: model.RoleUser, Text: "The printer <3rd floor> is on fire"},
		}}
	}
	// free is the usage of a call that was never sent or got an error status.
	free := model.Usage{CostMicros: new(int64)}
	wantCode := func(t *testing.T, resp model.ChatResponse, err error, code model.ErrorCode) {
		t.Helper()
		pe, ok := errors.AsType[*model.ProviderError](err)
		if !ok || pe.Code != code {
			t.Fatalf("error = %v, want code %s", err, code)
		}
		if resp.Usage = (model.Usage{}); !reflect.DeepEqual(resp, model.ChatResponse{}) {
			t.Errorf("a failed call returned more than usage: %+v", resp)
		}
	}

	t.Run("text and usage", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t, fake.Step{
			Expect: fake.Expect{Model: "contract", LastRole: model.RoleUser, LastContains: "<3rd floor>"},
			Reply:  fake.Reply{Text: "hardware", InputTokens: 100, OutputTokens: 7},
		})
		got, err := p.Chat(t.Context(), request(ref))
		if err != nil {
			t.Fatal(err)
		}
		want := model.ChatResponse{
			Message: model.Message{Role: model.RoleAssistant, Text: "hardware"},
			Usage:   model.Usage{InputTokens: 100, OutputTokens: 7, CostMicros: new(int64(114))},
			Finish:  model.FinishStop,
			Model:   "contract",
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("response = %+v, want %+v", got, want)
		}
	})

	t.Run("which model answered", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Text: "hardware", Model: "contract-2026-12", SystemFingerprint: "fp_1"}})
		got, err := p.Chat(t.Context(), request(ref))
		if err != nil || got.Model != "contract-2026-12" || got.SystemFingerprint != "fp_1" {
			t.Errorf("model %q, fingerprint %q, %v", got.Model, got.SystemFingerprint, err)
		}
	})

	t.Run("cost is unknown without a price and 0 when free", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			price *model.Price
			cost  *int64
		}{{nil, nil}, {&model.Price{}, new(int64(0))}} {
			p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Text: "hardware", InputTokens: 100, OutputTokens: 7}})
			req := request(ref)
			req.Model.Price = c.price
			got, err := p.Chat(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if want := (model.Usage{InputTokens: 100, OutputTokens: 7, CostMicros: c.cost}); !reflect.DeepEqual(got.Usage, want) {
				t.Errorf("price %v: usage = %+v, want %+v", c.price, got.Usage, want)
			}
		}
	})

	t.Run("usage is estimated when none is reported", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Text: "hardware"}})
		got, err := p.Chat(t.Context(), request(ref))
		if err != nil {
			t.Fatal(err)
		}
		if u := got.Usage; !u.Estimated || u.InputTokens == 0 || u.OutputTokens == 0 || u.CostMicros == nil || *u.CostMicros == 0 {
			t.Errorf("usage = %+v, want non-zero estimates", u)
		}
	})

	t.Run("a missing count is estimated", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Text: "hardware", InputTokens: 100}})
		got, err := p.Chat(t.Context(), request(ref))
		if err != nil {
			t.Fatal(err)
		}
		if want := (model.Usage{InputTokens: 100, OutputTokens: 2, CostMicros: new(int64(104)), Estimated: true}); !reflect.DeepEqual(got.Usage, want) {
			t.Errorf("usage = %+v, want %+v", got.Usage, want)
		}
	})

	t.Run("tool call round trip", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t,
			fake.Step{
				Expect: fake.Expect{Tools: []string{"get_ticket", "ping"}},
				Reply:  fake.Reply{ToolCalls: []fake.ToolCall{{ID: "c1", Name: "get_ticket", Arguments: json.RawMessage(`{"key":"INC-1"}`)}}},
			},
			fake.Step{
				Expect: fake.Expect{LastRole: model.RoleTool, LastContains: "on fire"},
				Reply:  fake.Reply{Text: "P1"},
			})
		req := request(ref)
		req.Tools = []model.ToolSpec{
			{Name: "get_ticket", Description: "Reads a ticket", Parameters: json.RawMessage(`{"type":"object"}`)},
			{Name: "ping"},
		}
		got, err := p.Chat(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got.Finish != model.FinishToolCalls || len(got.ToolCalls) != 1 || !reflect.DeepEqual(got.ToolCalls, got.Message.ToolCalls) {
			t.Fatalf("response = %+v, want one tool call", got)
		}
		if c := got.ToolCalls[0]; c.ID != "c1" || c.Name != "get_ticket" || string(c.Arguments) != `{"key":"INC-1"}` {
			t.Fatalf("call = %+v", c)
		}
		req.Messages = append(req.Messages, got.Message, model.Message{Role: model.RoleTool, ToolCallID: "c1", Text: "printer on fire"})
		if got, err = p.Chat(t.Context(), req); err != nil || got.Message.Text != "P1" {
			t.Fatalf("second turn = %+v, %v", got, err)
		}
	})

	// The host stores a message as jsonb between turns, so the data comes back
	// reformatted, and a nil field as null. The fake refuses the second turn
	// when the first call's data is missing or altered.
	t.Run("provider data round trip", func(t *testing.T) {
		t.Parallel()
		const data = `{"z":{"signature":"a<b/+=="},"a":[1, 2.0, 9007199254740993]}`
		p, ref := newProvider(t,
			fake.Step{Reply: fake.Reply{ToolCalls: []fake.ToolCall{
				{ID: "c1", Name: "ping", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(data)},
				{ID: "c2", Name: "ping", Arguments: json.RawMessage(`{}`)},
			}}},
			fake.Step{Expect: fake.Expect{LastRole: model.RoleTool}, Reply: fake.Reply{Text: "done"}})
		req := request(ref)
		req.Tools = []model.ToolSpec{{Name: "ping"}}
		got, err := p.Chat(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.ToolCalls) != 2 || len(got.ToolCalls[0].ProviderData) == 0 || got.ToolCalls[1].ProviderData != nil {
			t.Fatalf("calls = %+v, want provider data on the first only", got.ToolCalls)
		}
		req.Messages = append(req.Messages, stored(t, got.Message),
			model.Message{Role: model.RoleTool, ToolCallID: "c1", Text: "ok"},
			model.Message{Role: model.RoleTool, ToolCallID: "c2", Text: "ok"})
		if got, err = p.Chat(t.Context(), req); err != nil || got.Message.Text != "done" {
			t.Fatalf("second turn = %+v, %v", got, err)
		}
	})

	t.Run("output schema", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t,
			fake.Step{Reply: fake.Reply{Text: `{"priority":"P1"}`}},
			fake.Step{Reply: fake.Reply{Text: `{"priority":"P9"}`, InputTokens: 10, OutputTokens: 5}})
		req := request(ref)
		req.OutputSchema = json.RawMessage(`{"type":"object","required":["priority"],"properties":{"priority":{"enum":["P1","P2"]}}}`)
		if got, err := p.Chat(t.Context(), req); err != nil || got.Message.Text != `{"priority":"P1"}` {
			t.Fatalf("matching answer = %+v, %v", got, err)
		}
		got, err := p.Chat(t.Context(), req)
		if got.Usage.InputTokens != 10 || got.Usage.OutputTokens != 5 {
			t.Errorf("usage of the failed attempt = %+v, want 10 and 5", got.Usage)
		}
		wantCode(t, got, err, model.CodeSchema)
	})

	for _, code := range []model.ErrorCode{
		model.CodeTimeout, model.CodeRateLimited, model.CodeAuth, model.CodeBadRequest,
		model.CodeSchema, model.CodeTooLarge, model.CodeUpstream,
	} {
		t.Run("error "+string(code), func(t *testing.T) {
			t.Parallel()
			p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Error: code}})
			got, err := p.Chat(t.Context(), request(ref))
			if code == model.CodeSchema && got.Usage.InputTokens == 0 {
				t.Error("a malformed answer reported no usage")
			}
			if code != model.CodeSchema && !reflect.DeepEqual(got.Usage, free) {
				t.Errorf("usage = %+v, want none, at a cost of 0", got.Usage)
			}
			wantCode(t, got, err, code)
		})
	}

	t.Run("error without a price", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t, fake.Step{Reply: fake.Reply{Error: model.CodeRateLimited}})
		req := request(ref)
		req.Model.Price = nil
		got, err := p.Chat(t.Context(), req)
		if got.Usage != (model.Usage{}) {
			t.Errorf("usage = %+v, want none, at an unknown cost", got.Usage)
		}
		wantCode(t, got, err, model.CodeRateLimited)
	})

	// No step is scripted, so a request that is sent fails the test.
	t.Run("refused before sending", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t)
		req := request(ref)
		req.MaxOutputTokens = model.MaxOutputTokens + 1
		got, err := p.Chat(t.Context(), req)
		if !reflect.DeepEqual(got.Usage, free) {
			t.Errorf("usage = %+v, want none, at a cost of 0", got.Usage)
		}
		wantCode(t, got, err, model.CodeBadRequest)
		req = request(ref)
		req.Messages[1].Text = strings.Repeat("word ", model.MaxInputTokens)
		got, err = p.Chat(t.Context(), req)
		wantCode(t, got, err, model.CodeTooLarge)
	})

	t.Run("cancelled", func(t *testing.T) {
		t.Parallel()
		p, ref := newProvider(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got, err := p.Chat(ctx, request(ref))
		wantCode(t, got, err, model.CodeTimeout)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want context.Canceled", err)
		}
	})
}

// stored returns m as it comes back from a jsonb column: the same values with
// other spacing and key order.
func stored(t *testing.T, m model.Message) model.Message {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber() // jsonb keeps every digit
	var values any
	if err := d.Decode(&values); err != nil {
		t.Fatal(err)
	}
	if raw, err = json.MarshalIndent(values, "", "  "); err != nil {
		t.Fatal(err)
	}
	var out model.Message
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
