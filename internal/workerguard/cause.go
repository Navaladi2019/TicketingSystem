package workerguard

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The causation rule of an interpreter write (Security condition on TICK-88,
// S11b contract D-3-29): origin and depth come only from the workflow_cause
// row the enqueuing transaction wrote for the delivery that resumed the run,
// read under RLS, and only if that row belongs to this run. The run is the
// one its workflow id names, never an argument.

var (
	// ErrCauseNotFound means the transaction's tenant has no workflow_cause
	// row with that outbox id, or none was named.
	ErrCauseNotFound = errors.New("workerguard: workflow cause not found")
	// ErrForeignCause means the workflow_cause row belongs to another run,
	// or the calling workflow is not a relay-started interpreter run.
	ErrForeignCause = errors.New("workerguard: workflow cause is not this run's")
	// ErrStaleCause means the run has a newer workflow_cause row than the
	// one named: the named delivery is not the run's latest. A raw Temporal
	// signal that replays an old delivery id could otherwise reset the
	// cascade depth (Security review of P3-42, Low).
	ErrStaleCause = errors.New("workerguard: workflow cause is older than the run's newest")
)

// causeSQL reads one workflow_cause row by primary key. The tenant predicate
// is explicit as well as RLS's (TICK-480).
//
// newer is true when another row of the same run is later, by created_at and
// then by id: the run's newest row is the only one that may cause a write.
const causeSQL = `SELECT c.ref_outbox_id, c.causation_origin_id, c.causation_depth,
       EXISTS (SELECT 1 FROM workflow_cause n
               WHERE n.tenant_id = c.tenant_id AND n.ref_outbox_id = c.ref_outbox_id
                 AND (n.created_at, n.outbox_id) > (c.created_at, c.outbox_id)) AS newer
FROM workflow_cause c
WHERE c.tenant_id = $1 AND c.outbox_id = $2`

// ResolveCause returns the causation of the next write the calling
// interpreter run makes: the origin of the workflow_cause row named by cause
// (interp.StepRef.Cause) and its depth plus one (A5-7). It reads the row in
// tx, which must be a tenant transaction of the activity's verified tenant,
// under RLS. The run's own ref comes from the activity's workflow id
// (t:<tenant>:nava.interpreter:<start outbox id>), as CloseWorkflowRef takes
// it; a row whose ref_outbox_id is not that ref is ErrForeignCause, and a row
// older than the run's newest is ErrStaleCause.
//
// It reads nothing else: not RunInput, not the Delivery, not any other
// StepRef field. A depth past the limit is returned as is; the pipeline
// refuses that write and audits it (cascade_too_deep).
//
// It must run inside an activity. The P3-43 RecordWriter adapter calls it.
func ResolveCause(ctx context.Context, tx pgx.Tx, cause uuid.UUID) (outbox.Causation, error) {
	return resolveCause(ctx, tx, activity.GetInfo(ctx).WorkflowExecution.ID, cause)
}

// resolveCause is ResolveCause for the workflow id workflowID.
func resolveCause(ctx context.Context, tx pgx.Tx, workflowID string, cause uuid.UUID) (outbox.Causation, error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return outbox.Causation{}, tenancy.ErrNoTenant
	}
	txTenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return outbox.Causation{}, fmt.Errorf("workerguard: %w", err)
	}
	if txTenant != tenant {
		return outbox.Causation{}, ErrForeignCause
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind {
		return outbox.Causation{}, ErrForeignCause
	}
	if wfTenant, err := TenantOf(workflowID); err != nil || wfTenant != tenant {
		return outbox.Causation{}, ErrForeignCause
	}
	if cause == uuid.Nil {
		return outbox.Causation{}, ErrCauseNotFound
	}
	var (
		owner  uuid.UUID
		origin uuid.UUID
		depth  int16
		newer  bool
	)
	switch err := tx.QueryRow(ctx, causeSQL, tenant, cause).Scan(&owner, &origin, &depth, &newer); {
	case errors.Is(err, pgx.ErrNoRows):
		return outbox.Causation{}, ErrCauseNotFound
	case err != nil:
		return outbox.Causation{}, fmt.Errorf("workerguard: read workflow cause: %w", err)
	}
	if owner != ref {
		return outbox.Causation{}, ErrForeignCause
	}
	if newer {
		return outbox.Causation{}, ErrStaleCause
	}
	return outbox.Causation{OriginID: origin, Depth: depth + 1}, nil
}

