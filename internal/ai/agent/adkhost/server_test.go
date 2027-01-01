//go:build integration && temporalserver

// The cases that a fake can't decide, on the real Temporal server that
// docs/pins.md names: `make agent-temporal-test`. Everything else is as in the
// other tests: a real PostgreSQL, worker and relay, and a fake model. Run them
// again at every upgrade of the server, the SDK, ADK or its add-on.

package adkhost

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/grpc"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/agentports"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp/interptest"
)

// serverVersion is the pinned server (docs/pins.md).
const serverVersion = "1.29.7"

// onServer is a rig on the real server, with a client that only starts, signals
// and reads, as nava-relay's does.
type onServer struct {
	*rig
	c           client.Client
	taskTimeout time.Duration // of the agent's workflow tasks
}

func newOnServer(t *testing.T, db *aitest.Database, s step, script ...fake.Step) *onServer {
	t.Helper()
	address := os.Getenv("NAVA_TEST_TEMPORAL_ADDR")
	if address == "" {
		t.Fatal("NAVA_TEST_TEMPORAL_ADDR is not set; run make agent-temporal-test")
	}
	r := &onServer{rig: newRows(t, db, s, script...), taskTimeout: time.Minute}
	r.address, r.queue = address, TaskQueue
	r.c = r.dialAs(workerguard.WorkerIdentity())
	info, err := r.c.WorkflowService().GetSystemInfo(t.Context(), &workflowservice.GetSystemInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if info.GetServerVersion() != serverVersion {
		t.Fatalf("the server is %s, want %s", info.GetServerVersion(), serverVersion)
	}
	t.Cleanup(func() { // a run that a failed test leaves would meet the next test's database
		for _, id := range []string{r.parentID(), r.id()} {
			_ = r.c.TerminateWorkflow(context.Background(), id, "", "the test is over")
		}
	})
	return r
}

func (r *onServer) dialAs(identity string) client.Client {
	r.T.Helper()
	log := slog.New(slog.NewJSONHandler(r.logs, nil))
	tel, err := telemetry.New(r.T.Context(), config.Telemetry{})
	if err != nil {
		r.T.Fatal(err)
	}
	tracing, err := tel.NewTemporal(log)
	if err != nil {
		r.T.Fatal(err)
	}
	o := client.Options{HostPort: r.address, Namespace: "nava", Identity: identity, Logger: tlog.NewStructuredLogger(log)}
	workerguard.ConfigureClient(&o, tracing)
	c, err := client.Dial(o)
	if err != nil {
		r.T.Fatal(err)
	}
	r.T.Cleanup(func() { c.Close(); _ = tel.Shutdown(context.Background()) })
	return c
}

// startAgent starts the agent's workflow with the options its parent uses.
func (r *onServer) startAgent() {
	r.T.Helper()
	if _, err := r.c.ExecuteWorkflow(r.as(), client.StartWorkflowOptions{ID: r.id(), TaskQueue: r.queue, WorkflowTaskTimeout: r.taskTimeout},
		workerguard.AgentWorkflowType, workerguard.AgentInput{RunID: r.run.ID}); err != nil {
		r.T.Fatal(err)
	}
}

// await polls until ok holds.
func (r *onServer) await(what string, ok func() bool) {
	r.T.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.T.Fatalf("no %s within a minute\n%s", what, r.logs)
		}
	}
}

// chain waits for the end of the workflow id and returns the history of each of
// its runs.
func (r *onServer) chain(id string) (hs []*historypb.History) {
	r.T.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := r.c.GetWorkflow(ctx, id, "").Get(ctx, nil); err != nil {
		r.T.Fatalf("%s: %v\n%s", id, err, r.logs)
	}
	d, err := r.c.DescribeWorkflowExecution(ctx, id, "")
	if err != nil {
		r.T.Fatal(err)
	}
	for run := d.GetWorkflowExecutionInfo().GetFirstRunId(); run != ""; {
		h := r.history(id, run)
		hs = append(hs, h)
		run = h.GetEvents()[len(h.GetEvents())-1].GetWorkflowExecutionContinuedAsNewEventAttributes().GetNewExecutionRunId()
	}
	return hs
}

