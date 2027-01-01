package interp_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// aiFixture has one AI step, "ai", each of whose ways out leads to a step of its
// own, then the signal step "later".
func aiFixture(t *testing.T) fixture {
	t.Helper()
	body := []byte(`{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"ai","steps":[
{"key":"ai","type":"agent","agent":{"key":"triage","version":1},"apply":{"actions":["triage"]},"next":"by_next","on_rejected":"by_rejected","on_timeout":"by_timeout","on_error":"by_error"},
{"key":"by_next","type":"wait_signal","name":"later","timeout":"P1D","next":"end","on_timeout":"end"},
{"key":"by_rejected","type":"timer","duration":"PT1S","next":"end"},{"key":"by_timeout","type":"timer","duration":"PT1S","next":"end"},
{"key":"by_error","type":"timer","duration":"PT1S","next":"end"},{"key":"end","type":"end"}]}`)
	d, err := def.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := def.AssignStepIDs(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{def: body, ids: raw, stepIDs: ids}
}

// agentRows is interp.Agents over one agent's row in memory.
type agentRows struct {
	mu        sync.Mutex
	id        uuid.UUID
	exit      workerguard.Exit // set once the agent has ended
	createErr error
	stopped   bool // the run and its agent
	creates   int
	looks     int
	ends      int
	steps     []uuid.UUID
}

func (a *agentRows) end(exit workerguard.Exit) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.exit == "" {
		a.exit = exit
	}
}

func (a *agentRows) Create(_ context.Context, _ string, step uuid.UUID, s *def.Step) (uuid.UUID, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.creates++
	a.steps = append(a.steps, step)
	switch {
	case s.Key != "ai":
		return uuid.Nil, errors.New("another step")
	case a.createErr != nil:
		return uuid.Nil, a.createErr
	case a.stopped || a.exit != "":
		return uuid.Nil, workerguard.RunClosed()
	}
	return a.id, nil
}

func (a *agentRows) Outcome(context.Context, string, uuid.UUID) (workerguard.Exit, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.looks++
	switch {
	case a.stopped:
		return "", workerguard.RunClosed()
	case a.exit == "":
		return "", interp.ErrAgentOpen
	}
	return a.exit, nil
}

func (a *agentRows) End(context.Context, string, uuid.UUID) (workerguard.Exit, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ends++
	if a.stopped {
		return "", workerguard.RunClosed()
	}
	if a.exit == "" {
		a.exit = workerguard.ExitOnError
	}
	return a.exit, nil
}

// children sees every child the interpreter starts. refuse, if set, is the
// server's answer instead of a start.
type children struct {
	interceptor.WorkerInterceptorBase
	refuse  error
	options []workflow.ChildWorkflowOptions
	types   []string
}

func (c *children) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &childrenIn{WorkflowInboundInterceptorBase: interceptor.WorkflowInboundInterceptorBase{Next: next}, c: c}
}

type childrenIn struct {
	interceptor.WorkflowInboundInterceptorBase
	c *children
}

func (i *childrenIn) Init(out interceptor.WorkflowOutboundInterceptor) error {
	return i.Next.Init(&childrenOut{WorkflowOutboundInterceptorBase: interceptor.WorkflowOutboundInterceptorBase{Next: out}, c: i.c})
}

type childrenOut struct {
	interceptor.WorkflowOutboundInterceptorBase
	c *children
}

func (o *childrenOut) ExecuteChildWorkflow(ctx workflow.Context, name string, args ...any) workflow.ChildWorkflowFuture {
	o.c.options = append(o.c.options, workflow.GetChildWorkflowOptions(ctx))
	o.c.types = append(o.c.types, name)
	if o.c.refuse == nil {
		return o.Next.ExecuteChildWorkflow(ctx, name, args...)
	}
	f, s := workflow.NewFuture(ctx)
	s.SetError(o.c.refuse)
	return refusedChild{f}
}

type refusedChild struct{ workflow.Future }

