//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

func (e *runEnv) retry(t *testing.T, token string, id uuid.UUID, key string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, runPath+id.String()+":retry", token, key, "")
}

// retried retries the run as admin-a and returns the new run.
func (e *runEnv) retried(t *testing.T, id uuid.UUID) runPage {
	t.Helper()
	rec := e.retry(t, "admin-a", id, uuid.NewString())
	if rec.Code != http.StatusOK {
		t.Fatalf("retry = %d: %s", rec.Code, rec.Body)
	}
	var p runPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// failedRun is a run of openSteps that failed while it saved step b.
func (e *runEnv) failedRun(t *testing.T) uuid.UUID {
	t.Helper()
	return e.run(t, runRow{version: e.open, step: "b", walk: "b", outcome: "failed", failed: "b", code: "validation",
		log: []logged{{steps: []string{"a"}}, {"a", workerguard.ExitNext, []string{"b"}}}})
}

// written is how many rows a retry adds to, table by table.
func (e *runEnv) written(t *testing.T) string {
	t.Helper()
	var out string
	if err := e.super.QueryRow(t.Context(), `SELECT format('outbox %s, runs %s, causes %s, claims %s, audit %s, closed %s',
		(SELECT count(*) FROM outbox), (SELECT count(*) FROM workflow_ref), (SELECT count(*) FROM workflow_cause),
		(SELECT count(*) FROM cascade_start), (SELECT count(*) FROM audit_log),
		(SELECT md5(string_agg(r::text, '' ORDER BY outbox_id)) FROM workflow_ref r WHERE closed_at IS NOT NULL))`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *runEnv) switchOff(t *testing.T, version uuid.UUID, off bool) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), `WITH d AS (
    UPDATE workflow_definitions SET enabled = NOT $2::boolean, switched_off_at = CASE WHEN $2 THEN now() END
    WHERE id = (SELECT definition_id FROM workflow_definition_versions WHERE id = $1) RETURNING tenant_id, id
)
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
SELECT tenant_id, gen_random_uuid(), 'config', CASE WHEN $2 THEN 'disable' ELSE 'enable' END, 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM d`, version, off); err != nil {
		t.Fatal(err)
	}
}

