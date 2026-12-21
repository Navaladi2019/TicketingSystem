//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// P19-02 (TICK-1575, ADR-019 D11, annex sections 2 and 4): date_sweep_head,
// date_sweep_state and date_trigger_fired, the date.due trigger value, and
// the restart / date_sweep audit values.

const (
	dateSweepMigration = "20261218140000_date_sweep.sql"
	// dateSweepBefore is the version just before it, so DownTo rolls back
	// the pair (the tables and their validate step).
	dateSweepBefore = 20261217100000

	dsDef = "0e000000-0000-4000-8000-0000000019d1" // a workflow definition in both tenants
	dsOut = "0e000000-0000-4000-8000-0000000019e1" // an outbox id
)

// dateSweepTables lists the three tables the migration creates.
func dateSweepTables() []string {
	return []string{"date_sweep_head", "date_sweep_state", "date_trigger_fired"}
}

// beforeDateSweep leaves the three tables out of both manifests when fsys
// lacks the migration, so a run that stops at an earlier version applies
// only grants on tables it has created.
func beforeDateSweep(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, dateSweepMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range dateSweepTables() {
			delete(r.Tables, tbl)
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Exempt = maps.Clone(a.Exempt)
	for _, tbl := range dateSweepTables() {
		delete(am.Exempt, tbl)
	}
	return &gm, &am
}

// seedDateSweep writes, as the superuser, tenants A and B with their
// pipeline records, the definition dsDef in each, and one row of each table
// per tenant on the tenant's own pipeline record.
func seedDateSweep(t *testing.T, super *pgx.Conn) {
	t.Helper()
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPipeline(t, super, tenantA, tenantB)
	seedWorkflowDefinition(t, super, dsDef, tenantA, tenantB)
	for _, tenant := range []string{tenantA, tenantB} {
		exec(t, super, "INSERT INTO date_sweep_head (tenant_id, next_outbox_id, next_at) VALUES ($1, $2, now() + interval '1 hour')", tenant, dsOut)
		exec(t, super, "INSERT INTO date_sweep_state (tenant_id, definition_id, sweep_from) VALUES ($1, $2, '2026-12-18')", tenant, dsDef)
		exec(t, super, "INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES ($1, $2, $3, '2027-01-17', 'started')",
			tenant, pipelineRecord(tenant), dsDef)
	}
}

// inRollback runs sql in a superuser transaction that always rolls back.
func inRollback(super *pgx.Conn, sql string, args ...any) error {
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, sql, args...)
	return err
}

// checkValues lists the quoted values of a CHECK's IN list, sorted.
func checkValues(t *testing.T, super *pgx.Conn, table, con string) []string {
	t.Helper()
	d := queryString(t, super, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = $1::regclass AND conname = $2`, table, con)
	var out []string
	for _, m := range regexp.MustCompile(`'([^']*)'::text`).FindAllStringSubmatch(d, -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return out
}

