//go:build integration

package runcheck_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/runchecktest"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/temporalstatus"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// answers is a frontend's reply per run; a run it does not name is running.
type answers map[uuid.UUID]func() (*runchecktest.Response, error)

func says(s enumspb.WorkflowExecutionStatus) func() (*runchecktest.Response, error) {
	return func() (*runchecktest.Response, error) { return answer(s), nil }
}

func fails(err error) func() (*runchecktest.Response, error) {
	return func() (*runchecktest.Response, error) { return nil, err }
}

// onAttempt is a running workflow whose workflow task is on attempt n, with an
// activity that is on its 50th.
func onAttempt(n int32) func() (*runchecktest.Response, error) {
	return func() (*runchecktest.Response, error) {
		r := answer(enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING)
		if n > 0 {
			r.PendingWorkflowTask = &workflowpb.PendingWorkflowTaskInfo{Attempt: n}
		}
		r.PendingActivities = []*workflowpb.PendingActivityInfo{{Attempt: 50}}
		return r, nil
	}
}

// checker is a Checker on the real adapter and a frontend that replies with a.
func (e itEnv) checker(t *testing.T, a answers) (*runcheck.Checker, *runchecktest.Frontend) {
	t.Helper()
	f := &runchecktest.Frontend{Answer: func(_ context.Context, id string) (*runchecktest.Response, error) {
		if reply := a[uuid.MustParse(id[strings.LastIndex(id, ":")+1:])]; reply != nil {
			return reply()
		}
		return answer(enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING), nil
	}}
	return &runcheck.Checker{Pool: e.worker, Runs: temporalstatus.Runs{Pool: e.worker, Client: runchecktest.Dial(t, f)}}, f
}

