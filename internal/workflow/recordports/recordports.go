// Package recordports is the worker's interp.RecordReader and
// interp.RecordWriter (P3-43). Both reach the database only through
// workerguard.InTenantTx, for the tenant the activity guard verified, and the
// writer writes through the records pipeline as source=workflow, so an
// update_record step is validated, audited, versioned and fed to the
// EventSink exactly as any other write (D-3-14).
package recordports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// verified returns the activity's verified tenant, and refuses a tenant the
// caller names that differs from it.
func verified(ctx context.Context, tenantID uuid.UUID) error {
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok || tenant != tenantID {
		return fmt.Errorf("%w: tenant is not the activity's verified tenant", interp.ErrForbidden)
	}
	return nil
}

// errNoRecord is a record the transaction's tenant does not have.
var errNoRecord = errors.New("recordports: no such record")

// recordSQL reads a record's entity key, version and payload. Only the
// records pipeline imports internal/records/store (D-3-6), so the worker's
// reads are this one statement; the tenant predicate is explicit as well as
// RLS's (TICK-480).
const recordSQL = `SELECT d.key, r.version, r.data
FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
WHERE r.tenant_id = $1 AND r.id = $2`

// readRecord reads the record in tx: its entity key, version and payload,
// numbers as json.Number as the store decodes them.
func readRecord(ctx context.Context, tx pgx.Tx, tenantID, recordID uuid.UUID) (key string, version int64, data map[string]any, err error) {
	var raw []byte
	switch err := tx.QueryRow(ctx, recordSQL, tenantID, recordID).Scan(&key, &version, &raw); {
	case errors.Is(err, pgx.ErrNoRows):
		return "", 0, nil, errNoRecord
	case err != nil:
		return "", 0, nil, fmt.Errorf("recordports: read record: %w", err)
	}
	data = map[string]any{}
	if len(raw) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&data); err != nil {
			return "", 0, nil, fmt.Errorf("recordports: decode record: %w", err)
		}
		if data == nil {
			data = map[string]any{}
		}
	}
	return key, version, data, nil
}

// Reader is interp.RecordReader over the records table, in
// workerguard.InTenantTx.
type Reader struct {
	Pool *pgxpool.Pool
}

var _ interp.RecordReader = Reader{}

// Read returns the record's effective value and its version (ADR-009 D11):
// the same JSON the API's single read returns before field masks, that is the
// stored payload with the fixed columns mapped in and the current version's
// defaults applied (pipeline.Effective). A record the tenant does not have,
// another tenant's included, is interp.ErrNotFound.
func (r Reader) Read(ctx context.Context, tenantID, recordID uuid.UUID) (map[string]any, int64, error) {
	if err := verified(ctx, tenantID); err != nil {
		return nil, 0, err
	}
	var (
		data    map[string]any
		version int64
	)
	err := workerguard.InTenantTx(ctx, r.Pool, func(tx pgx.Tx) error {
		rec, err := pipeline.Get(ctx, tx, tenantID, recordID)
		if errors.Is(err, pipeline.ErrNotFound) {
			return errNoRecord
		}
		if err != nil {
			return err
		}
		cur, curVersion, err := (entitytypes.Store{}).Current(ctx, tx, rec.EntityKey)
		if err != nil {
			return fmt.Errorf("recordports: read definition: %w", err)
		}
		data, _, err = pipeline.EffectiveUnder(ctx, tx, entitytypes.Store{}, rec.EntityKey, rec, curVersion, cur)
		version = rec.Version
		return err
	})
	switch {
	case errors.Is(err, errNoRecord):
		return nil, 0, fmt.Errorf("%w: record", interp.ErrNotFound)
	case err != nil:
		return nil, 0, err
	}
	return data, version, nil
}

// Writer is interp.RecordWriter over the records pipeline.
type Writer struct {
	Pool *pgxpool.Pool
	// Pipeline's TxRunner must not draw on Pool (it opens a second
	// connection while the write's transaction is open): NewWriter gives it
	// a pool of its own (docs/budgets.md, "Worker pipeline pool").
	Pipeline *pipeline.Pipeline
	// FieldIndex is the uncoerced-value counter NewWriter registered on its
	// meter provider, nil without one. The worker hands this same instance
	// to the field-index backfill (TICK-974), which may not import the
	// pipeline (D-3-6), so the process registers the counter once.
	FieldIndex *pipeline.FieldIndexMetrics
}

