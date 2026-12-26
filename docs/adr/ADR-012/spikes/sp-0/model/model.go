// Package model is the fake model both hosts call. It is a pure function of
// the conversation, so a retried call gives the same answer. Its texts hold
// canaries the history scan looks for.
package model

import "errors"

// Canaries: none may appear in any history.
const (
	PromptCanary   = "CANARY-PROMPT-7f3a"
	TicketCanary   = "CANARY-TICKET-91bc"
	ReplyCanary    = "CANARY-REPLY-c20e"
	ProviderCanary = "CANARY-PROVIDER-55d1"
)

// Canaries lists them for the scan.
func Canaries() []string {
	return []string{PromptCanary, TicketCanary, ReplyCanary, ProviderCanary}
}

// Instruction is the system prompt.
const Instruction = "Triage the ticket. " + PromptCanary

// Tool names. Escalate and Comment need approval.
const (
	ReadTicket = "read_ticket"
	Escalate   = "escalate"
	Comment    = "public_comment"
)

// NeedsApproval is the write policy (RFC-030 D19, D20).
func NeedsApproval(tool string) bool { return tool == Escalate || tool == Comment }

// ErrProvider stands for a provider failure that quotes the prompt.
var ErrProvider = errors.New("provider 400: bad prompt " + ProviderCanary)

// Reply is one model turn: a tool call, or the final text.
type Reply struct {
	CallID string            `json:"call_id,omitempty"`
	Tool   string            `json:"tool,omitempty"`
	Args   map[string]string `json:"args,omitempty"`
	Text   string            `json:"text,omitempty"`
}

// Next answers the turn after the given tool results: read, escalate, comment,
// classify.
func Next(answered map[string]bool) Reply {
	switch {
	case !answered[ReadTicket]:
		return Reply{CallID: "call-1", Tool: ReadTicket, Args: map[string]string{}}
	case !answered[Escalate]:
		return Reply{CallID: "call-2", Tool: Escalate, Args: map[string]string{"text": "raise to P1 " + ReplyCanary}}
	case !answered[Comment]:
		return Reply{CallID: "call-3", Tool: Comment, Args: map[string]string{"text": "we are on it " + ReplyCanary}}
	}
	return Reply{Text: "category=network " + ReplyCanary}
}
