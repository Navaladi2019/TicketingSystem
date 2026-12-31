//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1345 (ADR-012 D11, ADR-021 "Saving workflow positions"):
// workflow_ref.signal_seq, its seed and grants, and the unique index that
// refuses a repeated signal number.

const (
	signalSeqMigration      = "20261227110000_workflow_ref_signal_seq.sql"
	signalSeqIndexMigration = "20261227110100_outbox_interpreter_target_seq.sql"
	// signalSeqBefore is the version just before the pair.
	signalSeqBefore = 20261225100100

	runA = "0e000000-0000-4000-8000-0000000013a1"
	runB = "0e000000-0000-4000-8000-0000000013a2"

	// insertSignal: tenant $1, target_key $2, target_seq $3.
	insertSignal = `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
		VALUES (gen_random_uuid(), $1, 'nava.interpreter.signal', gen_random_uuid()::text, $2, $3)`
	forcedTables = `SELECT string_agg(relname, ',' ORDER BY relname) FROM pg_class
		WHERE relname IN ('outbox', 'records', 'workflow_ref') AND relkind = 'r' AND relrowsecurity AND relforcerowsecurity`
)

// beforeSignalSeq is m without the grants on workflow_ref.signal_seq when
// fsys lacks its migration.
func beforeSignalSeq(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	return withoutRunColumns(fsys, m, signalSeqMigration, "signal_seq")
}

// withoutRunColumns is m without the UPDATE grants on the workflow_ref columns
// cols when fsys lacks the migration that adds them.
func withoutRunColumns(fsys fs.FS, m *grants.Manifest, migration string, cols ...string) *grants.Manifest {
	if _, err := fs.Stat(fsys, migration); err == nil {
		return m
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["workflow_ref"]; ok {
			r.Tables = maps.Clone(r.Tables)
			p := maps.Clone(privs)
			if left := slices.DeleteFunc(slices.Clone(p["UPDATE"]), func(c string) bool { return slices.Contains(cols, c) }); len(left) > 0 {
				p["UPDATE"] = left
			} else {
				delete(p, "UPDATE")
			}
			r.Tables["workflow_ref"] = p
		}
		gm.Roles[name] = r
	}
	return &gm
}

// The pair up, down and up again: open runs are seeded with their record's
// version, closed ones stay at 0, each tenant from its own record; down
// restores the schema of before; the grants manifest applies and the
// catalogue gate passes each time.
func TestTICK1345SeedUpDownUp(t *testing.T) {
	m := freshCluster(t)
	before := migrationsBefore(t, signalSeqMigration)
	// Later migrations stay out: a down of theirs may leave a check unvalidated.
	after := migrationsThrough(t, takenSignalMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "SET session_replication_role = replica") // no audit entry for a bare version
	exec(t, super, "UPDATE records SET version = CASE tenant_id WHEN $1::uuid THEN 7 ELSE 3 END", tenantA)
	exec(t, super, "RESET session_replication_role")
	exec(t, super, "DELETE FROM workflow_ref")
	for _, tenant := range []string{tenantA, tenantB} {
		exec(t, super, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, $2, $1, 'nava.interpreter')", tenant, runA)
		exec(t, super, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, closed_at) VALUES ($1, $2, $1, 'nava.interpreter', now())", tenant, runB)
	}
	old := publicSchema(t, super)

	seeded := func(when string) {
		t.Helper()
		if got, want := queryString(t, super, `SELECT string_agg(concat_ws(' ', (tenant_id = '`+tenantA+`')::text, (closed_at IS NULL)::text, signal_seq), ','
			ORDER BY tenant_id = '`+tenantA+`' DESC, closed_at IS NULL DESC) FROM workflow_ref`),
			"true true 7,true false 0,false true 3,false false 0"; got != want {
			t.Errorf("%s: (tenant A, open, signal_seq) = %s, want %s", when, got, want)
		}
		if got := queryString(t, super, forcedTables); got != "outbox,records,workflow_ref" {
			t.Errorf("%s: tables under forced RLS: %s", when, got)
		}
		noMigratorPolicies(t, super, when)
		if !queryBool(t, super, "SELECT indisvalid AND indisunique FROM pg_index WHERE indexrelid = 'outbox_interpreter_target_seq'::regclass") {
			t.Errorf("%s: outbox_interpreter_target_seq is not a valid unique index", when)
		}
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	seeded("up")
	upgraded := publicSchema(t, super)

	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(t.Context(), signalSeqBefore); err != nil {
		t.Fatalf("down: %v", err)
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
	seeded("up again")
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}

// The index migration counts repeated numbers in every tenant and stops with
// that count, changing nothing; an INVALID index of a build that failed
// halfway is dropped by the next run.
func TestTICK1345IndexStopsOnRepeatsAndReplacesInvalid(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, signalSeqIndexMigration)); err != nil {
		t.Fatalf("migrate to before the index: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	target := "nava.interpreter:" + runA
	for _, tenant := range []string{tenantA, tenantB} {
		exec(t, super, insertSignal, tenant, target, 4)
		exec(t, super, insertSignal, tenant, target, 4)
	}
	exec(t, super, insertSignal, tenantA, target, 5)
	exec(t, super, insertSignal, tenantA, "approval:"+runA, 1) // not an interpreter run: may repeat
	exec(t, super, insertSignal, tenantA, "approval:"+runA, 1)

	_, err := migrateFS(t, m, db.Migrations())
	if err == nil || !strings.Contains(err.Error(), "2 repeated signal numbers") {
		t.Fatalf("migrate over repeated numbers: %v, want it stopped with the count 2", err)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM goose_db_version WHERE version_id = 20261227110100"); got != "0" {
		t.Errorf("the stopped migration recorded %s version rows", got)
	}
	if got := queryString(t, super, "SELECT coalesce(to_regclass('outbox_interpreter_target_seq')::text, 'none')"); got != "none" {
		t.Errorf("the stopped migration left index %s", got)
	}
	if got := queryString(t, super, forcedTables); got != "outbox,records,workflow_ref" {
		t.Errorf("tables under forced RLS after the stop: %s", got)
	}
	noMigratorPolicies(t, super, "after the stop")

	// A build that meets a repeat leaves an INVALID index behind.
	if _, err := super.Exec(t.Context(), `CREATE UNIQUE INDEX CONCURRENTLY outbox_interpreter_target_seq
		ON outbox (tenant_id, target_key, target_seq) WHERE target_key LIKE 'nava.interpreter:%'`); sqlState(err) != "23505" {
		t.Fatalf("build over repeats: %v, want 23505", err)
	}
	if queryBool(t, super, "SELECT indisvalid FROM pg_index WHERE indexrelid = 'outbox_interpreter_target_seq'::regclass") {
		t.Fatal("control: the failed build left a valid index")
	}
	exec(t, super, "DELETE FROM outbox WHERE target_key = $1 AND target_seq = 4", target)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("migrate with no repeats left: %v", err)
	}
	if !queryBool(t, super, "SELECT indisvalid FROM pg_index WHERE indexrelid = 'outbox_interpreter_target_seq'::regclass") {
		t.Error("outbox_interpreter_target_seq is not valid")
	}
}

// ADR-021 CI-16: the database refuses a repeated number for one run, and
// takes the same number on another run, tenant or kind, and a negative one.
func TestTICK1345RepeatedNumberIsRefused(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn, seq := asRole(t, role), map[string]int{"nava_app": 4, "nava_worker": 5}[role]
		for _, c := range []struct {
			name, tenant, target string
			seq                  int
			state                string
		}{
			{"the first", tenantA, "nava.interpreter:" + runA, seq, ""},
			{"a repeat on the same run", tenantA, "nava.interpreter:" + runA, seq, "23505"},
			{"another run", tenantA, "nava.interpreter:" + runB, seq, ""},
			{"another tenant", tenantB, "nava.interpreter:" + runA, seq, ""},
			{"another kind", tenantA, "ticket.approval:" + runA, seq, ""},
			{"another kind, repeated", tenantA, "ticket.approval:" + runA, seq, ""},
			{"a negative number", tenantA, "nava.interpreter:" + runA, -seq, ""},
		} {
			_, err := execIn(conn, c.tenant, insertSignal, c.tenant, c.target, c.seq)
			if sqlState(err) != c.state || (c.state != "" && constraintName(err) != "outbox_interpreter_target_seq") {
				t.Errorf("%s, %s: %v, want SQLSTATE %q", role, c.name, err, c.state)
			}
		}
	}
}

