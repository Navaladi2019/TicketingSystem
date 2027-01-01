//go:build integration

// The rows of an agent's run against a real PostgreSQL, migrated with the real
// migrations and reached as nava_worker and nava_app under RLS. As in
// internal/workerguard, the package recreates the cluster's databases and roles.

package agent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

const testPin = "test"

// world is a database with the seeds of aitest.
type world struct {
	*aitest.Database
	app  *pgxpool.Pool
	runs Runs
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{Database: aitest.Migrated(t)}
	w.app, w.runs = w.Pool("nava_app"), Runs{Pool: w.Worker, Models: &settings.Installation{}, Pin: testPin}
	w.Seed()
	w.Unchecked("INSERT INTO records (tenant_id, id) VALUES ($1, $1), ($2, $2)", aitest.TenantA, aitest.TenantB)
	return w
}

func as(tenant uuid.UUID) context.Context {
	return workerguard.ContextWithTenant(context.Background(), tenant)
}

// parent is an open interpreter run of tenant that another workflow started.
func (w *world) parent(tenant uuid.UUID) (workflowID string, ref uuid.UUID) {
	w.T.Helper()
	ref = uuid.New()
	w.Exec(`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id, starter_version_ids, starter_step_ids)
		VALUES ($1, $2, $1, $3, gen_random_uuid(), ARRAY[gen_random_uuid()], ARRAY[gen_random_uuid()])`, tenant, ref, outbox.InterpreterKind)
	return workerguard.WorkflowID(tenant, outbox.InterpreterKind, ref), ref
}

func newRun(tenant uuid.UUID, parent string) NewRun {
	return NewRun{ParentID: parent, Step: uuid.New(), Agent: def.AgentRef{Key: "triage", Version: 1},
		Autonomy: def.AutonomySuggest}
}

// start is an open run of tenant and what it was created with.
func (w *world) start(tenant uuid.UUID) (RunRef, NewRun) {
	w.T.Helper()
	id, _ := w.parent(tenant)
	n := newRun(tenant, id)
	run, err := w.runs.Create(as(tenant), n)
	if err != nil {
		w.T.Fatal(err)
	}
	return run, n
}

func (w *world) stage(run RunRef, n NewRun, callNo int, wait int32) Suggestion {
	w.T.Helper()
	s, err := w.runs.Stage(as(run.Tenant), run, n.Step, Staged{CallNo: callNo, Action: "triage", Target: []byte(`{}`), Payload: []byte(`{}`), Wait: wait})
	if err != nil {
		w.T.Fatal(err)
	}
	return s
}

// decide is a person's decision, as the API will make it.
func (w *world) decide(run RunRef, suggestion uuid.UUID, accept bool) error {
	return tenancy.InTenantTx(context.Background(), w.app, run.Tenant, func(tx pgx.Tx) error {
		return Decide(context.Background(), tx, suggestion, accept, run.Tenant)
	})
}

func (w *world) ran(run RunRef, callNo int) {
	w.T.Helper()
	w.Exec("UPDATE agent_action SET status = 'applied' WHERE run_id = $1 AND call_no = $2", run.ID, callNo)
}

// stop stops the run's parent, and with it the run, as the API does it.
func (w *world) stop(run RunRef) error {
	ctx := context.Background()
	return tenancy.InTenantTx(ctx, w.app, run.Tenant, func(tx pgx.Tx) error {
		var parentID string
		if err := tx.QueryRow(ctx, "SELECT workflow_id FROM agent_run WHERE id = $1", run.ID).Scan(&parentID); err != nil {
			return err
		}
		_, parent, _ := workerguard.InterpreterRunOf(parentID)
		return workflowruns.Stop(ctx, tx, run.Tenant, parent)
	})
}

func wantClosed(t *testing.T, what string, err error) {
	t.Helper()
	if !workerguard.IsRunClosed(err) {
		t.Errorf("%s: %v, want nava.RunClosed", what, err)
	}
}