// Trigger and audit checks: date.due accepted, date.soon refused; restart on
// date_sweep accepted; the Go lists match the database; every new constraint
// is validated.
func TestP1902TriggerAndAuditChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA)
	seedWorkflowDefinition(t, super, wfDefA, tenantA)

	version := func(on string) string {
		return strings.Replace(insertWorkflowVersion, "'record.created'", "'"+on+"'", 1)
	}
	body := `{"format": "v1", "trigger": {"on": "date.due", "entity": "ticket", "field": "due", "offset": "-P30D"}}`
	if err := inRollback(super, version("date.due"), tenantA, wfVerA, wfDefA, 2, body, schemaSum(body), tenantA, tenantA); err != nil {
		t.Errorf("a date.due version: %v, want accepted", err)
	}
	err := inRollback(super, version("date.soon"), tenantA, wfVerA, wfDefA, 2, body, schemaSum(body), tenantA, tenantA)
	if code, con := pgErrDetail(err); code != "23514" || con != "workflow_definition_versions_trigger_on_check" {
		t.Errorf("a date.soon version: %v (constraint %q), want 23514 on workflow_definition_versions_trigger_on_check", err, con)
	}

	entry := `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source)
		VALUES ($1, gen_random_uuid(), 'audit', $2, $3, $1, 'admin', 'user')`
	if err := inRollback(super, entry, tenantA, "restart", "date_sweep"); err != nil {
		t.Errorf("a restart entry on date_sweep: %v, want accepted", err)
	}
	for _, c := range []struct{ action, subject, con string }{
		{"restarted", "date_sweep", "audit_log_action_check"},
		{"restart", "date_sweeps", "audit_log_subject_type_check"},
	} {
		err := inRollback(super, entry, tenantA, c.action, c.subject)
		if code, con := pgErrDetail(err); code != "23514" || con != c.con {
			t.Errorf("%s on %s: %v (constraint %q), want 23514 on %s", c.action, c.subject, err, con, c.con)
		}
	}

	triggers := slices.Sorted(slices.Values(def.Triggers()))
	if got := checkValues(t, super, "workflow_definition_versions", "workflow_definition_versions_trigger_on_check"); !slices.Equal(got, triggers) {
		t.Errorf("trigger_on CHECK = %v, def.Triggers() = %v", got, triggers)
	}
	if !slices.Contains(audit.Actions(), audit.ActionRestart) || !slices.Contains(audit.SubjectTypes(), audit.SubjectDateSweep) {
		t.Errorf("audit.Actions or audit.SubjectTypes lacks restart or date_sweep")
	}
	// TestP510bSubjectTypesMirrorRegistry compares both audit lists whole.

	if got := queryString(t, super, `SELECT coalesce(string_agg(conrelid::regclass::text || '.' || conname, ',' ORDER BY conname), '')
		FROM pg_constraint WHERE NOT convalidated AND conname IN ('workflow_definition_versions_trigger_on_check',
			'audit_log_action_check', 'audit_log_subject_type_check')
			OR conrelid IN ('date_sweep_head'::regclass, 'date_sweep_state'::regclass, 'date_trigger_fired'::regclass) AND NOT convalidated`); got != "" {
		t.Errorf("constraints not validated: %s", got)
	}
}

// Table rules: the fired key is unique, outcome is closed and required, and a
// head sets both next_* or neither.
func TestP1902TableRules(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedDateSweep(t, super)
	recA := pipelineRecord(tenantA)

	fired := "INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES ($1, $2, $3, $4, $5)"
	for _, c := range []struct {
		what, due string
		outcome   any
		code, con string
	}{
		{"a second fired row with the same key", "2027-01-17", "skipped", "23505", "date_trigger_fired_pkey"},
		{"an unknown outcome", "2027-01-18", "fired", "23514", "date_trigger_fired_outcome_check"},
		{"a NULL outcome", "2027-01-18", nil, "23502", ""},
	} {
		err := inRollback(super, fired, tenantA, recA, dsDef, c.due, c.outcome)
		if code, con := pgErrDetail(err); code != c.code || con != c.con {
			t.Errorf("%s: %v (constraint %q), want %s %s", c.what, err, con, c.code, c.con)
		}
	}
	for _, o := range []string{"started", "skipped", "refused"} {
		if err := inRollback(super, fired, tenantA, recA, dsDef, "2027-02-01", o); err != nil {
			t.Errorf("outcome %s: %v, want accepted", o, err)
		}
	}
	// A renewed contract fires again for its new date.
	if err := inRollback(super, fired, tenantA, recA, dsDef, "2028-01-17", "started"); err != nil {
		t.Errorf("the same record and definition on a new date: %v, want accepted", err)
	}

	for _, set := range []string{"next_at = NULL", "next_outbox_id = NULL"} {
		err := inRollback(super, "UPDATE date_sweep_head SET "+set+" WHERE tenant_id = $1", tenantA)
		if code, con := pgErrDetail(err); code != "23514" || con != "date_sweep_head_next_check" {
			t.Errorf("a head with %s: %v (constraint %q), want 23514 on date_sweep_head_next_check", set, err, con)
		}
	}
	if err := inRollback(super, "UPDATE date_sweep_head SET next_at = NULL, next_outbox_id = NULL WHERE tenant_id = $1", tenantA); err != nil {
		t.Errorf("an ended chain (both NULL): %v, want accepted", err)
	}
	if got := queryString(t, super, `SELECT version || ',' || (sweep_from IS NULL) || ',' || (swept_through IS NULL) || ',' || (last_completed_at IS NOT NULL)
		FROM date_sweep_head h JOIN date_sweep_state s USING (tenant_id) WHERE tenant_id = $1`, tenantA); got != "0,false,true,true" {
		t.Errorf("defaults (version, sweep_from NULL, swept_through NULL, last_completed_at set) = %s, want 0,false,true,true", got)
	}
}

