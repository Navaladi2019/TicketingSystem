package claimcheck

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// These tests run a real SDK worker, with the guard, the converter and the
// tracing that production has, against the test frontend.

func withOptions(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Second,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: time.Millisecond, MaximumAttempts: 1},
	})
}

// twoTurns calls the activity "turn", sleeps, and calls it again with the first
// answer.
func twoTurns(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
	ctx = withOptions(ctx)
	var prompt, answer string
	if err := workflow.SideEffect(ctx, func(workflow.Context) any { return "side effect: " + secretText }).Get(&prompt); err != nil {
		return nil, err
	}
	if err := workflow.ExecuteActivity(ctx, "turn", prompt).Get(ctx, &answer); err != nil {
		return nil, err
	}
	if err := workflow.Sleep(ctx, time.Hour); err != nil {
		return nil, err
	}
	if err := workflow.ExecuteActivity(ctx, "turn", answer).Get(ctx, &answer); err != nil {
		return nil, err
	}
	if want := "answer to answer to side effect: " + secretText; answer != want {
		return nil, fmt.Errorf("got %q", answer)
	}
	return &AgentResult{RunID: in.RunID}, nil
}

func turn(_ context.Context, prompt string) (string, error) { return "answer to " + prompt, nil }

// agent registers wf as nava.agent, and act as its activity "turn".
func agent(wf, act any) func(worker.Worker) {
	return func(w worker.Worker) {
		w.RegisterWorkflowWithOptions(wf, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
		w.RegisterActivityWithOptions(act, activity.RegisterOptions{Name: "turn"})
	}
}

// begin starts wf for run on a new frontend and worker.
func (e *env) begin(run workerguard.AgentRun, wf, act any) *aitest.Frontend {
	e.t.Helper()
	f := aitest.NewFrontend(e.t)
	e.startWorker(f, agent(wf, act))
	f.Start(idOf(run), workerguard.AgentWorkflowType, run.Tenant.String(), plainOf(e.t, AgentInput{RunID: run.ID}))
	return f
}

// asleep is an agent that has had its first turn and sleeps. Its next workflow
// task replays from the start.
func (e *env) asleep(run workerguard.AgentRun) *aitest.Frontend {
	e.t.Helper()
	f := e.begin(run, twoTurns, turn)
	f.AwaitTimer()
	e.wantNoAlerts()
	e.store.take()
	return f
}

// setFirstResult replaces the first activity's result in the history.
func setFirstResult(t *testing.T, f *aitest.Frontend, p *commonpb.Payload) {
	f.Edit(func(events []*historypb.HistoryEvent) {
		for _, ev := range events {
			if a := ev.GetActivityTaskCompletedEventAttributes(); a != nil {
				a.Result = &commonpb.Payloads{Payloads: []*commonpb.Payload{p}}
				return
			}
		}
		t.Error("no completed activity")
	})
}

func (e *env) refOf(run workerguard.AgentRun, value string) *commonpb.Payload {
	e.t.Helper()
	p := plainOf(e.t, value)
	macs, _, _, err := e.store.store.save(context.Background(), run, e.keyOf(run), []text{{string(p.GetMetadata()["encoding"]), p.GetData()}})
	if err != nil || macs == nil {
		e.t.Fatalf("store: %v %v", macs, err)
	}
	ref, err := (workerguard.Claim{Tenant: run.Tenant, MAC: macs[0]}).Payload()
	if err != nil {
		e.t.Fatal(err)
	}
	return ref
}

func (e *env) wantNoText(f *aitest.Frontend) {
	e.t.Helper()
	for where, s := range map[string]string{"history": f.Dump(), "log": e.logs.String(), "spans": fmt.Sprintf("%+v", e.spans.GetSpans())} {
		if strings.Contains(s, "Smith") {
			e.t.Errorf("the %s holds the text:\n%s", where, s)
		}
		for run, k := range e.raw {
			for form, enc := range map[string]string{"raw": string(k), "hex": hex.EncodeToString(k), "HEX": strings.ToUpper(hex.EncodeToString(k)), "base64": base64.StdEncoding.EncodeToString(k), "base64url": base64.RawURLEncoding.EncodeToString(k), "slice": strings.Trim(fmt.Sprintf("%d", k), "[]")} {
				if strings.Contains(s, enc) {
					e.t.Errorf("the %s holds the key of run %s as %s", where, run.ID, form)
				}
			}
		}
	}
}

// wantFailClosed: the workflow task fails, with an alert for why and no other,
// no text goes out, and the execution stays open.
func (e *env) wantFailClosed(f *aitest.Frontend, why reason) {
	e.t.Helper()
	failure := f.AwaitTaskFailures(2) // the task is retried, not the workflow closed
	if got := failure.GetMessage(); got != opaqueText() {
		e.t.Errorf("the failed task records %q", got)
	}
	e.wantAlert(why)
	e.wantNoText(f)
	if isClosed(f) {
		e.t.Errorf("the workflow closed; history:\n%s", f.Dump())
	}
	if n := e.metric(QuietEndsMetric); len(n) != 0 {
		e.t.Errorf("quiet ends counted: %v", n)
	}
}

func opaqueText() string {
	return plainFailures().ErrorToFailure(workerguard.Opaque(false)).GetMessage()
}

func isClosed(f *aitest.Frontend) bool {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return f.Closed
}

func (e *env) wantQuietEnd(f *aitest.Frontend) {
	e.t.Helper()
	last := f.AwaitClose()
	if last.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED {
		e.t.Errorf("the workflow ended with %s", last)
	}
	if ps := last.GetWorkflowExecutionCompletedEventAttributes().GetResult().GetPayloads(); len(ps) > 0 && !workerguard.IsEmptyPayload(ps[0]) {
		e.t.Errorf("a quiet end has the result %v", ps)
	}
	e.wantNoAlerts()
	if n := f.FailedTasks(); n != 0 {
		e.t.Errorf("%d workflow tasks failed", n)
	}
	if got := e.metric(QuietEndsMetric); got["workflow"] != 1 || len(got) != 1 {
		e.t.Errorf("quiet ends %v, want one in the workflow", got)
	}
}

// references are the claims in a history, and the plain payloads.
func references(t *testing.T, h []*historypb.HistoryEvent) (claims []workerguard.Claim, marks int) {
	t.Helper()
	add := func(ps *commonpb.Payloads) {
		for _, p := range ps.GetPayloads() {
			if c, err := workerguard.ParseClaim(p); err == nil {
				claims = append(claims, c)
			}
			if workerguard.IsClaimMark(p) {
				marks++
			}
		}
	}
	for _, e := range h {
		add(e.GetWorkflowExecutionStartedEventAttributes().GetInput())
		add(e.GetActivityTaskScheduledEventAttributes().GetInput())
		add(e.GetActivityTaskCompletedEventAttributes().GetResult())
		add(e.GetWorkflowExecutionContinuedAsNewEventAttributes().GetInput())
		add(e.GetWorkflowExecutionCompletedEventAttributes().GetResult())
		for _, d := range e.GetMarkerRecordedEventAttributes().GetDetails() {
			add(d)
		}
	}
	return claims, marks
}

func TestAgentRunKeepsTextsOutOfTheHistory(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.begin(run, twoTurns, turn)
	f.AwaitTimer()

	// The first execution stored every text that it references.
	claims, marks := references(t, f.History())
	if len(claims) != 3 || marks != 0 { // side effect, argument, result
		t.Fatalf("%d references and %d marks, want 3 and 0:\n%s", len(claims), marks, f.Dump())
	}
	e.mem.mu.Lock()
	for _, c := range claims {
		if _, ok := e.mem.texts[run][c.MAC]; !ok {
			t.Errorf("reference %x has no text", c.MAC)
		}
	}
	e.mem.mu.Unlock()
	if n := e.mem.rows(run); n != 2 { // the argument is the side effect's text
		t.Errorf("%d rows, want 2", n)
	}

	// A replay of everything up to here stores nothing again: the next task
	// stores the one new argument, and the activity its result.
	e.store.take()
	before := f.History()
	f.FireTimers()
	if last := f.AwaitClose(); last.GetWorkflowExecutionCompletedEventAttributes() == nil {
		t.Fatalf("ended with %s", last)
	}
	if got := e.store.take(); got.saves != 2 {
		t.Errorf("%d saves after the replay, want 2: %+v", got.saves, got)
	}
	after := f.History()
	for i := range before {
		if before[i].String() != after[i].String() {
			t.Errorf("event %d changed", i+1)
		}
	}
	var res AgentResult
	if err := workerguard.DecodePlainAgentBody(after[len(after)-1].GetWorkflowExecutionCompletedEventAttributes().GetResult().GetPayloads()[0], &res); err != nil || res.RunID != run.ID {
		t.Errorf("result %v %v", res, err)
	}
	e.wantNoAlerts()
	e.wantNoText(f)
	if len(e.spans.GetSpans()) == 0 {
		t.Error("no spans were recorded, so the check of them proves nothing")
	}
	if n := e.metric(QuietEndsMetric); len(n) != 0 {
		t.Errorf("quiet ends %v", n)
	}
}

// A pure replay: a history that ends in its last command, on a store that
// counts.
func TestReplayStoresNothingAndReadsTheKeyOnce(t *testing.T) {
	e := newEnv(t, newMemory())
	f := e.asleep(e.newRun(tenantA))
	// A signal nobody waits for gives a task that only replays.
	e.store.take()
	f.Mu.Lock()
	f.ScheduleTask()
	f.Mu.Unlock()
	f.Await("replayed task", func() bool { return !f.TaskDue && f.Started == 0 })
	got := e.store.take()
	if got.saves != 0 {
		t.Errorf("a replay attempted %d writes", got.saves)
	}
	if got.loads != 1 || got.keyReads != 1 || got.alls != 1 {
		t.Errorf("a replay made the reads %+v, want one, of all texts and the key", got)
	}
	e.wantNoAlerts()

	// An activity reads the key once with its argument, and once to store its
	// result; the workflow task reads it once, for the replay.
	f.FireTimers()
	f.AwaitClose()
	if got := e.store.take(); got.keyReads > 5 {
		t.Errorf("two workflow tasks and an activity read the key %d times: %+v", got.keyReads, got)
	}
}

func TestSameTextInTwoRunsHasTwoReferences(t *testing.T) {
	e := newEnv(t, newMemory())
	a, b := e.newRun(tenantA), e.newRun(tenantA)
	if p, q := e.refOf(a, secretText), e.refOf(b, secretText); string(p.GetData()) == string(q.GetData()) {
		t.Errorf("both references are %s", p.GetData())
	}
	if p, q := e.refOf(a, secretText), e.refOf(a, secretText); string(p.GetData()) != string(q.GetData()) {
		t.Error("the same text of one run has two references")
	}
}

// ADR-024-E1 test 3: a run that has ended, its texts or key purged.
func TestEndedRunEndsQuietly(t *testing.T) {
	for name, purge := range map[string]func(*memory, workerguard.AgentRun){
		"all texts":         func(m *memory, r workerguard.AgentRun) { m.purge(r, false) },
		"one text":          func(m *memory, r workerguard.AgentRun) { m.drop(r, "answer to") },
		"the texts and key": func(m *memory, r workerguard.AgentRun) { m.purge(r, true) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantA)
			f := e.asleep(run)
			e.mem.setState(run, RunHasEnded)
			purge(e.mem, run)
			f.FireTimers()
			e.wantQuietEnd(f)
			e.wantNoText(f)
		})
	}
}

