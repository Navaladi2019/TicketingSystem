//go:build integration && temporalserver

// ADR-012 CI-3, from SP-3 (docs/quality/ai-crash-rollout-spike.md): a worker
// that dies, on the real Temporal server. Nothing tells the server, so it has to
// notice, as in production. TestCrashEveryActivity only loses an answer.

package adkhost

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// noticed is how soon the server gives up on a task of a dead worker. The host's
// own timeouts, 15 to 130 seconds, would only make the tests slower.
const noticed = 5 * time.Second

// dying is at the end of the identity of a worker that will die.
const dying = "/dying"

// when is a moment in an activity.
type when string

const (
	beforeIt when = "before"
	duringIt when = "during" // only for the model call: it was asked, and its answer is lost
	afterIt  when = "after"  // everything is written, and the server doesn't know
)

// mortal is a worker that dies in the nth call of an activity. An empty activity dies when
// the test says so.
type mortal struct {
	interceptor.WorkerInterceptorBase
	activity string
	nth      int
	when     when

	mu    sync.Mutex
	calls int
	dead  context.Context //nolint:containedctx // done once the worker is dead
	die   context.CancelFunc
	over  <-chan struct{} // the test's end
	// holds: it dies with its next workflow task, before the server gets the answer.
	holds atomic.Bool
}

// startMortal starts a worker that dies as said.
func (r *onServer) startMortal(name string, nth int, w when) *mortal {
	r.T.Helper()
	m := &mortal{activity: name, nth: nth, when: w}
	m.dead, m.die = context.WithCancel(context.Background())
	over := make(chan struct{})
	m.over = over
	if w == duringIt {
		r.wire.Provider = &deadlyModel{r.wire.Provider, m}
	}
	r.front, r.dial = []interceptor.WorkerInterceptor{m}, []grpc.DialOption{grpc.WithChainUnaryInterceptor(m.cut), soonNoticed()}
	r.work()
	r.T.Cleanup(func() { m.die(); close(over) }) // before the worker's own Stop
	return m
}

// startNext starts the worker that takes over.
func (r *onServer) startNext() {
	r.T.Helper()
	r.front, r.dial = nil, []grpc.DialOption{soonNoticed()}
	r.work()
}

func (r *onServer) awaitDeath(m *mortal) {
	r.T.Helper()
	select {
	case <-m.dead.Done():
	case <-time.After(time.Minute):
		r.T.Fatalf("the worker didn't die: %s %d of %s never came\n%s", m.when, m.nth, m.activity, r.logs)
	}
}

// cut ends every request of a dead worker, also one that is waiting for work.
func (m *mortal) cut(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	switch q := req.(type) {
	case *workflowservice.PollWorkflowTaskQueueRequest:
		q.Identity += dying // the history then shows which worker took a task
	case *workflowservice.RespondWorkflowTaskCompletedRequest:
		if m.holds.Load() {
			m.die()
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(m.dead, cancel)()
	return next(ctx, method, req, reply, cc, opts...)
}

// gone kills the worker and doesn't return before the test is over.
func (m *mortal) gone() error {
	m.die()
	<-m.over
	return context.Canceled
}

func (m *mortal) InterceptActivity(_ context.Context, next interceptor.ActivityInboundInterceptor) interceptor.ActivityInboundInterceptor {
	return &mortalActivity{interceptor.ActivityInboundInterceptorBase{Next: next}, m}
}

type mortalActivity struct {
	interceptor.ActivityInboundInterceptorBase
	m *mortal
}

func (a *mortalActivity) ExecuteActivity(ctx context.Context, in *interceptor.ExecuteActivityInput) (any, error) {
	m := a.m
	hit := false
	if activity.GetInfo(ctx).ActivityType.Name == m.activity {
		m.mu.Lock()
		m.calls++
		hit = m.calls == m.nth
		m.mu.Unlock()
	}
	if hit && m.when == beforeIt {
		return nil, m.gone()
	}
	out, err := a.Next.ExecuteActivity(ctx, in)
	if hit && m.when == afterIt {
		return nil, m.gone()
	}
	return out, err
}

// deadlyModel takes the worker with it when it is asked first.
type deadlyModel struct {
	model.Provider
	m *mortal
}

func (d *deadlyModel) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	if d.m.dead.Err() == nil {
		return model.ChatResponse{}, d.m.gone()
	}
	return d.Provider.Chat(ctx, req)
}

// soonNoticed shortens the timeouts of the activities that the worker schedules.
func soonNoticed() grpc.DialOption {
	return grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if done, ok := req.(*workflowservice.RespondWorkflowTaskCompletedRequest); ok {
			for _, c := range done.GetCommands() {
				if a := c.GetScheduleActivityTaskCommandAttributes(); a != nil {
					a.StartToCloseTimeout = durationpb.New(noticed)
				}
			}
		}
		return next(ctx, method, req, reply, cc, opts...)
	})
}

