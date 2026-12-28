//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
)

// TICK-1266 (S23, PLAN-005-A3 T-A3-1; ADR-004-A3 A3-2 to A3-7, A3-9 to
// A3-11): platform_audit_log, append-only for every role, readable and
// writable only by nava_onboard, and the deferred commit check on
// embedding_client_registry.

// registryCommitCheck is the commit-check trigger on the registry: the
// constraint a missing entry's 23514 names.
const registryCommitCheck = "embedding_client_registry_platform_audit_commit_check"

// tenantFacingRoles are A3-6's roles that must hold nothing on the sink.
func tenantFacingRoles() []string {
	return []string{"nava_app", "nava_worker", "nava_erasure", "nava_groupsync", "nava_audit_reader"}
}

// seedPlatformEntry commits one registry/create entry for key, written as
// nava_onboard, so the sink has a row to protect.
func seedPlatformEntry(t *testing.T, super *pgx.Conn, key string) {
	t.Helper()
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := platformtest.Append(ctx, tx, subjects.PlatformEmbeddingClientRegistry, key, platformtest.Create); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// PA-1: every tenant-facing role is refused SELECT, INSERT, UPDATE, DELETE
// and TRUNCATE on the sink with 42501, and holds no privilege on it in the
// catalogue.
func TestTick1266PA1TenantRolesRefused(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedPlatformEntry(t, super, "seeded")
	for _, role := range tenantFacingRoles() {
		conn := asRole(t, role)
		for _, q := range []string{
			"SELECT count(*) FROM platform_audit_log",
			`INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
				VALUES (gen_random_uuid(), 'create', 'tenant', 'k', 'x', 'system')`,
			"UPDATE platform_audit_log SET subject_key = 'x'",
			"DELETE FROM platform_audit_log",
			"TRUNCATE platform_audit_log",
		} {
			_, err := execIn(conn, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
		if queryBool(t, super, `SELECT has_table_privilege($1, 'public.platform_audit_log',
			'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
			OR has_any_column_privilege($1, 'public.platform_audit_log', 'SELECT, INSERT, UPDATE, REFERENCES')`, role) {
			t.Errorf("%s holds a privilege on platform_audit_log", role)
		}
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM platform_audit_log"); got != "1" {
		t.Errorf("rows after the refused writes = %s, want 1", got)
	}
}

// PA-2: RLS is the second, independent layer. A SELECT granted to nava_app by
// mistake (by the migrator, in a rolled-back transaction) reads 0 rows from a
// seeded sink: no policy names nava_app.
func TestTick1266PA2GrantedByMistakeReadsNothing(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedPlatformEntry(t, super, "seeded")
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var n int
	for _, step := range []string{
		"SET LOCAL ROLE nava_migrator",
		"GRANT SELECT ON platform_audit_log TO nava_app",
		"SET LOCAL ROLE nava_app",
	} {
		if _, err := tx.Exec(ctx, step); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM platform_audit_log").Scan(&n); err != nil || n != 0 {
		t.Errorf("nava_app with a stray SELECT grant reads %d rows, %v; want 0 (FORCE RLS, no policy for it)", n, err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if queryBool(t, super, "SELECT has_table_privilege('nava_app', 'public.platform_audit_log', 'SELECT')") {
		t.Error("the rolled-back grant survived")
	}
}

// PA-3: append-only for every role. nava_onboard is refused UPDATE, DELETE
// and TRUNCATE by its grants; the owner, nava_migrator, by the statement
// guard (42501, "append-only"), with rows present and under FORCE RLS; a
// forged occurred_at or txid is refused for every role, the superuser
// included, by the insert assert.
func TestTick1266PA3AppendOnly(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedPlatformEntry(t, super, "seeded")
	onboard := asRole(t, "nava_onboard")
	owner := asRole(t, "nava_migrator")
	for _, q := range []string{
		"UPDATE platform_audit_log SET subject_key = 'x'",
		"DELETE FROM platform_audit_log",
		"TRUNCATE platform_audit_log",
	} {
		_, err := execIn(onboard, "", q)
		wantSQLState(t, "nava_onboard: "+q, err, "42501")
		_, err = execIn(owner, "", q)
		wantSQLState(t, "nava_migrator: "+q, err, "42501")
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("nava_migrator: %s: err = %v, want the statement guard", q, err)
		}
		_, err = execIn(super, "", q)
		if err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Errorf("superuser: %s: err = %v, want the statement guard", q, err)
		}
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM platform_audit_log"); got != "1" {
		t.Errorf("rows after the refused writes = %s, want 1", got)
	}

	forged := map[string]string{
		"occurred_at": `INSERT INTO platform_audit_log (id, occurred_at, action, subject_type, subject_key, actor_system, source)
			VALUES (gen_random_uuid(), now() - interval '1 day', 'create', 'tenant', 'k', 'x', 'system')`,
		"txid": `INSERT INTO platform_audit_log (id, txid, action, subject_type, subject_key, actor_system, source)
			VALUES (gen_random_uuid(), '1'::xid8, 'create', 'tenant', 'k', 'x', 'system')`,
	}
	for col, q := range forged {
		for _, role := range append(tenantFacingRoles(), "nava_onboard", "nava_migrator") {
			_, err := execIn(asRole(t, role), "", q)
			wantSQLState(t, role+" forges "+col, err, "42501")
		}
		for _, who := range []struct {
			name string
			conn *pgx.Conn
		}{{"nava_migrator", owner}, {"superuser", super}} {
			_, err := execIn(who.conn, "", q)
			if err == nil || !strings.Contains(err.Error(), "set by the database") {
				t.Errorf("%s forges %s: err = %v, want the insert assert", who.name, col, err)
			}
		}
	}
	// The writer's own path: defaults, as nava_onboard.
	if _, err := execIn(onboard, "", `INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
		VALUES (gen_random_uuid(), 'create', 'tenant', 'k', 'onboarding', 'onboarding')`); err != nil {
		t.Errorf("nava_onboard appends with the defaults: %v", err)
	}
	if n, err := execIn(onboard, "", "SELECT 1 FROM platform_audit_log"); err != nil || n != 2 {
		t.Errorf("nava_onboard reads %d rows, %v; want 2", n, err)
	}
}

// PA-4 (A): a registry INSERT, UPDATE or DELETE with no entry fails at
// COMMIT with 23514 naming the trigger; with the entry it commits. One entry
// covers every write of that client_id in the transaction, whatever its
// action; another client's entry covers nothing.
func TestTick1266PA4RegistryCommitCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	reg := subjects.PlatformEmbeddingClientRegistry
	insert := "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ($1, 'x', 'browser', 'op')"

	// wantMissing checks err is the commit check's 23514 at COMMIT.
	wantMissing := func(what string, err error) {
		t.Helper()
		if code, con := pgErrDetail(err); code != "23514" || con != registryCommitCheck {
			t.Errorf("%s: err = %v (constraint %q), want 23514 on %s", what, err, con, registryCommitCheck)
		}
	}
	// run runs stmts in one transaction on conn, the entries first.
	run := func(conn *pgx.Conn, entries []string, stmts ...string) error {
		return inTenantTx(conn, "", func(tx pgx.Tx) error {
			for _, key := range entries {
				if err := platformtest.Append(ctx, tx, reg, key, platformtest.Update); err != nil {
					return err
				}
			}
			for _, s := range stmts {
				args := []any{}
				if strings.Contains(s, "$1") {
					args = append(args, "c-new")
				}
				if _, err := tx.Exec(ctx, s, args...); err != nil {
					return err
				}
			}
			return nil
		})
	}

	// INSERT, as the operator route's role.
	err := run(onboard, nil, insert)
	wantMissing("nava_onboard INSERT with no entry", err)
	if err == nil || !strings.Contains(err.Error(), "platform_audit_missing") {
		t.Errorf("err = %v, want platform_audit_missing", err)
	}
	err = run(onboard, []string{"other"}, insert)
	wantMissing("nava_onboard INSERT with another client's entry", err)
	if err := run(onboard, []string{"c-new"}, insert); err != nil {
		t.Errorf("nava_onboard INSERT with the entry: %v", err)
	}
	// The entry may follow the write: the check runs at COMMIT.
	if err := inTenantTx(onboard, "", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, insert, "c-after"); err != nil {
			return err
		}
		return platformtest.Append(ctx, tx, reg, "c-after", platformtest.Create)
	}); err != nil {
		t.Errorf("entry written after the INSERT: %v", err)
	}

	// UPDATE and DELETE: no runtime role holds them today (a later route's
	// grant); the superuser proves the trigger fires on both.
	if err := platformtest.RegisterClient(ctx, super, "c-old", "Old", "browser", "op"); err != nil {
		t.Fatal(err)
	}
	upd := "UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'c-old'"
	upd2 := "UPDATE embedding_client_registry SET display_name = 'Old 2' WHERE client_id = 'c-old'"
	del := "DELETE FROM embedding_client_registry WHERE client_id = 'c-old'"
	wantMissing("UPDATE with no entry", run(super, nil, upd))
	wantMissing("DELETE with no entry", run(super, nil, del))
	if err := run(super, []string{"c-old"}, upd, upd2); err != nil {
		t.Errorf("two UPDATEs of one client_id with one entry: %v", err)
	}
	if got := queryString(t, super, "SELECT state || ',' || display_name FROM embedding_client_registry WHERE client_id = 'c-old'"); got != "retired,Old 2" {
		t.Errorf("c-old after the updates = %s", got)
	}
	if err := run(super, []string{"c-old"}, del); err != nil {
		t.Errorf("DELETE with the entry (read from OLD): %v", err)
	}

	// A replayed write that changes no row fires nothing and needs nothing
	// (A3-14).
	if err := run(super, nil, "UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'absent'"); err != nil {
		t.Errorf("a no-row UPDATE with no entry: %v", err)
	}

	if got := queryString(t, super, "SELECT string_agg(client_id, ',' ORDER BY client_id) FROM embedding_client_registry"); got != "c-after,c-new" {
		t.Errorf("registry = %s, want c-after,c-new", got)
	}
}

