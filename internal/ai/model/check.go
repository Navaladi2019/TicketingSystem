package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	// bytesPerToken is the usual ratio for English text and JSON.
	bytesPerToken = 4
	// messageOverhead is the bytes counted for a message's role and framing.
	messageOverhead = 16
	// MaxPrice is the highest Price.Input and Price.Output. It keeps Cost far from overflow: 1000 currency units per million
	// tokens.
	MaxPrice = 1_000_000_000
	// maxReportedTokens is the largest token count a provider is believed on.
	maxReportedTokens = 1 << 31
)

// EstimateTokens estimates the tokens in n bytes of text, rounded up.
func EstimateTokens(n int) int { return (n + bytesPerToken - 1) / bytesPerToken }

// Size is the bytes of the message that a model reads or writes.
func (m Message) Size() int {
	n := len(m.Text) + len(m.ToolCallID)
	for _, c := range m.ToolCalls {
		n += len(c.ID) + len(c.Name) + len(c.Arguments) + len(c.ProviderData)
	}
	return n
}

// EstimateInputTokens estimates the input tokens of everything the request
// sends. The provider's own count differs by some percent.
func (r ChatRequest) EstimateInputTokens() int {
	n := len(r.OutputSchema)
	for _, m := range r.Messages {
		n += messageOverhead + m.Size()
	}
	for _, t := range r.Tools {
		n += len(t.Name) + len(t.Description) + len(t.Parameters)
	}
	return EstimateTokens(n)
}

// Validate checks the request before it is sent: too_large when the input
// estimate is over MaxInputTokens, bad_request for anything malformed.
func (r ChatRequest) Validate() error {
	if !r.wellFormed() {
		return NewError(CodeBadRequest, nil)
	}
	if r.EstimateInputTokens() > MaxInputTokens {
		return NewError(CodeTooLarge, nil)
	}
	return nil
}

func (r ChatRequest) wellFormed() bool {
	switch r.Model.Origin {
	case OriginTenant, OriginInstallation:
	default:
		return false
	}
	if p := r.Model.Price; p != nil && (p.Input < 0 || p.Input > MaxPrice || p.Output < 0 || p.Output > MaxPrice) {
		return false
	}
	if r.Model.Name == "" ||
		r.MaxOutputTokens < 0 || r.MaxOutputTokens > MaxOutputTokens || len(r.Messages) == 0 {
		return false
	}
	for _, m := range r.Messages {
		switch m.Role {
		case RoleSystem, RoleUser, RoleAssistant:
		case RoleTool:
			if m.ToolCallID == "" {
				return false
			}
		default:
			return false
		}
		if !callsWellFormed(m.ToolCalls) {
			return false
		}
	}
	for _, t := range r.Tools {
		if t.Name == "" || (t.Parameters != nil && !isObject(t.Parameters)) {
			return false
		}
	}
	if r.OutputSchema != nil {
		if _, err := compile(r.OutputSchema); err != nil {
			return false
		}
	}
	return true
}

// CheckResponse returns a schema error when a tool call is malformed, or when
// the answer calls no tool and does not match OutputSchema. An answer cut
// short does not match.
func (r ChatRequest) CheckResponse(resp ChatResponse) error {
	if !callsWellFormed(resp.ToolCalls) {
		return NewError(CodeSchema, nil)
	}
	if r.OutputSchema == nil || len(resp.ToolCalls) > 0 {
		return nil
	}
	schema, err := compile(r.OutputSchema)
	if err != nil {
		return NewError(CodeBadRequest, nil)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(resp.Message.Text))
	if err != nil || schema.Validate(doc) != nil {
		return NewError(CodeSchema, nil)
	}
	return nil
}

func callsWellFormed(calls []ToolCall) bool {
	for _, c := range calls {
		if c.ID == "" || c.Name == "" || !isObject(c.Arguments) ||
			(!isNull(c.ProviderData) && !isObject(c.ProviderData)) {
			return false
		}
	}
	return true
}

// isNull reports whether raw is nothing: empty, or the null a nil
// json.RawMessage becomes when it is stored as JSON.
func isNull(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) == 0 || string(raw) == "null"
}

// ObjectOrNil returns raw when it is a JSON object, else nil.
func ObjectOrNil(raw json.RawMessage) json.RawMessage {
	if !isObject(raw) {
		return nil
	}
	return raw
}

func isObject(raw json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) && json.Valid(raw)
}

// denyAll stops a schema from reading a file or a URL: the library's default
// loader reads files.
type denyAll struct{}

func (denyAll) Load(string) (any, error) { return nil, errors.New("schema loading is disabled") }

// CheckSchema reports whether raw can be a ChatRequest's OutputSchema. The
// error holds text of the schema.
func CheckSchema(raw json.RawMessage) error {
	_, err := compile(raw)
	return err
}

func compile(raw json.RawMessage) (*jsonschema.Schema, error) {
	const url = "urn:nava:output-schema"
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(denyAll{})
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	return c.Compile(url)
}

// Usage prices one attempt from the token counts the provider reported, zero
// for a count it did not. A missing or implausible count is replaced by an
// estimate, so that no attempt looks free to the cost cap. outputBytes is the
// size of the answer received.
func (r ChatRequest) Usage(input, output int64, outputBytes int) Usage {
	var u Usage
	count := func(reported int64, estimate int) int64 {
		if PlausibleTokens(reported) && (reported > 0 || estimate == 0) {
			return reported
		}
		u.Estimated = true
		return int64(estimate)
	}
	u.InputTokens = count(input, r.EstimateInputTokens())
	u.OutputTokens = count(output, EstimateTokens(outputBytes))
	if r.Model.Price != nil {
		u.CostMicros = new(r.Model.Price.Cost(u.InputTokens, u.OutputTokens))
	}
	return u
}

// Unbilled is the usage of an attempt that was never sent or got an error
// status. It cost 0, or an unknown amount when the model has no price.
func (r ChatRequest) Unbilled() Usage {
	if r.Model.Price == nil {
		return Usage{}
	}
	return Usage{CostMicros: new(int64)}
}

// PlausibleTokens reports whether a provider's token count can be believed.
func PlausibleTokens(n int64) bool { return n >= 0 && n <= maxReportedTokens }

// Cost is the price of a call in micro-units, rounded up, for plausible token
// counts.
func (p Price) Cost(input, output int64) int64 {
	const perMillion = 1_000_000
	return (input*p.Input + output*p.Output + perMillion - 1) / perMillion
}
