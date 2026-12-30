// Package runcheck is the hourly check for dead workflow runs (ADR-024 D7,
// ADR-024-E1, ADR-024-E2): it asks Temporal about each run whose workflow_ref
// row is open for no visible reason, and closes or flags the row.
//
// Temporal is reached only through Runs, whose one adapter is temporalstatus.
package runcheck

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// Status is what Temporal says about a run.
type Status int

const (
	// NoAnswer is every answer that says nothing about the run: Temporal
	// refused the call, did not answer in time, or named a status this
	// package does not know. The run is left alone.
	NoAnswer Status = iota
	// Running means the run is open. One that continued as new is running too.
	Running
	// Completed means the run returned.
	Completed
	// Failed means the run ended with an error.
	Failed
	// TimedOut means the run reached its time limit.
	TimedOut
	// Stopped means the run was cancelled or terminated.
	Stopped
	// Unknown means Temporal answered that it does not have this workflow id. It
	// never started, or Temporal deleted it after its retention time.
	Unknown
)

// String is the fixed word a log line and a metric use.
func (s Status) String() string {
	switch s {
	case Running:
		return "running"
	case Completed:
		return "completed"
	case Failed:
		return "failed"
	case TimedOut:
		return "timed_out"
	case Stopped:
		return "stopped"
	case Unknown:
		return "unknown"
	default:
		return "no_answer"
	}
}

// Answer is all that crosses the port: nothing of Temporal's own answer or of
// an error's text.
type Answer struct {
	Status Status
	// WorkflowTaskAttempt is the attempt the pending workflow task is on, 0
	// with none. The attempts of pending activities are not in it.
	WorkflowTaskAttempt int32
	// Reason is, with NoAnswer only, the kind of error: a gRPC code's name or
	// a fixed word.
	Reason string
	// Silent is set with NoAnswer when Temporal could not be reached or did not
	// answer in time, so the next call probably fares no better.
	Silent bool
}

// ErrRunNotFound means the verified tenant has no workflow_ref row for the
// run, so nothing was asked.
var ErrRunNotFound = errors.New("runcheck: the tenant has no such run")

// Runs asks the workflow engine about one run of the tenant that the worker
// guard verified. run is the run's workflow_ref outbox id: the adapter builds
// the workflow id from the row it reads as that tenant, so a caller cannot
// name a workflow. An error is ours (no tenant, no row, the database);
// anything that went wrong on Temporal's side is NoAnswer.
type Runs interface {
	Status(ctx context.Context, run uuid.UUID) (Answer, error)
}
