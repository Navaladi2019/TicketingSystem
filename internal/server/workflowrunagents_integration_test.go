//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard/agentruntest"
)

// agent inserts a run of an AI agent under run, at the step of version, or at an
// unknown step.
func (e *runEnv) agent(t *testing.T, run, version uuid.UUID, step string, r agentruntest.Run) uuid.UUID {
	t.Helper()
	r.Tenant, r.Parent, r.Step = e.a.id, run, e.ids[version][step]
	if r.Step == uuid.Nil {
		r.Step = uuid.New()
	}
	id, err := agentruntest.Insert(t.Context(), e.super, r)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *runEnv) wantAgent(t *testing.T, name string, id uuid.UUID, want string) {
	t.Helper()
	got, err := agentruntest.State(t.Context(), e.super, id)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("%s: %s, want %s", name, got, want)
	}
}

// ADR-024-E1 E1-3: a stop ends the run's agents with it.
// covers: stopWorkflowRun 200 409
func TestAStopEndsTheRunsAgents(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a"})
	other := e.run(t, runRow{version: e.open, step: "a"})
	waiting := e.agent(t, id, e.open, "a", agentruntest.Run{Actions: []string{"applied"}})
	starting := e.agent(t, id, e.open, "b", agentruntest.Run{Status: "starting"})
	outside := e.agent(t, id, e.open, "z", agentruntest.Run{Status: "running", NoRef: true})
	ended := e.agent(t, id, e.open, "none", agentruntest.Run{Status: "succeeded", Applied: 2})
	others := e.agent(t, other, e.open, "a", agentruntest.Run{})

	first := e.stop(t, "admin-a", id, "stop-agents")
	if first.Code != http.StatusOK {
		t.Fatalf("stop = %d: %s", first.Code, first.Body)
	}
	check := func(when string) {
		t.Helper()
		e.wantAgent(t, when+", waiting", waiting, "closed stopped | cancelled")
		e.wantAgent(t, when+", starting", starting, "closed stopped | cancelled")
		e.wantAgent(t, when+", an outside agent", outside, "none | cancelled")
		e.wantAgent(t, when+", ended before", ended, "closed completed | succeeded next 2")
		e.wantAgent(t, when+", another run's", others, "open | waiting")
		if n := e.countOf(t, "SELECT count(*) FROM audit_log WHERE action = 'stop'"); n != 1 {
			t.Errorf("%s: %d entries, want one, for the parent", when, n)
		}
	}
	check("stopped")
	if n := e.countOf(t, `SELECT count(DISTINCT at) FROM (SELECT closed_at AS at FROM workflow_ref WHERE outbox_id = ANY($1::uuid[])
		UNION ALL SELECT closed_at FROM agent_run WHERE id = ANY($1::uuid[])) x`, []string{id.String(), waiting.String(), starting.String()}); n != 1 {
		t.Errorf("%d times of closing, want one", n)
	}

	before := e.written(t)
	if again := e.stop(t, "admin-a", id, "stop-agents"); again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("the same key again = %d: %s", again.Code, again.Body)
	}
	if after := e.written(t); after != before {
		t.Errorf("the repeat wrote:\n%s\n%s", before, after)
	}
	check("the same key again")

	// A closed run: 409, and an agent that is somehow still open stays so.
	left := e.agent(t, id, e.open, "left", agentruntest.Run{})
	wantProblem(t, e.stop(t, "admin-a", id, "stop-agents-2"), http.StatusConflict, problem.RunClosed)
	e.wantAgent(t, "a refused stop", left, "open | waiting")
	check("a refused stop")
}