func TestRuns(t *testing.T) {
	w := newWorld(t)
	for name, test := range map[string]func(*testing.T, *world){
		"create twice":           createTwice,
		"says if a retry":        saysIfRetry,
		"create refuses":         createRefuses,
		"create waits for stop":  createWaitsForStop,
		"offer once":             offerOnce,
		"which path":             whichPath,
		"finish refuses":         finishRefuses,
		"a stopped run":          stoppedRun,
		"expires_at":             expiresAt,
		"accept against expiry":  acceptAgainstExpiry,
		"a decision too late":    lateDecision,
		"another tenant":         otherTenant,
		"a decision wakes":       decisionWakes,
		"decide while saving":    decideWhileSaving,
		"stop waits for a write": stopWaitsForAWrite,
		"stop and finish":        stopAndFinish,
	} {
		t.Run(name, func(t *testing.T) { w.T = t; test(t, w) })
	}
}

// ADR-012-E4: the creating activity is repeated: one of each row, with the
// parent's version and starters (D-13-20). Also twice at the same moment.
func createTwice(t *testing.T, w *world) {
	parent, ref := w.parent(aitest.TenantA)
	n := newRun(aitest.TenantA, parent)
	got := make([]RunRef, 8)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			var err error
			if got[i], err = w.runs.Create(as(aitest.TenantA), n); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	run := got[0]
	if slices.ContainsFunc(got, func(r RunRef) bool { return r != run }) || run.ID == uuid.Nil {
		t.Fatalf("runs %v, want one", got)
	}
	for what, sql := range map[string]string{
		"agent_run": `SELECT count(*) FROM agent_run a JOIN workflow_ref p ON p.outbox_id = $2 AND a.run_key = 'wf:' || $3::text || ':' || a.step_id
			AND a.workflow_id = $3 AND a.subject_record_id = p.record_id AND a.status = 'starting' AND a.loop_pin = 'test' AND a.model_config_id = a.tenant_id AND a.model_config_version = 1 AND a.definition_version_id = p.definition_version_id
			AND a.starter_version_ids = p.starter_version_ids AND a.starter_step_ids = p.starter_step_ids WHERE a.id = $1`,
		"agent_run_key": "SELECT count(*) FROM agent_run_key WHERE run_id = $1 AND $2::uuid IS NOT NULL AND $3::text <> ''",
		"workflow_ref":  "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND kind = 'nava.agent' AND record_id = tenant_id AND $2::uuid IS NOT NULL AND $3::text <> ''",
	} {
		if c := w.Count(sql, run.ID, ref, parent); c != 1 {
			t.Errorf("%d rows of %s, want 1", c, what)
		}
	}
	if err := errors.Join(w.runs.Begin(as(aitest.TenantA), run), w.runs.Begin(as(aitest.TenantA), run)); err != nil {
		t.Error(err)
	}
	if w.Count("SELECT count(*) FROM agent_run WHERE id = $1 AND status = 'running'", run.ID) != 1 {
		t.Error("the run is not running")
	}
}

// ADR-012-E9 E9-T3: the run says whether its parent is a retry. NULL would hide
// it from everyone.
func saysIfRetry(t *testing.T, w *world) {
	for _, retry := range []bool{true, false} {
		parent, ref := w.parent(aitest.TenantA)
		if retry {
			w.Exec("UPDATE workflow_ref SET retry_of = gen_random_uuid(), write_key_run_id = gen_random_uuid(), start_step_id = gen_random_uuid() WHERE outbox_id = $1", ref)
		}
		run, err := w.runs.Create(as(aitest.TenantA), newRun(aitest.TenantA, parent))
		if err != nil {
			t.Fatal(err)
		}
		if w.Count("SELECT count(*) FROM agent_run WHERE id = $1 AND is_retry = $2", run.ID, retry) != 1 {
			t.Errorf("is_retry isn't %v", retry)
		}
	}
}

