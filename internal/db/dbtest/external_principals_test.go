//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1512 (P17-03, ADR-017 D1, D14): principals.kind = 'external' and
// external_access_settings.

const (
	externalPrincipalsMigration = "20261221170000_external_principals.sql"
	// externalPrincipalsBefore is the version just before it, so DownTo rolls
	// back the pair (the change and its validate step).
	externalPrincipalsBefore = 20261220020000
)

// beforeExternalPrincipals leaves external_access_settings out of both
// manifests when fsys lacks its migration, so a run that stops at an earlier
// version applies only grants on tables it has created.
func beforeExternalPrincipals(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, externalPrincipalsMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		delete(r.Tables, "external_access_settings")
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	delete(am.Audited, "external_access_settings")
	return &gm, &am
}

// insertKind inserts a principal of tenant $1 with a kind and a Keycloak id.
const insertKind = `INSERT INTO public.principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at)
	VALUES ($1, gen_random_uuid(), $2, $3, true, now())`

// Shape: an external principal has no Keycloak id, every other kind has one,
// and a tenant may hold many external ones. As the superuser, so only the
// constraints decide.
func TestTICK1512Shape(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	for _, c := range []struct {
		kind string
		kc   any
		con  string // "" = accepted
	}{
		{"external", nil, ""},
		{"external", nil, ""},
		{"user", "kc-1", ""},
		{"integration", "kc-2", ""},
		{"external", "kc-3", "principals_external_keycloak_check"},
		{"user", nil, "principals_external_keycloak_check"},
		{"integration", nil, "principals_external_keycloak_check"},
		{"operator", "kc-4", "principals_kind_check"},
	} {
		_, err := super.Exec(t.Context(), insertKind, tenantA, c.kind, c.kc)
		code, con := pgErrDetail(err)
		if c.con == "" && err != nil || c.con != "" && (code != "23514" || con != c.con) {
			t.Errorf("kind %s, Keycloak id %v: %v (constraint %q), want %q", c.kind, c.kc, err, con, c.con)
		}
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM principals WHERE tenant_id = $1 AND kind = 'external'", tenantA); got != "2" {
		t.Errorf("external principals = %s, want 2", got)
	}
	// A writer that names no kind still gets 'user', and an unset one is refused.
	if got := queryString(t, super, `SELECT is_nullable || ':' || column_default FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'principals' AND column_name = 'kind'`); got != "NO:'user'::text" {
		t.Errorf("principals.kind nullable:default = %s, want NO:'user'::text", got)
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(conname, ','), '') FROM pg_constraint
		WHERE NOT convalidated AND conrelid IN ('principals'::regclass, 'audit_log'::regclass, 'external_access_settings'::regclass)`); got != "" {
		t.Errorf("constraints not validated: %s", got)
	}
}

// Only nava_portal can create an outside user (TICK-1534): every other role in
// db/grants.yaml, the tables' owner included, is refused with 42501, in the tenant's transaction,
// with and without a Keycloak id, and none can turn a member of staff into
// one. The privilege or the policy refuses it, before any constraint does.
func TestTICK1512NobodyCreatesAnExternalPrincipal(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	as := func(role, sql string, args ...any) error {
		return rolledBack(t, super, func(tx pgx.Tx) error {
			for _, q := range []string{
				"SELECT set_config('app.tenant_id', '" + tenantA + "', true)",
				"SET LOCAL ROLE " + ident(role),
			} {
				if _, err := tx.Exec(t.Context(), q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			_, err := tx.Exec(t.Context(), sql, args...)
			return err
		})
	}
	roles := manifest(t).RoleNames()
	if len(roles) < 10 {
		t.Fatalf("roles = %v", roles)
	}
	for _, role := range roles {
		// Without a Keycloak id: the one column list nava_portal is granted.
		const insertBare = "INSERT INTO public.principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, gen_random_uuid(), $2, true, now())"
		if err := as(role, insertBare, tenantA, "external"); role == "nava_portal" {
			if err != nil {
				t.Errorf("nava_portal inserts an external principal: %v", err)
			}
		} else {
			wantSQLState(t, role+" inserts an external principal", err, "42501")
		}
		wantSQLState(t, role+" inserts an external principal with a Keycloak id", as(role, insertKind, tenantA, "external", "kc-x"), "42501")
		// The owner's UPDATE has no policy: it reaches no row.
		err := as(role, "UPDATE public.principals SET kind = 'external', keycloak_user_id = NULL")
		if role == "nava_migrator" {
			if err != nil {
				t.Errorf("%s turns staff external: %v, want no error and no row", role, err)
			}
			continue
		}
		wantSQLState(t, role+" turns staff external", err, "42501")
	}
	// Control: the one role that may insert a principal still inserts staff.
	if err := as("nava_groupsync", insertKind, tenantA, "user", "kc-new"); err != nil {
		t.Errorf("nava_groupsync inserts a member of staff: %v", err)
	}
	if got := queryString(t, super, `SELECT string_agg(policyname || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY policyname)
		FROM pg_policies WHERE tablename = 'principals' AND cmd IN ('INSERT', 'ALL')`); got != "principals_app_insert:nava_app principals_external_insert:nava_portal principals_insert:nava_groupsync" {
		t.Errorf("policies that let a role insert a principal = %s, want nava_app's for apps, nava_portal's for outside users and nava_groupsync's for staff", got)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM principals WHERE kind = 'external'"); got != "0" {
		t.Errorf("external principals = %s, want 0", got)
	}
}

// nava_worker reads kind, for its own tenant's rows only, and still no
// personal column.
func TestTICK1512WorkerReadsKind(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	exec(t, super, insertOutside, tenantA, outsideA)
	exec(t, super, insertOutside, tenantB, outsideB)
	worker := asRole(t, "nava_worker")
	var got string
	if err := inTenantTx(worker, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT string_agg(id::text || ':' || kind, ',' ORDER BY kind) FROM principals").Scan(&got)
	}); err != nil || got != outsideA+":external,"+tenantA+":user" {
		t.Errorf("nava_worker in A reads %s, %v; want A's outside user and A's staff", got, err)
	}
	_, err := execIn(worker, tenantA, "SELECT email FROM principals WHERE kind = 'external'")
	wantSQLState(t, "nava_worker reads an outside user's email", err, "42501")
}

// Upgrade: a database at the previous migration, with staff, an integration
// and a tombstone, migrates with no principals row rewritten or changed. Then
// Down: refused while an external row, or an audit entry of the new subject,
// exists; without them it restores the schema of before; and up again.
func TestTICK1512UpgradeAndDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, externalPrincipalsMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	exec(t, super, insertKind, tenantA, "integration", "kc-integration")
	exec(t, super, `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at, deleted_at)
		VALUES ($1, gen_random_uuid(), 'kc-gone', false, now(), now())`, tenantA)
	// ctid and xmin change when a row is rewritten, relfilenode when the table is.
	rows := func() string {
		return queryString(t, super, `SELECT pg_relation_filenode('principals')::text || E'\n' ||
			string_agg(p.ctid::text || ' ' || p.xmin::text || ' ' || p::text, E'\n' ORDER BY p.tenant_id, p.id) FROM principals p`)
	}
	schema := func() string {
		return queryString(t, super, `SELECT (to_regclass('external_access_settings') IS NOT NULL)::text
			|| ' ' || (SELECT attnotnull FROM pg_attribute WHERE attrelid = 'principals'::regclass AND attname = 'keycloak_user_id')::text
			|| ' ' || (SELECT string_agg(pg_get_constraintdef(oid), ' ' ORDER BY conname) FROM pg_constraint
				WHERE conrelid = 'principals'::regclass AND conname IN ('principals_kind_check', 'principals_external_keycloak_check'))
			|| ' ' || (SELECT pg_get_constraintdef(oid) LIKE '%external_access_settings%' FROM pg_constraint
				WHERE conrelid = 'audit_log'::regclass AND conname = 'audit_log_subject_type_check')::text`)
	}
	before, old := rows(), schema()
	// Up to TICK-1684, which changes the same checks and has its own test.
	if _, err := migrateFS(t, m, migrationsBefore(t, addressLabelMigration)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := rows(); got != before {
		t.Errorf("principals changed by the upgrade:\n before %s\n after  %s", before, got)
	}
	upgraded := schema()

	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	exec(t, super, insertOutside, tenantB, outsideB)
	if _, err := p.DownTo(t.Context(), externalPrincipalsBefore); err == nil || !strings.Contains(err.Error(), "principals has external rows") {
		t.Errorf("down with an outside user: %v, want refused", err)
	}
	exec(t, super, "DELETE FROM principals WHERE id = $1", outsideB)
	if n, err := execIn(asRole(t, "nava_app"), tenantA, settingsEntry+insertSettings, tenantA, settingsOff); err != nil || n != 1 {
		t.Fatalf("write settings: %d rows, %v", n, err)
	}
	if _, err := p.DownTo(t.Context(), externalPrincipalsBefore); err == nil || !strings.Contains(err.Error(), "audit_log has external_access_settings rows") {
		t.Errorf("down with a settings audit entry: %v, want refused", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after the refused downs:\n%s\nwant\n%s", got, upgraded)
	}
	if got := queryString(t, super, `SELECT bool_and(relforcerowsecurity)::text FROM pg_class
		WHERE oid IN ('principals'::regclass, 'audit_log'::regclass)`); got != "true" {
		t.Error("a refused down left principals or audit_log without FORCE ROW LEVEL SECURITY")
	}
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'external_access_settings'")
	if _, err := p.DownTo(t.Context(), externalPrincipalsBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := schema(); strings.ReplaceAll(got, " NOT VALID", "") != old {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if got := queryString(t, super, `SELECT bool_and(relforcerowsecurity)::text FROM pg_class
		WHERE oid IN ('principals'::regclass, 'audit_log'::regclass)`); got != "true" {
		t.Error("down left principals or audit_log without FORCE ROW LEVEL SECURITY")
	}
	if got := rows(); got != before {
		t.Errorf("principals changed by down:\n before %s\n after  %s", before, got)
	}
	if _, err := p.UpTo(t.Context(), appTablesBefore); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}

const (
	settingsOff = `{"enabled": false, "types": {}}`
	settingsOn  = `{"enabled": true, "types": {"ticket": {"read": ["title"], "write": ["title"]}}}`

	// settingsEntry prefixes a settings write of tenant $1 with its audit
	// entry, in one statement.
	settingsEntry = `WITH entry AS (INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1::uuid, gen_random_uuid(), 'config', 'update', 'external_access_settings', $1::uuid, 'system', 'system',
			sha256(convert_to($2::text, 'UTF8')))) `
	insertSettings = "INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1::uuid, $2::text::jsonb)"
	updateSettings = "UPDATE external_access_settings SET version = version + 1, doc = $2::text::jsonb WHERE tenant_id = $1::uuid"
)

// Settings: nava_app writes its own tenant's row with an audit entry, never
// without one, and never sees or changes tenant B's; with no tenant it sees
// none.
func TestTICK1512SettingsIsolationAndAudit(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB, tenantC}, nil)
	app := asRole(t, "nava_app")
	for _, tenant := range []string{tenantA, tenantB} {
		if n, err := execIn(app, tenant, settingsEntry+insertSettings, tenant, settingsOff); err != nil || n != 1 {
			t.Fatalf("%s writes its settings with an entry: %d rows, %v", tenant, n, err)
		}
	}
	read := func(tenant string) (got string) {
		t.Helper()
		if err := inTenantTx(app, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), "SELECT coalesce(string_agg(tenant_id::text || ':' || version, ','), '') FROM external_access_settings").Scan(&got)
		}); err != nil {
			t.Fatalf("read with tenant '%s': %v", tenant, err)
		}
		return got
	}
	if got := read(tenantA); got != tenantA+":1" {
		t.Errorf("A reads %s, want its own row at version 1", got)
	}
	if got := read(""); got != "" {
		t.Errorf("no tenant set: reads %s, want none", got)
	}
	if n, err := execIn(app, tenantA, updateSettings, tenantB, settingsOn); err != nil || n != 0 {
		t.Errorf("A updates B's settings: %d rows, %v; want 0, nil", n, err)
	}
	_, err := execIn(app, tenantA, insertSettings, tenantC, settingsOn)
	wantSQLState(t, "A inserts C's settings", err, "42501")
	_, err = execIn(app, "", insertSettings, tenantC, settingsOn)
	wantSQLState(t, "no tenant set: insert", err, "42501")
	_, err = execIn(app, tenantA, "UPDATE external_access_settings SET tenant_id = $1", tenantC)
	wantSQLState(t, "A moves its settings to C", err, "42501")
	_, err = execIn(app, tenantA, "DELETE FROM external_access_settings")
	wantSQLState(t, "A deletes its settings", err, "42501")

	for what, w := range map[string]struct{ tenant, sql, doc string }{
		"insert": {tenantC, insertSettings, settingsOn},
		"update": {tenantA, updateSettings, settingsOn},
	} {
		_, err := execIn(app, w.tenant, w.sql, w.tenant, w.doc)
		if code, con := pgErrDetail(err); code != "23514" || con != "external_access_settings_audit_commit_check" {
			t.Errorf("%s without an audit entry: %v (constraint %q), want 23514 at commit", what, err, con)
		}
	}
	if n, err := execIn(app, tenantA, settingsEntry+updateSettings, tenantA, settingsOn); err != nil || n != 1 {
		t.Errorf("A updates its settings with an entry: %d rows, %v; want 1, nil", n, err)
	}
	if got := queryString(t, super, `SELECT string_agg(tenant_id::text || ':' || version || ':' || (doc ->> 'enabled'), ',' ORDER BY tenant_id)
		FROM external_access_settings`); got != tenantA+":2:true,"+tenantB+":1:false" {
		t.Errorf("stored settings = %s, want A at version 2 and on, B untouched", got)
	}
}

// Settings: only nava_app writes and nava_portal reads (TICK-1534), on exactly
// these commands and columns, and the document is an object with a positive version.
func TestTICK1512SettingsGrantsAndChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	if got := queryString(t, super, `SELECT string_agg(DISTINCT grantee || ':' || privilege_type, ' ' ORDER BY grantee || ':' || privilege_type)
		FROM information_schema.role_table_grants WHERE table_name = 'external_access_settings' AND grantee <> 'nava_migrator'`); got != "nava_app:INSERT nava_app:SELECT nava_portal:SELECT" {
		t.Errorf("table grants = %s, want nava_app INSERT and SELECT, nava_portal SELECT", got)
	}
	if got := queryString(t, super, `SELECT string_agg(grantee || ':' || column_name, ' ' ORDER BY column_name)
		FROM information_schema.column_privileges WHERE table_name = 'external_access_settings' AND privilege_type = 'UPDATE'
		AND grantee <> 'nava_migrator'`); got != "nava_app:doc nava_app:version" {
		t.Errorf("UPDATE columns = %s, want nava_app doc and version", got)
	}
	if got := queryString(t, super, `SELECT string_agg(cmd || ':' || array_to_string(roles::text[], ','), ' ' ORDER BY cmd)
		FROM pg_policies WHERE tablename = 'external_access_settings'`); got != "INSERT:nava_app SELECT:nava_app,nava_portal UPDATE:nava_app" {
		t.Errorf("policies = %s, want one each for INSERT, SELECT and UPDATE to nava_app, SELECT to nava_portal too", got)
	}
	for _, c := range []struct {
		version  int
		doc, con string
	}{
		{1, `[]`, "external_access_settings_doc_check"},
		{1, `null`, "external_access_settings_doc_check"},
		{1, `"on"`, "external_access_settings_doc_check"},
		{0, `{}`, "external_access_settings_version_check"},
	} {
		err := inRollback(super, "INSERT INTO external_access_settings (tenant_id, version, doc) VALUES ($1, $2, $3::text::jsonb)", tenantA, c.version, c.doc)
		if code, con := pgErrDetail(err); code != "23514" || con != c.con {
			t.Errorf("version %d, doc %s: %v (constraint %q), want 23514 on %s", c.version, c.doc, err, con, c.con)
		}
	}
}
