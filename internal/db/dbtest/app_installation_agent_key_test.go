//go:build integration

package dbtest

import (
	"slices"
	"strings"
	"testing"
)

// agentRefMigration adds the key that a run's foreign key will name
// (TICK-1980, ADR-007-E4 "Tables").
const (
	agentRefMigration  = "20270101160000_app_installation_id_agent_key.sql"
	agentRefVersion    = 20270101160000
	agentRefConstraint = `SELECT coalesce(string_agg(pg_get_constraintdef(oid), '; '), 'none') FROM pg_constraint
		WHERE conrelid = 'app_installation'::regclass AND conname = 'app_installation_id_agent_key_key'`
)

// A foreign key with the agent's key reaches that agent's installation only:
// not under another agent's key, an app's (which has none) or tenant B's.
func TestTICK1980AReferenceNamesOneAgentsInstallation(t *testing.T) {
	super, _ := appFixture(t)
	exec(t, super, `CREATE TABLE public.tick1980_ref (tenant_id uuid, installation_id uuid, agent_key text,
		FOREIGN KEY (tenant_id, installation_id, agent_key) REFERENCES app_installation (tenant_id, id, agent_key))`)
	const insert = "INSERT INTO public.tick1980_ref VALUES ($1, $2, $3)"
	exec(t, super, insert, tenantA, agentA, "triage")
	for name, args := range map[string][]any{
		"another agent's key": {tenantA, agentA, "other"},
		"an app":              {tenantA, appA, "triage"},
		"an app, by its key":  {tenantA, appA, "numbers"},
		"tenant B's agent":    {tenantA, agentB, "triage"},
		"A's agent, as B's":   {tenantB, agentA, "triage"},
	} {
		_, err := super.Exec(t.Context(), insert, args...)
		wantSQLState(t, name, err, "23503")
	}
}

// Up keeps the rows, of apps and of agents; down restores the schema of before.
func TestTICK1980AgentKeyUpDownUp(t *testing.T) {
	m := freshCluster(t)
	before, after := migrationsBefore(t, agentRefMigration), migrationsThrough(t, agentRefMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	app := asRole(t, "nava_app")
	install(t, app, tenantA, appA, "app", "numbers", nil, numberApp)
	install(t, app, tenantA, agentA, "agent", nil, "triage", agentScope)
	old := publicSchema(t, super)
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	upgraded := publicSchema(t, super)
	if got := queryString(t, super, agentRefConstraint); got != "UNIQUE (tenant_id, id, agent_key)" {
		t.Errorf("constraint = %s", got)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM app_installation"); got != "2" {
		t.Errorf("installations after up = %s, want 2", got)
	}
	if _, err := draftsRollback(t, m).ApplyVersion(t.Context(), agentRefVersion, false); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after down:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}
