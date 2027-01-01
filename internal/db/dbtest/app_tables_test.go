//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1684 (P25-01; ADR-025 D1 to D3, D5, D15; ADR-001-A8; ADR-007-E4): app
// accounts, installations and keys.

const (
	addressLabelMigration  = "20261231200000_tenants_address_label.sql"
	appPrincipalsMigration = "20261231200200_app_principals.sql"
	appTablesMigration     = "20261231200300_app_tables.sql"
	// appTablesBefore steps down this story's migrations and nothing older.
	appTablesBefore        = 20261231200000 - 1
	appTablesLast          = 20261231200400
	appTablesLastMigration = "20261231200400_app_checks_validate.sql"

	appA       = "00000000-0000-4000-8000-0000000016a1" // tenant A's app: installation and account
	agentA     = "00000000-0000-4000-8000-0000000016a2" // tenant A's agent
	appB       = "00000000-0000-4000-8000-0000000016b1"
	agentB     = "00000000-0000-4000-8000-0000000016b2"
	numberApp  = "{number_format:read,number_format:write}"
	agentScope = "{entity_type:read,records:read}"

	insertAppAccount = `INSERT INTO principals (tenant_id, id, kind, enabled, display_name, synced_at) VALUES ($1, $2, 'app', true, 'App', now())`
	// An installation $2 of account $3, kind $4, app key $5, agent key $6, scopes $7.
	insertInstallation = `INSERT INTO app_installation (tenant_id, id, principal_id, kind, app_key, agent_key, display_name, scopes, installed_by)
		VALUES ($1, $2, $3, $4, $5, $6, 'App', $7::text::text[], $1)`
	// A key of installation $2 and account $3 whose hash is of $4.
	insertKey = `INSERT INTO scoped_token (tenant_id, id, token_hash, audience, installation_id, principal_id, scopes, issued_by, expires_at)
		VALUES ($1, gen_random_uuid(), sha256(convert_to($4::text, 'UTF8')), 'api', $2, $3, '{number_format:read}', $1, now() + interval '90 days')`
)

func appTables() []string { return []string{"app_installation", "scoped_token"} }

// beforeAppTables returns the manifests as they were before TICK-1684 when
// fsys lacks its migrations.
func beforeAppTables(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, appTablesMigration); err == nil {
		return m, a
	}
	gm, am := *m, *a
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range appTables() {
			delete(r.Tables, tbl)
		}
		gm.Roles[name] = r
	}
	without := func(table, priv, column string) {
		privs := maps.Clone(gm.Roles["nava_app"].Tables[table])
		privs[priv] = slices.DeleteFunc(slices.Clone(privs[priv]), func(c string) bool { return c == column })
		gm.Roles["nava_app"].Tables[table] = privs
	}
	without("tenants", "SELECT", "address_label")
	without("principals", "UPDATE", "deleted_at")
	delete(gm.Roles["nava_app"].Tables["principals"], "INSERT")
	am.Audited, am.Exempt = maps.Clone(a.Audited), maps.Clone(a.Exempt)
	delete(am.Audited, "app_installation")
	delete(am.Exempt, "scoped_token")
	return &gm, &am
}

// installed runs sql as nava_app in tenant's transaction with an audit entry
// about installation id.
func installed(conn *pgx.Conn, tenant, id, sql string, args ...any) error {
	return inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), secretEntry, tenant, "app_installation", id); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	})
}

// install adds, as nava_app, an account and an installation of the same id.
func install(t *testing.T, app *pgx.Conn, tenant, id, kind string, appKey, agentKey any, scopes string) {
	t.Helper()
	if n, err := execIn(app, tenant, insertAppAccount, tenant, id); err != nil || n != 1 {
		t.Fatalf("nava_app creates an app account: %d rows, %v", n, err)
	}
	if err := installed(app, tenant, id, insertInstallation, tenant, id, id, kind, appKey, agentKey, scopes); err != nil {
		t.Fatalf("nava_app installs %s: %v", kind, err)
	}
}

// appFixture is tenants A and B, each with a member of staff whose id is the
// tenant's, an app "numbers" with one key and an agent "triage", all written
// by nava_app.
func appFixture(t *testing.T) (super, app *pgx.Conn) {
	t.Helper()
	migratedPlatform(t)
	super, app = superNava(t), asRole(t, "nava_app")
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA, tenantB)
	for tenant, ids := range map[string][2]string{tenantA: {appA, agentA}, tenantB: {appB, agentB}} {
		install(t, app, tenant, ids[0], "app", "numbers", nil, numberApp)
		install(t, app, tenant, ids[1], "agent", nil, "triage", agentScope)
		if n, err := execIn(app, tenant, insertKey, tenant, ids[0], ids[0], "key"); err != nil || n != 1 {
			t.Fatalf("nava_app adds a key: %d rows, %v", n, err)
		}
	}
	return super, app
}

// columnGrants lists who holds what on tables, one line per role, table and
// privilege; a new grant fails until it is reviewed.
func columnGrants(t *testing.T, super *pgx.Conn, tables []string) string {
	t.Helper()
	return queryString(t, super, `
		SELECT coalesce(string_agg(line, E'\n' ORDER BY line COLLATE "C"), '') FROM (
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv || ' ' || string_agg(a.attname, ',' ORDER BY a.attname COLLATE "C") AS line
		  FROM pg_class c
		  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		  CROSS JOIN pg_roles r CROSS JOIN (VALUES ('SELECT'), ('INSERT'), ('UPDATE'), ('REFERENCES')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY ($1)
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND has_column_privilege(r.oid, c.oid, a.attnum, p.priv)
		  GROUP BY r.rolname, c.relname, p.priv
		  UNION ALL
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv
		  FROM pg_class c CROSS JOIN pg_roles r CROSS JOIN (VALUES ('DELETE'), ('TRUNCATE'), ('TRIGGER')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relname = ANY ($1)
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND has_table_privilege(r.oid, c.oid, p.priv)) x`, tables)
}

