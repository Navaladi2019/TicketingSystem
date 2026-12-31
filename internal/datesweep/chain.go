package datesweep

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// The chain of runs (ADR-019 D11, annex 2): one per tenant. date_sweep_head
// names the only valid next run (next_outbox_id) and when it is due
// (next_at). Book, EnsureChain and Restart each lock the head FOR UPDATE
// first, and every booking does four things in that transaction: raise
// version, enqueue the run at the new version (outbox.EnqueueDateSweep), set
// next_outbox_id, set next_at.

var (
	// ErrAlive means Restart found a live chain: DeadPredicate does not hold.
	// Nothing is written.
	ErrAlive = errors.New("datesweep: the chain is alive")
	// ErrNoChain means Restart found no head, or a chain that has ended.
	// Nothing is written.
	ErrNoChain = errors.New("datesweep: no chain to restart")
	// ErrHeadNotFound means Book found no date_sweep_head for its tenant.
	// Nothing is written.
	ErrHeadNotFound = errors.New("datesweep: date sweep head not found")
	// ErrTenantMismatch means the tenant given is not the transaction's.
	// Nothing is written.
	ErrTenantMismatch = errors.New("datesweep: tenant is not the transaction's")
)

// DefaultInterval is the time between two runs of a chain (annex 2: hourly).
const DefaultInterval = time.Hour

// The bounds NAVA_DATE_SWEEP_INTERVAL may take.
const (
	MinInterval = time.Minute
	MaxInterval = time.Hour
)

// BookOption tunes Book.
type BookOption func(*bookOptions)

type bookOptions struct{ interval time.Duration }

// Every books the next run d after now instead of DefaultInterval; the
// worker passes NAVA_DATE_SWEEP_INTERVAL.
func Every(d time.Duration) BookOption { return func(o *bookOptions) { o.interval = d } }

const (
	// The head lock. The predicate names the tenant as RLS does, so a role
	// that bypasses RLS still locks only this tenant's head.
	lockHeadSQL = `SELECT next_outbox_id FROM date_sweep_head WHERE tenant_id = $1 FOR UPDATE`
	// Restart's lock also evaluates the dead-chain test, the one text the
	// chain-dead alert's policy uses too.
	lockHeadDeadSQL = `SELECT next_outbox_id, coalesce(` + DeadPredicate + `, false) FROM date_sweep_head
WHERE tenant_id = $1 FOR UPDATE`
	// EnsureChain creates the head if missing. A concurrent insert waits on
	// the key and then does nothing.
	insertHeadSQL = `INSERT INTO date_sweep_head (tenant_id) VALUES ($1) ON CONFLICT (tenant_id) DO NOTHING`
	raiseSQL      = `UPDATE date_sweep_head SET version = version + 1 WHERE tenant_id = $1 RETURNING version`
	// next_at uses the transaction's now() and the same delay as the row's
	// available_at, so the two are equal.
	repointSQL = `UPDATE date_sweep_head SET next_outbox_id = $2, next_at = now() + make_interval(secs => $3)
WHERE tenant_id = $1`
	endSQL = `UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`
	// Does a current definition that is switched on have a date.due trigger?
	// One that is off (ADR-024 D5) does not keep the chain going. Served by
	// workflow_definition_versions_trigger's tenant prefix and a primary-key
	// probe of workflow_definitions.
	anyTriggerSQL = `SELECT EXISTS (SELECT 1 FROM workflow_definition_versions v
JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
WHERE v.tenant_id = $1 AND v.trigger_on = '` + def.OnDateDue + `' AND d.enabled)`
)