// Two tenants, each table, nava_app and nava_worker: tenant A never reads,
// inserts, updates or deletes B's rows, and with no tenant set sees none.
func TestP1902TenantIsolation(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedDateSweep(t, super)
	recB := pipelineRecord(tenantB)

	type probe struct {
		roles []string // the roles granted the command
		sql   string
		args  []any
	}
	updates := map[string]probe{
		"date_sweep_head":  {[]string{"nava_app", "nava_worker"}, "UPDATE date_sweep_head SET next_at = NULL, next_outbox_id = NULL WHERE tenant_id = $1", []any{tenantB}},
		"date_sweep_state": {[]string{"nava_app", "nava_worker"}, "UPDATE date_sweep_state SET swept_through = '2030-01-01' WHERE tenant_id = $1", []any{tenantB}},
	}
	deletes := map[string]probe{
		"date_sweep_state": {[]string{"nava_app"}, "DELETE FROM date_sweep_state WHERE tenant_id = $1", []any{tenantB}},
	}
	inserts := map[string]probe{
		"date_sweep_head":    {[]string{"nava_app"}, "INSERT INTO date_sweep_head (tenant_id) VALUES ($1)", []any{tenantC}},
		"date_sweep_state":   {[]string{"nava_app"}, "INSERT INTO date_sweep_state (tenant_id, definition_id) VALUES ($1, $1)", []any{tenantB}},
		"date_trigger_fired": {[]string{"nava_app", "nava_worker"}, "INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES ($1, $2, $3, '2027-03-01', 'started')", []any{tenantB, recB, dsDef}},
	}
	// tenantC has no head: the insert can only fail on the policy.
	seedTenants(t, super, nil, []string{tenantC})

	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, tbl := range dateSweepTables() {
			what := role + " " + tbl
			count := "SELECT count(*)::text || ':' || count(*) FILTER (WHERE tenant_id = '" + tenantB + "')::text FROM " + tbl
			var got string
			if err := inTenantTx(conn, tenantA, func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), count).Scan(&got) }); err != nil || got != "1:0" {
				t.Errorf("%s in tenant A reads %s rows (all:B's), %v; want 1:0", what, got, err)
			}
			if err := inTenantTx(conn, "", func(tx pgx.Tx) error { return tx.QueryRow(context.Background(), count).Scan(&got) }); err != nil || got != "0:0" {
				t.Errorf("%s with no tenant reads %s rows, %v; want 0:0", what, got, err)
			}
			if p, ok := updates[tbl]; ok && slices.Contains(p.roles, role) {
				if n, err := execIn(conn, tenantA, p.sql, p.args...); err != nil || n != 0 {
					t.Errorf("%s in tenant A updates B's rows: %d, %v; want 0 rows", what, n, err)
				}
			}
			if p, ok := deletes[tbl]; ok && slices.Contains(p.roles, role) {
				if n, err := execIn(conn, tenantA, p.sql, p.args...); err != nil || n != 0 {
					t.Errorf("%s in tenant A deletes B's rows: %d, %v; want 0 rows", what, n, err)
				}
			}
			if p, ok := inserts[tbl]; ok && slices.Contains(p.roles, role) {
				_, err := execIn(conn, tenantA, p.sql, p.args...)
				wantSQLState(t, what+" in tenant A inserts a row for another tenant", err, "42501")
				_, err = execIn(conn, "", p.sql, p.args...)
				wantSQLState(t, what+" with no tenant inserts", err, "42501")
			}
		}
	}
	if got := queryString(t, super, `SELECT (SELECT count(*) FROM date_sweep_head WHERE tenant_id = $1 AND next_at IS NOT NULL)
		|| ',' || (SELECT count(*) FROM date_sweep_state WHERE tenant_id = $1 AND swept_through IS NULL)
		|| ',' || (SELECT count(*) FROM date_trigger_fired WHERE tenant_id = $1)
		|| ',' || (SELECT count(*) FROM date_sweep_head WHERE tenant_id = $2)`, tenantB, tenantC); got != "1,1,1,0" {
		t.Errorf("tenant B's rows after the probes (head, state, fired) and C's heads = %s, want 1,1,1,0", got)
	}
	if got := queryString(t, super, `SELECT string_agg(relname || ':' || relrowsecurity || relforcerowsecurity, ',' ORDER BY relname)
		FROM pg_class WHERE relname = ANY($1)`, dateSweepTables()); got != "date_sweep_head:truetrue,date_sweep_state:truetrue,date_trigger_fired:truetrue" {
		t.Errorf("RLS enabled and forced = %s", got)
	}
}