// The whole privilege list on both tables: nava_app and nava_worker, and no
// other role, nava_onboard included (CI-N7).
func TestTICK1684GrantsAreExactlyThese(t *testing.T) {
	migratedPlatform(t)
	want := strings.Join([]string{
		"nava_app app_installation INSERT agent_key,app_key,display_name,id,installed_by,kind,principal_id,principal_kind,rate_limit_share,scopes,tenant_id",
		"nava_app app_installation SELECT agent_key,app_key,created_at,display_name,id,installed_by,kind,principal_id,principal_kind,rate_limit_share,records_ever,scopes,state,tenant_id,updated_at,version",
		"nava_app app_installation UPDATE display_name,rate_limit_share,scopes,state,updated_at,version",
		"nava_app scoped_token INSERT audience,expires_at,id,installation_id,installation_kind,issued_by,principal_id,scopes,tenant_id,token_hash",
		"nava_app scoped_token SELECT audience,created_at,expires_at,id,installation_id,installation_kind,issued_by,last_used_at,principal_id,revoked_at,scopes,tenant_id,token_hash",
		"nava_app scoped_token UPDATE expires_at,last_used_at,revoked_at",
		"nava_worker app_installation SELECT agent_key,id,kind,principal_id,scopes,state,tenant_id",
	}, "\n")
	if got := columnGrants(t, superNava(t), appTables()); got != want {
		t.Errorf("grants:\n%s\nwant\n%s", got, want)
	}
}

