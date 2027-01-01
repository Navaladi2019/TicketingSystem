//go:build integration

package dbtest

import (
	"errors"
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
)

// TICK-1348 (S37 P13-10): the AI tables. The purge is in ai_purge_test.go.

const (
	aiAuditMigration    = "20261231010000_ai_audit_checks.sql"
	aiSettingsMigration = "20261231010100_ai_settings_agent_version.sql"
	aiModelMigration    = "20261231010200_ai_model_config.sql"
	aiRunMigration      = "20261231010300_agent_run.sql"
	aiSuggestMigration  = "20261231010400_ai_suggestion.sql"
	aiLastMigration     = "20261231010700_workflow_ref_ai_applied_validate.sql"
	aiBefore            = 20261230030100 // just before the first
	aiRunVersion        = 20261231010300
	aiSuggestVersion    = 20261231010400
	aiAppliedVersion    = 20261231010500
	aiModelVersion      = 20261231010200
	aiSettingsVersion   = 20261231010100
	aiAuditCheckVersion = 20261231010000
	agentA1             = "0e000000-0000-4000-8000-0000000030a1" // tenant A, open
	agentA2             = "0e000000-0000-4000-8000-0000000030a2" // tenant A, for a test's own use
	agentB1             = "0e000000-0000-4000-8000-0000000030b1" // tenant B, open
	aiStep              = "0e000000-0000-4000-8000-0000000030c1"
	closedPast          = "now() - interval '1 hour'"
	appTenant           = "NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	insertRunKeyOrGet   = "INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, sha256(gen_random_uuid()::text::bytea)) ON CONFLICT DO NOTHING"
	insertText          = "INSERT INTO agent_payload (tenant_id, run_id, mac, encoding, bytes) VALUES ($1, $2, sha256($3::text::bytea), 'json/plain', $3::text::bytea) ON CONFLICT DO NOTHING"
	insertTurn          = "INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash) VALUES ($1, $2, $3, 'assistant', to_jsonb($4::text), sha256('c'), sha256('p'), sha256('h'))"
	insertAction        = "INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, idempotency_key) VALUES ($1, $2, $3, 'record.update', jsonb_build_object('input', $4::text), 'needs_approval', $2::uuid::text || ':' || $3::int)"
	insertSuggestion    = "INSERT INTO ai_suggestion (tenant_id, run_id, call_no, payload, expires_at) VALUES ($1, $2, $3, jsonb_build_object('reason', $4::text), now() + interval '1 day') ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING"
	stopAgent           = "UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE id = $1"
	acceptSuggestion    = "UPDATE ai_suggestion SET status = 'accepted', decided_by = $1, decided_at = now() WHERE run_id = $2"
	insertModel         = "INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by) VALUES ($1, $2, $3, $4, 'ai.openai_compatible', 'https://models.example.test/v1', 'm', $1)"
	insertAgentVersion  = "INSERT INTO agent_version (tenant_id, agent_key, version, id, source, spec) VALUES ($1, $2, $3, $4, 'tenant', '{}')"
	insertAISettings    = "INSERT INTO tenant_ai_settings (tenant_id) VALUES ($1)"
	retentionOf         = "INSERT INTO tenant_ai_settings (tenant_id, turn_text_retention_days) VALUES ($1, $2)"
)

// errRollback ends a transaction that a test only tries out.
var errRollback = errors.New("roll back")

// aiRunSQL inserts a run of the seeded agent and model: $1 tenant, $2 run.
// columns and values are added to the ones every run needs.
func aiRunSQL(columns, values string) string {
	return `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
		model_config_id, model_config_version, autonomy` + columns + `)
		VALUES ($1, $2, 'wf:' || $2::uuid::text, 'nava.interpreter:1', '` + aiStep + `', $1, 'triage', 1, $1, 1, 'suggest'` + values + `)`
}

// aiTables are the tables of this task by the migration that creates them.
func aiTables() map[string][]string {
	return map[string][]string{
		aiSettingsMigration: {"tenant_ai_settings", "agent_version"},
		aiModelMigration:    {"ai_model_config"},
		aiRunMigration:      {"agent_run", "agent_turn", "agent_action", "agent_run_key", "agent_payload"},
		aiSuggestMigration:  {"ai_suggestion"},
	}
}

// beforeAITables returns the manifests as they were before TICK-1348 when fsys
// lacks its migrations, table by table.
func beforeAITables(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	var gone []string
	for file, tables := range aiTables() {
		if _, err := fs.Stat(fsys, file); err != nil {
			gone = append(gone, tables...)
		}
	}
	if len(gone) == 0 {
		return m, a
	}
	gm, am := *m, *a
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, tbl := range gone {
			delete(r.Tables, tbl)
		}
		gm.Roles[name] = r
	}
	am.Audited, am.Exempt = maps.Clone(a.Audited), maps.Clone(a.Exempt)
	for _, tbl := range gone {
		delete(am.Audited, tbl)
		delete(am.Exempt, tbl)
	}
	return &gm, &am
}

// seedAIConfig gives each tenant a principal, a model for the role triage and
// version 1 of the agent triage; the principal's and the model's id is the
// tenant's. Without audit entries, which TestTICK1348AuditAtCommit tests.
func seedAIConfig(t *testing.T, super *pgx.Conn, tenants ...string) {
	t.Helper()
	exec(t, super, "SET session_replication_role = replica")
	for _, id := range tenants {
		exec(t, super, "INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at) VALUES ($1, $1, $1::uuid::text, 'a@example.test', true, '[]', now())", id)
		exec(t, super, insertModel, id, id, 1, "triage")
		exec(t, super, insertAgentVersion, id, "triage", 1, id)
	}
	exec(t, super, "RESET session_replication_role")
}

// seedAI is tenants A and B with their configuration, and one open run each,
// agentA1 and agentB1, with a key, a text, a turn, an action and an open
// suggestion.
func seedAI(t *testing.T) *pgx.Conn {
	t.Helper()
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedAIConfig(t, super, tenantA, tenantB)
	for tenant, run := range map[string]string{tenantA: agentA1, tenantB: agentB1} {
		seedAgentRun(t, tenant, run)
	}
	return super
}

// seedAgentRun is an open run, in starting, with everything a run can have,
// written as nava_worker.
func seedAgentRun(t *testing.T, tenant, run string) {
	t.Helper()
	worker := asRole(t, "nava_worker")
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{aiRunSQL("", ""), []any{tenant, run}},
		{insertRunKeyOrGet, []any{tenant, run}},
		{insertText, []any{tenant, run, "MARK-text"}},
		{insertTurn, []any{tenant, run, 1, "MARK-turn"}},
		{insertAction, []any{tenant, run, 1, "MARK-input"}},
		{insertSuggestion, []any{tenant, run, 1, "MARK-reason"}},
	} {
		if n, err := execIn(worker, tenant, s.sql, s.args...); err != nil || n != 1 {
			t.Fatalf("%s: %d rows, %v; want 1", s.sql, n, err)
		}
	}
}