func (r *onServer) history(id, run string) *historypb.History {
	r.T.Helper()
	h := &historypb.History{}
	for it := r.c.GetWorkflowHistory(context.Background(), id, run, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT); it.HasNext(); {
		e, err := it.Next()
		if err != nil {
			r.T.Fatal(err)
		}
		h.Events = append(h.Events, e)
	}
	return h
}

func count(hs []*historypb.History, ok func(*historypb.HistoryEvent) bool) (n int) {
	for _, h := range hs {
		for _, e := range h.GetEvents() {
			if ok(e) {
				n++
			}
		}
	}
	return n
}

// unhandled: the server refused to close a run, because something had come in
// that the run hadn't seen.
func unhandled(e *historypb.HistoryEvent) bool {
	return e.GetWorkflowTaskFailedEventAttributes().GetCause() == enumspb.WORKFLOW_TASK_FAILED_CAUSE_UNHANDLED_COMMAND
}

func taskFailed(e *historypb.HistoryEvent) bool {
	return e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_FAILED
}

// endedOnServer is rig.ended, and expects that the server refused to close a run
// `refused` times.
func (r *onServer) endedOnServer(want workerguard.Exit, applied, refused int) []*historypb.History {
	r.T.Helper()
	hs := r.chain(r.id())
	last := hs[len(hs)-1].GetEvents()
	if n := count(hs, unhandled); n != refused {
		r.T.Errorf("the server refused %d times to close a run, want %d", n, refused)
	}
	r.check(last[len(last)-1], hs, count(hs, taskFailed)-refused, want, applied)
	return hs
}

// beforeContinuing calls fn each time the worker is about to tell the server
// that a run continues as new: the workflow has decided so and can't see what
// comes now.
func beforeContinuing(fn func()) grpc.DialOption {
	return grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, next grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if done, ok := req.(*workflowservice.RespondWorkflowTaskCompletedRequest); ok {
			for _, c := range done.GetCommands() {
				if c.GetCommandType() == enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION {
					fn()
				}
			}
		}
		return next(ctx, method, req, reply, cc, opts...)
	})
}

// ADR-012-A3 CI-3, "2, rejected, continued as new, then accepted", with each
// decision and its wake signal sent while the run is continuing as new.
func TestServerDecisionWhileContinuingAsNew(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{proposals: 2, history: 12}, propose("a"), after(`"rejected"`, propose("b")))
	var mu sync.Mutex
	decisions := []bool{false, true}
	r.dial = []grpc.DialOption{beforeContinuing(func() {
		mu.Lock()
		defer mu.Unlock()
		if len(decisions) == 0 {
			return
		}
		switch err := r.decideNow(decisions[0]); {
		case err == nil:
			decisions = decisions[1:]
		case !strings.Contains(err.Error(), "no open suggestion"): // the retry of the refused one
			t.Error(err)
		}
	})}
	r.create()
	r.work()
	r.startAgent()
	hs := r.endedOnServer(workerguard.ExitNext, 1, 2)
	if len(hs) < 3 {
		t.Errorf("%d runs of the workflow, want at least 3", len(hs))
	}
	if n := r.wire.count(); n != 2 {
		t.Errorf("%d model calls, want 2", n)
	}
}