// nava_app may update signal_seq of its own tenant's runs and, since TICK-1957,
// closed_at and outcome to stop one (TestTICK1957AppStopsOnlyOpenRuns), and no
// other column of workflow_ref; both producer roles are held to their tenant.
func TestTICK1345SignalSeqGrants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		if n, err := execIn(conn, tenantA, "UPDATE workflow_ref SET signal_seq = signal_seq + 1"); err != nil || n != 1 {
			t.Errorf("%s in tenant A: %d rows, %v; want its own 1", role, n, err)
		}
		if n, err := execIn(conn, tenantA, "UPDATE workflow_ref SET signal_seq = 99 WHERE tenant_id = $1", tenantB); err != nil || n != 0 {
			t.Errorf("%s in tenant A moves B's counter: %d rows, %v; want 0", role, n, err)
		}
		if n, err := execIn(conn, "", "UPDATE workflow_ref SET signal_seq = 99"); err != nil || n != 0 {
			t.Errorf("%s with no tenant: %d rows, %v; want 0", role, n, err)
		}
	}
	if got := queryString(t, super, "SELECT string_agg(signal_seq::text, ',' ORDER BY tenant_id = '"+tenantA+"' DESC) FROM workflow_ref"); got != "2,0" {
		t.Errorf("signal_seq of A and B = %s, want 2,0", got)
	}
	app := asRole(t, "nava_app")
	columns := strings.Split(queryString(t, super, `SELECT string_agg(attname, ',' ORDER BY attnum) FROM pg_attribute
		WHERE attrelid = 'workflow_ref'::regclass AND attnum > 0 AND NOT attisdropped`), ",")
	if !slices.Contains(columns, "closed_at") {
		t.Fatalf("workflow_ref columns = %v", columns)
	}
	for _, col := range columns {
		if col == "signal_seq" || col == "closed_at" || col == "outcome" {
			continue
		}
		_, err := execIn(app, tenantA, "UPDATE workflow_ref SET "+pgx.Identifier{col}.Sanitize()+" = DEFAULT")
		wantSQLState(t, "nava_app updates workflow_ref."+col, err, "42501")
	}
	tenant := "(tenant_id = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)"
	want := "nava_app (" + tenant + " AND (closed_at IS NULL)) (" + tenant +
		" AND (((closed_at IS NULL) AND (outcome IS NULL)) OR ((closed_at = now()) AND (outcome = 'stopped'::text))))"
	if got := queryString(t, super, `SELECT string_agg(concat_ws(' ', array_to_string(roles, ','), qual, with_check), E'\n') FROM pg_policies
		WHERE tablename = 'workflow_ref' AND cmd = 'UPDATE' AND 'nava_app' = ANY (roles)`); got != want {
		t.Errorf("nava_app's UPDATE policy = %s", got)
	}
}