// An ended run that still has its texts goes on, until TICK-1354's check stops
// it: only a missing text is this package's to notice.
func TestEndedRunWithTextsStillReads(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.asleep(run)
	e.mem.setState(run, RunHasEnded)
	f.FireTimers()
	f.AwaitClose()
	e.wantNoAlerts()
}

type carried struct{ Summary string }

func withCarry(ctx workflow.Context, in AgentInput, c *carried) (*AgentResult, error) {
	if c == nil {
		return nil, workflow.NewContinueAsNewError(ctx, workerguard.AgentWorkflowType, in, &carried{"summary: " + secretText})
	}
	if c.Summary != "summary: "+secretText {
		return nil, errors.New("wrong summary")
	}
	return &AgentResult{RunID: in.RunID}, nil
}

// continued runs withCarry's first run, and returns the second one's input.
func (e *env) continued(run workerguard.AgentRun) (*aitest.Frontend, []*commonpb.Payload) {
	e.t.Helper()
	f := aitest.NewFrontend(e.t)
	e.startWorker(f, agent(withCarry, turn))
	f.Start(idOf(run), workerguard.AgentWorkflowType, run.Tenant.String(), plainOf(e.t, AgentInput{RunID: run.ID}), plainOf(e.t, nil))
	a := f.AwaitClose().GetWorkflowExecutionContinuedAsNewEventAttributes()
	if a == nil {
		e.t.Fatalf("no continue-as-new:\n%s", f.Dump())
	}
	e.wantNoAlerts()
	e.wantNoText(f)
	return f, a.GetInput().GetPayloads()
}

