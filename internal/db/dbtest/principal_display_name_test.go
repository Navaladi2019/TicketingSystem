//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// principalDisplayNameMigration adds principals.display_name (TICK-1375).
const principalDisplayNameMigration = "20261208210000_principal_display_name.sql"

// beforePrincipalDisplayName is m without principals.display_name when fsys
// stops before principalDisplayNameMigration, so a test that migrates to an
// earlier version can still apply the grants (see beforeTenantsTimeZone).
func beforePrincipalDisplayName(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, principalDisplayNameMigration); err == nil {
		return m
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["principals"]; ok {
			r.Tables = maps.Clone(r.Tables)
			kept := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				if len(cols) == 0 {
					kept[priv] = cols
					continue
				}
				if cols = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "display_name" }); len(cols) > 0 {
					kept[priv] = cols
				}
			}
			r.Tables["principals"] = kept
		}
		gm.Roles[name] = r
	}
	return &gm
}

// TICK-1375: display_name is nullable, nava_groupsync alone may write it, and
// the tenant policies still bound the write.
func TestTICK1375PrincipalDisplayName(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	if !queryBool(t, super, `SELECT is_nullable = 'YES' FROM information_schema.columns WHERE table_name = 'principals' AND column_name = 'display_name'`) {
		t.Error("principals.display_name is missing or NOT NULL")
	}
	sync, app := asRole(t, "nava_groupsync"), asRole(t, "nava_app")
	if n, err := execIn(sync, tenantA, "UPDATE principals SET display_name = 'Ada Lovelace' WHERE tenant_id = $1", tenantA); err != nil || n != 1 {
		t.Errorf("nava_groupsync sets display_name: %d rows, %v; want 1, nil", n, err)
	}
	if n, err := execIn(sync, tenantA, "UPDATE principals SET display_name = 'x' WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
		t.Errorf("nava_groupsync sets another tenant's display_name: %d rows, %v; want 0, nil", n, err)
	}
	// Since TICK-1534 nava_app may update the column, on outside users only.
	if n, err := execIn(app, tenantA, "UPDATE principals SET display_name = 'x' WHERE tenant_id = $1", tenantA); err != nil || n != 0 {
		t.Errorf("nava_app sets a member of staff's display_name: %d rows, %v; want 0, nil", n, err)
	}
	err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		var got *string
		if err := tx.QueryRow(t.Context(), "SELECT display_name FROM principals WHERE tenant_id = $1", tenantA).Scan(&got); err != nil {
			return err
		}
		if got == nil || *got != "Ada Lovelace" {
			t.Errorf("nava_app reads display_name = %v, want Ada Lovelace", got)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}
