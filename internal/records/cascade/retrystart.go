package cascade

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The refusals of ClaimRetryStart, in the order it checks them (ADR-024 D9).
var (
	// ErrNotRetryable means the run did not fail, or cannot be retried.
	ErrNotRetryable = errors.New("cascade: the run cannot be retried")
	// ErrAppliedUnknown means it isn't known what an AI step of the run did.
	ErrAppliedUnknown = errors.New("cascade: what an AI step did is not known")
	// ErrAlreadyRetried means another run retries this one.
	ErrAlreadyRetried = errors.New("cascade: the run was retried already")
	// ErrWorkflowOff means the run's workflow is switched off.
	ErrWorkflowOff = errors.New("cascade: the workflow is switched off")
)

// Refusal is why a failed run cannot be retried, "" if it can.
type Refusal string

// The refusals, in the order they are checked. The first three are
// ErrNotRetryable.
const (
	// RefusedLoopLimit: workflows kept starting each other (I9).
	RefusedLoopLimit Refusal = "loop_limit"
	// RefusedOther: the failed step, the definition or the version is not known.
	RefusedOther Refusal = "other"
	// RefusedAIStep: the retry would start at an AI step whose agent was created
	// already.
	RefusedAIStep Refusal = "ai_step"
	// RefusedAppliedUnknown: an AI step that the run passed has no count of the
	// actions it applied (ADR-012-A3 P16).
	RefusedAppliedUnknown Refusal = "applied_unknown"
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
	aiApplied       map[uuid.UUID]int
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

// AIApplied is how many actions each AI step of the failed run applied, by step
// id; empty if it knows of none (ADR-012-A3 P16).
func (c RetryClaim) AIApplied() map[uuid.UUID]int { return c.aiApplied }

// The kind of an interpreter run and the failure code of a loop stop, as
// internal/outbox and internal/workerguard name them: neither can be imported
// here, because outbox imports this package (TestRetryStartNames).
const (
	interpreterKind = "nava.interpreter"
	loopLimitCode   = "loop_limit"
)

const (
	recordOfRunSQL = `SELECT record_id FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` + interpreterKind + `'`
	failedRunSQL   = `SELECT r.record_id, r.definition_id, r.definition_version_id, r.failed_step_id, r.step_id, r.walk_step_id,
    r.start_step_id, r.write_key_run_id, r.starter_version_ids, r.starter_step_ids, c.causation_origin_id,
    r.closed_at IS NOT NULL AND r.outcome IS NOT DISTINCT FROM 'failed',
    r.failure_code IS NOT DISTINCT FROM '` + loopLimitCode + `',
    EXISTS (SELECT 1 FROM workflow_ref n WHERE n.tenant_id = r.tenant_id AND n.retry_of = r.outbox_id),
    coalesce(d.enabled, false)
FROM workflow_ref r
LEFT JOIN workflow_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.definition_id
LEFT JOIN workflow_cause c ON c.tenant_id = r.tenant_id AND c.outbox_id = r.outbox_id
WHERE r.tenant_id = $1 AND r.outbox_id = $2 AND r.kind = '` + interpreterKind + `'`
)

// failedRun is what a retry needs to know of the run it retries.
type failedRun struct {
	record                                 uuid.UUID
	definition, version                    *uuid.UUID
	failedStep, step, walkStep             *uuid.UUID
	startStep, writeKeyRun                 *uuid.UUID // set if it is itself a retry
	starterVersions, starterSteps          []uuid.UUID
	origin                                 *uuid.UUID
	failed, loopLimit, retried, workflowOn bool
	ai                                     aiSteps // read if it failed and start is known
}

func readFailedRun(ctx context.Context, tx pgx.Tx, tenant, run uuid.UUID) (f failedRun, err error) {
	err = tx.QueryRow(ctx, failedRunSQL, tenant, run).Scan(&f.record, &f.definition, &f.version, &f.failedStep, &f.step, &f.walkStep,
		&f.startStep, &f.writeKeyRun, &f.starterVersions, &f.starterSteps, &f.origin, &f.failed, &f.loopLimit, &f.retried, &f.workflowOn)
	if errors.Is(err, pgx.ErrNoRows) {
		return failedRun{}, ErrRecordNotFound
	}
	if err != nil {
		return failedRun{}, fmt.Errorf("cascade: read the failed run: %w", err)
	}
	if f.failed && f.failedStep != nil {
		step, _ := f.start(run)
		if f.ai, err = readAISteps(ctx, tx, tenant, run, step); err != nil {
			return failedRun{}, err
		}
	}
	return f, nil
}

// refusal is the first check that refuses the retry of a run that failed.
func (f *failedRun) refusal() Refusal {
	switch {
	case f.loopLimit:
		return RefusedLoopLimit
	case f.failedStep == nil, f.definition == nil, f.version == nil:
		return RefusedOther
	case f.ai.atStart:
		return RefusedAIStep
	case f.ai.unknown:
		return RefusedAppliedUnknown
	case f.retried:
		return RefusedAlreadyRetried
	case !f.workflowOn:
		return RefusedWorkflowOff
	}
	return ""
}

// start is the step the retry starts at and the run whose write key that step
// uses (ADR-024 D9, ADR-024-E3 E3-5). A failed walk that had saved its position
// goes on from there; otherwise the failed step itself is tried again. If run was
// a retry that failed at the very step it started at, the key stays the one of
// the run it borrowed from.
func (f *failedRun) start(run uuid.UUID) (step, writeKeyRun uuid.UUID) {
	step = *f.failedStep
	if f.step != nil && f.walkStep != nil && *f.walkStep == *f.failedStep {
		step = *f.step
	}
	if f.startStep != nil && f.writeKeyRun != nil && *f.startStep == step {
		return step, *f.writeKeyRun
	}
	return step, run
}

// ClaimRetryStart claims the start of a run that retries the failed run, for the
// retry route only (ADR-024 D9; TestClaimRetryStartOnlyInItsRoute). Like
// ClaimRootStart it claims under a new UUIDv7 origin at depth 0: a person asked
// for it, so a new cascade count begins. It is ErrNotRetryable, ErrAppliedUnknown,
// ErrAlreadyRetried or ErrWorkflowOff if the run can't be retried, checked in
// that order, and ErrRecordNotFound if the tenant has no such run or its record
// is gone.
//
// It locks the record, as ClaimStart does, and reads the run after that in a
// statement of its own, so it sees a retry that committed while it waited. The
// run's own row is not locked: a closed run no longer changes. If two claims
// did get past the check, the unique index workflow_ref_retry_of lets
// outbox.EnqueueRetryStart write only one.
//
// tx must come from tenancy.InTenantTx, at read committed. On an error the caller
// rolls tx back.
func ClaimRetryStart(ctx context.Context, tx pgx.Tx, run uuid.UUID) (RetryClaim, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return RetryClaim{}, ErrRecordNotFound
	}
	if err != nil {
		return RetryClaim{}, fmt.Errorf("cascade: claim retry: %w", err)
	}
	var record uuid.UUID
	switch err := tx.QueryRow(ctx, recordOfRunSQL, tenant, run).Scan(&record); {
	case errors.Is(err, pgx.ErrNoRows):
		return RetryClaim{}, ErrRecordNotFound
	case err != nil:
		return RetryClaim{}, fmt.Errorf("cascade: read the failed run's record: %w", err)
	}
	c, _, _, err := lockRow(ctx, tx, record)
	if err != nil {
		return RetryClaim{}, err
	}
	f, err := readFailedRun(ctx, tx, tenant, run)
	if err != nil {
		return RetryClaim{}, err
	}
	if !f.failed {
		return RetryClaim{}, ErrNotRetryable
	}
	switch f.refusal() {
	case RefusedLoopLimit, RefusedOther, RefusedAIStep:
		return RetryClaim{}, ErrNotRetryable
	case RefusedAppliedUnknown:
		return RetryClaim{}, ErrAppliedUnknown
	case RefusedAlreadyRetried:
		return RetryClaim{}, ErrAlreadyRetried
	case RefusedWorkflowOff:
		return RetryClaim{}, ErrWorkflowOff
	}
	if c.originID, err = uuid.NewV7(); err != nil {
		return RetryClaim{}, fmt.Errorf("cascade: new origin: %w", err)
	}
	c.definitionID = *f.definition
	c, claimed, err := claim(ctx, tx, c)
	if err != nil {
		return RetryClaim{}, err
	}
	if !claimed {
		return RetryClaim{}, errors.New("cascade: claim retry: the new origin's key is already held")
	}
	step, keyRun := f.start(run)
	return RetryClaim{
		start: c, failedRun: run, version: *f.version, startStep: step, writeKeyRun: keyRun, failedOrigin: f.origin,
		starterVersions: f.starterVersions, starterSteps: f.starterSteps, aiApplied: f.ai.applied,
	}, nil
}

// RetryRefusal is why ClaimRetryStart would refuse the failed run now, "" if it
// would not. It locks nothing. The run must have failed.
func RetryRefusal(ctx context.Context, tx pgx.Tx, run uuid.UUID) (Refusal, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("cascade: retry refusal: %w", err)
	}
	f, err := readFailedRun(ctx, tx, tenant, run)
	if err != nil {
		return "", err
	}
	return f.refusal(), nil
}