func createRefuses(t *testing.T, w *world) {
	parent, ref := w.parent(aitest.TenantA)
	w.Exec("UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1", ref)
	n := newRun(aitest.TenantA, parent)
	_, err := w.runs.Create(as(aitest.TenantA), n)
	wantClosed(t, "a closed parent", err)
	if c := w.Count("SELECT count(*) FROM agent_run WHERE step_id = $1", n.Step); c != 0 {
		t.Errorf("%d agents under a closed parent", c)
	}
	// ADR-012-E6 test 12: an ended agent, whose key the purge has deleted.
	run, n := w.start(aitest.TenantA)
	if _, err := w.runs.Finish(as(aitest.TenantA), run, false); err != nil {
		t.Fatal(err)
	}
	w.Exec("DELETE FROM agent_run_key WHERE run_id = $1", run.ID)
	_, err = w.runs.Create(as(aitest.TenantA), n)
	wantClosed(t, "an ended agent", err)
	if c := w.Count("SELECT count(*) FROM agent_run_key WHERE run_id = $1", run.ID); c != 0 {
		t.Error("an ended run got a new key")
	}
	if exit, err := w.runs.Outcome(as(aitest.TenantA), n.ParentID, n.Step); err != nil || exit != workerguard.ExitNext {
		t.Errorf("outcome %q, %v; want the stored path", exit, err)
	}
	if _, err := w.runs.Create(as(aitest.TenantA), newRun(aitest.TenantA, workerguard.WorkflowID(aitest.TenantA, workerguard.AgentWorkflowType, uuid.New()))); !workerguard.IsNoRow(err) {
		t.Errorf("an agent as the parent: %v", err)
	}
}

