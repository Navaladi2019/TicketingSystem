//go:build integration

package dbtest

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
)

// TICK-818 item 6 (TICK-1261, PR #1081): clientgate.PGStore.Lookup scopes by
// its own AND c.tenant_id = $2 predicate, not only by RLS. The store runs on
// a superuser pool, which bypasses RLS even under FORCE ROW LEVEL SECURITY,
// so the predicate is the only thing between tenant A and tenant B's row.
// The test fails if the predicate is removed or stops naming the tenant.
func TestTick818GateLookupPredicateWithRLSBypassed(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEmbedding(t, super, tenantA, tenantB)
	// only-b is enabled in tenant B only; B's row of shared differs from A's.
	exec(t, super, enableClient, tenantB, "only-b", "0.25", tenantB)
	exec(t, super, `UPDATE embedding_client SET state = 'disabled', allowed_origins = '{https://b.example.test}'
		WHERE tenant_id = $1 AND client_id = 'shared'`, tenantB)

	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig = superConfig(t).Copy()
	cfg.ConnConfig.Database = "nava"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	store := clientgate.PGStore{Pool: pool}
	ctx := context.Background()
	a, b := uuid.MustParse(tenantA), uuid.MustParse(tenantB)

	// The pool really bypasses RLS: inside a tenant A transaction it still
	// sees every tenant's rows. Without this the test could pass on RLS.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM embedding_client`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("the superuser pool sees %d embedding_client rows, %v; want all 3 (RLS bypassed)", n, err)
	}

	// Control: B's own lookup finds B's row on the same pool.
	if row, found, err := store.Lookup(ctx, b, "only-b"); err != nil || !found || row.State != "enabled" {
		t.Fatalf("control: B's lookup of only-b = %+v, %v, %v; want B's enabled row", row, found, err)
	}

	// The attack: tenant A looks up a client only tenant B enabled.
	if row, found, err := store.Lookup(ctx, a, "only-b"); err != nil || found {
		t.Errorf("tenant A's lookup of tenant B's only-b = %+v, found %v, %v; want not found", row, found, err)
	}
	// A client both enabled: A gets its own row, never B's, whichever the
	// planner would return first.
	for range 5 {
		row, found, err := store.Lookup(ctx, a, "shared")
		if err != nil || !found || row.State != "enabled" || len(row.AllowedOrigins) != 1 || row.AllowedOrigins[0] != "https://host.example.test" {
			t.Fatalf("tenant A's lookup of shared = %+v, %v, %v; want A's enabled row, never B's disabled one", row, found, err)
		}
	}
	// A tenant with no rows finds nothing.
	if _, found, err := store.Lookup(ctx, uuid.New(), "shared"); err != nil || found {
		t.Errorf("an unknown tenant's lookup of shared: found %v, %v; want not found", found, err)
	}
}
