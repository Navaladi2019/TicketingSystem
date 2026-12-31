//go:build integration

package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
)

// TICK-1639 (P17-14a; ADR-017 D11, D13; E3-2, E3-5, E3-6, E3-8): company
// connections and sign-ins under way. Their grants, isolation and purge are in
// portal_tables_test.go, whose fixture has a row of each at tenants A and B
// with the tenant's id: the connection is customer A's, enabled.

const customerB = "0c000000-0000-4000-8000-0000000000c2" // a second customer of tenant A

func connectionFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	super := portalFixture(t)
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Second')", tenantA, customerB)
	exec(t, super, "RESET session_replication_role")
	return super
}

// CI-X20, CI-X25 and CI-X28, database part: the rules hold whoever writes.
func TestTICK1639ConnectionChecks(t *testing.T) {
	super := connectionFixture(t)
	const own = "NULL"
	insert := func(customer, issuer, rest, values string) string {
		return "INSERT INTO external_connection (tenant_id, id, label, client_id, customer_id, issuer" + rest +
			") VALUES ($1, gen_random_uuid(), 'L', 'nava', " + customer + ", '" + issuer + "'" + values + ")"
	}
	first, second := "'"+tenantA+"'", "'"+customerB+"'"
	const url = "https://other.test"
	for _, c := range []struct{ what, sql, con string }{
		{"a customer's", insert(second, url, "", ""), ""},
		{"the tenant's own", insert(own, url, ", listed, admits_new_people", ", true, false"), ""},
		{"company sign-in only", insert(second, url, ", sso_only", ", true"), ""},
		{"listed with a customer", insert(second, url, ", listed", ", true"), "external_connection_listed_check"},
		{"own, admits unanswered", insert(own, url, "", ""), "external_connection_admits_check"},
		{"a customer's, admits answered", insert(second, url, ", admits_new_people", ", false"), "external_connection_admits_check"},
		{"own, company sign-in only", insert(own, url, ", admits_new_people, sso_only", ", false, true"), "external_connection_sso_only_check"},
		{"a second enabled one", insert(first, url, "", ""), "external_connection_one_enabled"},
		{"a second, disabled", insert(first, url, ", enabled", ", false"), ""},
		{"the same key", insert(first, "https://idp.acme.test", ", enabled", ", false"), "external_connection_same_key"},
		{"another tenant's customer", insert("'"+tenantB+"'", url, "", ""), "external_connection_customer_fkey"},
		{"an empty issuer", insert(second, "", "", ""), "external_connection_issuer_check"},
		{"an issuer too long", insert(second, "https://"+strings.Repeat("a", 493), "", ""), "external_connection_issuer_check"},
		{"a secret for a name", insert(second, url, ", client_secret_ref", ", 'S3cret/Value'"), "external_connection_client_secret_ref_check"},
		{"a name with a line break", insert(second, url, ", client_secret_ref", ", E'name\\n'"), "external_connection_client_secret_ref_check"},
		{"a label too long", "UPDATE external_connection SET label = repeat('x', 61) WHERE tenant_id = $1", "external_connection_label_check"},
		{"an empty label", "UPDATE external_connection SET label = '' WHERE tenant_id = $1", "external_connection_label_check"},
		{"an empty client id", "UPDATE external_connection SET client_id = '' WHERE tenant_id = $1", "external_connection_client_id_check"},
		{"version 0", "UPDATE external_connection SET version = 0 WHERE tenant_id = $1", "external_connection_version_check"},
		{"a connection someone uses is deleted", "DELETE FROM external_connection WHERE tenant_id = $1", "external_login_state_connection_fkey"},
	} {
		// As the superuser with no triggers but the constraints', so an audit
		// entry is not asked for before the statement's own refusal.
		err := inRollback(super, c.sql, tenantA)
		if _, con := pgErrDetail(err); con != c.con || (c.con == "" && err != nil) {
			t.Errorf("%s: %v (constraint %q), want %q", c.what, err, con, c.con)
		}
	}
	// NULLS NOT DISTINCT: a tenant's own connection has a key too.
	const twice = `INSERT INTO external_connection (tenant_id, id, label, issuer, client_id, admits_new_people)
		SELECT $1, gen_random_uuid(), 'L', 'https://own.test', 'nava', false FROM generate_series(1, 2)`
	if _, con := pgErrDetail(inRollback(super, twice, tenantA)); con != "external_connection_same_key" {
		t.Errorf("one key twice with no customer: constraint %q, want external_connection_same_key", con)
	}
}