// Every runtime role but the two is refused both tables outright.
func TestTICK1684OtherRolesRefused(t *testing.T) {
	appFixture(t)
	for _, role := range []string{"nava_onboard", "nava_groupsync", "nava_relay", "nava_purge", "nava_portal", "nava_tenant_list", "nava_rekey", "nava_erasure", "nava_audit_reader"} {
		c := asRole(t, role)
		for _, q := range []string{
			"SELECT tenant_id FROM app_installation", "SELECT tenant_id FROM scoped_token",
			"UPDATE app_installation SET state = 'enabled'", "UPDATE scoped_token SET revoked_at = now()",
			"DELETE FROM app_installation", "DELETE FROM scoped_token",
			"INSERT INTO app_installation (tenant_id) VALUES ('" + tenantA + "')", "INSERT INTO scoped_token (tenant_id) VALUES ('" + tenantA + "')",
		} {
			_, err := execIn(c, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}
}

// I1: under A's context neither table shows a row of B, with no tenant neither
// shows any, and nothing A writes reaches B.
func TestTICK1684TenantIsolation(t *testing.T) {
	super, app := appFixture(t)
	for _, tbl := range appTables() {
		for tenant, want := range map[string]string{tenantA: tenantA, tenantB: tenantB, "": ""} {
			var got string
			if err := inTenantTx(app, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(t.Context(), "SELECT coalesce(string_agg(DISTINCT tenant_id::text, ','), '') FROM "+tbl).Scan(&got)
			}); err != nil || got != want {
				t.Errorf("%s under tenant %q shows rows of %q, %v; want %q", tbl, tenant, got, err, want)
			}
		}
	}
	for _, q := range []string{
		"UPDATE app_installation SET state = 'disabled' WHERE tenant_id = $1", "UPDATE scoped_token SET revoked_at = now() WHERE tenant_id = $1",
		"UPDATE principals SET enabled = false WHERE tenant_id = $1 AND kind = 'app'",
	} {
		if n, err := execIn(app, tenantA, q, tenantB); err != nil || n != 0 {
			t.Errorf("A's transaction, B's row: %s: %d rows, %v; want 0, nil", q, n, err)
		}
	}
	id := uuid.NewString()
	_, err := execIn(app, tenantA, insertAppAccount, tenantB, id)
	wantSQLState(t, "an app account under B", err, "42501")
	exec(t, super, insertAppAccount, tenantB, id)
	_, err = execIn(app, tenantA, insertInstallation, tenantB, id, id, "app", "other", nil, numberApp)
	wantSQLState(t, "an installation under B", err, "42501")
	_, err = execIn(app, tenantA, insertKey, tenantB, appB, appB, "other")
	wantSQLState(t, "a key under B", err, "42501")
	_, err = execIn(app, tenantA, insertInstallation, tenantA, id, id, "app", "other", nil, numberApp)
	wantSQLState(t, "an installation of A for B's account", err, "23503")
	_, err = execIn(app, tenantA, insertKey, tenantA, appB, appB, "other")
	wantSQLState(t, "a key of A for B's installation", err, "23503")
	// The other tenant may hold the same hash; the lookup is by tenant first.
	if got := queryString(t, super, "SELECT count(DISTINCT token_hash)::text || '/' || count(*) FROM scoped_token"); got != "1/2" {
		t.Errorf("distinct hashes/keys = %s, want 1/2", got)
	}
}

// What nava_app may never change, on its own tenant's rows.
func TestTICK1684AppRefused(t *testing.T) {
	_, app := appFixture(t)
	for _, q := range []string{
		"UPDATE scoped_token SET scopes = '{number_format:write}'", "UPDATE scoped_token SET issued_by = issued_by",
		"UPDATE scoped_token SET token_hash = token_hash", "UPDATE scoped_token SET created_at = now()", "UPDATE scoped_token SET installation_id = installation_id",
		"DELETE FROM scoped_token", "DELETE FROM app_installation", "DELETE FROM principals WHERE kind = 'app'",
		"UPDATE app_installation SET kind = 'app'", "UPDATE app_installation SET agent_key = 'x'", "UPDATE app_installation SET app_key = 'x'",
		"UPDATE app_installation SET records_ever = false", "UPDATE app_installation SET installed_by = installed_by", "UPDATE app_installation SET principal_id = principal_id",
		"UPDATE principals SET kind = 'user' WHERE kind = 'app'", "UPDATE principals SET keycloak_user_id = 'kc' WHERE kind = 'app'",
	} {
		_, err := execIn(app, tenantA, q)
		wantSQLState(t, q, err, "42501")
	}
	for col, val := range map[string]string{"state": "'disabled'", "version": "2", "records_ever": "true", "created_at": "now()", "updated_at": "now()"} {
		_, err := execIn(app, tenantA, "INSERT INTO app_installation (tenant_id, "+col+") VALUES ($1, "+val+")", tenantA)
		wantSQLState(t, "insert app_installation."+col, err, "42501")
	}
	for _, col := range []string{"created_at", "revoked_at", "last_used_at"} {
		_, err := execIn(app, tenantA, "INSERT INTO scoped_token (tenant_id, "+col+") VALUES ($1, now())", tenantA)
		wantSQLState(t, "insert scoped_token."+col, err, "42501")
	}
}

// E4-T3: nava_worker reads its own tenant's installations in seven columns,
// and nothing else.
func TestTICK1684Worker(t *testing.T) {
	appFixture(t)
	worker := asRole(t, "nava_worker")
	for tenant, want := range map[string]string{tenantA: agentA + ":agent:triage:enabled," + appA + ":app::enabled", "": ""} {
		var got string
		if err := inTenantTx(worker, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT coalesce(string_agg(principal_id || ':' || kind || ':' || coalesce(agent_key, '') || ':' || state, ',' ORDER BY kind), '')
				FROM app_installation WHERE scopes <> '{}'`).Scan(&got)
		}); err != nil || got != want {
			t.Errorf("nava_worker under tenant %q reads %q, %v; want %q", tenant, got, err, want)
		}
	}
	if n, err := execIn(worker, tenantA, "SELECT id FROM app_installation WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
		t.Errorf("nava_worker in A reads %d rows of B, %v; want 0, nil", n, err)
	}
	for _, q := range []string{
		"SELECT app_key FROM app_installation", "SELECT display_name FROM app_installation", "SELECT principal_kind FROM app_installation",
		"SELECT records_ever FROM app_installation", "SELECT rate_limit_share FROM app_installation", "SELECT version FROM app_installation",
		"SELECT installed_by FROM app_installation", "SELECT created_at FROM app_installation", "SELECT updated_at FROM app_installation",
		"INSERT INTO app_installation (tenant_id) VALUES ('" + tenantA + "')", "UPDATE app_installation SET state = 'disabled'", "DELETE FROM app_installation",
		"SELECT id FROM app_installation FOR UPDATE",
		"SELECT id FROM scoped_token", "SELECT token_hash FROM scoped_token", "INSERT INTO scoped_token (tenant_id) VALUES ('" + tenantA + "')",
		"UPDATE scoped_token SET revoked_at = now()", "DELETE FROM scoped_token",
	} {
		_, err := execIn(worker, tenantA, q)
		wantSQLState(t, "nava_worker: "+q, err, "42501")
	}
}

// CI-P13, E4-T2: a key's account is its installation's, and an agent never has
// a key. As the superuser, so only the constraints decide.
func TestTICK1684KeyFollowsItsInstallation(t *testing.T) {
	super, _ := appFixture(t)
	for _, c := range []struct{ what, installation, principal, kind, code, con string }{
		{"control: a second key", appA, appA, "app", "", ""},
		{"another installation's account", appA, agentA, "app", "23503", "scoped_token_installation_fkey"},
		{"a member of staff's account", appA, tenantA, "app", "23503", "scoped_token_installation_fkey"},
		{"a key for an agent", agentA, agentA, "app", "23503", "scoped_token_installation_fkey"},
		{"a key for an agent, named as one", agentA, agentA, "agent", "23514", "scoped_token_installation_kind_check"},
	} {
		err := inRollback(super, `INSERT INTO scoped_token (tenant_id, id, token_hash, audience, installation_id, principal_id, installation_kind, scopes, issued_by, expires_at)
			VALUES ($1, gen_random_uuid(), sha256('n'), 'api', $2, $3, $4, '{number_format:read}', $1, now() + interval '1 day')`, tenantA, c.installation, c.principal, c.kind)
		if code, con := pgErrDetail(err); code != c.code || con != c.con || (c.code == "") != (err == nil) {
			t.Errorf("%s: %v (constraint %q), want %q on %q", c.what, err, con, c.code, c.con)
		}
	}
}

// Every CHECK of both tables, at its limits. As the superuser, so only the
// constraints decide.
func TestTICK1684Checks(t *testing.T) {
	super, _ := appFixture(t)
	const free = "00000000-0000-4000-8000-0000000016a9"
	exec(t, super, insertAppAccount, tenantA, free)
	// row inserts one row: the valid values with those of set put over them.
	row := func(table string, base, set map[string]string) string {
		vals := maps.Clone(base)
		maps.Copy(vals, set)
		cols := slices.Sorted(maps.Keys(vals))
		exprs := make([]string, len(cols))
		for i, c := range cols {
			exprs[i] = vals[c]
		}
		return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(exprs, ", ") + ")"
	}
	q := func(s string) string { return "'" + s + "'" }
	appRow := map[string]string{"tenant_id": q(tenantA), "id": q(free), "principal_id": q(free), "kind": "'app'", "app_key": "'free'",
		"display_name": "'Free'", "scopes": q(numberApp), "installed_by": q(tenantA)}
	agentRow := maps.Clone(appRow)
	delete(agentRow, "app_key")
	maps.Copy(agentRow, map[string]string{"kind": "'agent'", "agent_key": "'free'", "scopes": q(agentScope)})
	keyRow := map[string]string{"tenant_id": q(tenantA), "id": "gen_random_uuid()", "token_hash": "sha256('n')", "audience": "'api'", "installation_id": q(appA),
		"principal_id": q(appA), "scopes": q(numberApp), "issued_by": q(tenantA), "expires_at": "now() + interval '90 days'"}
	type set = map[string]string
	const scopes, kindScopes, keyed, keyScopes = "app_installation_scopes_check", "app_installation_kind_scopes_check", "app_installation_key_check", "scoped_token_scopes_check"
	for _, c := range []struct {
		what, table string
		base, set   set
		con         string // "" = accepted
	}{
		{"an app", "app_installation", appRow, nil, ""},
		{"an agent", "app_installation", agentRow, nil, ""},
		{"an app with one scope", "app_installation", appRow, set{"scopes": "'{number_format:read}'"}, ""},
		{"an unknown kind", "app_installation", appRow, set{"kind": "'robot'"}, "app_installation_key_check"},
		{"an app with records:read", "app_installation", appRow, set{"scopes": "'{number_format:read,records:read}'"}, kindScopes},
		{"an app with entity_type:read", "app_installation", appRow, set{"scopes": "'{entity_type:read}'"}, kindScopes},
		{"an agent with number_format:read", "app_installation", agentRow, set{"scopes": "'{number_format:read}'"}, kindScopes},
		{"an agent with records:write", "app_installation", agentRow, set{"scopes": "'{records:read,records:write}'"}, kindScopes},
		{"no scope", "app_installation", appRow, set{"scopes": "'{}'"}, scopes},
		{"an agent with no scope", "app_installation", agentRow, set{"scopes": "'{}'"}, scopes},
		{"a NULL scope", "app_installation", appRow, set{"scopes": "'{number_format:read,NULL}'"}, "?"},
		{"only a NULL scope", "app_installation", agentRow, set{"scopes": "'{NULL}'"}, "?"},
		{"a table of scopes", "app_installation", appRow, set{"scopes": "'{{number_format:read},{number_format:write}}'"}, scopes},
		{"an app with an agent_key", "app_installation", appRow, set{"agent_key": "'x'"}, keyed},
		{"an agent with an app_key", "app_installation", agentRow, set{"app_key": "'x1'"}, keyed},
		{"an app with neither key", "app_installation", appRow, set{"app_key": "NULL"}, keyed},
		{"an agent with neither key", "app_installation", agentRow, set{"agent_key": "NULL"}, keyed},
		{"an app with only an agent_key", "app_installation", appRow, set{"app_key": "NULL", "agent_key": "'x'"}, keyed},
		{"a 41-character app_key", "app_installation", appRow, set{"app_key": "'a' || repeat('b', 40)"}, ""},
		{"a 42-character app_key", "app_installation", appRow, set{"app_key": "'a' || repeat('b', 41)"}, "app_installation_app_key_check"},
		{"a 1-character app_key", "app_installation", appRow, set{"app_key": "'a'"}, "app_installation_app_key_check"},
		{"an app_key with a line break", "app_installation", appRow, set{"app_key": "E'ab\\n'"}, "app_installation_app_key_check"},
		{"a dotted app_key", "app_installation", appRow, set{"app_key": "'a.b'"}, "app_installation_app_key_check"},
		{"a 128-character agent_key", "app_installation", agentRow, set{"agent_key": "'a' || repeat('.', 127)"}, ""},
		{"a 129-character agent_key", "app_installation", agentRow, set{"agent_key": "'a' || repeat('.', 128)"}, "app_installation_agent_key_check"},
		{"an agent_key in capitals", "app_installation", agentRow, set{"agent_key": "'Triage'"}, "app_installation_agent_key_check"},
		{"a name of 100", "app_installation", appRow, set{"display_name": "repeat('é', 100)"}, ""},
		{"a name of 101", "app_installation", appRow, set{"display_name": "repeat('é', 101)"}, "app_installation_display_name_check"},
		{"an empty name", "app_installation", appRow, set{"display_name": "''"}, "app_installation_display_name_check"},
		{"an account of another kind", "app_installation", appRow, set{"principal_kind": "'user'"}, "app_installation_principal_kind_check"},
		{"an unknown state", "app_installation", appRow, set{"state": "'paused'"}, "app_installation_state_check"},
		{"a share of 1", "app_installation", appRow, set{"rate_limit_share": "1"}, ""},
		{"a share of 0.01", "app_installation", appRow, set{"rate_limit_share": "0.01"}, ""},
		{"a share of 0", "app_installation", appRow, set{"rate_limit_share": "0"}, "app_installation_rate_limit_share_check"},
		{"a share of 1.01", "app_installation", appRow, set{"rate_limit_share": "1.01"}, "app_installation_rate_limit_share_check"},
		{"version 0", "app_installation", appRow, set{"version": "0"}, "app_installation_version_check"},

		{"a 90-day key", "scoped_token", keyRow, nil, ""},
		{"a 91-day key", "scoped_token", keyRow, set{"expires_at": "now() + interval '91 days'"}, "scoped_token_lifetime_check"},
		{"a key of 2160 hours and a second", "scoped_token", keyRow, set{"expires_at": "now() + interval '2160 hours 1 second'"}, "scoped_token_lifetime_check"},
		{"a 31-byte hash", "scoped_token", keyRow, set{"token_hash": "substr(sha256('n'), 1, 31)"}, "scoped_token_token_hash_check"},
		{"a 33-byte hash", "scoped_token", keyRow, set{"token_hash": `sha256('n') || '\x00'`}, "scoped_token_token_hash_check"},
		{"another audience", "scoped_token", keyRow, set{"audience": "'support'"}, "scoped_token_audience_check"},
		{"a key with no scope", "scoped_token", keyRow, set{"scopes": "'{}'"}, keyScopes},
		{"a key with records:read", "scoped_token", keyRow, set{"scopes": "'{records:read}'"}, keyScopes},
		{"a key with a NULL scope", "scoped_token", keyRow, set{"scopes": "'{number_format:read,NULL}'"}, keyScopes},
	} {
		code, con := pgErrDetail(inRollback(super, row(c.table, c.base, c.set)))
		switch {
		case c.con == "" && code != "", c.con != "" && code != "23514", c.con != "" && c.con != "?" && con != c.con:
			t.Errorf("%s: %s on %q, want %q", c.what, code, con, c.con)
		}
	}
	if err := inRollback(super, row("scoped_token", keyRow, nil)); err != nil {
		t.Errorf("control, a valid key: %v", err)
	}
	if got := queryString(t, super, `SELECT concat_ws(' ', state, version, rate_limit_share, records_ever, principal_kind, created_at = updated_at)
		FROM app_installation WHERE id = $1`, appA); got != "enabled 1 0.50 f app t" {
		t.Errorf("an installation's defaults = %s", got)
	}
	if got := queryString(t, super, `SELECT string_agg(attrelid::regclass || '.' || attname, ',' ORDER BY 1) FROM (SELECT attrelid, attname FROM pg_attribute
		WHERE attrelid = ANY ($1::text[]::regclass[]) AND attnum > 0 AND NOT attisdropped AND NOT attnotnull ORDER BY attrelid::regclass::text, attname) a`, appTables()); got !=
		"app_installation.agent_key,app_installation.app_key,scoped_token.last_used_at,scoped_token.revoked_at" {
		t.Errorf("nullable columns = %s", got)
	}
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_constraint WHERE NOT convalidated AND conrelid = ANY ($1::text[]::regclass[])`,
		append(appTables(), "principals", "audit_log")); got != "0" {
		t.Errorf("%s constraints not validated", got)
	}
}

// One live installation per key and tenant; after uninstalling, a new one. An
// app and an agent may share a name.
func TestTICK1684OneLiveInstallationPerKey(t *testing.T) {
	_, app := appFixture(t)
	install(t, app, tenantA, uuid.NewString(), "app", "triage", nil, numberApp)
	for _, c := range []struct {
		kind, old, con   string
		appKey, agentKey any
		scopes           string
	}{
		{"app", appA, "app_installation_live_app_key", "numbers", nil, numberApp},
		{"agent", agentA, "app_installation_live_agent_key", nil, "triage", agentScope},
	} {
		id := uuid.NewString()
		if _, err := execIn(app, tenantA, insertAppAccount, tenantA, id); err != nil {
			t.Fatal(err)
		}
		add := func() error {
			return installed(app, tenantA, id, insertInstallation, tenantA, id, id, c.kind, c.appKey, c.agentKey, c.scopes)
		}
		for _, state := range []string{"enabled", "disabled"} {
			if err := installed(app, tenantA, c.old, "UPDATE app_installation SET state = $2, version = version + 1 WHERE id = $1", c.old, state); err != nil {
				t.Fatal(err)
			}
			if code, con := pgErrDetail(add()); code != "23505" || con != c.con {
				t.Errorf("a second %s while the first is %s: %s on %q, want 23505 on %s", c.kind, state, code, con, c.con)
			}
		}
		if err := installed(app, tenantA, c.old, "UPDATE app_installation SET state = 'uninstalled', version = version + 1 WHERE id = $1", c.old); err != nil {
			t.Fatal(err)
		}
		if err := add(); err != nil {
			t.Errorf("a second %s after uninstalling the first: %v", c.kind, err)
		}
	}
	_, err := execIn(app, tenantA, insertInstallation, tenantA, uuid.NewString(), appA, "app", "third", nil, numberApp)
	if code, con := pgErrDetail(err); code != "23505" || con != "app_installation_principal_key" {
		t.Errorf("a second installation of one account: %s on %q, want 23505", code, con)
	}
	_, err = execIn(app, tenantA, insertKey, tenantA, appA, appA, "key")
	if code, con := pgErrDetail(err); code != "23505" || con != "scoped_token_token_hash_key" {
		t.Errorf("the same hash twice: %s on %q, want 23505", code, con)
	}
}

// ADR-026 D4a: records_ever is set with the first records:* scope and stays,
// whoever writes.
func TestTICK1684RecordsEver(t *testing.T) {
	super, app := appFixture(t)
	ever := func(id string) string {
		return queryString(t, super, "SELECT records_ever::text FROM app_installation WHERE id = $1", id)
	}
	if got := ever(appA) + ever(agentA); got != "falsetrue" {
		t.Errorf("records_ever of an app and an agent = %s, want false and true", got)
	}
	if err := installed(app, tenantA, agentA, "UPDATE app_installation SET scopes = '{entity_type:read}', version = version + 1 WHERE id = $1", agentA); err != nil {
		t.Fatal(err)
	}
	if got := ever(agentA); got != "true" {
		t.Errorf("records_ever after the scope is removed = %s, want true", got)
	}
	const reset = "UPDATE app_installation SET records_ever = false WHERE id = '" + agentA + "'"
	wantSQLState(t, "the superuser sets records_ever back", inRollback(super, reset), "42501")
	err := rolledBack(t, super, func(tx pgx.Tx) error {
		// FORCE lifted, so the refusal is the trigger's and not an empty UPDATE.
		for _, q := range []string{"SET LOCAL ROLE nava_migrator", "ALTER TABLE app_installation NO FORCE ROW LEVEL SECURITY"} {
			if _, err := tx.Exec(t.Context(), q); err != nil {
				t.Fatal(err)
			}
		}
		_, err := tx.Exec(t.Context(), reset)
		return err
	})
	wantSQLState(t, "the table owner sets records_ever back", err, "42501")
	// An agent that gains the scope later.
	id := uuid.NewString()
	install(t, app, tenantA, id, "agent", nil, "later", "{entity_type:read}")
	before := ever(id)
	if err := installed(app, tenantA, id, "UPDATE app_installation SET scopes = '{records:read}', version = version + 1 WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if got := before + ever(id); got != "falsetrue" {
		t.Errorf("records_ever before and after the scope is added = %s, want false and true", got)
	}
	// Without the trigger the CHECK still holds.
	err = rolledBack(t, super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "ALTER TABLE app_installation DISABLE TRIGGER app_installation_guard"); err != nil {
			t.Fatal(err)
		}
		_, err := tx.Exec(t.Context(), "UPDATE app_installation SET records_ever = false WHERE id = $1", id)
		return err
	})
	if code, con := pgErrDetail(err); code != "23514" || con != "app_installation_records_ever_check" {
		t.Errorf("records:read with records_ever false, no trigger: %s on %q, want 23514", code, con)
	}
}

