package schemabackfill

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/activity"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The pool-wide job cap (ADR-009 D7, TICK-1208): at most Slots tenants have
// a job filling or running at once across every worker replica. A slot is a
// PostgreSQL session advisory lock, pg_try_advisory_lock(SlotLockClass, k)
// for k in 0..Slots-1, held on a connection of its own by the job's Slot
// activity for as long as the job is admitted.
//
//   - The key is the class and a slot number, nothing else: no tenant, job,
//     type or version, so a job that finds every slot taken learns only that
//     (PLAN-010 D-10-4 erratum: no cross-tenant query or tenant data).
//   - The lock dies with its connection, so a crashed worker frees its slot
//     when PostgreSQL drops the session; the activity's heartbeat timeout
//     then retries it on another replica.
//   - The two-int4 key form never collides with the one-bigint
//     hashtextextended keys the rest of the platform takes.
//   - Advisory locks are per database: every replica must point at the same
//     platform database and set the same Slots
//     (NAVA_SCHEMA_BACKFILL_CONCURRENCY).
//   - The slot connection must be session-pooled (SlotConn): a session lock
//     belongs to the server connection. Through PgBouncer's transaction
//     pool (the nava entry) the lock would stay on a server connection that
//     goes back to the pool, so Close would not free it, and another job
//     landing on that connection would take the same slot again. The
//     nava_slots entry is pool_mode=session: a client keeps one server
//     connection, and PgBouncer's server_reset_query (DISCARD ALL, which
//     unlocks every advisory lock) runs when the client goes, so Close and a
//     dead worker free the slot (TICK-1208 review).
const (
	// SlotLockClass is the advisory lock class of every slot: "NSBF", for
	// nava schema backfill. The one place the key is defined.
	SlotLockClass int32 = 0x4E534246
	// DefaultSlots is the starting cap (D7: 4 per worker pool).
	DefaultSlots = 4
	// DefaultSlotBeat is how often a held slot checks its connection and its
	// job, and heartbeats. The SDK sends a heartbeat at most every 0.8 of
	// the Slot's heartbeat timeout (10 s), which is when a cancel reaches it.
	DefaultSlotBeat = 3 * time.Second
)

const (
	trySlotSQL = `SELECT pg_try_advisory_lock($1::int4, $2::int4)`
	pingSQL    = `SELECT 1`
	// stateSQL reads the job's state (the Admitted check).
	stateSQL = `SELECT state FROM schema_backfills
WHERE tenant_id = $1 AND entity_definition_id = $2 AND target_version = $3`
)

// SlotResult is Slot's result. Ended is set when the job is over
// (superseded, or already ended) and the workflow completes. Neither: no
// slot was free or another job of the tenant is active, so the job stays
// pending and the workflow waits on its admit timer. A Slot that admitted
// the job does not return until the workflow cancels it.
type SlotResult struct {
	Ended *uuid.UUID `json:"ended,omitempty"`
}

// AdmittedResult is Admitted's result: Admitted is set when the job is
// filling or running, which only its own Slot activity makes it.
type AdmittedResult struct {
	Admitted *uuid.UUID `json:"admitted,omitempty"`
}

// errSlotLost is the retryable error of a job that is already filling or
// running but whose Slot found no free slot: its last holder's connection
// died and another job took the slot. Temporal retries the Slot, backing off
// to a minute, until one frees; the job's pages go on meanwhile, so the cap
// can be exceeded by one for that window.
// errNoSlotConn is the error of a Slot with no SlotConn. cmd/nava-worker
// refuses to start without one, so only a misbuilt Activities reaches it;
// there is no fallback to the pool's (transaction-pooled) path.
var errNoSlotConn = errors.New("schema backfill: no slot connection configured")

var errSlotLost = errors.New("schema backfill: admitted job has lost its slot; retrying")