// retried counts the activities that needed more than one attempt.
func retried(hs []*historypb.History) int {
	return count(hs, func(e *historypb.HistoryEvent) bool {
		return e.GetActivityTaskStartedEventAttributes().GetAttempt() > 1
	})
}

// The run of these tests: it reads, proposes a change that is accepted, and then
// one that is rejected. SP-3's nine crash points, and two while nothing runs.
// One effect for each key, and only a model call that was cut off is repeated.
func TestServerCrashEveryActivity(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	// by is how many decisions are made before the worker dies.
	for _, c := range []struct {
		activity string
		nth      int
		when     when
		by       int
	}{
		{PrepareActivity, 1, afterIt, 0},
		{ReadActivity, 1, afterIt, 0},
		{InvokeModelActivity, 1, duringIt, 0},
		{ProposeActivity, 1, afterIt, 0},
		{DecisionsActivity, 1, afterIt, 0},
		{ApplyActivity, 1, beforeIt, 1},
		{ApplyActivity, 1, afterIt, 1},
		{ProposeActivity, 2, afterIt, 1},
		{FinishActivity, 1, afterIt, 2},
	} {
		t.Run(fmt.Sprintf("%s %d, %s", c.activity, c.nth, c.when), func(t *testing.T) {
			r := newCrash(t, db)
			m := r.startMortal(c.activity, c.nth, c.when)
			r.startAgent()
			for i, accept := range []bool{true, false} {
				if i == c.by {
					r.awaitDeath(m)
					r.startNext()
				}
				r.waitsForAPerson(false)
				if err := r.decideNow(accept); err != nil {
					t.Fatal(err)
				}
			}
			if c.by == 2 {
				r.awaitDeath(m)
				r.startNext()
			}
			asked := 3
			if c.when == duringIt {
				asked++
			}
			if n := retried(r.endedCrash(asked)); n != 1 {
				t.Errorf("%d activities were retried, want the one of the crash", n)
			}
		})
	}
	const waits, early, holds = "while it waits", "decided while no worker is there", "with the decision in its hands"
	for _, name := range []string{waits, early, holds} {
		t.Run(name, func(t *testing.T) {
			r := newCrash(t, db)
			m := r.startMortal("", 0, beforeIt)
			r.startAgent()
			r.waitsForAPerson(false)
			if name == holds {
				m.holds.Store(true)
			} else {
				m.die()
			}
			if name == waits {
				r.startNext()
			}
			if err := r.decideNow(true); err != nil {
				t.Fatal(err)
			}
			if name != waits {
				r.awaitDeath(m)
				r.startNext()
			}
			r.waitsForAPerson(false)
			if err := r.decideNow(false); err != nil {
				t.Fatal(err)
			}
			hs := r.endedCrash(3)
			if n := retried(hs); n != 0 {
				t.Errorf("%d activities were retried, want none", n)
			}
			if n := r.lostTasks(hs); name == holds && n != 1 {
				t.Errorf("%d workflow tasks were lost, want the one of the crash", n)
			}
		})
	}
}