// Uninstalling and revoking are final.
func TestTICK1684FinalStates(t *testing.T) {
	super, app := appFixture(t)
	if err := installed(app, tenantA, appA, "UPDATE app_installation SET state = 'uninstalled', version = version + 1 WHERE id = $1", appA); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"enabled", "disabled"} {
		wantSQLState(t, "uninstalled back to "+state, installed(app, tenantA, appA, "UPDATE app_installation SET state = $2 WHERE id = $1", appA, state), "42501")
	}
	if err := installed(app, tenantA, appA, "UPDATE app_installation SET state = 'uninstalled', display_name = 'Old', version = version + 1 WHERE id = $1", appA); err != nil {
		t.Errorf("rename an uninstalled app: %v", err)
	}
	if n, err := execIn(app, tenantA, "UPDATE scoped_token SET revoked_at = now(), last_used_at = now()"); err != nil || n != 1 {
		t.Fatalf("revoke: %d rows, %v", n, err)
	}
	for _, v := range []string{"NULL", "now() + interval '1 day'"} {
		_, err := execIn(app, tenantA, "UPDATE scoped_token SET revoked_at = "+v)
		wantSQLState(t, "revoked_at to "+v, err, "42501")
	}
	if n, err := execIn(app, tenantA, "UPDATE scoped_token SET expires_at = now(), revoked_at = revoked_at"); err != nil || n != 1 {
		t.Errorf("shorten a revoked key: %d rows, %v; want 1, nil", n, err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM scoped_token WHERE tenant_id = $1 AND revoked_at IS NULL", tenantB); got != "1" {
		t.Errorf("B's live keys = %s, want 1", got)
	}
}