// covers: stopWorkflowRun 403 404
func TestARefusedStopLeavesTheAgents(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a"})
	agent := e.agent(t, id, e.open, "a", agentruntest.Run{})
	before := e.written(t)
	for _, token := range append(e.adStrangers(), "auditor-a") {
		wantProblem(t, e.stop(t, token, id, uuid.NewString()), http.StatusForbidden, problem.Forbidden)
	}
	wantProblem(t, e.stop(t, "admin-b", id, uuid.NewString()), http.StatusNotFound, problem.NotFound)
	e.wantAgent(t, "after every refusal", agent, "open | waiting")
	if after := e.written(t); after != before {
		t.Errorf("a refused stop wrote:\n%s\n%s", before, after)
	}
}

// ADR-024-E1 test 6: an agent is created under its parent's row FOR SHARE. The
// stop waits for that and ends the agent too; after a stop none is created.
// covers: stopWorkflowRun 200
func TestAStopWhileAnAgentIsCreated(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a"})
	creator, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = creator.Close(t.Context()) }()
	agent := uuid.New()
	done := make(chan *httptest.ResponseRecorder, 1)
	if err := pgx.BeginFunc(t.Context(), creator, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		if !holdOpen(t, tx, id) {
			t.Fatal("the run isn't open")
		}
		go func() { done <- e.stop(t, "admin-a", id, "create") }()
		e.waitForClosers(t, 1)
		if _, err := tx.Exec(t.Context(), agentruntest.RunSQL, e.a.id, agent, agentruntest.WorkflowID(e.a.id, id), uuid.New()); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), agentruntest.RefSQL, e.a.id, agent)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if rec := <-done; rec.Code != http.StatusOK {
		t.Fatalf("stop = %d: %s", rec.Code, rec.Body)
	}
	e.wantAgent(t, "created while the stop waited", agent, "closed stopped | cancelled")
	if err := tenancy.InTenantTx(t.Context(), e.workerPool(t), e.a.id, func(tx pgx.Tx) error {
		if holdOpen(t, tx, id) {
			t.Error("an agent could still be created under the stopped run")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// ADR-012-A3 P16 and "Retry at an AI step". The steps are of types that the
// parser knows: a run of a version with AI steps can't be opened before TICK-1354.
// What depends on the type is in TestRetryOfARunWithAISteps.
// covers: retryWorkflowRun 200 403 404 409
// covers: getWorkflowRun 200
func TestRetryOfARunWithAgents(t *testing.T) {
	e := newRunEnv(t)
	id := e.failedRun(t)
	e.agent(t, id, e.open, "a", agentruntest.Run{Status: "succeeded", Applied: 2})
	before := e.written(t)
	for _, token := range append(e.adStrangers(), "auditor-a") {
		wantProblem(t, e.retry(t, token, id, uuid.NewString()), http.StatusForbidden, problem.Forbidden)
	}
	wantProblem(t, e.retry(t, "admin-b", id, uuid.NewString()), http.StatusNotFound, problem.NotFound)
	if after := e.written(t); after != before {
		t.Errorf("a refusal wrote:\n%s\n%s", before, after)
	}

	first := e.retry(t, "admin-a", id, "agents")
	if first.Code != http.StatusOK {
		t.Fatalf("retry = %d: %s", first.Code, first.Body)
	}
	before = e.written(t)
	if again := e.retry(t, "admin-a", id, "agents"); again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("the same key again = %d: %s", again.Code, again.Body)
	}
	if after := e.written(t); after != before {
		t.Errorf("the repeat wrote:\n%s\n%s", before, after)
	}
	var copied map[uuid.UUID]int
	if err := e.super.QueryRow(t.Context(), "SELECT ai_applied FROM workflow_ref WHERE retry_of = $1", id).Scan(&copied); err != nil {
		t.Fatal(err)
	}
	if want := map[uuid.UUID]int{e.ids[e.open]["a"]: 2}; fmt.Sprint(copied) != fmt.Sprint(want) {
		t.Errorf("ai_applied %v, want %v", copied, want)
	}

	atStart := func(status string) uuid.UUID {
		r := e.failedRun(t)
		e.agent(t, r, e.open, "b", agentruntest.Run{Status: status})
		return r
	}
	unknown := e.failedRun(t)
	e.agent(t, unknown, e.open, "a", agentruntest.Run{Status: "cancelled"})
	both := atStart("failed")
	e.run(t, runRow{version: e.open, of: both})
	for name, tc := range map[string]struct {
		id     uuid.UUID
		reason string
		code   problem.Code
	}{
		"starts at an agent that was created": {atStart("starting"), "no ai_step", problem.NotRetryable},
		"starts at an agent that failed":      {atStart("failed"), "no ai_step", problem.NotRetryable},
		"and was retried already":             {both, "no ai_step", problem.NotRetryable},
		"passed an agent without a count":     {unknown, "no applied_unknown", problem.AppliedUnknown},
	} {
		if a, b := e.get(t, "admin-a", tc.id).retry(), e.get(t, "auditor-a", tc.id).retry(); a != tc.reason || b != tc.reason {
			t.Errorf("%s: %q for an admin and %q for an auditor, want %q", name, a, b, tc.reason)
		}
		before := e.written(t)
		wantProblem(t, e.retry(t, "admin-a", tc.id, uuid.NewString()), http.StatusConflict, tc.code)
		if after := e.written(t); after != before {
			t.Errorf("%s wrote:\n%s\n%s", name, before, after)
		}
	}
}

// ADR-024-E4 E4-8: for a reader who may not know why the run failed, both new
// refusals look like every other not_retryable.
// covers: getWorkflowRun 200
// covers: retryWorkflowRun 409
func TestARefusedRetryHidesItsAgents(t *testing.T) {
	e := newRunEnv(t)
	row := runRow{version: e.hidden, step: "save", walk: "save", outcome: "failed", failed: "save", code: "validation",
		log: []logged{{steps: []string{"a", "save"}}}}
	refused := map[string]struct {
		id     uuid.UUID
		reason string
	}{
		"ai_step":         {e.run(t, row), "no ai_step"},
		"applied_unknown": {e.run(t, row), "no applied_unknown"},
	}
	e.agent(t, refused["ai_step"].id, e.hidden, "save", agentruntest.Run{Status: "failed"})
	e.agent(t, refused["applied_unknown"].id, e.hidden, "wait", agentruntest.Run{Status: "running"})
	stopped := e.run(t, runRow{version: e.hidden, step: "wait", outcome: "stopped"})
	for name, r := range refused {
		if p := e.get(t, "admin-a", r.id); p.Failure == nil || p.retry() != r.reason {
			t.Errorf("control, nothing hidden: %s: %+v, %s", name, p.Failure, p.retry())
		}
	}
	wantProblem(t, e.retry(t, "admin-a", refused["applied_unknown"].id, uuid.NewString()), http.StatusConflict, problem.AppliedUnknown)

	e.policy(t, "note")
	request := regexp.MustCompile(`urn:nava:request:[0-9a-zA-Z-]+`)
	conflict := func(id uuid.UUID) string {
		before := e.written(t)
		rec := e.retry(t, "admin-a", id, uuid.NewString())
		wantProblem(t, rec, http.StatusConflict, problem.NotRetryable)
		if after := e.written(t); after != before {
			t.Errorf("a refusal wrote:\n%s\n%s", before, after)
		}
		return request.ReplaceAllString(rec.Body.String(), "")
	}
	want := conflict(stopped)
	for name, r := range refused {
		for _, token := range []string{"admin-a", "auditor-a"} {
			if p := e.get(t, token, r.id); p.Failure != nil || p.retry() != "no" {
				t.Errorf("%s: %s gets failure %+v, retry %q; want null and no reason", name, token, p.Failure, p.retry())
			}
		}
		if got := conflict(r.id); got != want {
			t.Errorf("%s: %s\nof a stopped run: %s", name, got, want)
		}
	}
	var p struct{ Detail string }
	rec := e.retry(t, "admin-a", stopped, uuid.NewString())
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Detail != "This workflow run can't be retried. Nothing was started." {
		t.Errorf("detail %q, %v", p.Detail, err)
	}
}
