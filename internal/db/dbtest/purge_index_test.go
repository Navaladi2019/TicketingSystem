//go:build integration

package dbtest

import (
	"context"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

// TICK-146: every batch DELETE, run as nava_purge under its *_purge policies,
// can be served by its 00005 index (record_counters: the S17 partial index on
// period_end, P6-10). The seed is small, so seq scans are
// switched off: a statement or policy change that no index can serve plans a
// Seq Scan anyway and fails here. The plans at volume are in
// docs/data/purge-indexes.md.
func TestT146PurgeStatementsUseTheirIndexes(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedPurgeable(t, super, tenantA, tenantB)
	// Runs and signals enough that finding a run by its whole key and by its
	// tenant alone do not cost the same (TICK-1589).
	exec(t, super, `WITH r AS (INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind)
			SELECT $1, gen_random_uuid(), $1, 'nava.interpreter' FROM generate_series(1, 2000) RETURNING tenant_id, outbox_id)
		INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, dispatched_at)
		SELECT gen_random_uuid(), tenant_id, 'nava.interpreter.signal', outbox_id::text, 'nava.interpreter:' || outbox_id, 1, now() FROM r`, tenantA)
	exec(t, super, "ANALYZE workflow_ref, outbox")
	// Agent runs with every text, mostly emptied already, as in a table that only
	// grows (TICK-1348).
	seedAIConfig(t, super, tenantA)
	exec(t, super, "SET session_replication_role = replica")
	for _, q := range []string{
		`INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
				model_config_id, model_config_version, autonomy, status, closed_at)
			SELECT '` + tenantA + `', gen_random_uuid(), n::text, 'w', '` + tenantA + `', '` + tenantA + `', 'triage', 1, '` + tenantA + `', 1, 'suggest', 'cancelled',
				now() - interval '31 days' FROM generate_series(1, 2000) n`,
		"INSERT INTO agent_run_key SELECT tenant_id, id, sha256(id::text::bytea) FROM agent_run WHERE run_key::int % 10 = 0",
		"INSERT INTO agent_payload SELECT tenant_id, run_id, key, 'json/plain', 'x' FROM agent_run_key",
		`INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash)
			SELECT tenant_id, id, 1, 'user', CASE WHEN run_key::int % 10 = 0 THEN '"x"'::jsonb END, sha256('c'), sha256('p'), sha256('h') FROM agent_run`,
		`INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, idempotency_key)
			SELECT tenant_id, id, 1, 'k', CASE WHEN run_key::int % 10 = 0 THEN '{}'::jsonb END, 'auto', run_key FROM agent_run`,
		`INSERT INTO ai_suggestion (tenant_id, run_id, call_no, payload, expires_at)
			SELECT tenant_id, id, 1, CASE WHEN run_key::int % 10 = 0 THEN '{}'::jsonb END, now() FROM agent_run`,
	} {
		exec(t, super, q)
	}
	exec(t, super, "RESET session_replication_role")
	exec(t, super, "ANALYZE agent_run, agent_run_key, agent_payload, agent_turn, agent_action, ai_suggestion")

	want := map[string][]string{
		purge.TableIdempotencyKeys: {"idempotency_keys_purge_expires"},
		// TICK-1589: the signal's run is looked up by its whole key, and the
		// run's signals through their partial index.
		purge.TableOutbox:      {"outbox_purge_dispatched", "outbox_purge_dead", "workflow_ref_pkey"},
		purge.TableWorkflowRef: {"workflow_ref_purge_closed", "outbox_interpreter_target_seq"},
		// P6-10 (TICK-675, ADR-005 §4.3), the partial index of 20261112193300.
		purge.TableRecordCounters: {"record_counters_period_end"},
		// TICK-1534 (ADR-017-E2 E2-1).
		purge.TableExternalChallenge: {"external_challenge_purge_created"},
		purge.TableExternalBotProof:  {"external_bot_proof_purge_expires"},
		purge.TableExternalSession:   {"external_session_purge_expires"},
		purge.TableExternalLogin:     {"external_login_state_purge_expires"}, // TICK-1639
		// TICK-1348: only what still has a text, and each row's run by its key.
		purge.TableAgentPayload: {"agent_payload_pkey", "agent_run_pkey"},
		purge.TableAgentTurn:    {"agent_turn_purge_content", "agent_run_pkey"},
		purge.TableAISuggestion: {"ai_suggestion_purge_payload", "agent_run_pkey"},
		purge.TableAgentAction:  {"agent_action_purge_target", "agent_run_pkey"},
		purge.TableAgentRunKey:  {"agent_run_key_pkey", "agent_payload_pkey", "agent_run_pkey"},
	}
	ctx := context.Background()
	conn := connect(t, roleConfig(t, "nava_purge", "nava"))
	for _, s := range purge.Statements(purge.MaxBatch, purge.DefaultWindows()) {
		t.Run(s.Table, func(t *testing.T) {
			tx, err := conn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
				t.Fatal(err)
			}
			rows, err := tx.Query(ctx, "EXPLAIN (COSTS OFF) "+s.SQL, s.Args...)
			if err != nil {
				t.Fatal(err)
			}
			var lines []string
			for rows.Next() {
				var l string
				if err := rows.Scan(&l); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, l)
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			plan := strings.Join(lines, "\n")
			if strings.Contains(plan, "Seq Scan") {
				t.Errorf("plan has a Seq Scan:\n%s", plan)
			}
			// Every use of a key index is a lookup by the tenant and the id,
			// never a scan of the whole index.
			for i, l := range lines {
				for idx, second := range map[string]string{"workflow_ref_pkey": "outbox_id =", "outbox_interpreter_target_seq": "target_key ="} {
					if !strings.Contains(l, idx+" ") {
						continue
					}
					if i+1 == len(lines) || !strings.Contains(lines[i+1], "Index Cond") ||
						!strings.Contains(lines[i+1], "tenant_id =") || !strings.Contains(lines[i+1], second) {
						t.Errorf("%s is not looked up by tenant_id and %s\n%s", idx, second, plan)
					}
				}
			}
			for _, l := range lines {
				if strings.Contains(l, "workflow_ref_record") {
					t.Errorf("a run is searched for among its tenant's: %s\n%s", l, plan)
				}
			}
			if strings.Contains(plan, "hashed SubPlan") {
				t.Errorf("plan reads a whole table into a hashed subplan:\n%s", plan)
			}
			t.Logf("%s", plan)
			for _, idx := range want[s.Table] {
				if !strings.Contains(plan, idx) {
					t.Errorf("plan does not use %s:\n%s", idx, plan)
				}
			}
		})
	}
}