// RFC-048 section 6: rotation shortens a key's expires_at, and nothing makes it
// later, for any role. So an expired key stays expired.
func TestTICK1684KeyExpiryNeverLater(t *testing.T) {
	super, app := appFixture(t)
	const later = "scoped_token.expires_at: a key's expiry never moves later"
	expiry := func() string {
		return queryString(t, super, "SELECT string_agg(expires_at::text, ',' ORDER BY tenant_id) FROM scoped_token")
	}
	refused := func(state string) {
		t.Helper()
		before := expiry()
		for _, set := range []string{
			"expires_at = expires_at + interval '1 microsecond'", "expires_at = created_at + interval '2160 hours'",
			"expires_at = expires_at + interval '1 second', revoked_at = now()",
		} {
			for role, conn := range map[string]*pgx.Conn{"nava_app": app, "the superuser": super} {
				_, err := execIn(conn, tenantA, "UPDATE scoped_token SET "+set+" WHERE tenant_id = $1", tenantA)
				wantSQLState(t, state+", "+role+": "+set, err, "42501")
				if err != nil && !strings.Contains(err.Error(), later) {
					t.Errorf("%s, %s: %s: %v, want the guard's refusal", state, role, set, err)
				}
			}
		}
		_, err := execIn(app, tenantA, insertKey+" ON CONFLICT (tenant_id, token_hash) DO UPDATE SET expires_at = scoped_token.expires_at + interval '1 second'",
			tenantA, appA, appA, "key")
		wantSQLState(t, state+": a later expiry by upsert", err, "42501")
		if got := expiry(); got != before {
			t.Errorf("%s: expiries = %s, want %s", state, got, before)
		}
	}
	allowed := func(what, set string) {
		t.Helper()
		if n, err := execIn(app, tenantA, "UPDATE scoped_token SET "+set); err != nil || n != 1 {
			t.Errorf("%s: %d rows, %v; want 1, nil", what, n, err)
		}
	}
	allowed("shorten a live key to the overlap", "expires_at = now() + interval '24 hours'")
	refused("a live key")
	allowed("the same expiry again", "expires_at = expires_at, last_used_at = now()")
	allowed("end a live key now", "expires_at = now() - interval '1 second'")
	refused("an expired key")
	allowed("shorten an expired key", "expires_at = expires_at - interval '1 hour'")
	allowed("revoke an expired key", "revoked_at = now()")
	_, err := execIn(app, tenantA, "UPDATE scoped_token SET expires_at = now() + interval '1 day'")
	wantSQLState(t, "a revoked key: a later expiry", err, "42501")
}

