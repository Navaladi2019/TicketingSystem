package claimcheck

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// providerError has the shape of a model provider's error in ADK: a struct with
// the response in it, wrapped. ADK isn't a dependency yet.
type providerError struct {
	Code    int
	Message string
	Details []map[string]any
}

func (e providerError) Error() string { return "Error 400, Message: " + e.Message }

func anError() error {
	return errors.Join(errors.New("model call"), &wrapped{providerError{Code: 400, Message: "prompt was: " + secretText}})
}

type wrapped struct{ err error }

func (w *wrapped) Error() string { return "failed to call model: " + w.err.Error() }
func (w *wrapped) Unwrap() error { return w.err }

func activityFailure(t *testing.T, f *aitest.Frontend) *failurepb.Failure {
	t.Helper()
	for _, ev := range f.History() {
		if a := ev.GetActivityTaskFailedEventAttributes(); a != nil {
			return a.GetFailure()
		}
	}
	t.Fatalf("no failed activity:\n%s", f.Dump())
	return nil
}

func oneTurn(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
	if err := workflow.ExecuteActivity(withOptions(ctx), "turn", "prompt").Get(ctx, nil); err != nil {
		return nil, err
	}
	return &AgentResult{RunID: in.RunID}, nil
}

func TestProviderErrorIsClaimChecked(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := e.begin(run, oneTurn, func(context.Context, string) (string, error) { return "", anError() })
	last := f.AwaitClose().GetWorkflowExecutionFailedEventAttributes().GetFailure()
	if last == nil {
		t.Fatalf("the workflow didn't fail:\n%s", f.Dump())
	}
	for name, failure := range map[string]*failurepb.Failure{"activity": activityFailure(t, f), "workflow": last} {
		if _, err := workerguard.ParseClaim(failure.GetEncodedAttributes()); err != nil || failure.GetMessage() != "Encoded failure" || failure.GetStackTrace() != "" {
			t.Errorf("the %s failure is %s", name, failure)
		}
	}
	if !e.mem.holds(run, "prompt was: "+secretText) {
		t.Error("the text isn't stored")
	}
	e.wantNoAlerts()
	e.wantNoText(f)
}

// A codec that fails emits no plain text.
func TestErrorTextThatCannotBeStored(t *testing.T) {
	e := newEnv(t, newMemory())
	f := e.begin(e.newRun(tenantA), oneTurn, func(context.Context, string) (string, error) {
		e.store.set(true, 0)
		return "", anError()
	})
	f.Await("failed activity", func() bool { return hasActivityFailure(f.Events) })
	if got := activityFailure(t, f); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeOpaque {
		t.Errorf("the activity failed with %s", got)
	}
	e.wantAlert(reasonStore)
	e.wantNoText(f)
}

func TestPanicTextOfAWorkflowIsNotRecorded(t *testing.T) {
	e := newEnv(t, newMemory())
	f := e.begin(e.newRun(tenantA), func(workflow.Context, AgentInput) (*AgentResult, error) { panic(secretText) }, turn)
	if got := f.AwaitTaskFailures(1); got.GetMessage() != opaqueText() || got.GetStackTrace() != "" || got.GetCause() != nil {
		t.Errorf("the failed task records %s", got)
	}
	if strings.Contains(f.Dump(), "Smith") {
		t.Errorf("text in the history:\n%s", f.Dump())
	}
}

