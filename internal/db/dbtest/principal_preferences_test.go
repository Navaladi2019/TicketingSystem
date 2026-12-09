//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

const principalPreferencesMigration = "20261210100100_principal_preferences.sql"

// beforePrincipalPreferences leaves principal_preferences out of both
// manifests when fsys lacks its migration, so a run that stops at an earlier
// version applies only grants on tables it has created.
func beforePrincipalPreferences(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, principalPreferencesMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		delete(r.Tables, "principal_preferences")
		gm.Roles[name] = r
	}
	am := *a
	am.Exempt = maps.Clone(a.Exempt)
	delete(am.Exempt, "principal_preferences")
	return &gm, &am
}

// TICK-1451 (ADR-013-A1 A1-2a, A1-2d): principal_preferences. nava_app reads,
// inserts and updates only time_zone and updated_at; no other role has any
// privilege; RLS is enabled and forced with one policy per command and no
// DELETE policy.
func TestPrincipalPreferencesGrants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := strings.Split(queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`), ",")
	for _, must := range []string{"nava_app", "nava_worker", "nava_relay", "nava_groupsync"} {
		if !slices.Contains(roles, must) {
			t.Fatalf("roles = %v, want %s among them", roles, must)
		}
	}
	const table = "public.principal_preferences"
	for _, role := range roles {
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			// UPDATE is a column-level grant, so the table-level privilege is false.
			want := role == "nava_app" && (priv == "SELECT" || priv == "INSERT")
			if got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, table, priv); got != want {
				t.Errorf("%s %s on %s = %v, want %v", role, priv, table, got, want)
			}
		}
		for _, col := range []string{"tenant_id", "principal_id", "principal_kind", "time_zone", "updated_at"} {
			want := role == "nava_app" && (col == "time_zone" || col == "updated_at")
			// has_column_privilege is true when the table-level grant covers it, so
			// compare the column-level grant alone.
			got := queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM information_schema.column_privileges
				WHERE table_name = 'principal_preferences' AND grantee = $1 AND column_name = $2 AND privilege_type = 'UPDATE')`, role, col)
			if got != want {
				t.Errorf("%s UPDATE on column %s = %v, want %v", role, col, got, want)
			}
		}
	}
	if got := queryString(t, super, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, table); got != "truetrue" {
		t.Errorf("RLS enabled and forced = %s, want truetrue", got)
	}
	if got := queryString(t, super, `SELECT string_agg(cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY cmd)
		FROM pg_policies WHERE tablename = 'principal_preferences'`); got != "INSERT:nava_app SELECT:nava_app UPDATE:nava_app" {
		t.Errorf("policies = %s, want one per command for nava_app, none for DELETE", got)
	}
	// The table is in the forced-RLS sweep of the catalogue.
	if got := queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM pg_class c JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE c.relname = 'principal_preferences' AND a.attname = 'tenant_id' AND c.relforcerowsecurity)`); !got {
		t.Error("principal_preferences is not a forced-RLS tenant table")
	}
}
