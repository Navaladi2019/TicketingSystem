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

const tenantThemeMigration = "20261210140000_tenant_theme.sql"

// beforeTenantTheme leaves tenant_theme out of both manifests when fsys lacks
// its migration, so a run that stops at an earlier version applies only
// grants on tables it has created.
func beforeTenantTheme(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, tenantThemeMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		delete(r.Tables, "tenant_theme")
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	delete(am.Audited, "tenant_theme")
	return &gm, &am
}

// TICK-1406 (ADR-007-A2 A2-5): tenant_theme. nava_app reads, inserts and
// updates body, version and updated_at; no other role has any privilege; RLS
// is enabled and forced with one policy per command and no DELETE policy.
func TestTenantThemeGrants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := strings.Split(queryString(t, super, `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname NOT LIKE 'pg\_%' AND rolname <> 'nava_migrator'`), ",")
	if !slices.Contains(roles, "nava_app") {
		t.Fatalf("roles = %v", roles)
	}
	const table = "public.tenant_theme"
	for _, role := range roles {
		for _, priv := range []string{"SELECT", "INSERT", "UPDATE", "DELETE", "TRUNCATE", "REFERENCES", "TRIGGER"} {
			want := role == "nava_app" && (priv == "SELECT" || priv == "INSERT")
			if got := queryBool(t, super, "SELECT has_table_privilege($1, $2, $3)", role, table, priv); got != want {
				t.Errorf("%s %s on %s = %v, want %v", role, priv, table, got, want)
			}
		}
		for _, col := range []string{"tenant_id", "version", "body", "created_at", "updated_at"} {
			want := role == "nava_app" && (col == "body" || col == "version" || col == "updated_at")
			got := queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM information_schema.column_privileges
				WHERE table_name = 'tenant_theme' AND grantee = $1 AND column_name = $2 AND privilege_type = 'UPDATE')`, role, col)
			if got != want {
				t.Errorf("%s UPDATE on column %s = %v, want %v", role, col, got, want)
			}
		}
	}
	if got := queryString(t, super, `SELECT relrowsecurity::text || relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass`, table); got != "truetrue" {
		t.Errorf("RLS enabled and forced = %s, want truetrue", got)
	}
	if got := queryString(t, super, `SELECT string_agg(cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY cmd)
		FROM pg_policies WHERE tablename = 'tenant_theme'`); got != "INSERT:nava_app SELECT:nava_app UPDATE:nava_app" {
		t.Errorf("policies = %s, want one per command for nava_app, none for DELETE", got)
	}
	if got := queryString(t, super, `SELECT string_agg(a.attname, ',' ORDER BY a.attnum) FROM pg_index i JOIN pg_attribute a
		ON a.attrelid = i.indrelid AND a.attnum = ANY (i.indkey) WHERE i.indrelid = $1::regclass AND i.indisprimary`, table); got != "tenant_id" {
		t.Errorf("primary key = %s, want tenant_id leading", got)
	}
}

// The body CHECK is the backstop for the Go grammar: a wrong shape is refused
// by the database even for a superuser.
func TestTenantThemeBodyCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	tenant := "0a000000-0000-4000-8000-0000000000e1"
	seedTenants(t, super, []string{tenant}, nil)
	for name, body := range map[string]string{
		"array":         `[]`,
		"no light":      `{"dark": {}}`,
		"light string":  `{"light": "x"}`,
		"extra member":  `{"light": {}, "x": {}}`,
		"dark string":   `{"light": {}, "dark": 1}`,
		"oversize body": `{"light": {"a": "` + strings.Repeat("x", 5000) + `"}}`,
	} {
		if _, err := super.Exec(t.Context(), `INSERT INTO tenant_theme (tenant_id, body) VALUES ($1, $2::jsonb)`, tenant, body); err == nil || !strings.Contains(err.Error(), "tenant_theme_body_check") {
			t.Errorf("%s: want a tenant_theme_body_check violation, got %v", name, err)
		}
	}
}
