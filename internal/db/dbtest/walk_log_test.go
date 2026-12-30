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

	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

// TICK-1957 (ADR-024 D6, D8, D11; ADR-024-E1 E1-5): workflow_walk_log,
// workflow_ref's needs_attention_at and chain of starters, and nava_app's
// right to stop an open run.

const (
	stopMigration         = "20261230020000_workflow_ref_stop_starters.sql"
	walkLogMigration      = "20261230020100_workflow_walk_log.sql"
	walkValidateMigration = "20261230020200_workflow_ref_starters_validate.sql"
	walkBefore            = 20261229230700 // just before the first

	runOfB   = "0e000000-0000-4000-8000-0000000019b1"
	walkStep = "0e000000-0000-4000-8000-0000000019c1"
	walkExit = "0e000000-0000-4000-8000-0000000019c2"

	// insertWalk: tenant $1, run $2, walk_step_id $3; it reached that step.
	insertWalk = `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES ($1, $2, $3, ARRAY[$3]::uuid[])`
	stopRun    = "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1"
	// oldAppPolicy is the rule workflow_ref_update_app had until TICK-1957.
	oldAppPolicy = `USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
		WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)`
)

// beforeWalkLog returns the manifests as they were before TICK-1957 when fsys
// lacks its migrations.
func beforeWalkLog(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, stopMigration); err != nil {
		m = withoutRunColumns(fsys, m, stopMigration, "needs_attention_at")
		gm := *m
		gm.Roles = maps.Clone(m.Roles)
		app := gm.Roles["nava_app"]
		app.Tables = maps.Clone(app.Tables)
		ref := maps.Clone(app.Tables["workflow_ref"])
		ref["UPDATE"] = slices.DeleteFunc(slices.Clone(ref["UPDATE"]), func(c string) bool { return c == "closed_at" || c == "outcome" })
		app.Tables["workflow_ref"] = ref
		gm.Roles["nava_app"] = app
		m = &gm
	}
	if _, err := fs.Stat(fsys, walkLogMigration); err != nil {
		gm, am := *m, *a
		gm.Roles = make(map[string]grants.Role, len(m.Roles))
		for name, r := range m.Roles {
			r.Tables = maps.Clone(r.Tables)
			delete(r.Tables, "workflow_walk_log")
			gm.Roles[name] = r
		}
		am.Exempt = maps.Clone(a.Exempt)
		delete(am.Exempt, "workflow_walk_log")
		m, a = &gm, &am
	}
	return m, a
}

// seedRuns is tenants A and B with one open run each of a known id, runA and
// runOfB, with one walk each, and tenant A's closed run runB.
func seedRuns(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	const insert = "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, closed_at, outcome) VALUES ($1, $2, $1, 'nava.interpreter', %s)"
	exec(t, super, fmt.Sprintf(insert, "NULL, NULL"), tenantA, runA)
	exec(t, super, fmt.Sprintf(insert, "now() - interval '1 hour', 'completed'"), tenantA, runB)
	exec(t, super, fmt.Sprintf(insert, "NULL, NULL"), tenantB, runOfB)
	exec(t, super, insertWalk, tenantA, runA, walkStep)
	exec(t, super, insertWalk, tenantB, runOfB, walkStep)
	return super
}

// rowsIn counts the rows q returns in a tenant transaction.
func rowsIn(conn *pgx.Conn, tenant, q string, args ...any) (int, error) {
	n := 0
	err := inTenantTx(conn, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(context.Background(), q, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			n++
		}
		return rows.Err()
	})
	return n, err
}

// wantPolicyRefusal fails unless a row-level security policy refused the
// statement. A missing grant has the same SQLSTATE and another message.
func wantPolicyRefusal(t *testing.T, what string, err error) {
	t.Helper()
	if sqlState(err) != "42501" || !strings.Contains(err.Error(), "row-level security policy") {
		t.Errorf("%s: %v, want SQLSTATE 42501 from a row-level security policy", what, err)
	}
}