func newCrash(t *testing.T, db *aitest.Database) *onServer {
	t.Helper()
	r := newOnServer(t, db, step{proposals: 2}, read("x"), propose("a"), after(`"applied"`, propose("b")))
	r.taskTimeout = noticed
	r.create()
	return r
}

// lostTasks counts the workflow tasks that a worker took and never answered. Only
// a dying worker may do that.
func (r *onServer) lostTasks(hs []*historypb.History) (n int) {
	r.T.Helper()
	for _, h := range hs {
		for _, e := range h.GetEvents() {
			out := e.GetWorkflowTaskTimedOutEventAttributes()
			if out == nil || out.GetTimeoutType() != enumspb.TIMEOUT_TYPE_START_TO_CLOSE {
				continue
			}
			n++
			if by := h.GetEvents()[out.GetStartedEventId()-1].GetWorkflowTaskStartedEventAttributes().GetIdentity(); !strings.HasSuffix(by, dying) {
				r.T.Errorf("the living worker %q took a workflow task and didn't answer", by)
			}
		}
	}
	return n
}

// endedCrash checks the end of newCrash's run.
func (r *onServer) endedCrash(asked int) []*historypb.History {
	r.T.Helper()
	hs := r.endedOnServer(workerguard.ExitNext, 1, 0)
	r.lostTasks(hs)
	r.rig.chain()
	if n := r.tools.wrote.Load(); n != 1 {
		r.T.Errorf("the change was made %d times, want once", n)
	}
	if n := r.wire.count(); n != asked {
		r.T.Errorf("%d requests to the model, want %d", n, asked)
	}
	for sql, want := range map[string]int{
		"SELECT count(*) FROM agent_turn WHERE run_id = $1":                          3,
		"SELECT count(*) FROM agent_action WHERE run_id = $1":                        2,
		"SELECT count(*) FROM agent_action WHERE run_id = $1 AND status = 'applied'": 1,
		"SELECT count(*) FROM ai_suggestion WHERE run_id = $1":                       2,
	} {
		if n := r.Count(sql, r.run.ID); n != want {
			r.T.Errorf("%s: %d, want %d", sql, n, want)
		}
	}
	return hs
}

// The activities that the run above doesn't have.
func TestServerCrashOtherActivities(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	crash := func(t *testing.T, name string, script ...fake.Step) (*onServer, *mortal) {
		r := newOnServer(t, db, step{}, script...)
		r.taskTimeout = noticed
		r.create()
		return r, r.startMortal(name, 1, afterIt)
	}
	check := func(r *onServer, want workerguard.Exit, applied int) {
		r.T.Helper()
		hs := r.endedOnServer(want, applied, 0)
		r.lostTasks(hs)
		if n := retried(hs); n != 1 {
			r.T.Errorf("%d activities were retried, want the one of the crash", n)
		}
		if n := r.tools.wrote.Load(); n != int64(applied) {
			r.T.Errorf("the change was made %d times, want %d", n, applied)
		}
		if n := r.wire.count(); n != 1 {
			r.T.Errorf("%d requests to the model, want 1", n)
		}
	}
	t.Run(AnswerActivity, func(t *testing.T) {
		r, m := crash(t, AnswerActivity, says("ok"))
		r.startAgent()
		r.awaitDeath(m)
		r.startNext()
		check(r, workerguard.ExitNext, 0)
	})
	t.Run(ExpireActivity, func(t *testing.T) {
		r, m := crash(t, ExpireActivity, propose("a"))
		r.startAgent()
		r.waitsForAPerson(false)
		r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
		r.wakeAgent()
		r.awaitDeath(m)
		r.startNext()
		check(r, workerguard.ExitOnTimeout, 0)
	})
	t.Run(LeftActivity, func(t *testing.T) {
		r, m := crash(t, LeftActivity, says("ok"))
		r.store(7)
		r.startAgent()
		r.awaitDeath(m)
		r.startNext()
		r.waitsForAPerson(false)
		if err := r.decideNow(true); err != nil {
			t.Fatal(err)
		}
		check(r, workerguard.ExitNext, 1)
	})
}

