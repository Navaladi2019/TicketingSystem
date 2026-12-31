//go:build integration

package pipeline_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard/agentruntest"
)

// aiDefinition has a step of each AI type. The parser doesn't know them yet
// (TICK-1354), so the version is stored without it.
const aiDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"}, "start": "classify", "steps": [
  {"key": "classify", "type": "ai_classify"}, {"key": "decide", "type": "ai_decide"}, {"key": "draft", "type": "ai_draft"},
  {"key": "agent", "type": "agent"}, {"key": "pause", "type": "timer"}, {"key": "apply", "type": "update_record"}, {"key": "done", "type": "end"}]}`

// aiRuns are runs of aiDefinition.
type aiRuns struct {
	retryFixture
	version uuid.UUID
	ids     map[string]uuid.UUID
}

func newAIRuns(t *testing.T) aiRuns {
	t.Helper()
	x := aiRuns{retryFixture: newRetryFixture(t), version: uuid.New(), ids: map[string]uuid.UUID{}}
	for _, k := range []string{"classify", "decide", "draft", "agent", "pause", "apply", "done"} {
		x.ids[k] = uuid.New()
	}
	sum := sha256.Sum256([]byte(aiDefinition))
	if err := pgx.BeginFunc(t.Context(), x.e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO workflow_definition_versions
			(tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id)
			VALUES ($1, $2, gen_random_uuid(), 1, $3::json, $4, $5, 'record.created', gen_random_uuid())`, x.f.id, x.version, aiDefinition, sum[:], x.ids)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return x
}