// Book is run self's first activity (annex 2, "Booking"). self is the
// running workflow's outbox id; the tenant comes from the worker guard's
// context, never an argument. Under the head lock:
//
//   - next_outbox_id is not self (a retry after commit, an old run, a
//     duplicate start): nothing;
//   - no definition that is on has a date.due trigger: the chain ends, both
//     next_* set to NULL, nothing booked;
//   - otherwise the next run is booked at now + the interval.
//
// No head is ErrHeadNotFound.
func Book(ctx context.Context, pool *pgxpool.Pool, self uuid.UUID, opts ...BookOption) error {
	o := bookOptions{interval: DefaultInterval}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	if o.interval <= 0 {
		return fmt.Errorf("datesweep: interval %v is not positive", o.interval)
	}
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return tenancy.ErrNoTenant
	}
	return workerguard.InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		var next *uuid.UUID
		switch err := tx.QueryRow(ctx, lockHeadSQL, tenant).Scan(&next); {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrHeadNotFound
		case err != nil:
			return fmt.Errorf("datesweep: lock head: %w", err)
		}
		if next == nil || *next != self {
			return nil
		}
		var found bool
		if err := tx.QueryRow(ctx, anyTriggerSQL, tenant).Scan(&found); err != nil {
			return fmt.Errorf("datesweep: find date triggers: %w", err)
		}
		if !found {
			if _, err := tx.Exec(ctx, endSQL, tenant); err != nil {
				return fmt.Errorf("datesweep: end chain: %w", err)
			}
			return nil
		}
		_, err := book(ctx, tx, tenant, o.interval)
		return err
	})
}

// EnsureChain is the publish side (annex 2, "Start"), in the publish's
// transaction: it creates the tenant's head if missing, locks it, and books
// a run for now only if next_outbox_id is NULL. A live chain is left alone.
// tenant must be the transaction's (ErrTenantMismatch otherwise). P19-07
// calls it.
func EnsureChain(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	if err := sameTenant(ctx, tx, tenant); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, insertHeadSQL, tenant); err != nil {
		return fmt.Errorf("datesweep: create head: %w", err)
	}
	var next *uuid.UUID
	if err := tx.QueryRow(ctx, lockHeadSQL, tenant).Scan(&next); err != nil {
		return fmt.Errorf("datesweep: lock head: %w", err)
	}
	if next != nil {
		return nil
	}
	_, err := book(ctx, tx, tenant, 0)
	return err
}

// Restart books a new run of a dead chain for now and returns its outbox id
// (annex 2, "Restart"), in the restart route's transaction. Under the head
// lock: no head, or an ended chain, is ErrNoChain; a chain DeadPredicate
// does not hold for is ErrAlive; neither writes anything. The old run, if it
// ever starts, finds the head moved on and books nothing. tenant must be the
// transaction's (ErrTenantMismatch otherwise). P19-05 calls it.
func Restart(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (uuid.UUID, error) {
	if err := sameTenant(ctx, tx, tenant); err != nil {
		return uuid.Nil, err
	}
	var (
		next *uuid.UUID
		dead bool
	)
	switch err := tx.QueryRow(ctx, lockHeadDeadSQL, tenant).Scan(&next, &dead); {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrNoChain
	case err != nil:
		return uuid.Nil, fmt.Errorf("datesweep: lock head: %w", err)
	}
	if next == nil {
		return uuid.Nil, ErrNoChain
	}
	if !dead {
		return uuid.Nil, ErrAlive
	}
	return book(ctx, tx, tenant, 0)
}

// book does the four things of a booking under the head lock tx holds:
// raise version, enqueue at it with delay, and point next_outbox_id and
// next_at at the new row.
func book(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, delay time.Duration) (uuid.UUID, error) {
	var version int64
	if err := tx.QueryRow(ctx, raiseSQL, tenant).Scan(&version); err != nil {
		return uuid.Nil, fmt.Errorf("datesweep: raise head version: %w", err)
	}
	id, err := outbox.EnqueueDateSweep(ctx, tx, version, outbox.DateSweepDelay(delay))
	if err != nil {
		return uuid.Nil, fmt.Errorf("datesweep: %w", err)
	}
	if _, err := tx.Exec(ctx, repointSQL, tenant, id, delay.Seconds()); err != nil {
		return uuid.Nil, fmt.Errorf("datesweep: repoint head: %w", err)
	}
	return id, nil
}

// sameTenant refuses a tenant that is not tx's: the caller's argument is
// checked, never trusted.
func sameTenant(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	got, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("datesweep: %w", err)
	}
	if tenant == uuid.Nil || got != tenant {
		return ErrTenantMismatch
	}
	return nil
}