func TestContinueAsNew(t *testing.T) {
	start := func(e *env, f *aitest.Frontend, run workerguard.AgentRun, in []*commonpb.Payload) {
		f.Start(idOf(run), workerguard.AgentWorkflowType, run.Tenant.String(), in...)
	}
	t.Run("the next run reads what it was given", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		f, in := e.continued(run)
		start(e, f, run, in)
		if last := f.AwaitClose(); last.GetWorkflowExecutionCompletedEventAttributes() == nil {
			t.Errorf("ended with %s", last)
		}
		e.wantNoAlerts()
	})
	// The input is decoded before any interceptor runs, so the error closes the
	// workflow, at once and without a retry.
	t.Run("ended and purged", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		f, in := e.continued(run)
		e.mem.setState(run, RunHasEnded)
		e.mem.purge(run, true)
		start(e, f, run, in)
		last := f.AwaitClose()
		if got := last.GetWorkflowExecutionFailedEventAttributes().GetFailure(); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeRunClosed {
			t.Errorf("ended with %s", last)
		}
		e.wantNoAlerts()
		if n := f.FailedTasks(); n != 0 {
			t.Errorf("%d failed tasks", n)
		}
		if got := e.metric(QuietEndsMetric); got["input"] != 1 || len(got) != 1 {
			t.Errorf("quiet ends %v, want one at the input", got)
		}
	})
	t.Run("open and missing", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		f, in := e.continued(run)
		e.mem.purge(run, false)
		start(e, f, run, in)
		e.wantFailClosed(f, reasonMissing)
	})
	// Another tenant's reference as a child's input.
	t.Run("a reference of another tenant", func(t *testing.T) {
		e := newEnv(t, newMemory())
		_, in := e.continued(e.newRun(tenantA))
		b := e.newRun(tenantB)
		f := aitest.NewFrontend(t)
		e.startWorker(f, agent(withCarry, turn))
		start(e, f, b, []*commonpb.Payload{plainOf(t, AgentInput{RunID: b.ID}), in[1]})
		e.wantFailClosed(f, reasonRefTenant)
	})
	t.Run("another run's input", func(t *testing.T) {
		e := newEnv(t, newMemory())
		a, other := e.newRun(tenantA), e.newRun(tenantA)
		f := aitest.NewFrontend(t)
		e.startWorker(f, agent(withCarry, turn))
		start(e, f, a, []*commonpb.Payload{plainOf(t, AgentInput{RunID: other.ID}), plainOf(t, nil)})
		e.wantFailClosed(f, reasonPlain)
	})
}