// failed ends r at the step failed, after its walks passed the steps.
func (x aiRuns) failed(t *testing.T, r stepRun, failed string, passed ...string) stepRun {
	t.Helper()
	mustExec(t, x.e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'failed', failure_code = 'other', definition_version_id = $2, failed_step_id = $3 WHERE outbox_id = $1`,
		r.run, x.version, x.ids[failed])
	for i, from := range passed {
		to := failed
		if i+1 < len(passed) {
			to = passed[i+1]
		}
		mustExec(t, x.e.super, `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, from_step_id, from_exit, steps) VALUES ($1, $2, $3, $4, $5, ARRAY[$3::uuid])`,
			x.f.id, r.run, x.ids[to], x.ids[from], workerguard.ExitID(workerguard.ExitNext))
	}
	return r
}

func (x aiRuns) first(t *testing.T, failed string, passed ...string) stepRun {
	t.Helper()
	return x.failed(t, x.firstRun(t).defined(t), failed, passed...)
}

func (x aiRuns) agent(t *testing.T, r stepRun, step, status string, applied int) {
	t.Helper()
	if _, err := agentruntest.Insert(t.Context(), x.e.super, agentruntest.Run{Tenant: x.f.id, Parent: r.run, Step: x.ids[step], Status: status, Applied: applied}); err != nil {
		t.Fatal(err)
	}
}

// copied is the run's ai_applied by step key, nil for NULL.
func (x aiRuns) copied(t *testing.T, r stepRun) map[string]int {
	t.Helper()
	var ids map[uuid.UUID]int
	if err := x.e.super.QueryRow(t.Context(), "SELECT ai_applied FROM workflow_ref WHERE outbox_id = $1", r.run).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if ids == nil {
		return nil
	}
	out := map[string]int{}
	for k, id := range x.ids {
		if n, ok := ids[id]; ok {
			out[k] = n
			delete(ids, id)
		}
	}
	if len(ids) != 0 {
		t.Errorf("ai_applied has %v, no steps of the version", ids)
	}
	return out
}

// refused wants both the claim and the run page's question to refuse, and
// nothing written.
func (x aiRuns) refused(t *testing.T, name string, r stepRun, want error, reason cascade.Refusal) {
	t.Helper()
	before := r.retryRows(t)
	if _, c, err := book(x.e, x.f.id, r.run); !errors.Is(err, want) || c.Claimed() {
		t.Errorf("%s: claimed %t, %v; want %v", name, c.Claimed(), err, want)
	}
	if got := r.retryRows(t); got != before {
		t.Errorf("%s wrote: %v to %v", name, before, got)
	}
	if got := x.refusal(t, r); got != reason {
		t.Errorf("%s: refusal %q, want %q", name, got, reason)
	}
}

func (x aiRuns) refusal(t *testing.T, r stepRun) (got cascade.Refusal) {
	t.Helper()
	if err := tenancy.InTenantTx(context.Background(), x.e.app, x.f.id, func(tx pgx.Tx) (err error) {
		got, err = cascade.RetryRefusal(context.Background(), tx, r.run)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

// ADR-012-A3 P16: what a retry copies of what the AI did.
func TestRetryOfARunWithAISteps(t *testing.T) {
	x := newAIRuns(t)
	wantCopy := func(name string, r stepRun, want map[string]int) stepRun {
		t.Helper()
		if got := x.refusal(t, r); got != "" {
			t.Errorf("%s: refusal %q", name, got)
		}
		next := r.booked(t)
		if got := x.copied(t, next); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ai_applied %v, want %v", name, got, want)
		}
		return next
	}

	wantCopy("no AI step", x.first(t, "apply", "pause"), nil)
	// No agent was created, so it may start there.
	for _, step := range []string{"classify", "decide", "draft", "agent"} {
		wantCopy("starts at "+step, x.first(t, step, "pause"), nil)
	}
	r := x.first(t, "apply", "classify", "decide", "draft", "agent")
	x.agent(t, r, "classify", "succeeded", 0)
	x.agent(t, r, "decide", "succeeded", 2)
	x.agent(t, r, "draft", "failed", 1)
	x.agent(t, r, "agent", "succeeded", 5)
	wantCopy("each type", r, map[string]int{"classify": 0, "decide": 2, "draft": 1, "agent": 5})

	// A chain, with each run purged once it was retried. The second run never
	// passed classify, and the third has an answer of its own for it.
	first := x.first(t, "pause", "classify")
	x.agent(t, first, "classify", "succeeded", 3)
	second := x.failed(t, wantCopy("the first of a chain", first, map[string]int{"classify": 3}), "apply", "decide")
	x.agent(t, second, "decide", "failed", 1)
	mustExec(t, x.e.super, "DELETE FROM workflow_ref WHERE outbox_id = $1", first.run)
	third := x.failed(t, wantCopy("the second", second, map[string]int{"classify": 3, "decide": 1}), "apply", "classify")
	mustExec(t, x.e.super, "DELETE FROM workflow_ref WHERE outbox_id = $1", second.run)
	x.agent(t, third, "classify", "succeeded", 7)
	fourth := x.failed(t, wantCopy("its own answer wins", third, map[string]int{"classify": 7, "decide": 1}), "apply", "decide")
	wantCopy("passed again, and only the copy knows", fourth, map[string]int{"classify": 7, "decide": 1})
}

func TestRetryRefusalsOfARunWithAISteps(t *testing.T) {
	x := newAIRuns(t)
	for _, status := range []string{"starting", "running", "waiting", "succeeded", "failed", "cancelled"} {
		r := x.first(t, "agent", "pause")
		x.agent(t, r, "agent", status, 0)
		x.refused(t, "starts at an agent that is "+status, r, cascade.ErrNotRetryable, cascade.RefusedAIStep)
	}
	// The retry starts at the step the failed walk had saved, not at the failed one.
	saved := x.first(t, "pause")
	mustExec(t, x.e.super, "UPDATE workflow_ref SET walk_step_id = failed_step_id, step_id = $2 WHERE outbox_id = $1", saved.run, x.ids["draft"])
	x.agent(t, saved, "draft", "starting", 0)
	x.refused(t, "the saved step", saved, cascade.ErrNotRetryable, cascade.RefusedAIStep)

	for _, step := range []string{"classify", "decide", "draft", "agent"} {
		x.refused(t, "passed "+step+" without an answer", x.first(t, "apply", step), cascade.ErrAppliedUnknown, cascade.RefusedAppliedUnknown)
	}
	half := x.first(t, "apply", "classify", "decide")
	x.agent(t, half, "classify", "succeeded", 1)
	x.refused(t, "one of two has an answer", half, cascade.ErrAppliedUnknown, cascade.RefusedAppliedUnknown)
	open := x.first(t, "apply", "pause")
	x.agent(t, open, "agent", "running", 0)
	x.refused(t, "an agent without a count that it didn't pass", open, cascade.ErrAppliedUnknown, cascade.RefusedAppliedUnknown)

	// The order: loop_limit, ai_step, applied_unknown, already_retried.
	both := x.first(t, "agent", "classify")
	x.agent(t, both, "agent", "failed", 0)
	x.refused(t, "ai_step before applied_unknown", both, cascade.ErrNotRetryable, cascade.RefusedAIStep)
	retriedBy := func(r stepRun) {
		startRowsOf(t, x.retryFixture, r.record, &retryRow{of: r.run, keyRun: r.run, step: x.ids["apply"]})
	}
	retriedBy(both)
	x.refused(t, "ai_step before already_retried", both, cascade.ErrNotRetryable, cascade.RefusedAIStep)
	retriedBy(half)
	x.refused(t, "applied_unknown before already_retried", half, cascade.ErrAppliedUnknown, cascade.RefusedAppliedUnknown)
	mustExec(t, x.e.super, "UPDATE workflow_ref SET failure_code = 'loop_limit' WHERE outbox_id = $1", both.run)
	x.refused(t, "loop_limit before ai_step", both, cascade.ErrNotRetryable, cascade.RefusedLoopLimit)
}