// setWaitSQL sets or clears the run's record_changed wait. nava_worker may
// UPDATE this column only. A closed run is left alone.
const setWaitSQL = `UPDATE workflow_ref SET record_changed_signal_id = $3
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = $4 AND closed_at IS NULL`

// ErrRunClosed means the calling run's workflow_ref row is closed or gone.
var ErrRunClosed = errors.New("workerguard: the run is closed")

// openRunSQL locks the run's row while it is open. FOR SHARE makes a close
// wait until the transaction ends; two steps never wait for each other.
const openRunSQL = `SELECT 1 FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL FOR SHARE`

// LockOpenRun checks that the calling interpreter run is open and holds it
// open until tx ends, or returns ErrRunClosed: a run that was stopped, or
// whose row is purged already, may not write (ADR-024 "Stop and retry"). The
// tenant is the activity's verified one and the run comes from the activity's
// workflow id (RunRef), never from an argument. tx must be a transaction of
// that tenant.
//
// Lock order: the caller holds the record's lock before it calls this
// (pipeline.Command.AfterLock), as SetRecordChangedWait and a signal's number
// take them. It must run inside an activity.
func LockOpenRun(ctx context.Context, tx pgx.Tx) error {
	ref, err := RunRef(ctx)
	if err != nil {
		return err
	}
	tenant, _ := TenantFromContext(ctx) // RunRef checked it
	var one int
	switch err := tx.QueryRow(ctx, openRunSQL, tenant, ref).Scan(&one); {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrRunClosed
	case err != nil:
		return fmt.Errorf("workerguard: lock run: %w", err)
	}
	return nil
}

// ErrRecordMoved means the record changed after the walk read it, so the
// run's record_changed wait was not set. NextStep re-walks against the new
// version a bounded number of times within the attempt (TICK-784), and only
// then fails it, retryably.
var ErrRecordMoved = errors.New("workerguard: record changed since the walk read it")

// recordVersionSQL locks the record against a concurrent write (a write holds
// FOR UPDATE until commit) and reads its version. Exactly one of the wait's
// UPDATE and that write's EventSink lookup sees the other: this FOR SHARE
// waits for the write to commit, and the wait it then sets is read by any
// later write's waitingSQL.
const recordVersionSQL = `SELECT version FROM records WHERE tenant_id = $1 AND id = $2 FOR SHARE`

// WaitTracker is interp.WaitTracker over workflow_ref.record_changed_signal_id
// (D-3-29). The row is the calling run's, found from the activity's workflow
// id as CloseWorkflowRef finds it; the tenant is the activity's verified one.
type WaitTracker struct {
	Pool *pgxpool.Pool
}

// SetRecordChangedWait records signal (nil clears it) on the calling run's
// workflow_ref row. tenantID must be the activity's verified tenant. A
// non-nil signal is set only if the record is still at version, the one the
// walk read, checked in the same transaction under FOR SHARE; if it moved the
// result is ErrRecordMoved (retryable). A clear needs no check. The signal id
// is stored as an opaque id. A run with no open row of its own fails
// non-retryably with ErrTypeWorkflowRef.
func (w WaitTracker) SetRecordChangedWait(ctx context.Context, tenantID, recordID uuid.UUID, signal *uuid.UUID, version int64) error {
	return w.setWait(ctx, activity.GetInfo(ctx).WorkflowExecution.ID, tenantID, recordID, signal, version)
}