func TestTICK1348TenantIsolation(t *testing.T) {
	super := seedAI(t)
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, insertAISettings, tenantA)
	exec(t, super, insertAISettings, tenantB)
	exec(t, super, "RESET session_replication_role")
	readers := map[string][]string{
		"nava_app":    {"tenant_ai_settings", "ai_model_config", "agent_version", "agent_run", "ai_suggestion", "agent_turn", "agent_action"},
		"nava_worker": {"tenant_ai_settings", "ai_model_config", "agent_version", "agent_run", "ai_suggestion", "agent_turn", "agent_action", "agent_run_key", "agent_payload"},
	}
	for role, tables := range readers {
		conn := asRole(t, role)
		for _, tbl := range tables {
			for _, c := range []struct {
				what, tenant, where string
				want                int
			}{
				{"its own rows", tenantA, "true", 1},
				{"B's rows", tenantA, "tenant_id = '" + tenantB + "'", 0},
				{"rows without a tenant", "", "true", 0},
			} {
				if n, err := rowsIn(conn, c.tenant, "SELECT 1 FROM "+tbl+" WHERE "+c.where); err != nil || n != c.want {
					t.Errorf("%s reads %s of %s: %d rows, %v; want %d", role, c.what, tbl, n, err, c.want)
				}
			}
		}
	}

	worker, app := asRole(t, "nava_worker"), asRole(t, "nava_app")
	// A writes under B: the policy refuses it.
	for what, s := range map[string]struct {
		conn *pgx.Conn
		sql  string
		args []any
	}{
		"agent_run":          {worker, aiRunSQL("", ""), []any{tenantB, agentA2}},
		"agent_run_key":      {worker, insertRunKeyOrGet, []any{tenantB, agentB1}},
		"agent_payload":      {worker, insertText, []any{tenantB, agentB1, "x"}},
		"agent_turn":         {worker, insertTurn, []any{tenantB, agentB1, 2, "x"}},
		"agent_action":       {worker, insertAction, []any{tenantB, agentB1, 2, "x"}},
		"ai_suggestion":      {worker, insertSuggestion, []any{tenantB, agentB1, 1, "x"}},
		"ai_model_config":    {app, insertModel, []any{tenantB, agentA2, 1, "other"}},
		"agent_version":      {app, insertAgentVersion, []any{tenantB, "other", 1, agentA2}},
		"tenant_ai_settings": {app, insertAISettings, []any{tenantB}},
	} {
		_, err := execIn(s.conn, tenantA, s.sql, s.args...)
		wantPolicyRefusal(t, "A writes "+what+" for B", err)
	}
	// A names a row of B under its own tenant: the composite key refuses it, and
	// for a key the policy that wants an open run of A does.
	_, err := execIn(worker, tenantA, insertRunKeyOrGet, tenantA, agentB1)
	wantPolicyRefusal(t, "A's key of B's run", err)
	for _, c := range []struct {
		what, constraint, sql string
		args                  []any
	}{
		{"text", "agent_payload_key_fkey", insertText, []any{tenantA, agentB1, "x"}},
		{"turn", "agent_turn_run_fkey", insertTurn, []any{tenantA, agentB1, 2, "x"}},
		{"action", "agent_action_run_fkey", insertAction, []any{tenantA, agentB1, 2, "x"}},
		{"suggestion", "ai_suggestion_action_fkey", insertSuggestion, []any{tenantA, agentB1, 1, "x"}},
		{"record", "agent_run_record_fkey", strings.Replace(aiRunSQL("", ""), "', $1, 'triage'", "', '"+tenantB+"', 'triage'", 1), []any{tenantA, agentA2}},
		{"model", "agent_run_model_config_fkey", strings.Replace(aiRunSQL("", ""), "1, $1, 1, 'suggest'", "1, '"+tenantB+"', 1, 'suggest'", 1), []any{tenantA, agentA2}},
	} {
		_, err := execIn(worker, tenantA, c.sql, c.args...)
		wantConstraint(t, "A's row with B's "+c.what, err, "23503", c.constraint)
	}
	_, err = execIn(app, tenantA, acceptSuggestion, tenantB, agentA1)
	wantConstraint(t, "A's suggestion decided by B's principal", err, "23503", "ai_suggestion_decided_by_fkey")
	// Updates that aim at B reach nothing.
	for _, s := range []struct {
		conn *pgx.Conn
		sql  string
	}{
		{app, "UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE tenant_id = '" + tenantB + "'"},
		{app, "UPDATE ai_suggestion SET status = 'rejected', decided_by = '" + tenantB + "', decided_at = now() WHERE tenant_id = '" + tenantB + "'"},
		{app, "UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = '" + tenantB + "'"},
		{app, "UPDATE tenant_ai_settings SET opt_in = true WHERE tenant_id = '" + tenantB + "'"},
		{worker, "UPDATE agent_run SET cost_micros = 1 WHERE tenant_id = '" + tenantB + "'"},
		{worker, "UPDATE agent_action SET status = 'void' WHERE tenant_id = '" + tenantB + "'"},
		{worker, "UPDATE ai_suggestion SET status = 'timed_out' WHERE tenant_id = '" + tenantB + "'"},
	} {
		if n, err := execIn(s.conn, tenantA, s.sql); err != nil || n != 0 {
			t.Errorf("%s: %d rows, %v; want 0", s.sql, n, err)
		}
	}
}

