package workerguard

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// Position is what one NextStep call saves on its run's workflow_ref row
// (ADR-021 "Saving workflow positions", ADR-021-E1).
type Position struct {
	// Directive is what the call returns: its Step is the run's position.
	Directive Directive
	// RecordChanged is the record_changed signal id the run now waits on, nil
	// for none. It is saved only if the record is still at RecordVersion.
	RecordChanged *uuid.UUID
	RecordVersion int64
	// Cause and Version are StepRef.Cause and StepRef.DefinitionVersionID.
	Cause, Version uuid.UUID
	// Taken is StepRef.Taken: the outbox id of the last signal delivery the
	// run received, used or dropped. An id that is no row of this run changes
	// nothing.
	Taken *uuid.UUID
	// From is StepRef.From: the step the run just left, nil on the first call
	// of a run and of a run that continued as new.
	From *uuid.UUID
	// FromExit is StepRef.FromExit: the way out of From the run took, as
	// ExitID. The log names where the walk came from only if both are set.
	FromExit *uuid.UUID
	// Steps are the steps the walk passed, in order, and last the one it
	// reached, Directive.Step.
	Steps []uuid.UUID
	// Walk names the call itself.
	Walk Walk
}

// Walk is one NextStep activity: the step it began at (the start step's real
// id, never uuid.Nil), and the scheduled time and attempt of the activity.
type Walk struct {
	Step        uuid.UUID
	ScheduledAt time.Time
	Attempt     int32
}

// Exit is a way out of a step.
type Exit string

// The ways out of a step a run can take.
const (
	ExitNext      Exit = "next"
	ExitOnTimeout Exit = "on_timeout"
	// ExitOnRejected: the step's change was refused (ADR-024 D14), or a person
	// rejected what an AI step proposed (ADR-012-A3).
	ExitOnRejected Exit = "on_rejected"
	// ExitOnError: an AI step failed (ADR-012-A3).
	ExitOnError Exit = "on_error"
)

// exits is the one table of ways out, each with the UUID that stands for it in
// a history: an activity argument may hold nothing else. A word is never
// changed or removed, only added.
//
//nolint:gochecknoglobals // the fixed table
var exits = []struct {
	exit Exit
	id   uuid.UUID
}{
	{ExitNext, newExitID(ExitNext)},
	{ExitOnTimeout, newExitID(ExitOnTimeout)},
	{ExitOnRejected, newExitID(ExitOnRejected)},
	{ExitOnError, newExitID(ExitOnError)},
}

func newExitID(e Exit) uuid.UUID { return uuid.NewSHA1(closeCodeSpace, []byte("exit:"+string(e))) }

// ExitID is the UUID of e, or uuid.Nil for a word the table does not have.
// Workflow code calls it, so it reads only the fixed table.
func ExitID(e Exit) uuid.UUID {
	for _, x := range exits {
		if x.exit == e {
			return x.id
		}
	}
	return uuid.Nil
}

// ErrTypePositionRefused is the ApplicationError type of ErrLateAttempt. A run
// that fails with it closes with the code position_refused (ADR-024-E2, E2-6).
const ErrTypePositionRefused = "nava.PositionRefused"

// positionRefusedMessage is the only message the guard records for the type.
const positionRefusedMessage = "workflow_ref: a later walk or attempt saved the run's position"

// ErrLateAttempt means the run is open but its position was saved by a later
// walk, or a later attempt of this one, so this attempt changed nothing. It is
// retryable: the result of a late attempt is thrown away, and a live one that
// lost a race succeeds on its next try.
var ErrLateAttempt = temporal.NewApplicationError(positionRefusedMessage, ErrTypePositionRefused)