func (w WaitTracker) setWait(ctx context.Context, workflowID string, tenantID, recordID uuid.UUID, signal *uuid.UUID, version int64) error {
	tenant, ok := TenantFromContext(ctx)
	if !ok || tenant != tenantID {
		return temporal.NewNonRetryableApplicationError("workflow_ref: no verified tenant", ErrTypeTenantGuard, nil)
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind {
		return temporal.NewNonRetryableApplicationError("workflow_ref: not an interpreter run", ErrTypeWorkflowRef, nil)
	}
	var n int64
	err = InTenantTx(ctx, w.Pool, func(tx pgx.Tx) error {
		if signal != nil {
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
		}
		tag, err := tx.Exec(ctx, setWaitSQL, tenant, ref, signal, kind)
		n = tag.RowsAffected()
		return err
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return temporal.NewNonRetryableApplicationError("workflow_ref: no open row for this workflow", ErrTypeWorkflowRef, nil)
	}
	return nil
}

// RunRef is the outbox id of the calling interpreter run's workflow_ref,
// taken from the activity's workflow id as ResolveCause and WaitTracker take
// it, never from an argument. ErrForeignCause if the workflow is not a
// relay-started interpreter run of the activity's verified tenant. It must run
// inside an activity.
func RunRef(ctx context.Context) (uuid.UUID, error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return uuid.Nil, tenancy.ErrNoTenant
	}
	id := activity.GetInfo(ctx).WorkflowExecution.ID
	kind, ref, err := startRef(id)
	if err != nil || kind != outbox.InterpreterKind {
		return uuid.Nil, ErrForeignCause
	}
	if wfTenant, err := TenantOf(id); err != nil || wfTenant != tenant {
		return uuid.Nil, ErrForeignCause
	}
	return ref, nil
}

// newestCauseSQL reads the outbox id of the run's newest workflow_cause row,
// in the order causeSQL's newer test uses (created_at, then outbox_id). The
// tenant predicate is explicit as well as RLS's (TICK-480).
const newestCauseSQL = `SELECT outbox_id FROM workflow_cause
WHERE tenant_id = $1 AND ref_outbox_id = $2
ORDER BY created_at DESC, outbox_id DESC
LIMIT 1`

// CauseTracker is interp.CauseSource over workflow_cause (TICK-784). The run
// is the calling one, found from the activity's workflow id as ResolveCause
// finds it; the tenant is the activity's verified one.
type CauseTracker struct {
	Pool *pgxpool.Pool
}

// NewestCause returns the outbox id of the calling run's newest
// workflow_cause row, read under RLS. It is a reference only: the writer
// resolves it again with ResolveCause, which applies every check. tenantID
// must be the activity's verified tenant. A run with no row of its own is
// ErrCauseNotFound; a workflow that is not this tenant's interpreter run is
// ErrForeignCause. It must run inside an activity.
func (c CauseTracker) NewestCause(ctx context.Context, tenantID uuid.UUID) (uuid.UUID, error) {
	return c.newestCause(ctx, activity.GetInfo(ctx).WorkflowExecution.ID, tenantID)
}

func (c CauseTracker) newestCause(ctx context.Context, workflowID string, tenantID uuid.UUID) (uuid.UUID, error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok {
		return uuid.Nil, tenancy.ErrNoTenant
	}
	if tenant != tenantID {
		return uuid.Nil, ErrForeignCause
	}
	kind, ref, err := startRef(workflowID)
	if err != nil || kind != outbox.InterpreterKind {
		return uuid.Nil, ErrForeignCause
	}
	if wfTenant, err := TenantOf(workflowID); err != nil || wfTenant != tenant {
		return uuid.Nil, ErrForeignCause
	}
	var newest uuid.UUID
	err = InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, newestCauseSQL, tenant, ref).Scan(&newest)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrCauseNotFound
	case err != nil:
		return uuid.Nil, fmt.Errorf("workerguard: read newest workflow cause: %w", err)
	}
	return newest, nil
}