// ADR-012-E4 E4-3: while the parent is being stopped, no agent is created under
// it. Without FOR SHARE on the parent's row, Create would not wait and would
// still see it open.
func createWaitsForStop(t *testing.T, w *world) {
	parent, ref := w.parent(aitest.TenantA)
	n := newRun(aitest.TenantA, parent)
	created := make(chan error, 1)
	err := tenancy.InTenantTx(context.Background(), w.app, aitest.TenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1", ref); err != nil {
			return err
		}
		go func() { _, err := w.runs.Create(as(aitest.TenantA), n); created <- err }()
		select {
		case err := <-created:
			t.Errorf("Create did not wait: %v", err)
			created <- err
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a parent stopped meanwhile", <-created)
	if c := w.Count("SELECT count(*) FROM agent_run WHERE step_id = $1", n.Step); c != 0 {
		t.Error("an agent was created under a stopped parent")
	}
}

// offered is an Executor that offers what it is told, once.
type offered struct {
	RefuseAll
	actions []string
	leftOut bool
	asked   int
}

func (o *offered) Offered(context.Context, RunRef) ([]string, bool, error) {
	o.asked++
	return o.actions, o.leftOut, nil
}

// A3-T14: a repeated activity gives the same list, although the actions have
// changed since.
func offerOnce(t *testing.T, w *world) {
	run, _ := w.start(aitest.TenantA)
	first := &offered{actions: []string{"triage"}, leftOut: true}
	for range 2 {
		o, err := w.runs.Offer(as(aitest.TenantA), run, first)
		if err != nil || !slices.Equal(o.Actions, []string{"triage"}) || !o.LeftOut {
			t.Errorf("offer %+v, %v", o, err)
		}
		first.actions, first.leftOut = nil, false
	}
	if first.asked != 1 {
		t.Errorf("asked %d times", first.asked)
	}
	none, _ := w.start(aitest.TenantA)
	for _, tools := range []Executor{RefuseAll{}, &offered{actions: []string{"late"}}} {
		if o, err := w.runs.Offer(as(aitest.TenantA), none, tools); err != nil || len(o.Actions) != 0 || !o.LeftOut {
			t.Errorf("an empty offer: %+v, %v", o, err)
		}
	}
}

// ADR-012-A3 CI-2 over the rows, and CI-5: a repeated end returns the same path.
func whichPath(t *testing.T, w *world) {
	for _, c := range []struct {
		name    string
		does    func(RunRef, NewRun)
		failed  bool
		want    workerguard.Exit
		applied int
	}{
		{"nothing proposed", func(RunRef, NewRun) {}, false, workerguard.ExitNext, 0},
		{"rejected", func(r RunRef, n NewRun) { w.answer(r, n, 0, false) }, false, workerguard.ExitOnRejected, 0},
		{"accepted and ran", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0) }, false, workerguard.ExitNext, 1},
		{"rejected, then ran", func(r RunRef, n NewRun) { w.answer(r, n, 0, false); w.answer(r, n, 1, true); w.ran(r, 1) }, false, workerguard.ExitNext, 1},
		{"ran, then rejected", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0); w.answer(r, n, 1, false) }, false, workerguard.ExitNext, 1},
		{"timed out", func(r RunRef, n NewRun) { w.stage(r, n, 0, 60); w.expireNow(r) }, false, workerguard.ExitOnTimeout, 0},
		{"ran, then timed out", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0); w.stage(r, n, 1, 60); w.expireNow(r) }, false, workerguard.ExitOnTimeout, 1},
		{"failed", func(RunRef, NewRun) {}, true, workerguard.ExitOnError, 0},
		{"ran, then failed", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0) }, true, workerguard.ExitOnError, 1},
		{"failed with an open suggestion", func(r RunRef, n NewRun) { w.stage(r, n, 0, 60) }, true, workerguard.ExitOnError, 0},
	} {
		run, n := w.start(aitest.TenantA)
		if _, err := w.runs.Outcome(as(aitest.TenantA), n.ParentID, n.Step); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: outcome of an open run: %v", c.name, err)
		}
		c.does(run, n)
		// The answer of the first is lost; the repeat even claims otherwise.
		for _, failed := range []bool{c.failed, !c.failed} {
			if exit, err := w.runs.Finish(as(aitest.TenantA), run, failed); err != nil || exit != c.want {
				t.Errorf("%s: %q, %v; want %s", c.name, exit, err, c.want)
			}
		}
		if exit, err := w.runs.Outcome(as(aitest.TenantA), n.ParentID, n.Step); err != nil || exit != c.want {
			t.Errorf("%s: outcome %q, %v; want %s", c.name, exit, err, c.want)
		}
		if w.Count(`SELECT count(*) FROM agent_run a JOIN workflow_ref r ON r.outbox_id = a.id
			WHERE a.id = $1 AND a.applied_count = $2 AND a.closed_at = r.closed_at AND r.outcome = $3`,
			run.ID, c.applied, map[bool]string{true: "failed", false: "completed"}[c.failed]) != 1 {
			t.Errorf("%s: the two rows don't agree", c.name)
		}
	}
}

func (w *world) answer(run RunRef, n NewRun, callNo int, accept bool) {
	w.T.Helper()
	if err := w.decide(run, w.stage(run, n, callNo, 60).ID, accept); err != nil {
		w.T.Fatal(err)
	}
}

func (w *world) expireNow(run RunRef) {
	w.T.Helper()
	w.Exec("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1 AND status = 'pending'", run.ID)
	if _, err := w.runs.Expire(as(run.Tenant), run); err != nil {
		w.T.Fatal(err)
	}
}

func finishRefuses(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantA)
	s := w.stage(run, n, 0, 60)
	if _, err := w.runs.Finish(as(aitest.TenantA), run, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("with an open suggestion: %v", err)
	}
	if err := w.decide(run, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Finish(as(aitest.TenantA), run, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("with an accepted action that hasn't run: %v", err)
	}
	w.ran(run, 0)
	if exit, err := w.runs.Finish(as(aitest.TenantA), run, false); err != nil || exit != workerguard.ExitNext {
		t.Errorf("after it ran: %q, %v", exit, err)
	}
}

