//go:build integration

package dbtest

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/embeddingclients"
)

// TICK-1276 (TICK-818 finding 3): embeddingclients.Store scopes Read, Put
// and the UPDATE inside Put by its own AND tenant_id = $n predicate, not only
// by RLS, as clientgate.PGStore.Lookup does (TestTick818GateLookupPredicateWithRLSBypassed).
// The store runs on a superuser connection, which bypasses RLS even under
// FORCE ROW LEVEL SECURITY, so the predicate is the only thing between
// tenant A and tenant B's row. Each step fails if its predicate is removed.
func TestTick1276StorePredicateWithRLSBypassed(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEmbedding(t, super, tenantA, tenantB)
	// only-b is enabled in tenant B only; B's row of shared differs from A's.
	exec(t, super, enableClient, tenantB, "only-b", "0.25", tenantB)
	exec(t, super, `UPDATE embedding_client SET state = 'disabled', allowed_origins = '{https://b.example.test}'
		WHERE tenant_id = $1 AND client_id = 'shared'`, tenantB)
	ctx := context.Background()
	a := uuid.MustParse(tenantA)
	// seedPipeline's principal of a tenant has the tenant's id.
	byA := a
	var store embeddingclients.Store

	// The connection really bypasses RLS: inside a tenant A transaction it
	// still sees every tenant's rows. Without this the test could pass on RLS.
	var n int
	if err := inTenantTx(super, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM embedding_client`).Scan(&n)
	}); err != nil || n != 3 {
		t.Fatalf("the superuser sees %d embedding_client rows in tenant A, %v; want all 3 (RLS bypassed)", n, err)
	}
	bRows := func() string {
		return queryString(t, super, `SELECT string_agg(client_id || '|' || state || '|' || array_to_string(allowed_origins, ',') || '|' ||
			rate_limit_share::text || '|' || version, ' ' ORDER BY client_id) FROM embedding_client WHERE tenant_id = $1`, tenantB)
	}
	before := bRows()

	// Read: tenant A's read of a client only B enabled finds nothing; of a
	// client both enabled, A's own row, never B's.
	if err := inTenantTx(super, tenantA, func(tx pgx.Tx) error {
		_, err := store.Read(ctx, tx, a, "only-b", byA)
		return err
	}); !errors.Is(err, embeddingclients.ErrNotFound) {
		t.Errorf("tenant A reads tenant B's only-b: %v, want ErrNotFound", err)
	}
	var ownShared *embeddingclients.Row
	if err := inTenantTx(super, tenantA, func(tx pgx.Tx) (err error) {
		ownShared, err = store.Read(ctx, tx, a, "shared", byA)
		return err
	}); err != nil || ownShared.State != "enabled" || len(ownShared.AllowedOrigins) != 1 || ownShared.AllowedOrigins[0] != "https://host.example.test" {
		t.Fatalf("tenant A reads shared = %+v, %v; want A's enabled row, never B's disabled one", ownShared, err)
	}

	// Put of a client only B enabled, naming B's version: the locked read
	// finds no row of A's, so it is a create of A's own row (version 1, A's
	// principal) and B's row is untouched. Without the predicate the read
	// finds B's row, the If-Match matches, and B's row is updated.
	share := 0.75
	var created *embeddingclients.Row
	if err := inTenantTx(super, tenantA, func(tx pgx.Tx) (err error) {
		created, err = store.Put(ctx, tx, embeddingclients.PutInput{
			TenantID: a, ClientID: "only-b", AllowedOrigins: []string{"https://evil.example.test"}, State: "disabled",
			Share: &share, By: byA, ExpectedVersions: []int64{1}, HaveIfMatch: true,
		})
		return err
	}); err != nil || created.Version != 1 || created.CreatedBy != byA {
		t.Errorf("tenant A's PUT of only-b = %+v, %v; want a create of A's own row at version 1", created, err)
	}

	// Put of a client both enabled, with A's If-Match: the UPDATE changes A's
	// row only. Without its predicate it changes B's row of shared as well.
	var updated *embeddingclients.Row
	if err := inTenantTx(super, tenantA, func(tx pgx.Tx) (err error) {
		updated, err = store.Put(ctx, tx, embeddingclients.PutInput{
			TenantID: a, ClientID: "shared", AllowedOrigins: []string{"https://evil.example.test"}, State: "disabled",
			Share: &share, By: byA, ExpectedVersions: []int64{ownShared.Version}, HaveIfMatch: true,
		})
		return err
	}); err != nil || updated.ID != ownShared.ID || updated.Version != ownShared.Version+1 {
		t.Errorf("tenant A's PUT of shared = %+v, %v; want A's own row at version %d", updated, err, ownShared.Version+1)
	}

	if after := bRows(); after != before {
		t.Errorf("tenant B's rows changed under tenant A's store calls:\nbefore %s\nafter  %s", before, after)
	}
	if got := queryString(t, super, `SELECT string_agg(client_id || '|' || state || '|' || version, ' ' ORDER BY client_id)
		FROM embedding_client WHERE tenant_id = $1`, tenantA); got != "only-b|disabled|1 shared|disabled|2" {
		t.Errorf("tenant A's rows = %s, want only-b|disabled|1 shared|disabled|2", got)
	}
}
