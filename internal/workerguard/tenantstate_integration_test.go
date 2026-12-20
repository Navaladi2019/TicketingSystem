//go:build integration

package workerguard

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// onboardPool is a nava_onboard pool on the database conn is on.
func onboardPool(t *testing.T, conn *pgx.Conn) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig = roleConfig(t, "nava_onboard", conn.Config().Database)
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// TenantStates reads the verified tenant's own state as nava_worker, and the
// worker in tenant A's transaction cannot read B's: not through the port,
// and not by SQL that names B or no tenant at all (RLS).
func TestTenantStatesStayInTheTenant(t *testing.T) {
	conn, pool := migrated(t)
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		execTenant(t, conn, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id)
	}
	onboard := onboardPool(t, conn)
	if err := platformtest.SetTenantState(context.Background(), onboard, tenantB, "suspended"); err != nil {
		t.Fatal(err)
	}
	states := TenantStates{Pool: pool}
	inA := ContextWithTenant(context.Background(), tenantA)
	inB := ContextWithTenant(context.Background(), tenantB)
	if st, err := states.State(inA, tenantA); err != nil || st != "active" {
		t.Errorf("A from A = %q, %v; want active", st, err)
	}
	if st, err := states.State(inB, tenantB); err != nil || st != "suspended" {
		t.Errorf("B from B = %q, %v; want suspended", st, err)
	}

	if st, err := states.State(inA, tenantB); !errors.Is(err, tenancy.ErrNoTenant) || st != "" {
		t.Errorf("B from A through the port = %q, %v; want refused", st, err)
	}
	if err := InTenantTx(inA, pool, func(tx pgx.Tx) error {
		var st string
		if err := tx.QueryRow(inA, tenantStateSQL, tenantB).Scan(&st); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("B's state from A's transaction = %q, %v; want no row", st, err)
		}
		var n int
		if err := tx.QueryRow(inA, "SELECT count(*) FROM tenants WHERE state = 'suspended'").Scan(&n); err != nil || n != 0 {
			t.Errorf("suspended tenants seen from A = %d, %v; want 0", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// A tenant with no row is a failed read, never a state.
	none := uuid.New()
	if st, err := states.State(ContextWithTenant(context.Background(), none), none); !errors.Is(err, pgx.ErrNoRows) || st != "" {
		t.Errorf("no tenant row = %q, %v; want an error", st, err)
	}
}
