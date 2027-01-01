// Package model is the platform's port to language models (ADR-012 D7,
// RFC-030 D16, PLAN-013 contract C2). Every model call goes through Provider;
// internal/ai/model/openaicompat is the one adapter.
//
// Every implementation must pass the suite in internal/ai/model/contracttest.
package model

import (
	"context"
	"encoding/json"
)

// The bounds of one call (RFC-030 D34).
const (
	MaxInputTokens  = 32 * 1024
	MaxOutputTokens = 4096
	// MaxResponseBytes caps a provider's response body (RFC-030 SEC-N2).
	MaxResponseBytes = 1 << 20
)

// Provider sends one chat turn to a model.
//
// Every error is a *ProviderError. A response returned with an error carries
// Usage alone: a failed attempt the provider may bill still counts towards the
// cost cap (RFC-030 D6). When the request was never sent, the endpoint was
// refused or the provider answered with an error status, the attempt cost
// nothing and Usage is ChatRequest.Unbilled.
// When ctx ends, Chat stops the call and returns.
type Provider interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// ChatRequest is one turn. Messages must already be masked (RFC-030 D24).
type ChatRequest struct {
	Model    ModelRef
	Messages []Message
	Tools    []ToolSpec
	// OutputSchema is a JSON Schema 2020-12 document the answer must match
	// unless it calls tools. Nil means free text.
	OutputSchema json.RawMessage
	// MaxOutputTokens is at most the constant of that name; zero selects it.
	MaxOutputTokens int
}

// ModelRef is a resolved, pinned model configuration.
type ModelRef struct { //nolint:revive // name fixed by PLAN-013's interface contract C2
	Origin Origin
	// BaseURL is the API root, such as https://models.example.com/v1.
	BaseURL string
	// Name is the provider's name for the model.
	Name string
	// Price is nil when nobody stated one; a zero Price is free.
	Price *Price
}

// Origin says who entered a model's URL, and so where it may point. The zero
// value is refused, so a caller that forgets it cannot reach private space.
type Origin string

// The origins.
const (
	// OriginTenant is a URL a tenant entered: public https addresses only.
	OriginTenant Origin = "tenant"
	// OriginInstallation is a URL the operator configured: any address.
	OriginInstallation Origin = "installation"
)

// Price is in micro-units of the billing currency per million tokens.
type Price struct {
	Input, Output int64
}

// Role is who a message is from.
type Role string

// The roles.
const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool"
)

// Message is one entry of the conversation.
type Message struct {
	Role Role
	Text string
	// ToolCalls are the calls an assistant message made.
	ToolCalls []ToolCall
	// ToolCallID is the call a tool message answers.
	ToolCallID string
}

// ToolSpec offers a tool to the model. Parameters is a JSON Schema object, or
// nil for a tool without parameters.
type ToolSpec struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// ToolCall is a call the model asks for. Arguments is always a JSON object;
// it is not checked against the tool's Parameters.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
	// ProviderData is an opaque JSON object the provider wants back with this
	// call on every later turn, or nil. Gemini refuses the turn without it. It
	// must return with the same JSON values; spacing and key order may change,
	// as they do in a jsonb column. It is provider text: never log or show it.
	ProviderData json.RawMessage
}

// ChatResponse is the model's answer. ToolCalls are those of Message, so
// Message can be appended to the next request as it is.
type ChatResponse struct {
	Message   Message
	ToolCalls []ToolCall
	Usage     Usage
	Finish    FinishReason
	// Model and SystemFingerprint are what the response names, empty if it
	// names none (ADR-012-A4 A4-8). They are provider text: never log them.
	Model, SystemFingerprint string
}

// Usage is what a call consumed.
type Usage struct {
	InputTokens int64
	// OutputTokens includes thinking tokens, which providers bill as output.
	OutputTokens int64
	// CostMicros is in micro-units of the billing currency, rounded up, and nil
	// when the model has no price.
	CostMicros *int64
	// Estimated is set when a token count is the platform's own estimate,
	// because the provider reported none or an implausible one.
	Estimated bool
}

// FinishReason is why the model stopped.
type FinishReason string

// The finish reasons.
const (
	FinishStop          FinishReason = "stop"
	FinishLength        FinishReason = "length"
	FinishToolCalls     FinishReason = "tool_calls"
	FinishContentFilter FinishReason = "content_filter"
	FinishOther         FinishReason = "other"
)
