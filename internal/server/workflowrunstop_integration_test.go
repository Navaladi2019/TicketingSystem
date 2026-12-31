//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/verify"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func (e *runEnv) stop(t *testing.T, token string, id uuid.UUID, key string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, runPath+id.String()+":stop", token, key, "")
}

func (e *runEnv) closedRuns(t *testing.T, id uuid.UUID) int {
	t.Helper()
	return e.countOf(t, "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NOT NULL", id)
}

func (e *runEnv) stopEntries(t *testing.T, id uuid.UUID) int {
	t.Helper()
	return e.countOf(t, "SELECT count(*) FROM audit_log WHERE subject_type = 'workflow_run' AND action = 'stop' AND subject_id = $1", id)
}

func (e *runEnv) countOf(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// workerPool connects as nava_worker, the role a step writes with.
func (e *runEnv) workerPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	u, err := url.Parse(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.User, u.Path = url.UserPassword("nava_worker", etPassword("nava_worker")), "/"+e.pool.Config().ConnConfig.Database
	pool, err := pgxpool.New(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// holdOpen is the check a step makes before it writes (workerguard.LockOpenRun,
// which needs an activity's context): false for a closed run.
func holdOpen(t *testing.T, tx pgx.Tx, id uuid.UUID) bool {
	t.Helper()
	tag, err := tx.Exec(t.Context(), "SELECT 1 FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NULL FOR SHARE", id)
	if err != nil {
		t.Error(err)
	}
	return tag.RowsAffected() == 1
}

// covers: stopWorkflowRun 200 409
func TestStopWorkflowRun(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a", log: []logged{{steps: []string{"a"}}}})
	other := e.run(t, runRow{version: e.open, step: "a"})

	first := e.stop(t, "admin-a", id, "stop-1")
	if first.Code != http.StatusOK {
		t.Fatalf("stop = %d: %s", first.Code, first.Body)
	}
	p := e.get(t, "admin-a", id)
	if p.State != "stopped" || p.CanStop || p.EndedAt == nil || p.steps() != "a stopped -" || p.Steps[0].WaitingUntil != nil {
		t.Errorf("after the stop: %+v", p)
	}
	if got := e.do(t, http.MethodGet, runPath+id.String(), "admin-a", "", "").Body.String(); got != first.Body.String() {
		t.Errorf("the stop answers %s, the run is %s", first.Body, got)
	}
	if n := e.countOf(t, "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND outcome = 'stopped' AND closed_at BETWEEN now() - interval '1 minute' AND now()", id); n != 1 {
		t.Error("the row isn't closed as stopped now")
	}

	// One entry: the person, the run and the record, and no workflow or step.
	var actor uuid.UUID
	var entry string
	if err := e.super.QueryRow(t.Context(), `SELECT actor_principal_id, to_jsonb(a)::text FROM audit_log a WHERE subject_id = $1`, id).Scan(&actor, &entry); err != nil {
		t.Fatal(err)
	}
	if actor != e.a.admin.PrincipalID || !strings.Contains(entry, e.record) {
		t.Errorf("entry: %s", entry)
	}
	for _, no := range []string{"plain", e.open.String(), e.ids[e.open]["a"].String()} {
		if strings.Contains(entry, no) {
			t.Errorf("the entry names the workflow or the step (%s): %s", no, entry)
		}
	}

	// The same key again: the same answer, and nothing more is written.
	before := e.rowCounts(t)
	again := e.stop(t, "admin-a", id, "stop-1")
	if again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("the same key again = %d: %s", again.Code, again.Body)
	}
	if after := e.rowCounts(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("the repeat wrote:\n%v\n%v", before, after)
	}
	// The same key for another run.
	wantProblem(t, e.stop(t, "admin-a", other, "stop-1"), http.StatusConflict, problem.IdempotencyKeyReuse)
	if e.closedRuns(t, other) != 0 || e.stopEntries(t, other) != 0 {
		t.Error("a key reused for another run stopped it")
	}
	// A new key.
	wantProblem(t, e.stop(t, "admin-a", id, "stop-2"), http.StatusConflict, problem.RunClosed)
	if n := e.stopEntries(t, id); n != 1 {
		t.Errorf("%d entries, want 1", n)
	}
	// The run writes nothing any more.
	if err := tenancy.InTenantTx(t.Context(), e.workerPool(t), e.a.id, func(tx pgx.Tx) error {
		if holdOpen(t, tx, id) {
			t.Error("a step of the stopped run may still write")
		}
		if !holdOpen(t, tx, other) {
			t.Error("control: a step of an open run may not write")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The audit list and the export filter by workflow_run and give the stop's
// entry, to its own tenant only.
//
// covers: listAuditEntries 200
// covers: exportAuditEntries 200
func TestAuditFiltersByWorkflowRun(t *testing.T) {
	e := newRunEnv(t)
	x := &exportEnv{etEnv: e.etEnv, worker: e.workerPool(t)}
	for _, tn := range []etTenant{x.a, x.b} {
		if _, err := x.super.Exec(t.Context(), "INSERT INTO audit_chain_head (tenant_id, id) VALUES ($1, $2)", tn.id, uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	id := e.run(t, runRow{version: e.open, step: "a"})
	if w := e.stop(t, "admin-a", id, "stop-audit"); w.Code != http.StatusOK {
		t.Fatalf("stop = %d: %s", w.Code, w.Body)
	}
	x.sealAll(t)

	const query = "?subject_type=workflow_run"
	for token, want := range map[string]int{"admin-a": 1, "auditor-a": 1, "admin-b": 0} {
		w, p := e.auditGet(t, token, query)
		if w.Code != http.StatusOK || len(p.Items) != want {
			t.Errorf("audit list as %s = %d %s, want %d entries", token, w.Code, w.Body, want)
		}
		for _, it := range p.Items {
			if it.Action != "stop" || it.Domain != "record" || it.SubjectID != id.String() {
				t.Errorf("audit list as %s: %+v, want the stop of %s", token, it, id)
			}
		}

		w = x.export(t, token, query)
		if w.Code != http.StatusOK {
			t.Errorf("export as %s = %d %s", token, w.Code, w.Body)
			continue
		}
		n := 0
		for l := range strings.Lines(w.Body.String()) {
			if !strings.HasPrefix(l, `{"kind":"entry"`) {
				continue
			}
			n++
			for _, part := range []string{`"subject_type":"workflow_run"`, `"action":"stop"`, id.String()} {
				if !strings.Contains(l, part) {
					t.Errorf("export as %s: an entry without %s: %s", token, part, l)
				}
			}
		}
		if n != want {
			t.Errorf("export as %s: %d entries, want %d", token, n, want)
		}
		if rep := report(t, w.Body.Bytes()); rep.Outcome != verify.OutcomePass {
			t.Errorf("export as %s: outcome %s, %+v", token, rep.Outcome, rep.Failure)
		}
	}
}

// After every refusal nothing has changed.
// covers: stopWorkflowRun 400 401 403 404 409
func TestStopWorkflowRunRefusals(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a"})
	unchanged := func(name string) {
		t.Helper()
		if e.closedRuns(t, id) != 0 || e.stopEntries(t, id) != 0 {
			t.Fatalf("%s: the run or the audit log changed", name)
		}
	}
	wantProblem(t, e.stop(t, "admin-a", id, ""), http.StatusBadRequest, problem.ValidationFailed)
	unchanged("no key")
	wantProblem(t, e.stop(t, "", id, "k"), http.StatusUnauthorized, problem.InvalidToken)
	wantProblem(t, e.stop(t, "outside-a", id, "k-out"), http.StatusForbidden, problem.ExternalNotAllowed)
	unchanged("an outside user")
	// 403 comes before the run is looked up: an unknown run gives the same.
	for _, token := range append(e.adStrangers(), "auditor-a") {
		for _, run := range []uuid.UUID{id, uuid.New()} {
			wantProblem(t, e.stop(t, token, run, uuid.NewString()), http.StatusForbidden, problem.Forbidden)
		}
		unchanged(token)
	}
	for _, outcome := range []string{"completed", "failed", "stopped", "none"} {
		closed := e.run(t, runRow{version: e.open, step: "a", outcome: outcome})
		wantProblem(t, e.stop(t, "admin-a", closed, uuid.NewString()), http.StatusConflict, problem.RunClosed)
		if e.countOf(t, "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND coalesce(outcome, 'none') = $2", closed, outcome) != 1 || e.stopEntries(t, closed) != 0 {
			t.Errorf("a refused stop changed a run that had ended as %s", outcome)
		}
	}
	answers := map[string]*httptest.ResponseRecorder{
		"unknown":          e.stop(t, "admin-a", uuid.New(), uuid.NewString()),
		"not an id":        e.do(t, http.MethodPost, runPath+"nope:stop", "admin-a", uuid.NewString(), ""),
		"another tenant's": e.stop(t, "admin-b", id, uuid.NewString()),
		"hidden":           e.stop(t, "admin-a", e.run(t, runRow{version: e.open, unrecorded: true}), uuid.NewString()),
		"hidden, closed":   e.stop(t, "admin-a", e.run(t, runRow{outcome: "completed"}), uuid.NewString()),
	}
	e.policyFor(t, []uuid.UUID{e.a.user.PrincipalID})
	answers["unreadable record"] = e.stop(t, "admin-a", id, uuid.NewString())
	same404(t, answers)
	unchanged("not found")
}

// CI-13, both orders of a stop and a step that is writing: the write stands and
// the run is stopped after it, or the step writes nothing.
// covers: stopWorkflowRun 200
func TestStopWaitsForAStepThatIsWriting(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "b"})
	worker := e.workerPool(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	if err := tenancy.InTenantTx(t.Context(), worker, e.a.id, func(tx pgx.Tx) error {
		if !holdOpen(t, tx, id) {
			t.Fatal("the run is open and the step may not write")
		}
		go func() { done <- e.stop(t, "admin-a", id, "race") }()
		e.waitForClosers(t, 1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if rec := <-done; rec.Code != http.StatusOK || e.closedRuns(t, id) != 1 {
		t.Errorf("the stop after the step = %d: %s", rec.Code, rec.Body)
	}
}

// waitForClosers returns when n transactions wait for a lock to close a run.
func (e *runEnv) waitForClosers(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for e.countOf(t, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND (query LIKE '%UPDATE workflow_ref SET closed_at%' OR query LIKE '%FROM workflow_ref%FOR UPDATE%')") != n {
		if time.Now().After(deadline) {
			t.Fatalf("there were never %d transactions waiting to close the run", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// finish ends the run as its own last step does, and reports whether it was
// still open.
func (e *runEnv) finish(t *testing.T, worker *pgxpool.Pool, id uuid.UUID) (finished bool) {
	t.Helper()
	if err := tenancy.InTenantTx(t.Context(), worker, e.a.id, func(tx pgx.Tx) error {
		tag, err := tx.Exec(t.Context(), "UPDATE workflow_ref SET closed_at = now(), outcome = 'completed' WHERE outbox_id = $1 AND closed_at IS NULL", id)
		finished = tag.RowsAffected() == 1
		return err
	}); err != nil {
		t.Error(err)
	}
	return finished
}

// ADR-024-E1 test 5, without agents: two stops and the run's own end at once. A
// held lock makes them all wait, and the one that came first gets the row. The
// others change nothing, and only a stop that won writes an audit entry.
// covers: stopWorkflowRun 200 409
func TestStopsAndFinishAtOnce(t *testing.T) {
	e := newRunEnv(t)
	worker := e.workerPool(t)
	for _, order := range [][]string{
		{"stop-1", "stop-2"},
		{"stop-1", "stop-2", "finish"},
		{"stop-1", "finish", "stop-2"},
		{"finish", "stop-1", "stop-2"},
	} {
		t.Run(strings.Join(order, ", "), func(t *testing.T) {
			id := e.run(t, runRow{version: e.open, step: "a"})
			answers := make([]*httptest.ResponseRecorder, len(order)) // nil for the run's own end
			finished := false
			var wg sync.WaitGroup
			defer wg.Wait() // also when the wait below fails
			if err := tenancy.InTenantTx(t.Context(), worker, e.a.id, func(tx pgx.Tx) error {
				if !holdOpen(t, tx, id) {
					t.Fatal("the run isn't open")
				}
				for i, who := range order {
					wg.Go(func() {
						if who == "finish" {
							finished = e.finish(t, worker, id)
							return
						}
						answers[i] = e.stop(t, "admin-a", id, who+"-"+id.String())
					})
					e.waitForClosers(t, i+1)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			wg.Wait()
			for i, rec := range answers {
				switch {
				case rec == nil:
				case i == 0:
					if rec.Code != http.StatusOK {
						t.Errorf("%s came first = %d: %s", order[i], rec.Code, rec.Body)
					}
				default:
					wantProblem(t, rec, http.StatusConflict, problem.RunClosed)
				}
			}
			entries, outcome := 1, "stopped"
			if order[0] == "finish" {
				entries, outcome = 0, "completed"
			}
			if finished != (outcome == "completed") {
				t.Errorf("the run's own end closed it: %v", finished)
			}
			if n := e.stopEntries(t, id); n != entries {
				t.Errorf("%d entries, want %d", n, entries)
			}
			if e.countOf(t, "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND outcome = $2", id, outcome) != 1 {
				t.Errorf("the run isn't %s", outcome)
			}
		})
	}
}