// ADR-025 D15, I4: no installation is written without an entry about it in the
// same transaction. A key needs none of its own.
func TestTICK1684AuditAtCommit(t *testing.T) {
	_, app := appFixture(t)
	id := uuid.NewString()
	if _, err := execIn(app, tenantA, insertAppAccount, tenantA, id); err != nil {
		t.Fatal(err)
	}
	add := []any{tenantA, id, id, "app", "audited", nil, numberApp}
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{insertInstallation, add},
		{"UPDATE app_installation SET display_name = 'New' WHERE id = $1", []any{id}},
		{"UPDATE app_installation SET scopes = '{number_format:read}' WHERE id = $1", []any{id}},
		{"UPDATE app_installation SET state = 'disabled' WHERE id = $1", []any{id}},
		{"UPDATE app_installation SET rate_limit_share = 0.2 WHERE id = $1", []any{id}},
		{"UPDATE app_installation SET version = version + 1 WHERE id = $1", []any{id}},
		{"UPDATE app_installation SET updated_at = now() WHERE id = $1", []any{id}},
	} {
		_, bare := execIn(app, tenantA, c.sql, c.args...)
		for what, err := range map[string]error{"with no entry": bare, "with another installation's entry": installed(app, tenantA, appA, c.sql, c.args...)} {
			if code, con := pgErrDetail(err); code != "23514" || con != "app_installation_audit_commit_check" {
				t.Errorf("%s %s: %s on %q, want 23514 on app_installation_audit_commit_check", c.sql, what, code, con)
			}
		}
		if err := installed(app, tenantA, id, c.sql, c.args...); err != nil {
			t.Fatalf("%s with its entry: %v", c.sql, err)
		}
	}
}

// ADR-025 D1: only an app account and an outside user have no Keycloak id. As
// the superuser, so only the constraints decide.
func TestTICK1684KeycloakIDByKind(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	for kind, none := range map[string]bool{"app": true, "external": true, "user": false, "integration": false} {
		for _, kc := range []any{nil, "kc-" + kind} {
			err := inRollback(super, insertKind, tenantA, kind, kc)
			if ok := (kc == nil) == none; ok != (err == nil) {
				t.Errorf("kind %s, Keycloak id %v: %v, want accepted %v", kind, kc, err, ok)
			} else if _, con := pgErrDetail(err); !ok && con != "principals_external_keycloak_check" {
				t.Errorf("kind %s, Keycloak id %v: refused by %q", kind, kc, con)
			}
		}
	}
}

// nava_app creates accounts of kind app only, and changes staff never. The
// deleted_at right covers the table, so it reaches outside users too.
func TestTICK1684AppWritesOnlyAppAccounts(t *testing.T) {
	super, app := appFixture(t)
	exec(t, super, insertOutside, tenantA, outsideA)
	for _, kind := range []string{"user", "integration", "external"} {
		_, err := execIn(app, tenantA, "INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, gen_random_uuid(), $2, true, now())", tenantA, kind)
		wantRLSRefusal(t, "nava_app inserts kind "+kind, err)
	}
	const remove = "UPDATE principals SET enabled = false, deleted_at = now() WHERE id = $1"
	for id, want := range map[string]int64{appA: 1, outsideA: 1, tenantA: 0, appB: 0} {
		if n, err := execIn(app, tenantA, remove, id); err != nil || n != want {
			t.Errorf("remove %s: %d rows, %v; want %d, nil", id, n, err, want)
		}
	}
	if got := columnGrants(t, super, []string{"principals"}); !strings.Contains(got, "nava_app principals INSERT display_name,enabled,id,kind,synced_at,tenant_id\n") ||
		!strings.Contains(got, "nava_app principals UPDATE deleted_at,display_name,email,enabled\n") {
		t.Errorf("nava_app's writes on principals:\n%s", got)
	}
}

