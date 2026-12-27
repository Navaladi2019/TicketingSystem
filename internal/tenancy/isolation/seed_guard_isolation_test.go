//go:build integration

package isolation

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The path "tenant_secret: tenant A deletes tenant B's secret" tests the tenant
// check only while its target exists and has no wrap: without the row there is
// nothing to delete, and with a wrap the foreign key refuses first. Either way
// the path would still pass (TICK-1667, from the review of TICK-1665).
func TestDeleteSecretPathHasItsSeedRow(t *testing.T) {
	const secret = "0b000000-0000-4000-8000-0000000028b2"
	if !slices.ContainsFunc(Paths(), func(p Path) bool {
		return p.Name == "tenant_secret: tenant A deletes tenant B's secret" && p.SQL != nil && strings.Contains(p.SQL.Query, secret)
	}) {
		t.Fatalf("the path no longer deletes %s; move this guard to its new target", secret)
	}
	super := suite.superConn(t)
	guarded := func(tx pgx.Tx) (ok bool) {
		t.Helper()
		if err := tx.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM tenant_secret WHERE tenant_id = $1 AND id = $2)
			AND NOT EXISTS (SELECT 1 FROM tenant_secret_key WHERE tenant_id = $1 AND secret_id = $2)`, TenantB, secret).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// The seed must pass; the seed with either fault must not.
	for _, tc := range []struct {
		name, fault string
		want        bool
	}{
		{"the seed", "SELECT 1", true},
		{"the row is gone", "DELETE FROM tenant_secret WHERE id = '" + secret + "'", false},
		{"the row has a wrap", `INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
			SELECT tenant_id, '` + secret + `', kek_id, secret_version, wrapped_dek FROM tenant_secret_key WHERE tenant_id = '` + TenantB + `'`, false},
	} {
		tx, err := super.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if tag, err := tx.Exec(t.Context(), tc.fault); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%s: %v, %v", tc.name, tag, err)
		}
		if got := guarded(tx); got != tc.want {
			t.Errorf("%s: target exists without a wrap = %v, want %v", tc.name, got, tc.want)
		}
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