// ADR-012-E5: a run that continued as new halfway through the wait still takes
// on_timeout in time, and keeps its workflow task timeout. The limit is so low
// that a run reaches it when the timer fires: it must expire the suggestion then
// and not continue as new, which would go on for ever.
func TestServerTimeoutAfterContinuingAsNew(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{history: 12}, propose("a"))
	r.create()
	r.work()
	r.startAgent()
	r.waitsForAPerson(true)
	r.Unchecked("UPDATE ai_suggestion SET expires_at = now() + interval '5 seconds' WHERE run_id = $1", r.run.ID)
	r.wakeAgent()
	hs := r.endedOnServer(workerguard.ExitOnTimeout, 0, 0)
	if len(hs) < 2 {
		t.Errorf("%d runs of the workflow, want at least 2", len(hs))
	}
	for i, h := range hs {
		if d := h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes().GetWorkflowTaskTimeout().AsDuration(); d != time.Minute {
			t.Errorf("run %d has a workflow task timeout of %s, want a minute", i+1, d)
		}
	}
	r.timedOutInTime()
}

func (r *onServer) wakeAgent() {
	r.T.Helper()
	if err := r.c.SignalWorkflow(r.as(), r.id(), "", workerguard.AgentWakeSignal, outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: []byte(`{}`)}); err != nil {
		r.T.Fatal(err)
	}
}

func (r *onServer) timedOutInTime() {
	r.T.Helper()
	if late := r.Count("SELECT (extract(epoch FROM decided_at - expires_at) * 1000)::int FROM ai_suggestion WHERE run_id = $1", r.run.ID); late < 0 || late > 1500 {
		r.T.Errorf("timed out %d ms after expires_at, want at most 1500", late)
	}
}

// A wake just before the time is over makes the run continue as new, and the
// next run may begin after it: on_timeout still comes in time.
func TestServerWakeJustBeforeTheTimeout(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{history: 12}, propose("a"))
	r.create()
	r.work()
	r.startAgent()
	r.waitsForAPerson(true)
	r.Unchecked("UPDATE ai_suggestion SET expires_at = now() + interval '500 milliseconds' WHERE run_id = $1", r.run.ID)
	r.wakeAgent()
	r.endedOnServer(workerguard.ExitOnTimeout, 0, 0)
	r.timedOutInTime()
}

// --- with a real parent ------------------------------------------------------

