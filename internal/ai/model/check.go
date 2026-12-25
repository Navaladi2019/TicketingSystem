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
	// maxPrice keeps Cost far from overflow: 1000 currency units per million
	// tokens.
	maxPrice = 1_000_000_000
	// MaxReportedTokens is the largest token count Cost accepts; a provider
	// that reports more is not believed.
	MaxReportedTokens = 1 << 31
)

// EstimateTokens estimates the tokens in n bytes of text, rounded up.
func EstimateTokens(n int) int { return (n + bytesPerToken - 1) / bytesPerToken }

// EstimateInputTokens estimates the input tokens of everything the request
// sends. The provider's own count differs by some percent.
func (r ChatRequest) EstimateInputTokens() int {
	n := len(r.OutputSchema)
	for _, m := range r.Messages {
		n += messageOverhead + len(m.Text) + len(m.ToolCallID)
		for _, c := range m.ToolCalls {
			n += len(c.ID) + len(c.Name) + len(c.Arguments)
		}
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
	p := r.Model.Price
	if r.Model.Name == "" || p.Input < 0 || p.Input > maxPrice || p.Output < 0 || p.Output > maxPrice ||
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
		if c.ID == "" || c.Name == "" || !isObject(c.Arguments) {
			return false
		}
	}
	return true
}

func isObject(raw json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) && json.Valid(raw)
}

// denyAll stops a schema from reading a file or a URL: the library's default
// loader reads files.
type denyAll struct{}

func (denyAll) Load(string) (any, error) { return nil, errors.New("schema loading is disabled") }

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

// Cost is the price of a call in micro-units, rounded up. Token counts are at
// most MaxReportedTokens.
func (p Price) Cost(input, output int64) int64 {
	const perMillion = 1_000_000
	return (input*p.Input + output*p.Output + perMillion - 1) / perMillion
}
