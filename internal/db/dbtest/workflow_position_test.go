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
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

// TICK-1589 (ADR-021 "Saving workflow positions"): workflow_ref's position
// columns and their grants, and the purge that keeps a signal until its run
// took it or closed (ADR-024 CI-13, the purge half).

const (
	positionMigration    = "20261227190000_workflow_ref_position.sql"
	takenSignalMigration = "20261227190100_outbox_purge_taken_signals.sql"
	positionVersion      = 20261227190000
	// positionBefore is the version just before it.
	positionBefore = 20261227120100
)

// beforePosition is m without what 20261227190000 needs when fsys lacks it:
// nava_worker's and nava_purge's grants on the new columns, and on the outbox
// columns that are read with them.
func beforePosition(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, positionMigration); err == nil {
		return m
	}
	m = withoutRunColumns(fsys, m, positionMigration, "step_id", "cause", "wait_until", "definition_version_id", "definition_id",
		"walk_step_id", "walk_scheduled_at", "walk_attempt", "signal_taken_seq")
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	for role, tables := range map[string]map[string][]string{
		"nava_worker": {"outbox": {"target_key", "target_seq"}},
		"nava_purge":  {"outbox": {"kind", "target_key", "target_seq"}, "workflow_ref": {"signal_taken_seq"}},
	} {
		r := gm.Roles[role]
		r.Tables = maps.Clone(r.Tables)
		for table, cols := range tables {
			p := maps.Clone(r.Tables[table])
			p["SELECT"] = slices.DeleteFunc(slices.Clone(p["SELECT"]), func(c string) bool { return slices.Contains(cols, c) })
			r.Tables[table] = p
		}
		gm.Roles[role] = r
	}
	return &gm
}

