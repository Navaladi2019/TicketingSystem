package outbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// DateSweepKind is the workflow type of the date sweep (ADR-019 D11, annex
// 2). Its starts are not tied to a record and go through EnqueueDateSweep
// only: one chain per tenant, fenced by date_sweep_head.
const DateSweepKind = "date.sweep"

// ErrDateSweepHeadNotFound means the transaction's tenant has no
// date_sweep_head row, or the transaction has no tenant. EnqueueDateSweep
// writes nothing.
var ErrDateSweepHeadNotFound = errors.New("outbox: date sweep head not found")

// dateSweepDedupePrefix starts every date-sweep row's dedupe key, and no
// other row's: validate refuses it for every other producer.
const dateSweepDedupePrefix = DateSweepKind + ":"

// DateSweepDedupeKey is the dedupe_key of the date-sweep start row enqueued
// at headVersion, date_sweep_head.version: date.sweep:<version>.
func DateSweepDedupeKey(headVersion int64) string {
	return fmt.Sprintf("%s%d", dateSweepDedupePrefix, headVersion)
}

// DateSweepOption tunes one EnqueueDateSweep call.
type DateSweepOption func(*dateSweepOptions)

type dateSweepOptions struct{ delay time.Duration }

// DateSweepDelay makes the row available d after the transaction's start on
// the database clock: available_at = now() + d. A negative d makes
// EnqueueDateSweep return ErrInvalidEntry. Without it the row is available at
// once, as a publish and a restart book it.
func DateSweepDelay(d time.Duration) DateSweepOption {
	return func(o *dateSweepOptions) { o.delay = d }
}

const (
	// The head lock. The predicate names the transaction's tenant as RLS
	// does, so a role that bypasses RLS still locks only its own head. The
	// caller already holds it, which makes this a no-op, never a second lock.
	lockDateSweepHeadSQL = `SELECT tenant_id, version FROM date_sweep_head WHERE tenant_id = $1 FOR UPDATE`
	// causation_id is the row's own id at depth 0: a sweep run is a root and
	// carries no cascade forward (I9). available_at is on the database clock.
	insertDateSweepSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context, available_at)
VALUES ($1, $2, '` + DateSweepKind + `', 1, $3, $4, $5, $1, 0, '{}', $6, now() + make_interval(secs => $7))
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING
RETURNING id`
	dateSweepDedupeSQL = `SELECT id FROM outbox WHERE tenant_id = $1 AND dedupe_key = $2`
)

// EnqueueDateSweep writes the start row of one date-sweep run in tx and
// returns its id (ADR-019 D11, annex 2, "Outbox row"). It follows
// EnqueueSeal:
//
//   - tenant_id is the tenant of tx (tenancy.TenantOf), never an argument;
//   - kind = DateSweepKind, kind_version 1, payload {} (references only);
//   - target_key = date.sweep:<own id>, so the relay starts it as
//     t:<tenant>:date.sweep:<id> with REJECT_DUPLICATE;
//   - target_seq = headVersion, the tenant's date_sweep_head.version;
//   - dedupe_key = DateSweepDedupeKey(headVersion);
//   - causation is the row's own id at depth 0;
//   - available_at = now() + the DateSweepDelay duration, or now();
//   - no workflow_ref row: a sweep run is never signalled.
//
// The caller holds the tenant's date_sweep_head row FOR UPDATE in tx, has
// raised its version and passes the new value. EnqueueDateSweep locks the
// head itself before it writes, so a row is never written without the lock
// held in tx; a headVersion the head does not have under that lock is
// ErrVersionMismatch, and nothing is written. A tenant with no head, or tx
// with no tenant, is ErrDateSweepHeadNotFound.
//
// If the tenant already has a row with this dedupe key, it returns that
// row's id and writes nothing. Only a date-sweep row can hold it: every other
// producer refuses a dedupe key with the DateSweepKind prefix.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueDateSweep(ctx context.Context, tx pgx.Tx, headVersion int64, opts ...DateSweepOption) (uuid.UUID, error) {
	var o dateSweepOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.delay < 0 {
		return uuid.Nil, fmt.Errorf("%w: negative date sweep delay", ErrInvalidEntry)
	}
	if headVersion < 1 {
		return uuid.Nil, fmt.Errorf("%w: head version %d is below 1", ErrInvalidEntry, headVersion)
	}
	txTenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return uuid.Nil, ErrDateSweepHeadNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: %w", err)
	}
	var (
		tenant uuid.UUID
		got    int64
	)
	switch err := tx.QueryRow(ctx, lockDateSweepHeadSQL, txTenant).Scan(&tenant, &got); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrDateSweepHeadNotFound
	case err != nil:
		return uuid.Nil, fmt.Errorf("outbox: lock date sweep head: %w", err)
	}
	if got != headVersion {
		return uuid.Nil, fmt.Errorf("%w: date sweep head has %d, given %d", ErrVersionMismatch, got, headVersion)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("outbox: new id: %w", err)
	}
	dedupe := DateSweepDedupeKey(headVersion)
	var inserted uuid.UUID
	err = tx.QueryRow(ctx, insertDateSweepSQL, id, tenant, dedupe, DateSweepKind+":"+id.String(), headVersion,
		traceparent(ctx), o.delay.Seconds()).Scan(&inserted)
	if err == nil {
		return inserted, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, fmt.Errorf("outbox: insert date sweep row: %w", err)
	}
	var existing uuid.UUID
	if err := tx.QueryRow(ctx, dateSweepDedupeSQL, tenant, dedupe).Scan(&existing); err != nil {
		return uuid.Nil, fmt.Errorf("outbox: dedupe lookup after conflict: %w", err)
	}
	return existing, nil
}

// isDateSweepDedupeKey reports whether key is a date-sweep row's.
func isDateSweepDedupeKey(key string) bool { return strings.HasPrefix(key, dateSweepDedupePrefix) }
