package cascade

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The refusals of ClaimRetryStart, in the order it checks them (ADR-024 D9).
var (
	// ErrNotRetryable means the run did not fail, or cannot be retried.
	ErrNotRetryable = errors.New("cascade: the run cannot be retried")
	// ErrAlreadyRetried means another run retries this one.
	ErrAlreadyRetried = errors.New("cascade: the run was retried already")
	// ErrWorkflowOff means the run's workflow is switched off.
	ErrWorkflowOff = errors.New("cascade: the workflow is switched off")
)

// Refusal is why a failed run cannot be retried, "" if it can.
type Refusal string

// The refusals, in the order they are checked. The first two are
// ErrNotRetryable.
const (
	// RefusedLoopLimit: workflows kept starting each other (I9).
	RefusedLoopLimit Refusal = "loop_limit"
	// RefusedOther: the failed step, the definition or the version is not known.
	RefusedOther          Refusal = "other"
	RefusedAlreadyRetried Refusal = "already_retried"
	RefusedWorkflowOff    Refusal = "workflow_off"
)

// RetryClaim is a claimed start of a run that retries a failed one.
type RetryClaim struct {
	start           Claim
	failedRun       uuid.UUID
	version         uuid.UUID
	startStep       uuid.UUID
	writeKeyRun     uuid.UUID
	failedOrigin    *uuid.UUID
	starterVersions []uuid.UUID
	starterSteps    []uuid.UUID
}

// Claimed reports whether this claim holds a start key.
func (c RetryClaim) Claimed() bool { return c.start.Claimed() }

// OutboxID is the id of the new run and of its start row.
func (c RetryClaim) OutboxID() uuid.UUID { return c.start.outboxID }

// TenantID is the tenant of the record and of both runs.
func (c RetryClaim) TenantID() uuid.UUID { return c.start.tenantID }

// RecordID is the record both runs are on.
func (c RetryClaim) RecordID() uuid.UUID { return c.start.recordID }

// DefinitionID is the workflow definition of both runs.
func (c RetryClaim) DefinitionID() uuid.UUID { return c.start.definitionID }

// Causation is the new origin, at depth 0.
func (c RetryClaim) Causation() (origin uuid.UUID, depth int16) { return c.start.Causation() }

// FailedRun is the run that is retried.
func (c RetryClaim) FailedRun() uuid.UUID { return c.failedRun }

// VersionID is the definition version of both runs.
func (c RetryClaim) VersionID() uuid.UUID { return c.version }

// StartStep is the step the new run starts at (ADR-024-E3 E3-5).
func (c RetryClaim) StartStep() uuid.UUID { return c.startStep }

// WriteKeyRun is the run whose write key the first step uses: the first run
// that tried the step.
func (c RetryClaim) WriteKeyRun() uuid.UUID { return c.writeKeyRun }

// FailedOrigin is the loop origin of the failed run, nil if its workflow_cause
// row is gone.
func (c RetryClaim) FailedOrigin() *uuid.UUID { return c.failedOrigin }

// Starters is the failed run's chain of starters, topmost first; nil if it was
// not recorded.
func (c RetryClaim) Starters() (versions, steps []uuid.UUID) {
	return c.starterVersions, c.starterSteps
}

// ClaimRetryStart is not built yet.
func ClaimRetryStart(context.Context, pgx.Tx, uuid.UUID) (RetryClaim, error) {
	return RetryClaim{}, ErrNotRetryable
}

// RetryRefusal is not built yet.
func RetryRefusal(context.Context, pgx.Tx, uuid.UUID) (Refusal, error) { return "", nil }