func TestTICK1639LoginStateChecks(t *testing.T) {
	super := connectionFixture(t)
	portal := asRole(t, "nava_portal")
	const insert = `INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, expires_at)
		VALUES ($1, $2::text::bytea, $3, $4::text::bytea, 'n', 'v', now() + $5::text::interval)`
	hash := func(c string) string { return `\x` + strings.Repeat(c, 32) }
	for _, c := range []struct{ what, state, connection, browser, life, con string }{
		{"ten minutes", hash("01"), tenantA, hash("02"), "10 minutes", ""},
		{"longer", hash("03"), tenantA, hash("02"), "10 minutes 1 microsecond", "external_login_state_length_check"},
		{"a short state", `\x01`, tenantA, hash("02"), "1 minute", "external_login_state_state_hash_check"},
		{"a short browser hash", hash("04"), tenantA, `\x02`, "1 minute", "external_login_state_browser_hash_check"},
		{"another tenant's connection", hash("05"), tenantB, hash("02"), "1 minute", "external_login_state_connection_fkey"},
	} {
		n, err := execIn(portal, tenantA, insert, tenantA, c.state, c.connection, c.browser, c.life)
		if _, con := pgErrDetail(err); con != c.con || (c.con == "" && (err != nil || n != 1)) {
			t.Errorf("%s: %d rows, %v (constraint %q), want %q", c.what, n, err, con, c.con)
		}
	}
	for _, q := range []string{
		`INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, created_at, expires_at)
			VALUES ($1, sha256('x'), $1, sha256('b'), 'n', 'v', now() + interval '1 year', now() + interval '1 year')`,
		"UPDATE external_login_state SET expires_at = now() WHERE tenant_id = $1",
		"UPDATE external_login_state SET connection_id = $1 WHERE tenant_id = $1",
		"DELETE FROM external_login_state WHERE tenant_id = $1",
		"UPDATE external_connection SET enabled = false WHERE tenant_id = $1",
	} {
		_, err := execIn(portal, tenantA, q, tenantA)
		wantSQLState(t, "nava_portal: "+q, err, "42501")
	}
	// The conditional update that uses a state up works once.
	const use = "UPDATE external_login_state SET used_at = now() WHERE tenant_id = $1 AND state_hash = sha256('state') AND used_at IS NULL AND expires_at > now()"
	for i, want := range []int64{1, 0} {
		if n, err := execIn(portal, tenantA, use, tenantA); err != nil || n != want {
			t.Errorf("use %d of one state: %d rows, %v; want %d", i+1, n, err, want)
		}
	}
	_ = super
}

