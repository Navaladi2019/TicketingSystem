//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1664 (P23-02; ADR-023 D1, D3, D8, D10, D11, D14, D16): the secret
// store, the connector registry and the role nava_rekey.

const (
	// The three migrations of S85, one transaction each: the audit check, the
	// tables, the validation of the check.
	secretStoreAuditMigration    = "20261228150000_secret_store_audit_check.sql"
	secretStoreMigration         = "20261228150100_secret_store.sql"
	secretStoreValidateMigration = "20261228150200_secret_store_validate.sql"
	secretStoreAuditVersion      = 20261228150000
	secretStoreVersion           = 20261228150100
	// secretStoreBefore steps down the three and nothing older. It needn't be a
	// real version, so an older migration added later can't matter.
	secretStoreBefore = secretStoreAuditVersion - 1

	rekeyRole = "nava_rekey"
	kekOld    = "inbound:local:s1:00000000000000000000000000000001"
	kekNew    = "inbound:local:s1:00000000000000000000000000000002"
)

// secretStoreTables are the tables secretStoreMigration creates, sorted.
func secretStoreTables() []string {
	return []string{"tenant_adapter", "tenant_secret", "tenant_secret_key"}
}

// beforeSecretStore returns the manifests as they were before TICK-1664 when
// fsys lacks its migration. The role stays, because db-roles creates it before
// any migration.
func beforeSecretStore(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, secretStoreMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range secretStoreTables() {
			delete(r.Tables, tbl)
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited, am.Exempt = maps.Clone(a.Audited), maps.Clone(a.Exempt)
	for _, tbl := range secretStoreTables() {
		delete(am.Audited, tbl)
		delete(am.Exempt, tbl)
	}
	return &gm, &am
}

// secretFixture is a migrated cluster in which tenants A and B each have one
// secret, one wrap of it and one adapter row. A secret's id, and an adapter's,
// is its tenant's id.
func secretFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "SET session_replication_role = replica")
	for _, tenant := range []string{tenantA, tenantB} {
		exec(t, super, "INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) VALUES ($1, $1, 'inbound_hmac', 1, sha256('v'))", tenant)
		exec(t, super, "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $1, $2, 1, sha512('w'))", tenant, kekOld)
		exec(t, super, "INSERT INTO tenant_adapter (tenant_id, adapter_key, id, enabled, adapter_version) VALUES ($1, 'webhook.generic', $1, true, 1)", tenant)
	}
	exec(t, super, "RESET session_replication_role")
	return super
}

// What every platform role holds on the three tables, and what nava_rekey
// holds on any table. A new grant fails here until it is reviewed.
func TestTICK1664GrantsAreExactlyThese(t *testing.T) {
	migratedPlatform(t)
	got := queryString(t, superNava(t), `
		SELECT string_agg(line, E'\n' ORDER BY line COLLATE "C") FROM (
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv || ' ' || string_agg(a.attname, ',' ORDER BY a.attname COLLATE "C") AS line
		  FROM pg_class c
		  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		  CROSS JOIN pg_roles r CROSS JOIN (VALUES ('SELECT'), ('INSERT'), ('UPDATE'), ('REFERENCES')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND (c.relname = ANY ($1) OR r.rolname = $2)
		    AND has_column_privilege(r.oid, c.oid, a.attnum, p.priv)
		  GROUP BY r.rolname, c.relname, p.priv
		  UNION ALL
		  SELECT r.rolname || ' ' || c.relname || ' ' || p.priv
		  FROM pg_class c CROSS JOIN pg_roles r CROSS JOIN (VALUES ('DELETE'), ('TRUNCATE'), ('TRIGGER')) p(priv)
		  WHERE c.relnamespace = 'public'::regnamespace AND c.relkind IN ('r', 'p')
		    AND r.rolname LIKE 'nava\_%' AND r.rolname NOT IN ('nava_migrator', 'nava_test_intruder')
		    AND (c.relname = ANY ($1) OR r.rolname = $2)
		    AND has_table_privilege(r.oid, c.oid, p.priv)) x`, secretStoreTables(), rekeyRole)
	want := strings.Join([]string{
		"nava_app tenant_adapter INSERT adapter_key,adapter_version,config,created_at,enabled,id,tenant_id,updated_at,version",
		"nava_app tenant_adapter SELECT adapter_key,adapter_version,config,created_at,enabled,id,tenant_id,updated_at,version",
		"nava_app tenant_adapter UPDATE adapter_version,config,enabled,updated_at,version",
		"nava_app tenant_secret DELETE",
		"nava_app tenant_secret INSERT ciphertext,created_at,id,kind,replaced_at,tenant_id,version",
		"nava_app tenant_secret SELECT created_at,id,kind,replaced_at,tenant_id,version",
		"nava_app tenant_secret UPDATE ciphertext,replaced_at,version",
		"nava_app tenant_secret_key DELETE",
		"nava_app tenant_secret_key INSERT kek_id,secret_id,secret_version,tenant_id,wrapped_dek",
		"nava_app tenant_secret_key SELECT kek_id,secret_id,secret_version,tenant_id",
		"nava_rekey tenant_secret SELECT id,kind,tenant_id,version",
		"nava_rekey tenant_secret_key DELETE",
		"nava_rekey tenant_secret_key INSERT kek_id,secret_id,secret_version,tenant_id,wrapped_dek",
		"nava_rekey tenant_secret_key SELECT kek_id,secret_id,secret_version,tenant_id,wrapped_dek",
	}, "\n")
	if got != want {
		t.Errorf("grants:\n%s\nwant\n%s", got, want)
	}
}

