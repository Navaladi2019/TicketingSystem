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

// RunCheckKind is the workflow type of the hourly check for dead workflow runs
// (ADR-024 D7). Its starts are not tied to a record and go through
// EnqueueRunCheck only.
const RunCheckKind = "run.check"

// runCheckDedupePrefix starts every run-check row's dedupe key, and no other
// row's: validate refuses it for every other producer.
const runCheckDedupePrefix = RunCheckKind + ":"

// insertRunCheckSQL books the check that is due $4 seconds from now. $5 is the
// interval in seconds: time is cut into slots of that length, and the dedupe
// key names the slot the check is due in by its start in Unix seconds. So a
// tenant has at most one check per slot, whoever books it, and two chains of
// checks become one at their next booking. causation is the row's own id at
// depth 0, as a date sweep's.
const insertRunCheckSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context, available_at)
SELECT $1::uuid, $2::uuid, '` + RunCheckKind + `', 1,
    '` + runCheckDedupePrefix + `' || (floor(extract(epoch FROM due.at) / $5::bigint) * $5::bigint)::bigint,
    '` + RunCheckKind + `:' || $1::uuid, 0, $1::uuid, 0, '{}', $3, due.at
FROM (SELECT now() + make_interval(secs => $4::bigint) AS at) due
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING`

// EnqueueRunCheck books, in tx, the check of the transaction's tenant that is
// due after delay, unless the tenant has one in that slot of length interval
// already; then it writes nothing. A worker's run books the next one with delay
// = interval; a publish starts a chain with delay 0. Both are whole seconds.
//
//   - tenant_id is the tenant of tx (tenancy.TenantOf), never an argument;
//   - target_key = run.check:<own id>, so the relay starts it as
//     t:<tenant>:run.check:<id> with REJECT_DUPLICATE;
//   - payload {}, no workflow_ref row: a check is never signalled.
//
// tx must come from tenancy.InTenantTx. On any error the caller rolls tx back.
func EnqueueRunCheck(ctx context.Context, tx pgx.Tx, delay, interval time.Duration) error {
	if delay < 0 || interval < time.Second {
		return fmt.Errorf("%w: a run check needs a delay of 0 or more and an interval of 1s or more", ErrInvalidEntry)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if errors.Is(err, tenancy.ErrNoTenant) {
		return fmt.Errorf("%w: no tenant for a run check", ErrInvalidEntry)
	}
	if err != nil {
		return fmt.Errorf("outbox: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("outbox: new id: %w", err)
	}
	if _, err := tx.Exec(ctx, insertRunCheckSQL, id, tenant, traceparent(ctx),
		int64(delay/time.Second), int64(interval/time.Second)); err != nil {
		return fmt.Errorf("outbox: insert run check row: %w", err)
	}
	return nil
}

// isRunCheckDedupeKey reports whether key is a run-check row's.
func isRunCheckDedupeKey(key string) bool { return strings.HasPrefix(key, runCheckDedupePrefix) }