// NewUncoercedCounter registers nava_field_index_uncoerced on mp
// (pipeline.NewFieldIndexMetrics) for a worker that builds no Writer, so the
// backfill still counts (TICK-974). A nil mp gives nil, which counts none.
func NewUncoercedCounter(mp metric.MeterProvider) (*pipeline.FieldIndexMetrics, error) {
	if mp == nil {
		return nil, nil //nolint:nilnil // nil counts none, as documented
	}
	return pipeline.NewFieldIndexMetrics(mp)
}

// NewWriter is the worker's Writer: the records pipeline with the real
// EventSink (a workflow write fires triggers and signals like any other,
// D-3-14), whose TxRunner runs on pipePool, a pool of its own, never on pool.
// mp, when not nil, gets the pipeline's count of flagged values a workflow
// write stores that do not coerce (ADR-006 R5).
func NewWriter(pool, pipePool *pgxpool.Pool, mp metric.MeterProvider) (Writer, error) {
	m, err := NewUncoercedCounter(mp)
	if err != nil {
		return Writer{}, err
	}
	runner := pipeline.PoolRunner{Pool: pipePool, FieldIndex: m}
	return Writer{Pool: pool, FieldIndex: m, Pipeline: pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, entitytypes.Store{},
		eventsink.Sink{}, runner, pipeline.SystemClock{})}, nil
}

var _ interp.RecordWriter = Writer{}

// Write applies set to the record as a JSON Merge Patch, once per
// idempotencyKey, as source=workflow. Causation comes only from the
// workflow_cause row cause names (workerguard.ResolveCause); the run's ref
// comes from the workflow id. A cause that is missing, another run's or
// older than the run's newest fails closed as interp.ErrForbidden (a stale
// one as interp.ErrStaleCause, which wraps it, so ApplyStep can retry with
// the run's newest cause); it never falls back to depth 0.
//
// Once the record is locked, and before anything is written, the run's
// workflow_ref row must be open (workerguard.LockOpenRun): a run that was
// stopped meanwhile, or whose row is gone, is interp.ErrRunClosed. A repeat of
// a write that was saved returns success before that check.
//
// At the start step of a retried run the write uses the key of the first run
// that tried the step, not idempotencyKey (ADR-024 D9, borrowKey). A run with no
// workflow_ref row is interp.ErrRunClosed there, also for a repeat.
//
// The way out is not stored: only a step with on_rejected has a choice (Apply).
func (w Writer) Write(ctx context.Context, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) error {
	s, err := newStep(ctx, tenantID, recordID, stepID, cause, idempotencyKey, set)
	if err != nil {
		return err
	}
	return mapError(workerguard.InTenantTx(ctx, w.Pool, func(tx pgx.Tx) error {
		if err := s.borrowKey(ctx, tx); err != nil {
			return err
		}
		// If this step's write already committed (its completion was lost and
		// Temporal retried), the earlier result stands and nothing is written,
		// also when a newer delivery has made the cause stale since.
		replayed, err := pipeline.Replayed(ctx, tx, s.actor, recordID, s.key)
		if err != nil || replayed {
			return err
		}
		_, err = w.save(ctx, tx, s, "")
		return err
	}))
}

// Apply is Write for a step with on_rejected (ADR-024 D14). It answers the way
// out the step took, and stores it with the key in the same transaction: next
// with a saved change, on_rejected with a row that says nothing was written, if
// the record's own rules refused the change (refusedChange). A repeat finds that
// row first and evaluates nothing, so it answers the same whatever became of the
// record or the cause since.
//
// Every other refusal is an error, as from Write. Of two attempts at once the
// unique key lets one in, and the other answers what that one stored.
func (w Writer) Apply(ctx context.Context, tenantID, recordID, stepID, cause uuid.UUID, idempotencyKey string, set map[string]any) (workerguard.Exit, error) {
	s, err := newStep(ctx, tenantID, recordID, stepID, cause, idempotencyKey, set)
	if err != nil {
		return "", err
	}
	exit, err := w.apply(ctx, &s)
	conflict := (*pipeline.ErrIdempotencyConflict)(nil)
	if keyHeld := errors.As(err, &conflict); keyHeld || errors.Is(err, pipeline.ErrVersionConflict) {
		// Another attempt of this step holds the key, or the record moved and
		// one may have finished meanwhile. The transaction may be aborted, so
		// the row is read in a new one.
		stored, found, serr := w.stored(ctx, s)
		switch {
		case serr != nil:
			return "", mapError(serr)
		case found:
			return stored, nil
		case keyHeld:
			// The row was there and is gone. The retry decides again.
			return "", errKeyGone
		}
	}
	if err != nil {
		return "", mapError(err)
	}
	return exit, nil
}