// CHECK <-> subjects.Platform drift (A3-4), and the action and source CHECKs
// against the values the helpers and A3-2 use.
func TestTick1266PlatformSubjectsMirrorCheck(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	values := func(con string) []string {
		def := queryString(t, super, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
			WHERE conrelid = 'platform_audit_log'::regclass AND conname = $1`, con)
		var out []string
		for _, m := range regexp.MustCompile(`'([^']*)'::text`).FindAllStringSubmatch(def, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	var platform []string
	for _, s := range subjects.Platform() {
		platform = append(platform, string(s))
	}
	if got := values("platform_audit_log_subject_type_check"); !slices.Equal(got, platform) {
		t.Errorf("subject_type CHECK = %v, subjects.Platform() = %v", got, platform)
	}
	for con, want := range map[string][]string{
		"platform_audit_log_action_check": sorted([]string{platformtest.Create, platformtest.Update, platformtest.StateChange, platformtest.Delete}),
		"platform_audit_log_source_check": {"onboarding", "system"},
	} {
		if got := values(con); !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", con, got, want)
		}
	}
	// A3-3: exactly the two constraint-backed indexes.
	if got := queryString(t, super, `SELECT string_agg(indexrelid::regclass::text, ',' ORDER BY indexrelid::regclass::text) FROM pg_index
		WHERE indrelid = 'platform_audit_log'::regclass`); got != "platform_audit_log_commit_key,platform_audit_log_pkey" {
		t.Errorf("indexes = %s, want platform_audit_log_commit_key,platform_audit_log_pkey", got)
	}
	if got := queryString(t, super, `SELECT pg_get_indexdef('platform_audit_log_commit_key'::regclass)`); !strings.HasSuffix(got, "(txid, subject_type, subject_key, action)") {
		t.Errorf("_commit_key = %s", got)
	}
	// No tenant_id column and no foreign key (A3-2).
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_constraint WHERE conrelid = 'platform_audit_log'::regclass AND contype = 'f'`); got != "0" {
		t.Errorf("foreign keys on platform_audit_log = %s, want 0", got)
	}
	if queryBool(t, super, `SELECT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid = 'platform_audit_log'::regclass AND attname = 'tenant_id')`) {
		t.Error("platform_audit_log has a tenant_id column")
	}
	// Both guard functions and the check are SECURITY INVOKER, owned by the
	// migrator.
	if got := queryString(t, super, `SELECT string_agg(proname || ':' || prosecdef::text || ':' || pg_get_userbyid(proowner), ',' ORDER BY proname)
		FROM pg_proc WHERE proname IN ('platform_audit_log_insert_assert', 'platform_audit_log_append_only', 'platform_audit_commit_check')`); got !=
		"platform_audit_commit_check:false:nava_migrator,platform_audit_log_append_only:false:nava_migrator,platform_audit_log_insert_assert:false:nava_migrator" {
		t.Errorf("functions = %s", got)
	}
}

// PA-9 (A part): on the migrated database both gates are clean (the grants
// equal the manifest); C1, C2 and C3 each fail on a drifted catalogue; and
// CI-A3 reads the registry trigger's shape from the manifest's platform:
// section.
func TestTick1266PA9GatePins(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	m, a, g := manifest(t), auditedManifest(t), globalTables(t)
	gates := func(q catalog.Querier, am *audited.Manifest) []string {
		t.Helper()
		p1, err := catalog.Check(ctx, q, m, g)
		if err != nil {
			t.Fatal(err)
		}
		p2, err := am.Check(ctx, q, m, g)
		if err != nil {
			t.Fatal(err)
		}
		return append(p1, p2...)
	}
	if p := gates(super, a); len(p) != 0 {
		t.Fatalf("gates on the migrated database: %q", p)
	}
	drifted := func(name string, am *audited.Manifest, want string, stmts ...string) {
		t.Helper()
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range stmts {
			if _, err := tx.Exec(ctx, s); err != nil {
				t.Fatalf("%s: %s: %v", name, s, err)
			}
		}
		p := gates(tx, am)
		if !slices.ContainsFunc(p, func(s string) bool { return strings.HasPrefix(s, want) }) {
			t.Errorf("%s: problems = %q, want one starting %q", name, p, want)
		}
	}
	drifted("C1 drop a policy", a, "CI-A3-7: C1: ", "DROP POLICY platform_audit_log_onboard_select ON platform_audit_log")
	drifted("C1 add an UPDATE policy", a, "CI-A3-7: C1: ",
		"CREATE POLICY platform_audit_log_x ON platform_audit_log FOR UPDATE TO nava_onboard USING (true)")
	drifted("C1 widen a policy", a, "CI-A3-7: C1: ", "ALTER POLICY platform_audit_log_onboard_select ON platform_audit_log TO nava_onboard, nava_app")
	drifted("C2 a member of nava_onboard", a, "CI-A3-7: C2: nava_app is a member of nava_onboard", "GRANT nava_onboard TO nava_app")
	drifted("C3 disable the statement guard", a, "CI-A3-7: C3: trigger platform_audit_log_append_only",
		"ALTER TABLE platform_audit_log DISABLE TRIGGER platform_audit_log_append_only")
	drifted("C3 drop the insert assert", a, "CI-A3-7: C3: trigger platform_audit_log_insert_assert",
		"DROP TRIGGER platform_audit_log_insert_assert ON platform_audit_log")
	drifted("RLS not forced", a, "CI-A3-7: public.platform_audit_log must ENABLE and FORCE",
		"ALTER TABLE platform_audit_log NO FORCE ROW LEVEL SECURITY")
	drifted("a stray grant", a, "CI-4: ", "GRANT SELECT ON platform_audit_log TO nava_worker")

	drifted("CI-A3 registry trigger loses DELETE", a, "CI-A3: platform table embedding_client_registry: platform_audit_commit_check triggers",
		"DROP TRIGGER "+registryCommitCheck+" ON embedding_client_registry",
		`CREATE CONSTRAINT TRIGGER `+registryCommitCheck+` AFTER INSERT OR UPDATE ON embedding_client_registry
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('embedding_client_registry', 'client_id')`)
	drifted("CI-A3 registry trigger disabled", a, "CI-A3: trigger "+registryCommitCheck+" on embedding_client_registry: is not enabled",
		"ALTER TABLE embedding_client_registry DISABLE TRIGGER "+registryCommitCheck)
	drifted("CI-A3 a trigger on an unlisted table", a, "CI-A3: trigger x_platform_check on public.tenant_limits calls platform_audit_commit_check",
		`CREATE CONSTRAINT TRIGGER x_platform_check AFTER INSERT ON tenant_limits
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id')`)
	// The manifest, not the catalogue or the grants, says what the shape is
	// (N4): a manifest WHEN or event set the trigger lacks fails.
	for name, edit := range map[string]func(*audited.PlatformTrigger){
		"when":   func(tr *audited.PlatformTrigger) { tr.When = "(new.state = 'active'::text)" },
		"events": func(tr *audited.PlatformTrigger) { tr.Events = []string{"INSERT"} },
	} {
		am := *a
		p := am.Platform["embedding_client_registry"]
		p.Triggers = slices.Clone(p.Triggers)
		edit(&p.Triggers[0])
		am.Platform = map[string]audited.PlatformTable{"embedding_client_registry": p}
		drifted("CI-A3 manifest "+name, &am, "CI-A3: platform table embedding_client_registry: platform_audit_commit_check triggers")
	}
}