func TestTICK1957WalkLogTenantIsolation(t *testing.T) {
	super := seedRuns(t)
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, c := range []struct {
			what, tenant, where string
			want                int
		}{
			{"its own log", tenantA, "true", 1},
			{"B's log", tenantA, "tenant_id = '" + tenantB + "'", 0},
			{"B's log by its run", tenantA, "run_id = '" + runOfB + "'", 0},
			{"any log without a tenant", "", "true", 0},
		} {
			if n, err := rowsIn(conn, c.tenant, "SELECT 1 FROM workflow_walk_log WHERE "+c.where); err != nil || n != c.want {
				t.Errorf("%s reads %s: %d rows, %v; want %d", role, c.what, n, err, c.want)
			}
		}
	}
	worker := asRole(t, "nava_worker")
	_, err := execIn(worker, tenantA, insertWalk, tenantB, runOfB, walkExit)
	wantPolicyRefusal(t, "A's worker logs a walk for B", err)
	_, err = execIn(worker, "", insertWalk, tenantA, runA, walkExit)
	wantPolicyRefusal(t, "a walk without a tenant set", err)
	// The composite foreign key holds the tenant.
	_, err = execIn(worker, tenantA, insertWalk, tenantA, runOfB, walkExit)
	wantConstraint(t, "A's walk of B's run", err, "23503", "workflow_walk_log_run_fkey")
	for _, tenant := range []string{tenantA, ""} {
		if n, err := execIn(worker, tenant, "UPDATE workflow_walk_log SET steps = steps || steps WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
			t.Errorf("the worker of tenant %q changes B's log: %d rows, %v; want 0", tenant, n, err)
		}
	}
	// Control: the worker logs a walk and changes its steps.
	if n, err := execIn(worker, tenantA, insertWalk, tenantA, runA, walkExit); err != nil || n != 1 {
		t.Errorf("the worker logs a walk: %d rows, %v; want 1", n, err)
	}
	if n, err := execIn(worker, tenantA, "UPDATE workflow_walk_log SET steps = steps || $1::uuid WHERE walk_step_id = $1", walkExit); err != nil || n != 1 {
		t.Errorf("the worker changes the steps: %d rows, %v; want 1", n, err)
	}
	if got := queryString(t, super, "SELECT string_agg(cardinality(steps)::text, ',' ORDER BY tenant_id = '"+tenantA+"' DESC, walk_step_id) FROM workflow_walk_log"); got != "1,2,1" {
		t.Errorf("steps of A's two walks and B's = %s, want 1,2,1", got)
	}
}

