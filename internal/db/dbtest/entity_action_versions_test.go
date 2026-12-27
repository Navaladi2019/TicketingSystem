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

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1644 (S80 P19-11; ADR-019-A3 "The table", "The pin"; ADR-019 D12):
// entity_action_versions, workflow_definition_versions.action_version, and
// the audit values entity_actions, action_run and run.

const (
	// The four migrations are 20261227110000 to 20261227110300, one
	// transaction each: the audit checks, the table, the pin, the validation.
	actionChecksMigration         = "20261227110000_entity_actions_audit_checks.sql"
	actionVersionsMigration       = "20261227110100_entity_action_versions.sql"
	actionChecksValidateMigration = "20261227110300_entity_actions_audit_checks_validate.sql"

	// avOtherType is a second entity type of tenant A.
	avOtherType = "0a000000-0000-4000-8000-0000000030a1"
	avDoc       = `{"format": "nava.actions/v1",  "open_states": [], "actions": {}, "rule_sets": {}}`

	// insertActionVersionBare: tenant $1, type $2, version $3, document bytes
	// $4, doc_sha256 $5, publisher $6. No audit entry.
	insertActionVersionBare = `INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256, published_by)
		VALUES ($1, $2, $3, $4::text::json, $5, $6)`
	insertActionVersion = `WITH v AS (` + insertActionVersionBare + `) ` + actionVersionEntry
	// actionVersionEntry is the entry of a version, from its parameters.
	actionVersionEntry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after,
		actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', 'publish', 'entity_actions', $2, $3, 'system', 'system', $5)`
)

// beforeActionVersions returns the manifests as they were before TICK-1644
// when fsys lacks the table's migration.
func beforeActionVersions(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, actionVersionsMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		delete(r.Tables, "entity_action_versions")
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	delete(am.Audited, "entity_action_versions")
	return &gm, &am
}

// pinnedWorkflowVersion is insertWorkflowVersion with a pin, $9.
func pinnedWorkflowVersion() string {
	return strings.Replace(strings.Replace(insertWorkflowVersion, "published_by)", "published_by, action_version)", 1), "$8)", "$8, $9)", 1)
}

// actionVersionsFixture seeds tenants A and B with their type (id = the
// tenant's), version 1 of its document and one workflow definition, and
// tenant A with a second type that has versions 1 and 2.
func actionVersionsFixture(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedWorkflowDefinition(t, super, wfDefA, tenantA)
	seedWorkflowDefinition(t, super, wfDefB, tenantB)
	for _, tenant := range []string{tenantA, tenantB} {
		exec(t, super, insertActionVersion, tenant, tenant, 1, avDoc, schemaSum(avDoc), tenant)
	}
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, `INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
		VALUES ($1, $2, 'other', 'Other', 'OTH', 1)`, tenantA, avOtherType)
	exec(t, super, "RESET session_replication_role")
	for _, version := range []int{1, 2} {
		exec(t, super, insertActionVersion, tenantA, avOtherType, version, avDoc, schemaSum(avDoc), tenantA)
	}
	return super
}

func wantRefusal(t *testing.T, what string, err error, code, constraint string) {
	t.Helper()
	if c, con := pgErrDetail(err); c != code || con != constraint {
		t.Errorf("%s: %v (SQLSTATE %q, constraint %q), want %s on %q", what, err, c, con, code, constraint)
	}
}

