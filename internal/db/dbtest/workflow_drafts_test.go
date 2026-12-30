//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1882 (ADR-024 D1, D5, D9): workflow_drafts, a workflow's on/off state,
// the layout and names of a version, workflow_ref's retry columns and open-run
// index, and record_write_keys.way_out with the no_write action.

const (
	draftsMigration     = "20261229230000_workflow_drafts.sql"
	onOffMigration      = "20261229230100_workflow_definitions_enabled.sql"
	draftsBefore        = 20261229225959 // just before the first
	retryColumnsVersion = 20261229230300
	openRunsIndex       = "workflow_ref_open"
	maxDraftBody        = 1 << 20
	maxLayout           = 256 << 10
	maxLabels           = 64 << 10
	retryRun            = "0e000000-0000-4000-8000-0000000018a1"
	retryStep           = "0e000000-0000-4000-8000-0000000018a2"
	draftUpdateColumns  = "base_version,body,labels,layout,name,result_labels,updated_at,updated_by,version"

	// insertDraft: tenant $1, key $2, body $3, created and updated by $4.
	insertDraft = `INSERT INTO workflow_drafts (tenant_id, key, id, body, base_version, created_by, updated_by)
		VALUES ($1, $2, gen_random_uuid(), $3::json, 0, $4, $4)`
	// switchWorkflow: tenant $1, enabled $2, switched_off_at now() if $3; with
	// the audit entry the commit check wants.
	switchWorkflow = `WITH r AS (UPDATE workflow_definitions SET enabled = $2, switched_off_at = CASE WHEN $3 THEN now() END
		WHERE tenant_id = $1 RETURNING tenant_id, id) ` + workflowDefinitionEntry
	// insertRetry: tenant $1, retry_of $2, write_key_run_id $3, start_step_id $4.
	insertRetry = `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, retry_of, write_key_run_id, start_step_id)
		VALUES ($1, gen_random_uuid(), $1, 'nava.interpreter', $2, $3, $4)`
	// insertStepKey: tenant $1, key $2, action $3, record $4, whether it has
	// an audit entry $5, way_out $6. No principal wrote it.
	insertStepKey = `INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number,
		version, schema_version, audit_entry_id, way_out)
		VALUES ($1, $2, $1, $3, $4, 'TCK0000001', 1, 1, CASE WHEN $5 THEN gen_random_uuid() END, $6)`
)

// beforeDrafts returns the manifests as they were before TICK-1882 when fsys
// lacks its migrations: no workflow_drafts, and no enabled or switched_off_at
// on workflow_definitions.
func beforeDrafts(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	_, errDrafts := fs.Stat(fsys, draftsMigration)
	_, errOnOff := fs.Stat(fsys, onOffMigration)
	if errDrafts == nil && errOnOff == nil {
		return m, a
	}
	onOff := func(c string) bool { return c == "enabled" || c == "switched_off_at" }
	gm, am := *m, *a
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		if errDrafts != nil {
			delete(r.Tables, "workflow_drafts")
		}
		if privs, ok := r.Tables["workflow_definitions"]; ok && errOnOff != nil && len(privs["UPDATE"]) > 0 {
			privs = maps.Clone(privs)
			privs["UPDATE"] = slices.DeleteFunc(slices.Clone(privs["UPDATE"]), onOff)
			r.Tables["workflow_definitions"] = privs
		}
		gm.Roles[name] = r
	}
	am.Audited, am.Exempt = maps.Clone(a.Audited), maps.Clone(a.Exempt)
	if errDrafts != nil {
		delete(am.Exempt, "workflow_drafts")
	}
	if e, ok := am.Audited["workflow_definitions"]; ok && errOnOff != nil {
		e.AuditedColumns = slices.DeleteFunc(slices.Clone(e.AuditedColumns), onOff)
		am.Audited["workflow_definitions"] = e
	}
	return &gm, &am
}

// wantConstraint fails unless err has the SQLSTATE and names the constraint;
// an empty code wants success.
func wantConstraint(t *testing.T, what string, err error, code, constraint string) {
	t.Helper()
	if gotCode, gotConstraint := pgErrDetail(err); (code == "") != (err == nil) || gotCode != code || gotConstraint != constraint {
		t.Errorf("%s: %v (constraint %q), want SQLSTATE %q from %q", what, err, gotConstraint, code, constraint)
	}
}