// CI-10, direct insert: a row with tenant A's tenant_id and tenant B's record
// or definition is refused by the composite foreign key, though the policy
// passes it.
func TestP1902CrossTenantForeignKeys(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedDateSweep(t, super)
	// Ids only tenant B holds.
	recB, defB := "0b000000-0000-4000-8000-0000000019b1", "0b000000-0000-4000-8000-0000000019b2"
	exec(t, super, withRecordEntry("INSERT INTO records (tenant_id, id) VALUES ($1, $2)"), tenantB, recB)
	seedWorkflowDefinition(t, super, defB, tenantB)

	for _, c := range []struct {
		what, role, sql, con string
		args                 []any
	}{
		{"a fired row naming B's record", "nava_worker",
			"INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES ($1, $2, $3, '2027-01-17', 'started')",
			"date_trigger_fired_record_fkey", []any{tenantA, recB, dsDef}},
		{"a fired row naming B's definition", "nava_worker",
			"INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES ($1, $2, $3, '2027-01-17', 'started')",
			"date_trigger_fired_definition_fkey", []any{tenantA, pipelineRecord(tenantA), defB}},
		{"a state row naming B's definition", "nava_app",
			"INSERT INTO date_sweep_state (tenant_id, definition_id) VALUES ($1, $2)",
			"date_sweep_state_definition_fkey", []any{tenantA, defB}},
	} {
		_, err := execIn(asRole(t, c.role), tenantA, c.sql, c.args...)
		if code, con := pgErrDetail(err); code != "23503" || con != c.con {
			t.Errorf("%s: %v (constraint %q), want 23503 on %s", c.what, err, con, c.con)
		}
	}
	if got := queryString(t, super, `SELECT string_agg(conrelid::regclass::text || ':' || pg_get_constraintdef(oid), E'\n' ORDER BY conrelid::regclass::text, conname)
		FROM pg_constraint WHERE contype = 'f' AND conrelid = ANY($1::regclass[])`, dateSweepTables()); got != strings.Join([]string{
		"date_sweep_head:FOREIGN KEY (tenant_id) REFERENCES tenants(id)",
		"date_sweep_state:FOREIGN KEY (tenant_id, definition_id) REFERENCES workflow_definitions(tenant_id, id)",
		"date_trigger_fired:FOREIGN KEY (tenant_id, definition_id) REFERENCES workflow_definitions(tenant_id, id)",
		"date_trigger_fired:FOREIGN KEY (tenant_id, record_id) REFERENCES records(tenant_id, id)",
	}, "\n") {
		t.Errorf("foreign keys (each with tenant_id, no ON DELETE rule):\n%s", got)
	}
}