// Up, down and up again over rows of before: they stay as they were, untracked
// and with no position; down restores the schema, the grants and the policies
// of before, and up again those of after (publicSchema lists all three). Each
// migrate run also passes the catalogue gate.
func TestTICK1589PositionUpDownUp(t *testing.T) {
	m := freshCluster(t)
	before := migrationsBefore(t, positionMigration)
	// Later migrations stay out: a down of theirs may leave a check unvalidated.
	after := migrationsThrough(t, takenSignalMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	old := publicSchema(t, super)
	fillfactor := func() string {
		return queryString(t, super, "SELECT coalesce(array_to_string(reloptions, ','), '') FROM pg_class WHERE oid = 'workflow_ref'::regclass")
	}

	applied := func(when string) {
		t.Helper()
		if got := queryString(t, super, `SELECT concat_ws(' ', count(*), sum(signal_taken_seq), count(*) FILTER (WHERE position_tracked),
			count(step_id) + count(cause) + count(wait_until) + count(definition_version_id) + count(definition_id)
			+ count(walk_step_id) + count(walk_scheduled_at) + count(walk_attempt)) FROM workflow_ref`); got != "2 0 0 0" {
			t.Errorf("%s: rows, signals taken, tracked, positions = %s, want 2 0 0 0", when, got)
		}
		if got := fillfactor(); got != "fillfactor=80" {
			t.Errorf("%s: reloptions %q, want fillfactor=80", when, got)
		}
		for _, c := range []struct{ table, privilege, columns, want string }{
			{"workflow_ref", "UPDATE", "'step_id', 'cause', 'wait_until', 'definition_version_id', 'definition_id', 'walk_step_id', 'walk_scheduled_at', 'walk_attempt', 'signal_taken_seq', 'position_tracked'",
				"nava_worker cause,nava_worker definition_id,nava_worker definition_version_id,nava_worker signal_taken_seq,nava_worker step_id,nava_worker wait_until,nava_worker walk_attempt,nava_worker walk_scheduled_at,nava_worker walk_step_id"},
			{"outbox", "SELECT", "'target_key', 'target_seq'",
				"nava_purge target_key,nava_purge target_seq,nava_relay target_key,nava_relay target_seq,nava_worker target_key,nava_worker target_seq"},
		} {
			if got := queryString(t, super, `SELECT string_agg(DISTINCT grantee || ' ' || column_name, ',' ORDER BY grantee || ' ' || column_name)
				FROM information_schema.column_privileges WHERE table_name = '`+c.table+`' AND privilege_type = '`+c.privilege+`'
				AND column_name IN (`+c.columns+`) AND grantee LIKE 'nava\_%' AND grantee <> 'nava_migrator'`); got != c.want {
				t.Errorf("%s: %s on %s: %s\nwant %s", when, c.privilege, c.table, got, c.want)
			}
		}
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	applied("up")
	upgraded := publicSchema(t, super)

	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), rollbackMigrations(t),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	// Each file undoes only its own table, so that neither locks both.
	purgePolicies := func() string {
		return queryString(t, super, `SELECT string_agg(policyname || ' ' || (qual LIKE '%signal_taken_seq%' OR qual = 'true'), ',' ORDER BY policyname)
			FROM pg_policies WHERE policyname IN ('outbox_purge', 'outbox_purge_select', 'workflow_ref_purge_select')`)
	}
	for _, c := range []struct {
		to   int64
		want string
	}{
		{positionVersion, "outbox_purge false,outbox_purge_select false,workflow_ref_purge_select true"},
		{positionBefore, "outbox_purge false,outbox_purge_select false,workflow_ref_purge_select false"},
	} {
		if _, err := p.DownTo(t.Context(), c.to); err != nil {
			t.Fatalf("down to %d: %v", c.to, err)
		}
		if got := purgePolicies(); got != c.want {
			t.Errorf("new purge policies after down to %d: %s, want %s", c.to, got, c.want)
		}
	}
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("the grants of before, after down: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after down:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if got := fillfactor(); got != "" {
		t.Errorf("reloptions after down: %q, want none", got)
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up again: %v", err)
	}
	applied("up again")
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}

// A database that stopped between the two files has the column but still purges
// signals by age alone. The policy check refuses it, and the next run finishes.
func TestTICK1589StopBetweenTheMigrationsFailsTheCheck(t *testing.T) {
	m := freshCluster(t)
	_, err := migrateFS(t, m, migrationsThrough(t, positionMigration))
	if err == nil || !strings.Contains(err.Error(), "2 problems") ||
		!strings.Contains(err.Error(), "outbox_purge ") || !strings.Contains(err.Error(), "outbox_purge_select") {
		t.Errorf("stopped before %s: %v, want the check to refuse both outbox purge policies and nothing else", takenSignalMigration, err)
	}
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Errorf("the next run: %v", err)
	}
}

// seedRun writes an interpreter run of tenant that took taken signals. closed
// is how long ago it closed; "" leaves it open.
func seedRun(t *testing.T, super *pgx.Conn, tenant, run string, taken int, closed string) {
	t.Helper()
	exec(t, super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, signal_taken_seq, closed_at)
		VALUES ($1, $2, $1, 'nava.interpreter', $3, now() - NULLIF($4, '')::interval)`, tenant, run, taken, closed)
}

// seedSignal writes an outbox row, named by its dedupe key, that was
// dispatched ("" for never) or went dead that long ago.
func seedSignal(t *testing.T, super *pgx.Conn, tenant, name, kind, target string, seq int, dispatched, dead string) {
	t.Helper()
	exec(t, super, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, dispatched_at, dead_at)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, now() - NULLIF($6, '')::interval, now() - NULLIF($7, '')::interval)`,
		tenant, kind, name, target, seq, dispatched, dead)
}

func outboxKeys(t *testing.T, super *pgx.Conn, tenant string) string {
	t.Helper()
	return queryString(t, super, `SELECT coalesce(string_agg(dedupe_key, ',' ORDER BY dedupe_key), '') FROM outbox WHERE tenant_id = $1 AND dedupe_key <> 'seed'`, tenant)
}