// Slot takes a slot, admits the job and holds the slot until the workflow
// cancels it (D7, TICK-1208):
//
//  1. a connection of its own on SlotConn, a session-pooled path, never the
//     pool's: the session lock must stay with this client; it is closed on
//     every return, which frees the slot;
//  2. the first free slot of 0..Slots-1; none free: the job stays pending
//     (an empty result), or, if it is already filling or running (a retried
//     holder), errSlotLost;
//  3. the admission (Admit); a busy tenant or an ended job gives the slot
//     back at once;
//  4. while admitted, every SlotBeat a ping, a read of the job's state and
//     a heartbeat, until the job is no longer filling or running (it ended
//     or was superseded), the context is cancelled (the workflow released
//     the slot, or the run closed or was cancelled), or the connection
//     fails (retried).
func (a *Activities) Slot(ctx context.Context) (SlotResult, error) {
	j, err := jobOf(ctx)
	if err != nil {
		return SlotResult{}, err
	}
	def := j.Definition
	if a.SlotConn == nil {
		return SlotResult{}, a.fail(ctx, "slot", errNoSlotConn)
	}
	conn, err := pgx.ConnectConfig(ctx, a.SlotConn.Copy())
	if err != nil {
		return SlotResult{}, a.fail(ctx, "slot", fmt.Errorf("connect: %w", err))
	}
	defer func() {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(cctx)
	}()
	slot, ok, err := a.trySlot(ctx, conn)
	if err != nil {
		return SlotResult{}, a.fail(ctx, "slot", err)
	}
	if !ok {
		state, err := a.jobState(ctx, j)
		switch {
		case err != nil:
			return SlotResult{}, err
		case terminal(state):
			return SlotResult{Ended: &def}, nil
		case state == stateFilling || state == stateRunning:
			a.logger().WarnContext(ctx, "schema backfill job is running without a slot; waiting for one", a.attrs(ctx, j)...)
			return SlotResult{}, errSlotLost
		}
		a.Metrics.admitWait(ctx, waitSlot)
		return SlotResult{}, nil
	}
	res, err := a.Admit(ctx)
	if err != nil {
		return SlotResult{}, err
	}
	if res.Ended != nil {
		return SlotResult{Ended: &def}, nil
	}
	if res.Admitted == nil {
		a.Metrics.admitWait(ctx, waitTenant)
		return SlotResult{}, nil
	}
	a.logger().InfoContext(ctx, "schema backfill slot held", a.attrs(ctx, j, slog.Int("slot", slot))...)
	err = a.hold(ctx, conn, j)
	a.logger().InfoContext(ctx, "schema backfill slot released", a.attrs(ctx, j, slog.Int("slot", slot))...)
	return SlotResult{}, err
}

// trySlot takes the first free slot on conn, never waiting.
func (a *Activities) trySlot(ctx context.Context, conn *pgx.Conn) (int, bool, error) {
	for k := range a.slots() {
		var got bool
		if err := conn.QueryRow(ctx, trySlotSQL, SlotLockClass, k).Scan(&got); err != nil {
			return 0, false, fmt.Errorf("try slot: %w", err)
		}
		if got {
			return k, true, nil
		}
	}
	return 0, false, nil
}

// hold keeps the slot until the job is no longer active, ctx is done (the
// workflow's cancel, or the run closed: the SDK cancels the context when a
// heartbeat finds it gone), or the slot's connection fails.
func (a *Activities) hold(ctx context.Context, conn *pgx.Conn, j Job) error {
	activity.RecordHeartbeat(ctx)
	t := time.NewTicker(a.slotBeat())
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if _, err := conn.Exec(ctx, pingSQL); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("schema backfill slot connection: %w", err)
			}
			state, err := a.jobState(ctx, j)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return err
			}
			if state != stateFilling && state != stateRunning {
				return nil
			}
			activity.RecordHeartbeat(ctx)
		}
	}
}

// Admitted reports whether the job is filling or running: the workflow's
// check that its Slot admitted it. No row under RLS is ErrTypeNoJob.
func (a *Activities) Admitted(ctx context.Context) (AdmittedResult, error) {
	j, err := jobOf(ctx)
	if err != nil {
		return AdmittedResult{}, err
	}
	state, err := a.jobState(ctx, j)
	if err != nil {
		return AdmittedResult{}, err
	}
	if state == stateFilling || state == stateRunning {
		def := j.Definition
		return AdmittedResult{Admitted: &def}, nil
	}
	return AdmittedResult{}, nil
}

// jobState reads the job's state in an InTenantTx of its tenant.
func (a *Activities) jobState(ctx context.Context, j Job) (string, error) {
	var state string
	err := tenancy.InTenantTx(ctx, a.Pool, j.Tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, stateSQL, j.Tenant, j.Definition, j.Version).Scan(&state)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", noJob("no schema_backfills row for the workflow id")
	}
	if err != nil {
		return "", a.fail(ctx, "state", err)
	}
	return state, nil
}

func (a *Activities) slots() int {
	if a.Slots > 0 {
		return a.Slots
	}
	return DefaultSlots
}

func (a *Activities) slotBeat() time.Duration {
	if a.SlotBeat > 0 {
		return a.SlotBeat
	}
	return DefaultSlotBeat
}
