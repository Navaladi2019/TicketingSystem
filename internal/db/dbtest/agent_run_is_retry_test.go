//go:build integration

package dbtest

import (
	"slices"
	"strings"
	"testing"
)

// isRetryMigration adds agent_run.is_retry (TICK-1357, ADR-012-E9 E9-3).
const (
	isRetryMigration = "20270101064529_agent_run_is_retry.sql"
	isRetryVersion   = 20270101064529
)

// nava_worker records whether the run is a retry when it inserts the row. NULL
// stays "not recorded", and no role changes the value afterwards.
func TestTICK1357IsRetryIsWrittenOnce(t *testing.T) {
	super := seedAI(t)
	worker := asRole(t, "nava_worker")
	const read = "SELECT coalesce(is_retry::text, 'NULL') FROM agent_run WHERE id = $1"
	if got := queryString(t, super, read, agentA1); got != "NULL" {
		t.Errorf("a run inserted without is_retry = %s, want NULL", got)
	}
	for id, value := range map[string]string{
		"0e000000-0000-4000-8000-0000000035a1": "true",
		"0e000000-0000-4000-8000-0000000035a2": "false",
	} {
		if n, err := execIn(worker, tenantA, aiRunSQL(", is_retry", ", "+value), tenantA, id); err != nil || n != 1 {
			t.Fatalf("nava_worker inserts is_retry %s: %d rows, %v; want 1", value, n, err)
		}
		if got := queryString(t, super, read, id); got != value {
			t.Errorf("is_retry = %s, want %s", got, value)
		}
		if n, err := rowsIn(asRole(t, "nava_app"), tenantA, "SELECT 1 FROM agent_run WHERE id = '"+id+"' AND is_retry = "+value); err != nil || n != 1 {
			t.Errorf("nava_app reads is_retry %s: %d rows, %v; want 1", value, n, err)
		}
	}
	_, err := execIn(worker, tenantA, aiRunSQL(", is_retry", ", true"), tenantB, agentA2)
	wantPolicyRefusal(t, "A writes a retry for B", err)

	for _, role := range []string{"nava_app", "nava_worker", "nava_purge", "nava_relay", "nava_audit_reader"} {
		conn := asRole(t, role)
		for _, value := range []string{"true", "false", "NULL"} {
			_, err := execIn(conn, tenantA, "UPDATE agent_run SET is_retry = "+value)
			if sqlState(err) != "42501" || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("%s sets is_retry to %s: %v, want 42501, permission denied", role, value, err)
			}
		}
	}
	// By the catalogue, so that a role added later counts too.
	if got := queryString(t, super, `SELECT coalesce(string_agg(rolname, ',' ORDER BY rolname), '') FROM pg_roles
		WHERE NOT rolsuper AND rolname LIKE 'nava\_%' AND rolname <> 'nava_migrator' AND has_column_privilege(oid, 'agent_run', 'is_retry', 'UPDATE')`); got != "" {
		t.Errorf("roles that may update is_retry: %s, want none", got)
	}
}

// Up keeps the rows and rewrites nothing. Down refuses while a value is
// recorded, for every tenant's rows, and then restores the schema of before.
func TestTICK1357IsRetryUpDownUp(t *testing.T) {
	m := freshCluster(t)
	before, after := migrationsBefore(t, isRetryMigration), migrationsThrough(t, isRetryMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedAIConfig(t, super, tenantA)
	seedAgentRun(t, tenantA, agentA1)
	old := publicSchema(t, super)
	const filenode = "SELECT pg_relation_filenode('agent_run')::text"
	oldFile := queryString(t, super, filenode)
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := queryString(t, super, filenode); got != oldFile {
		t.Error("agent_run was rewritten")
	}
	if got := queryString(t, super, "SELECT concat_ws(' ', count(*), count(is_retry)) FROM agent_run"); got != "1 0" {
		t.Errorf("runs, recorded values = %s, want 1 0", got)
	}
	upgraded := publicSchema(t, super)

	down := func() error {
		_, err := draftsRollback(t, m).ApplyVersion(t.Context(), isRetryVersion, false)
		return err
	}
	if n, err := execIn(asRole(t, "nava_worker"), tenantA, aiRunSQL(", is_retry", ", false"), tenantA, agentA2); err != nil || n != 1 {
		t.Fatalf("insert a recorded run: %d rows, %v", n, err)
	}
	if err := down(); sqlState(err) != "55006" || !strings.Contains(err.Error(), "agent_run has is_retry values") {
		t.Fatalf("down with a recorded value: %v, want 55006", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Error("the refused down changed the schema")
	}
	exec(t, super, "DELETE FROM agent_run WHERE id = $1", agentA2)
	if err := down(); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after down:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}