func TestTICK1957Rights(t *testing.T) {
	super := seedRuns(t)
	for _, c := range []struct{ what, sql, want string }{
		{
			"rights on the log", `SELECT string_agg(DISTINCT grantee || ' ' || privilege_type, ',' ORDER BY grantee || ' ' || privilege_type)
				FROM information_schema.column_privileges WHERE table_name = 'workflow_walk_log' AND grantee NOT IN ('nava_migrator', 'pgadmin')`,
			"nava_app SELECT,nava_worker INSERT,nava_worker SELECT,nava_worker UPDATE",
		},
		{
			"columns of the log that may be updated", `SELECT string_agg(grantee || ' ' || column_name, ',') FROM information_schema.column_privileges
				WHERE table_name = 'workflow_walk_log' AND privilege_type = 'UPDATE' AND grantee NOT IN ('nava_migrator', 'pgadmin')`,
			"nava_worker steps",
		},
		{
			"DELETE on the log", `SELECT coalesce(string_agg(rolname, ','), '') FROM pg_roles
				WHERE has_table_privilege(oid, 'workflow_walk_log', 'DELETE') AND NOT rolsuper AND rolname NOT IN ('nava_migrator', 'pg_write_all_data')`,
			"",
		},
		{
			"who updates the run's columns", `SELECT string_agg(grantee || ' ' || column_name, ',' ORDER BY grantee, column_name) FROM information_schema.column_privileges
				WHERE table_name = 'workflow_ref' AND privilege_type = 'UPDATE' AND grantee LIKE 'nava\_%' AND grantee <> 'nava_migrator'
				AND (grantee <> 'nava_worker' OR column_name IN ('needs_attention_at', 'starter_version_ids', 'starter_step_ids'))`,
			"nava_app closed_at,nava_app outcome,nava_app signal_seq,nava_worker needs_attention_at",
		},
	} {
		if got := queryString(t, super, c.sql); got != c.want {
			t.Errorf("%s: %s, want %s", c.what, got, c.want)
		}
	}

	refused := map[string][]string{
		"nava_app": {
			"INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES ('" + tenantA + "', '" + runA + "', '" + walkExit + "', '{" + walkExit + "}')",
			"UPDATE workflow_walk_log SET steps = steps", "DELETE FROM workflow_walk_log",
			"UPDATE workflow_ref SET needs_attention_at = now()", "UPDATE workflow_ref SET needs_attention_at = NULL",
		},
		"nava_worker": {
			"UPDATE workflow_walk_log SET at = now()", "UPDATE workflow_walk_log SET from_step_id = walk_step_id",
			"UPDATE workflow_walk_log SET from_exit = walk_step_id", "UPDATE workflow_walk_log SET tenant_id = tenant_id",
			"UPDATE workflow_walk_log SET run_id = run_id", "UPDATE workflow_walk_log SET walk_step_id = walk_step_id",
			"DELETE FROM workflow_walk_log",
		},
		"nava_purge": {"SELECT run_id FROM workflow_walk_log", "DELETE FROM workflow_walk_log"},
		"nava_relay": {"SELECT run_id FROM workflow_walk_log", "DELETE FROM workflow_walk_log"},
	}
	for _, role := range []string{"nava_app", "nava_worker"} {
		refused[role] = append(refused[role],
			"UPDATE workflow_ref SET starter_version_ids = '{}', starter_step_ids = '{}'",
			"UPDATE workflow_ref SET starter_version_ids = NULL", "UPDATE workflow_ref SET starter_step_ids = NULL")
	}
	for role, statements := range refused {
		conn := asRole(t, role)
		for _, q := range statements {
			_, err := execIn(conn, tenantA, q)
			wantSQLState(t, role+": "+q, err, "42501")
		}
	}

	worker := asRole(t, "nava_worker")
	for _, c := range []struct{ value, want string }{{"now()", "true"}, {"NULL", "false"}} {
		if n, err := execIn(worker, tenantA, "UPDATE workflow_ref SET needs_attention_at = "+c.value+" WHERE outbox_id = $1", runA); err != nil || n != 1 {
			t.Errorf("the worker sets needs_attention_at to %s: %d rows, %v; want 1", c.value, n, err)
		}
		if got := queryString(t, super, "SELECT (needs_attention_at IS NOT NULL)::text FROM workflow_ref WHERE outbox_id = $1", runA); got != c.want {
			t.Errorf("needs_attention_at after %s is set = %s, want %s", c.value, got, c.want)
		}
	}
}

func TestTICK1957WalkLogLimits(t *testing.T) {
	seedRuns(t)
	worker := asRole(t, "nava_worker")
	const from, steps = "workflow_walk_log_from_check", "workflow_walk_log_steps_check"
	const u = "'" + walkExit + "'::uuid"
	for _, c := range []struct{ what, from, exit, steps, code, constraint string }{
		{"the first walk", "NULL", "NULL", "ARRAY[" + u + "]", "", ""},
		{"a later walk", u, u, "ARRAY[" + u + ", " + u + "]", "", ""},
		{"only from_step_id", u, "NULL", "ARRAY[" + u + "]", "23514", from},
		{"only from_exit", "NULL", u, "ARRAY[" + u + "]", "23514", from},
		{"no steps", "NULL", "NULL", "'{}'", "23514", steps},
		{"steps NULL", "NULL", "NULL", "NULL", "23502", ""},
		{"a NULL inside", "NULL", "NULL", "ARRAY[" + u + ", NULL]", "23514", steps},
		{"two dimensions", "NULL", "NULL", "ARRAY[ARRAY[" + u + "], ARRAY[" + u + "]]", "23514", steps},
	} {
		_, err := execIn(worker, tenantA, `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, from_step_id, from_exit, steps)
			VALUES ($1, $2, gen_random_uuid(), `+c.from+", "+c.exit+", "+c.steps+")", tenantA, runA)
		wantConstraint(t, c.what, err, c.code, c.constraint)
	}
	_, err := execIn(worker, tenantA, "UPDATE workflow_walk_log SET steps = '{}'")
	wantConstraint(t, "an update to no steps", err, "23514", steps)
	_, err = execIn(worker, tenantA, insertWalk, tenantA, runA, walkStep)
	wantConstraint(t, "the same walk twice", err, "23505", "workflow_walk_log_pkey")
}