// errKeyGone is retryable: a plain error, which the guard withholds.
var errKeyGone = errors.New("recordports: the write key another attempt held is gone")

// step is one update_record step's write.
type step struct {
	tenant, record, ref, id, cause uuid.UUID
	actor                          identity.Principal
	// key is the run's own key for the step until borrowKey ran.
	key string
	set map[string]any
}

// newStep checks the tenant and takes the run from the activity's workflow id,
// never from an argument.
func newStep(ctx context.Context, tenantID, recordID, stepID, cause uuid.UUID, key string, set map[string]any) (step, error) {
	if err := verified(ctx, tenantID); err != nil {
		return step{}, err
	}
	ref, err := workerguard.RunRef(ctx)
	if err != nil {
		return step{}, fmt.Errorf("%w: %w", interp.ErrForbidden, err)
	}
	return step{tenant: tenantID, record: recordID, ref: ref, id: stepID, cause: cause, key: key, set: set,
		actor: identity.Principal{TenantID: tenantID, Kind: identity.PrincipalKindSystem}}, nil
}

// borrowKey sets s.key to the key of the first run that tried the step, if s is
// the start step of a retried run (ADR-024 D9). It comes before the key lookup,
// in the write's own transaction.
func (s *step) borrowKey(ctx context.Context, tx pgx.Tx) error {
	workflowID, borrowed, err := workerguard.BorrowedKeyWorkflow(ctx, tx, s.id)
	if err != nil {
		return err
	}
	if borrowed {
		s.key = interp.IdempotencyKey(workflowID, s.id)
	}
	return nil
}

// stored is the way out s's key holds, in a transaction of its own.
func (w Writer) stored(ctx context.Context, s step) (exit workerguard.Exit, found bool, err error) {
	err = workerguard.InTenantTx(ctx, w.Pool, func(tx pgx.Tx) error {
		out, ok, err := pipeline.StoredWayOut(ctx, tx, s.actor, s.record, s.key)
		exit, found = workerguard.Exit(out), ok
		return err
	})
	return exit, found, err
}

// apply is one attempt of Apply, in one transaction. It leaves in s.key the key
// it used.
func (w Writer) apply(ctx context.Context, s *step) (exit workerguard.Exit, err error) {
	err = workerguard.InTenantTx(ctx, w.Pool, func(tx pgx.Tx) error {
		if err := s.borrowKey(ctx, tx); err != nil {
			return err
		}
		out, found, err := pipeline.StoredWayOut(ctx, tx, s.actor, s.record, s.key)
		if err != nil {
			return err
		}
		if found {
			exit = workerguard.Exit(out)
			return nil
		}
		// A refusal can come after the record's row was changed, so the change is
		// tried inside a savepoint: rolling back to it leaves nothing of it.
		sp, err := tx.Begin(ctx)
		if err != nil {
			return fmt.Errorf("recordports: savepoint: %w", err)
		}
		version, err := w.save(ctx, sp, *s, workerguard.ExitNext)
		if err == nil {
			exit = workerguard.ExitNext
			if err := sp.Commit(ctx); err != nil {
				return fmt.Errorf("recordports: release savepoint: %w", err)
			}
			return nil
		}
		if !refusedChange(err) {
			return err
		}
		if err := sp.Rollback(ctx); err != nil {
			return fmt.Errorf("recordports: roll back to savepoint: %w", err)
		}
		exit = workerguard.ExitOnRejected
		return pipeline.StoreNoWrite(ctx, tx, pipeline.NoWrite{Actor: s.actor, RecordID: s.record, Version: version, IdempotencyKey: s.key,
			WayOut: string(exit), AfterLock: workerguard.LockOpenRun})
	})
	return exit, err
}