// PA-10: the migration changes no DDL of audit_log, audit_chain_head, their
// policies or triggers, or the audit_commit_check function. The second run
// stops at the migration itself: a later migration may change audit_log on
// purpose (TICK-1419 registers a subject type in its CHECK).
func TestTick1266PA10AuditLogUntouched(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, platformAuditMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", platformAuditMigration, err)
	}
	super := superNava(t)
	snapshot := func() string {
		t.Helper()
		return queryString(t, super, `
			WITH rel AS (SELECT c.oid, c.relname FROM pg_class c
			             WHERE c.relnamespace = 'public'::regnamespace
			               AND (c.relname IN ('audit_log', 'audit_chain_head')
			                    OR c.oid IN (SELECT inhrelid FROM pg_inherits WHERE inhparent = 'audit_log'::regclass)))
			SELECT string_agg(line, E'\n' ORDER BY line) FROM (
			  SELECT 'rel ' || rel.relname || ' ' || c.relrowsecurity || c.relforcerowsecurity || ' ' || coalesce(c.relacl::text, '')
			         || ' ' || coalesce(c.reloptions::text, '') AS line
			    FROM rel JOIN pg_class c ON c.oid = rel.oid
			  UNION ALL SELECT 'col ' || relname || '.' || a.attname || ' ' || format_type(a.atttypid, a.atttypmod) || ' ' || a.attnotnull
			         || ' ' || coalesce(pg_get_expr(d.adbin, d.adrelid), '') || ' ' || coalesce(a.attacl::text, '')
			    FROM rel JOIN pg_attribute a ON a.attrelid = rel.oid AND a.attnum > 0 AND NOT a.attisdropped
			    LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			  UNION ALL SELECT 'con ' || relname || '.' || conname || ' ' || pg_get_constraintdef(k.oid) FROM rel JOIN pg_constraint k ON k.conrelid = rel.oid
			  UNION ALL SELECT 'idx ' || relname || ' ' || pg_get_indexdef(i.indexrelid) FROM rel JOIN pg_index i ON i.indrelid = rel.oid
			  UNION ALL SELECT 'pol ' || relname || '.' || p.polname || ' ' || p.polcmd::text || ' ' || p.polroles::text || ' '
			         || coalesce(pg_get_expr(p.polqual, p.polrelid), '') || ' ' || coalesce(pg_get_expr(p.polwithcheck, p.polrelid), '')
			    FROM rel JOIN pg_policy p ON p.polrelid = rel.oid
			  UNION ALL SELECT 'trg ' || relname || ' ' || tg.tgenabled::text || ' ' || pg_get_triggerdef(tg.oid)
			    FROM rel JOIN pg_trigger tg ON tg.tgrelid = rel.oid AND NOT tg.tgisinternal
			  UNION ALL SELECT 'fn ' || md5(pg_get_functiondef(f.oid)) || ' ' || coalesce(f.proconfig::text, '') || ' ' || coalesce(f.proacl::text, '')
			    FROM pg_proc f WHERE f.proname = 'audit_commit_check'
			) s`)
	}
	before := snapshot()
	if before == "" || !strings.Contains(before, "pol audit_log.") || !strings.Contains(before, "trg audit_log ") {
		t.Fatalf("snapshot is missing policies or triggers:\n%s", before)
	}
	if _, err := migrateFS(t, m, migrationsThrough(t, platformAuditMigration)); err != nil {
		t.Fatalf("migrate through %s: %v", platformAuditMigration, err)
	}
	if !queryBool(t, super, "SELECT to_regclass('public.platform_audit_log') IS NOT NULL") {
		t.Fatal("platform_audit_log was not created")
	}
	if after := snapshot(); after != before {
		t.Errorf("audit_log / audit_chain_head DDL changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// The Down section removes the sink, its functions and the registry trigger,
// and Up again restores them; the registry then accepts a write with no
// entry in between.
func TestTick1266UpDown(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	body := readMigration(t, platformAuditMigration)
	up, down, ok := strings.Cut(body, "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	ctx := context.Background()
	apply := func(sql string) {
		t.Helper()
		tx, err := super.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, s := range []string{"SET LOCAL ROLE nava_migrator", stripGoose(sql)} {
			if _, err := tx.Exec(ctx, s); err != nil {
				t.Fatalf("%v", err)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// The tenant triggers (T-A3-4) call platform_audit_commit_check, so their
	// migration's Down runs first, as goose would run it.
	tenantUp, tenantDown, ok := strings.Cut(readMigration(t, tenantChecksMigration), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section in " + tenantChecksMigration)
	}
	// So does portal_address's trigger (TICK-1534), whose migration is newer still.
	portalUp, portalDown, ok := strings.Cut(readMigration(t, portalTablesMigration), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section in " + portalTablesMigration)
	}
	// External connections (TICK-1639) refer to the portal tables, so they go first.
	connectionUp, connectionDown, ok := strings.Cut(readMigration(t, connectionMigration), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section in " + connectionMigration)
	}
	// The principals policy of TICK-1836 reads external_identity.
	addressUp, addressDown, ok := strings.Cut(readMigration(t, addressUpdateMigration), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section in " + addressUpdateMigration)
	}
	apply(addressDown)
	apply(connectionDown)
	apply(portalDown)
	apply(tenantDown)
	apply(down)
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_proc WHERE proname IN
		('platform_audit_log_insert_assert', 'platform_audit_log_append_only', 'platform_audit_commit_check')`); got != "0" {
		t.Errorf("functions after Down = %s, want 0", got)
	}
	if queryBool(t, super, "SELECT to_regclass('public.platform_audit_log') IS NOT NULL") {
		t.Error("platform_audit_log survived Down")
	}
	exec(t, super, "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('down', 'x', 'browser', 'op')")
	exec(t, super, "DELETE FROM embedding_client_registry")
	apply(up)
	err := inTenantTx(super, "", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('up', 'x', 'browser', 'op')")
		return err
	})
	if code, con := pgErrDetail(err); code != "23514" || con != registryCommitCheck {
		t.Errorf("registry write with no entry after Up again: %v", err)
	}
	apply(tenantUp)
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_trigger t JOIN pg_proc p ON p.oid = t.tgfoid
		WHERE p.proname = 'platform_audit_commit_check' AND NOT t.tgisinternal`); got != "7" {
		t.Errorf("platform commit-check triggers after both Ups = %s, want 7", got)
	}
	apply(portalUp)
	if !queryBool(t, super, "SELECT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'portal_address_platform_audit_commit_check')") {
		t.Error("portal_address has no commit check after its Up again")
	}
	apply(connectionUp)
	apply(addressUp)
}

// readMigration returns one real migration's text.
func readMigration(t *testing.T, name string) string {
	t.Helper()
	b, err := fs.ReadFile(db.Migrations(), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// stripGoose drops the goose annotations, which are SQL comments anyway, so
// the section runs as one multi-statement simple query.
func stripGoose(sql string) string {
	var out []string
	for _, l := range strings.Split(sql, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "-- +goose") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
