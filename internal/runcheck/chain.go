package runcheck

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The chain of checks: one per tenant, each a new workflow started by the relay
// from a new outbox row, as the date sweep's is (ADR-024 D7). Every check books
// the next one first. There is no head row: outbox.EnqueueRunCheck lets a
// tenant have one check per slot of time, so a repeated booking and a second
// chain change nothing.

// DefaultInterval is the time between two checks of a tenant, and how long a
// run must have stood still before a check asks about it.
const DefaultInterval = time.Hour

// The bounds NAVA_RUN_CHECK_INTERVAL may take.
const (
	MinInterval = time.Minute
	MaxInterval = time.Hour
)

// EnsureChain starts the tenant's chain with a check for now, in the
// transaction that publishes a workflow or switches one on: without a
// published workflow there is no run to check. With a chain that is alive, the
// check of this hour exists and nothing is written. A chain that broke starts
// again here.
func EnsureChain(ctx context.Context, tx pgx.Tx) error {
	if err := outbox.EnqueueRunCheck(ctx, tx, 0, DefaultInterval); err != nil {
		return fmt.Errorf("runcheck: start the chain: %w", err)
	}
	return nil
}

// book books the next check of the guard's tenant, interval from now.
func book(ctx context.Context, pool *pgxpool.Pool, interval time.Duration) error {
	return workerguard.InTenantTx(ctx, pool, func(tx pgx.Tx) error {
		return outbox.EnqueueRunCheck(ctx, tx, interval, interval)
	})
}