// Purge role: sees the heads of any tenant that are 11 minutes overdue, not
// 9 minutes or NULL, and only tenant_id and next_at. The policy is
// datesweep.DeadPredicate.
func TestP1902PurgePolicyIsDeadPredicate(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB, tenantC}, nil)
	for _, h := range []struct{ tenant, at string }{
		{tenantA, "now() - interval '11 minutes'"}, {tenantB, "now() - interval '9 minutes'"}, {tenantC, "NULL"},
	} {
		exec(t, super, "INSERT INTO date_sweep_head (tenant_id, next_outbox_id, next_at) VALUES ($1, CASE WHEN "+h.at+" IS NULL THEN NULL ELSE $2::uuid END, "+h.at+")", h.tenant, dsOut)
	}
	purge := asRole(t, "nava_purge")
	if got := queryString(t, purge, "SELECT coalesce(string_agg(tenant_id::text, ',' ORDER BY tenant_id), '') FROM date_sweep_head"); got != tenantA {
		t.Errorf("nava_purge sees heads %q, want only tenant A's, 11 minutes overdue", got)
	}
	if got := queryString(t, purge, "SELECT count(*)::text FROM date_sweep_head WHERE "+datesweep.DeadPredicate); got != "1" {
		t.Errorf("nava_purge with DeadPredicate: %s heads, want 1", got)
	}
	for _, col := range []string{"version", "next_outbox_id", "*"} {
		_, err := purge.Exec(context.Background(), "SELECT "+col+" FROM date_sweep_head")
		wantSQLState(t, "nava_purge reads "+col, err, "42501")
	}
	_, err := purge.Exec(context.Background(), "UPDATE date_sweep_head SET next_at = now()")
	wantSQLState(t, "nava_purge updates a head", err, "42501")

	qual := queryString(t, super, `SELECT qual FROM pg_policies WHERE tablename = 'date_sweep_head' AND policyname = 'date_sweep_head_purge_select'`)
	if qual != datesweep.DeadPolicyQual {
		t.Errorf("policy qual = %q, want datesweep.DeadPolicyQual %q", qual, datesweep.DeadPolicyQual)
	}
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range []string{
		"CREATE TEMP TABLE dead (next_at timestamptz) ON COMMIT DROP",
		"CREATE POLICY dead ON dead USING (" + datesweep.DeadPredicate + ")",
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.QueryRow(ctx, "SELECT qual FROM pg_policies WHERE tablename = 'dead' AND policyname = 'dead'").Scan(&qual); err != nil {
		t.Fatal(err)
	}
	if qual != datesweep.DeadPolicyQual {
		t.Errorf("DeadPredicate deparses to %q, want DeadPolicyQual %q", qual, datesweep.DeadPolicyQual)
	}
}