// ADR-024-E1, test 7: nava_app may stop an open run of its tenant, at the
// transaction's now(), and change nothing else about how a run ends.
func TestTICK1957AppStopsOnlyOpenRuns(t *testing.T) {
	super := seedRuns(t)
	app := asRole(t, "nava_app")
	state := func() string {
		return queryString(t, super, `SELECT string_agg(concat_ws(' ', closed_at IS NOT NULL, outcome, signal_seq), ',' ORDER BY outbox_id)
			FROM workflow_ref WHERE outbox_id IN ($1, $2, $3)`, runA, runB, runOfB)
	}
	const before = "f 0,t completed 0,f 0"
	if got := state(); got != before {
		t.Fatalf("control: runs = %s, want %s", got, before)
	}
	for _, set := range []string{
		"closed_at = now(), outcome = 'completed'",
		"closed_at = now(), outcome = 'failed'",
		"outcome = 'stopped'",
		"outcome = 'failed'",
		"closed_at = now()",
		"closed_at = now() - interval '1 microsecond', outcome = 'stopped'",
		"closed_at = now() - interval '31 days', outcome = 'stopped'",
		"closed_at = now() + interval '1 day', outcome = 'stopped'",
		"closed_at = 'infinity', outcome = 'stopped'",
		"closed_at = '-infinity', outcome = 'stopped'",
	} {
		_, err := execIn(app, tenantA, "UPDATE workflow_ref SET "+set+" WHERE outbox_id = $1", runA)
		wantPolicyRefusal(t, set, err)
	}
	for _, column := range []string{"failure_code = 'other'", "failed_step_id = outbox_id", "record_id = record_id", "step_id = NULL", "kind = 'k'"} {
		_, err := execIn(app, tenantA, "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped', "+column+" WHERE outbox_id = $1", runA)
		wantSQLState(t, "a stop that also sets "+column, err, "42501")
	}

	// The closed run, tenant B's run, and any run without a tenant.
	for _, c := range []struct{ what, tenant, run string }{
		{"a closed run", tenantA, runB},
		{"B's run", tenantA, runOfB},
		{"a run without a tenant set", "", runA},
	} {
		for _, q := range []string{
			stopRun,
			"UPDATE workflow_ref SET closed_at = NULL, outcome = NULL WHERE outbox_id = $1",
			"UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE outbox_id = $1",
		} {
			if n, err := execIn(app, c.tenant, q, c.run); err != nil || n != 0 {
				t.Errorf("%s: %s: %d rows, %v; want 0", c.what, q, n, err)
			}
		}
		for _, lock := range []string{"UPDATE", "NO KEY UPDATE", "SHARE", "KEY SHARE"} {
			if n, err := rowsIn(app, c.tenant, "SELECT 1 FROM workflow_ref WHERE outbox_id = $1 FOR "+lock, c.run); err != nil || n != 0 {
				t.Errorf("%s: FOR %s: %d rows, %v; want 0", c.what, lock, n, err)
			}
		}
	}
	for run, want := range map[string]int{runOfB: 0, runB: 1} {
		if n, err := rowsIn(app, tenantA, "SELECT 1 FROM workflow_ref WHERE outbox_id = $1", run); err != nil || n != want {
			t.Errorf("tenant A reads run %s: %d rows, %v; want %d", run, n, err, want)
		}
	}
	if got := state(); got != before {
		t.Errorf("runs after the refusals = %s, want %s", got, before)
	}

	// Control: lock, take a signal number, then stop.
	if n, err := rowsIn(app, tenantA, "SELECT 1 FROM workflow_ref WHERE outbox_id = $1 FOR UPDATE", runA); err != nil || n != 1 {
		t.Errorf("lock an open run: %d rows, %v; want 1", n, err)
	}
	for _, q := range []string{"UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE outbox_id = $1", stopRun} {
		if n, err := execIn(app, tenantA, q, runA); err != nil || n != 1 {
			t.Errorf("%s: %d rows, %v; want 1", q, n, err)
		}
	}
	if got, want := state(), "t stopped 1,t completed 0,f 0"; got != want {
		t.Errorf("runs after the stop = %s, want %s", got, want)
	}
}

