// Package external is the port to AI agents that run in somebody else's
// system (ADR-012 D4, RFC-030 D8). internal/ai/a2a is its one adapter. Our own
// agent is not behind this port.
package external

import (
	"context"
	"encoding/json"
)

// Agent is the ExternalAgent port of RFC-030 D8: one external agent. It is a
// pure client: which send attempt landed, and whether a result counts, is
// decided by the run (ADR-012-E2, E2-2), never here. Every error is an *Error.
type Agent interface {
	// FetchCard reads the agent's card. The SHA-256 is over the bytes as
	// served, so a card that changed in any way has another hash.
	FetchCard(ctx context.Context, baseURL string) (card *Card, sha256 [32]byte, err error)
	// Start opens a task for a run.
	Start(ctx context.Context, card *Card, r StartRequest) (Snapshot, error)
	// Continue answers the question of an input-required task.
	Continue(ctx context.Context, card *Card, r ContinueRequest) (Snapshot, error)
	// Get reads a task with its full history.
	Get(ctx context.Context, card *Card, taskID string) (Snapshot, error)
	// FindByRunKey returns the tasks whose context is runKey, and no other
	// task, whatever the agent answers. Their Artifacts are empty: read the
	// chosen task with Get. An agent without a lookup gives
	// ErrLookupUnsupported.
	FindByRunKey(ctx context.Context, card *Card, runKey string) ([]Snapshot, error)
	// Cancel cancels a task. A task that has already ended is not an error:
	// its state is returned.
	Cancel(ctx context.Context, card *Card, taskID string) (Snapshot, error)
}

// Card is an agent's card. Raw is what gets pinned, and a Card holding only a
// pinned Raw is enough for every call.
type Card struct {
	Raw json.RawMessage
	// URL is the address the card names, where every call but FetchCard goes.
	// It may be on another host than the card. FetchCard sets it; the calls
	// read the address from Raw.
	URL string
	// PushNotifications reports whether the agent says it can call us back.
	// FetchCard sets it; the calls do not read it.
	PushNotifications bool
}

// State is the state of a task.
type State string

// The task states.
const (
	StateSubmitted     State = "submitted"
	StateWorking       State = "working"
	StateInputRequired State = "input-required"
	StateAuthRequired  State = "auth-required"
	StateCompleted     State = "completed"
	StateFailed        State = "failed"
	StateCanceled      State = "canceled"
	StateRejected      State = "rejected"
)

// Terminal reports whether a task in state s has ended.
func (s State) Terminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCanceled, StateRejected:
		return true
	}
	return false
}

// Part is one piece of content: Text, or Data when Data is not nil.
type Part struct {
	Text string
	Data json.RawMessage
}

// Artifact is one result of a task. File and link parts are left out: only
// text and data are read from an agent.
type Artifact struct {
	ID    string
	Name  string
	Parts []Part
}

// Snapshot is what we keep of a task (ADR-012-E2, E2-8). The agent's system
// sends our run token back in the task's history and metadata, so of the
// history only the message ids are here and of the metadata nothing. Question
// and Artifacts are the agent's own words, and untrusted.
type Snapshot struct {
	TaskID    string
	ContextID string
	State     State
	// Question and QuestionID are the text and the id of the status message,
	// set only while State is input-required. An empty QuestionID then means
	// that the agent sent no question to answer.
	Question   string
	QuestionID string
	// MessageIDs are the ids in the history, oldest first, as far back as the
	// agent returned it.
	MessageIDs []string
	Artifacts  []Artifact
}

// StartRequest opens a task. Never log it: it holds the run token.
type StartRequest struct {
	// RunKey becomes the task's context id.
	RunKey string
	// MessageID is the caller's (ADR-012-E2, E2-3); no adapter makes one up.
	MessageID string
	RunToken  string
	Parts     []Part
	// Async asks the agent to answer at once instead of when the task ends.
	Async bool
	// Push is where the agent reports changes. Nil means poll only.
	Push *PushTarget
}

// ContinueRequest answers a task's question. Never log it: it holds the run
// token.
type ContinueRequest struct {
	TaskID    string
	RunKey    string
	MessageID string
	RunToken  string
	Parts     []Part
	Async     bool
}

// PushTarget is the doorbell the agent may ring.
type PushTarget struct {
	URL string
	// RunRef says which run a call is about. It is no credential (E2-4).
	RunRef string
	// Bearer is the endpoint's own credential (ADR-011-A2). Empty sends none.
	Bearer string
}