// Grants: every privilege on the three tables is the annex 4 table, the
// least that works; anything else, for any role, is refused.
func TestP1902Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	got := strings.Split(queryString(t, super, `
		WITH t AS (SELECT oid, relname, relowner, relacl FROM pg_class WHERE relname = ANY($1)),
		g AS (
			SELECT t.relname, a.grantee, a.privilege_type AS priv, '' AS col
			FROM t, aclexplode(t.relacl) a WHERE t.relacl IS NOT NULL AND a.grantee <> t.relowner
			UNION ALL
			SELECT t.relname, a.grantee, a.privilege_type, '(' || att.attname || ')'
			FROM t JOIN pg_attribute att ON att.attrelid = t.oid AND att.attnum > 0, aclexplode(att.attacl) a
			WHERE att.attacl IS NOT NULL AND a.grantee <> t.relowner)
		SELECT string_agg(coalesce(r.rolname, 'PUBLIC') || ':' || relname || ':' || priv || col, ',')
		FROM g LEFT JOIN pg_roles r ON r.oid = g.grantee`, dateSweepTables()), ",")
	slices.Sort(got)
	want := []string{
		"nava_app:date_sweep_head:INSERT", "nava_app:date_sweep_head:SELECT",
		"nava_app:date_sweep_head:UPDATE(next_at)", "nava_app:date_sweep_head:UPDATE(next_outbox_id)", "nava_app:date_sweep_head:UPDATE(version)",
		"nava_app:date_sweep_state:DELETE", "nava_app:date_sweep_state:INSERT", "nava_app:date_sweep_state:SELECT",
		"nava_app:date_sweep_state:UPDATE(last_completed_at)", "nava_app:date_sweep_state:UPDATE(sweep_from)", "nava_app:date_sweep_state:UPDATE(swept_through)",
		"nava_app:date_trigger_fired:INSERT", "nava_app:date_trigger_fired:SELECT",
		"nava_purge:date_sweep_head:SELECT(next_at)", "nava_purge:date_sweep_head:SELECT(tenant_id)",
		"nava_worker:date_sweep_head:SELECT",
		"nava_worker:date_sweep_head:UPDATE(next_at)", "nava_worker:date_sweep_head:UPDATE(next_outbox_id)", "nava_worker:date_sweep_head:UPDATE(version)",
		"nava_worker:date_sweep_state:SELECT",
		"nava_worker:date_sweep_state:UPDATE(last_completed_at)", "nava_worker:date_sweep_state:UPDATE(swept_through)",
		"nava_worker:date_trigger_fired:INSERT", "nava_worker:date_trigger_fired:SELECT",
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("privileges on the date-sweep tables:\n got %v\nwant %v", got, want)
	}

	// A few of the refusals, executed (42501 before any row is touched).
	seedDateSweep(t, super)
	for _, c := range []struct{ role, sql string }{
		{"nava_worker", "INSERT INTO date_sweep_head (tenant_id) VALUES ($1)"},
		{"nava_worker", "UPDATE date_sweep_state SET sweep_from = NULL WHERE tenant_id = $1"},
		{"nava_worker", "INSERT INTO date_sweep_state (tenant_id, definition_id) VALUES ($1, $1)"},
		{"nava_worker", "DELETE FROM date_sweep_state WHERE tenant_id = $1"},
		{"nava_app", "DELETE FROM date_sweep_head WHERE tenant_id = $1"},
		{"nava_app", "UPDATE date_sweep_head SET tenant_id = tenant_id WHERE tenant_id = $1"},
		{"nava_app", "UPDATE date_trigger_fired SET outcome = 'skipped' WHERE tenant_id = $1"},
		{"nava_app", "DELETE FROM date_trigger_fired WHERE tenant_id = $1"},
		{"nava_relay", "SELECT 1 FROM date_trigger_fired WHERE tenant_id = $1"},
		{"nava_onboard", "SELECT 1 FROM date_sweep_head WHERE tenant_id = $1"},
		{"nava_erasure", "DELETE FROM date_trigger_fired WHERE tenant_id = $1"},
		{"nava_audit_reader", "SELECT 1 FROM date_sweep_state WHERE tenant_id = $1"},
	} {
		_, err := execIn(asRole(t, c.role), tenantA, c.sql, tenantA)
		wantSQLState(t, c.role+": "+c.sql, err, "42501")
	}
}

