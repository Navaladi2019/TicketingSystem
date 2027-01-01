//go:build integration

package dbtest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/purge"
)

// TICK-1348: the purge of the AI's texts and the runs' keys (ADR-012-E6 E6-5,
// ADR-024-E1, D-13-19), connected as nava_purge.

const (
	// everything is what seedAgentRun leaves; see aiLeft.
	everything = "key 1, texts 1, turns 1/1, suggestions 1/1, actions 1/1"
	emptied    = "key 0, texts 0, turns 0/1, suggestions 0/1, actions 0/1"
	agentA3    = "0e000000-0000-4000-8000-0000000030a3"
	agentA4    = "0e000000-0000-4000-8000-0000000030a4"
	agentB2    = "0e000000-0000-4000-8000-0000000030b2"
)

// aiLeft counts a run's key, its texts, and for each table that keeps its rows
// how many still have their text, of how many.
func aiLeft(t *testing.T, super *pgx.Conn, run string) string {
	t.Helper()
	return queryString(t, super, `SELECT format('key %s, texts %s, turns %s, suggestions %s, actions %s',
		(SELECT count(*) FROM agent_run_key WHERE run_id = $1), (SELECT count(*) FROM agent_payload WHERE run_id = $1),
		(SELECT count(content) || '/' || count(*) FROM agent_turn WHERE run_id = $1),
		(SELECT count(payload) || '/' || count(*) FROM ai_suggestion WHERE run_id = $1),
		(SELECT count(target) || '/' || count(*) FROM agent_action WHERE run_id = $1))`, run)
}

// endRun ends a run as if that was ago before now.
func endRun(t *testing.T, super *pgx.Conn, run, ago string) {
	t.Helper()
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "UPDATE agent_run SET status = 'succeeded', exit = 'next', applied_count = 1, closed_at = now() - $2::interval WHERE id = $1", run, ago)
	exec(t, super, "RESET session_replication_role")
}

// setRetention gives tenant a settings row with days of retention.
func setRetention(t *testing.T, super *pgx.Conn, tenant string, days int) {
	t.Helper()
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, retentionOf+" ON CONFLICT (tenant_id) DO UPDATE SET turn_text_retention_days = $2", tenant, days)
	exec(t, super, "RESET session_replication_role")
}

// purgeOnce runs one pass, which must not fail.
func purgeOnce(t *testing.T, db purge.Beginner) []purge.Result {
	t.Helper()
	rs := newPurger(t, db, purge.Options{}).Once(t.Context())
	for _, r := range rs {
		if r.Err != nil || r.Skipped {
			t.Errorf("purge %+v", r)
		}
	}
	return rs
}

func wantAILeft(t *testing.T, super *pgx.Conn, what, run, want string) {
	t.Helper()
	if got := aiLeft(t, super, run); got != want {
		t.Errorf("%s: left %s; want %s", what, got, want)
	}
}

// Which runs are due: ended, and their tenant's retention over. 0 days is at
// once, no settings row is 30 days, and an open run never is.
func TestTICK1348PurgeOnlyEndedRunsPastRetention(t *testing.T) {
	super := seedAI(t)
	setRetention(t, super, tenantA, 0)
	seedAgentRun(t, tenantA, agentA2)
	seedAgentRun(t, tenantB, agentB2)
	endRun(t, super, agentA1, "1 second")
	endRun(t, super, agentB1, "31 days")
	endRun(t, super, agentB2, "29 days 23 hours")

	rs := purgeOnce(t, purgePool(t))
	for _, table := range []string{purge.TableAgentPayload, purge.TableAgentTurn, purge.TableAISuggestion, purge.TableAgentAction, purge.TableAgentRunKey} {
		if r := resultFor(t, rs, table); r.Deleted != 2 {
			t.Errorf("%s: %+v, want 2", table, r)
		}
	}
	wantAILeft(t, super, "0 days, ended", agentA1, emptied)
	wantAILeft(t, super, "0 days, starting", agentA2, everything)
	wantAILeft(t, super, "no settings, ended 31 days ago", agentB1, emptied)
	wantAILeft(t, super, "no settings, ended before 30 days", agentB2, everything)

	for _, status := range []string{"running", "waiting"} {
		exec(t, super, "UPDATE agent_run SET status = $2 WHERE id = $1", agentA2, status)
		purgeOnce(t, purgePool(t))
		wantAILeft(t, super, "0 days, "+status, agentA2, everything)
	}
	setRetention(t, super, tenantB, 29)
	for _, r := range purgeOnce(t, purgePool(t)) {
		if strings.HasPrefix(r.Table, "a") && r.Deleted != 1 {
			t.Errorf("after a shorter retention: %+v, want 1", r)
		}
	}
	wantAILeft(t, super, "29 days, ended before that", agentB2, emptied)
	setRetention(t, super, tenantA, 36500)
	endRun(t, super, agentA2, "9000 days")
	purgeOnce(t, purgePool(t))
	wantAILeft(t, super, "the longest retention", agentA2, everything)
}