// ADR-012-E6 test 14: a continue-as-new built in a replay, before a wait, and
// returned after it.
func TestContinueAsNewBuiltBeforeAWait(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.begin(run, func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
		next := workflow.NewContinueAsNewError(ctx, workerguard.AgentWorkflowType, in, secretText)
		if err := workflow.Sleep(ctx, time.Hour); err != nil {
			return nil, err
		}
		return nil, next
	}, turn)
	f.AwaitTimer()
	f.FireTimers()
	// The guard denies it as it does any other command: the workflow fails.
	if got := f.AwaitClose().GetWorkflowExecutionFailedEventAttributes().GetFailure(); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeOpaque {
		t.Errorf("got %s", got)
	}
	if len(e.alerts()) == 0 {
		t.Error("no alert")
	}
	if _, marks := references(t, f.History()); marks != 0 {
		t.Errorf("a mark in the history:\n%s", f.Dump())
	}
	e.wantNoText(f)
}

// ADR-024-E1 test 4, and ADR-012-E6 tests 8, 9 and 15: everything here fails
// closed with an alert.
func TestReadsFailClosed(t *testing.T) {
	otherRun := func(e *env, _ workerguard.AgentRun, f *aitest.Frontend) {
		setFirstResult(e.t, f, e.refOf(e.newRun(tenantA), "of another run: "+secretText))
	}
	otherTenant := func(e *env, _ workerguard.AgentRun, f *aitest.Frontend) {
		setFirstResult(e.t, f, e.refOf(e.newRun(tenantB), "of tenant B: "+secretText))
	}
	// The same as the first thing that the workflow reads.
	otherTenantFirst := func(e *env, _ workerguard.AgentRun, f *aitest.Frontend) {
		p := e.refOf(e.newRun(tenantB), "of tenant B: "+secretText)
		f.Edit(func(events []*historypb.HistoryEvent) {
			for _, ev := range events {
				if m := ev.GetMarkerRecordedEventAttributes(); m != nil {
					m.Details["data"].Payloads[0] = p
				}
			}
		})
	}
	tamper := func(e *env, run workerguard.AgentRun, _ *aitest.Frontend) {
		e.mem.mu.Lock()
		defer e.mem.mu.Unlock()
		for k, v := range e.mem.texts[run] {
			v.bytes = []byte(`"tampered Smith"`)
			e.mem.texts[run][k] = v
		}
	}
	set := func(p func(*env, workerguard.AgentRun) *commonpb.Payload) func(*env, workerguard.AgentRun, *aitest.Frontend) {
		return func(e *env, run workerguard.AgentRun, f *aitest.Frontend) { setFirstResult(e.t, f, p(e, run)) }
	}
	ended := func(change func(*env, workerguard.AgentRun, *aitest.Frontend)) func(*env, workerguard.AgentRun, *aitest.Frontend) {
		return func(e *env, run workerguard.AgentRun, f *aitest.Frontend) {
			change(e, run, f)
			e.mem.setState(run, RunHasEnded)
		}
	}
	for name, c := range map[string]struct {
		change func(*env, workerguard.AgentRun, *aitest.Frontend)
		why    reason
	}{
		"text missing, run open": {func(e *env, r workerguard.AgentRun, _ *aitest.Frontend) { e.mem.purge(r, false) }, reasonMissing},
		"text missing, a sibling has ended": {func(e *env, r workerguard.AgentRun, _ *aitest.Frontend) {
			e.mem.setState(e.newRun(tenantA), RunHasEnded)
			e.mem.purge(r, false)
		}, reasonMissing},
		"key missing, run open": {func(e *env, r workerguard.AgentRun, _ *aitest.Frontend) { e.mem.purge(r, true) }, reasonMissing},
		"no agent_run row": {func(e *env, r workerguard.AgentRun, _ *aitest.Frontend) {
			e.mem.purge(r, true)
			e.mem.setState(r, RunMissing)
		}, reasonMissing},
		"database down":                 {func(e *env, _ workerguard.AgentRun, _ *aitest.Frontend) { e.store.set(true, 0) }, reasonStore},
		"text tampered with":            {tamper, reasonMAC},
		"text tampered with, run ended": {ended(tamper), reasonMAC},
		"another run of the tenant":     {otherRun, reasonMissing},
		"another tenant":                {otherTenant, reasonRefTenant},
		"another tenant, run ended":     {ended(otherTenant), reasonRefTenant},
		"another tenant, run ended, key and texts gone": {ended(func(e *env, r workerguard.AgentRun, f *aitest.Frontend) {
			otherTenantFirst(e, r, f)
			e.mem.purge(r, true)
		}), reasonRefTenant},
		"not a reference": {ended(set(func(*env, workerguard.AgentRun) *commonpb.Payload {
			return &commonpb.Payload{Metadata: map[string][]byte{"encoding": []byte(workerguard.ClaimEncoding)}, Data: []byte(`{"tenant":"x"}`)}
		})), reasonShape},
		"a reference with one more field": {ended(set(func(e *env, r workerguard.AgentRun) *commonpb.Payload {
			p := e.refOf(r, "x")
			p.Data = append(p.Data[:len(p.Data)-1], `,"x":1}`...)
			return p
		})), reasonShape},
		"a mark":             {set(func(*env, workerguard.AgentRun) *commonpb.Payload { return workerguard.ClaimMark() }), reasonMark},
		"a plain text":       {set(func(*env, workerguard.AgentRun) *commonpb.Payload { return plainOf(t, "plain") }), reasonPlain},
		"a plain agent body": {set(func(_ *env, r workerguard.AgentRun) *commonpb.Payload { return plainOf(t, AgentInput{RunID: r.ID}) }), reasonPlain},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantA)
			f := e.asleep(run)
			c.change(e, run, f)
			f.FireTimers()
			e.wantFailClosed(f, c.why)
		})
	}
	// The run has ended, so a reference that has no row is a quiet end, and no
	// bytes come back.
	t.Run("another run of the tenant, run ended", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		f := e.asleep(run)
		ended(otherRun)(e, run, f)
		f.FireTimers()
		e.wantQuietEnd(f)
		e.wantNoText(f)
	})
}