// Upgrade: up, down and up again with record.created definitions present;
// down refuses while a date.due version exists; after the migration, the
// release before can still publish a record.created workflow.
func TestP1902UpDownUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, dateSweepMigration)); err != nil {
		t.Fatalf("migrate to before %s: %v", dateSweepMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedWorkflowDefinition(t, super, wfDefA, tenantA)
	exec(t, super, insertWorkflowVersion, tenantA, wfVerA, wfDefA, 1, wfBody, schemaSum(wfBody), tenantA, tenantA)

	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		return queryString(t, super, `SELECT (SELECT count(*) FROM pg_class WHERE relname = ANY($1) AND relnamespace = 'public'::regnamespace)::text
			|| ',' || (SELECT string_agg((pg_get_constraintdef(oid) LIKE '%date.due%' OR pg_get_constraintdef(oid) LIKE '%restart%'
				OR pg_get_constraintdef(oid) LIKE '%date_sweep%')::text || ':' || convalidated::text, ',' ORDER BY conname)
				FROM pg_constraint WHERE conname IN ('workflow_definition_versions_trigger_on_check', 'audit_log_action_check', 'audit_log_subject_type_check')
				AND conrelid IN ('workflow_definition_versions'::regclass, 'audit_log'::regclass))
			|| ',' || (SELECT count(*) FROM workflow_definition_versions)::text`, dateSweepTables())
	}
	const up, down = "3,true:true,true:true,true:true,1", "0,false:false,false:false,false:false,1"
	if got := state(); got != up {
		t.Fatalf("up: %s, want %s", got, up)
	}

	// Down refuses while a version uses date.due.
	body := `{"format": "v1", "trigger": {"on": "date.due", "entity": "ticket", "field": "due", "offset": "P0D"}}`
	dateDue := strings.Replace(insertWorkflowVersion, "'record.created'", "'date.due'", 1)
	exec(t, super, dateDue, tenantA, wfVerB, wfDefA, 2, body, schemaSum(body), tenantA, tenantA)
	if _, err := p.DownTo(t.Context(), dateSweepBefore); err == nil || !strings.Contains(err.Error(), "date.due rows") {
		t.Fatalf("down with a date.due version: %v, want refused", err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM pg_class WHERE relname = ANY($1)", dateSweepTables()); got != "3" {
		t.Fatalf("a refused down left %s tables, want 3 (rolled back)", got)
	}
	exec(t, super, `SET session_replication_role = replica`)
	exec(t, super, `DELETE FROM workflow_definition_versions WHERE trigger_on = 'date.due'`)
	exec(t, super, `RESET session_replication_role`)

	if _, err := p.DownTo(t.Context(), dateSweepBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := state(); got != down {
		t.Errorf("down: %s, want %s (the narrower CHECKs are NOT VALID)", got, down)
	}
	if _, err := p.Up(t.Context()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := state(); got != up {
		t.Errorf("up again: %s, want %s", got, up)
	}
	// The release before publishes a record.created workflow as it always has.
	app := asRole(t, "nava_app")
	if _, err := execIn(app, tenantB, insertWorkflowDefinition, tenantB, wfDefB, "triage"); err != nil {
		t.Fatalf("tenant B creates a definition: %v", err)
	}
	if _, err := execIn(app, tenantB, insertWorkflowVersion, tenantB, wfVerB, wfDefB, 1, wfBody, schemaSum(wfBody), tenantB, tenantB); err != nil {
		t.Errorf("tenant B publishes a record.created version after the migration: %v", err)
	}
}

// Plans (annex 2, The sweep's query): after VACUUM ANALYZE on 20,000
// records, as nava_worker, the sweep's page of due records over a three-day
// window, fired records left out, is an index-only scan of rfv_ts_value, and
// of records_px_ts_1_plain for a promoted field; the fired check is a probe
// of date_trigger_fired_pkey. Dates are midnight UTC, one per record, over
// 1,000 days; 2,000 records have fired.
func TestP1902SweepPlans(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedEntityTypes(t, super, tenantA, tenantB)
	seedWorkflowDefinition(t, super, dsDef, tenantA, tenantB)
	const field = "0190a000-0000-7000-8000-0000000019ff"
	for _, s := range []string{
		// No auto-analyze during the load: its snapshot would keep VACUUM
		// from marking the new pages all-visible.
		"ALTER TABLE records SET (autovacuum_enabled = false)",
		"ALTER TABLE rfv_ts SET (autovacuum_enabled = false)",
		"ALTER TABLE date_trigger_fired SET (autovacuum_enabled = false)",
		"SET session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, created_by, updated_at, px_ts_1, px_list_at)
			SELECT tn::uuid, md5(tn || '/' || g)::uuid, tn::uuid, 1, 'TCK' || lpad(g::text, 7, '0'), 'new', tn::uuid, now(),
			       timestamptz '2026-01-01 00:00:00+00' + (g %% 1000) * interval '1 day', now()
			FROM unnest(ARRAY['%s', '%s']::text[]) tn, generate_series(1, 10000) g`, tenantA, tenantB),
		fmt.Sprintf(`INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
			SELECT tenant_id, '%s', id, 0, px_ts_1 FROM records WHERE px_ts_1 IS NOT NULL`, field),
		// Five years of yearly firing per record (the due dates one to five
		// years back), and this year's date for one record in ten.
		fmt.Sprintf(`INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
			SELECT tenant_id, id, '%s', (px_ts_1 AT TIME ZONE 'UTC')::date - y * 365, 'started' FROM records, generate_series(1, 5) y
			WHERE px_ts_1 IS NOT NULL`, dsDef),
		fmt.Sprintf(`INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
			SELECT tenant_id, id, '%s', (px_ts_1 AT TIME ZONE 'UTC')::date, 'started' FROM records
			WHERE px_ts_1 IS NOT NULL AND number::text LIKE '%%0'`, dsDef),
		"RESET session_replication_role",
	} {
		exec(t, super, s)
	}
	// VACUUM marks a page all-visible only once no snapshot in the database
	// predates its rows; an autovacuum worker's ANALYZE of another table can
	// hold one. Repeat until the visibility map is complete.
	for _, tbl := range []string{"records", "rfv_ts", "date_trigger_fired"} {
		for try := 0; ; try++ {
			exec(t, super, "VACUUM ANALYZE "+tbl)
			if queryBool(t, super, "SELECT relallvisible = relpages FROM pg_class WHERE oid = $1::regclass", tbl) {
				break
			}
			if try == 50 {
				t.Fatalf("%s: VACUUM left pages not all-visible after %d tries", tbl, try)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	if got := queryString(t, super, "SELECT (SELECT count(*) FROM records WHERE px_ts_1 IS NOT NULL) || ',' || (SELECT count(*) FROM date_trigger_fired)"); got != "20000,102000" {
		t.Fatalf("seeded records, fired = %s, want 20000,102000", got)
	}
	t.Logf("date_trigger_fired: %s bytes a row with its key (heap and primary key over 102,000 rows)",
		queryString(t, super, "SELECT round(pg_total_relation_size('date_trigger_fired')::numeric / 102000)::text"))
	t.Logf("pages (relpages:relallvisible): %s", queryString(t, super, `SELECT string_agg(relname || '=' || relpages || ':' || relallvisible, ' ' ORDER BY relname)
		FROM pg_class WHERE relname IN ('records', 'rfv_ts', 'date_trigger_fired')`))
	from, to := "2026-06-01 00:00:00+00", "2026-06-04 00:00:00+00"
	// notFired leaves out the records already fired for their date.
	notFired := func(rec, due string) string {
		return fmt.Sprintf(`NOT EXISTS (SELECT 1 FROM date_trigger_fired f WHERE f.tenant_id = '%s' AND f.record_id = %s
			AND f.definition_id = '%s' AND f.due_value = (%s AT TIME ZONE 'UTC')::date)`, tenantA, rec, dsDef, due)
	}
	for _, c := range []struct{ name, q, index string }{
		{"rfv_ts", fmt.Sprintf(`SELECT v.value, v.record_id FROM rfv_ts v WHERE v.tenant_id = '%s' AND v.field_id = '%s'
			AND v.value > '%s' AND v.value <= '%s' AND `+notFired("v.record_id", "v.value")+`
			ORDER BY v.value, v.record_id LIMIT 500`, tenantA, field, from, to), "rfv_ts_value"},
		{"px_ts_1", fmt.Sprintf(`SELECT r.px_ts_1, r.id FROM records r WHERE r.tenant_id = '%s' AND r.entity_definition_id = '%s'
			AND r.px_ts_1 > '%s' AND r.px_ts_1 <= '%s' AND `+notFired("r.id", "r.px_ts_1")+`
			ORDER BY r.px_ts_1, r.id LIMIT 500`, tenantA, tenantA, from, to), "records_px_ts_1_plain"},
	} {
		var raw, text string
		err := inTenantTx(asRole(t, "nava_worker"), tenantA, func(tx pgx.Tx) error {
			if err := tx.QueryRow(context.Background(), "EXPLAIN (FORMAT JSON) "+c.q).Scan(&raw); err != nil {
				return err
			}
			rows, err := tx.Query(context.Background(), "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF) "+c.q)
			if err != nil {
				return err
			}
			lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
			text = strings.Join(lines, "\n")
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		t.Logf("%s plan as nava_worker:\n%s", c.name, text)
		types, indexes, err := planNodes(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(types, "Index Only Scan") || !slices.Contains(indexes, c.index) || slices.Contains(types, "Seq Scan") {
			t.Errorf("%s plan nodes %v on %v, want an Index Only Scan of %s and no Seq Scan", c.name, types, indexes, c.index)
		}
		if !slices.Contains(indexes, "date_trigger_fired_pkey") {
			t.Errorf("%s: the fired check reads %v, want date_trigger_fired_pkey", c.name, indexes)
		}
	}
}