// PostgreSQL joins permissive policies with OR, so a second update policy for
// nava_app would undo the rule on stops. The catalogue gate accepts any policy
// with the plain tenant test, so this counts them.
func TestTICK1957OneAppUpdatePolicy(t *testing.T) {
	seedRuns(t)
	super := superNava(t)
	const policies = `SELECT string_agg(policyname, ',' ORDER BY policyname) FROM pg_policies
		WHERE schemaname = 'public' AND tablename = 'workflow_ref' AND cmd IN ('UPDATE', 'ALL') AND roles && '{nava_app,public}'::name[]`
	if got := queryString(t, super, policies); got != "workflow_ref_update_app" {
		t.Errorf("nava_app's update policies on workflow_ref: %s, want workflow_ref_update_app alone", got)
	}
}

// The catalogue gate pins the policy: with the older rule, or without the
// policy, migrate.Run refuses the database.
func TestTICK1957PolicyIsPinned(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	for _, c := range []struct{ change, want string }{
		{"", ""},
		{"ALTER POLICY workflow_ref_update_app ON workflow_ref " + oldAppPolicy, "workflow_ref_update_app = "},
		{"DROP POLICY workflow_ref_update_app ON workflow_ref", "public.workflow_ref.workflow_ref_update_app is missing"},
	} {
		tx, err := super.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if c.change != "" {
			if _, err := tx.Exec(t.Context(), c.change); err != nil {
				t.Fatal(err)
			}
		}
		problems, _, err := catalog.PolicyProblems(t.Context(), tx)
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := strings.Join(problems, "\n")
		if err != nil || (c.want == "") != (got == "") || !strings.HasPrefix(got, c.want) {
			t.Errorf("after %q: problems %q, %v; want %q", c.change, got, err, c.want)
		}
	}
}