// A whole history of tenant A's agent, replayed under tenant B's id and header.
func TestHistoryOfAnotherTenant(t *testing.T) {
	e := newEnv(t, newMemory())
	a, b := e.newRun(tenantA), e.newRun(tenantB)
	h := e.asleep(a).History()
	hdr := plainOf(t, tenantB.String())
	for _, ev := range h {
		if s := ev.GetWorkflowExecutionStartedEventAttributes(); s != nil {
			s.WorkflowId = idOf(b)
			s.Header.Fields[workerguard.TenantHeader] = hdr
			s.Input = &commonpb.Payloads{Payloads: []*commonpb.Payload{plainOf(t, AgentInput{RunID: b.ID})}}
		}
	}
	f := aitest.NewFrontend(t)
	e.startWorker(f, agent(twoTurns, turn))
	f.Resume(idOf(b), workerguard.AgentWorkflowType, h)
	e.wantFailClosed(f, reasonRefTenant)
	if got := e.store.take(); got.loads+got.saves != 0 {
		t.Errorf("the store was asked: %+v", got)
	}
}

// ADR-012-E6 test 16: the header says A, the workflow id B.
func TestHeaderOfAnotherTenant(t *testing.T) {
	for name, header := range map[string]string{"tenant A": tenantA.String(), "missing": ""} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantB)
			f := aitest.NewFrontend(t)
			e.startWorker(f, agent(twoTurns, turn))
			f.Start(idOf(run), workerguard.AgentWorkflowType, header, plainOf(t, AgentInput{RunID: run.ID}))
			f.AwaitTaskFailures(1)
			if len(e.alerts()) == 0 {
				t.Error("no alert")
			}
			if got := e.store.take(); got != (counts{}) {
				t.Errorf("the store was asked: %+v", got)
			}
		})
	}
}