const (
	signalKind = "nava.interpreter.signal"
	runKey     = "nava.interpreter:"
)

// CI-13, the purge half: 7 days after dispatch a signal to an interpreter run
// goes only if its run took it or is closed; every other row goes as before.
// The rule is in the policies too: a DELETE with no condition, as nava_purge,
// deletes the same rows.
func TestCI13_PurgeKeepsASignalUntilItIsTaken(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	const missing = "0e000000-0000-4000-8000-0000000013a9"
	seed := func() {
		exec(t, super, "DELETE FROM outbox")
		exec(t, super, "DELETE FROM workflow_ref")
		// runA is open in tenant A and took 2 signals; the run of the same id
		// in tenant B took 9, which must not count for A's. runB is closed.
		seedRun(t, super, tenantA, runA, 2, "")
		seedRun(t, super, tenantB, runA, 9, "")
		seedRun(t, super, tenantA, runB, 0, "1 day")
		for _, r := range []struct {
			name, kind, target string
			seq                int
			dispatched, dead   string
		}{
			{"gone-closed", signalKind, runKey + runB, 5, "8 days", ""},
			{"gone-dead", signalKind, runKey + runA, 8, "", "31 days"},
			{"gone-other-kind", "approval.decided", "approval:" + runA, 9, "8 days", ""},
			{"gone-other-kind-to-run", "other.signal", runKey + runA, 10, "8 days", ""},
			{"gone-other-target", signalKind, "approval:" + runA, 9, "8 days", ""},
			{"gone-start", "nava.interpreter", runKey + missing, 0, "8 days", ""},
			{"gone-taken", signalKind, runKey + runA, 1, "8 days", ""},
			{"gone-taken-last", signalKind, runKey + runA, 2, "8 days", ""},
			{"kept-dead-29d", signalKind, runKey + runA, 7, "", "29 days"},
			{"kept-malformed", signalKind, runKey + "not-a-run", 1, "8 days", ""},
			{"kept-malformed-empty", signalKind, runKey, 1, "8 days", ""},
			{"kept-malformed-long", signalKind, runKey + runA + "0", 1, "8 days", ""},
			{"kept-malformed-upper", signalKind, runKey + strings.ToUpper(runA), 1, "8 days", ""},
			{"kept-no-run", signalKind, runKey + missing, 1, "8 days", ""},
			{"kept-pending", signalKind, runKey + runA, 6, "", ""},
			{"kept-taken-6d", signalKind, runKey + runB, 1, "6 days", ""},
			{"kept-untaken", signalKind, runKey + runA, 3, "8 days", ""},
			{"kept-untaken-old", signalKind, runKey + runA, 4, "90 days", ""},
		} {
			seedSignal(t, super, tenantA, r.name, r.kind, r.target, r.seq, r.dispatched, r.dead)
		}
		seedSignal(t, super, tenantB, "gone-b", signalKind, runKey+runA, 3, "8 days", "")
	}
	const kept = "kept-dead-29d,kept-malformed,kept-malformed-empty,kept-malformed-long,kept-malformed-upper,kept-no-run,kept-pending,kept-taken-6d,kept-untaken,kept-untaken-old"

	seed()
	if r := resultFor(t, newPurger(t, purgePool(t), purge.Options{}).Once(t.Context()), purge.TableOutbox); r.Err != nil || r.Deleted != 9 {
		t.Errorf("purge: %+v, want 9 deleted", r)
	}
	if got := outboxKeys(t, super, tenantA); got != kept {
		t.Errorf("tenant A keeps %s\nwant %s", got, kept)
	}
	if got := outboxKeys(t, super, tenantB); got != "" {
		t.Errorf("tenant B keeps %s, want nothing: its run took the signal", got)
	}

	seed()
	exec(t, asRole(t, "nava_purge"), "DELETE FROM outbox")
	if got := outboxKeys(t, super, tenantA); got != kept {
		t.Errorf("the policies alone keep %s\nwant %s", got, kept)
	}
}