// D3, D14: what each role is refused on rows it could otherwise reach.
func TestTICK1664Refused(t *testing.T) {
	secretFixture(t)
	for role, statements := range map[string][]string{
		"nava_app": {
			"SELECT ciphertext FROM tenant_secret", "SELECT * FROM tenant_secret", "SELECT id FROM tenant_secret WHERE ciphertext IS NOT NULL",
			"UPDATE tenant_secret SET ciphertext = sha256('x') RETURNING ciphertext",
			"SELECT wrapped_dek FROM tenant_secret_key", "SELECT * FROM tenant_secret_key", "DELETE FROM tenant_secret_key RETURNING wrapped_dek",
			"UPDATE tenant_secret SET kind = 'ai_model_key'", "UPDATE tenant_secret SET id = id", "UPDATE tenant_secret SET tenant_id = tenant_id",
			"UPDATE tenant_secret SET created_at = now()", "UPDATE tenant_secret_key SET secret_version = 1", "UPDATE tenant_secret_key SET wrapped_dek = sha512('x')",
			"DELETE FROM tenant_adapter", "UPDATE tenant_adapter SET adapter_key = 'ai.other'", "UPDATE tenant_adapter SET id = id",
			"UPDATE tenant_adapter SET tenant_id = tenant_id", "UPDATE tenant_adapter SET created_at = now()",
		},
		rekeyRole: {
			"SELECT ciphertext FROM tenant_secret", "SELECT created_at FROM tenant_secret", "SELECT replaced_at FROM tenant_secret", "SELECT * FROM tenant_secret",
			"SELECT version FROM tenant_secret FOR UPDATE", "UPDATE tenant_secret SET version = version", "DELETE FROM tenant_secret",
			"INSERT INTO tenant_secret (tenant_id, kind, version, ciphertext) VALUES ('" + tenantA + "', 'inbound_hmac', 1, sha256('x'))",
			"UPDATE tenant_secret_key SET secret_version = 1", "SELECT id FROM tenant_adapter", "SELECT id FROM tenants", "SELECT id FROM audit_log",
		},
		"nava_worker":  {"SELECT id FROM tenant_secret", "SELECT kek_id FROM tenant_secret_key", "SELECT id FROM tenant_adapter"},
		"nava_onboard": {"SELECT id FROM tenant_secret", "SELECT kek_id FROM tenant_secret_key", "SELECT id FROM tenant_adapter"},
	} {
		c := asRole(t, role)
		for _, q := range statements {
			_, err := execIn(c, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}
}

// D14: LOGIN, a member of nothing, nothing that lifts row-level security.
func TestTICK1664RekeyRole(t *testing.T) {
	migratedPlatform(t)
	if got := queryString(t, superNava(t), `SELECT concat_ws(' ', rolcanlogin, rolsuper, rolbypassrls, rolcreaterole, rolcreatedb, rolreplication,
		(SELECT count(*) FROM pg_auth_members WHERE r.oid IN (member, roleid)), coalesce(array_length(rolconfig, 1), 0))
		FROM pg_roles r WHERE rolname = $1`, rekeyRole); got != "t f f f f f 0 0" {
		t.Errorf("nava_rekey login, super, bypassrls, createrole, createdb, replication, memberships, settings = %s, want t f f f f f 0 0", got)
	}
}

// D11, D13, D14: with no tenant set, nava_rekey reads the four columns of both
// tenants' secrets, and selects, adds and drops wraps of both. The foreign key
// still refuses a wrap of a version that is gone.
func TestTICK1664RekeyReachesEveryTenant(t *testing.T) {
	super := secretFixture(t)
	rekey := asRole(t, rekeyRole)
	if got := queryString(t, rekey, "SELECT string_agg(concat_ws('/', tenant_id, id, kind, version), ',' ORDER BY tenant_id) FROM tenant_secret"); got !=
		tenantA+"/"+tenantA+"/inbound_hmac/1,"+tenantB+"/"+tenantB+"/inbound_hmac/1" {
		t.Errorf("secrets listed = %s, want A's and B's", got)
	}
	const insert = `INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $1, $2, $3, sha512('n'))`
	// RFC-049 §4's guarded drop.
	const drop = `DELETE FROM tenant_secret_key o WHERE o.tenant_id = $1 AND o.secret_id = $1 AND o.kek_id = $2
		AND EXISTS (SELECT 1 FROM tenant_secret_key n WHERE n.tenant_id = o.tenant_id AND n.secret_id = o.secret_id
			AND n.secret_version = o.secret_version AND n.kek_id = $3)`
	for _, tenant := range []string{tenantA, tenantB} {
		if n, err := execIn(rekey, "", drop, tenant, kekOld, kekNew); err != nil || n != 0 {
			t.Errorf("drop with no wrap under the target: %d rows, %v; want 0, nil", n, err)
		}
		_, err := execIn(rekey, "", insert, tenant, kekNew, 2)
		wantSQLState(t, "a wrap of a version that does not exist", err, "23503")
		if n, err := execIn(rekey, "", insert, tenant, kekNew, 1); err != nil || n != 1 {
			t.Errorf("add a wrap: %d rows, %v; want 1, nil", n, err)
		}
		if n, err := execIn(rekey, "", drop, tenant, kekOld, kekNew); err != nil || n != 1 {
			t.Errorf("drop the old wrap: %d rows, %v; want 1, nil", n, err)
		}
	}
	if got := queryString(t, super, "SELECT string_agg(tenant_id || ' ' || kek_id, ',' ORDER BY tenant_id) FROM tenant_secret_key"); got !=
		tenantA+" "+kekNew+","+tenantB+" "+kekNew {
		t.Errorf("wraps = %s, want one per tenant, under the new key", got)
	}
}

// I1: under A's context no table shows a row of B, with no tenant none shows
// any, and nothing A writes reaches B.
func TestTICK1664TenantIsolation(t *testing.T) {
	super := secretFixture(t)
	app := asRole(t, "nava_app")
	for _, tbl := range secretStoreTables() {
		for tenant, want := range map[string]string{tenantA: tenantA, tenantB: tenantB, "": ""} {
			var got string
			if err := inTenantTx(app, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(t.Context(), "SELECT coalesce(string_agg(tenant_id::text, ','), '') FROM "+tbl).Scan(&got)
			}); err != nil || got != want {
				t.Errorf("%s under tenant %q shows rows of %q, %v; want %q", tbl, tenant, got, err, want)
			}
		}
	}
	for _, q := range []string{
		"UPDATE tenant_secret SET version = 2 WHERE tenant_id = $1", "DELETE FROM tenant_secret WHERE tenant_id = $1",
		"DELETE FROM tenant_secret_key WHERE tenant_id = $1", "UPDATE tenant_adapter SET enabled = false WHERE tenant_id = $1",
		"SELECT version FROM tenant_secret WHERE tenant_id = $1 FOR UPDATE",
	} {
		if n, err := execIn(app, tenantA, q, tenantB); err != nil || n != 0 {
			t.Errorf("A's transaction, B's row: %s: %d rows, %v; want 0, nil", q, n, err)
		}
	}
	const wrap = "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $2, $3, 1, sha512('w'))"
	for _, c := range []struct {
		what, sql string
		args      []any
		code      string
	}{
		{"a wrap of A names B's secret", wrap, []any{tenantA, tenantB, kekNew}, "23503"},
		{"a wrap under B", wrap, []any{tenantB, tenantB, kekNew}, "42501"},
		{"a secret under B", "INSERT INTO tenant_secret (tenant_id, kind, version, ciphertext) VALUES ($1, 'inbound_hmac', 1, sha256('x'))", []any{tenantB}, "42501"},
		{"an adapter under B", "INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version) VALUES ($1, 'ai.other', true, 1)", []any{tenantB}, "42501"},
	} {
		_, err := execIn(app, tenantA, c.sql, c.args...)
		wantSQLState(t, c.what, err, c.code)
	}
	for _, tbl := range secretStoreTables() {
		if n := count(t, super, tbl); n != 2 {
			t.Errorf("%s holds %d rows, want the fixture's 2", tbl, n)
		}
	}
}

// D10: Replace and Delete lock the secret first, with nava_app's column grants.
func TestTICK1664AppLocksASecret(t *testing.T) {
	secretFixture(t)
	const lock = "SELECT version, current_setting('transaction_isolation') FROM tenant_secret WHERE tenant_id = $1 AND id = $1 FOR UPDATE"
	if err := inTenantTx(asRole(t, "nava_app"), tenantA, func(tx pgx.Tx) error {
		var version int
		var isolation string
		if err := tx.QueryRow(t.Context(), lock, tenantA).Scan(&version, &isolation); err != nil {
			return err
		}
		if version != 1 || isolation != "read committed" {
			t.Errorf("locked version %d in %s, want 1 in read committed", version, isolation)
		}
		_, err := execIn(asRole(t, "nava_app"), tenantA, lock+" NOWAIT", tenantA)
		wantSQLState(t, "a second lock while the first is held", err, "55P03")
		// A rekey waits on the same row, through its foreign key check (D12).
		_, err = execIn(asRole(t, rekeyRole), "", `WITH s AS MATERIALIZED (SELECT set_config('lock_timeout', '100ms', true))
			INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
			SELECT $1::uuid, $1::uuid, $2, 1, sha512('n') FROM s`, tenantA, kekNew)
		wantSQLState(t, "a rekey while the secret is locked", err, "55P03")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The foreign key ties a wrap to one version of one secret, and nothing cascades.
func TestTICK1664WrapFollowsItsVersion(t *testing.T) {
	super := secretFixture(t)
	app := asRole(t, "nava_app")
	const wrap = "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $1, $2, $3, sha512('w'))"
	for what, err := range map[string]error{
		"replace a value and keep its wrap": inRollback(super, "UPDATE tenant_secret SET version = 2 WHERE tenant_id = $1", tenantA),
		"delete a secret that has a wrap": func() error {
			_, err := execIn(app, tenantA, "DELETE FROM tenant_secret WHERE id = $1", tenantA)
			return err
		}(),
	} {
		wantSQLState(t, what, err, "23503")
	}
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		for _, q := range []string{
			"DELETE FROM tenant_secret_key WHERE tenant_id = $1", "UPDATE tenant_secret SET version = version + 1, ciphertext = sha256('v2'), replaced_at = now() WHERE tenant_id = $1",
		} {
			if _, err := tx.Exec(t.Context(), q, tenantA); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(t.Context(), secretEntry, tenantA, "tenant_secret", tenantA); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), wrap, tenantA, kekNew, 2)
		return err
	}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	_, err := execIn(app, tenantA, wrap, tenantA, kekOld, 1)
	wantSQLState(t, "a late wrap of version 1", err, "23503")
	if got := queryString(t, super, `SELECT string_agg(concat_ws(' ', conname, confrelid::regclass, confdeltype, confupdtype, convalidated), ',' ORDER BY conname)
		FROM pg_constraint WHERE contype = 'f' AND conrelid = ANY ($1::text[]::regclass[])`, secretStoreTables()); got !=
		"tenant_adapter_tenant_fkey tenants a a t,tenant_secret_key_secret_fkey tenant_secret a a t,tenant_secret_tenant_fkey tenants a a t" {
		t.Errorf("foreign keys = %s, want three with no action", got)
	}
}

// secretEntry is an audit entry as nava_app: tenant $1, subject type $2, subject $3.
const secretEntry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
	VALUES ($1, gen_random_uuid(), 'config', 'update', $2, $3, 'system:x', 'system', sha256('x'))`

// D8, I4: no secret or adapter is written without an entry about that same row
// in the same transaction. A wrap needs none.
func TestTICK1664AuditAtCommit(t *testing.T) {
	secretFixture(t)
	app := asRole(t, "nava_app")
	for _, c := range []struct {
		table      string
		statements []string
	}{
		{"tenant_secret", []string{
			"INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) VALUES ($1, $2, 'ai_model_key', 1, sha256('x'))",
			"UPDATE tenant_secret SET ciphertext = sha256('y') WHERE tenant_id = $1 AND id = $2",
			"UPDATE tenant_secret SET version = version + 1 WHERE tenant_id = $1 AND id = $2",
			"UPDATE tenant_secret SET replaced_at = now() WHERE tenant_id = $1 AND id = $2",
			"DELETE FROM tenant_secret WHERE tenant_id = $1 AND id = $2",
		}},
		{"tenant_adapter", []string{
			"INSERT INTO tenant_adapter (tenant_id, id, adapter_key, enabled, adapter_version) VALUES ($1, $2, 'ai.openai_compatible', true, 1)",
			"UPDATE tenant_adapter SET enabled = false WHERE tenant_id = $1 AND id = $2",
			"UPDATE tenant_adapter SET adapter_version = 2 WHERE tenant_id = $1 AND id = $2",
			`UPDATE tenant_adapter SET config = '{"a": 1}' WHERE tenant_id = $1 AND id = $2`,
			"UPDATE tenant_adapter SET version = version + 1 WHERE tenant_id = $1 AND id = $2",
			"UPDATE tenant_adapter SET updated_at = now() WHERE tenant_id = $1 AND id = $2",
		}},
	} {
		id := uuid.NewString()
		write := func(sql, about string) error {
			return inTenantTx(app, tenantA, func(tx pgx.Tx) error {
				if about != "" {
					if _, err := tx.Exec(t.Context(), secretEntry, tenantA, c.table, about); err != nil {
						return err
					}
				}
				tag, err := tx.Exec(t.Context(), sql, tenantA, id)
				if err == nil && tag.RowsAffected() != 1 {
					t.Errorf("%s: %d rows, want 1", sql, tag.RowsAffected())
				}
				return err
			})
		}
		for _, sql := range c.statements {
			for what, about := range map[string]string{"with no entry": "", "with another row's entry": tenantA} {
				if code, con := pgErrDetail(write(sql, about)); code != "23514" || con != c.table+"_audit_commit_check" {
					t.Errorf("%s %s: %s on %q, want 23514 on %s_audit_commit_check", sql, what, code, con, c.table)
				}
			}
			if err := write(sql, id); err != nil {
				t.Fatalf("%s with its entry: %v", sql, err)
			}
		}
	}
	if n, err := execIn(app, tenantA, "DELETE FROM tenant_secret_key WHERE tenant_id = $1", tenantA); err != nil || n != 1 {
		t.Errorf("delete a wrap with no entry: %d rows, %v; want 1, nil", n, err)
	}
}

// Every CHECK, at its limits. As the superuser, so only the constraints decide.
func TestTICK1664Checks(t *testing.T) {
	super := secretFixture(t)
	bytesOf := func(n string) string { return "decode(repeat('00', " + n + "), 'hex')" }
	secret := func(kind, version, ciphertext string) string {
		return "INSERT INTO tenant_secret (tenant_id, kind, version, ciphertext) VALUES ($1, '" + kind + "', " + version + ", " + ciphertext + ")"
	}
	wrap := func(kek, dek string) string {
		return "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $1, " + kek + ", 1, " + dek + ")"
	}
	adapter := func(key, adapterVersion, config, version string) string {
		return "INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version, config, version) VALUES ($1, " + key + ", true, " + adapterVersion + ", " + config + ", " + version + ")"
	}
	hash := strings.Repeat("a", 32)
	// {"a": "…"} is 9 bytes of text around its value.
	sized := func(n string) string { return "jsonb_build_object('a', repeat('x', " + n + " - 9))" }
	for _, c := range []struct{ what, sql, con string }{
		{"inbound_hmac, 29 bytes", secret("inbound_hmac", "1", bytesOf("29")), ""},
		{"ai_model_key, 16412 bytes", secret("ai_model_key", "7", bytesOf("16412")), ""},
		{"an unknown kind", secret("connection", "1", bytesOf("29")), "tenant_secret_kind_check"},
		{"secret version 0", secret("inbound_hmac", "0", bytesOf("29")), "tenant_secret_version_check"},
		{"28 bytes", secret("inbound_hmac", "1", bytesOf("28")), "tenant_secret_ciphertext_check"},
		{"16413 bytes", secret("inbound_hmac", "1", bytesOf("16413")), "tenant_secret_ciphertext_check"},
		{"a 48-byte wrap", wrap("'outbound:local:s1:"+hash+"'", bytesOf("48")), ""},
		{"a 4096-byte wrap", wrap("'inbound:kms2:s12:"+hash+"'", bytesOf("4096")), ""},
		{"a 47-byte wrap", wrap("'"+kekNew+"'", bytesOf("47")), "tenant_secret_key_wrapped_dek_check"},
		{"a 4097-byte wrap", wrap("'"+kekNew+"'", bytesOf("4097")), "tenant_secret_key_wrapped_dek_check"},
		{"a kek_id of no pair", wrap("'both:local:s1:"+hash+"'", bytesOf("48")), "tenant_secret_key_kek_id_check"},
		{"a kek_id with no suite", wrap("'inbound:local:"+hash+"'", bytesOf("48")), "tenant_secret_key_kek_id_check"},
		{"a kek_id in capitals", wrap("'inbound:local:s1:"+strings.ToUpper(hash)+"'", bytesOf("48")), "tenant_secret_key_kek_id_check"},
		{"a kek_id one digit short", wrap("'inbound:local:s1:"+hash[1:]+"'", bytesOf("48")), "tenant_secret_key_kek_id_check"},
		{"a kek_id with a line break", wrap("E'inbound:local:s1:"+hash+"\\n'", bytesOf("48")), "tenant_secret_key_kek_id_check"},
		{"a dotted key, 16384 bytes", adapter("'ai.openai_compatible.v2'", "1", sized("16384"), "1"), ""},
		{"16385 bytes", adapter("'ai.x'", "1", sized("16385"), "1"), "tenant_adapter_config_check"},
		{"a configuration that is a list", adapter("'ai.x'", "1", "'[]'", "1"), "tenant_adapter_config_check"},
		{"a configuration that is JSON null", adapter("'ai.x'", "1", "'null'", "1"), "tenant_adapter_config_check"},
		{"a key with no dot", adapter("'webhook'", "1", "'{}'", "1"), "tenant_adapter_adapter_key_check"},
		{"a key in capitals", adapter("'Webhook.generic'", "1", "'{}'", "1"), "tenant_adapter_adapter_key_check"},
		{"a key part that starts with a digit", adapter("'ai.2x'", "1", "'{}'", "1"), "tenant_adapter_adapter_key_check"},
		{"a key that ends in a dot", adapter("'ai.x.'", "1", "'{}'", "1"), "tenant_adapter_adapter_key_check"},
		{"adapter version 0", adapter("'ai.x'", "0", "'{}'", "1"), "tenant_adapter_adapter_version_check"},
		{"row version 0", adapter("'ai.x'", "1", "'{}'", "0"), "tenant_adapter_version_check"},
	} {
		code, con := pgErrDetail(inRollback(super, c.sql, tenantA))
		if con != c.con || (c.con == "") != (code == "") || (c.con != "" && code != "23514") {
			t.Errorf("%s: %s on %q, want %q", c.what, code, con, c.con)
		}
	}
	if err := inRollback(super, secret("inbound_hmac", "1", bytesOf("29")), tenantA); err != nil {
		t.Errorf("a valid secret: %v", err)
	}
	if got := queryString(t, super, `SELECT string_agg(attrelid::regclass || '.' || attname, ',') FROM pg_attribute
		WHERE attrelid = ANY ($1::text[]::regclass[]) AND attnum > 0 AND NOT attisdropped AND NOT attnotnull`, secretStoreTables()); got != "tenant_secret.replaced_at" {
		t.Errorf("nullable columns = %s, want tenant_secret.replaced_at alone", got)
	}
	if got := queryString(t, super, `SELECT id IS NOT NULL || ' ' || config || ' ' || version || ' ' || (created_at = updated_at) FROM tenant_adapter WHERE tenant_id = $1`, tenantA); got != "true {} 1 true" {
		t.Errorf("an adapter row's defaults = %s", got)
	}
}

// The index set is the keys the contract names and nothing else, and they
// serve the store's lookups and the rotation's paging.
func TestTICK1664Indexes(t *testing.T) {
	super := secretFixture(t)
	if got := queryString(t, super, `SELECT string_agg(i.indrelid::regclass || ' ' || (SELECT string_agg(a.attname, ',' ORDER BY k.n)
			FROM unnest(i.indkey::int[]) WITH ORDINALITY k(attnum, n) JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum), E'\n' ORDER BY i.indrelid::regclass::text, i.indisprimary DESC)
		FROM pg_index i WHERE i.indrelid = ANY ($1::text[]::regclass[]) AND i.indisunique`, secretStoreTables()); got != strings.Join([]string{
		"tenant_adapter tenant_id,adapter_key", "tenant_adapter tenant_id,id",
		"tenant_secret tenant_id,id", "tenant_secret tenant_id,id,version", "tenant_secret_key tenant_id,secret_id,kek_id",
	}, "\n") {
		t.Errorf("unique indexes:\n%s", got)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM pg_index WHERE indrelid = ANY ($1::text[]::regclass[])", secretStoreTables()); got != "5" {
		t.Errorf("%s indexes, want 5", got)
	}
	for _, c := range []struct{ role, tenant, sql string }{
		{"nava_app", tenantA, "SELECT version FROM tenant_secret WHERE tenant_id = '" + tenantA + "' AND id = '" + tenantA + "' FOR UPDATE"},
		{"nava_app", tenantA, "SELECT kek_id FROM tenant_secret_key WHERE tenant_id = '" + tenantA + "' AND secret_id = '" + tenantA + "'"},
		{"nava_app", tenantA, "SELECT enabled FROM tenant_adapter WHERE tenant_id = '" + tenantA + "' AND adapter_key = 'webhook.generic'"},
		{rekeyRole, "", "SELECT tenant_id, id, kind, version FROM tenant_secret WHERE (tenant_id, id) > ('" + tenantA + "', '" + tenantA + "') ORDER BY tenant_id, id LIMIT 100"},
	} {
		var plan string
		if err := inTenantTx(asRole(t, c.role), c.tenant, func(tx pgx.Tx) error {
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
		if !strings.Contains(plan, "Index Cond: ") || strings.Contains(plan, "Seq Scan") || strings.Contains(plan, "Sort") {
			t.Errorf("%s: %s\n%s", c.role, c.sql, plan)
		}
	}
}

// CI-K3, database half: the gate pins nava_rekey's four columns and four
// policies. It reads the real privileges, so widening db/grants.yaml with the
// grant does not get past it.
func TestTICK1664GatePinsRekey(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	const (
		columns = "CI-K3: nava_rekey holds "
		extra   = "CI-K3: policy "
		own     = "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	)
	widened := func(priv string, cols []string) *grants.Manifest {
		m := *manifest(t)
		m.Roles = maps.Clone(m.Roles)
		r := m.Roles[rekeyRole]
		r.Tables = maps.Clone(r.Tables)
		privs := maps.Clone(r.Tables["tenant_secret"])
		privs[priv] = cols
		r.Tables["tenant_secret"] = privs
		m.Roles[rekeyRole] = r
		return &m
	}
	for _, c := range []struct {
		name, ddl, want string
		m               *grants.Manifest // nil: the real one
	}{
		{"table-wide SELECT", "GRANT SELECT ON tenant_secret TO nava_rekey", columns, nil},
		{"table-wide SELECT, manifest too", "GRANT SELECT ON tenant_secret TO nava_rekey", columns, widened("SELECT", nil)},
		{"the value, manifest too", "GRANT SELECT (ciphertext) ON tenant_secret TO nava_rekey", columns,
			widened("SELECT", []string{"tenant_id", "id", "kind", "version", "ciphertext"})},
		{"a write, manifest too", "GRANT UPDATE (version) ON tenant_secret TO nava_rekey", columns, widened("UPDATE", []string{"version"})},
		{"DELETE, manifest too", "GRANT DELETE ON tenant_secret TO nava_rekey", columns, widened("DELETE", nil)},
		{"one column missing", "REVOKE SELECT (kind) ON tenant_secret FROM nava_rekey", columns, nil},
		{"one column missing, manifest too", "REVOKE SELECT (kind) ON tenant_secret FROM nava_rekey", columns, widened("SELECT", []string{"tenant_id", "id", "version"})},
		{"a fifth policy", "CREATE POLICY rekey_fifth ON tenant_adapter FOR SELECT TO nava_rekey USING (true)", extra + "public.tenant_adapter.rekey_fifth", nil},
		{"a fifth policy that tests the tenant", "CREATE POLICY rekey_fifth ON records FOR SELECT TO nava_app, nava_rekey USING (" + own + ")", extra + "public.records.rekey_fifth", nil},
		{"a policy dropped", "DROP POLICY tenant_secret_key_rekey_delete ON tenant_secret_key", "CI-1: policy public.tenant_secret_key.tenant_secret_key_rekey_delete is missing", nil},
		{"a policy given to another role", "ALTER POLICY tenant_secret_rekey_select ON tenant_secret TO nava_rekey, nava_app", "CI-1: policy tenant_secret_rekey_select (allow-listed) = ", nil},
		{"a member", "GRANT nava_rekey TO nava_app", "CI-3: nava_app is a member of nava_rekey", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, c.ddl); err != nil {
				t.Fatalf("%s: %v", c.ddl, err)
			}
			m := c.m
			if m == nil {
				m = manifest(t)
			}
			problems, err := catalog.Check(ctx, tx, m, globalTables(t))
			if err != nil {
				t.Fatal(err)
			}
			wantProblem(t, problems, c.want)
			if c.m != nil && slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, "CI-4: ") }) {
				t.Errorf("CI-4 reports the change too, so this case does not show that the pin stands alone: %q", problems)
			}
		})
	}
	if problems, err := catalog.Check(ctx, super, manifest(t), globalTables(t)); err != nil || len(problems) != 0 {
		t.Errorf("as migrated: %q, %v; want no problem", problems, err)
	}
}

// Down is refused, by the file whose data would be lost, while a secret, an
// adapter or an audit entry about one exists. The files after it are rolled back
// by then, which loses no data, and up again restores them. Without such rows
// down restores the schema, and up again gives the same.
func TestTICK1664Down(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, secretStoreAuditMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	// Privileges come from db/grants.yaml after the migrations, not from Down.
	schema := func() string {
		return queryString(t, super, `SELECT (SELECT string_agg(concat_ws(' ', tablename, policyname, cmd, roles, qual, with_check), E'\n' ORDER BY tablename, policyname)
				FROM pg_policies WHERE schemaname = 'public')
			|| E'\n' || (SELECT string_agg(concat_ws(' ', conrelid::regclass, conname, pg_get_constraintdef(oid)), E'\n' ORDER BY conrelid::regclass::text, conname)
				FROM pg_constraint WHERE connamespace = 'public'::regnamespace)
			|| E'\n' || (SELECT string_agg(relname || relforcerowsecurity::text, ',' ORDER BY relname) FROM pg_class WHERE relnamespace = 'public'::regnamespace AND relkind IN ('r', 'p', 'i'))`)
	}
	old := schema()
	// Only up to its own migrations: a newer one would step down before the refusal.
	fsys := migrationsThrough(t, secretStoreValidateMigration)
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	upgraded := schema()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), fsys,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	// version is the file that refuses, and so the newest still applied.
	refused := func(what string, version int64, want string) {
		t.Helper()
		_, err := p.DownTo(t.Context(), secretStoreBefore)
		if err == nil || !strings.Contains(err.Error(), want) || sqlState(err) != "55006" {
			t.Errorf("down with %s: %v, want 55006 and %q", what, err, want)
		}
		if got, err := p.GetDBVersion(t.Context()); err != nil || got != version {
			t.Errorf("down with %s stopped at %d, %v; want %d", what, got, err, version)
		}
		// Through the migrate job, which grants a new table's rights again.
		if _, err := migrateFS(t, m, fsys); err != nil {
			t.Fatalf("up after the refused down: %v", err)
		}
		if got := schema(); got != upgraded {
			t.Errorf("schema after a down refused for %s and up again:\n%s\nwant\n%s", what, got, upgraded)
		}
	}
	seedTenants(t, super, []string{tenantA}, nil)
	for _, c := range []struct{ table, insert string }{
		{"tenant_secret", "INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) VALUES ($1, $1, 'inbound_hmac', 1, sha256('v'))"},
		{"tenant_adapter", "INSERT INTO tenant_adapter (tenant_id, id, adapter_key, enabled, adapter_version) VALUES ($1, $1, 'webhook.generic', true, 1)"},
	} {
		if err := inTenantTx(asRole(t, "nava_app"), tenantA, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), c.insert, tenantA); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), secretEntry, tenantA, c.table, tenantA)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		refused("a "+c.table+" row", secretStoreVersion, "tenant_secret or tenant_adapter has rows")
		if got := queryString(t, super, "SELECT count(*)::text FROM "+c.table); got != "1" {
			t.Errorf("%s holds %s rows after the refused down, want 1", c.table, got)
		}
		exec(t, super, "SET session_replication_role = replica")
		exec(t, super, "DELETE FROM "+c.table)
		exec(t, super, "RESET session_replication_role")
		refused("a "+c.table+" entry", secretStoreAuditVersion, "audit_log has tenant_secret or tenant_adapter rows")
		exec(t, super, "DELETE FROM audit_log WHERE subject_type = $1", c.table)
	}
	if _, err := p.DownTo(t.Context(), secretStoreBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := strings.ReplaceAll(schema(), " NOT VALID", ""); got != old {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}

// A change to a customer's settings writes tenants first and audit_log last, in
// one transaction. Each migration of S85, up and down, runs beside one that is
// open: both finish, because no migration holds audit_log while it waits for
// tenants, or the other way round.
func TestTICK1937MigrateBesideASettingsChange(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, secretStoreAuditMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	app := asRole(t, "nava_app")
	last := migrationsThrough(t, secretStoreValidateMigration)
	names, err := fs.Glob(last, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	names = names[slices.Index(names, secretStoreAuditMigration):]

	waited := 0
	beside := func(what string, migrateOne func() error) {
		t.Helper()
		migrated := make(chan error, 1)
		if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "UPDATE tenants SET time_zone = 'Europe/Berlin' WHERE id = $1", tenantA); err != nil {
				return err
			}
			go func() { migrated <- migrateOne() }()
			if endedOrWaiting(t, super, migrated) {
				waited++
			}
			_, err := tx.Exec(t.Context(), secretEntry, tenantA, "tenant_setting", tenantA)
			return err
		}); err != nil {
			t.Errorf("the settings change beside %s: %v, want it to commit", what, err)
		}
		if err := <-migrated; err != nil {
			t.Fatalf("%s beside a settings change: %v, want it to finish", what, err)
		}
	}
	for _, name := range names {
		beside(name+" up", func() error { return migrateOnlyFS(t, m, migrationsThrough(t, name)) })
	}
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), last,
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Backward(names) {
		beside(name+" down", func() error { _, err := p.Down(t.Context()); return err })
	}
	// The file that creates the tables, up and down. Without a wait the settings
	// change was over too early to prove anything.
	if waited != 2 {
		t.Errorf("%d migrations waited for the settings change, want 2", waited)
	}
}

// endedOrWaiting returns true once a session waits for a table lock, and false
// once the migration has ended without one; its result stays in migrated.
func endedOrWaiting(t *testing.T, super *pgx.Conn, migrated chan error) bool {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if len(migrated) > 0 {
			return false
		}
		if queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND locktype = 'relation'
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`) {
			return true
		}
	}
	t.Fatal("the migration neither ended nor waited for a lock")
	return false
}
