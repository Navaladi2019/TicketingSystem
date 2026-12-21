//go:build integration

package tenancy_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// TICK-1577 (ADR-019 annex 2, "The sweep's query"): ReadOnlySnapshot opens a
// REPEATABLE READ, READ ONLY transaction with the tenant set, so every
// statement in it reads one snapshot and none writes; the connection's next
// transaction, without the option, is back at READ COMMITTED, read-write.
func TestReadOnlySnapshot(t *testing.T) {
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
	tenantA := uuid.New()
	settings := func(tx pgx.Tx) (iso, ro, tenant string) {
		if err := tx.QueryRow(t.Context(), `SELECT current_setting('transaction_isolation'),
			current_setting('transaction_read_only'), current_setting('app.tenant_id')`).Scan(&iso, &ro, &tenant); err != nil {
			t.Fatal(err)
		}
		return iso, ro, tenant
	}
	if err := tenancy.InTenantTx(t.Context(), pool, tenantA, func(tx pgx.Tx) error {
		if iso, ro, tenant := settings(tx); iso != "repeatable read" || ro != "on" || tenant != tenantA.String() {
			t.Errorf("with the option: %q, read only %q, tenant %q; want repeatable read, on, %s", iso, ro, tenant, tenantA)
		}
		return nil
	}, tenancy.ReadOnlySnapshot()); err != nil {
		t.Fatal(err)
	}
	err = tenancy.InTenantTx(t.Context(), pool, tenantA, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "CREATE TEMP TABLE snapshot_probe (x int)")
		return err
	}, tenancy.ReadOnlySnapshot())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" {
		t.Errorf("a write in the snapshot: %v, want 25006 read_only_sql_transaction", err)
	}
	if err := tenancy.InTenantTx(t.Context(), pool, tenantA, func(tx pgx.Tx) error {
		if iso, ro, _ := settings(tx); iso != "read committed" || ro != "off" {
			t.Errorf("next transaction on the connection: %q, read only %q; want read committed, off", iso, ro)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