func (r refusedChild) GetChildWorkflowExecution() workflow.Future { return r.Future }
func (r refusedChild) SignalChildWorkflow(workflow.Context, string, any) workflow.Future {
	return r.Future
}

// aiRun is a run of aiFixture with its agent's row and a stand-in for the
// agent's workflow.
type aiRun struct {
	*harness
	f        fixture
	rows     *agentRows
	children *children
	version  uuid.UUID
	record   uuid.UUID
}

func newAIRun(t *testing.T, agent func(ctx workflow.Context, rows *agentRows) error, opts ...harnessOption) *aiRun {
	t.Helper()
	r := &aiRun{f: aiFixture(t), rows: &agentRows{id: uuid.New()}, children: &children{}, version: uuid.New(), record: uuid.New()}
	r.harness = newHarness(t, tenantA, append(opts, func(c *harnessConfig) { c.agents, c.child = r.rows, r.children })...)
	r.install(tenantA, r.version, r.f)
	r.putRecord(tenantA, r.record, map[string]any{"priority": "high"})
	r.env.RegisterWorkflowWithOptions(func(ctx workflow.Context, in workerguard.AgentInput) (*workerguard.AgentResult, error) {
		if in.RunID != r.rows.id {
			return nil, errors.New("another agent")
		}
		if err := agent(ctx, r.rows); err != nil {
			return nil, err
		}
		return &workerguard.AgentResult{RunID: in.RunID}, nil
	}, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
	return r
}

// left checks that the run left the AI step once, by exit.
func (r *aiRun) left(exit workerguard.Exit) {
	r.t.Helper()
	to := map[workerguard.Exit]string{workerguard.ExitNext: "by_next", workerguard.ExitOnRejected: "by_rejected",
		workerguard.ExitOnTimeout: "by_timeout", workerguard.ExitOnError: "by_error"}[exit]
	ai, n := r.f.id(r.t, "ai"), 0
	for _, ref := range r.nextRefs() {
		if ref.From == nil || *ref.From != ai {
			continue
		}
		n++
		if ref.Step != r.f.id(r.t, to) || ref.FromExit == nil || *ref.FromExit != workerguard.ExitID(exit) {
			r.t.Errorf("the run went on at %s by %v, want %s", ref.Step, ref.FromExit, to)
		}
	}
	if n != 1 {
		r.t.Errorf("the run left the AI step %d times, want 1", n)
	}
}

func (r *aiRun) completes() {
	r.t.Helper()
	r.start(r.version, r.record)
	if !r.env.IsWorkflowCompleted() {
		r.t.Fatal("the run did not complete")
	}
	if err := r.env.GetWorkflowError(); err != nil {
		r.t.Fatal(err)
	}
}

// E4-3, ADR-012-A3 P1 and P9: the run waits for the agent, and then leaves by
// the way out in the agent's row, whatever the agent's workflow returned.
func TestAIStepLeavesByTheAgentsExit(t *testing.T) {
	for _, exit := range []workerguard.Exit{workerguard.ExitNext, workerguard.ExitOnRejected, workerguard.ExitOnTimeout, workerguard.ExitOnError} {
		t.Run(string(exit), func(t *testing.T) {
			r := newAIRun(t, func(ctx workflow.Context, rows *agentRows) error {
				if err := workflow.Sleep(ctx, 48*time.Hour); err != nil {
					return err
				}
				rows.end(exit)
				return nil
			})
			r.completes()
			r.left(exit)
			if !slices.Equal(r.rows.steps, []uuid.UUID{r.f.id(t, "ai")}) || r.rows.looks != 0 {
				t.Errorf("created for %v, looked %d times; want the AI step once, and no polling", r.rows.steps, r.rows.looks)
			}
			o := r.children.options[0]
			if len(r.children.options) != 1 || r.children.types[0] != workerguard.AgentWorkflowType ||
				o.WorkflowID != workerguard.WorkflowID(tenantA, workerguard.AgentWorkflowType, r.rows.id) ||
				o.TaskQueue != workerguard.AgentTaskQueue || o.WorkflowTaskTimeout != 60*time.Second ||
				o.ParentClosePolicy != enumspb.PARENT_CLOSE_POLICY_ABANDON || o.WorkflowIDReusePolicy != enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE {
				t.Errorf("child %v with %+v", r.children.types, o)
			}
		})
	}
}

// The agent's workflow dies, or can't start, without ending its rows: the parent
// ends the agent as failed and nothing waits for ever.
func TestAIStepEndsAnAgentThatCannot(t *testing.T) {
	dies := func(workflow.Context, *agentRows) error {
		return temporal.NewNonRetryableApplicationError("gone", "test", nil)
	}
	for name, refuse := range map[string]error{"died": nil, "not started": errors.New("namespace not found")} {
		t.Run(name, func(t *testing.T) {
			r := newAIRun(t, dies)
			r.children.refuse = refuse
			r.completes()
			r.left(workerguard.ExitOnError)
			if r.rows.ends != 1 {
				t.Errorf("EndAgent ran %d times, want 1", r.rows.ends)
			}
		})
	}
}

// No agent can run: on_error, and no child.
func TestAIStepWithNoAgent(t *testing.T) {
	r := newAIRun(t, nil)
	r.rows.createErr = interp.ErrAgentCantStart
	r.completes()
	r.left(workerguard.ExitOnError)
	if len(r.children.options) != 0 || r.rows.creates != 1 {
		t.Errorf("%d children after %d creates, want 0 after 1", len(r.children.options), r.rows.creates)
	}
}

// A run that a stop has closed doesn't go on, and the stopped agent's empty
// result isn't a success (ADR-024-E1, test 3).
func TestAIStepOfAStoppedRun(t *testing.T) {
	for name, stop := range map[string]func(*aiRun){
		"before the agent": func(r *aiRun) { r.rows.stopped = true },
		"with the agent":   func(*aiRun) {},
	} {
		t.Run(name, func(t *testing.T) {
			r := newAIRun(t, func(_ workflow.Context, rows *agentRows) error {
				rows.mu.Lock()
				defer rows.mu.Unlock()
				rows.stopped = true
				return nil
			})
			stop(r)
			r.start(r.version, r.record)
			if err := r.env.GetWorkflowError(); !workerguard.IsRunClosed(err) {
				t.Errorf("the run ended with %v, want nava.RunClosed", err)
			}
			if n := len(r.nextRefs()); n != 1 {
				t.Errorf("%d NextStep calls, want 1", n)
			}
		})
	}
}

// The agent has ended before the run asks for it: its first answer was lost, or an
// earlier run of the parent didn't hear the end. There is no second child.
func TestAIStepFindsAnEndedAgent(t *testing.T) {
	r := newAIRun(t, nil)
	r.rows.end(workerguard.ExitOnTimeout)
	r.completes()
	r.left(workerguard.ExitOnTimeout)
	if len(r.children.options) != 0 {
		t.Error("a child was started for an agent that has ended")
	}
}

// Create says closed, and there is no agent: the run itself is closed.
func TestStartAgentOfAClosedRun(t *testing.T) {
	f := aiFixture(t)
	d, err := def.Parse(f.def)
	if err != nil {
		t.Fatal(err)
	}
	a := &interp.Activities{Tenants: activeTenants{}, Definitions: versionStore{v: &interp.Version{Definition: d, StepIDs: f.stepIDs}}}
	ref := interp.StepRef{DefinitionVersionID: uuid.New(), RecordID: uuid.New(), Step: f.id(t, "ai")}
	for name, c := range map[string]struct {
		outcome error
		closed  bool
	}{
		"no agent":   {workerguard.NoRow(), true},
		"still open": {interp.ErrAgentOpen, true},
		"a fault":    {errors.New("connection reset"), false},
	} {
		a.Agents = closedParent{err: c.outcome}
		if got, err := inActivity(t, a.StartAgent, ref); err == nil || got != nil || workerguard.IsRunClosed(err) != c.closed {
			t.Errorf("%s: %+v, %v; want nava.RunClosed: %v", name, got, err, c.closed)
		}
	}
	a.Agents = nil
	_, err = inActivity(t, a.StartAgent, ref)
	wantRejected(t, err, workerguard.RejectStep)
	a.Agents = closedParent{}
	ref.Step = f.id(t, "end")
	_, err = inActivity(t, a.StartAgent, ref)
	wantRejected(t, err, workerguard.RejectStep)
}

// inActivity runs fn as an activity of tenant A.
func inActivity(t *testing.T, fn func(context.Context, interp.StepRef) (*interp.AgentStart, error), ref interp.StepRef) (*interp.AgentStart, error) {
	t.Helper()
	var (
		s   testsuite.WorkflowTestSuite
		out *interp.AgentStart
		got error
	)
	env := s.NewTestActivityEnvironment()
	env.SetWorkerOptions(worker.Options{BackgroundActivityContext: tenantCtx()})
	env.RegisterActivityWithOptions(func(ctx context.Context) error {
		out, got = fn(ctx, ref)
		return nil
	}, activity.RegisterOptions{Name: "test"})
	if _, err := env.ExecuteActivity("test"); err != nil {
		t.Fatal(err)
	}
	return out, got
}

type closedParent struct{ err error }

func (closedParent) Create(context.Context, string, uuid.UUID, *def.Step) (uuid.UUID, error) {
	return uuid.Nil, workerguard.RunClosed()
}
func (c closedParent) Outcome(context.Context, string, uuid.UUID) (workerguard.Exit, error) {
	return "", c.err
}
func (c closedParent) End(context.Context, string, uuid.UUID) (workerguard.Exit, error) {
	return "", c.err
}

// ADR-012-E5 E5-1: agent_wait ends at a stored moment or at a wake, and then the
// run asks again at the same step. The timer stays between 1 s and 30 days.
func TestADR012E5AgentWait(t *testing.T) {
	for name, c := range map[string]struct {
		due, want time.Duration
		wake      bool
	}{
		"due in an hour": {due: time.Hour, want: time.Hour},
		"due already":    {due: -time.Hour, want: time.Second},
		"due in a year":  {due: 365 * 24 * time.Hour, want: 30 * 24 * time.Hour},
		"woken":          {due: time.Hour, want: time.Hour, wake: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, tenantA)
			step, end, calls := uuid.New(), uuid.New(), 0
			var ended time.Duration
			h.env.RegisterActivityWithOptions(func(_ context.Context, ref interp.StepRef) (workerguard.Directive, error) {
				if calls++; calls == 1 {
					return workerguard.Directive{Step: step, Kind: workerguard.KindAgentWait, DueAt: t0.Add(c.due).UnixMilli()}, nil
				}
				if ref.Step != step || ref.From != nil || ref.FromExit != nil {
					t.Errorf("asked again with %+v, want the same step, not left", ref)
				}
				ended = h.env.Now().Sub(t0)
				return workerguard.Directive{Step: end, Kind: workerguard.KindEnd}, nil
			}, activity.RegisterOptions{Name: interp.NextStepActivity})
			if c.wake {
				h.signalAt(time.Minute, uuid.New(), uuid.New())
			}
			h.start(uuid.New(), uuid.New())
			if err := h.env.GetWorkflowError(); err != nil || calls != 2 {
				t.Fatalf("%d calls, %v; want 2", calls, err)
			}
			if got := h.timerDurations(); !slices.Equal(got, []time.Duration{c.want}) {
				t.Errorf("timers %v, want %v", got, c.want)
			}
			if c.wake && ended >= time.Hour {
				t.Errorf("the wake did not end the wait: %v", ended)
			}
		})
	}
}