// A3-T1: neither role reaches another tenant's versions, sees any with no
// tenant set, or changes one; nava_worker only reads.
func TestTICK1644TenantIsolation(t *testing.T) {
	super := actionVersionsFixture(t)
	const read = `SELECT count(*)::text || ':' || (count(*) FILTER (WHERE tenant_id <> '` + tenantA + `'))::text FROM entity_action_versions`
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for tenant, want := range map[string]string{tenantA: "3:0", "": "0:0"} {
			var got string
			if err := inTenantTx(conn, tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(context.Background(), read).Scan(&got)
			}); err != nil || got != want {
				t.Errorf("%s in tenant %q reads %s (all:other tenants'), %v; want %s", role, tenant, got, err, want)
			}
		}
		// Bare, so that the refusal is the table's own and not audit_log's.
		for _, tenant := range []string{tenantA, ""} {
			_, err := execIn(conn, tenant, insertActionVersionBare, tenantB, tenantB, 2, avDoc, schemaSum(avDoc), tenantB)
			wantRefusal(t, role+" in tenant "+tenant+" inserts tenant B's version", err, "42501", "")
		}
		for _, owner := range []string{tenantA, tenantB} {
			for _, q := range []string{
				"UPDATE entity_action_versions SET published_at = now() WHERE tenant_id = $1",
				"UPDATE entity_action_versions SET doc = '{}', doc_sha256 = sha256('{}') WHERE tenant_id = $1",
				"DELETE FROM entity_action_versions WHERE tenant_id = $1",
			} {
				_, err := execIn(conn, tenantA, q, owner)
				wantRefusal(t, role+" in tenant A: "+q+" "+owner, err, "42501", "")
			}
		}
	}
	_, err := execIn(asRole(t, "nava_worker"), tenantA, insertActionVersionBare, tenantA, tenantA, 2, avDoc, schemaSum(avDoc), tenantA)
	wantRefusal(t, "nava_worker inserts its own tenant's version", err, "42501", "")
	// The control: nava_app may.
	if n, err := execIn(asRole(t, "nava_app"), tenantA, insertActionVersion, tenantA, tenantA, 2, avDoc, schemaSum(avDoc), tenantA); err != nil || n != 1 {
		t.Errorf("control, nava_app publishes version 2: %d rows, %v; want 1", n, err)
	}

	if got := queryString(t, super, `SELECT string_agg(DISTINCT concat_ws(' ', grantee, privilege_type), ',' ORDER BY concat_ws(' ', grantee, privilege_type))
		FROM information_schema.column_privileges WHERE table_name = 'entity_action_versions' AND grantee <> 'nava_migrator' AND grantee <> 'pgadmin'`); got !=
		"nava_app INSERT,nava_app SELECT,nava_worker SELECT" {
		t.Errorf("grants = %s", got)
	}
	if got := queryString(t, super, `SELECT string_agg(concat_ws(' ', policyname, cmd, array_to_string(roles, '+')), ',' ORDER BY policyname)
		FROM pg_policies WHERE tablename = 'entity_action_versions'`); got !=
		"entity_action_versions_insert INSERT nava_app,entity_action_versions_select SELECT nava_app+nava_worker" {
		t.Errorf("policies = %s", got)
	}
	if got := queryString(t, super, "SELECT string_agg(indexrelid::regclass::text, ',') FROM pg_index WHERE indrelid = 'entity_action_versions'::regclass"); got != "entity_action_versions_pkey" {
		t.Errorf("indexes = %s, want the primary key only", got)
	}
}

// CI-1, table part: a version names a type and a publisher of its own tenant.
func TestTICK1644CrossTenantForeignKeys(t *testing.T) {
	actionVersionsFixture(t)
	app := asRole(t, "nava_app")
	_, err := execIn(app, tenantA, insertActionVersion, tenantA, tenantB, 1, avDoc, schemaSum(avDoc), tenantA)
	wantRefusal(t, "a version of tenant B's type", err, "23503", "entity_action_versions_entity_definition_fkey")
	_, err = execIn(app, tenantA, insertActionVersion, tenantA, tenantA, 2, avDoc, schemaSum(avDoc), tenantB)
	wantRefusal(t, "a version published by tenant B's principal", err, "23503", "entity_action_versions_published_by_fkey")
	if _, err := execIn(app, tenantA, insertActionVersion, tenantA, tenantA, 2, avDoc, schemaSum(avDoc), nil); err != nil {
		t.Errorf("a version with no publisher (onboarding, the operator command): %v, want accepted", err)
	}
}