// D-13-19: the texts go; every other column and every row stays, also when the
// parent's workflow_ref row is long gone.
func TestTICK1348PurgeKeepsTheRows(t *testing.T) {
	super := seedAI(t)
	setRetention(t, super, tenantA, 0)
	if n, err := execIn(asRole(t, "nava_app"), tenantA, acceptSuggestion, tenantA, agentA1); err != nil || n != 1 {
		t.Fatalf("accept: %d rows, %v", n, err)
	}
	exec(t, super, `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, closed_at)
		VALUES ($1, $2, $1, 'nava.interpreter', now() - interval '400 days')`, tenantA, runA)
	endRun(t, super, agentA1, "400 days")
	const rows = `SELECT concat_ws(E'\n',
		(SELECT to_jsonb(r) FROM agent_run r WHERE id = $1), (SELECT to_jsonb(r) - 'content' FROM agent_turn r WHERE run_id = $1),
		(SELECT to_jsonb(r) - 'target' FROM agent_action r WHERE run_id = $1), (SELECT to_jsonb(r) - 'payload' FROM ai_suggestion r WHERE run_id = $1))`
	const marked = `SELECT count(*)::text FROM (SELECT content::text AS x FROM agent_turn WHERE run_id = $1 UNION ALL SELECT target::text FROM agent_action WHERE run_id = $1
		UNION ALL SELECT payload::text FROM ai_suggestion WHERE run_id = $1 UNION ALL SELECT convert_from(bytes, 'UTF8') FROM agent_payload WHERE run_id = $1) t WHERE x LIKE '%MARK-%'`
	before := queryString(t, super, rows, agentA1)
	if got := queryString(t, super, marked, agentA1); got != "4" {
		t.Fatalf("%s markers before the purge, want 4", got)
	}
	purgeOnce(t, purgePool(t))
	if got := queryString(t, super, marked, agentA1); got != "0" {
		t.Errorf("%s markers after the purge, want none", got)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM workflow_ref WHERE outbox_id = $1", runA); got != "0" {
		t.Error("the parent's workflow_ref row is still there")
	}
	after := queryString(t, super, rows, agentA1)
	if after != before {
		t.Errorf("rows after the purge:\n%s\nwant:\n%s", after, before)
	}
	for _, part := range []string{`"exit": "next"`, `"applied_count": 1`, `"status": "accepted"`, `"decided_by": "` + tenantA + `"`, `"content_hash": `} {
		if !strings.Contains(after, part) {
			t.Errorf("no %s in\n%s", part, after)
		}
	}
	wantAILeft(t, super, "B's open run", agentB1, everything)
}

// ADR-012-E6 tests 3, 4 and 5 and ADR-024-E1 test 2: the run is stopped with
// the API's own statement, and the retention is 0 days.
func TestTICK1348PurgeLateWrites(t *testing.T) {
	super := seedAI(t)
	worker, pool := asRole(t, "nava_worker"), purgePool(t)
	setRetention(t, super, tenantA, 0)
	seedAgentRun(t, tenantA, agentA2)
	for _, run := range []string{agentA1, agentA2} {
		if n, err := execIn(asRole(t, "nava_app"), tenantA, stopAgent, run); err != nil || n != 1 {
			t.Fatalf("stop: %d rows, %v", n, err)
		}
	}
	// A2's texts are gone and its key is not, as after a pass that ended there.
	exec(t, super, "DELETE FROM agent_payload WHERE run_id = $1", agentA2)
	if n, err := execIn(worker, tenantA, insertText, tenantA, agentA2, "late"); err != nil || n != 1 {
		t.Fatalf("a text after the stop, while the key is there: %d rows, %v; want 1", n, err)
	}
	purgeOnce(t, pool)
	wantAILeft(t, super, "stopped", agentA1, emptied)
	wantAILeft(t, super, "stopped, with a late text", agentA2, emptied)

	_, err := execIn(worker, tenantA, insertText, tenantA, agentA1, "too late")
	wantConstraint(t, "a text once the key is gone", err, "23503", "agent_payload_key_fkey")
	_, err = execIn(worker, tenantA, insertRunKeyOrGet, tenantA, agentA1)
	wantPolicyRefusal(t, "a new key for the purged run", err)
	if n, err := execIn(worker, tenantA, insertTurn, tenantA, agentA1, 2, "late turn"); err != nil || n != 1 {
		t.Fatalf("a turn once the key is gone: %d rows, %v; want 1", n, err)
	}
	wantAILeft(t, super, "a late turn", agentA1, "key 0, texts 0, turns 1/2, suggestions 0/1, actions 0/1")
	if r := resultFor(t, purgeOnce(t, pool), purge.TableAgentTurn); r.Deleted != 1 {
		t.Errorf("the pass after a late turn: %+v, want 1", r)
	}
	wantAILeft(t, super, "after the next pass", agentA1, "key 0, texts 0, turns 0/2, suggestions 0/1, actions 0/1")
}