// ADR-012 CI-3: an action that became void is never applied, also if it had been
// accepted and its attempt was under way when the worker died.
func TestServerCrashThenVoid(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{}, propose("a"))
	r.create()
	m := r.startMortal(ApplyActivity, 1, beforeIt)
	r.startAgent()
	r.waitsForAPerson(false)
	if err := r.decideNow(true); err != nil {
		t.Fatal(err)
	}
	r.awaitDeath(m)
	r.Exec("UPDATE agent_action SET status = 'void' WHERE run_id = $1", r.run.ID)
	r.startNext()
	r.endedOnServer(workerguard.ExitOnError, 0, 0)
	if n := r.tools.wrote.Load(); n != 0 || r.failure() != agent.FailActionFailed {
		t.Errorf("the change was made %d times, and the run failed with %q", n, r.failure())
	}
}

// --- deadlines ----------------------------------------------------------------

// relative is the defect that SP-3 found in its sample (F4): each run of the
// workflow waits for the whole approval time again.
type relative struct {
	interceptor.WorkerInterceptorBase
	whole time.Duration
}

func (i *relative) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &relativeInbound{interceptor.WorkflowInboundInterceptorBase{Next: next}, i.whole}
}

type relativeInbound struct {
	interceptor.WorkflowInboundInterceptorBase
	whole time.Duration
}

func (i *relativeInbound) Init(next interceptor.WorkflowOutboundInterceptor) error {
	return i.Next.Init(&relativeOutbound{interceptor.WorkflowOutboundInterceptorBase{Next: next}, i.whole})
}

type relativeOutbound struct {
	interceptor.WorkflowOutboundInterceptorBase
	whole time.Duration
}

func (o *relativeOutbound) NewTimer(ctx workflow.Context, _ time.Duration) workflow.Future {
	return o.Next.NewTimer(ctx, o.whole)
}

// ADR-012-E5, SP-3's TestSP3ApprovalDeadlineAcrossCAN: a run that continues as
// new halfway through the wait takes on_timeout in time. With a relative timer
// it would be late, so the test can tell.
func TestServerDeadlineAcrossContinueAsNew(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	const whole = 6 * time.Second
	for name, front := range map[string][]interceptor.WorkerInterceptor{"absolute": nil, "relative": {&relative{whole: whole}}} {
		t.Run(name, func(t *testing.T) {
			r := newOnServer(t, db, step{history: 12}, propose("a"))
			r.create()
			r.startAgent()
			// The suggestion gets its short time before the first timer is set.
			r.front = front
			r.Exec(shortWait(whole))
			t.Cleanup(func() { r.Exec("DROP TRIGGER short_wait ON ai_suggestion") })
			r.work()
			r.waitsForAPerson(true)
			time.Sleep(whole / 2)
			r.wakeAgent()
			hs := r.endedOnServer(workerguard.ExitOnTimeout, 0, 0)
			if len(hs) < 3 {
				t.Errorf("%d runs of the workflow, want at least 3", len(hs))
			}
			if front == nil {
				r.timedOutInTime()
				return
			}
			if late := r.Count("SELECT (extract(epoch FROM decided_at - expires_at) * 1000)::int FROM ai_suggestion WHERE run_id = $1", r.run.ID); late < 2000 {
				t.Errorf("a relative timer is only %d ms late, so this test would miss it", late)
			}
		})
	}
}