// A3-T2, the key: a pin names a version of the workflow's own type in its own
// tenant; no pin is valid, as is the insert that names no pin at all.
func TestTICK1644Pin(t *testing.T) {
	super := actionVersionsFixture(t)
	exec(t, super, insertActionVersion, tenantB, tenantB, 2, avDoc, schemaSum(avDoc), tenantB)
	exec(t, super, insertActionVersion, tenantB, tenantB, 3, avDoc, schemaSum(avDoc), tenantB)
	app := asRole(t, "nava_app")
	publish := func(version int, pin any) error {
		_, err := execIn(app, tenantA, pinnedWorkflowVersion(), tenantA, uuid.NewString(), wfDefA, version, wfBody, schemaSum(wfBody), tenantA, tenantA, pin)
		return err
	}
	const key = "workflow_definition_versions_action_version_fkey"
	// The workflow is on type tenantA, which has version 1 only. Version 2 is
	// the tenant's other type's and tenant B's, 3 is tenant B's only.
	for what, pin := range map[string]int{"another type's version": 2, "another tenant's version": 3, "no such version": 4, "version 0": 0} {
		wantRefusal(t, "a pin to "+what, publish(1, pin), "23503", key)
	}
	// The two tenants may hold a type with the same id. Version 5 is of tenant
	// B's type with the id of A's: B may pin it, A may not.
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, `INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
		VALUES ($1, $2, 'shared', 'Shared', 'SHR', 1)`, tenantB, tenantA)
	exec(t, super, "RESET session_replication_role")
	exec(t, super, insertActionVersion, tenantB, tenantA, 5, avDoc, schemaSum(avDoc), tenantB)
	wantRefusal(t, "a pin to a version of another tenant's type with the same id", publish(1, 5), "23503", key)
	if _, err := execIn(asRole(t, "nava_app"), tenantB, pinnedWorkflowVersion(), tenantB, uuid.NewString(), wfDefB, 1, wfBody, schemaSum(wfBody), tenantA, tenantB, 5); err != nil {
		t.Errorf("tenant B's own pin to that version: %v, want accepted", err)
	}
	if err := publish(1, 1); err != nil {
		t.Errorf("a pin to the type's own version: %v, want accepted", err)
	}
	if err := publish(2, nil); err != nil {
		t.Errorf("an empty pin: %v, want accepted", err)
	}
	if _, err := execIn(app, tenantA, insertWorkflowVersion, tenantA, uuid.NewString(), wfDefA, 3, wfBody, schemaSum(wfBody), tenantA, tenantA); err != nil {
		t.Errorf("the insert that names no pin: %v, want accepted", err)
	}
	if got := queryString(t, super, `SELECT string_agg(version || ':' || coalesce(action_version::text, 'none'), ',' ORDER BY version)
		FROM workflow_definition_versions WHERE tenant_id = $1`, tenantA); got != "1:1,2:none,3:none" {
		t.Errorf("stored pins = %s", got)
	}
}

func TestTICK1644Checks(t *testing.T) {
	super := actionVersionsFixture(t)
	app := asRole(t, "nava_app")
	// sized is an object of n bytes. é is two bytes, so the limit counts bytes
	// and not characters.
	sized := func(n int) string {
		const head, tail = `{"é":"`, `"}`
		return head + strings.Repeat("x", n-len(head)-len(tail)) + tail
	}
	for _, c := range []struct {
		what, doc, hashOf, con string
		version                int
	}{
		{"version 0", avDoc, avDoc, "entity_action_versions_version_check", 0},
		{"another document's hash", avDoc, "{}", "entity_action_versions_doc_sha256_check", 2},
		{"the hash of other spacing", avDoc, strings.ReplaceAll(avDoc, " ", ""), "entity_action_versions_doc_sha256_check", 2},
		{"an array", "[]", "[]", "entity_action_versions_doc_check", 2},
		{"a JSON null", "null", "null", "entity_action_versions_doc_check", 2},
		{"262,145 bytes", sized(262145), sized(262145), "entity_action_versions_doc_size_check", 2},
	} {
		_, err := execIn(app, tenantA, insertActionVersion, tenantA, tenantA, c.version, c.doc, schemaSum(c.hashOf), tenantA)
		wantRefusal(t, c.what, err, "23514", c.con)
	}
	_, err := execIn(app, tenantA, insertActionVersion, tenantA, tenantA, 1, avDoc, schemaSum(avDoc), tenantA)
	wantRefusal(t, "version 1 twice", err, "23505", "entity_action_versions_pkey")

	largest := sized(262144)
	if _, err := execIn(app, tenantA, insertActionVersion, tenantA, tenantA, 2, largest, schemaSum(largest), tenantA); err != nil {
		t.Fatalf("262,144 bytes: %v, want accepted", err)
	}
	if got := queryString(t, super, "SELECT doc::text FROM entity_action_versions WHERE tenant_id = $1 AND entity_definition_id = $1 AND version = 2", tenantA); got != largest {
		t.Errorf("stored document has %d bytes that differ from the %d written", len(got), len(largest))
	}
	if got := queryString(t, super, "SELECT doc::text FROM entity_action_versions WHERE tenant_id = $1 AND version = 1", tenantB); got != avDoc {
		t.Errorf("stored document = %s, want the published bytes %s", got, avDoc)
	}
}