func TestErrorsToFailures(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	of := func(id string) converter.FailureConverter {
		return (&failureConverter{c: e.c}).WithSerializationContext(converter.WorkflowSerializationContext{WorkflowID: id})
	}
	type want struct {
		typ    string
		alert  reason
		retry  bool
		stored bool
	}
	for name, c := range map[string]struct {
		id   string
		err  error
		want want
	}{
		"an error":              {idOf(run), errors.New(secretText), want{retry: true, stored: true}},
		"non-retryable":         {idOf(run), temporal.NewNonRetryableApplicationError(secretText, "Bad", nil, secretText), want{typ: "Bad", stored: true}},
		"details and a cause":   {idOf(run), temporal.NewApplicationErrorWithCause("m", "T", errors.New(secretText), secretText), want{typ: "T", retry: true, stored: true}},
		"run closed":            {idOf(run), workerguard.RunClosed(), want{typ: workerguard.ErrTypeRunClosed}},
		"the sentinel":          {idOf(run), ErrRunEnded, want{typ: workerguard.ErrTypeRunClosed}},
		"opaque":                {idOf(run), workerguard.Opaque(false), want{typ: workerguard.ErrTypeOpaque, retry: true}},
		"run closed with text":  {idOf(run), temporal.NewNonRetryableApplicationError(secretText, workerguard.ErrTypeRunClosed, nil), want{typ: workerguard.ErrTypeOpaque, alert: reasonFailure}},
		"opaque with a detail":  {idOf(run), temporal.NewApplicationError("m", workerguard.ErrTypeOpaque, secretText), want{typ: workerguard.ErrTypeOpaque, alert: reasonFailure, retry: true}},
		"text as the type":      {idOf(run), temporal.NewApplicationError("m", secretText), want{typ: workerguard.ErrTypeOpaque, alert: reasonFailure, retry: true}},
		"unencodable detail":    {idOf(run), temporal.NewApplicationError(secretText, "T", func() {}), want{typ: workerguard.ErrTypeOpaque, alert: reasonCodec, retry: true}},
		"a malformed agent id":  {"t:" + tenantA.String() + ":nava.agent:x", errors.New(secretText), want{typ: workerguard.ErrTypeOpaque, alert: reasonTenant, retry: true}},
		"a refusal":             {idOf(run), &Denial{reasonMAC}, want{typ: workerguard.ErrTypeOpaque}},
		"a refusal to try anew": {idOf(run), &Denial{reasonStore}, want{typ: workerguard.ErrTypeOpaque, retry: true}},
	} {
		t.Run(name, func(t *testing.T) {
			before := e.metric(workerguard.DecisionsMetric)
			e.mem.purge(run, false)
			f := of(c.id).ErrorToFailure(c.err)
			if strings.Contains(f.String(), "Smith") {
				t.Errorf("text in %s", f)
			}
			info := f.GetApplicationFailureInfo()
			if info.GetType() != c.want.typ || info.GetNonRetryable() == c.want.retry {
				t.Errorf("got %s", f)
			}
			if stored := e.mem.rows(run) > 0; stored != c.want.stored {
				t.Errorf("stored %t, want %t", stored, c.want.stored)
			}
			after := e.metric(workerguard.DecisionsMetric)
			for k, n := range after {
				if n > before[k] && k != guardClaimCheck+"/"+string(c.want.alert) {
					t.Errorf("alert %s", k)
				}
			}
			if k := guardClaimCheck + "/" + string(c.want.alert); c.want.alert != "" && after[k] == before[k] {
				t.Errorf("no alert %s", k)
			}
		})
	}
	// Any other workflow's errors are recorded as before.
	err := errors.New("interpreter: x")
	if got, want := of(workerguard.WorkflowID(tenantA, "nava.interpreter", run.ID)).ErrorToFailure(err).String(), plainFailures().ErrorToFailure(err).String(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if of(idOf(run)).ErrorToFailure(nil) != nil {
		t.Error("nil has a failure")
	}
}

// CI-11: the SDK logs an activity's error and a workflow's panic, and the
// tracing interceptor records errors on its spans. None may show the text.
func TestErrorTextsStayOutOfLogsAndSpans(t *testing.T) {
	panics := func(context.Context, string) (string, error) { panic(anError()) }
	fails := func(context.Context, string) (string, error) { return "", anError() }
	textAsType := func(context.Context, string) (string, error) {
		return "", temporal.NewApplicationError("m", secretText, secretText)
	}
	for name, c := range map[string]struct {
		workflow   func(workflow.Context, AgentInput) (*AgentResult, error)
		activity   func(context.Context, string) (string, error)
		failsTask  bool
		log, shape string // the log line, and what it still says
		span       string // the span with the error
	}{
		"activity error": {
			workflow: oneTurn, activity: fails,
			log: "Activity error.", shape: "*errors.joinError", span: "RunActivity:turn",
		},
		"text as the type of an activity error": {
			workflow: oneTurn, activity: textAsType,
			log: "Activity error.", shape: "*internal.ApplicationError[?]", span: "RunActivity:turn",
		},
		"activity panic": {
			workflow: oneTurn, activity: panics,
			log: "worker tenant guard withheld a failure from the history", shape: "workerguard.activityPanic", span: "RunActivity:turn",
		},
		"workflow error": {
			workflow: func(workflow.Context, AgentInput) (*AgentResult, error) { return nil, anError() }, activity: turn,
			span: "RunWorkflow:nava.agent",
		},
		"workflow panic with an error": {
			workflow: func(workflow.Context, AgentInput) (*AgentResult, error) { panic(anError()) }, activity: turn,
			failsTask: true, log: "Workflow panic", shape: "panic: *errors.joinError",
		},
		"workflow panic with a text": {
			workflow: func(workflow.Context, AgentInput) (*AgentResult, error) { panic(secretText) }, activity: turn,
			failsTask: true, log: "Workflow panic", shape: "panic: string",
		},
		"workflow panic in a coroutine": {
			workflow: func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
				workflow.Go(ctx, func(workflow.Context) { panic(secretText) })
				return &AgentResult{RunID: in.RunID}, workflow.Sleep(ctx, time.Hour)
			}, activity: turn,
			failsTask: true, log: "Workflow panic", shape: "panic: string",
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			f := e.begin(e.newRun(tenantA), c.workflow, c.activity)
			if c.failsTask {
				f.AwaitTaskFailures(1)
			} else {
				f.AwaitClose()
			}
			e.wantNoText(f)
			if line := logLine(e.logs.String(), c.log); c.log != "" && !strings.Contains(line, c.shape) {
				t.Errorf("the log line %q doesn't say %q:\n%s", c.log, c.shape, line)
			} else if c.failsTask && !strings.Contains(line, "failure_test.go") {
				t.Errorf("the stack doesn't show where the panic was:\n%s", line)
			}
			if c.span == "" {
				return
			}
			for _, s := range e.spans.GetSpans() {
				if s.Name == c.span && s.Status.Code == codes.Error {
					return
				}
			}
			t.Errorf("no span %s with an error, so this test shows nothing", c.span)
		})
	}
}