// ADR-024-E1 E1-6: a stopped run takes no path and writes nothing more.
func stoppedRun(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantA)
	s := w.stage(run, n, 0, 60)
	if err := w.stop(run); err != nil {
		t.Fatal(err)
	}
	ctx := as(aitest.TenantA)
	for what, do := range map[string]func() error{
		"begin": func() error { return w.runs.Begin(ctx, run) },
		"offer": func() error { _, err := w.runs.Offer(ctx, run, RefuseAll{}); return err },
		"stage": func() error {
			_, err := w.runs.Stage(ctx, run, n.Step, Staged{CallNo: 1, Action: "triage", Wait: 60})
			return err
		},
		"expire":  func() error { _, err := w.runs.Expire(ctx, run); return err },
		"finish":  func() error { _, err := w.runs.Finish(ctx, run, false); return err },
		"fail":    func() error { _, err := w.runs.Finish(ctx, run, true); return err },
		"outcome": func() error { _, err := w.runs.Outcome(ctx, n.ParentID, n.Step); return err },
		"accept":  func() error { return w.decide(run, s.ID, true) },
	} {
		wantClosed(t, what, do())
	}
	if w.Count(`SELECT count(*) FROM agent_run a JOIN ai_suggestion s ON s.run_id = a.id
		WHERE a.id = $1 AND a.status = 'cancelled' AND a.exit IS NULL AND s.status = 'pending'`, run.ID) != 1 {
		t.Error("something was written after the stop")
	}
}

// ADR-012-E5 E5-1, ADR-012-A3 CI-8: the moment is stored once, and never later
// than 30 days after the run was created.
func expiresAt(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantA)
	first := w.stage(run, n, 0, 60)
	if again := w.stage(run, n, 0, 3600); again != first {
		t.Errorf("a repeated Stage gave %+v, want %+v", again, first)
	}
	if left := time.Until(first.ExpiresAt); left < 30*time.Second || left > 90*time.Second {
		t.Errorf("expires in %s, want a minute", left)
	}
	got, err := w.runs.Expire(as(aitest.TenantA), run)
	if err != nil || len(got) != 1 || got[0].Status != SuggestionPending {
		t.Errorf("a timer that fires early: %+v, %v", got, err)
	}

	old, n := w.start(aitest.TenantA)
	w.Exec("UPDATE agent_run SET created_at = now() - interval '29 days' WHERE id = $1", old.ID)
	if left := time.Until(w.stage(old, n, 0, 5*24*3600).ExpiresAt); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("29 days old: expires in %s, want a day", left)
	}
	// One open suggestion at a time (P6): a second one fails, not silently.
	if _, err := w.runs.Stage(as(aitest.TenantA), old, n.Step, Staged{CallNo: 1, Action: "triage", Target: []byte(`{}`), Payload: []byte(`{}`), Wait: 60}); err == nil {
		t.Error("a second open suggestion was accepted")
	}
}

// ADR-012-E5: exactly one of a person and the clock wins.
func acceptAgainstExpiry(t *testing.T, w *world) {
	for range 20 {
		run, n := w.start(aitest.TenantA)
		s := w.stage(run, n, 0, 60)
		w.Exec("UPDATE ai_suggestion SET expires_at = now() + interval '20 milliseconds' WHERE id = $1", s.ID)
		var (
			wg       sync.WaitGroup
			accepted error
		)
		wg.Go(func() {
			time.Sleep(15 * time.Millisecond)
			accepted = w.decide(run, s.ID, true)
		})
		wg.Go(func() {
			for {
				got, err := w.runs.Expire(as(aitest.TenantA), run)
				if err != nil {
					t.Error(err)
					return
				}
				if got[0].Status != SuggestionPending {
					return
				}
			}
		})
		wg.Wait()
		want := SuggestionAccepted
		if accepted != nil {
			wantClosed(t, "the late one", accepted)
			want = SuggestionTimedOut
		}
		if got, err := w.runs.Decisions(as(aitest.TenantA), run); err != nil || got[0].Status != want {
			t.Errorf("status %+v, %v; want %s", got, err, want)
		}
	}
}