// stopBeforeKeys fails the transaction of the keys step.
type stopBeforeKeys struct {
	purge.Beginner
	left int
}

var errStopped = errors.New("stopped")

func (s *stopBeforeKeys) Begin(ctx context.Context) (pgx.Tx, error) {
	if s.left--; s.left < 0 {
		return nil, errStopped
	}
	return s.Beginner.Begin(ctx)
}

// ADR-012-E6 test 6, first part.
func TestTICK1348PurgeFinishesAnInterruptedPass(t *testing.T) {
	super := seedAI(t)
	endRun(t, super, agentA1, "31 days")
	pool := purgePool(t)
	db := &stopBeforeKeys{Beginner: pool, left: len(purge.Statements(1, purge.DefaultWindows())) - 1}
	rs := newPurger(t, db, purge.Options{}).Once(t.Context())
	if r := resultFor(t, rs, purge.TableAgentRunKey); !errors.Is(r.Err, errStopped) {
		t.Fatalf("keys: %+v, want the step stopped", r)
	}
	wantAILeft(t, super, "the interrupted pass", agentA1, strings.Replace(emptied, "key 0", "key 1", 1))
	purgeOnce(t, pool)
	wantAILeft(t, super, "the next pass", agentA1, emptied)
}

// ADR-012-E6 test 6, second part: a text is stored in one connection while
// another deletes the keys. The run's key stays, and the other runs' go.
func TestTICK1348PurgeLateTextDuringTheKeys(t *testing.T) {
	super := seedAI(t)
	for _, run := range []string{agentA2, agentA3, agentA4} {
		seedAgentRun(t, tenantA, run)
	}
	for _, run := range []string{agentA1, agentA2, agentA3, agentA4} {
		endRun(t, super, run, "31 days")
	}
	exec(t, super, "DELETE FROM agent_payload WHERE tenant_id = $1", tenantA)

	worker, pool := asRole(t, "nava_worker"), purgePool(t)
	tx, err := worker.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{"SELECT set_config('app.tenant_id', $1, true)", []any{tenantA}},
		{insertText, []any{tenantA, agentA2, "late"}},
	} {
		if _, err := tx.Exec(t.Context(), s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan []purge.Result, 1)
	p := newPurger(t, pool, purge.Options{})
	go func() { done <- p.Once(t.Context()) }()
	deadline := time.Now().Add(20 * time.Second)
	for queryString(t, super, "SELECT count(*)::text FROM pg_stat_activity WHERE usename = 'nava_purge' AND wait_event_type = 'Lock'") != "1" {
		if time.Now().After(deadline) {
			t.Fatal("the key's deletion never waited for the late text")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r := resultFor(t, <-done, purge.TableAgentRunKey); r.Err != nil || r.Deleted != 3 {
		t.Errorf("keys: %+v, want 3 and no error", r)
	}
	wantAILeft(t, super, "the late run", agentA2, "key 1, texts 1, turns 0/1, suggestions 0/1, actions 0/1")
	for _, run := range []string{agentA1, agentA3, agentA4} {
		wantAILeft(t, super, "another run", run, emptied)
	}
	purgeOnce(t, pool)
	wantAILeft(t, super, "the late run after the next pass", agentA2, emptied)
	wantAILeft(t, super, "B's open run", agentB1, everything)
}

// More keys than one transaction deletes, of two tenants.
func TestTICK1348PurgeManyKeys(t *testing.T) {
	super := seedAI(t)
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
			model_config_id, model_config_version, autonomy, status, closed_at)
		SELECT t, gen_random_uuid(), 'many:' || n, 'nava.interpreter:1', t, t, 'triage', 1, t, 1, 'suggest', 'cancelled', now() - interval '31 days'
		FROM unnest($1::uuid[]) t, generate_series(1, 60) n`, []string{tenantA, tenantB})
	exec(t, super, "INSERT INTO agent_run_key SELECT tenant_id, id, sha256(id::text::bytea) FROM agent_run WHERE closed_at IS NOT NULL")
	exec(t, super, "RESET session_replication_role")
	if r := resultFor(t, purgeOnce(t, purgePool(t)), purge.TableAgentRunKey); r.Deleted != 120 {
		t.Errorf("keys: %+v, want 120", r)
	}
	if got := count(t, super, "agent_run_key"); got != 2 {
		t.Errorf("%d keys left, want the 2 of the open runs", got)
	}
}

// What nava_purge can't do, whatever the statement: ADR-012-E6 test 7, E6-6 and
// D-13-19.
func TestTICK1348PurgeRoleLimits(t *testing.T) {
	super := seedAI(t)
	setRetention(t, super, tenantA, 0)
	conn := asRole(t, "nava_purge")
	all := []string{"DELETE FROM agent_payload", "DELETE FROM agent_run_key",
		"UPDATE agent_turn SET content = NULL", "UPDATE ai_suggestion SET payload = NULL", "UPDATE agent_action SET target = NULL"}
	for _, q := range all {
		if n, err := execIn(conn, "", q); err != nil || n != 0 {
			t.Errorf("open runs: %s: %d rows, %v; want 0", q, n, err)
		}
	}
	for _, q := range []string{"tenant_id FROM agent_run", "tenant_id FROM agent_run_key", "tenant_id FROM agent_payload",
		"tenant_id FROM agent_turn", "tenant_id FROM ai_suggestion", "tenant_id FROM agent_action"} {
		if n, err := rowsIn(conn, "", "SELECT "+q); err != nil || n != 0 {
			t.Errorf("open runs: SELECT %s: %d rows, %v; want 0", q, n, err)
		}
	}
	wantAILeft(t, super, "A's open run", agentA1, everything)

	endRun(t, super, agentA1, "1 second")
	for _, q := range []string{
		// D-13-19 and E6-6, by the grants.
		"DELETE FROM agent_run", "DELETE FROM agent_turn", "DELETE FROM agent_action", "DELETE FROM ai_suggestion", "DELETE FROM tenant_ai_settings",
		"SELECT key FROM agent_run_key", "SELECT * FROM agent_run_key", "SELECT bytes FROM agent_payload", "SELECT content FROM agent_turn",
		"SELECT payload FROM ai_suggestion", "SELECT target FROM agent_action", "SELECT status FROM agent_run", "SELECT opt_in FROM tenant_ai_settings",
		"UPDATE agent_run SET closed_at = now()", "UPDATE agent_run SET applied_count = 0", "UPDATE agent_run_key SET key = NULL", "UPDATE agent_payload SET bytes = NULL",
		"UPDATE agent_turn SET content_hash = NULL", "UPDATE agent_turn SET content = NULL, tokens_in = 0", "UPDATE ai_suggestion SET status = 'rejected'",
		"UPDATE ai_suggestion SET row_version = 9", "UPDATE agent_action SET status = 'void'", "UPDATE tenant_ai_settings SET turn_text_retention_days = 0",
		"INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES (NULL, NULL, NULL)",
		"SELECT base_url FROM ai_model_config", "SELECT spec FROM agent_version", "SELECT ai_applied FROM workflow_ref",
	} {
		_, err := execIn(conn, "", q)
		if sqlState(err) != "42501" || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v, want 42501, permission denied", q, err)
		}
	}
	for table, column := range map[string]string{"agent_turn": "content", "ai_suggestion": "payload", "agent_action": "target"} {
		_, err := execIn(conn, "", fmt.Sprintf(`UPDATE %s SET %s = '"x"'`, table, column))
		wantPolicyRefusal(t, table+" gets another text", err)
	}
	wantAILeft(t, super, "A's ended run", agentA1, everything)
	for _, q := range all {
		if n, err := execIn(conn, "", q); err != nil || n != 1 {
			t.Errorf("an ended run: %s: %d rows, %v; want 1", q, n, err)
		}
	}
	wantAILeft(t, super, "A's ended run, without WHERE", agentA1, emptied)
	wantAILeft(t, super, "B's open run", agentB1, everything)
}