// ADR-012-E6 test 8: writes.
func TestWritesWithoutAKey(t *testing.T) {
	t.Run("workflow, run open", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		e.mem.purge(run, true)
		e.wantFailClosed(e.begin(run, twoTurns, turn), reasonMissing)
	})
	t.Run("workflow, run ended", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		e.mem.purge(run, true)
		e.mem.setState(run, RunHasEnded)
		f := e.begin(run, twoTurns, turn)
		e.wantQuietEnd(f)
		for _, ev := range f.History() {
			if ev.GetActivityTaskScheduledEventAttributes() != nil {
				t.Error("an activity was scheduled")
			}
		}
	})
	// The key goes while the activity runs.
	purging := func(e *env, run workerguard.AgentRun, state RunState, fail error) any {
		return func(context.Context, string) (string, error) {
			e.mem.purge(run, true)
			e.mem.setState(run, state)
			return "answer: " + secretText, fail
		}
	}
	for name, fail := range map[string]error{"result": nil, "error": errors.New("error: " + secretText)} {
		t.Run("activity "+name+", run ended", func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantA)
			f := e.begin(run, twoTurns, purging(e, run, RunHasEnded, fail))
			f.AwaitClose()
			e.wantNoText(f)
			// The workflow hears nava.RunClosed at once, and ends.
			e.wantQuietEnd(f)
			if got := activityFailure(t, f); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeRunClosed || !got.GetApplicationFailureInfo().GetNonRetryable() {
				t.Errorf("the activity failed with %s", got)
			}
		})
		t.Run("activity "+name+", run open", func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantA)
			f := e.begin(run, twoTurns, purging(e, run, RunOpen, fail))
			f.Await("failed activity", func() bool { return hasActivityFailure(f.Events) })
			if got := activityFailure(t, f); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeOpaque {
				t.Errorf("the activity failed with %s", got)
			}
			e.wantAlert(reasonMissing)
			e.wantNoText(f)
		})
	}
}