// save writes s through the pipeline in tx, with wayOut stored beside its key.
// It returns the record's version it judged the change against, also with the
// pipeline's refusal.
func (w Writer) save(ctx context.Context, tx pgx.Tx, s step, wayOut workerguard.Exit) (int64, error) {
	causation, err := workerguard.ResolveCause(ctx, tx, s.cause)
	if err != nil {
		return 0, err
	}
	entityKey, version, _, err := readRecord(ctx, tx, s.tenant, s.record)
	if err != nil {
		return 0, err
	}
	_, err = w.Pipeline.Write(ctx, tx, pipeline.Command{
		Op:              pipeline.OpUpdate,
		EntityKey:       entityKey,
		RecordID:        s.record,
		ExpectedVersion: version,
		Data:            s.set,
		Actor:           s.actor,
		Source:          pipeline.SourceWorkflow,
		Causation:       causation,
		IdempotencyKey:  s.key,
		WayOut:          string(wayOut),
		WorkflowRef:     s.ref,
		// The run may have been closed while this write waited for the
		// record. A repeat that was saved before never gets here.
		AfterLock: workerguard.LockOpenRun,
	})
	return version, err
}

// refusedChange reports whether err is the record's own rules refusing the
// change (ADR-024 D14): the refusals on_rejected is for. It names each of them,
// so an error added to the pipeline later fails or retries as it does without
// on_rejected. Two that mapError also calls a validation failure are not among
// them: ErrInvalidCommand is a fault of the step's own, and
// ErrIdempotencyConflict is about the key.
func refusedChange(err error) bool {
	var (
		validation *pipeline.ErrValidation
		immutable  *pipeline.ErrFieldImmutable
		unique     *pipeline.ErrUniqueViolation
		transition *pipeline.ErrIllegalTransition
	)
	return errors.As(err, &validation) || errors.As(err, &immutable) || errors.As(err, &unique) ||
		errors.As(err, &transition) || errors.Is(err, pipeline.ErrAssignmentGroupRemoved)
}

// mapError maps what the resolver and the pipeline refuse to the interp port
// errors. Anything else (a deadlock, a version conflict from a concurrent
// write, a database failure) is returned as is: retryable.
func mapError(err error) error {
	var (
		validation  *pipeline.ErrValidation
		immutable   *pipeline.ErrFieldImmutable
		transition  *pipeline.ErrIllegalTransition
		unique      *pipeline.ErrUniqueViolation
		idempotency *pipeline.ErrIdempotencyConflict
		notWritable *authz.ErrFieldNotWritable
	)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNoRecord), errors.Is(err, pipeline.ErrNotFound), errors.Is(err, authz.ErrNotVisible):
		return fmt.Errorf("%w: record", interp.ErrNotFound)
	case errors.Is(err, pipeline.ErrRetryable), errors.Is(err, pipeline.ErrVersionConflict):
		return err
	case errors.Is(err, workerguard.ErrStaleCause):
		return interp.ErrStaleCause
	case errors.Is(err, workerguard.ErrCauseNotFound), errors.Is(err, workerguard.ErrForeignCause),
		errors.Is(err, authz.ErrForbidden), errors.As(err, &notWritable):
		return fmt.Errorf("%w: refused", interp.ErrForbidden)
	case errors.Is(err, outbox.ErrCascadeTooDeep):
		return fmt.Errorf("%w: refused", interp.ErrLoopLimit)
	case errors.Is(err, workerguard.ErrRunClosed):
		return fmt.Errorf("%w: refused", interp.ErrRunClosed)
	case errors.As(err, &transition):
		return fmt.Errorf("%w: transition", interp.ErrIllegalTransition)
	case errors.As(err, &validation), errors.As(err, &immutable), errors.As(err, &unique), errors.As(err, &idempotency),
		errors.Is(err, pipeline.ErrInvalidCommand), errors.Is(err, pipeline.ErrAssignmentGroupRemoved):
		return fmt.Errorf("%w: invalid", interp.ErrValidation)
	case errors.Is(err, jsondiff.ErrTooLarge): // the same write is as large on every retry
		return fmt.Errorf("%w: change too large", interp.ErrValidation)
	}
	return fmt.Errorf("recordports: write record: %w", err)
}