// CI-P7, database half: group sync sees no app account and can't change or
// create one, and nobody can put one in a group or an org unit.
func TestTICK1684GroupSyncAndMemberships(t *testing.T) {
	super, _ := appFixture(t)
	sync := asRole(t, "nava_groupsync")
	if got := strings.Join(principalIDs(t, sync, tenantA), ","); got != tenantA {
		t.Errorf("nava_groupsync sees %s, want A's member of staff only", got)
	}
	if n, err := execIn(sync, tenantA, "UPDATE principals SET enabled = false, deleted_at = now() WHERE id <> $1", tenantA); err != nil || n != 0 {
		t.Errorf("nava_groupsync disables app accounts: %d rows, %v; want 0, nil", n, err)
	}
	_, err := execIn(sync, tenantA, insertKind, tenantA, "app", nil)
	wantRLSRefusal(t, "nava_groupsync inserts an app account", err)
	for _, sql := range []string{
		"INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $1, $2)",
		"INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id, is_primary) VALUES ($1, $1, $2, false)",
	} {
		for _, role := range manifest(t).RoleNames() {
			if len(manifest(t).Roles[role].Schemas["public"]) == 0 {
				continue // it does not even see the table
			}
			_, err := asRoleIn(t, super, role, tenantA, sql, tenantA, appA)
			wantSQLState(t, role+": "+sql, err, "42501")
		}
	}
	// The policy itself, for a writer that can see the account.
	for table, sql := range map[string]string{
		"group_members":    "INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $1, $2)",
		"org_unit_members": "INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id, is_primary) VALUES ($1, $1, $2, false)",
	} {
		err := rolledBack(t, super, func(tx pgx.Tx) error {
			for _, q := range []string{"CREATE POLICY see_all ON principals FOR SELECT TO nava_groupsync USING (true)",
				"SELECT set_config('app.tenant_id', '" + tenantA + "', true)", "SET LOCAL ROLE nava_groupsync"} {
				if _, err := tx.Exec(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			_, err := tx.Exec(t.Context(), sql, tenantA, appA)
			return err
		})
		if sqlState(err) != "42501" || !strings.Contains(err.Error(), `policy for table "`+table+`"`) {
			t.Errorf("%s, by a writer that sees the account: %v, want the policy's refusal", table, err)
		}
	}
}

// E4-T1, database half: an access rule can't name an app or an agent, in
// member_of, in a column test or in a mask.
func TestTICK1684AccessRuleCannotNameAnApp(t *testing.T) {
	migratedPlatform(t)
	super, app := superNava(t), asRole(t, "nava_app")
	seedTenants(t, super, []string{tenantA}, nil)
	seedACL(t, super, tenantA)
	install(t, app, tenantA, appA, "app", "numbers", nil, numberApp)
	install(t, app, tenantA, agentA, "agent", nil, "triage", agentScope)
	version := 10
	for _, id := range []string{appA, agentA} {
		for _, c := range []struct {
			name         string
			rules, masks string
			want         aclDetail
		}{
			{"member_of", doc2(nil, []any{policy("p", map[string]any{"member_of": map[string]any{"users": []string{tenantA, id}}})}), `[]`,
				aclDetail{"rules", "foreign_id", "/policies/0/when/member_of/users/1"}},
			{"assignee_id", doc2(nil, []any{policy("p", map[string]any{"cmp": map[string]any{"column": "assignee_id", "op": "in", "values": []string{tenantA, id}}})}), `[]`,
				aclDetail{"rules", "foreign_id", "/policies/0/when/cmp/values/1"}},
			{"a mask", `[]`, `[{"field": "f", "read": {"users": ["` + id + `"]}, "write": {}}]`, aclDetail{"masks", "foreign_id", "/0/read/users/0"}},
		} {
			version++
			_, err := execIn(app, tenantA, insertACLShape, tenantA, version, c.rules, c.masks)
			if pe := refusal(t, c.name, err); pe != nil {
				if d := detailOf(t, c.name, pe); d != c.want {
					t.Errorf("%s naming %s: DETAIL %+v, want %+v", c.name, id, d, c.want)
				}
			}
		}
	}
	if _, err := execIn(app, tenantA, insertACLShape, tenantA, 100, doc2(nil, []any{
		policy("p", map[string]any{"member_of": map[string]any{"users": []string{tenantA}}})}),
		`[{"field": "f", "read": {"users": ["`+tenantA+`"]}, "write": {}}]`); err != nil {
		t.Errorf("the same rule and mask with a person: %v", err)
	}
}

// ADR-011-A1 A1-1: the database draws a tenant's address label, and nobody
// chooses or changes one.
func TestTICK1684AddressLabel(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, addressLabelMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	migrateAll(t, m)
	seedTenants(t, super, nil, []string{tenantC})
	if got := queryString(t, super, `SELECT count(DISTINCT address_label) || '/' || bool_and(address_label ~ '^t[0-9a-f]{20}$') FROM tenants`); got != "3/true" {
		t.Errorf("labels = %s, want 3 distinct and well formed, of old and new tenants", got)
	}
	if got := queryString(t, super, `SELECT string_agg(pg_get_constraintdef(oid), '; ' ORDER BY conname) FROM pg_constraint
		WHERE conrelid = 'tenants'::regclass AND conname LIKE '%address_label%'`); got !=
		"CHECK ((address_label ~ '^t[0-9a-f]{20}$'::text)); UNIQUE (address_label); UNIQUE (id, address_label)" {
		t.Errorf("constraints = %s", got)
	}
	var lines []string
	for _, l := range strings.Split(columnGrants(t, super, []string{"tenants"}), "\n") {
		if strings.Contains(l, "address_label") {
			lines = append(lines, strings.Join(strings.Fields(l)[:3], " "))
		}
	}
	if got := strings.Join(lines, ","); got != "nava_app tenants SELECT" {
		t.Errorf("rights on address_label = %s, want nava_app SELECT alone", got)
	}
	for _, role := range []string{"nava_app", "nava_onboard", "nava_worker"} {
		_, err := execIn(asRole(t, role), tenantA, "UPDATE tenants SET address_label = 't00000000000000000000' WHERE id = $1", tenantA)
		wantSQLState(t, role+" changes a label", err, "42501")
	}
	// platform-entry: refused (42501)
	_, err := execIn(asRole(t, "nava_onboard"), tenantA, "INSERT INTO tenants (id, state, address_label) VALUES (gen_random_uuid(), 'provisioning', 't00000000000000000000')")
	wantSQLState(t, "nava_onboard chooses a label", err, "42501")
	if got := queryString(t, asRole(t, "nava_app"), "SELECT count(address_label)::text FROM tenants"); got != "0" {
		t.Errorf("nava_app with no tenant reads %s labels", got)
	}
}

// The index set, and that it serves ADR-025 D5's lookup, the key list, the
// install check and the worker's check.
func TestTICK1684Indexes(t *testing.T) {
	super, _ := appFixture(t)
	if got := queryString(t, super, `SELECT string_agg(pg_get_indexdef(indexrelid), E'\n' ORDER BY indexrelid::regclass::text COLLATE "C")
		FROM pg_index WHERE indrelid = ANY ($1::text[]::regclass[])`, appTables()); got != strings.Join([]string{
		"CREATE UNIQUE INDEX app_installation_id_agent_key_key ON public.app_installation USING btree (tenant_id, id, agent_key)", // TICK-1980
		"CREATE UNIQUE INDEX app_installation_id_principal_kind_key ON public.app_installation USING btree (tenant_id, id, principal_id, kind)",
		"CREATE UNIQUE INDEX app_installation_live_agent_key ON public.app_installation USING btree (tenant_id, agent_key) WHERE (state <> 'uninstalled'::text)",
		"CREATE UNIQUE INDEX app_installation_live_app_key ON public.app_installation USING btree (tenant_id, app_key) WHERE (state <> 'uninstalled'::text)",
		"CREATE UNIQUE INDEX app_installation_pkey ON public.app_installation USING btree (tenant_id, id)",
		"CREATE UNIQUE INDEX app_installation_principal_key ON public.app_installation USING btree (tenant_id, principal_id)",
		"CREATE INDEX scoped_token_expires_at ON public.scoped_token USING btree (expires_at)",
		"CREATE INDEX scoped_token_installation ON public.scoped_token USING btree (tenant_id, installation_id)",
		"CREATE UNIQUE INDEX scoped_token_pkey ON public.scoped_token USING btree (tenant_id, id)",
		"CREATE UNIQUE INDEX scoped_token_token_hash_key ON public.scoped_token USING btree (tenant_id, token_hash)",
	}, "\n") {
		t.Errorf("indexes:\n%s", got)
	}
	for _, c := range []struct{ role, sql string }{
		{"nava_app", `SELECT t.id FROM scoped_token t JOIN app_installation i ON i.tenant_id = t.tenant_id AND i.id = t.installation_id
			JOIN principals p ON p.tenant_id = t.tenant_id AND p.id = t.principal_id JOIN tenants n ON n.id = t.tenant_id
			WHERE t.tenant_id = '` + tenantA + `' AND t.token_hash = sha256('key') AND t.revoked_at IS NULL AND t.expires_at > now()
			AND i.state = 'enabled' AND p.enabled AND p.deleted_at IS NULL AND n.state = 'active'`},
		{"nava_app", "SELECT id FROM scoped_token WHERE tenant_id = '" + tenantA + "' AND installation_id = '" + appA + "'"},
		{"nava_app", "SELECT id FROM app_installation WHERE tenant_id = '" + tenantA + "' AND app_key = 'numbers' AND state <> 'uninstalled'"},
		{"nava_worker", "SELECT state FROM app_installation WHERE tenant_id = '" + tenantA + "' AND id = '" + agentA + "'"},
	} {
		var plan string
		if err := inTenantTx(asRole(t, c.role), tenantA, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
				return err
			}
			rows, err := tx.Query(t.Context(), "EXPLAIN (COSTS OFF) "+c.sql)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			plan = strings.Join(lines, "\n")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plan, "Index Cond: ") || strings.Contains(plan, "Seq Scan") {
			t.Errorf("%s: %s\n%s", c.role, c.sql, plan)
		}
	}
}

// The gate reports each policy of this story, and each it narrowed, when it is
// dropped or goes back to its older form.
func TestTICK1684GatePinsThePolicies(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	const tenant = "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	member := func(table string) string {
		return "(" + tenant + " AND EXISTS (SELECT 1 FROM principals p WHERE p.tenant_id = " + table + ".tenant_id AND p.id = " + table + ".principal_id AND p.kind <> 'external'))"
	}
	for _, c := range []struct{ policy, ddl string }{
		{"principals_groupsync_select", "ALTER POLICY principals_groupsync_select ON principals USING (" + tenant + " AND kind <> 'external')"},
		{"principals_insert", "ALTER POLICY principals_insert ON principals WITH CHECK (" + tenant + " AND kind <> 'external')"},
		{"principals_update", "ALTER POLICY principals_update ON principals USING (" + tenant + " AND kind <> 'external')"},
		{"group_members_insert", "ALTER POLICY group_members_insert ON group_members WITH CHECK " + member("group_members")},
		{"org_unit_members_insert", "ALTER POLICY org_unit_members_insert ON org_unit_members WITH CHECK " + member("org_unit_members")},
		{"principals_app_insert", "ALTER POLICY principals_app_insert ON principals WITH CHECK (" + tenant + ")"},
		{"principals_app_insert", "DROP POLICY principals_app_insert ON principals"},
		{"principals_app_update", "ALTER POLICY principals_app_update ON principals USING (" + tenant + ")"},
		{"principals_app_update", "DROP POLICY principals_app_update ON principals"},
		{"app_installation_select", "ALTER POLICY app_installation_select ON app_installation USING (true)"},
		{"scoped_token_select", "ALTER POLICY scoped_token_select ON scoped_token USING (true)"},
	} {
		if err := rolledBack(t, super, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), c.ddl); err != nil {
				return err
			}
			problems, _, err := catalog.PolicyProblems(t.Context(), tx)
			if err == nil && (len(problems) != 1 || !strings.Contains(problems[0], c.policy)) {
				t.Errorf("%s: problems = %q, want one naming %s", c.ddl, problems, c.policy)
			}
			return err
		}); err != nil {
			t.Fatalf("%s: %v", c.ddl, err)
		}
	}
}