// ADR-012-A3 P10: after expires_at but before the timer has fired, a decision
// is refused and changes nothing. So is a second one.
func lateDecision(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantA)
	s := w.stage(run, n, 0, 60)
	w.Exec("UPDATE ai_suggestion SET expires_at = now() WHERE id = $1", s.ID)
	wantClosed(t, "after expires_at", w.decide(run, s.ID, true))
	if got, err := w.runs.Decisions(as(aitest.TenantA), run); err != nil || got[0].Status != SuggestionPending {
		t.Errorf("status %+v, %v", got, err)
	}
	w.wakes(run, 0)
	run, n = w.start(aitest.TenantA)
	s = w.stage(run, n, 0, 60)
	if err := w.decide(run, s.ID, false); err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a second decision", w.decide(run, s.ID, true))
	wantClosed(t, "a missing suggestion", w.decide(run, uuid.New(), true))
	w.wakes(run, 1)
}

// wakes checks how many wake signals the run was sent.
func (w *world) wakes(run RunRef, want int) {
	w.T.Helper()
	if n := w.Count("SELECT count(*) FROM outbox WHERE target_key = $1", outbox.AgentKind+":"+run.ID.String()); n != want {
		w.T.Errorf("%d wake signals, want %d", n, want)
	}
}

// ADR-012-E4: a decision wakes the agent it is about, by a row in its own
// transaction. Another agent that waits on the same ticket, and is newer,
// hears nothing.
func decisionWakes(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantA)
	s := w.stage(run, n, 0, 60)
	other, m := w.start(aitest.TenantA)
	w.stage(other, m, 0, 60)
	if err := w.decide(run, s.ID, true); err != nil {
		t.Fatal(err)
	}
	w.wakes(run, 1)
	w.wakes(other, 0)
	if n := w.Count(`SELECT count(*) FROM outbox o JOIN workflow_ref r ON r.tenant_id = o.tenant_id AND r.outbox_id = $1
		WHERE o.tenant_id = $2 AND o.target_key = $3 AND o.kind = $4 AND o.payload::text = '{}' AND o.target_seq = 1 AND r.signal_seq = 1
		AND o.causation_id = o.id AND o.causation_depth = 0`, run.ID, run.Tenant, outbox.AgentKind+":"+run.ID.String(), outbox.AgentWakeKind); n != 1 {
		t.Error("the row isn't a wake signal of its own, numbered by the run's workflow_ref")
	}
	// The decision and its signal are one: without the signal, no decision.
	s = w.stage(run, n, 1, 60)
	boom := errors.New("rolled back")
	if err := tenancy.InTenantTx(context.Background(), w.app, run.Tenant, func(tx pgx.Tx) error {
		if err := Decide(context.Background(), tx, s.ID, false, run.Tenant); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	w.wakes(run, 1)
}

// A save locks the ticket and then its runs. A decision locks the run only, so
// neither can wait for the other in a circle.
func decideWhileSaving(t *testing.T, w *world) {
	for range 10 {
		run, n := w.start(aitest.TenantA)
		s := w.stage(run, n, 0, 60)
		locked, release := make(chan struct{}), make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := tenancy.InTenantTx(context.Background(), w.app, run.Tenant, func(tx pgx.Tx) error {
				if _, err := tx.Exec(context.Background(), "SELECT 1 FROM records WHERE id = $1 FOR UPDATE", run.Tenant); err != nil {
					return err
				}
				close(locked)
				<-release
				_, err := tx.Exec(context.Background(), "UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE outbox_id = $1", run.ID)
				return err
			}); err != nil {
				t.Errorf("the save: %v", err)
			}
		})
		<-locked
		decided := make(chan error, 1)
		go func() { decided <- w.decide(run, s.ID, true) }()
		select {
		case err := <-decided:
			if err != nil {
				t.Errorf("the decision: %v", err)
			}
			close(release)
		case <-time.After(5 * time.Second):
			t.Error("a decision waits for the ticket's lock")
			close(release)
			<-decided
		}
		wg.Wait()
	}
}