// savePositionSQL saves a run's position and its record_changed wait in one
// statement: a second UPDATE of this row in one transaction can deadlock with
// a write that numbers a signal (ADR-021-E1).
//
//   - wait_until is set when the step changes and kept otherwise, so a retry,
//     or the first walk after a continue-as-new, does not move the end of a
//     wait that is already running. $7 is NULL for a step with no wait.
//   - signal_taken_seq only grows. The number comes from the outbox row the
//     delivery names, and only if that row is addressed to this run: an id of
//     another run, an unknown one or none (NULL) leaves it as it is.
//
// The last condition is the fence (ADR-021-E1). It accepts the run's first
// walk; a walk that began where the run stands, unless a later attempt of that
// walk saved already; and another attempt, or a later scheduling, of the walk
// that saved last. It refuses every other late attempt. The known exception
// (ADR-024-E2) is in docs/architecture/workflow-interpreter.md, "A late
// attempt": it changes walk_scheduled_at and walk_attempt only, so nothing may
// read those two as the newest attempt.
const savePositionSQL = `UPDATE workflow_ref r SET
    record_changed_signal_id = $4::uuid,
    step_id = $5::uuid,
    cause = $6::uuid,
    wait_until = CASE WHEN r.step_id IS DISTINCT FROM $5::uuid
                      THEN now() + make_interval(secs => $7::integer) ELSE r.wait_until END,
    definition_version_id = $8::uuid,
    definition_id = COALESCE(r.definition_id, (SELECT v.definition_id FROM workflow_definition_versions v
                                               WHERE v.tenant_id = $1::uuid AND v.id = $8::uuid)),
    walk_step_id = $9::uuid,
    walk_scheduled_at = $10::timestamptz,
    walk_attempt = $11::integer,
    signal_taken_seq = greatest(r.signal_taken_seq, (SELECT o.target_seq FROM outbox o
                                                     WHERE o.tenant_id = $1::uuid AND o.id = $13::uuid
                                                       AND o.target_key = $3::text || ':' || $2::uuid::text))
WHERE r.tenant_id = $1::uuid AND r.outbox_id = $2::uuid AND r.kind = $3::text
  AND r.closed_at IS NULL AND (
        r.step_id IS NULL
     OR (r.step_id = COALESCE($12::uuid, $9::uuid)
         AND NOT (r.walk_step_id = $9::uuid AND r.walk_scheduled_at = $10::timestamptz AND r.walk_attempt > $11::integer))
     OR (r.walk_step_id = $9::uuid
         AND (r.walk_scheduled_at, r.walk_attempt) <= ($10::timestamptz, $11::integer)))`

// The log of a run's steps (ADR-024 D6, TICK-1946): one row per walk, written
// only in the transaction of a save that changed the run's row. A repeat of a
// walk corrects its steps and keeps the time and the step it came from.
const (
	// logWalkSQL logs a walk that came from a step.
	logWalkSQL = `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps, from_step_id, from_exit)
VALUES ($1, $2, $3, $4::uuid[], $5, $6)
ON CONFLICT (tenant_id, run_id, walk_step_id) DO UPDATE SET steps = EXCLUDED.steps`
	// logFirstWalkSQL logs a walk that came from no step: the run's first, if
	// the run has no row yet or this walk's own. Otherwise the run continued
	// as new, and the walk that led to this step is logged already.
	logFirstWalkSQL = `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps)
SELECT $1::uuid, $2::uuid, $3::uuid, $4::uuid[]
WHERE NOT EXISTS (SELECT 1 FROM workflow_walk_log WHERE tenant_id = $1::uuid AND run_id = $2::uuid)
   OR EXISTS (SELECT 1 FROM workflow_walk_log WHERE tenant_id = $1::uuid AND run_id = $2::uuid AND walk_step_id = $3::uuid)
ON CONFLICT (tenant_id, run_id, walk_step_id) DO UPDATE SET steps = EXCLUDED.steps`
)

// positionRefusedSQL tells why savePositionSQL changed no row. It runs in the
// same transaction.
const positionRefusedSQL = `SELECT closed_at IS NOT NULL FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = $3`

// WaitTracker is interp.WaitTracker over workflow_ref (D-3-29, TICK-1589). The
// row is the calling run's, found from the activity's workflow id as
// CloseWorkflowRef finds it; the tenant is the activity's verified one.
type WaitTracker struct {
	Pool *pgxpool.Pool
}