// No version commits without an entity_actions entry of its own type in the
// same transaction.
func TestTICK1644AuditAtCommit(t *testing.T) {
	super := actionVersionsFixture(t)
	app := asRole(t, "nava_app")
	const con = "entity_action_versions_audit_commit_check"
	args := []any{tenantA, tenantA, 2, avDoc, schemaSum(avDoc), tenantA}
	_, err := execIn(app, tenantA, insertActionVersionBare, args...)
	wantRefusal(t, "a version with no entry", err, "23514", con)
	_, err = execIn(app, tenantA, strings.Replace(insertActionVersion, "'entity_actions', $2", "'entity_actions', '"+avOtherType+"'", 1), args...)
	wantRefusal(t, "a version with another type's entry", err, "23514", con)
	_, err = execIn(app, tenantA, strings.Replace(insertActionVersion, "'entity_actions'", "'entity_definition'", 1), args...)
	wantRefusal(t, "a version with the type's schema entry", err, "23514", con)
	if _, err := execIn(app, tenantA, insertActionVersion, args...); err != nil {
		t.Errorf("a version with its entry: %v, want accepted", err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM entity_action_versions WHERE tenant_id = $1 AND entity_definition_id = $1", tenantA); got != "2" {
		t.Errorf("versions = %s, want 2 (the refused ones wrote nothing)", got)
	}
}

// The three audit values are accepted, near misses are not, and the lists in
// Go have them. TestP510bSubjectTypesMirrorRegistry compares the lists whole.
func TestTICK1644AuditValues(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	const entry = `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1, gen_random_uuid(), 'config', $2, $3, $1, 'x', 'system', sha256('x'))`
	for _, c := range []struct{ action, subject, con string }{
		{"publish", "entity_actions", ""},
		{"run", "action_run", ""},
		{"runs", "action_run", "audit_log_action_check"},
		{"run", "action_runs", "audit_log_subject_type_check"},
		{"publish", "entity_action", "audit_log_subject_type_check"},
	} {
		err := inRollback(super, entry, tenantA, c.action, c.subject)
		if c.con != "" {
			wantRefusal(t, c.action+" on "+c.subject, err, "23514", c.con)
		} else if err != nil {
			t.Errorf("%s on %s: %v, want accepted", c.action, c.subject, err)
		}
	}
	if !slices.Contains(audit.Actions(), audit.ActionRun) || !subjects.EntityActions.Valid() || !subjects.ActionRun.Valid() {
		t.Error("the Go lists lack run, entity_actions or action_run")
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(conname, ',' ORDER BY conname), '') FROM pg_constraint
		WHERE NOT convalidated AND conrelid IN ('audit_log'::regclass, 'entity_action_versions'::regclass, 'workflow_definition_versions'::regclass)`); got != "" {
		t.Errorf("constraints not validated: %s", got)
	}
}

// Down is refused, by the file whose data would be lost, while a pin, a version
// or an audit entry of a new kind exists. The files after it are rolled back by
// then, which loses no data, and up again restores them. Without such rows down
// restores the schema, and up again gives the same.
func TestTICK1644UpDownUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, actionChecksMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	// A version published before the migration keeps an empty pin.
	seedTenants(t, super, []string{tenantA}, nil)
	seedEntityTypes(t, super, tenantA)
	seedWorkflowDefinition(t, super, wfDefA, tenantA)
	exec(t, super, insertWorkflowVersion, tenantA, wfVerA, wfDefA, 1, wfBody, schemaSum(wfBody), tenantA, tenantA)
	schema := func() string { return strings.Join(publicSchema(t, super), "\n") }
	var before int64
	if err := super.QueryRow(t.Context(), "SELECT max(version_id) FROM goose_db_version").Scan(&before); err != nil {
		t.Fatal(err)
	}
	old := schema()

	fsys := migrationsThrough(t, actionChecksValidateMigration)
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if got := queryString(t, super, "SELECT coalesce(action_version::text, 'none') FROM workflow_definition_versions"); got != "none" {
		t.Errorf("the pin of a version published before = %s, want none", got)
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
		_, err := p.DownTo(t.Context(), before)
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

	exec(t, super, insertActionVersion, tenantA, tenantA, 1, avDoc, schemaSum(avDoc), tenantA)
	exec(t, super, pinnedWorkflowVersion(), tenantA, uuid.NewString(), wfDefA, 2, wfBody, schemaSum(wfBody), tenantA, tenantA, 1)
	refused("a pin", 20261227110200, "workflow_definition_versions has pinned rows")
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "DELETE FROM workflow_definition_versions WHERE action_version IS NOT NULL")
	refused("a document version", 20261227110100, "entity_action_versions has rows")
	exec(t, super, "DELETE FROM entity_action_versions")
	refused("an entity_actions entry", 20261227110000, "audit_log has entity_actions, action_run or run rows")
	exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'entity_actions'")
	for _, c := range [][2]string{{"run", "record"}, {"update", "action_run"}} {
		exec(t, super, `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
			VALUES ($1, gen_random_uuid(), 'record', $2, $3, $1, 'x', 'system', sha256('x'))`, tenantA, c[0], c[1])
		refused(c[0]+" on "+c[1], 20261227110000, "audit_log has entity_actions, action_run or run rows")
		exec(t, super, "DELETE FROM audit_log WHERE subject_type = 'action_run' OR action = 'run'")
	}
	exec(t, super, "RESET session_replication_role")

	if _, err := p.DownTo(t.Context(), before); err != nil {
		t.Fatalf("down: %v", err)
	}
	// Down leaves the two audit checks unvalidated, as the older downs do.
	unvalidated := func(s string) string {
		return strings.NewReplacer("_check t CHECK", "_check CHECK", "_check f CHECK", "_check CHECK", " NOT VALID", "").Replace(s)
	}
	if got := schema(); unvalidated(got) != unvalidated(old) {
		t.Errorf("schema after down:\n%s\nwant\n%s", got, old)
	}
	if _, err := migrateFS(t, m, fsys); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := schema(); got != upgraded {
		t.Errorf("schema after up again:\n%s\nwant\n%s", got, upgraded)
	}
}

// A record create reads workflow_definition_versions first and writes
// audit_log last, in one transaction. The migrations wait for one under way,
// and neither they nor the create fail: no transaction of theirs holds
// audit_log while it waits for the workflow versions.
func TestTICK1644MigrateBesideACreate(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, actionChecksMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	fsys := migrationsThrough(t, actionChecksValidateMigration)
	migrated := make(chan error, 1)
	err := inTenantTx(asRole(t, "nava_app"), tenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT count(*) FROM workflow_definition_versions"); err != nil {
			return err
		}
		go func() { migrated <- migrateOnlyFS(t, m, fsys) }()
		waitForWorkflowVersionsLock(t, super, migrated)
		_, err := tx.Exec(t.Context(), `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
			VALUES ($1, gen_random_uuid(), 'record', 'create', 'record', $1, 'x', 'system', sha256('x'))`, tenantA)
		return err
	})
	if err != nil {
		t.Errorf("the create: %v (SQLSTATE %q), want it to commit", err, sqlState(err))
	}
	if err := <-migrated; err != nil {
		t.Errorf("the migrations: %v (SQLSTATE %q), want them to finish", err, sqlState(err))
	}
}

// waitForWorkflowVersionsLock returns once a session waits for a lock on
// workflow_definition_versions, and fails if the migrations end before.
func waitForWorkflowVersionsLock(t *testing.T, super *pgx.Conn, migrated <-chan error) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); {
		select {
		case err := <-migrated:
			t.Fatalf("the migrations ended without waiting for the create: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
		if queryBool(t, super, "SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND relation = 'workflow_definition_versions'::regclass)") {
			return
		}
	}
	t.Fatal("the migrations never waited for the create")
}