func TestTICK1957Starters(t *testing.T) {
	super := seedRuns(t)
	const u, check = "'" + walkExit + "'::uuid", "workflow_ref_starters_check"
	const one, two = "ARRAY[" + u + "]", "ARRAY[" + u + ", " + u + "]"
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, c := range []struct{ what, versions, steps, code string }{
			{"not recorded", "NULL", "NULL", ""},
			{"no starter", "'{}'", "'{}'", ""},
			{"one starter", one, one, ""},
			{"two starters", two, two, ""},
			{"only versions", one, "NULL", "23514"},
			{"only steps", "NULL", one, "23514"},
			{"empty and NULL", "'{}'", "NULL", "23514"},
			{"NULL and empty", "NULL", "'{}'", "23514"},
			{"different lengths", two, one, "23514"},
			{"empty and one", "'{}'", one, "23514"},
			{"a NULL version", "ARRAY[" + u + ", NULL]", two, "23514"},
			{"a NULL step", two, "ARRAY[NULL, " + u + "]", "23514"},
			{"two dimensions", "ARRAY[" + one + ", " + one + "]", "ARRAY[" + one + ", " + one + "]", "23514"},
			{"one side in two dimensions", "ARRAY[" + one + ", " + one + "]", two, "23514"},
		} {
			constraint := ""
			if c.code != "" {
				constraint = check
			}
			_, err := execIn(conn, tenantA, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, starter_version_ids, starter_step_ids)
				VALUES ($1, gen_random_uuid(), $1, 'nava.interpreter', `+c.versions+", "+c.steps+")", tenantA)
			wantConstraint(t, role+": "+c.what, err, c.code, constraint)
		}
	}
	// No default: a producer that does not know the chain stores NULL.
	if got := queryString(t, super, "SELECT concat_ws(' ', count(*), count(starter_version_ids), count(starter_step_ids)) FROM workflow_ref WHERE outbox_id = $1", runA); got != "1 0 0" {
		t.Errorf("a run written without the chain: rows, versions, steps = %s, want 1 0 0", got)
	}
}

func TestTICK1957PurgeTakesTheLog(t *testing.T) {
	super := seedRuns(t)
	exec(t, super, insertWalk, tenantA, runB, walkStep)
	exec(t, super, "UPDATE workflow_ref SET closed_at = now() - interval '31 days', outcome = 'completed' WHERE outbox_id IN ($1, $2)", runA, runOfB)
	exec(t, super, "UPDATE workflow_ref SET closed_at = now() - interval '29 days' WHERE outbox_id = $1", runB)
	for _, r := range newPurger(t, purgePool(t), purge.Options{}).Once(t.Context()) {
		if r.Err != nil || (r.Table == purge.TableWorkflowRef && r.Deleted != 2) {
			t.Errorf("purge %s: %d rows, %v", r.Table, r.Deleted, r.Err)
		}
	}
	if got := queryString(t, super, "SELECT string_agg(run_id::text, ',') FROM workflow_walk_log"); got != runB {
		t.Errorf("the log after the purge names %s, want %s alone, closed 29 days ago", got, runB)
	}
}

// Up over rows of before, down and up again: no rewrite, the older runs have no
// chain, and down restores the schema, the rights and the policy of before.
// publicSchema lists all three.
func TestTICK1957UpDownUp(t *testing.T) {
	m := freshCluster(t)
	before, after := migrationsBefore(t, stopMigration), migrationsThrough(t, walkValidateMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, closed_at, outcome) VALUES ($1, $2, $1, 'nava.interpreter', now(), 'failed')", tenantA, runA)
	old := publicSchema(t, super)
	const filenode = "SELECT pg_relation_filenode('workflow_ref')::text"
	oldFile := queryString(t, super, filenode)

	applied := func(when string) {
		t.Helper()
		if got := queryString(t, super, "SELECT concat_ws(' ', count(*), count(needs_attention_at), count(starter_version_ids), count(starter_step_ids)) FROM workflow_ref"); got != "3 0 0 0" {
			t.Errorf("%s: runs, attention, versions, steps = %s, want 3 0 0 0", when, got)
		}
		if got := queryString(t, super, `SELECT string_agg(conname || ' ' || convalidated, ',' ORDER BY conname) FROM pg_constraint
			WHERE conname IN ('workflow_ref_starters_check', 'workflow_walk_log_from_check', 'workflow_walk_log_steps_check', 'workflow_walk_log_run_fkey')`); got !=
			"workflow_ref_starters_check true,workflow_walk_log_from_check true,workflow_walk_log_run_fkey true,workflow_walk_log_steps_check true" {
			t.Errorf("%s: constraints and whether they are validated: %s", when, got)
		}
		if got := queryString(t, super, filenode); got != oldFile {
			t.Errorf("%s: workflow_ref was rewritten", when)
		}
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	applied("up")
	upgraded := publicSchema(t, super)

	exec(t, super, insertWalk, tenantA, runA, walkStep) // down drops it without asking
	if _, err := draftsRollback(t, m).DownTo(t.Context(), walkBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	// Down alone, before any older release applies its grants: the older policy
	// must not meet the newer right to close a run.
	if got := queryString(t, super, `SELECT string_agg(column_name, ',' ORDER BY column_name) FROM information_schema.column_privileges
		WHERE table_name = 'workflow_ref' AND grantee = 'nava_app' AND privilege_type = 'UPDATE'`); got != "signal_seq" {
		t.Errorf("after down nava_app may update %s, want signal_seq", got)
	}
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("the grants of before, after down: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after down:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up again: %v", err)
	}
	applied("up again")
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}