func otherTenant(t *testing.T, w *world) {
	run, n := w.start(aitest.TenantB)
	s := w.stage(run, n, 0, 60)
	// A's person names B's suggestion: as a missing one.
	err := tenancy.InTenantTx(context.Background(), w.app, aitest.TenantA, func(tx pgx.Tx) error {
		return Decide(context.Background(), tx, s.ID, true, aitest.TenantA)
	})
	wantClosed(t, "A decides for B", err)
	w.wakes(run, 0)
	mine := RunRef{Tenant: aitest.TenantA, ID: run.ID}
	if _, err := w.runs.Finish(as(aitest.TenantA), mine, true); !workerguard.IsNoRow(err) {
		t.Errorf("A finishes B's run: %v", err)
	}
	if _, err := w.runs.Stage(as(aitest.TenantA), mine, n.Step, Staged{CallNo: 1, Action: "triage", Wait: 1}); !workerguard.IsNoRow(err) {
		t.Errorf("A stages for B's run: %v", err)
	}
	// The run's tenant isn't the verified one.
	for what, do := range map[string]func() error{
		"finish": func() error { _, err := w.runs.Finish(as(aitest.TenantA), run, true); return err },
		"create": func() error { _, err := w.runs.Create(as(aitest.TenantA), n); return err },
	} {
		if err := do(); !workerguard.IsTenantGuard(err) {
			t.Errorf("%s with another tenant's header: %v", what, err)
		}
	}
	if w.Count("SELECT count(*) FROM agent_run a JOIN ai_suggestion s ON s.run_id = a.id WHERE a.id = $1 AND a.closed_at IS NULL AND s.status = 'pending'", run.ID) != 1 {
		t.Error("tenant A changed B's run")
	}
}

// ADR-024-E1 test 12: a write that holds the run commits before the stop does.
// Without FOR SHARE in Hold the stop would not wait.
func stopWaitsForAWrite(t *testing.T, w *world) {
	run, _ := w.start(aitest.TenantA)
	stopped := make(chan error, 1)
	err := w.runs.tx(as(aitest.TenantA), aitest.TenantA, func(tx pgx.Tx) error {
		if err := Hold(context.Background(), tx, run); err != nil {
			return err
		}
		go func() { stopped <- w.stop(run) }()
		select {
		case err := <-stopped:
			t.Errorf("the stop did not wait: %v", err)
			stopped <- err
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	if err := errors.Join(err, <-stopped); err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a write after the stop", w.runs.tx(as(aitest.TenantA), aitest.TenantA, func(tx pgx.Tx) error {
		return Hold(context.Background(), tx, run)
	}))
}

// Both rows end together, whoever is first, and nothing deadlocks.
func stopAndFinish(t *testing.T, w *world) {
	for range 20 {
		run, _ := w.start(aitest.TenantA)
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := w.stop(run); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := w.runs.Finish(as(aitest.TenantA), run, false); err != nil && !workerguard.IsRunClosed(err) {
				t.Error(err)
			}
		})
		wg.Wait()
		if w.Count(`SELECT count(*) FROM agent_run a JOIN workflow_ref r ON r.outbox_id = a.id WHERE a.id = $1
			AND (a.status, r.outcome) IN (('cancelled', 'stopped'), ('succeeded', 'completed'))`, run.ID) != 1 {
			t.Error("the two rows don't agree")
		}
	}
}