// What no role may do, by the grants alone.
func TestTICK1348Rights(t *testing.T) {
	seedAI(t)
	refused := map[string][]string{
		"nava_app": {
			// ADR-012-E6 E6-6, and the least the API needs.
			"SELECT key FROM agent_run_key", "SELECT run_id FROM agent_run_key", "DELETE FROM agent_run_key",
			"SELECT bytes FROM agent_payload", "SELECT target FROM agent_action", "SELECT idempotency_key FROM agent_action", "SELECT * FROM agent_action",
			"SELECT payload FROM ai_suggestion", "SELECT * FROM ai_suggestion",
			"UPDATE agent_turn SET content = NULL", "DELETE FROM agent_turn", "INSERT INTO agent_turn (tenant_id) VALUES (NULL)",
			"UPDATE agent_action SET status = 'void'", "DELETE FROM agent_action", "INSERT INTO agent_action (tenant_id) VALUES (NULL)",
			// ADR-012-A3 CI-7.
			"UPDATE agent_run SET exit = 'next'", "UPDATE agent_run SET applied_count = 1", "UPDATE agent_run SET cost_micros = 0",
			"UPDATE agent_run SET status = 'cancelled', closed_at = now(), exit = NULL",
			"DELETE FROM agent_run", "INSERT INTO agent_run (tenant_id) VALUES (NULL)",
			"UPDATE ai_suggestion SET expires_at = now()", "UPDATE ai_suggestion SET payload = NULL", "UPDATE ai_suggestion SET row_version = 9",
			"DELETE FROM ai_suggestion", "INSERT INTO ai_suggestion (tenant_id) VALUES (NULL)",
			// A model's version is fixed (security review of TICK-1342; TICK-1330).
			"UPDATE ai_model_config SET adapter = adapter", "UPDATE ai_model_config SET base_url = 'https://other.example.test'",
			"UPDATE ai_model_config SET model = 'other'", "UPDATE ai_model_config SET installation_model = 'other'",
			"UPDATE ai_model_config SET region = 'eu-west'", "UPDATE ai_model_config SET credential_ref = id",
			"UPDATE ai_model_config SET price_input_micros = 0", "UPDATE ai_model_config SET price_output_micros = 0",
			"UPDATE ai_model_config SET role = 'other'", "DELETE FROM ai_model_config",
			"UPDATE agent_version SET spec = '{}'", "DELETE FROM agent_version", "DELETE FROM tenant_ai_settings",
		},
		"nava_worker": {
			"DELETE FROM agent_run", "UPDATE agent_run SET run_key = 'x'", "UPDATE agent_run SET model_config_version = 2",
			"UPDATE agent_turn SET content = NULL", "UPDATE agent_turn SET reported = true", "UPDATE agent_turn SET hash = sha256('x')", "DELETE FROM agent_turn",
			"UPDATE agent_action SET target = NULL", "UPDATE agent_action SET input_round = 1", "DELETE FROM agent_action",
			"UPDATE ai_suggestion SET expires_at = now()", "UPDATE ai_suggestion SET decided_by = tenant_id", "DELETE FROM ai_suggestion",
			"UPDATE agent_run_key SET key = sha256('x')", "DELETE FROM agent_run_key",
			"UPDATE agent_payload SET bytes = 'x'", "DELETE FROM agent_payload",
			"UPDATE ai_model_config SET state = 'superseded'", "UPDATE tenant_ai_settings SET opt_in = true", "UPDATE agent_version SET spec = '{}'",
		},
		"nava_relay":        {"SELECT id FROM agent_run", "SELECT key FROM agent_run_key"},
		"nava_audit_reader": {"SELECT key FROM agent_run_key", "SELECT content FROM agent_turn"},
	}
	for _, role := range []string{"nava_app", "nava_worker"} {
		// The copies for hiding (D-13-20) and for Retry (D-13-18).
		refused[role] = append(refused[role],
			"UPDATE agent_run SET definition_version_id = id", "UPDATE agent_run SET definition_version_id = NULL",
			"UPDATE agent_run SET starter_version_ids = '{}', starter_step_ids = '{}'", "UPDATE agent_run SET starter_step_ids = NULL",
			"UPDATE workflow_ref SET ai_applied = '{}'", "UPDATE workflow_ref SET ai_applied = NULL")
	}
	for role, statements := range refused {
		conn := asRole(t, role)
		for _, q := range statements {
			_, err := execIn(conn, tenantA, q)
			if sqlState(err) != "42501" || !strings.Contains(err.Error(), "permission denied") {
				t.Errorf("%s: %s: %v, want 42501, permission denied", role, q, err)
			}
		}
	}
}