// What each role is refused on a connection of its own tenant. nava_app never
// reads the issuer, client id or secret reference (CI-X9); nobody deletes a
// connection or moves it.
func TestTICK1639ConnectionReach(t *testing.T) {
	connectionFixture(t)
	for role, statements := range map[string][]string{
		"nava_app": {
			"SELECT * FROM external_connection", "SELECT issuer FROM external_connection", "SELECT client_id FROM external_connection",
			"SELECT client_secret_ref FROM external_connection", "SELECT version FROM external_connection",
			"SELECT id FROM external_connection WHERE issuer LIKE 'https%'",
			"UPDATE external_connection SET enabled = true", "SELECT nonce FROM external_login_state",
		},
		"nava_onboard": {
			"DELETE FROM external_connection", "UPDATE external_connection SET tenant_id = tenant_id", "UPDATE external_connection SET id = id",
			"UPDATE external_connection SET customer_id = NULL", "UPDATE external_connection SET created_at = now()",
			"SELECT subject FROM external_identity", "SELECT id FROM external_identity", "SELECT email_domain FROM external_identity",
			"UPDATE external_identity SET connection_id = NULL", "SELECT nonce FROM external_login_state", "SELECT id FROM external_customer",
		},
		"nava_worker": {"SELECT id FROM external_connection", "SELECT nonce FROM external_login_state"},
	} {
		c := asRole(t, role)
		for _, q := range statements {
			_, err := execIn(c, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}
}

// Audit: no connection is made or changed without an entry of its own in the
// same transaction. nava_onboard writes and reads entries of this subject for
// its transaction's active tenant only, and of no other subject.
func TestTICK1639AuditAtCommit(t *testing.T) {
	super := connectionFixture(t)
	onboard := asRole(t, "nava_onboard")
	id := uuid.NewString()
	const entry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'update', $2, $3, 'operator:x', 'system', sha256('x'))`
	write := func(sql, subject, about string) error {
		return inTenantTx(onboard, tenantA, func(tx pgx.Tx) error {
			if subject != "" {
				if _, err := tx.Exec(t.Context(), entry, tenantA, subject, about); err != nil {
					return err
				}
			}
			_, err := tx.Exec(t.Context(), sql, tenantA, id)
			return err
		})
	}
	columns := []string{
		"label = 'New'", "issuer = 'https://new.test'", "client_id = 'new'", "client_secret_ref = 'new'", "listed = true",
		"enabled = false", "admits_new_people = false", "version = version + 1", "sso_only = false",
	}
	statements := []string{`INSERT INTO external_connection (tenant_id, id, label, issuer, client_id, admits_new_people)
		VALUES ($1, $2, 'Own', 'https://own.test', 'nava', true)`}
	for _, c := range columns {
		statements = append(statements, "UPDATE external_connection SET "+c+" WHERE tenant_id = $1 AND id = $2")
	}
	for _, sql := range statements {
		for what, about := range map[string]string{"with no entry": "", "with another connection's entry": tenantA} {
			subject := ""
			if about != "" {
				subject = "external_connection"
			}
			if code, con := pgErrDetail(write(sql, subject, about)); code != "23514" || con != "external_connection_audit_commit_check" {
				t.Errorf("%s %s: %s on %q, want 23514 on external_connection_audit_commit_check", sql, what, code, con)
			}
		}
		if err := write(sql, "external_connection", id); err != nil {
			t.Fatalf("%s with its entry: %v", sql, err)
		}
	}
	for _, c := range []struct{ tenant, subject string }{{tenantB, "external_connection"}, {tenantA, "external_customer"}, {tenantA, "record"}} {
		_, err := execIn(onboard, tenantA, entry, c.tenant, c.subject, id)
		wantSQLState(t, "nava_onboard writes a "+c.subject+" entry for "+c.tenant, err, "42501")
	}
	if n, err := execIn(asRole(t, "nava_app"), tenantA, entry, tenantA, "external_customer", customerB); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	var subjects string
	if err := inTenantTx(onboard, tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT string_agg(DISTINCT subject_type, ',') FROM audit_log").Scan(&subjects)
	}); err != nil || subjects != "external_connection" {
		t.Errorf("nava_onboard reads entries of %q, %v; want external_connection only", subjects, err)
	}
	if n := count(t, super, "external_connection"); n != 3 {
		t.Errorf("%d connections, want the fixture's two and the one written", n)
	}
}

// The query that asks whether anyone has signed in through a connection finds
// the connection through its index.
func TestTICK1639UsedConnectionIndex(t *testing.T) {
	connectionFixture(t)
	var plan string
	if err := inTenantTx(asRole(t, "nava_onboard"), tenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		rows, err := tx.Query(t.Context(), "EXPLAIN (COSTS OFF) SELECT 1 FROM external_identity WHERE tenant_id = $1 AND connection_id = $2", tenantA, tenantA)
		if err != nil {
			return err
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		plan = strings.Join(lines, "\n")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, cond, _ := strings.Cut(plan, "Index Cond: ")
	cond, _, _ = strings.Cut(cond, "\n")
	if !strings.Contains(plan, "external_identity_connection") || !strings.Contains(cond, "connection_id = ") {
		t.Errorf("plan does not find the connection through external_identity_connection:\n%s", plan)
	}
}

// Down is refused once a connection's audit entry exists; without one it
// restores the schema, and up again gives the same.
func TestTICK1639Down(t *testing.T) {
	m := freshCluster(t)
	schema := func(super *pgx.Conn) string {
		return queryString(t, super, `SELECT (SELECT string_agg(concat_ws(' ', tablename, policyname, cmd, array_to_string(ARRAY(SELECT unnest(roles)::text ORDER BY 1), ','), qual, with_check), E'\n' ORDER BY tablename, policyname)
				FROM pg_policies WHERE schemaname = 'public')
			|| E'\n' || (SELECT string_agg(conrelid::regclass::text || ' ' || conname || ' ' || pg_get_constraintdef(oid), E'\n' ORDER BY conrelid::regclass::text, conname)
				FROM pg_constraint WHERE conrelid IN ('audit_log'::regclass, 'external_identity'::regclass))
			|| E'\n' || (SELECT string_agg(relname || relforcerowsecurity::text, ',' ORDER BY relname) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'i'))`)
	}
	if _, err := migrateFS(t, m, migrationsBefore(t, connectionMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	old := schema(super)
	// Only through TICK-1639's own migrations: a later one would be rolled back
	// before the refusal, and change the schema.
	const last = 20261225100100
	if _, err := migrateFS(t, m, migrationsThrough(t, "20261225100100_external_connection_validate.sql")); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	upgraded := schema(super)
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	const before, validated = 20261224110000, 20261225100100
	seedTenants(t, super, []string{tenantA}, nil)
	if _, err := execIn(asRole(t, "nava_onboard"), tenantA, `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'create', 'external_connection', $1, 'operator:x', 'system', sha256('x'))`, tenantA); err != nil {
		t.Fatal(err)
	}
	// The migrations after the pair go down first, in transactions of their own.
	if _, err := p.DownTo(t.Context(), validated); err != nil {
		t.Fatalf("down to the pair: %v", err)
	}
	withPair := schema(super)
	if _, err := p.DownTo(t.Context(), before); err == nil || !strings.Contains(err.Error(), "audit_log has external_connection rows") {
		t.Errorf("down with a connection's entry: %v, want refused", err)
	}
	if got := schema(super); got != withPair {
		t.Errorf("a refused down changed the schema:\n%s\nwant\n%s", got, withPair)
	}
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'external_connection'")
	if _, err := p.DownTo(t.Context(), before); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := strings.ReplaceAll(schema(super), " NOT VALID", ""); got != old {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if _, err := p.UpTo(t.Context(), last); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(super); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}
