package runview

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// turnContent names the parts of agent_turn.content that a reader may get. The
// column holds more, and nobody gets that: provider_data of a tool call, which
// is the model server's own, and model_source (ADR-012-A4 A4-8). So a part that
// is added later stays out until it is named here.
type turnContent struct {
	Messages []storedMessage `json:"messages"`
	Reply    *storedMessage  `json:"reply"`
	Finish   string          `json:"finish"`
	Failure  string          `json:"failure"`
}

type storedMessage struct {
	Role       string     `json:"role"`
	Text       string     `json:"text"`
	ToolCallID string     `json:"tool_call_id"`
	ToolCalls  []ToolCall `json:"tool_calls"`
}

// Message is one message of the conversation with the model.
type Message struct {
	Role       string     `json:"role"`
	Text       *string    `json:"text"`
	ToolCallID *string    `json:"tool_call_id"`
	ToolCalls  []ToolCall `json:"tool_calls"`
}

// ToolCall is a call the model asked for. Arguments is the stored JSON value.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// otherWord stands for a stored word this package doesn't know.
const otherWord = "other"

// finishes and failures are the words the agent writes (the second are Failure in
// internal/ai/agent). Any other word might come from a provider.
func finishes() []string {
	return []string{
		string(model.FinishStop), string(model.FinishLength), string(model.FinishToolCalls), string(model.FinishContentFilter),
		string(model.FinishOther),
	}
}

func failures() []string {
	return []string{
		"bad_definition", "not_opted_in", "no_model", "no_actions", "max_turns", "max_tool_calls", "max_input_tokens", "max_cost",
		"unknown_price", "model_gone", "repeated_call", "length", "no_answer", "schema", "model_refused", "model_unavailable",
		"gate_refused", "tool_failed", "action_failed", "unavailable",
	}
}

func word(s string, known []string) *string {
	switch {
	case s == "":
		return nil
	case !slices.Contains(known, s):
		s = otherWord
	}
	return &s
}

// errContent quotes nothing of the content, which a log must not show.
var errContent = errors.New("runview: a turn's content is not of the form its writer gives it")

// read fills in what the turn's stored content says. A purged turn has none and
// keeps its nils.
func (t *Turn) read(content []byte) error {
	if content == nil {
		return nil
	}
	var c turnContent
	if err := json.Unmarshal(content, &c); err != nil {
		return errContent
	}
	t.Messages = make([]Message, len(c.Messages)) // [] in JSON, never null
	for i, m := range c.Messages {
		t.Messages[i] = m.message()
	}
	if c.Reply != nil {
		m := c.Reply.message()
		t.Reply = &m
	}
	t.Finish, t.Failure = word(c.Finish, finishes()), word(c.Failure, failures())
	return nil
}

func (m storedMessage) message() Message {
	out := Message{Role: m.Role, ToolCalls: append([]ToolCall{}, m.ToolCalls...)}
	if m.Text != "" {
		out.Text = &m.Text
	}
	if m.ToolCallID != "" {
		out.ToolCallID = &m.ToolCallID
	}
	return out
}