func TestTICK1348RunIsInsertedOnce(t *testing.T) {
	super := seedAI(t)
	worker := asRole(t, "nava_worker")
	get := func(id string) (got string) {
		t.Helper()
		if err := inTenantTx(worker, tenantA, func(tx pgx.Tx) error {
			const key = "'wf:' || $2::uuid::text"
			if _, err := tx.Exec(t.Context(), strings.Replace(aiRunSQL("", ""), key, "'the key'", 1)+" ON CONFLICT (tenant_id, run_key) DO NOTHING", tenantA, id); err != nil {
				return err
			}
			return tx.QueryRow(t.Context(), "SELECT id::text FROM agent_run WHERE run_key = 'the key'").Scan(&got)
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if first, second := get(agentA2), get(agentB1); first != agentA2 || second != agentA2 {
		t.Errorf("insert-or-get twice: %s, then %s; want %s twice", first, second, agentA2)
	}
	if got := queryString(t, super, "SELECT concat_ws(' ', status, closed_at IS NULL, exit IS NULL, applied_count IS NULL, cost_micros IS NULL, usage) FROM agent_run WHERE tenant_id = $1 AND id = $2", tenantA, agentA2); got != "starting t t t t {}" {
		t.Errorf("a new run = %s, want starting, open, without a path, a count or a cost", got)
	}
}

// ADR-012-A3 CI-7 and ADR-024-E1 test 8: every combination of status, exit,
// applied_count and closed_at.
func TestTICK1348ExitAndCount(t *testing.T) {
	seedAI(t)
	worker := asRole(t, "nava_worker")
	paths := map[string][]string{"succeeded": {"'next'", "'on_rejected'", "'on_timeout'"}, "failed": {"'on_error'"}, "cancelled": {"NULL"}, "starting": {"NULL"}, "running": {"NULL"}, "waiting": {"NULL"}}
	accepted := 0
	for status, exits := range paths {
		ended := status == "succeeded" || status == "failed" || status == "cancelled"
		for _, exit := range []string{"NULL", "'next'", "'on_rejected'", "'on_timeout'", "'on_error'", "'on_suggested'"} {
			for _, count := range []string{"NULL", "-1", "0", "1"} {
				for _, closed := range []string{"NULL", "now()"} {
					ok := slices.Contains(exits, exit) && (count == "NULL") == (exit == "NULL") && count != "-1" &&
						(exit != "'on_rejected'" || count == "0") && ended == (closed == "now()")
					what := fmt.Sprintf("status %s, exit %s, applied_count %s, closed_at %s", status, exit, count, closed)
					set := fmt.Sprintf("status = '%s', exit = %s, applied_count = %s, closed_at = %s", status, exit, count, closed)
					err := inTenantTx(worker, tenantA, func(tx pgx.Tx) error {
						if _, err := tx.Exec(t.Context(), "UPDATE agent_run SET "+set+" WHERE id = $1", agentA1); err != nil {
							return err
						}
						return errRollback
					})
					if ok {
						accepted++
					}
					if code := sqlState(err); (ok && !errors.Is(err, errRollback)) || (!ok && code != "23514") {
						t.Errorf("%s: %v; accepted want %v", what, err, ok)
					}
				}
			}
		}
	}
	if accepted != 11 { // succeeded 5, failed 2, cancelled 1, open 3
		t.Errorf("the oracle accepts %d combinations, want 11", accepted)
	}
}

// The end of a run is final, and a start can end in each way.
func TestTICK1348EndIsFinal(t *testing.T) {
	super := seedAI(t)
	worker, app := asRole(t, "nava_worker"), asRole(t, "nava_app")
	const failed = "status = 'failed', exit = 'on_error', applied_count = 0, closed_at = now()"
	for _, set := range []string{"status = 'running'", failed, "status = 'cancelled', closed_at = now()"} {
		err := inTenantTx(worker, tenantA, func(tx pgx.Tx) error {
			tag, err := tx.Exec(t.Context(), "UPDATE agent_run SET "+set+" WHERE id = $1 AND status = 'starting'", agentA1)
			if err != nil || tag.RowsAffected() != 1 {
				return fmt.Errorf("%v, %w", tag, err)
			}
			return errRollback
		})
		if !errors.Is(err, errRollback) {
			t.Errorf("from starting: %s: %v", set, err)
		}
	}
	if n, err := execIn(worker, tenantA, "UPDATE agent_run SET status = 'succeeded', exit = 'next', applied_count = 1, closed_at = now() WHERE id = $1", agentA1); err != nil || n != 1 {
		t.Fatalf("end the run: %d rows, %v", n, err)
	}
	state := "SELECT concat_ws(' ', status, exit, applied_count, closed_at) FROM agent_run WHERE id = '" + agentA1 + "'"
	before := queryString(t, super, state)
	for _, set := range []string{
		failed, "status = 'cancelled', exit = NULL, applied_count = NULL", "status = 'running', exit = NULL, applied_count = NULL, closed_at = NULL",
		"exit = 'on_timeout'", "applied_count = 2", "closed_at = closed_at + interval '1 second'", "closed_at = 'infinity'",
	} {
		_, err := execIn(worker, tenantA, "UPDATE agent_run SET "+set+" WHERE id = $1", agentA1)
		if sqlState(err) != "42501" || !strings.Contains(err.Error(), "the end of a run is final") {
			t.Errorf("the worker changes an ended run: %s: %v, want 42501 from agent_run_final", set, err)
		}
	}
	if n, err := execIn(app, tenantA, stopAgent, agentA1); err != nil || n != 0 {
		t.Errorf("the API stops an ended run: %d rows, %v; want 0", n, err)
	}
	// A repeated end that looks for an open run finds none, and a late turn's
	// cost still counts.
	if n, err := execIn(worker, tenantA, "UPDATE agent_run SET "+failed+" WHERE id = $1 AND closed_at IS NULL", agentA1); err != nil || n != 0 {
		t.Errorf("a repeated end: %d rows, %v; want 0", n, err)
	}
	if n, err := execIn(worker, tenantA, "UPDATE agent_run SET cost_micros = 5, chain_head = sha256('x') WHERE id = $1", agentA1); err != nil || n != 1 {
		t.Errorf("cost and chain head of an ended run: %d rows, %v; want 1", n, err)
	}
	if got := queryString(t, super, state); got != before {
		t.Errorf("the ended run = %s, want %s", got, before)
	}
}

// A run starts open and ends at now(), for the worker too: another closed_at
// would delete its texts too early or never, and one near the end of the
// timestamp range would stop the purge for every tenant.
func TestTICK1348RunEndsNow(t *testing.T) {
	super := seedAI(t)
	worker := asRole(t, "nava_worker")
	for _, at := range []string{"'294276-12-31'", "'infinity'", "'-infinity'", closedPast, "now() + interval '1 microsecond'"} {
		for _, end := range []string{"status = 'succeeded', exit = 'next', applied_count = 1", "status = 'failed', exit = 'on_error', applied_count = 0", "status = 'cancelled'"} {
			_, err := execIn(worker, tenantA, "UPDATE agent_run SET "+end+", closed_at = "+at+" WHERE id = $1", agentA1)
			if sqlState(err) != "42501" || !strings.Contains(err.Error(), "a run ends at now()") {
				t.Errorf("%s at %s: %v, want 42501 from agent_run_ends_now", end, at, err)
			}
		}
	}
	for _, c := range []struct{ columns, values string }{
		{", status, closed_at", ", 'cancelled', now()"},
		{", status, closed_at", ", 'cancelled', 'infinity'"},
		{", status, exit, applied_count, closed_at", ", 'succeeded', 'next', 1, '294276-12-31'"},
		{", status", ", 'running'"},
	} {
		_, err := execIn(worker, tenantA, aiRunSQL(c.columns, c.values), tenantA, agentA2)
		wantPolicyRefusal(t, "insert a run with"+c.values, err)
	}
	if got := queryString(t, super, "SELECT string_agg(status, ',') FROM agent_run"); got != "starting,starting" {
		t.Errorf("runs = %s, want the two seeded ones, starting", got)
	}
	for _, set := range []string{"status = 'cancelled', closed_at = now()", "cost_micros = 7"} {
		if n, err := execIn(worker, tenantA, "UPDATE agent_run SET "+set+" WHERE id = $1", agentA1); err != nil || n != 1 {
			t.Errorf("%s: %d rows, %v; want 1", set, n, err)
		}
	}
}

// Only a person's decision makes a suggestion accepted: it starts open.
func TestTICK1348SuggestionStartsOpen(t *testing.T) {
	seedAI(t)
	worker := asRole(t, "nava_worker")
	if n, err := execIn(worker, tenantA, insertAction, tenantA, agentA1, 2, "x"); err != nil || n != 1 {
		t.Fatalf("a second action: %d rows, %v", n, err)
	}
	for _, status := range []string{"accepted", "rejected", "timed_out"} {
		by := "$1"
		if status == "timed_out" {
			by = "NULL"
		}
		_, err := execIn(worker, tenantA, `INSERT INTO ai_suggestion (tenant_id, run_id, call_no, expires_at, status, decided_by, decided_at)
			VALUES ($1, $2, 2, now() + interval '1 day', '`+status+"', "+by+", now())", tenantA, agentA1)
		wantPolicyRefusal(t, "insert a suggestion as "+status, err)
	}
}

// ADR-024-E1 test 7, the agent_run part.
func TestTICK1348AppOnlyStopsOpenRuns(t *testing.T) {
	super := seedAI(t)
	app := asRole(t, "nava_app")
	for _, set := range []string{
		"status = 'running'", "status = 'waiting'", "status = 'starting'",
		"status = 'failed', closed_at = now()", "status = 'succeeded', closed_at = now()",
		"status = 'cancelled'", "closed_at = now()",
		"status = 'cancelled', closed_at = " + closedPast, "status = 'cancelled', closed_at = now() + interval '1 microsecond'",
		"status = 'cancelled', closed_at = 'infinity'", "status = 'cancelled', closed_at = '-infinity'",
	} {
		_, err := execIn(app, tenantA, "UPDATE agent_run SET "+set+" WHERE id = $1", agentA1)
		// agent_run_ends_now refuses another time before the policy sees it.
		if strings.Contains(set, "status = 'cancelled', closed_at") {
			if sqlState(err) != "42501" || !strings.Contains(err.Error(), "a run ends at now()") {
				t.Errorf("%s: %v, want 42501 from agent_run_ends_now", set, err)
			}
			continue
		}
		wantPolicyRefusal(t, set, err)
	}
	seedAgentRun(t, tenantA, agentA2)
	if n, err := execIn(app, tenantA, stopAgent, agentA2); err != nil || n != 1 {
		t.Fatalf("stop: %d rows, %v; want 1", n, err)
	}
	for _, c := range []struct{ what, tenant, run string }{
		{"a stopped run", tenantA, agentA2},
		{"B's run", tenantA, agentB1},
		{"a run without a tenant set", "", agentA1},
	} {
		for _, q := range []string{stopAgent, "UPDATE agent_run SET status = 'running', closed_at = NULL WHERE id = $1"} {
			if n, err := execIn(app, c.tenant, q, c.run); err != nil || n != 0 {
				t.Errorf("%s: %s: %d rows, %v; want 0", c.what, q, n, err)
			}
		}
		for _, lock := range []string{"UPDATE", "NO KEY UPDATE", "SHARE", "KEY SHARE"} {
			if n, err := rowsIn(app, c.tenant, "SELECT 1 FROM agent_run WHERE id = $1 FOR "+lock, c.run); err != nil || n != 0 {
				t.Errorf("%s: FOR %s: %d rows, %v; want 0", c.what, lock, n, err)
			}
		}
	}
	if got := queryString(t, super, "SELECT string_agg(status || ' ' || (closed_at IS NOT NULL), ',' ORDER BY id) FROM agent_run"); got != "starting false,cancelled true,starting false" {
		t.Errorf("runs A1, A2, B1 = %s", got)
	}
}

func TestTICK1348TurnsAndActions(t *testing.T) {
	super := seedAI(t)
	worker := asRole(t, "nava_worker")
	if got := queryString(t, super, "SELECT concat_ws(' ', attempt, input_round, status) FROM agent_action WHERE run_id = $1", agentA1); got != "1 0 staged" {
		t.Errorf("an action that names no attempt, round or status = %s, want 1 0 staged", got)
	}
	if got := queryString(t, super, "SELECT (cost_micros IS NULL)::text FROM agent_turn WHERE run_id = $1", agentA1); got != "true" {
		t.Errorf("a turn without a cost has one, want NULL: unknown is not 0 (D-13-22)")
	}
	action := func(columns, values string) string {
		return "INSERT INTO agent_action (tenant_id, run_id, call_no, kind, policy, idempotency_key" + columns + ") VALUES ($1, $2, 7, 'k', 'auto', 'key'" + values + ")"
	}
	turn := func(column, value string) string {
		return "INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content_hash, prev_hash, hash, " + column + ") VALUES ($1, $2, 7, 'user', sha256('c'), sha256('p'), sha256('h'), " + value + ")"
	}
	for _, c := range []struct{ sql, code, constraint string }{
		{action(", input_round", ", -1"), "23514", "agent_action_input_round_check"},
		{action(", input_round", ", NULL"), "23502", ""},
		{action(", attempt", ", 0"), "23514", "agent_action_attempt_check"},
		{action(", status", ", 'done'"), "23514", "agent_action_status_check"},
		{strings.Replace(action("", ""), "'auto'", "'always'", 1), "23514", "agent_action_policy_check"},
		{strings.Replace(action("", ""), "'key'", "'"+agentA1+":1'", 1), "23505", "agent_action_idempotency_key_key"},
		{turn("cost_micros", "9007199254740992"), "23514", "agent_turn_numbers_check"},
		{turn("tokens_in", "-1"), "23514", "agent_turn_numbers_check"},
		{strings.Replace(turn("reported", "true"), "sha256('p')", "''", 1), "23514", "agent_turn_hashes_check"},
		{strings.Replace(turn("reported", "true"), "$2, 7", "$2, 1", 1), "23505", "agent_turn_pkey"},
		{turn("cost_micros", "9007199254740991"), "", ""},
		{action("", ""), "", ""},
	} {
		_, err := execIn(worker, tenantA, c.sql, tenantA, agentA1)
		wantConstraint(t, c.sql, err, c.code, c.constraint)
	}
}

func TestTICK1348Suggestions(t *testing.T) {
	super := seedAI(t)
	worker, app := asRole(t, "nava_worker"), asRole(t, "nava_app")
	run := func(conn *pgx.Conn, want int64, what, sql string, args ...any) {
		t.Helper()
		if n, err := execIn(conn, tenantA, sql, args...); err != nil || n != want {
			t.Errorf("%s: %d rows, %v; want %d", what, n, err, want)
		}
	}
	_, err := execIn(worker, tenantA, "INSERT INTO ai_suggestion (tenant_id, run_id, call_no) VALUES ($1, $2, 1)", tenantA, agentA1)
	wantSQLState(t, "without expires_at", err, "23502")
	run(worker, 0, "the same proposal again", insertSuggestion, tenantA, agentA1, 1, "again")
	run(worker, 1, "a second action", insertAction, tenantA, agentA1, 2, "x")
	_, err = execIn(worker, tenantA, insertSuggestion, tenantA, agentA1, 2, "second")
	wantConstraint(t, "a second open suggestion", err, "23505", "ai_suggestion_one_open")

	for _, set := range []string{
		"status = 'timed_out', decided_at = now()", "status = 'pending'", "status = 'accepted'",
		"status = 'accepted', decided_at = now()", "status = 'accepted', decided_by = '" + tenantA + "'",
		"status = 'rejected', decided_by = '" + tenantA + "', decided_at = now() - interval '1 microsecond'",
		"status = 'rejected', decided_by = '" + tenantA + "', decided_at = now() + interval '1 day'",
	} {
		_, err := execIn(app, tenantA, "UPDATE ai_suggestion SET "+set+" WHERE run_id = $1", agentA1)
		wantPolicyRefusal(t, "the API sets "+set, err)
	}
	run(app, 0, "decide B's suggestion", acceptSuggestion, tenantA, agentB1)
	exec(t, super, "UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", agentA1)
	run(app, 0, "decide after it expired", acceptSuggestion, tenantA, agentA1)
	exec(t, super, "UPDATE ai_suggestion SET expires_at = now() + interval '1 day' WHERE run_id = $1", agentA1)
	run(app, 1, "accept", acceptSuggestion, tenantA, agentA1)
	run(app, 0, "decide twice", acceptSuggestion, tenantA, agentA1)
	run(worker, 0, "the same proposal after it was accepted", insertSuggestion, tenantA, agentA1, 1, "again")
	_, err = execIn(worker, tenantA, "UPDATE ai_suggestion SET status = 'timed_out' WHERE run_id = $1", agentA1)
	if sqlState(err) != "42501" || !strings.Contains(err.Error(), "a decision is final") {
		t.Errorf("the worker expires a decided suggestion: %v, want 42501 from ai_suggestion_decide_once", err)
	}
	run(worker, 1, "the next suggestion, once the first is decided", insertSuggestion, tenantA, agentA1, 2, "second")
	run(worker, 1, "the worker expires it", "UPDATE ai_suggestion SET status = 'timed_out', decided_at = now() WHERE run_id = $1 AND status = 'pending'", agentA1)
	if got := queryString(t, super, "SELECT string_agg(concat_ws(' ', call_no, status, decided_by IS NOT NULL, row_version, payload->>'reason'), ',' ORDER BY call_no) FROM ai_suggestion WHERE run_id = $1", agentA1); got != "1 accepted t 2 MARK-reason,2 timed_out f 2 second" {
		t.Errorf("suggestions = %s", got)
	}
}

// ADR-012-E6 test 3: a key is written once, and never for an ended run.
func TestTICK1348KeyOnlyForAnOpenRun(t *testing.T) {
	super := seedAI(t)
	worker := asRole(t, "nava_worker")
	const key = "SELECT encode(key, 'hex') FROM agent_run_key WHERE run_id = $1"
	before := queryString(t, super, key, agentA1)
	if n, err := execIn(worker, tenantA, insertRunKeyOrGet, tenantA, agentA1); err != nil || n != 0 {
		t.Errorf("the key again while the run is open: %d rows, %v; want 0", n, err)
	}
	if _, err := execIn(asRole(t, "nava_app"), tenantA, stopAgent, agentA1); err != nil {
		t.Fatal(err)
	}
	_, err := execIn(worker, tenantA, insertRunKeyOrGet, tenantA, agentA1)
	wantPolicyRefusal(t, "the key again after the run ended", err)
	if got := queryString(t, super, key, agentA1); got != before {
		t.Errorf("the key changed from %s to %s", before, got)
	}
	_, err = execIn(worker, tenantA, "INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, 'short')", tenantA, agentA1)
	wantPolicyRefusal(t, "a short key for an ended run", err)
	wantConstraint(t, "a short key", inRollback(super, "UPDATE agent_run_key SET key = 'short'"), "23514", "agent_run_key_key_check")
}

func TestTICK1348StartersCopy(t *testing.T) {
	seedAI(t)
	worker := asRole(t, "nava_worker")
	const u = "'" + aiStep + "'::uuid"
	for _, c := range []struct{ what, versions, steps, code string }{
		{"not recorded", "NULL", "NULL", ""},
		{"no starter", "'{}'", "'{}'", ""},
		{"two starters", "ARRAY[" + u + ", " + u + "]", "ARRAY[" + u + ", " + u + "]", ""},
		{"only versions", "'{}'", "NULL", "23514"},
		{"different lengths", "ARRAY[" + u + "]", "'{}'", "23514"},
		{"a NULL step", "ARRAY[" + u + "]", "ARRAY[NULL]::uuid[]", "23514"},
	} {
		constraint := ""
		if c.code != "" {
			constraint = "agent_run_starters_check"
		}
		sql := strings.NewReplacer("$2, 'wf:'", "gen_random_uuid(), '"+c.what+"'", " || $2::uuid::text", "").
			Replace(aiRunSQL(", definition_version_id, starter_version_ids, starter_step_ids", ", "+u+", "+c.versions+", "+c.steps))
		_, err := execIn(worker, tenantA, sql, tenantA)
		wantConstraint(t, c.what, err, c.code, constraint)
	}
}

// D-13-18: the copy for a retried run.
func TestTICK1348AIApplied(t *testing.T) {
	seedAI(t)
	insert := func(retry, applied string) string {
		return `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, retry_of, write_key_run_id, start_step_id, ai_applied)
			VALUES ($1, gen_random_uuid(), $1, 'nava.interpreter', ` + strings.Repeat(retry+", ", 3) + applied + ")"
	}
	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		for _, c := range []struct{ what, retry, applied, code string }{
			{"a retry", "gen_random_uuid()", `'{"` + aiStep + `": 1}'`, ""},
			{"a retry that passed no AI step", "gen_random_uuid()", "NULL", ""},
			{"not a retry", "NULL", `'{"` + aiStep + `": 1}'`, "23514"},
			{"a list", "gen_random_uuid()", "'[1]'", "23514"},
			{"a JSON null", "gen_random_uuid()", "'null'", "23514"},
		} {
			constraint := ""
			if c.code != "" {
				constraint = "workflow_ref_ai_applied"
			}
			_, err := execIn(conn, tenantA, insert(c.retry, c.applied), tenantA)
			wantConstraint(t, role+": "+c.what, err, c.code, constraint)
		}
	}
}

func TestTICK1348ConfigurationLimits(t *testing.T) {
	super := seedAI(t)
	model := func(column, value string) string {
		values := map[string]string{"version": "1", "role": "'other'", "adapter": "'ai.openai_compatible'", "base_url": "'https://m.example.test'", "model": "'m'", "installation_model": "NULL", "region": "NULL", "state": "'active'", "price_input_micros": "NULL", "price_output_micros": "NULL"}
		for i, c := range strings.Split(column, ",") {
			if c != "" {
				values[c] = strings.Split(value, ",")[i]
			}
		}
		cols := slices.Sorted(maps.Keys(values))
		vals := make([]string, len(cols))
		for i, c := range cols {
			vals[i] = values[c]
		}
		return "INSERT INTO ai_model_config (tenant_id, id, created_by, " + strings.Join(cols, ", ") + ") VALUES ($1, '" + agentA2 + "', $1, " + strings.Join(vals, ", ") + ")"
	}
	settings := func(column, value string) string {
		return "INSERT INTO tenant_ai_settings (tenant_id, " + column + ") VALUES ($1, " + value + ")"
	}
	long := "'" + strings.Repeat("a", 64) + "'"
	for _, c := range []struct{ sql, code, constraint string }{
		{model("", ""), "", ""},
		{model("base_url,model,installation_model,region", "NULL,NULL,'large','eu-west'"), "", ""},
		{model("base_url,model", "NULL,NULL"), "23514", "ai_model_config_target_check"},
		{model("installation_model", "'large'"), "23514", "ai_model_config_target_check"},
		{model("base_url,installation_model", "NULL,'large'"), "23514", "ai_model_config_model_check"},
		{model("model", "NULL"), "23514", "ai_model_config_model_check"},
		{model("price_input_micros,price_output_micros", "0,0"), "", ""},
		{model("price_input_micros,price_output_micros", "150000,600000"), "", ""},
		{model("price_input_micros,price_output_micros", "-1,0"), "23514", "ai_model_config_price_input_check"},
		{model("price_input_micros,price_output_micros", "0,-1"), "23514", "ai_model_config_price_output_check"},
		{model("price_input_micros", "1"), "23514", "ai_model_config_prices_check"},
		{model("price_output_micros", "1"), "23514", "ai_model_config_prices_check"},
		{model("base_url,model,installation_model,price_input_micros,price_output_micros", "NULL,NULL,'large',0,0"), "23514", "ai_model_config_installation_price_check"},
		{model("base_url", "''"), "23514", "ai_model_config_lengths_check"},
		{model("model", "''"), "23514", "ai_model_config_lengths_check"},
		{model("region", "'EU'"), "23514", "ai_model_config_region_check"},
		{model("region", "''"), "23514", "ai_model_config_region_check"},
		{model("region", long), "23514", "ai_model_config_region_check"},
		{model("role", "'Two words'"), "23514", "ai_model_config_role_check"},
		{model("role", "'a_new_job'"), "", ""}, // no list of jobs in the database
		{model("adapter", "'openai'"), "23514", "ai_model_config_adapter_check"},
		{model("state", "'gone'"), "23514", "ai_model_config_state_check"},
		{model("version", "0"), "23514", "ai_model_config_version_check"},
		{model("role", "'triage'"), "23505", "ai_model_config_active_role"},
		{model("role,state", "'triage','superseded'"), "", ""},
		{settings("residency", "'eu-west'"), "", ""},
		{settings("residency", "'EU west'"), "23514", "tenant_ai_settings_residency_check"},
		{settings("turn_text_retention_days", "0"), "", ""},
		{settings("turn_text_retention_days", "36500"), "", ""},
		{settings("turn_text_retention_days", "-1"), "23514", "tenant_ai_settings_retention_check"},
		{settings("turn_text_retention_days", "36501"), "23514", "tenant_ai_settings_retention_check"},
		{settings("monthly_cost_cap_micros", "-1"), "23514", "tenant_ai_settings_cost_cap_check"},
		{settings("row_version", "0"), "23514", "tenant_ai_settings_row_version_check"},
	} {
		wantConstraint(t, c.sql, inRollback(super, c.sql, tenantA), c.code, c.constraint)
	}
	wantConstraint(t, "a model by B's principal", inRollback(super, strings.Replace(model("", ""), "', $1,", "', '"+tenantB+"',", 1), tenantA), "23503", "ai_model_config_created_by_fkey")
}

// agent_version never changes, for the owner of a grant and the superuser alike.
func TestTICK1348AgentVersionIsImmutable(t *testing.T) {
	super := seedAI(t)
	for _, set := range []string{"spec = '{\"a\": 1}'", "published_at = now()", "source = 'platform'", "version = 2"} {
		err := inRollback(super, "UPDATE agent_version SET "+set)
		if sqlState(err) != "42501" || !strings.Contains(err.Error(), "never changes") {
			t.Errorf("UPDATE agent_version SET %s: %v, want 42501 from agent_version_immutable", set, err)
		}
	}
}

// No configuration is written without an entry about that row, in the same
// transaction.
func TestTICK1348AuditAtCommit(t *testing.T) {
	seedAI(t)
	app := asRole(t, "nava_app")
	for _, c := range []struct {
		table, id  string
		statements []string
	}{
		{"tenant_ai_settings", tenantA, []string{
			"INSERT INTO tenant_ai_settings (tenant_id) SELECT $1::uuid WHERE $1::uuid = $2::uuid",
			"UPDATE tenant_ai_settings SET opt_in = true WHERE tenant_id = $1 AND tenant_id = $2",
			"UPDATE tenant_ai_settings SET residency = 'eu' WHERE tenant_id = $1 AND tenant_id = $2",
			"UPDATE tenant_ai_settings SET turn_text_retention_days = 0 WHERE tenant_id = $1 AND tenant_id = $2",
			"UPDATE tenant_ai_settings SET monthly_cost_cap_micros = 5 WHERE tenant_id = $1 AND tenant_id = $2",
			"UPDATE tenant_ai_settings SET row_version = 2 WHERE tenant_id = $1 AND tenant_id = $2",
		}},
		{"ai_model_config", agentA2, []string{
			"INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by) VALUES ($1, $2, 1, 'other', 'ai.openai_compatible', 'https://m.example.test', 'm', $1)",
			"UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1 AND id = $2",
		}},
		{"agent_version", agentA2, []string{
			"INSERT INTO agent_version (tenant_id, agent_key, version, id, source, spec) VALUES ($1, 'triage', 2, $2, 'tenant', '{}')",
		}},
	} {
		write := func(sql, about string) error {
			return inTenantTx(app, tenantA, func(tx pgx.Tx) error {
				if about != "" {
					if _, err := tx.Exec(t.Context(), secretEntry, tenantA, c.table, about); err != nil {
						return err
					}
				}
				tag, err := tx.Exec(t.Context(), sql, tenantA, c.id)
				if err == nil && tag.RowsAffected() != 1 {
					t.Errorf("%s: %d rows, want 1", sql, tag.RowsAffected())
				}
				return err
			})
		}
		for _, sql := range c.statements {
			for what, about := range map[string]string{"with no entry": "", "with another row's entry": agentB1} {
				if code, con := pgErrDetail(write(sql, about)); code != "23514" || con != c.table+"_audit_commit_check" {
					t.Errorf("%s %s: %s on %q, want 23514 on %s_audit_commit_check", sql, what, code, con, c.table)
				}
			}
			if err := write(sql, c.id); err != nil {
				t.Fatalf("%s with its entry: %v", sql, err)
			}
		}
	}
}

// PostgreSQL joins permissive policies with OR, so a second update policy for
// nava_app would undo the stop's or the decision's rule. The catalogue gate
// accepts one with the plain tenant test, so this counts them.
func TestTICK1348OneAppUpdatePolicy(t *testing.T) {
	migratedPlatform(t)
	if got := queryString(t, superNava(t), `SELECT string_agg(policyname, ',' ORDER BY policyname) FROM pg_policies
		WHERE schemaname = 'public' AND tablename IN ('agent_run', 'ai_suggestion') AND cmd IN ('UPDATE', 'ALL') AND roles && '{nava_app,public}'::name[]`); got != "agent_run_app_stop,ai_suggestion_app_decide" {
		t.Errorf("nava_app's update policies = %s, want agent_run_app_stop and ai_suggestion_app_decide alone", got)
	}
}

// The gate refuses a database in which one of the rules is wider or missing.
func TestTICK1348PoliciesArePinned(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	plain := "tenant_id = " + appTenant
	for _, c := range []struct{ change, want string }{
		{"SELECT 1", ""},
		{"ALTER POLICY agent_run_app_stop ON agent_run USING (" + plain + ") WITH CHECK (" + plain + ")", "agent_run_app_stop = "},
		{"ALTER POLICY ai_suggestion_app_decide ON ai_suggestion WITH CHECK (" + plain + ")", "ai_suggestion_app_decide = "},
		{"ALTER POLICY agent_run_purge_select ON agent_run USING (true)", "agent_run_purge_select (allow-listed) = "},
		{"ALTER POLICY agent_run_key_purge ON agent_run_key USING (true)", "agent_run_key_purge (allow-listed) = "},
		{"ALTER POLICY agent_turn_purge ON agent_turn WITH CHECK (true)", "agent_turn_purge (allow-listed) = "},
		{"DROP POLICY agent_run_key_open_run ON agent_run_key", "public.agent_run_key.agent_run_key_open_run is missing"},
		{`DROP POLICY agent_run_key_open_run ON agent_run_key;
			CREATE POLICY agent_run_key_open_run ON agent_run_key FOR INSERT TO nava_worker WITH CHECK (EXISTS (SELECT 1 FROM agent_run r
			WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id AND r.closed_at IS NULL))`, "agent_run_key_open_run on agent_run_key is PERMISSIVE, want RESTRICTIVE"},
	} {
		tx, err := super.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), c.change); err != nil {
			t.Fatal(err)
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

// The stop finds a run's open agents by the parent's workflow id.
func TestTICK1348Indexes(t *testing.T) {
	migratedPlatform(t)
	got := queryString(t, superNava(t), `SELECT string_agg(indexname || ' ' || substring(indexdef FROM '\(.*'), E'\n' ORDER BY indexname COLLATE "C") FROM pg_indexes
		WHERE schemaname = 'public' AND tablename IN ('agent_run', 'agent_turn', 'agent_action', 'agent_run_key', 'agent_payload', 'ai_suggestion',
			'ai_model_config', 'agent_version', 'tenant_ai_settings')`)
	want := strings.Join([]string{
		"agent_action_idempotency_key_key (tenant_id, idempotency_key)",
		"agent_action_pkey (tenant_id, run_id, call_no)",
		"agent_action_purge_target (tenant_id, run_id) WHERE (target IS NOT NULL)",
		"agent_payload_pkey (tenant_id, run_id, mac)",
		"agent_run_key_pkey (tenant_id, run_id)",
		"agent_run_open (tenant_id, workflow_id) WHERE (closed_at IS NULL)",
		"agent_run_pkey (tenant_id, id)",
		"agent_run_record (tenant_id, subject_record_id)",
		"agent_run_run_key_key (tenant_id, run_key)",
		"agent_run_workflow (tenant_id, workflow_id, created_at)",
		"agent_turn_pkey (tenant_id, run_id, turn_no)",
		"agent_turn_purge_content (tenant_id, run_id) WHERE (content IS NOT NULL)",
		"agent_version_id_key (tenant_id, id)",
		"agent_version_pkey (tenant_id, agent_key, version)",
		"ai_model_config_active_role (tenant_id, role) WHERE (state = 'active'::text)",
		"ai_model_config_pkey (tenant_id, id, version)",
		"ai_suggestion_call_key (tenant_id, run_id, call_no)",
		"ai_suggestion_one_open (tenant_id, run_id) WHERE (status = 'pending'::text)",
		"ai_suggestion_pkey (tenant_id, id)",
		"ai_suggestion_purge_payload (tenant_id, run_id) WHERE (payload IS NOT NULL)",
		"tenant_ai_settings_pkey (tenant_id)",
	}, "\n")
	if got != want {
		t.Errorf("indexes:\n%s\nwant:\n%s", got, want)
	}
}

// Down refuses while there is something to lose, file by file, and otherwise
// restores the schema; up again gives the same.
func TestTICK1348UpDownUp(t *testing.T) {
	m := freshCluster(t)
	before, after := migrationsBefore(t, aiAuditMigration), migrationsThrough(t, aiLastMigration)
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	old := publicSchema(t, super)
	const filenode = "SELECT pg_relation_filenode('workflow_ref')::text"
	oldFile := queryString(t, super, filenode)
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := queryString(t, super, filenode); got != oldFile {
		t.Error("workflow_ref was rewritten")
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM pg_constraint WHERE NOT convalidated"); got != "0" {
		t.Errorf("%s constraints not validated", got)
	}
	upgraded := publicSchema(t, super)

	seedAIConfig(t, super, tenantA)
	seedAgentRun(t, tenantA, agentA1)
	exec(t, super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, retry_of, write_key_run_id, start_step_id, ai_applied)
		VALUES ($1, $2, $1, 'nava.interpreter', $2, $2, $2, '{}')`, tenantA, runA)
	exec(t, super, secretEntry, tenantA, "agent_version", tenantA)
	for _, c := range []struct {
		version       int64
		message, undo string
	}{
		{aiAppliedVersion, "workflow_ref has ai_applied values", "DELETE FROM workflow_ref WHERE retry_of IS NOT NULL"},
		{aiSuggestVersion, "ai_suggestion has rows", "DELETE FROM ai_suggestion"},
		{aiRunVersion, "agent_run has rows", "TRUNCATE agent_run CASCADE"},
		{aiModelVersion, "ai_model_config has rows", "DELETE FROM ai_model_config"},
		{aiSettingsVersion, "tenant_ai_settings or agent_version has rows", "DELETE FROM agent_version"},
		{aiAuditCheckVersion, "audit_log has entries of the AI configuration", "DELETE FROM audit_log WHERE subject_type = 'agent_version'"},
	} {
		p := draftsRollback(t, m)
		_, err := p.DownTo(t.Context(), aiBefore)
		if err == nil || !strings.Contains(err.Error(), c.message) || sqlState(err) != "55006" {
			t.Errorf("down: %v, want 55006 and %q", err, c.message)
		}
		if got, err := p.GetDBVersion(t.Context()); err != nil || got != c.version {
			t.Errorf("down stopped at %d, %v; want %d", got, err, c.version)
		}
		exec(t, super, "SET session_replication_role = replica")
		exec(t, super, c.undo)
		exec(t, super, "RESET session_replication_role")
	}
	if _, err := draftsRollback(t, m).DownTo(t.Context(), aiBefore); err != nil {
		t.Fatalf("down: %v", err)
	}
	if _, err := migrateFS(t, m, before); err != nil {
		t.Fatalf("the grants of before, after down: %v", err)
	}
	// Down leaves the audit check unvalidated, as the older downs do.
	loose := strings.NewReplacer("_check t CHECK", "_check CHECK", "_check f CHECK", "_check CHECK", " NOT VALID", "")
	if got := publicSchema(t, super); loose.Replace(strings.Join(got, "\n")) != loose.Replace(strings.Join(old, "\n")) {
		t.Errorf("schema after down:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}
	if _, err := migrateFS(t, m, after); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if got := publicSchema(t, super); !slices.Equal(got, upgraded) {
		t.Errorf("schema after up again:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(upgraded, "\n"))
	}
}

// TICK-1357: the API finds a workflow run's and a record's AI runs by an index,
// under row-level security.
func TestTICK1357AIRunsAreFoundByIndex(t *testing.T) {
	super := seedAI(t)
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version, model_config_id, model_config_version, autonomy)
		SELECT $1, gen_random_uuid(), 'k' || n, 'w' || n / 2, $1, md5((n / 3)::text)::uuid, 'triage', 1, $1, 1, 'suggest' FROM generate_series(1, 5000) n`, tenantA)
	exec(t, super, "RESET session_replication_role")
	exec(t, super, "ANALYZE agent_run")
	app := asRole(t, "nava_app")
	for index, where := range map[string]string{"agent_run_workflow": "workflow_id = 'w7'", "agent_run_record": "subject_record_id = md5('7')::uuid"} {
		tx, err := app.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(t.Context(), "SELECT set_config('app.tenant_id', $1, true)", tenantA); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(t.Context(), "EXPLAIN (COSTS OFF) SELECT id FROM agent_run WHERE tenant_id = '"+tenantA+"' AND "+where+" ORDER BY created_at, id")
		if err != nil {
			t.Fatal(err)
		}
		plan, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(plan, "\n"); !strings.Contains(got, index+" ") || strings.Contains(got, "Seq Scan") {
			t.Errorf("plan does not use %s:\n%s", index, got)
		}
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}