// shortWait gives every new suggestion the same time.
func shortWait(d time.Duration) string {
	return fmt.Sprintf(`CREATE OR REPLACE FUNCTION short_wait() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN NEW.expires_at := now() + interval '%d milliseconds'; RETURN NEW; END $$;
		CREATE TRIGGER short_wait BEFORE INSERT ON ai_suggestion FOR EACH ROW EXECUTE FUNCTION short_wait()`, d.Milliseconds())
}

// sizeAnywhere is the size of h with the same names on every machine: most events
// have the worker's identity, and its sticky queue has the host's name.
func sizeAnywhere(t *testing.T, h *historypb.History) int {
	t.Helper()
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	const fixed = "worker.internal"
	same := strings.NewReplacer(workerguard.WorkerIdentity(), fmt.Sprintf("nava-worker/r%d@1000000@%s", workerguard.WorkerRelease, fixed), host+":", fixed+":")
	h, _ = proto.Clone(h).(*historypb.History)
	named := 0
	if err := protorange.Range(h.ProtoReflect(), func(p protopath.Values) error {
		last, field := p.Index(-1), p.Index(-1).Step.FieldDescriptor
		if last.Step.Kind() != protopath.FieldAccessStep || field().Kind() != protoreflect.StringKind || field().IsList() || field().IsMap() {
			return nil
		}
		if old := last.Value.String(); old != same.Replace(old) {
			p.Index(-2).Value.Message().Set(field(), protoreflect.ValueOfString(same.Replace(old)))
			named++
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if named < len(h.GetEvents())/2 {
		t.Errorf("only %d names in %d events were replaced, so the size depends on the machine", named, len(h.GetEvents()))
	}
	return proto.Size(h)
}

// --- the largest step ---------------------------------------------------------

// The largest agent step, 50 turns and 100 tool calls, stays within the sizes of
// docs/budgets.md, "Agent loop host", in one run of the workflow. Sizes don't
// depend on the machine (sizeAnywhere). How long the replay may take is
// TestColdReplayOfTheHost's business.
func TestServerLargestStep(t *testing.T) {
	const turns = 50
	db := aitest.Migrated(t)
	seed(db)
	var script []fake.Step
	n := 0
	for turn := range turns - 1 {
		per := 2
		if turn == 0 {
			per = 4
		}
		var cs []fake.ToolCall
		for range per {
			n++
			cs = append(cs, fake.ToolCall{ID: fmt.Sprint("c", n), Name: "get_subject", Arguments: json.RawMessage(fmt.Sprintf(`{"n":%d,"note":%q}`, n, strings.Repeat("x", 100)))})
		}
		script = append(script, calls(cs...))
	}
	r := newOnServer(t, db, step{}, append(script, says("ok"))...)
	r.create()
	r.work()
	r.startAgent()
	hs := r.endedOnServer(workerguard.ExitNext, 0, 0)
	if len(hs) != 1 || n != 2*turns || r.wire.count() != turns || scheduledIn(hs, ReadActivity) != n {
		t.Fatalf("%d histories, %d tool calls, %d model calls", len(hs), scheduledIn(hs, ReadActivity), r.wire.count())
	}
	events, size := len(hs[0].GetEvents()), sizeAnywhere(t, hs[0])
	stored := r.Count("SELECT coalesce(sum(octet_length(bytes)), 0)::int FROM agent_payload WHERE run_id = $1", r.run.ID)
	t.Logf("%d events, %d bytes of history, %d bytes in agent_payload", events, size, stored)
	if events > maxStepEvents || size > maxStepBytes || stored > maxStepPayload {
		t.Errorf("%d events, %d bytes of history and %d in agent_payload, want at most %d, %d and %d", events, size, stored, maxStepEvents, maxStepBytes, maxStepPayload)
	}
	if n := count(hs, func(e *historypb.HistoryEvent) bool {
		return e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_TIMED_OUT
	}); n != 0 {
		t.Errorf("%d workflow tasks timed out", n)
	}
}