// plainDefinition is a run without an AI step.
const plainDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "ticket"}, "start": "end", "steps": [{"key": "end", "type": "end"}]}`

// parents starts a worker for nava.interpreter, with the real rows of agents,
// and returns its queue and a replayer's options.
func (r *onServer) parents() (queue string, opts worker.WorkflowReplayerOptions) {
	r.T.Helper()
	root := r.T.TempDir()
	stepIDs := toJSON(r.T, map[string]uuid.UUID{"ai": r.step, "end": uuid.New()})
	if err := errors.Join(
		interptest.PutDefinition(root, aitest.TenantA, r.definition, []byte(r.body), []byte(stepIDs)),
		interptest.PutDefinition(root, aitest.TenantA, plainVersion, []byte(plainDefinition), []byte(toJSON(r.T, map[string]uuid.UUID{"end": uuid.New()}))),
		interptest.PutRecord(root, aitest.TenantA, aitest.TenantA, map[string]any{}),
	); err != nil {
		r.T.Fatal(err)
	}
	guard, err := workerguard.New(slog.New(slog.NewJSONHandler(r.logs, nil)), sdkmetric.NewMeterProvider())
	if err != nil {
		r.T.Fatal(err)
	}
	queue = "parents-" + uuid.NewString()
	wo := workerguard.WorkerOptions(worker.Options{WorkerStopTimeout: time.Second}, guard)
	w := worker.New(r.c, queue, wo)
	interp.RegisterWorkflow(w)
	(&interp.Activities{Definitions: interptest.FixtureStore{Root: root}, Records: interptest.FileRecords{Root: root},
		Writer: &interptest.FileWriter{Root: root}, Tenants: interptest.ActiveTenants{}, Agents: agentports.Agents{Runs: r.runs}}).Register(w)
	(&workerguard.Activities{Pool: r.Worker}).Register(w)
	if err := w.Start(); err != nil {
		r.T.Fatal(err)
	}
	r.T.Cleanup(w.Stop)
	return queue, worker.WorkflowReplayerOptions{DataConverter: workerguard.DataConverter(), Interceptors: wo.Interceptors,
		ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}}}
}

var plainVersion = uuid.New() //nolint:gochecknoglobals // one definition for all tests

func (r *onServer) startParent(queue string, parent, definition uuid.UUID) (id string) {
	r.T.Helper()
	id = workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, parent)
	if _, err := r.c.ExecuteWorkflow(r.as(), client.StartWorkflowOptions{ID: id, TaskQueue: queue}, outbox.InterpreterKind,
		outbox.Delivery{OutboxID: parent, KindVersion: 1, Payload: []byte(toJSON(r.T, map[string]uuid.UUID{"definition_version_id": definition, "record_id": aitest.TenantA}))}); err != nil {
		r.T.Fatal(err)
	}
	return id
}

// found waits until the parent has created the agent's rows.
func (r *onServer) found() {
	r.T.Helper()
	r.await("agent", func() bool {
		return r.Count("SELECT count(*) FROM agent_run WHERE workflow_id = $1", r.parentID()) == 1
	})
	r.run.Tenant = aitest.TenantA
	if err := r.Super.QueryRow(context.Background(), "SELECT id FROM agent_run WHERE workflow_id = $1", r.parentID()).Scan(&r.run.ID); err != nil {
		r.T.Fatal(err)
	}
}

// waitsForAPerson waits until the agent's timer runs and no workflow task is
// under way, in a run that continued as new if continued is set.
func (r *onServer) waitsForAPerson(continued bool) {
	r.T.Helper()
	r.await("waiting agent", func() bool {
		d, err := r.c.DescribeWorkflowExecution(context.Background(), r.id(), "")
		if err != nil { // its parent has not started it yet
			return false
		}
		i := d.GetWorkflowExecutionInfo()
		if d.GetPendingWorkflowTask() != nil || len(d.GetPendingActivities()) != 0 || continued && i.GetFirstRunId() == i.GetExecution().GetRunId() {
			return false
		}
		h := r.history(r.id(), i.GetExecution().GetRunId()).GetEvents()
		return h[len(h)-1].GetTimerStartedEventAttributes() != nil
	})
}

func scheduledIn(hs []*historypb.History, name string) int {
	return count(hs, func(e *historypb.HistoryEvent) bool {
		return e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() == name
	})
}

// ADR-012-E4: the interpreter continues as new while its agent is open. The
// agent keeps running, and the new parent run takes its outcome exactly once.
func TestServerParentContinuesAsNew(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{}, propose("a"))
	queue, opts := r.parents()
	r.work()
	id := r.startParent(queue, r.parent, r.definition)
	r.found()
	r.waitsForAPerson(false)
	first, err := r.c.DescribeWorkflowExecution(t.Context(), id, "")
	if err != nil {
		t.Fatal(err)
	}
	firstRun := first.GetWorkflowExecutionInfo().GetExecution().GetRunId()
	// The record changes until the server suggests to continue as new.
	r.await("second run of the parent", func() bool {
		if err := r.c.SignalWorkflow(r.as(), id, "", outbox.InterpreterSignalKind,
			outbox.Delivery{OutboxID: uuid.New(), KindVersion: 1, Payload: []byte(fmt.Sprintf(`{"signal":%q}`, uuid.New()))}); err != nil {
			t.Fatal(err)
		}
		d, err := r.c.DescribeWorkflowExecution(t.Context(), id, "")
		if err != nil {
			t.Fatal(err)
		}
		return d.GetWorkflowExecutionInfo().GetExecution().GetRunId() != firstRun
	})
	// Decided earlier, the agent could end before the new run asks for it. That
	// run then gets the way out at once and never looks.
	r.await("look at the agent's row", func() bool {
		return scheduledIn([]*historypb.History{r.history(id, "")}, interp.AgentOutcomeActivity) > 0
	})
	r.waitsForAPerson(false) // the agent is still there
	if err := r.decideNow(true); err != nil {
		t.Fatal(err)
	}
	r.endedOnServer(workerguard.ExitNext, 1, 0)
	hs := r.chain(id)
	if len(hs) < 2 {
		t.Fatalf("%d runs of the parent", len(hs))
	}
	if n := scheduledIn(hs[1:], interp.AgentOutcomeActivity); n == 0 {
		t.Error("the new parent run didn't look at the agent's row")
	}
	if n := count(hs, func(e *historypb.HistoryEvent) bool {
		return e.GetChildWorkflowExecutionStartedEventAttributes() != nil
	}); n != 1 {
		t.Errorf("%d agents were started, want 1", n)
	}
	if n := outcomes(hs); n != 1 {
		t.Errorf("the parent took the agent's outcome %d times, want once", n)
	}
	r.parentReplays(opts, hs)
}

// outcomes counts the activities that told the parent where to go on after its
// agent. One that found the agent still open has the result null.
func outcomes(hs []*historypb.History) (n int) {
	for _, h := range hs {
		asked := map[int64]bool{}
		for _, e := range h.GetEvents() {
			switch e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() {
			case interp.AgentOutcomeActivity, interp.EndAgentActivity:
				asked[e.GetEventId()] = true
			}
			if done := e.GetActivityTaskCompletedEventAttributes(); asked[done.GetScheduledEventId()] && len(done.GetResult().GetPayloads()) == 1 &&
				strings.Contains(string(done.GetResult().GetPayloads()[0].GetData()), `"next"`) {
				n++
			}
		}
	}
	return n
}

func (r *onServer) parentReplays(opts worker.WorkflowReplayerOptions, hs []*historypb.History) {
	r.T.Helper()
	for i, h := range hs {
		rp, err := worker.NewWorkflowReplayerWithOptions(opts)
		if err != nil {
			r.T.Fatal(err)
		}
		interp.RegisterWorkflow(rp)
		e := execution(r.run.ID, h)
		e.ID = r.parentID()
		if err := rp.ReplayWorkflowHistoryWithOptions(nil, h, worker.ReplayWorkflowHistoryOptions{OriginalExecution: e}); err != nil {
			r.T.Errorf("run %d of the parent doesn't replay: %v", i+1, err)
		}
	}
}

// ADR-012-E4 E4-6: while the agent's pin is off, its worker isn't there. Other
// runs of the interpreter finish. A decision is stored and not applied until
// the pin is back.
func TestServerPinOff(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{}, propose("a"))
	queue, opts := r.parents()
	id := r.startParent(queue, r.parent, r.definition)
	r.found()
	other := uuid.New()
	r.Exec("INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id) VALUES ($1, $2, $1, $3, $4)", aitest.TenantA, other, outbox.InterpreterKind, plainVersion)
	r.chain(r.startParent(queue, other, plainVersion))

	off := r.work()
	r.waitsForAPerson(false)
	off()
	if err := r.decideNow(true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1 AND status = 'applied'", r.run.ID); n != 0 {
		t.Error("the action was applied while the pin was off")
	}
	r.work()
	r.endedOnServer(workerguard.ExitNext, 1, 0)
	r.parentReplays(opts, r.chain(id))
}

// ADR-012-E5 E5-4: the pollers of a queue show the release of their worker.
func TestServerShowsTheRelease(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newOnServer(t, db, step{})
	queue, _ := r.parents()
	r.create()
	r.work()
	for _, q := range []string{queue, TaskQueue} {
		r.await("poller of this release on "+q, func() bool {
			d, err := r.c.DescribeTaskQueue(t.Context(), q, enumspb.TASK_QUEUE_TYPE_WORKFLOW)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range d.GetPollers() {
				if n, ok := workerguard.WorkerReleaseOf(p.GetIdentity()); ok && n == workerguard.WorkerRelease {
					return true
				}
			}
			return false
		})
	}
}
