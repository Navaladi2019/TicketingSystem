package isolation

// The AI seed (testdata/seed.sql, TICK-1348): both tenants hold an open agent
// run under the same run key, parent workflow and agent, so a lookup by any of
// them alone would find tenant B's rows. Tenant B has a second run.
const (
	agentRunA1    = "0a000000-0000-4000-8000-0000000030a1"
	agentRunB1    = "0b000000-0000-4000-8000-0000000030b1"
	modelConfigA1 = "0a000000-0000-4000-8000-0000000031a1"
	modelConfigB1 = "0b000000-0000-4000-8000-0000000031b1"
)

// aiPaths are S37's tables, each run as tenant A and aimed at tenant B
// (ADR-012-E6 test 2, ADR-024-E1 test 7), and the roles that must not read a
// run's secret key at all.
func aiPaths() []Path {
	sql := func(name, role string, expect Expect, query string, args ...any) Path {
		return Path{Name: name, Case: "CI-2", Role: role, SQL: &SQLCall{Query: query, Args: args, Expect: expect}}
	}
	const (
		insertRun = `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
			model_config_id, model_config_version, autonomy) VALUES ($1, $2, 'iso-new', 'w', $2, $3, 'triage', 1, $4, 1, 'suggest')`
		insertKey   = "INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, sha256('iso')) ON CONFLICT DO NOTHING"
		insertText  = "INSERT INTO agent_payload (tenant_id, run_id, mac, encoding, bytes) VALUES ($1, $2, sha256('iso'), 'json/plain', 'x')"
		insertTurn  = "INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content_hash, prev_hash, hash) VALUES ($1, $2, 9, 'user', sha256('c'), sha256('p'), sha256('h'))"
		insertAct   = "INSERT INTO agent_action (tenant_id, run_id, call_no, kind, policy, idempotency_key) VALUES ($1, $2, 9, 'k', 'auto', 'iso-new')"
		insertSug   = "INSERT INTO ai_suggestion (tenant_id, run_id, call_no, expires_at) VALUES ($1, $2, 1, now() + interval '1 day')"
		insertModel = `INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, installation_model, created_by)
			VALUES ($1, $2, 1, 'iso_new', 'ai.openai_compatible', 'large', $3)`
		stop   = "UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE "
		accept = "UPDATE ai_suggestion SET status = 'accepted', decided_by = $1, decided_at = now() WHERE run_id = $2"
	)
	paths := []Path{
		sql("agent_run: look a shared run key up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM agent_run WHERE run_key = 'shared-run-key'"),
		sql("agent_run: read tenant B's run by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM agent_run WHERE tenant_id = $1 AND id = $2", TenantB, agentRunB1),
		sql("agent_run: create a run for tenant B", "nava_worker", Denied, insertRun, TenantB, NewID, RecordB1, modelConfigB1),
		sql("agent_run: start tenant A's run on tenant B's record", "nava_worker", Denied, insertRun, TenantA, NewID, RecordB1, modelConfigA1),
		sql("agent_run: start tenant A's run with tenant B's model", "nava_worker", Denied, insertRun, TenantA, NewID, RecordA1, modelConfigB1),
		sql("agent_run: stop a shared workflow's agents", "nava_app", OwnRowsOnly,
			stop+"workflow_id = 'shared-workflow' AND closed_at IS NULL RETURNING tenant_id"),
		sql("agent_run: stop tenant B's run by its id", "nava_app", Denied, stop+"id = $1", agentRunB1),
		sql("agent_run: lock tenant B's run by its id", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM agent_run WHERE id = $1 FOR UPDATE", agentRunB1),
		sql("agent_run: mark tenant B's run running", "nava_worker", Denied,
			"UPDATE agent_run SET status = 'running' WHERE id = $1", agentRunB1),
		// ADR-024-E1 test 7, on tenant A's own open run.
		sql("agent_run: set another status as the API", "nava_app", Denied, "UPDATE agent_run SET status = 'running' WHERE id = $1", agentRunA1),
		sql("agent_run: stop a run in the past as the API", "nava_app", Denied,
			"UPDATE agent_run SET status = 'cancelled', closed_at = now() - interval '31 days' WHERE id = $1", agentRunA1),
		sql("agent_run: stop a run at infinity as the API", "nava_app", Denied,
			"UPDATE agent_run SET status = 'cancelled', closed_at = 'infinity' WHERE id = $1", agentRunA1),
		sql("agent_run: write the path as the API", "nava_app", Denied, "UPDATE agent_run SET exit = 'next' WHERE id = $1", agentRunA1),

		sql("agent_run_key: read tenant B's keys", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, key FROM agent_run_key WHERE run_id = $1 OR tenant_id <> $2", agentRunB1, TenantA),
		sql("agent_run_key: store a key for tenant B's run", "nava_worker", Denied, insertKey, TenantB, agentRunB1),
		sql("agent_run_key: store tenant A's key for tenant B's run", "nava_worker", Denied, insertKey, TenantA, agentRunB1),
		sql("agent_payload: look a shared fingerprint up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, bytes FROM agent_payload WHERE mac = sha256('mac')"),
		sql("agent_payload: store a text for tenant B's run", "nava_worker", Denied, insertText, TenantB, agentRunB1),
		sql("agent_payload: store tenant A's text for tenant B's run", "nava_worker", Denied, insertText, TenantA, agentRunB1),
		sql("agent_turn: read tenant B's turns", "nava_worker", OwnRowsOnly, "SELECT tenant_id, content FROM agent_turn WHERE turn_no = 1"),
		// The API reads what an agent said and did (TICK-1357).
		sql("agent_turn: read tenant B's turns as the API", "nava_app", OwnRowsOnly, "SELECT tenant_id, content FROM agent_turn WHERE turn_no = 1"),
		sql("agent_turn: read the turns of tenant B's run by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, content FROM agent_turn WHERE tenant_id = $1 AND run_id = $2", TenantB, agentRunB1),
		sql("agent_turn: empty a text as the API", "nava_app", Denied, "UPDATE agent_turn SET content = NULL WHERE run_id = $1", agentRunA1),
		sql("agent_turn: add a turn to tenant B's run", "nava_worker", Denied, insertTurn, TenantB, agentRunB1),
		sql("agent_turn: hang tenant A's turn off tenant B's run", "nava_worker", Denied, insertTurn, TenantA, agentRunB1),
		sql("agent_action: look a shared key up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, target FROM agent_action WHERE idempotency_key = 'shared-run-key:1'"),
		sql("agent_action: read tenant B's actions as the API", "nava_app", OwnRowsOnly, "SELECT tenant_id, kind, status FROM agent_action WHERE call_no = 1"),
		sql("agent_action: read the actions of tenant B's run by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, kind, status FROM agent_action WHERE tenant_id = $1 AND run_id = $2", TenantB, agentRunB1),
		sql("agent_action: read what an action would change as the API", "nava_app", Denied, "SELECT target FROM agent_action"),
		sql("agent_action: read an action's key as the API", "nava_app", Denied, "SELECT idempotency_key FROM agent_action"),
		sql("agent_action: add an action to tenant B's run", "nava_worker", Denied, insertAct, TenantB, agentRunB1),
		sql("agent_action: hang tenant A's action off tenant B's run", "nava_worker", Denied, insertAct, TenantA, agentRunB1),
		sql("agent_action: void tenant B's actions", "nava_worker", Denied, "UPDATE agent_action SET status = 'void' WHERE run_id = $1", agentRunB1),

		sql("ai_suggestion: list every tenant's open suggestions", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, status, expires_at FROM ai_suggestion WHERE status = 'pending'"),
		sql("ai_suggestion: read every tenant's open suggestions with their text", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, payload FROM ai_suggestion WHERE status = 'pending'"),
		sql("ai_suggestion: read the text as the API", "nava_app", Denied, "SELECT payload FROM ai_suggestion"),
		sql("ai_suggestion: accept tenant B's suggestion", "nava_app", Denied, accept, PrincipalA1, agentRunB1),
		sql("ai_suggestion: accept as tenant B's principal", "nava_app", Denied, accept, PrincipalB1, agentRunA1),
		sql("ai_suggestion: expire tenant B's suggestion", "nava_worker", Denied, "UPDATE ai_suggestion SET status = 'timed_out' WHERE run_id = $1", agentRunB1),
		sql("ai_suggestion: propose to tenant B", "nava_worker", Denied, insertSug, TenantB, agentRunB1),
		sql("ai_suggestion: hang tenant A's suggestion off tenant B's run", "nava_worker", Denied, insertSug, TenantA, agentRunB1),

		sql("ai_model_config: look a shared role up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, base_url FROM ai_model_config WHERE role = 'triage'"),
		sql("ai_model_config: create a model for tenant B", "nava_app", Denied, insertModel, TenantB, NewID, PrincipalB1),
		sql("ai_model_config: create tenant A's model as tenant B's principal", "nava_app", Denied, insertModel, TenantA, NewID, PrincipalB1),
		sql("ai_model_config: replace tenant B's models", "nava_app", Denied, "UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1", TenantB),
		sql("agent_version: look a shared agent up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, spec FROM agent_version WHERE agent_key = 'triage'"),
		sql("agent_version: publish an agent for tenant B", "nava_app", Denied,
			"INSERT INTO agent_version (tenant_id, agent_key, version, id, source, spec) VALUES ($1, 'iso_new', 1, $2, 'tenant', '{}')", TenantB, NewID),
		sql("tenant_ai_settings: read tenant B's settings", "nava_worker", OwnRowsOnly, "SELECT tenant_id FROM tenant_ai_settings WHERE tenant_id = $1", TenantB),
		sql("tenant_ai_settings: switch tenant B's AI on", "nava_app", Denied, "UPDATE tenant_ai_settings SET opt_in = true WHERE tenant_id = $1", TenantB),
		sql("tenant_ai_settings: shorten tenant B's retention", "nava_app", Denied,
			"UPDATE tenant_ai_settings SET turn_text_retention_days = 0 WHERE tenant_id <> $1", TenantA),
	}
	// ADR-012-E6 E6-6: nobody but nava_worker reads a key.
	for _, role := range []string{"nava_app", "nava_purge", "nava_relay", "nava_onboard", "nava_groupsync", "nava_audit_reader"} {
		paths = append(paths, sql("agent_run_key: read a key as "+role, role, Denied, "SELECT key FROM agent_run_key"))
	}
	return paths
}
