package workerguard

import (
	"errors"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
)

// How a run ended (workflow_ref.outcome, ADR-024 D7). A closed row without
// one means "result not recorded".
const (
	outcomeCompleted = "completed"
	outcomeFailed    = "failed"
	outcomeStopped   = "stopped"
)

// The failure codes that are no Rejection. Every code is a fixed word
// (workflow_ref.failure_code), never error text.
const (
	codeTimeout  = "timeout"
	codeCanceled = "canceled"
	codeOther    = "other"
	// codePositionRefused: every attempt to save the run's position was
	// refused as late (ADR-024-E2, E2-6).
	codePositionRefused = "position_refused"
)

// CloseInput is the argument of CloseWorkflowRefActivity for a run that
// failed. All three are UUIDs: the guard refuses any other text in an activity
// argument, so Code is the UUID of a fixed word (FailureCode).
type CloseInput struct {
	// Step is the step the run failed at; uuid.Nil is Version's start step.
	Step uuid.UUID `json:"step"`
	Code uuid.UUID `json:"code"`
	// Version is the run's definition version; uuid.Nil if it is not known.
	Version uuid.UUID `json:"version"`
}

// closeCodeSpace is the name space of the code UUIDs. It never changes: the
// UUIDs are in histories.
//
//nolint:gochecknoglobals // a constant
var closeCodeSpace = uuid.MustParse("8f1d3c2a-6b5e-4f70-9a81-0c2d3e4f5a6b")

// closeCode is one failure code: its word, the UUID that stands for it in a
// history, and the Rejection it is the code of, if any.
type closeCode struct {
	word      string
	id        uuid.UUID
	rejection Rejection
}

// closeCodes is the one table of failure codes. It is a list, not a map:
// workflow code reads it, and may not range over a map. A word is never
// changed or removed, only added: its UUID is in histories.
//
//nolint:gochecknoglobals // the fixed table
var closeCodes = []closeCode{
	newCloseCode("not_found", RejectNotFound),
	newCloseCode("bad_input", RejectInput),
	newCloseCode("step_invalid", RejectStep),
	newCloseCode("directive_invalid", RejectDirective),
	newCloseCode("validation", RejectValidation),
	newCloseCode("illegal_transition", RejectTransition),
	newCloseCode("forbidden", RejectForbidden),
	newCloseCode("loop_limit", RejectLoopLimit),
	newCloseCode("run_closed", RejectRunClosed),
	newCloseCode(codePositionRefused, ""),
	newCloseCode(codeTimeout, ""),
	newCloseCode(codeCanceled, ""),
	newCloseCode(codeOther, ""),
}

func newCloseCode(word string, r Rejection) closeCode {
	return closeCode{word: word, id: uuid.NewSHA1(closeCodeSpace, []byte(word)), rejection: r}
}

// FailureCode is the code of the error a run is about to fail with, as the
// UUID CloseInput carries. Workflow code calls it, so it reads only err and
// the fixed table.
func FailureCode(err error) uuid.UUID {
	if temporal.IsCanceledError(err) {
		return codeID(codeCanceled)
	}
	if temporal.IsTimeoutError(err) {
		return codeID(codeTimeout)
	}
	app, ok := errors.AsType[*temporal.ApplicationError](err)
	if !ok {
		return codeID(codeOther)
	}
	switch app.Type() {
	case ErrTypePositionRefused:
		return codeID(codePositionRefused)
	case ErrTypeWorkflowRejected:
		if text, ok := cutPrefix(app.Message(), rejectionPrefix); ok {
			for _, c := range closeCodes {
				if c.rejection != "" && string(c.rejection) == text {
					return c.id
				}
			}
		}
	}
	return codeID(codeOther)
}

func codeID(word string) uuid.UUID {
	for _, c := range closeCodes {
		if c.word == word {
			return c.id
		}
	}
	return uuid.Nil
}

// codeWord is the word id stands for, or codeOther for an id the table does
// not have (a newer worker's code, after a rollback).
func codeWord(id uuid.UUID) string {
	for _, c := range closeCodes {
		if c.id == id {
			return c.word
		}
	}
	return codeOther
}