// Down refuses while an app account or its audit entry exists and changes
// nothing; without them it restores the schema of before; and up again.
func TestTICK1684UpgradeAndDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, addressLabelMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	exec(t, super, insertOutside, tenantA, outsideA)
	// Validation and the grants of the manifest are not the migrations' to undo.
	schema := func() string {
		return queryString(t, super, `SELECT string_agg(x, E'\n' ORDER BY x COLLATE "C") FROM (
			SELECT concat_ws(' ', 'relation', relname, relkind, relrowsecurity, relforcerowsecurity) AS x FROM pg_class WHERE relnamespace = 'public'::regnamespace
			UNION ALL SELECT concat_ws(' ', 'column', attrelid::regclass, attname, attnotnull) FROM pg_attribute a JOIN pg_class c ON c.oid = attrelid
			  WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p') AND attnum > 0 AND NOT attisdropped
			UNION ALL SELECT concat_ws(' ', 'constraint', conrelid::regclass, conname, replace(pg_get_constraintdef(oid), ' NOT VALID', '')) FROM pg_constraint WHERE connamespace = 'public'::regnamespace
			UNION ALL SELECT concat_ws(' ', 'policy', tablename, policyname, roles, cmd, qual, with_check) FROM pg_policies WHERE schemaname = 'public'
			UNION ALL SELECT concat_ws(' ', 'trigger', tgname, tgrelid::regclass) FROM pg_trigger WHERE NOT tgisinternal
			UNION ALL SELECT concat_ws(' ', 'function', proname, md5(replace(prosrc, E'\r', ''))) FROM pg_proc WHERE pronamespace = 'public'::regnamespace) s`)
	}
	old := schema()
	// Later migrations stay out: the refused downs would undo them first.
	if _, err := migrateFS(t, m, migrationsThrough(t, appTablesLastMigration)); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	upgraded := schema()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	app := asRole(t, "nava_app")
	refused := func(what, message string) {
		t.Helper()
		if _, err := p.DownTo(t.Context(), appTablesBefore); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("down with %s: %v, want %q", what, err, message)
		}
	}
	if _, err := execIn(app, tenantA, insertAppAccount, tenantA, appA); err != nil {
		t.Fatal(err)
	}
	refused("an app account", "principals has app rows")
	if err := installed(app, tenantA, appA, insertInstallation, tenantA, appA, appA, "app", "numbers", nil, numberApp); err != nil {
		t.Fatal(err)
	}
	refused("an installation", "principals has app rows")
	if got := schema(); got != upgraded {
		t.Errorf("schema after the refused downs:\n%s\nwant\n%s", got, upgraded)
	}
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "DELETE FROM app_installation")
	exec(t, super, "DELETE FROM principals WHERE kind = 'app'")
	exec(t, super, "RESET session_replication_role")
	refused("an audit entry", "audit_log has app_installation rows")
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'app_installation'")
	if _, err := p.DownTo(t.Context(), appTablesBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := schema(); got != old {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if _, err := p.UpTo(t.Context(), appTablesLast); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}
