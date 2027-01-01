//go:build integration

package dbtest

import (
	"io/fs"
	"maps"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// offeredActionsMigration adds agent_run.offered_actions and actions_left_out
// (TICK-1354).
const offeredActionsMigration = "20270101120000_agent_run_offered_actions.sql"

// beforeOfferedActions returns m without nava_worker's UPDATE grant on the two
// columns when fsys lacks the migration that adds them: the grants applier
// refuses a listed column that does not exist.
func beforeOfferedActions(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, offeredActionsMigration); err == nil {
		return m
	}
	const role, table = "nava_worker", "agent_run"
	r, ok := m.Roles[role]
	if !ok {
		return m
	}
	privs, ok := r.Tables[table]
	if !ok {
		return m
	}
	p := maps.Clone(privs)
	p["UPDATE"] = slices.DeleteFunc(slices.Clone(privs["UPDATE"]), func(c string) bool {
		return c == "offered_actions" || c == "actions_left_out"
	})
	r.Tables = maps.Clone(r.Tables)
	r.Tables[table] = p
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	gm.Roles[role] = r
	return &gm
}

// The grants apply before and after the migration, both columns are written
// together, and only nava_worker may write them.
func TestTICK1354OfferedActions(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, offeredActionsMigration)); err != nil {
		t.Fatalf("migrate with grants to before %s: %v", offeredActionsMigration, err)
	}
	migrateAll(t, m)
	super := superNava(t)
	for _, column := range []string{"offered_actions", "actions_left_out"} {
		for role, want := range map[string]bool{"nava_worker": true, "nava_app": false, "nava_purge": false} {
			if got := queryBool(t, super, `SELECT has_column_privilege($1, 'agent_run', $2, 'UPDATE')`, role, column); got != want {
				t.Errorf("%s may update agent_run.%s = %v, want %v", role, column, got, want)
			}
		}
	}
	seedTenants(t, super, []string{tenantA}, nil)
	seedAIConfig(t, super, tenantA)
	exec(t, super, "SET session_replication_role = replica") // no record
	exec(t, super, aiRunSQL("", ""), tenantA, agentA1)
	exec(t, super, "RESET session_replication_role")
	for _, set := range []string{
		"offered_actions = '{a}'",
		"actions_left_out = true",
		"actions_left_out = true, offered_actions = '{a,NULL}'",
		"actions_left_out = true, offered_actions = '{{a},{b}}'",
		"actions_left_out = true, offered_actions = array_fill('a'::text, ARRAY[21])",
	} {
		wantRefusal(t, set, inRollback(super, "UPDATE agent_run SET "+set+" WHERE id = $1", agentA1), "23514", "agent_run_offered_check")
	}
	for _, set := range []string{"'{}'", "array_fill('a'::text, ARRAY[20])"} {
		if err := inRollback(super, "UPDATE agent_run SET actions_left_out = false, offered_actions = "+set+" WHERE id = $1", agentA1); err != nil {
			t.Errorf("%s: %v", set, err)
		}
	}
	if got := queryString(t, super, "SELECT convalidated::text FROM pg_constraint WHERE conname = 'agent_run_offered_check'"); got != "true" {
		t.Error("agent_run_offered_check is not validated")
	}
}
