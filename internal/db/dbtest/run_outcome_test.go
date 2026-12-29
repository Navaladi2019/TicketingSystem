//go:build integration

package dbtest

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1676 (ADR-024 D7): workflow_ref's outcome, failed_step_id and
// failure_code, their CHECKs and who may write them.

const (
	runOutcomeMigration = "20261227120000_workflow_ref_outcome.sql"
	// runOutcomeBefore is the version just before the pair.
	runOutcomeBefore = 20261227110100
)

// beforeRunOutcome is m without the grants on the three columns when fsys
// lacks their migration.
func beforeRunOutcome(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	return withoutRunColumns(fsys, m, runOutcomeMigration, "outcome", "failed_step_id", "failure_code")
}

// Up, down and up again over rows of before: they stay as they were, with the
// three columns empty; down restores the schema of before; the grants manifest
// applies each time and leaves the worker, and nobody else, the three columns.
func TestTICK1676OutcomeUpDownUp(t *testing.T) {
	m := freshCluster(t)
	before := migrationsBefore(t, runOutcomeMigration)
	// Later migrations stay out: a down of theirs may leave a check unvalidated.
	after := migrationsThrough(t, takenSignalMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, closed_at) VALUES ($1, $2, $1, 'nava.interpreter', now())", tenantA, runA)
	old := publicSchema(t, super)

	applied := func(when string) {
		t.Helper()
		if got := queryString(t, super, `SELECT concat_ws(' ', count(*), count(closed_at), count(outcome), count(failed_step_id), count(failure_code))
			FROM workflow_ref`); got != "3 1 0 0 0" {
			t.Errorf("%s: rows, closed, outcomes, steps, codes = %s, want 3 1 0 0 0", when, got)
		}
		if got := queryString(t, super, `SELECT string_agg(conname, ',' ORDER BY conname) FROM pg_constraint
			WHERE conrelid = 'workflow_ref'::regclass AND contype = 'c' AND convalidated`); got != "workflow_ref_failure_check,workflow_ref_outcome_check,workflow_ref_retry_check" {
			t.Errorf("%s: validated CHECKs = %s", when, got)
		}
		if got := queryString(t, super, `SELECT string_agg(DISTINCT concat_ws(' ', grantee, privilege_type, column_name), ',' ORDER BY concat_ws(' ', grantee, privilege_type, column_name))
			FROM information_schema.column_privileges WHERE table_name = 'workflow_ref' AND privilege_type = 'UPDATE'
			AND column_name IN ('outcome', 'failed_step_id', 'failure_code') AND grantee LIKE 'nava\_%' AND grantee <> 'nava_migrator'`); got != "nava_worker UPDATE failed_step_id,nava_worker UPDATE failure_code,nava_worker UPDATE outcome" {
			t.Errorf("%s: who may update the columns: %s", when, got)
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
	if _, err := p.DownTo(t.Context(), runOutcomeBefore); err != nil {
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
	applied("up again")
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}

// The database holds the rules whoever writes: an outcome only on a closed
// row, a step or a code only on a failed one.
func TestTICK1676OutcomeChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	const step = "'" + runB + "'"
	for _, c := range []struct{ name, set, constraint string }{
		{"open", "closed_at = NULL", ""},
		{"closed, result not recorded", "closed_at = now()", ""},
		{"completed", "closed_at = now(), outcome = 'completed'", ""},
		{"stopped", "closed_at = now(), outcome = 'stopped'", ""},
		{"failed", "closed_at = now(), outcome = 'failed', failed_step_id = " + step + ", failure_code = 'validation'", ""},
		{"failed, no step or code", "closed_at = now(), outcome = 'failed'", ""},
		{"failed, a word nobody lists here", "closed_at = now(), outcome = 'failed', failure_code = 'a_later_word'", ""},
		{"an outcome on an open row", "outcome = 'completed'", "workflow_ref_outcome_check"},
		{"failed on an open row", "outcome = 'failed'", "workflow_ref_outcome_check"},
		{"another outcome", "closed_at = now(), outcome = 'canceled'", "workflow_ref_outcome_check"},
		{"a step without an outcome", "closed_at = now(), failed_step_id = " + step, "workflow_ref_failure_check"},
		{"a code without an outcome", "closed_at = now(), failure_code = 'other'", "workflow_ref_failure_check"},
		{"a step on a completed row", "closed_at = now(), outcome = 'completed', failed_step_id = " + step, "workflow_ref_failure_check"},
		{"a code on a stopped row", "closed_at = now(), outcome = 'stopped', failure_code = 'canceled'", "workflow_ref_failure_check"},
	} {
		exec(t, super, "UPDATE workflow_ref SET closed_at = NULL, outcome = NULL, failed_step_id = NULL, failure_code = NULL")
		_, err := super.Exec(t.Context(), "UPDATE workflow_ref SET "+c.set)
		if (c.constraint == "") != (err == nil) || (err != nil && constraintName(err) != c.constraint) {
			t.Errorf("%s: %v, want constraint %q", c.name, err, c.constraint)
		}
	}
}