// logLine is the first line of log with the message msg.
func logLine(log, msg string) string {
	for line := range strings.Lines(log) {
		if strings.Contains(line, `"msg":"`+msg+`"`) {
			return line
		}
	}
	return ""
}

// hidePanic knows the SDK's panic for a history that doesn't match the code by
// the name of a private type. If an SDK upgrade renames it, the failed task
// loses this cause.
func TestHistoryMismatchKeepsItsCause(t *testing.T) {
	e := newEnv(t, newMemory())
	run := e.newRun(tenantA)
	f := aitest.NewFrontend(t)
	stop := e.startWorker(f, agent(twoTurns, turn))
	f.Start(idOf(run), workerguard.AgentWorkflowType, tenantA.String(), plainOf(t, AgentInput{RunID: run.ID}))
	f.AwaitTimer()
	stop()

	// New code, with side effects that the history doesn't have.
	e.startWorker(f, agent(func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
		for range 5 {
			workflow.SideEffect(ctx, func(workflow.Context) any { return nil })
		}
		return twoTurns(ctx, in)
	}, turn))
	f.FireTimers()
	f.AwaitTaskFailures(1)
	f.Mu.Lock()
	cause := f.TaskFails[0].GetCause()
	f.Mu.Unlock()
	if want := enumspb.WORKFLOW_TASK_FAILED_CAUSE_NON_DETERMINISTIC_ERROR; cause != want {
		t.Errorf("the failed task's cause is %s, want %s", cause, want)
	}
	e.wantNoText(f)
}