// seedDrafts is tenants A and B with their entity types, principals, one
// published workflow and one draft each, both of the key triage.
func seedDrafts(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPipeline(t, super, tenantA, tenantB)
	for tenant, ids := range map[string][2]string{tenantA: {wfDefA, wfVerA}, tenantB: {wfDefB, wfVerB}} {
		seedWorkflowDefinition(t, super, ids[0], tenant)
		exec(t, super, insertWorkflowVersion, tenant, ids[1], ids[0], 1, wfBody, schemaSum(wfBody), tenant, tenant)
		exec(t, super, insertDraft, tenant, "triage", `{"format": "v1"}`, tenant)
	}
	return super
}

func TestTICK1882DraftsTenantIsolation(t *testing.T) {
	super := seedDrafts(t)
	app := asRole(t, "nava_app")
	seen := func(tenant string) string {
		t.Helper()
		var got string
		if err := inTenantTx(app, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT coalesce(string_agg(tenant_id::text, ','), '') FROM workflow_drafts").Scan(&got)
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := seen(tenantA); got != tenantA {
		t.Errorf("tenant A sees the drafts of %q, want its own", got)
	}
	if got := seen(""); got != "" {
		t.Errorf("without a tenant the drafts of %q are visible, want none", got)
	}
	_, err := execIn(app, tenantA, insertDraft, tenantB, "escalate", "{}", tenantB)
	wantSQLState(t, "tenant A inserts a draft for tenant B", err, "42501")
	_, err = execIn(app, "", insertDraft, tenantA, "escalate", "{}", tenantA)
	wantSQLState(t, "a draft without a tenant set", err, "42501")
	for _, q := range []string{
		"UPDATE workflow_drafts SET body = '[]' WHERE tenant_id = $1",
		"DELETE FROM workflow_drafts WHERE tenant_id = $1",
	} {
		if n, err := execIn(app, tenantA, q, tenantB); err != nil || n != 0 {
			t.Errorf("tenant A runs %s on tenant B: %d rows, %v; want 0", q, n, err)
		}
	}
	// The composite foreign keys hold the tenant of both principals.
	_, err = execIn(app, tenantA, insertDraft, tenantA, "escalate", "{}", tenantB)
	wantConstraint(t, "a draft created by tenant B's principal", err, "23503", "workflow_drafts_created_by_fkey")
	_, err = execIn(app, tenantA, "UPDATE workflow_drafts SET updated_by = $2 WHERE tenant_id = $1", tenantA, tenantB)
	wantConstraint(t, "a draft updated by tenant B's principal", err, "23503", "workflow_drafts_updated_by_fkey")
	_, err = execIn(app, tenantA, insertDraft, tenantA, "triage", "{}", tenantA)
	wantConstraint(t, "a second draft of one key", err, "23505", "workflow_drafts_pkey")

	// Control: tenant A changes and deletes its own draft, and B's stays.
	if n, err := execIn(app, tenantA, `UPDATE workflow_drafts SET body = '{"a": 1}', layout = '{}', name = 'Triage', labels = '{"s": "S"}',
		result_labels = '{"r": "R"}', base_version = 1, version = version + 1, updated_by = $1, updated_at = now() WHERE tenant_id = $1`, tenantA); err != nil || n != 1 {
		t.Errorf("tenant A saves its draft: %d rows, %v; want 1", n, err)
	}
	if n, err := execIn(app, tenantA, "DELETE FROM workflow_drafts WHERE key = 'triage'"); err != nil || n != 1 {
		t.Errorf("tenant A discards its draft: %d rows, %v; want 1", n, err)
	}
	if got := queryString(t, super, "SELECT string_agg(tenant_id || ' ' || body::text || ' ' || version, ',') FROM workflow_drafts"); got != tenantB+` {"format": "v1"} 1` {
		t.Errorf("drafts left: %s, want tenant B's, unchanged", got)
	}
}

// Who holds what, for every runtime role: nobody but nava_app touches a draft,
// switches a workflow, and nobody changes a version's or a retry's columns.
func TestTICK1882Rights(t *testing.T) {
	super := seedDrafts(t)
	for _, c := range []struct{ what, sql, want string }{
		{
			"rights on workflow_drafts", `SELECT string_agg(DISTINCT grantee || ' ' || privilege_type, ',' ORDER BY grantee || ' ' || privilege_type)
				FROM information_schema.column_privileges WHERE table_name = 'workflow_drafts' AND grantee <> 'nava_migrator' AND grantee <> 'pgadmin'`,
			"nava_app INSERT,nava_app SELECT,nava_app UPDATE",
		},
		{
			"DELETE on workflow_drafts", `SELECT string_agg(rolname, ',' ORDER BY rolname) FROM pg_roles
				WHERE has_table_privilege(oid, 'workflow_drafts', 'DELETE') AND NOT rolsuper AND rolname NOT IN ('nava_migrator', 'pg_write_all_data')`,
			"nava_app",
		},
		{
			"columns of a draft nava_app updates", `SELECT string_agg(column_name, ',' ORDER BY column_name)
				FROM information_schema.column_privileges WHERE table_name = 'workflow_drafts' AND grantee = 'nava_app' AND privilege_type = 'UPDATE'`,
			draftUpdateColumns,
		},
		{
			"who updates the new columns of the older tables", `SELECT string_agg(concat_ws(' ', grantee, table_name, column_name), ',' ORDER BY concat_ws(' ', grantee, table_name, column_name))
				FROM information_schema.column_privileges WHERE privilege_type = 'UPDATE' AND grantee LIKE 'nava\_%' AND grantee <> 'nava_migrator' AND (table_name, column_name) IN
				(('workflow_definitions', 'enabled'), ('workflow_definitions', 'switched_off_at'),
				 ('workflow_definition_versions', 'layout'), ('workflow_definition_versions', 'name'), ('workflow_definition_versions', 'labels'),
				 ('workflow_definition_versions', 'result_labels'), ('workflow_ref', 'retry_of'), ('workflow_ref', 'write_key_run_id'),
				 ('workflow_ref', 'start_step_id'), ('record_write_keys', 'way_out'))`,
			"nava_app workflow_definitions enabled,nava_app workflow_definitions switched_off_at",
		},
	} {
		if got := queryString(t, super, c.sql); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}

	refused := map[string][]string{
		"nava_app": {
			"UPDATE workflow_drafts SET tenant_id = tenant_id", "UPDATE workflow_drafts SET key = 'other'", "UPDATE workflow_drafts SET id = gen_random_uuid()",
			"UPDATE workflow_drafts SET created_by = updated_by", "UPDATE workflow_drafts SET created_at = now()",
		},
		"nava_worker": {
			"SELECT key FROM workflow_drafts", "DELETE FROM workflow_drafts", "UPDATE workflow_drafts SET body = '{}'",
			"UPDATE workflow_definitions SET enabled = false, switched_off_at = now()", "UPDATE workflow_definitions SET switched_off_at = NULL",
		},
		"nava_purge": {"SELECT key FROM workflow_drafts", "DELETE FROM workflow_drafts"},
		"nava_relay": {"SELECT key FROM workflow_drafts", "DELETE FROM workflow_drafts"},
	}
	for _, role := range []string{"nava_app", "nava_worker"} {
		refused[role] = append(refused[role],
			"UPDATE workflow_definition_versions SET layout = '{}'", "UPDATE workflow_definition_versions SET name = 'x'",
			"UPDATE workflow_definition_versions SET labels = '{}'", "UPDATE workflow_definition_versions SET result_labels = '{}'",
			"UPDATE workflow_ref SET retry_of = outbox_id", "UPDATE workflow_ref SET write_key_run_id = outbox_id", "UPDATE workflow_ref SET start_step_id = outbox_id",
			"UPDATE record_write_keys SET way_out = 'next'")
	}
	for role, statements := range refused {
		conn := asRole(t, role)
		for _, q := range statements {
			_, err := execIn(conn, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}
}

func TestTICK1882OnOff(t *testing.T) {
	super := seedDrafts(t)
	app := asRole(t, "nava_app")
	state := func() string {
		return queryString(t, super, `SELECT string_agg(enabled || ' ' || (switched_off_at IS NOT NULL), ',' ORDER BY tenant_id) FROM workflow_definitions`)
	}
	for _, c := range []struct {
		what              string
		enabled, withTime bool
		code, constraint  string
		want              string
	}{
		{"off without a time", false, false, "23514", "workflow_definitions_enabled_check", "true false,true false"},
		{"on with a time", true, true, "23514", "workflow_definitions_enabled_check", "true false,true false"},
		{"off", false, true, "", "", "false true,true false"},
		{"on again", true, false, "", "", "true false,true false"},
	} {
		_, err := execIn(app, tenantA, switchWorkflow, tenantA, c.enabled, c.withTime)
		wantConstraint(t, c.what, err, c.code, c.constraint)
		if got := state(); got != c.want {
			t.Errorf("%s: states %s, want %s", c.what, got, c.want)
		}
	}
	// Switching is audited: the commit check covers both columns.
	for _, set := range []string{"enabled = false, switched_off_at = now()", "switched_off_at = NULL"} {
		_, err := execIn(app, tenantA, "UPDATE workflow_definitions SET "+set+" WHERE tenant_id = $1", tenantA)
		wantConstraint(t, set+" with no audit entry", err, "23514", "workflow_definitions_audit_commit_check")
	}
}

// object is a JSON object whose text, as json or as jsonb, is size bytes. It
// is filled with a two-byte letter, so a limit in characters would let it pass.
func object(size int) string {
	fill := size - len(`{"a": ""}`)
	return `{"a": "` + strings.Repeat("é", fill/2) + strings.Repeat("x", fill%2) + `"}`
}

func TestTICK1882Limits(t *testing.T) {
	super := seedDrafts(t)
	type column struct {
		name, cast string
		max        int
	}
	shared := []column{{"layout", "json", maxLayout}, {"labels", "jsonb", maxLabels}, {"result_labels", "jsonb", maxLabels}}
	for table, columns := range map[string][]column{
		"workflow_drafts":              append([]column{{"body", "json", maxDraftBody}}, shared...),
		"workflow_definition_versions": shared,
	} {
		set := func(column, cast string, value any) error {
			return inRollback(super, fmt.Sprintf("UPDATE %s SET %s = $1::text::%s WHERE tenant_id = '%s'", table, column, cast, tenantA), value)
		}
		for _, c := range columns {
			constraint := table + "_" + c.name + "_check"
			if got := len(object(c.max)); got != c.max {
				t.Fatalf("object(%d) is %d bytes", c.max, got)
			}
			wantConstraint(t, table+"."+c.name+" at the limit", set(c.name, c.cast, object(c.max)), "", "")
			wantConstraint(t, table+"."+c.name+" one byte over", set(c.name, c.cast, object(c.max+1)), "23514", constraint)
			for _, v := range []string{"[]", `"text"`, "1", "null"} {
				wantConstraint(t, table+"."+c.name+" = "+v, set(c.name, c.cast, v), "23514", constraint)
			}
		}
		constraint := table + "_name_check"
		wantConstraint(t, table+".name of 200", set("name", "text", strings.Repeat("é", 200)), "", "")
		wantConstraint(t, table+".name of 201", set("name", "text", strings.Repeat("é", 201)), "23514", constraint)
		wantConstraint(t, table+".name empty", set("name", "text", ""), "23514", constraint)
	}
	for _, c := range []struct{ set, constraint string }{
		{"base_version = -1", "workflow_drafts_base_version_check"},
		{"version = 0", "workflow_drafts_version_check"},
		{"key = 'Bad'", "workflow_drafts_key_check"},
		{"key = 'a'", "workflow_drafts_key_check"},
	} {
		wantConstraint(t, c.set, inRollback(super, "UPDATE workflow_drafts SET "+c.set), "23514", c.constraint)
	}
	if got := queryString(t, super, `SELECT count(DISTINCT replace(pg_get_constraintdef(oid), ' NOT VALID', ''))::text FROM pg_constraint
		WHERE conname IN ('workflow_drafts_key_check', 'workflow_definitions_key_check')`); got != "1" {
		t.Errorf("workflow_drafts and workflow_definitions have %s rules for a key, want one", got)
	}
}

func TestTICK1882RetryColumns(t *testing.T) {
	seedDrafts(t)
	app := asRole(t, "nava_app")
	of, key, step := retryRun, runA, retryStep
	for mask := 1; mask < 7; mask++ {
		pick := func(bit int, id string) any {
			if mask&bit != 0 {
				return id
			}
			return nil
		}
		_, err := execIn(app, tenantA, insertRetry, tenantA, pick(1, of), pick(2, key), pick(4, step))
		wantConstraint(t, fmt.Sprintf("retry columns %03b", mask), err, "23514", "workflow_ref_retry_check")
	}
	_, err := execIn(app, tenantA, insertRetry, tenantA, nil, nil, nil)
	wantConstraint(t, "a run that retries nothing", err, "", "")
	_, err = execIn(app, tenantA, insertRetry, tenantA, of, key, step)
	wantConstraint(t, "a retry", err, "", "")
	_, err = execIn(app, tenantA, insertRetry, tenantA, of, key, step)
	wantConstraint(t, "a second retry of one run", err, "23505", "workflow_ref_retry_of")
	_, err = execIn(app, tenantB, insertRetry, tenantB, of, key, step)
	wantConstraint(t, "a retry of the same id in tenant B", err, "", "")
}

func TestTICK1882WriteKeys(t *testing.T) {
	super := seedDrafts(t)
	worker := asRole(t, "nava_worker")
	rec := pipelineRecord(tenantA)
	const wayOut, entry, action, unique = "record_write_keys_way_out_check", "record_write_keys_audit_entry_check", "record_write_keys_action_check", "record_write_keys_actor_key"
	for _, c := range []struct {
		what, key, action string
		entry             bool
		wayOut            any
		code, constraint  string
	}{
		{"a saved step", "saved", "update", true, "next", "", ""},
		{"a rejected step", "rejected", "no_write", false, "on_rejected", "", ""},
		{"a step without a match", "no-match", "no_write", false, "on_no_match", "", ""},
		{"no_write without way_out", "x", "no_write", false, nil, "23514", wayOut},
		{"a create with way_out", "x", "create", true, "next", "23514", wayOut},
		{"another way out", "x", "update", true, "on_timeout", "23514", wayOut},
		{"an update without an audit entry", "x", "update", false, "next", "23514", entry},
		{"a create without an audit entry", "x", "create", false, nil, "23514", entry},
		{"another action", "x", "delete", true, nil, "23514", action},
		{"no_write after the same key saved", "saved", "no_write", false, "next", "23505", unique},
		{"a save after the same key wrote nothing", "rejected", "update", true, "next", "23505", unique},
		{"no_write twice", "rejected", "no_write", false, "on_rejected", "23505", unique},
	} {
		_, err := execIn(worker, tenantA, insertStepKey, tenantA, c.key, c.action, rec, c.entry, c.wayOut)
		wantConstraint(t, c.what, err, c.code, c.constraint)
	}
	// The insert of the release before (store.InsertWriteKey).
	for _, role := range []string{"nava_app", "nava_worker"} {
		for _, a := range []string{"create", "update"} {
			_, err := execIn(asRole(t, role), tenantA, insertKeyBy, tenantA, role+a, a, rec, tenantA)
			wantConstraint(t, role+" inserts a "+a+" as before", err, "", "")
		}
	}
	if got := queryString(t, super, "SELECT count(*) || ' ' || count(way_out) FROM record_write_keys"); got != "7 3" {
		t.Errorf("keys and ways out = %s, want 7 3", got)
	}
}

// draft:check counts the open runs of one definition; the index answers it
// alone, as nava_app under forced row security.
func TestTICK1882OpenRunsPlan(t *testing.T) {
	super := seedDrafts(t)
	exec(t, super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, step_id, closed_at)
		SELECT t, gen_random_uuid(), t, 'nava.interpreter', md5('d' || n % 20)::uuid, md5('s' || n % 7)::uuid, CASE WHEN n % 10 <> 0 THEN now() END
		FROM unnest($1::uuid[]) t, generate_series(1, 20000) n`, []string{tenantA, tenantB})
	exec(t, super, "VACUUM ANALYZE workflow_ref")
	app := asRole(t, "nava_app")
	const count = "SELECT count(*) FROM workflow_ref WHERE tenant_id = '" + tenantA + "' AND definition_id = md5('d10')::uuid AND closed_at IS NULL"
	var raw, plan string
	var n int
	if err := inTenantTx(app, tenantA, func(tx pgx.Tx) error {
		ctx := context.Background()
		if err := tx.QueryRow(ctx, count).Scan(&n); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+count).Scan(&raw); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+count)
		if err != nil {
			return err
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		plan = strings.Join(lines, "\n")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	t.Logf("40,000 runs in two tenants, as nava_app:\n%s", plan)
	types, indexes, err := planNodes(raw)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1000 || !slices.Equal(indexes, []string{openRunsIndex}) || slices.Contains(types, "Seq Scan") {
		t.Errorf("%d open runs through %v on %v, want 1000 through %s alone", n, types, indexes, openRunsIndex)
	}
}

// Up over rows of before, down and up again. Up: every workflow is on, the
// other new columns are empty, no table is rewritten, and the lookups of
// eventsink.go and internal/datesweep find what they found. Down restores the
// schema and grants of before. publicSchema lists both.
func TestTICK1882UpDownUp(t *testing.T) {
	m := freshCluster(t)
	before := migrationsBefore(t, draftsMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPipeline(t, super, tenantA, tenantB)
	dateBody := `{"format": "v1", "trigger": {"on": "date.due", "entity": "ticket", "field": "due", "offset": "P0D"}}`
	dateVersion := strings.Replace(insertWorkflowVersion, "'record.created'", "'date.due'", 1)
	for _, tenant := range []string{tenantA, tenantB} {
		seedWorkflowDefinition(t, super, wfDefA, tenant)
		seedWorkflowDefinition(t, super, dsDef, tenant)
		exec(t, super, insertWorkflowVersion, tenant, wfVerA, wfDefA, 1, wfBody, schemaSum(wfBody), tenant, tenant)
		exec(t, super, dateVersion, tenant, wfVerB, dsDef, 1, dateBody, schemaSum(dateBody), tenant, tenant)
		exec(t, super, "INSERT INTO date_sweep_state (tenant_id, definition_id, sweep_from) VALUES ($1, $2, '2026-12-18')", tenant, dsDef)
		exec(t, super, insertKeyBy, tenant, "before", "update", pipelineRecord(tenant), tenant)
	}
	old := publicSchema(t, super)

	const tables = "'workflow_definitions', 'workflow_definition_versions', 'workflow_ref', 'record_write_keys'"
	files := func() string {
		return queryString(t, super, "SELECT string_agg(relname || ' ' || relfilenode, ',' ORDER BY relname) FROM pg_class WHERE relname IN ("+tables+") AND relkind = 'r'")
	}
	// triggeredSQL, targetsSQL and anyTriggerSQL, for tenant A.
	lookups := func() string {
		t.Helper()
		var got []string
		if err := inTenantTx(asRole(t, "nava_worker"), tenantA, func(tx pgx.Tx) error {
			for _, q := range []string{
				`SELECT v.definition_id || ' ' || v.id || ' ' || v.trigger_on || ' ' || (v.body->'trigger')::text || ' ' || coalesce(t.time_zone, '') FROM workflow_definition_versions v
				 JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
				 JOIN tenants t ON t.id = v.tenant_id
				 WHERE v.tenant_id = $1 AND v.trigger_entity_definition_id = $1 AND v.trigger_on IN ('record.created', 'date.due') ORDER BY v.definition_id`,
				`SELECT s.definition_id || ' ' || v.id || ' ' || (v.body->'trigger')::text || ' ' || v.trigger_entity_definition_id || ' ' || s.sweep_from
				 FROM date_sweep_state s JOIN workflow_definitions d ON d.tenant_id = s.tenant_id AND d.id = s.definition_id
				 JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
				 WHERE s.tenant_id = $1 AND v.trigger_on = 'date.due' ORDER BY s.definition_id`,
				`SELECT 'any ' || EXISTS (SELECT 1 FROM workflow_definition_versions v
				 JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
				 WHERE v.tenant_id = $1 AND v.trigger_on = 'date.due')`,
			} {
				rows, err := tx.Query(context.Background(), q, tenantA)
				if err != nil {
					return err
				}
				lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
				if err != nil {
					return err
				}
				got = append(got, lines...)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return strings.Join(got, "\n")
	}
	oldFiles, oldLookups := files(), lookups()
	if n := strings.Count(oldLookups, "\n") + 1; n != 4 {
		t.Fatalf("control: the lookups find %d rows, want 4:\n%s", n, oldLookups)
	}

	applied := func(when string) {
		t.Helper()
		for _, c := range []struct{ what, sql, want string }{
			{"definitions, on, off times", "SELECT concat_ws(' ', count(*), count(*) FILTER (WHERE enabled), count(switched_off_at)) FROM workflow_definitions", "4 4 0"},
			{"versions, new values", "SELECT concat_ws(' ', count(*), count(layout) + count(name) + count(labels) + count(result_labels)) FROM workflow_definition_versions", "4 0"},
			{"runs, new values", "SELECT concat_ws(' ', count(*), count(retry_of) + count(write_key_run_id) + count(start_step_id)) FROM workflow_ref", "2 0"},
			{"write keys, audit entries, ways out", "SELECT concat_ws(' ', count(*), count(audit_entry_id), count(way_out)) FROM record_write_keys", "2 2 0"},
			{"constraints not validated", "SELECT count(*)::text FROM pg_constraint WHERE NOT convalidated AND conrelid::regclass::text IN ('workflow_drafts', " + tables + ")", "0"},
			{"the new indexes", `SELECT string_agg(pg_get_indexdef(indexrelid) || ' ' || indisvalid, E'\n' ORDER BY indexrelid::regclass::text) FROM pg_index
				WHERE indexrelid IN (to_regclass('workflow_ref_retry_of'), to_regclass('workflow_ref_open'))`,
				"CREATE INDEX workflow_ref_open ON public.workflow_ref USING btree (tenant_id, definition_id, step_id, outbox_id) WHERE (closed_at IS NULL) true\n" +
					"CREATE UNIQUE INDEX workflow_ref_retry_of ON public.workflow_ref USING btree (tenant_id, retry_of) WHERE (retry_of IS NOT NULL) true"},
		} {
			if got := queryString(t, super, c.sql); got != c.want {
				t.Errorf("%s: %s = %s, want %s", when, c.what, got, c.want)
			}
		}
		if got := lookups(); got != oldLookups {
			t.Errorf("%s: the lookups find\n%s\nwant\n%s", when, got, oldLookups)
		}
	}
	if _, err := migrateFS(t, m, migrationsThrough(t, "20261229230700_workflow_ref_open_index.sql")); err != nil {
		t.Fatalf("up: %v", err)
	}
	applied("up")
	if got := files(); got != oldFiles {
		t.Errorf("up rewrote a table: %s, was %s", got, oldFiles)
	}
	upgraded := publicSchema(t, super)

	if _, err := draftsRollback(t, m).DownTo(t.Context(), draftsBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("the grants of before, after down: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after down:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if got := lookups(); got != oldLookups {
		t.Errorf("after down the lookups find\n%s\nwant\n%s", got, oldLookups)
	}
	if _, err := migrateFS(t, m, migrationsThrough(t, "20261229230700_workflow_ref_open_index.sql")); err != nil {
		t.Fatalf("up again: %v", err)
	}
	applied("up again")
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}

func draftsRollback(t *testing.T, m *grants.Manifest) *goose.Provider {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// retryIndexState: "true true" when workflow_ref_retry_of exists, unique and valid.
const retryIndexState = "SELECT coalesce((SELECT concat_ws(' ', indisunique::text, indisvalid::text) FROM pg_index WHERE indexrelid = to_regclass('workflow_ref_retry_of')), 'missing')"

// A retry written after the index's file is undone is still refused, by the
// file that drops the columns.
func TestTICK1882DownRefusesLateRetry(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPipeline(t, super, tenantA, tenantB)
	p := draftsRollback(t, m)
	if _, err := p.DownTo(t.Context(), retryColumnsVersion); err != nil {
		t.Fatalf("down to the retry columns: %v", err)
	}
	if got := queryString(t, super, retryIndexState); got != "missing" {
		t.Fatalf("control: workflow_ref_retry_of is %q, want missing", got)
	}
	exec(t, super, insertRetry, tenantB, retryRun, retryRun, retryStep)
	_, err := p.DownTo(t.Context(), draftsBefore)
	if sqlState(err) != "55006" || !strings.Contains(err.Error(), "workflow_ref has retries") {
		t.Fatalf("down: %v, want refused with 55006, naming the retries", err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM workflow_ref WHERE start_step_id IS NOT NULL"); got != "1" {
		t.Errorf("after the refused down: %s retries, want 1", got)
	}
}

// Down refuses while a row exists that the older schema cannot hold, keeps
// that row, and drops layouts, names, labels and the way_out of a saved change
// without asking.
func TestTICK1882DownRefuses(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPipeline(t, super, tenantA, tenantB)
	seedWorkflowDefinition(t, super, wfDefB, tenantB)
	exec(t, super, insertWorkflowVersion, tenantB, wfVerB, wfDefB, 1, wfBody, schemaSum(wfBody), tenantB, tenantB)
	exec(t, super, "UPDATE workflow_definition_versions SET layout = '{}', name = 'Triage', labels = '{}', result_labels = '{}'")
	rec := pipelineRecord(tenantB)
	exec(t, super, insertStepKey, tenantB, "saved", "update", rec, true, "on_rejected")

	exec(t, super, insertStepKey, tenantB, "refused", "no_write", rec, false, "on_rejected")
	exec(t, super, insertRetry, tenantB, retryRun, retryRun, retryStep)
	exec(t, super, switchWorkflow, tenantB, false, true)
	exec(t, super, insertDraft, tenantB, "triage", "{}", tenantB)

	p := draftsRollback(t, m)
	// In the order the migrations are undone.
	for _, c := range []struct{ table, reason, find, clear string }{
		{"workflow_ref", "retries", "SELECT count(*)::text FROM workflow_ref WHERE retry_of IS NOT NULL", "DELETE FROM workflow_ref WHERE retry_of IS NOT NULL"},
		{"record_write_keys", "no_write", "SELECT count(*)::text FROM record_write_keys WHERE action = 'no_write'", "DELETE FROM record_write_keys WHERE action = 'no_write'"},
		{"workflow_definitions", "switched off", "SELECT count(*)::text FROM workflow_definitions WHERE NOT enabled", ""},
		{"workflow_drafts", "drafts", "SELECT count(*)::text FROM workflow_drafts", "DELETE FROM workflow_drafts"},
	} {
		_, err := p.DownTo(t.Context(), draftsBefore)
		if sqlState(err) != "55006" || !strings.Contains(err.Error(), c.table) || !strings.Contains(err.Error(), c.reason) {
			t.Fatalf("down: %v, want refused with 55006, naming %s and %q", err, c.table, c.reason)
		}
		if got := queryString(t, super, c.find); got != "1" {
			t.Errorf("%s after the refused down: %s rows, want 1", c.table, got)
		}
		if got := queryString(t, super, "SELECT relforcerowsecurity::text FROM pg_class WHERE oid = $1::regclass", c.table); got != "true" {
			t.Errorf("the refused down left %s without forced row security", c.table)
		}
		if c.reason == "retries" {
			if got := queryString(t, super, retryIndexState); got != "true true" {
				t.Errorf("after the refused down workflow_ref_retry_of is unique, valid = %q, want true true", got)
			}
		}
		if c.clear == "" {
			exec(t, super, switchWorkflow, tenantB, true, false)
		} else {
			exec(t, super, c.clear)
		}
	}
	if _, err := p.DownTo(t.Context(), draftsBefore); err != nil {
		t.Fatalf("down once nothing refuses it: %v", err)
	}
	if got := queryString(t, super, `SELECT concat_ws(' ', (SELECT count(*) FROM record_write_keys WHERE audit_entry_id IS NOT NULL),
		(SELECT count(*) FROM workflow_definition_versions), to_regclass('workflow_drafts') IS NULL)`); got != "1 1 t" {
		t.Errorf("after down: keys, versions, drafts gone = %s, want 1 1 t", got)
	}
}