// The server says that an earlier run of the parent has started the agent: this
// run looks at the row, 10 s apart and then twice as long each time.
func TestAIStepPollsAnAgentOfAnEarlierRun(t *testing.T) {
	r := newAIRun(t, nil)
	r.children.refuse = serviceerror.NewWorkflowExecutionAlreadyStarted("", "", "")
	r.env.RegisterDelayedCallback(func() { r.rows.end(workerguard.ExitOnRejected) }, 20*time.Minute)
	r.completes()
	r.left(workerguard.ExitOnRejected)
	want := []time.Duration{10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second, 160 * time.Second, 5 * time.Minute, 5 * time.Minute, 5 * time.Minute}
	if got := r.timerDurations(); len(got) < len(want) || !slices.Equal(got[:len(want)], want) {
		t.Errorf("timers %v, want them to begin with %v", got, want)
	}
	if r.rows.ends != 0 {
		t.Error("the run ended an agent that works")
	}
}

// A run continues as new while its agent works, both when it started the agent
// and when it polls. The next run begins at the AI step and has every delivery.
func TestAIStepContinuesAsNewWhileTheAgentWorks(t *testing.T) {
	for name, refuse := range map[string]error{"started it": nil, "polls": serviceerror.NewWorkflowExecutionAlreadyStarted("", "", "")} {
		t.Run(name, func(t *testing.T) {
			r := newAIRun(t, func(ctx workflow.Context, _ *agentRows) error { return workflow.Sleep(ctx, 24*time.Hour) })
			r.children.refuse = refuse
			early, late, signal := uuid.New(), uuid.New(), r.f.id(t, def.SignalKey("later"))
			r.signalAt(time.Minute, early, signal)
			r.env.RegisterDelayedCallback(func() { r.env.SetContinueAsNewSuggested(true) }, time.Hour)
			r.signalAt(time.Hour+time.Second, late, signal)
			r.start(r.version, r.record)
			can, ok := errors.AsType[*workflow.ContinueAsNewError](r.env.GetWorkflowError())
			if !ok {
				t.Fatalf("the run ended with %v, want a continue-as-new", r.env.GetWorkflowError())
			}
			var in workerguard.RunInput
			if err := r.dc.FromPayloads(can.Input, &in); err != nil {
				t.Fatal(err)
			}
			var refs struct {
				Step    uuid.UUID   `json:"step"`
				Pending []uuid.UUID `json:"pending_outbox"`
			}
			if err := json.Unmarshal(in.Refs, &refs); err != nil {
				t.Fatal(err)
			}
			if refs.Step != r.f.id(t, "ai") || !slices.Equal(refs.Pending, []uuid.UUID{early, late}) {
				t.Errorf("carried %+v, want the AI step with %s and %s", refs, early, late)
			}
			if r.rows.ends != 0 || r.rows.exit != "" {
				t.Error("the run ended the agent")
			}
		})
	}
}