// covers: retryWorkflowRun 200 409
func TestRetryWorkflowRun(t *testing.T) {
	e := newRunEnv(t)
	id, other := e.failedRun(t), e.failedRun(t)
	origin := uuid.New()
	if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth)
		VALUES ($1, $2, $2, $3, 4)`, e.a.id, id, origin); err != nil {
		t.Fatal(err)
	}

	first := e.retry(t, "admin-a", id, "retry-1")
	if first.Code != http.StatusOK {
		t.Fatalf("retry = %d: %s", first.Code, first.Body)
	}
	var p runPage
	if err := json.Unmarshal(first.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	started := e.at
	if p.ID == id || p.State != "unknown" || p.StartedBy != "retry" || !p.CanStop || p.steps() != "" || p.Missing || p.retry() != "null" ||
		p.RetryOf == nil || p.RetryOf.ID != id || p.RetryOf.StartedAt == nil || !p.RetryOf.StartedAt.Equal(started) || p.RetriedBy != nil {
		t.Errorf("the new run: %s", first.Body)
	}
	if got := e.do(t, http.MethodGet, runPath+p.ID.String(), "admin-a", "", "").Body.String(); got != first.Body.String() {
		t.Errorf("the retry answers %s, the new run is %s", first.Body, got)
	}
	if old := e.get(t, "admin-a", id); old.retry() != "no already_retried" || old.RetriedBy == nil || old.RetriedBy.ID != p.ID ||
		old.RetriedBy.StartedAt == nil || !old.RetriedBy.StartedAt.Equal(*p.StartedAt) || old.RetryOf != nil || old.State != "failed" {
		t.Errorf("the failed run after its retry: %+v", old)
	}

	// One start, at the failed step of the same version, with a new origin.
	var payload, row string
	if err := e.super.QueryRow(t.Context(), `SELECT payload::text, concat_ws(' ', o.causation_depth, r.start_step_id, r.write_key_run_id, r.definition_version_id, r.position_tracked, c.causation_depth)
		FROM outbox o JOIN workflow_ref r ON r.outbox_id = o.id JOIN workflow_cause c ON c.outbox_id = o.id AND c.ref_outbox_id = o.id AND c.causation_origin_id = o.causation_id
		WHERE r.retry_of = $1 AND o.causation_id <> $2`, id, origin).Scan(&payload, &row); err != nil {
		t.Fatal(err)
	}
	step := e.ids[e.open]["b"].String()
	if want := fmt.Sprintf("0 %s %s %s t 0", step, id, e.open); row != want || !strings.Contains(payload, step) {
		t.Errorf("rows of the start: %s, payload %s; want %s", row, payload, want)
	}

	// One entry: the person, both runs, the record and the old origin, and no
	// workflow or step.
	var actor uuid.UUID
	var entry, diff string
	if err := e.super.QueryRow(t.Context(), `SELECT actor_principal_id, to_jsonb(a)::text, diff::text FROM audit_log a
		WHERE subject_type = 'workflow_run' AND action = 'retry' AND subject_id = $1`, id).Scan(&actor, &entry, &diff); err != nil {
		t.Fatal(err)
	}
	if actor != e.a.admin.PrincipalID {
		t.Errorf("entry of %s: %s", actor, entry)
	}
	for _, want := range []string{p.ID.String(), e.record, origin.String()} {
		if !strings.Contains(diff, want) {
			t.Errorf("the diff has no %s: %s", want, diff)
		}
	}
	for _, no := range []string{"plain", e.open.String(), step} {
		if strings.Contains(entry, no) {
			t.Errorf("the entry names the workflow or the step (%s): %s", no, entry)
		}
	}

	// The same key again: the same answer, and nothing more is written.
	before := e.rowCounts(t)
	again := e.retry(t, "admin-a", id, "retry-1")
	if again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("the same key again = %d: %s", again.Code, again.Body)
	}
	if after := e.rowCounts(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the repeat wrote:\n%v\n%v", before, after)
	}
	// The same key for another run, and a new key.
	unchanged := e.written(t)
	wantProblem(t, e.retry(t, "admin-a", other, "retry-1"), http.StatusConflict, problem.IdempotencyKeyReuse)
	wantProblem(t, e.retry(t, "admin-a", id, "retry-2"), http.StatusConflict, problem.AlreadyRetried)
	if got := e.written(t); got != unchanged {
		t.Errorf("a refused retry wrote:\n%s\n%s", unchanged, got)
	}

	// Without its workflow_cause row the old origin is null.
	e.retried(t, other)
	if err := e.super.QueryRow(t.Context(), `SELECT diff::text FROM audit_log WHERE action = 'retry' AND subject_id = $1`, other).Scan(&diff); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`"old_origin_id": ?null`).MatchString(diff) {
		t.Errorf("the diff without a cause: %s", diff)
	}
}

// After every refusal nothing has changed.
// covers: retryWorkflowRun 400 401 403 404 409
func TestRetryWorkflowRunRefusals(t *testing.T) {
	e := newRunEnv(t)
	id := e.failedRun(t)
	refused := func(name string, call func() *httptest.ResponseRecorder, status int, code problem.Code) *httptest.ResponseRecorder {
		t.Helper()
		before := e.written(t)
		rec := call()
		wantProblem(t, rec, status, code)
		if got := e.written(t); got != before {
			t.Errorf("%s wrote:\n%s\n%s", name, before, got)
		}
		return rec
	}
	as := func(token string, run uuid.UUID) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return e.retry(t, token, run, uuid.NewString()) }
	}
	refused("no key", func() *httptest.ResponseRecorder { return e.retry(t, "admin-a", id, "") }, http.StatusBadRequest, problem.ValidationFailed)
	refused("no token", as("", id), http.StatusUnauthorized, problem.InvalidToken)
	refused("an outside user", as("outside-a", id), http.StatusForbidden, problem.ExternalNotAllowed)
	// 403 comes before the run is looked up: an unknown run gives the same.
	for _, token := range append(e.adStrangers(), "auditor-a") {
		for _, run := range []uuid.UUID{id, uuid.New()} {
			refused(token, as(token, run), http.StatusForbidden, problem.Forbidden)
		}
	}

	retried := e.failedRun(t)
	e.run(t, runRow{version: e.open, of: retried})
	failed := func(r runRow) runRow { r.version, r.outcome = e.open, "failed"; return r }
	noDefinition := e.failedRun(t)
	if _, err := e.super.Exec(t.Context(), "UPDATE workflow_ref SET definition_id = NULL WHERE outbox_id = $1", noDefinition); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		run  uuid.UUID
		code problem.Code
	}{
		"open":                {e.run(t, runRow{version: e.open, step: "a"}), problem.NotRetryable},
		"stopped":             {e.run(t, runRow{version: e.open, step: "a", outcome: "stopped"}), problem.NotRetryable},
		"finished":            {e.run(t, runRow{version: e.open, step: "z", outcome: "completed"}), problem.NotRetryable},
		"ended, nobody knows": {e.run(t, runRow{version: e.open, step: "a", outcome: "none"}), problem.NotRetryable},
		"no failed step":      {e.run(t, failed(runRow{step: "a"})), problem.NotRetryable},
		"no definition":       {noDefinition, problem.NotRetryable},
		"a loop stop":         {e.run(t, failed(runRow{step: "b", failed: "b", code: "loop_limit"})), problem.NotRetryable},
		"retried":             {retried, problem.AlreadyRetried},
	} {
		refused(name, as("admin-a", tc.run), http.StatusConflict, tc.code)
	}
	// The order: not_retryable, already_retried, workflow_off.
	loop := e.run(t, failed(runRow{step: "b", failed: "b", code: "loop_limit"}))
	e.run(t, runRow{version: e.open, of: loop})
	e.switchOff(t, e.open, true)
	refused("a loop stop, retried, off", as("admin-a", loop), http.StatusConflict, problem.NotRetryable)
	refused("retried, off", as("admin-a", retried), http.StatusConflict, problem.AlreadyRetried)
	refused("off", as("admin-a", id), http.StatusConflict, problem.WorkflowOff)
	e.switchOff(t, e.open, false)

	answers := map[string]*httptest.ResponseRecorder{}
	missing := func(name string, call func() *httptest.ResponseRecorder) {
		t.Helper()
		answers[name] = refused(name, call, http.StatusNotFound, problem.NotFound)
	}
	missing("unknown", as("admin-a", uuid.New()))
	missing("not an id", func() *httptest.ResponseRecorder {
		return e.do(t, http.MethodPost, runPath+"nope:retry", "admin-a", uuid.NewString(), "")
	})
	missing("another tenant's", as("admin-b", id))
	missing("hidden", as("admin-a", e.run(t, failed(runRow{step: "b", failed: "b", unrecorded: true}))))
	e.policyFor(t, []uuid.UUID{e.a.user.PrincipalID})
	missing("unreadable record", as("admin-a", id))
	same404(t, answers)
	// GET's 404 but for Content-Length, which only an answer to a key has.
	for _, rec := range answers {
		rec.Header().Del("Content-Length")
	}
	answers["GET"] = e.do(t, http.MethodGet, runPath+uuid.NewString(), "admin-a", "", "")
	same404(t, answers)

	// Control: the run could be retried all along.
	e.policy(t)
	e.retried(t, id)
}

// covers: getWorkflowRun 200
func TestRetryOnTheRunPage(t *testing.T) {
	e := newRunEnv(t)
	loop := runRow{version: e.open, step: "b", outcome: "failed", failed: "b", code: "loop_limit"}
	unknown := runRow{version: e.open, step: "b", outcome: "failed", code: "loop_limit"}
	for name, tc := range map[string]struct {
		id             uuid.UUID
		admin, auditor string
	}{
		"open":     {e.run(t, runRow{version: e.open, step: "a"}), "null", "null"},
		"stopped":  {e.run(t, runRow{version: e.open, step: "a", outcome: "stopped"}), "null", "null"},
		"finished": {e.run(t, runRow{version: e.open, step: "z", outcome: "completed"}), "null", "null"},
		// Only the auditor's role is in the way.
		"failed":                      {e.failedRun(t), "yes", "no"},
		"a loop stop":                 {e.run(t, loop), "no loop_limit", "no loop_limit"},
		"a loop stop, no failed step": {e.run(t, unknown), "no loop_limit", "no loop_limit"},
		"closed by the hourly check":  {e.run(t, runRow{version: e.open, step: "b", outcome: "failed"}), "no other", "no other"},
		"retried, and its step is not": {func() uuid.UUID {
			r := e.run(t, runRow{version: e.open, step: "b", outcome: "failed"})
			e.run(t, runRow{version: e.open, of: r})
			return r
		}(), "no other", "no other"},
		"retried": {func() uuid.UUID { r := e.failedRun(t); e.run(t, runRow{version: e.open, of: r}); return r }(), "no already_retried", "no already_retried"},
	} {
		if a, b := e.get(t, "admin-a", tc.id).retry(), e.get(t, "auditor-a", tc.id).retry(); a != tc.admin || b != tc.auditor {
			t.Errorf("%s: %q for an admin and %q for an auditor, want %q and %q", name, a, b, tc.admin, tc.auditor)
		}
	}
	retried, plain := e.failedRun(t), e.failedRun(t)
	e.run(t, runRow{version: e.open, of: retried})
	e.switchOff(t, e.open, true)
	for id, want := range map[uuid.UUID]string{retried: "no already_retried", plain: "no workflow_off", e.run(t, loop): "no loop_limit"} {
		if got := e.get(t, "admin-a", id).retry(); got != want {
			t.Errorf("switched off: %q, want %q", got, want)
		}
	}
}

// covers: getWorkflowRun 200
// covers: listRecordRuns 200
func TestRetryLinks(t *testing.T) {
	e := newRunEnv(t)
	first := e.run(t, runRow{version: e.open, step: "b", outcome: "failed", failed: "b", code: "other"})
	second := e.run(t, runRow{version: e.open, step: "b", outcome: "failed", failed: "b", code: "other", of: first, start: "b", minute: 40,
		starters: []starter{{e.open, "b"}}})
	p := e.get(t, "admin-a", second)
	if p.StartedBy != "retry" || p.RetryOf == nil || p.RetryOf.ID != first || p.RetryOf.StartedAt == nil || !p.RetryOf.StartedAt.Equal(e.at) || p.RetriedBy != nil {
		t.Errorf("the retry: %+v", p)
	}
	if p := e.get(t, "admin-a", first); p.RetryOf != nil || p.RetriedBy == nil || p.RetriedBy.ID != second || !p.RetriedBy.StartedAt.Equal(e.at.Add(40*time.Minute)) || p.StartedBy != "record.created" {
		t.Errorf("the failed run: %+v", p)
	}
	for token, times := range map[string]bool{"admin-a": true, "auditor-a": true, "user-a": false} {
		items, _ := e.list(t, token, "")
		if len(items) != 2 || items[0].ID != second || items[0].RetryOf == nil || *items[0].RetryOf != first || items[1].RetryOf != nil {
			t.Fatalf("%s: %+v", token, items)
		}
		for i, at := range []time.Time{e.at.Add(40 * time.Minute), e.at} {
			if got := items[i].StartedAt; (got != nil) != times || times && !got.Equal(at) {
				t.Errorf("%s: started_at %v, want one: %v", token, got, times)
			}
		}
	}
	// The failed run is purged first.
	if _, err := e.super.Exec(t.Context(), "DELETE FROM workflow_ref WHERE outbox_id = $1", first); err != nil {
		t.Fatal(err)
	}
	if p := e.get(t, "admin-a", second); p.RetryOf == nil || p.RetryOf.ID != first || p.RetryOf.StartedAt != nil || p.StartedBy != "retry" || p.retry() != "yes" {
		t.Errorf("the retry of a purged run: %+v", p)
	}
}

// waitForRecordLock returns when n transactions wait for a record's lock.
func (e *runEnv) waitForRecordLock(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for e.countOf(t, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND query LIKE '%FROM records WHERE%FOR UPDATE%'") != n {
		if time.Now().After(deadline) {
			t.Fatalf("there were never %d transactions waiting for the record", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Two administrators at once, with different keys: one new run.
// covers: retryWorkflowRun 200 409
func TestTwoRetriesAtOnce(t *testing.T) {
	e := newRunEnv(t)
	id := e.failedRun(t)
	codes := make(chan *httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	defer wg.Wait()
	if err := tenancy.InTenantTx(t.Context(), e.workerPool(t), e.a.id, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SELECT 1 FROM records WHERE id = $1 FOR UPDATE", e.record); err != nil {
			return err
		}
		for i := range 2 {
			wg.Go(func() { codes <- e.retry(t, "admin-a", id, fmt.Sprintf("at-once-%d", i)) })
		}
		e.waitForRecordLock(t, 2)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a, b := <-codes, <-codes
	if a.Code != http.StatusOK {
		a, b = b, a
	}
	if a.Code != http.StatusOK {
		t.Fatalf("neither retry started a run: %s, %s", a.Body, b.Body)
	}
	wantProblem(t, b, http.StatusConflict, problem.AlreadyRetried)
	if n := e.countOf(t, "SELECT count(*) FROM workflow_ref WHERE retry_of = $1", id); n != 1 {
		t.Errorf("%d new runs, want 1", n)
	}
	if n := e.countOf(t, "SELECT count(*) FROM audit_log WHERE action = 'retry' AND subject_id = $1", id); n != 1 {
		t.Errorf("%d entries, want 1", n)
	}
}

// ADR-024-E4 E4-8: for a reader who may not know why the run failed, a refusal
// gives no reason, on the page and in the 409.
// covers: getWorkflowRun 200
// covers: retryWorkflowRun 409
func TestARefusedRetryHidesItsReason(t *testing.T) {
	e := newRunEnv(t)
	// a is visible; the walk that began there can fail at b, which reads note.
	walks := e.publish(t, "admin-a", "walks", `{"key": "a", "type": "condition", "field": "/plan", "op": "eq", "value": "x", "then": "b", "else": "z"},
		{"key": "b", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "y", "else": "z"},
		{"key": "y", "type": "end"}, {"key": "z", "type": "end"}`)
	loops := map[string]uuid.UUID{
		"the failed step is hidden":  e.run(t, runRow{version: e.hidden, step: "save", outcome: "failed", failed: "save", code: "loop_limit"}),
		"the failed step is visible": e.run(t, runRow{version: walks, outcome: "failed", failed: "a", code: "loop_limit"}),
		"no failed step":             e.run(t, runRow{version: walks, outcome: "failed"}),
	}
	stopped := e.run(t, runRow{version: e.hidden, step: "wait", outcome: "stopped"})
	for name, id := range loops {
		if p := e.get(t, "admin-a", id); p.Failure == nil || p.Retry == nil || p.Retry.Reason == nil {
			t.Errorf("control, nothing hidden: %s: %+v", name, p)
		}
	}
	e.policy(t, "note")
	request := regexp.MustCompile(`urn:nava:request:[0-9a-zA-Z-]+`)
	conflict := func(id uuid.UUID) string {
		rec := e.retry(t, "admin-a", id, uuid.NewString())
		wantProblem(t, rec, http.StatusConflict, problem.NotRetryable)
		return request.ReplaceAllString(rec.Body.String(), "")
	}
	want := conflict(stopped)
	for name, id := range loops {
		for _, token := range []string{"admin-a", "auditor-a"} {
			if p := e.get(t, token, id); p.Failure != nil || p.retry() != "no" {
				t.Errorf("%s: %s gets failure %+v, retry %q; want null and no reason", name, token, p.Failure, p.retry())
			}
		}
		if got := conflict(id); got != want {
			t.Errorf("%s: %s\nof a stopped run: %s", name, got, want)
		}
	}
	// What doesn't depend on the step is still said, and the run can be retried.
	off, retried := runRow{version: e.hidden, outcome: "failed", failed: "a", code: "other"}, uuid.Nil
	plain := e.run(t, off)
	if got := e.get(t, "admin-a", plain).retry(); got != "yes" {
		t.Errorf("a run that failed at a hidden step: retry %q, want yes", got)
	}
	retried = e.run(t, off)
	e.retried(t, retried)
	e.switchOff(t, e.hidden, true)
	if a, b := e.get(t, "admin-a", retried).retry(), e.get(t, "admin-a", plain).retry(); a != "no already_retried" || b != "no workflow_off" {
		t.Errorf("retried %q, switched off %q", a, b)
	}
}

// ADR-024-E4 E4-7 (CI-8): what a reader with a hidden choice gets of a retried
// run says nothing about where it started.
// covers: getWorkflowRun 200
// covers: listRecordRuns 200
func TestARetriedRunShowsNothingToAReaderWithAHiddenChoice(t *testing.T) {
	e := newRunEnv(t)
	version := e.publish(t, "admin-a", "gated", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "gate"},
		{"key": "gate", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "save", "else": "no"},
		{"key": "save", "type": "update_record", "set": {"plan": "p"}, "next": "yes"},
		{"key": "yes", "type": "end", "result": "approved"}, {"key": "no", "type": "end", "result": "refused"}`)
	first := map[string][]string{"a": {"a"}, "gate": {"gate", "save"}, "save": {"save"}}
	runs := map[string]map[string]uuid.UUID{}
	for _, state := range []string{"open", "stopped", "failed", "completed"} {
		runs[state] = map[string]uuid.UUID{}
		for start, steps := range first {
			for _, again := range []bool{false, true} {
				r := runRow{version: version, start: start, of: uuid.New(), step: steps[len(steps)-1], walk: start, log: []logged{{steps: steps}}}
				name := start
				if again { // a retry of a retry
					r.keyRun, name = uuid.New(), start+", again"
				}
				if state != "open" {
					r.outcome = state
				}
				switch state {
				case "failed":
					r.failed, r.code = r.step, "timeout"
				case "completed":
					r.step = "yes"
					r.log = append(r.log, logged{steps[len(steps)-1], workerguard.ExitNext, []string{"yes"}})
				}
				runs[state][name] = e.run(t, r)
			}
		}
	}
	ids := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)
	page := func(token string, id uuid.UUID) string {
		rec := e.do(t, http.MethodGet, runPath+id.String(), token, "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get = %d: %s", rec.Code, rec.Body)
		}
		return ids.ReplaceAllString(rec.Body.String(), "")
	}
	// note is hidden from everyone but the auditor.
	only := authz.Subject{Users: []uuid.UUID{e.tokens["auditor-a"].PrincipalID}}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "case", []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, only.Users[0])},
			[]authz.Mask{{Field: "note", Read: only, Write: only}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for state, byStart := range runs {
		var want string
		seen := map[string]bool{}
		for name, id := range byStart {
			got := page("admin-a", id)
			if want == "" {
				want = got
			}
			if got != want {
				t.Errorf("%s, started at %s:\n%s\nanother start:\n%s", state, name, got, want)
			}
			p := e.get(t, "admin-a", id)
			if len(p.Steps) != 0 || p.Failure != nil || p.Result != nil || !p.Hidden || p.Missing || p.EndedAt != nil {
				t.Errorf("%s, started at %s: %+v", state, name, p)
			}
			seen[page("auditor-a", id)] = true
			full := e.get(t, "auditor-a", id)
			if len(full.Steps) == 0 || full.Hidden || (full.Result != nil) != (state == "completed") || (full.Failure != nil) != (state == "failed") {
				t.Errorf("%s, started at %s, nothing hidden: %+v", state, name, full)
			}
		}
		if len(seen) < 2 {
			t.Errorf("%s: control: with nothing hidden the pages must differ", state)
		}
	}
	for token, results := range map[string]int{"admin-a": 0, "user-a": 0, "auditor-a": len(runs["completed"])} {
		items, _ := e.list(t, token, "?limit=100")
		n := 0
		for _, it := range items {
			if it.Result != nil {
				n++
			}
		}
		if len(items) != 4*len(runs["open"]) || n != results {
			t.Errorf("%s: %d runs with %d results, want %d results", token, len(items), n, results)
		}
	}
}

// A retry that failed before it saved a step failed in the walk from the step it
// started at, not from the workflow's first step.
// covers: getWorkflowRun 200
func TestAFailedRetryNamesTheStepItStartedAt(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, outcome: "failed", of: uuid.New(), start: "b"})
	if p := e.get(t, "admin-a", id); p.Failure == nil || p.Failure.Step != "b" || p.Failure.Exact || p.steps() != "b failed -" {
		t.Errorf("failure %+v, steps %s; want b", p.Failure, p.steps())
	}
}