// The wait for the deadlock detector's limit: a second is what it allows.
func TestSlowStoreIsNoDeadlock(t *testing.T) {
	e := newEnv(t, newMemory())
	e.store.set(false, 1200*time.Millisecond)
	f := e.begin(e.newRun(tenantA), twoTurns, turn)
	f.AwaitTimer()
	f.FireTimers()
	f.AwaitClose()
	if n := f.FailedTasks(); n != 0 {
		t.Errorf("%d tasks failed:\n%s", n, f.Dump())
	}
	e.wantNoAlerts()
}

// A library that recovers a refusal's panic doesn't get away with it.
func TestRecoveredRefusalStillFailsTheTask(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.begin(run, func(ctx workflow.Context, in AgentInput) (_ *AgentResult, err error) {
		func() {
			defer func() { _ = recover() }()
			_ = workflow.ExecuteActivity(withOptions(ctx), "turn", func() {}).Get(ctx, nil) // not encodable
		}()
		return &AgentResult{RunID: in.RunID}, nil
	}, turn)
	e.wantFailClosed(f, reasonCodec)
}

// ADR-012-E4: a tool call whose argument's name is the text.
func TestTextInAFieldName(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.begin(run, func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
		args := map[string]string{"customer_smith_is_bankrupt": uuid.NewString()}
		var out map[string]string
		return &AgentResult{RunID: in.RunID}, workflow.ExecuteActivity(withOptions(ctx), "turn", args).Get(ctx, &out)
	}, func(_ context.Context, m map[string]string) (map[string]string, error) { return m, nil })
	if last := f.AwaitClose(); last.GetWorkflowExecutionCompletedEventAttributes() == nil {
		t.Fatalf("ended with %s", last)
	}
	if strings.Contains(f.Dump(), "customer_smith") || !e.mem.holds(run, "customer_smith_is_bankrupt") {
		t.Errorf("the field name is in the history, or not in the store:\n%s", f.Dump())
	}
	e.wantNoAlerts()
}