// A delivery that arrives while the agent works answers the later wait for it.
func TestAIStepKeepsDeliveries(t *testing.T) {
	r := newAIRun(t, func(ctx workflow.Context, rows *agentRows) error {
		defer rows.end(workerguard.ExitNext)
		return workflow.Sleep(ctx, time.Hour)
	})
	outboxID, signal := uuid.New(), r.f.id(t, def.SignalKey("later"))
	r.signalAt(time.Minute, outboxID, signal)
	r.completes()
	r.left(workerguard.ExitNext)
	refs := r.nextRefs()
	if last := refs[len(refs)-1]; last.Signal == nil || *last.Signal != signal || last.Cause != outboxID {
		t.Errorf("the wait ended with %+v, want the early delivery", last)
	}
}

// A cancelled run ends. It doesn't end the agent itself: closing the run does.
func TestAIStepCancelled(t *testing.T) {
	r := newAIRun(t, func(ctx workflow.Context, _ *agentRows) error { return workflow.Sleep(ctx, 24*time.Hour) })
	r.env.RegisterDelayedCallback(r.env.CancelWorkflow, time.Minute)
	r.start(r.version, r.record)
	if err := r.env.GetWorkflowError(); !temporal.IsCanceledError(err) {
		t.Errorf("the run ended with %v, want cancelled", err)
	}
	if r.rows.ends != 0 || len(r.closes) != 1 {
		t.Errorf("%d ends of the agent and %d closes of the run, want 0 and 1", r.rows.ends, len(r.closes))
	}
}