// SavePosition saves p on the calling run's row and logs its walk, both or
// neither. It returns
//   - ErrRecordMoved if p.RecordChanged is set and the record is no longer at
//     p.RecordVersion;
//   - Rejected(RejectRunClosed), not retryable, if the run is closed;
//   - ErrLateAttempt if a later walk or attempt saved already;
//   - a non-retryable ErrTypeWorkflowRef if the workflow has no row.
//
// Any error leaves the row and the log as they were. It must run inside an activity.
func (w WaitTracker) SavePosition(ctx context.Context, tenantID, recordID uuid.UUID, p Position) error {
	return w.save(ctx, activity.GetInfo(ctx).WorkflowExecution.ID, tenantID, recordID, p)
}

// save is SavePosition for the workflow id workflowID.
func (w WaitTracker) save(ctx context.Context, workflowID string, tenantID, recordID uuid.UUID, p Position) error {
	tenant, ok := TenantFromContext(ctx)
	if !ok || tenant != tenantID {
		return temporal.NewNonRetryableApplicationError("workflow_ref: no verified tenant", ErrTypeTenantGuard, nil)
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind {
		return temporal.NewNonRetryableApplicationError("workflow_ref: not an interpreter run", ErrTypeWorkflowRef, nil)
	}
	return InTenantTx(ctx, w.Pool, func(tx pgx.Tx) error {
		if p.RecordChanged != nil {
			if err := lockRecordAt(ctx, tx, tenant, recordID, p.RecordVersion); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, savePositionSQL, tenant, ref, kind, p.RecordChanged,
			p.Directive.Step, p.Cause, p.Directive.waits(), p.Version,
			p.Walk.Step, p.Walk.ScheduledAt.Truncate(time.Microsecond), p.Walk.Attempt, p.From, p.Taken)
		if err != nil {
			return fmt.Errorf("workerguard: save position: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return logWalk(ctx, tx, tenant, ref, p)
		}
		return positionRefused(ctx, tx, tenant, ref, kind)
	})
}

// logWalk logs the walk p, whose position tx has just saved. The run's row is
// locked, so nothing else logs a walk of this run meanwhile.
func logWalk(ctx context.Context, tx pgx.Tx, tenant, ref uuid.UUID, p Position) error {
	// Text: behind PgBouncer pgx sends arguments without asking for their types
	// (QueryExecModeExec), and then it cannot encode a []uuid.UUID.
	steps := make([]string, len(p.Steps))
	for i, s := range p.Steps {
		steps[i] = s.String()
	}
	var err error
	if p.From != nil && p.FromExit != nil {
		_, err = tx.Exec(ctx, logWalkSQL, tenant, ref, p.Walk.Step, steps, p.From, p.FromExit)
	} else {
		_, err = tx.Exec(ctx, logFirstWalkSQL, tenant, ref, p.Walk.Step, steps)
	}
	if err != nil {
		return fmt.Errorf("workerguard: log the walk: %w", err)
	}
	return nil
}

// waits is how long d's step waits, or nil if it does not wait.
func (d Directive) waits() *int32 {
	if d.Kind != KindTimer && d.Kind != KindWaitSignal {
		return nil
	}
	return &d.WaitSeconds
}

// lockRecordAt holds the record at version until tx ends, or returns
// ErrRecordMoved.
func lockRecordAt(ctx context.Context, tx pgx.Tx, tenant, recordID uuid.UUID, version int64) error {
	var current int64
	switch err := tx.QueryRow(ctx, recordVersionSQL, tenant, recordID).Scan(&current); {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrRecordMoved
	case err != nil:
		return fmt.Errorf("workerguard: lock record: %w", err)
	}
	if current != version {
		return ErrRecordMoved
	}
	return nil
}

// positionRefused is the error for a position that changed no row.
func positionRefused(ctx context.Context, tx pgx.Tx, tenant, ref uuid.UUID, kind string) error {
	var closed bool
	switch err := tx.QueryRow(ctx, positionRefusedSQL, tenant, ref, kind).Scan(&closed); {
	case errors.Is(err, pgx.ErrNoRows):
		return temporal.NewNonRetryableApplicationError("workflow_ref: no row for this workflow", ErrTypeWorkflowRef, nil)
	case err != nil:
		return fmt.Errorf("workerguard: read refused position: %w", err)
	}
	if closed {
		return Rejected(RejectRunClosed)
	}
	return ErrLateAttempt
}
