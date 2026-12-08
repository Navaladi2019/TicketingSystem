//go:build integration

package tenancy_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// TICK-1099: AcquireContext bounds the wait for a pool connection only. Ended
// while the pool is full, InTenantTx returns at once with its error and fn
// never runs. Once a connection is acquired, ending it changes nothing: the
// transaction runs and commits under ctx, and the connection goes back to the
// pool usable.
func TestAcquireContext(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(env(t, "NAVA_TEST_PG_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tenant := uuid.New()

	t.Run("a full pool gives up when actx ends", func(t *testing.T) {
		held, err := pool.Acquire(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer held.Release()
		actx, giveUp := context.WithCancel(t.Context())
		time.AfterFunc(50*time.Millisecond, giveUp)
		start := time.Now()
		ran := false
		err = tenancy.InTenantTx(t.Context(), pool, tenant, func(pgx.Tx) error { ran = true; return nil }, tenancy.AcquireContext(actx))
		if !errors.Is(err, context.Canceled) || ran {
			t.Errorf("err %v, fn ran %v; want context.Canceled and no fn", err, ran)
		}
		if took := time.Since(start); took > time.Second {
			t.Errorf("gave up after %v, want about 50 ms", took)
		}
	})

	t.Run("ending actx after the acquire leaves the transaction alone", func(t *testing.T) {
		actx, giveUp := context.WithCancel(t.Context())
		var got string
		err := tenancy.InTenantTx(t.Context(), pool, tenant, func(tx pgx.Tx) error {
			giveUp()
			return tx.QueryRow(t.Context(), `SELECT current_setting('app.tenant_id') FROM pg_sleep(0.05)`).Scan(&got)
		}, tenancy.AcquireContext(actx))
		if err != nil || got != tenant.String() {
			t.Fatalf("err %v, tenant %q; want the transaction to run for %s", err, got, tenant)
		}
		if n := pool.Stat().TotalConns(); n != 1 {
			t.Errorf("pool has %d connections, want its one connection kept", n)
		}
	})
}