// Purge order: a closed run whose signals can still be purged stays until they
// are gone, so no signal is left without its run, where the rule would keep it
// for ever. With a batch of 1 and an outbox window longer than the run's.
func TestTICK1589PurgeNeverLeavesASignalWithoutItsRun(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "DELETE FROM outbox")
	exec(t, super, "DELETE FROM workflow_ref")
	for _, tenant := range []string{tenantA, tenantB} {
		seedRun(t, super, tenant, runA, 0, "40 days")
		seedRun(t, super, tenant, runB, 0, "40 days")
		for i := 1; i <= 3; i++ {
			seedSignal(t, super, tenant, fmt.Sprint("s", i), signalKind, runKey+runA, i, "41 days", "")
		}
	}
	const orphans = `SELECT count(*)::text FROM outbox o WHERE NOT EXISTS (
		SELECT FROM workflow_ref w WHERE w.tenant_id = o.tenant_id AND o.target_key = 'nava.interpreter:' || w.outbox_id)`
	day := 24 * time.Hour
	run := func(outboxWindow time.Duration) {
		t.Helper()
		for _, r := range newPurger(t, purgePool(t), purge.Options{BatchSize: 1, Windows: purge.Windows{
			OutboxDispatched: outboxWindow, OutboxDead: 60 * day, WorkflowRef: 30 * day,
		}}).Once(context.Background()) {
			if r.Err != nil {
				t.Errorf("%s: %v", r.Table, r.Err)
			}
		}
		if got := queryString(t, super, orphans); got != "0" {
			t.Errorf("%s signals without their run", got)
		}
	}
	// The outbox keeps its rows for 50 days: runA, with signals, stays and
	// runB, with none, goes.
	run(50 * day)
	if got := queryString(t, super, "SELECT concat_ws(' ', (SELECT count(*) FROM outbox), string_agg(DISTINCT outbox_id::text, ',')) FROM workflow_ref"); got != "6 "+runA {
		t.Errorf("signals and runs left: %s, want 6 %s", got, runA)
	}
	// Once the signals go, the run goes.
	run(7 * day)
	if got := queryString(t, super, "SELECT concat_ws(' ', (SELECT count(*) FROM outbox), (SELECT count(*) FROM workflow_ref))"); got != "0 0" {
		t.Errorf("signals and runs left: %s, want 0 0", got)
	}
}

// nava_purge now sees every run, in four columns, and still deletes only what
// closed more than 30 days ago.
func TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedRun(t, super, tenantA, runA, 0, "31 days")
	seedRun(t, super, tenantA, runB, 0, "29 days")
	conn := asRole(t, "nava_purge")
	if got := queryString(t, conn, "SELECT count(*)::text FROM (SELECT tenant_id, outbox_id, closed_at, signal_taken_seq FROM workflow_ref) r"); got != "4" {
		t.Errorf("nava_purge sees %s runs, want all 4", got)
	}
	exec(t, conn, "DELETE FROM workflow_ref")
	if got := queryString(t, super, "SELECT concat_ws(' ', count(*), count(*) FILTER (WHERE outbox_id = '"+runA+"')) FROM workflow_ref"); got != "3 0" {
		t.Errorf("runs left and of them the expired one: %s, want 3 0", got)
	}
	for _, column := range strings.Split(queryString(t, super, `SELECT string_agg(attname, ',') FROM pg_attribute
		WHERE attrelid = 'workflow_ref'::regclass AND attnum > 0 AND NOT attisdropped
		AND attname NOT IN ('tenant_id', 'outbox_id', 'closed_at', 'signal_taken_seq')`), ",") {
		_, err := conn.Exec(t.Context(), "SELECT "+column+" FROM workflow_ref")
		wantSQLState(t, "read workflow_ref."+column, err, "42501")
	}
}
