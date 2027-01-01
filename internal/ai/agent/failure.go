package agent

import (
	"errors"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
)

// Failure is why a run ends with on_error. It is the only thing about it that a
// log, a span, an error or Temporal's history may show.
type Failure string

// The failures. None of them is retried.
const (
	FailBadDefinition    Failure = "bad_definition" // the step, the agent's spec or its model row can't be used
	FailNotOptedIn       Failure = "not_opted_in"   // at the start, or before any later call
	FailNoModel          Failure = "no_model"       // the job has none, or it isn't in the tenant's region
	FailNoActions        Failure = "no_actions"
	FailMaxTurns         Failure = "max_turns"
	FailMaxToolCalls     Failure = "max_tool_calls"
	FailMaxInputTokens   Failure = "max_input_tokens"
	FailMaxCost          Failure = "max_cost"
	FailUnknownPrice     Failure = "unknown_price" // with max_cost
	FailModelGone        Failure = "model_gone"    // the operator removed or moved it
	FailRepeatedCall     Failure = "repeated_call"
	FailLength           Failure = "length" // the answer was cut off
	FailNoAnswer         Failure = "no_answer"
	FailSchema           Failure = "schema"
	FailModelRefused     Failure = "model_refused"     // the server refused the request
	FailModelUnavailable Failure = "model_unavailable" // all attempts failed
	FailGateRefused      Failure = "gate_refused"
	FailToolFailed       Failure = "tool_failed"   // a tool that only reads
	FailActionFailed     Failure = "action_failed" // an action that may run can't
	FailUnavailable      Failure = "unavailable"   // one of our own activities failed
)

// CantStart is Create's answer when no agent can run for the step. No row was
// written, and another attempt would find the same.
type CantStart struct{ Failure Failure }

func (e *CantStart) Error() string { return "agent: can't start: " + string(e.Failure) }

// cantStart maps a refusal of settings.Resolve. Any other error is a fault that
// is retried.
func cantStart(err error) error {
	switch {
	case errors.Is(err, settings.ErrNotOptedIn):
		return &CantStart{FailNotOptedIn}
	case errors.Is(err, settings.ErrNoModel), errors.Is(err, settings.ErrResidency):
		return &CantStart{FailNoModel}
	case errors.Is(err, settings.ErrInstallationModel):
		return &CantStart{FailModelGone}
	case errors.Is(err, settings.ErrUnknownRole):
		return &CantStart{FailBadDefinition}
	}
	return err
}