func check(t *testing.T, c *runcheck.Checker, tenant uuid.UUID) runcheck.Result {
	t.Helper()
	res, err := c.Check(workerguard.ContextWithTenant(context.Background(), tenant))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// stale is an open interpreter run that was created 2 hours ago.
func (e itEnv) stale(t *testing.T, tenant uuid.UUID) uuid.UUID {
	t.Helper()
	run := e.newRun(t, tenant, outbox.InterpreterKind)
	e.set(t, run, "created_at = now() - interval '2 hours'")
	return run
}

func (e itEnv) set(t *testing.T, run uuid.UUID, set string, args ...any) {
	t.Helper()
	e.exec(t, "UPDATE workflow_ref SET "+set+" WHERE outbox_id = $1", append([]any{run}, args...)...)
}

// state is what the check may change of a run.
type state struct {
	closed    bool
	outcome   string
	attention bool
}

// Every check also proves that a close by the check names no step and no code.
func (e itEnv) state(t *testing.T, run uuid.UUID) state {
	t.Helper()
	var (
		s       state
		noCause bool
	)
	if err := e.super.QueryRow(context.Background(), `SELECT closed_at IS NOT NULL, coalesce(outcome, ''), needs_attention_at IS NOT NULL,
		failed_step_id IS NULL AND failure_code IS NULL FROM workflow_ref WHERE outbox_id = $1`, run).
		Scan(&s.closed, &s.outcome, &s.attention, &noCause); err != nil {
		t.Fatal(err)
	}
	if !noCause {
		t.Errorf("run %s names a failed step or a code", run)
	}
	return s
}

// start is the run's outbox row, with the given column set.
func (e itEnv) start(t *testing.T, tenant, run uuid.UUID, column string) {
	t.Helper()
	e.exec(t, `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq, causation_id, causation_depth, payload)
		VALUES ($2::uuid, $1::uuid, 'nava.interpreter', 1, $2::uuid::text, 'nava.interpreter:' || $2::uuid::text, 0, $2::uuid, 0,
			jsonb_build_object('definition_version_id', $2::uuid::text, 'record_id', $2::uuid::text))`, tenant, run)
	if column != "" {
		e.exec(t, "UPDATE outbox SET "+column+" = now() WHERE id = $1", run)
	}
}

const twoEnds = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "check", "steps": [
    {"key": "check", "type": "condition", "field": "/priority", "op": "eq", "value": "low", "then": "good", "else": "bad"},
    {"key": "good", "type": "end", "result": "good"},
    {"key": "bad", "type": "end", "result": "bad"}]}`

// at seeds a definition version of tenant with body and the ids of twoEnds'
// steps, without its references, and puts run at step of it.
func (e itEnv) at(t *testing.T, tenant, run uuid.UUID, body, step string) {
	t.Helper()
	ids := map[string]uuid.UUID{"check": uuid.New(), "good": uuid.New(), "bad": uuid.New(), "": uuid.New()}
	id, sum := uuid.New(), sha256.Sum256([]byte(body))
	if err := pgx.BeginFunc(context.Background(), e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `INSERT INTO workflow_definition_versions
			(tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id)
			VALUES ($1, $2, gen_random_uuid(), 1, $3::json, $4, jsonb_build_object('check', $5::text, 'good', $6::text, 'bad', $7::text),
				'record.created', gen_random_uuid())`, tenant, id, body, sum[:], ids["check"], ids["good"], ids["bad"])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	e.set(t, run, "definition_version_id = $2, step_id = $3", id, ids[step])
}

// ADR-024-E1 test 11: what each answer does to an open run, with the real
// adapter. A run is closed without a step or a code.
func TestWhatEachAnswerDoes(t *testing.T) {
	e := migrated(t)
	notFound := fails(serviceerror.NewNotFound("no such workflow"))
	var (
		open      = state{}
		attention = state{attention: true}
		noOutcome = state{closed: true}
		completed = state{closed: true, outcome: "completed"}
		failed    = state{closed: true, outcome: "failed"}
		stopped   = state{closed: true, outcome: "stopped"}
	)
	at := func(body, step string) func(uuid.UUID, uuid.UUID) {
		return func(tenant, run uuid.UUID) { e.at(t, tenant, run, body, step) }
	}
	start := func(column string) func(uuid.UUID, uuid.UUID) {
		return func(tenant, run uuid.UUID) { e.start(t, tenant, run, column) }
	}
	for _, c := range []struct {
		name  string
		seed  func(tenant, run uuid.UUID)
		reply func() (*runchecktest.Response, error)
		want  state
	}{
		{"running", nil, onAttempt(0), open},
		{"running, the workflow task on attempt 5", nil, onAttempt(5), open},
		{"running, the workflow task on attempt 6", nil, onAttempt(6), attention},
		{"continued as new", nil, says(enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW), open},
		{"completed", nil, says(enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED), noOutcome},
		{"failed, no position", nil, says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), failed},
		{"failed at a step", at(twoEnds, "check"), says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), failed},
		{"failed at an end step", at(twoEnds, "good"), says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), completed},
		{"timed out at the other end step", at(twoEnds, "bad"), says(enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT), completed},
		{"timed out", at(twoEnds, "check"), says(enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT), failed},
		{"failed at a step its version does not have", at(twoEnds, ""), says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), failed},
		{"failed, its version cannot be read", at(`{"format": "nava.workflow/v9"}`, "good"), says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), failed},
		{"failed, its version is gone", func(_, run uuid.UUID) { e.set(t, run, "definition_version_id = $2, step_id = $2", uuid.New()) },
			says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), failed},
		{"cancelled at an end step", at(twoEnds, "good"), says(enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED), stopped},
		{"terminated", nil, says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED), stopped},
		{"unknown, its start is waiting", start(""), notFound, open},
		{"unknown, its start was sent", start("dispatched_at"), notFound, noOutcome},
		{"unknown, its start is dead", start("dead_at"), notFound, noOutcome},
		{"unknown, its start was purged", nil, notFound, noOutcome},
		{"refused", nil, fails(serviceerror.NewPermissionDenied("a reason", "")), open},
		{"timed out asking", nil, fails(serviceerror.NewDeadlineExceeded("late")), open},
		{"Temporal is down", nil, fails(serviceerror.NewUnavailable("down")), open},
		{"no namespace", nil, fails(serviceerror.NewNamespaceNotFound("nava")), open},
		{"a status we do not know", nil, says(enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED), open},
	} {
		t.Run(c.name, func(t *testing.T) {
			tenant := e.newTenant(t)
			run := e.stale(t, tenant)
			if c.seed != nil {
				c.seed(tenant, run)
			}
			ch, f := e.checker(t, answers{run: c.reply})
			res := check(t, ch, tenant)
			if got := e.state(t, run); got != c.want {
				t.Errorf("%+v, want %+v", got, c.want)
			}
			if len(f.Asks()) == 0 || res.Asked != 1 || (res.Closed == 1) != c.want.closed || (res.NeedAttention == 1) != c.want.attention {
				t.Errorf("result %+v", res)
			}
		})
	}
}

// Which runs a check asks about (ADR-024 D7, E2-4): one that stands still for
// an interval or is flagged, of the interpreter, open.
func TestWhichRunsAreAskedAbout(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	want := map[string]bool{}
	c, f := e.checker(t, nil)
	seed := func(asked bool, set string) {
		run := e.newRun(t, tenant, outbox.InterpreterKind)
		e.set(t, run, set)
		if asked {
			want[fmt.Sprintf("t:%s:nava.interpreter:%s", tenant, run)] = true
		}
	}
	const old = "created_at = now() - interval '3 days', "
	seed(false, "created_at = now() - interval '59 minutes'")
	seed(true, "created_at = now() - interval '61 minutes'")
	seed(false, old+"walk_scheduled_at = now() - interval '59 minutes'")
	seed(true, old+"walk_scheduled_at = now() - interval '61 minutes'")
	seed(false, old+"walk_scheduled_at = now() - interval '2 days', wait_until = now() + interval '5 days'")
	seed(false, old+"walk_scheduled_at = now() - interval '2 days', wait_until = now() - interval '59 minutes'")
	seed(true, old+"walk_scheduled_at = now() - interval '2 days', wait_until = now() - interval '61 minutes'")
	seed(true, old+"walk_scheduled_at = now(), wait_until = now() + interval '5 days', needs_attention_at = now()")
	seed(false, old+"closed_at = now()")
	other := e.newRun(t, tenant, "approval")
	e.set(t, other, "created_at = now() - interval '3 days'")

	if res := check(t, c, tenant); res.Asked != len(want) {
		t.Errorf("asked about %d runs, want %d", res.Asked, len(want))
	}
	for _, req := range f.Asks() {
		id := req.GetExecution().GetWorkflowId()
		if !want[id] {
			t.Errorf("asked about %s", id)
		}
		delete(want, id)
	}
	if len(want) != 0 {
		t.Errorf("never asked about %v", want)
	}
}

// Rule 6: tenant A's check never asks about tenant B's open run and never
// changes its row, though the server would answer. Without a tenant it does
// nothing.
func TestACheckStaysInItsTenant(t *testing.T) {
	e := migrated(t)
	a, b := e.newTenant(t), e.newTenant(t)
	runA, runB := e.stale(t, a), e.stale(t, b)
	e.set(t, runB, "needs_attention_at = now()")
	c, f := e.checker(t, answers{runA: says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED), runB: says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED)})
	if _, err := c.Check(context.Background()); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("without a tenant: %v, want ErrNoTenant", err)
	}
	if n := len(f.Asks()); n != 0 {
		t.Fatalf("%d questions without a tenant", n)
	}
	if res := check(t, c, a); res != (runcheck.Result{Asked: 1, Closed: 1}) {
		t.Errorf("result %+v, want one run asked about and closed, and none of B's counted", res)
	}
	if got := e.state(t, runA); got != (state{closed: true, outcome: "stopped"}) {
		t.Errorf("A's run %+v", got)
	}
	if got := e.state(t, runB); got != (state{attention: true}) {
		t.Errorf("B's run %+v, want it as it was", got)
	}
	for _, req := range f.Asks() {
		if id := req.GetExecution().GetWorkflowId(); strings.Contains(id, b.String()) || strings.Contains(id, runB.String()) {
			t.Errorf("asked about %s", id)
		}
	}
}

// A suspended tenant's chain goes on: Book books the next check, and Check
// leaves the tenant's held run, which Temporal has as running, as it is.
func TestASuspendedTenantsChainGoesOn(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	run := e.stale(t, tenant)
	row := func() string {
		t.Helper()
		var s string
		if err := e.super.QueryRow(context.Background(), "SELECT to_jsonb(w)::text FROM workflow_ref w WHERE outbox_id = $1", run).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := row()
	if err := platformtest.SetTenantState(context.Background(), e.onboard, tenant, "suspended"); err != nil {
		t.Fatal(err)
	}

	c, f := e.checker(t, nil)
	acts := &runcheck.Activities{Pool: e.worker, Runs: c.Runs}
	var s testsuite.WorkflowTestSuite
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: workerguard.ContextWithTenant(context.Background(), tenant)})
	for _, act := range []func(context.Context) error{acts.Book, acts.Check} {
		env.RegisterActivity(act)
		if _, err := env.ExecuteActivity(act); err != nil {
			t.Fatal(err)
		}
	}

	var next int
	if err := e.super.QueryRow(context.Background(), `SELECT count(*) FROM outbox
		WHERE tenant_id = $1 AND kind = 'run.check' AND available_at > now() AND dead_at IS NULL`, tenant).Scan(&next); err != nil {
		t.Fatal(err)
	}
	if next != 1 {
		t.Errorf("%d checks booked, want 1", next)
	}
	if n := len(f.Asks()); n != 1 {
		t.Errorf("asked about %d runs, want the held one", n)
	}
	if after := row(); after != before {
		t.Errorf("the held run's row is\n%s\nwant it as it was\n%s", after, before)
	}
}

// CI-14 and E2-4: the flag is set once, keeps its time while the task goes on
// failing, survives a check with no answer, and goes when the run recovers,
// also when it has just begun a five-day wait.
func TestTheFlagComesAndGoes(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	run := e.stale(t, tenant)
	reply := onAttempt(6)
	c, _ := e.checker(t, answers{run: func() (*runchecktest.Response, error) { return reply() }})
	flagged := func() (at *time.Time) {
		t.Helper()
		if err := e.super.QueryRow(context.Background(), "SELECT needs_attention_at FROM workflow_ref WHERE outbox_id = $1", run).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1, Flagged: 1, NeedAttention: 1}) {
		t.Errorf("first check %+v", res)
	}
	first := flagged()
	reply = onAttempt(40)
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1, NeedAttention: 1}) {
		t.Errorf("second check %+v", res)
	}
	reply = fails(serviceerror.NewPermissionDenied("a reason", ""))
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1, NoAnswer: 1, NeedAttention: 1}) {
		t.Errorf("no answer %+v", res)
	}
	if at := flagged(); first == nil || at == nil || !at.Equal(*first) {
		t.Errorf("flagged at %v, then %v; want the first time kept", first, at)
	}
	e.set(t, run, "walk_scheduled_at = now(), wait_until = now() + interval '5 days'")
	reply = onAttempt(0)
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1, Cleared: 1}) {
		t.Errorf("recovered %+v", res)
	}
	if flagged() != nil {
		t.Error("the flag is still set")
	}
	if res := check(t, c, tenant); res != (runcheck.Result{}) {
		t.Errorf("waiting five days: %+v, want nothing asked", res)
	}
}

// Every run is reached over several pages, and one that Temporal refuses does
// not keep the others from being settled. A Temporal that answers nothing at
// all ends the check after three questions.
func TestPagesAndSilence(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	a := answers{}
	for i := range 7 {
		a[e.stale(t, tenant)] = says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED)
		if i == 0 {
			for run := range maps.Keys(a) {
				a[run] = fails(serviceerror.NewPermissionDenied("a reason", ""))
			}
		}
	}
	c, _ := e.checker(t, a)
	beats := 0
	c.Heartbeat = func() { beats++ }
	runcheck.SetPage(c, 2)
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 7, Closed: 6, NoAnswer: 1}) || beats != 7 {
		t.Errorf("result %+v with %d heartbeats, want 7 asked, 6 closed, 1 without an answer", res, beats)
	}

	quiet := e.newTenant(t)
	down := answers{}
	for range 5 {
		down[e.stale(t, quiet)] = fails(serviceerror.NewDeadlineExceeded("late"))
	}
	c, _ = e.checker(t, down)
	if res := check(t, c, quiet); res != (runcheck.Result{Asked: 3, NoAnswer: 3}) {
		t.Errorf("Temporal is silent: %+v, want 3 asked", res)
	}
}

// Rule 3 and 4: the log names the kind of error and never Temporal's text.
func TestTheLogHasNoRawAnswer(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	run := e.stale(t, tenant)
	c, _ := e.checker(t, answers{run: fails(serviceerror.NewPermissionDenied("secret-text", "secret-reason"))})
	var log bytes.Buffer
	c.Log = slog.New(slog.NewJSONHandler(&log, nil))
	check(t, c, tenant)
	if got := log.String(); !strings.Contains(got, `"reason":"PermissionDenied"`) || !strings.Contains(got, run.String()) || strings.Contains(got, "secret") {
		t.Errorf("log %s", got)
	}
}

// The check's part of ADR-024-E1 test 5: a user's stop as nava_app, the run's
// own close as nava_worker (their statements) and the check at the same moment. One of them wins, the row says what the
// winner wrote, and nobody waits for ever.
func TestStopFinishAndCheckAtOnce(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	wins := map[string]int{}
	for range 15 {
		run := e.stale(t, tenant)
		// The other two start when the check asks: it has read the run as open.
		gate := make(chan struct{})
		c, _ := e.checker(t, answers{run: func() (*runchecktest.Response, error) {
			close(gate)
			return answer(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), nil
		}})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var (
			wg  sync.WaitGroup
			mu  sync.Mutex
			who []string
		)
		race := func(name string, f func() (bool, error)) {
			wg.Go(func() {
				won, err := f()
				if err != nil {
					t.Errorf("%s: %v", name, err)
				}
				if won {
					mu.Lock()
					who = append(who, name)
					mu.Unlock()
				}
			})
		}
		closes := func(role string) func() (bool, error) {
			pool, outcome := e.app, "stopped"
			if role == "nava_worker" {
				pool, outcome = e.worker, "completed"
			}
			return func() (won bool, err error) {
				<-gate
				err = tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
					tag, err := tx.Exec(ctx, `UPDATE workflow_ref SET closed_at = now(), outcome = $3
						WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL`, tenant, run, outcome)
					won = tag.RowsAffected() == 1
					return err
				})
				return won, err
			}
		}
		race("stopped", closes("nava_app"))
		race("completed", closes("nava_worker"))
		race("failed", func() (bool, error) {
			res, err := c.Check(workerguard.ContextWithTenant(ctx, tenant))
			return res.Closed == 1, err
		})
		wg.Wait()
		cancel()
		if got := e.state(t, run); len(who) != 1 || got != (state{closed: true, outcome: who[0]}) {
			t.Fatalf("winners %v, row %+v; want one winner and its outcome", who, got)
		}
		wins[who[0]]++
	}
	t.Logf("wins: %v", wins)
}

// A run that closes while Temporal is being asked keeps its own outcome.
func TestARunThatClosesMeanwhileKeepsItsOutcome(t *testing.T) {
	e := migrated(t)
	for name, s := range map[string]enumspb.WorkflowExecutionStatus{
		"failed": enumspb.WORKFLOW_EXECUTION_STATUS_FAILED, "terminated": enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED} {
		tenant := e.newTenant(t)
		run := e.stale(t, tenant)
		c, _ := e.checker(t, answers{run: func() (*runchecktest.Response, error) {
			e.set(t, run, "closed_at = now(), outcome = 'completed'")
			return answer(s), nil
		}})
		if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1}) {
			t.Errorf("%s: result %+v, want nothing closed", name, res)
		}
		if got := e.state(t, run); got != (state{closed: true, outcome: "completed"}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