// Plain bodies read into something else, or with more in them.
func TestPlainBodiesAreStrict(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	body := func(s string) *commonpb.Payload {
		return &commonpb.Payload{Metadata: map[string][]byte{"encoding": []byte("json/plain")}, Data: []byte(s)}
	}
	good := fmt.Sprintf(`{"run_id":"%s"}`, run.ID)
	for name, c := range map[string]struct {
		p   *commonpb.Payload
		ptr any
		ok  bool
	}{
		"input":             {body(good), new(AgentInput), true},
		"null":              {body("null"), new(AgentInput), true},
		"another field":     {body(strings.TrimSuffix(good, "}") + `,"x":1}`), new(AgentInput), false},
		"into any":          {body(good), new(any), false},
		"another type":      {body(`{"name":"Smith"}`), new(struct{ Name string }), false},
		"another run's":     {body(fmt.Sprintf(`{"run_id":"%s"}`, uuid.New())), new(AgentInput), false},
		"another encoding":  {&commonpb.Payload{Metadata: map[string][]byte{"encoding": []byte("binary/plain")}, Data: []byte(good)}, new(AgentInput), false},
		"text in the entry": {&commonpb.Payload{Metadata: map[string][]byte{"encoding": []byte("json/plain"), "x": []byte("Smith")}, Data: []byte(good)}, new(AgentInput), false},
	} {
		t.Run(name, func(t *testing.T) {
			s := e.c.newScope(t.Context(), idOf(run), tenantA, true)
			if err := s.decode([]*commonpb.Payload{c.p}, []any{c.ptr}); (err == nil) != c.ok {
				t.Errorf("got %v, want ok %t", err, c.ok)
			}
		})
	}
	e.wantAlert(reasonPlain)
}

func TestForeignRawValues(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	s := e.c.newScope(t.Context(), idOf(run), tenantA, true)
	for name, c := range map[string]struct {
		p  *commonpb.Payload
		ok bool
	}{
		"own reference": {e.refOf(run, secretText), true},
		"nil":           {plainOf(t, nil), true},
		"tenant B":      {e.refOf(e.newRun(tenantB), secretText), false},
		"plain":         {plainOf(t, secretText), false},
		"mark":          {workerguard.ClaimMark(), false},
	} {
		if _, err := s.encode([]any{converter.NewRawValue(c.p)}); (err == nil) != c.ok {
			t.Errorf("%s: got %v, want ok %t", name, err, c.ok)
		}
	}
	e.wantAlert(reasonRawValue)
}

// signalled receives one signal, without the guard in front, which would
// refuse it first.
func signalled(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
	var s string
	workflow.GetSignalChannel(ctx, "wake").Receive(ctx, &s)
	if s != secretText {
		return nil, errors.New("wrong signal")
	}
	return &AgentResult{RunID: in.RunID}, nil
}

func TestSignals(t *testing.T) {
	begin := func(e *env, run workerguard.AgentRun) *aitest.Frontend {
		f := aitest.NewFrontend(t)
		wo := WorkerOptions(worker.Options{WorkerStopTimeout: time.Second}, e.guard, &shim{c: e.c})
		wo.Interceptors = wo.Interceptors[len(wo.Interceptors)-1:]
		e.startWorkerWith(f, wo, agent(signalled, turn))
		f.Start(idOf(run), workerguard.AgentWorkflowType, run.Tenant.String(), plainOf(t, AgentInput{RunID: run.ID}))
		return f
	}
	t.Run("own reference", func(t *testing.T) {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantB)
		f := begin(e, run)
		f.Signal("wake", tenantB.String(), e.refOf(run, secretText))
		if last := f.AwaitClose(); last.GetWorkflowExecutionCompletedEventAttributes() == nil {
			t.Errorf("ended with %s", last)
		}
		e.wantNoAlerts()
	})
	t.Run("tenant A's reference", func(t *testing.T) {
		e := newEnv(t, newMemory())
		f := begin(e, e.newRun(tenantB))
		f.Signal("wake", tenantB.String(), e.refOf(e.newRun(tenantA), secretText))
		e.wantFailClosed(f, reasonRefTenant)
	})
}

func hasActivityFailure(events []*historypb.HistoryEvent) bool {
	for _, ev := range events {
		if ev.GetActivityTaskFailedEventAttributes() != nil {
			return true
		}
	}
	return false
}
