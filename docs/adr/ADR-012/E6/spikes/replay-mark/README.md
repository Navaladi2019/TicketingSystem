# Check: can a replay mark reach a history? (ADR-012-E6, E6-7 (a))

Written and run by the Security & Multi-Tenancy Reviewer on 2026-12-26 (TICK-1348): Temporal's dev server, SDK v1.49.0, worker's cache off, so every step was a full replay. A stand-in converter wrote the mark whenever `IsReplaying` was true.

| Workflow | Encodes during a replay | Events with a mark |
|---|---|---|
| Activities, side effects, timers, a child, continue-as-new returned at once | 20 | 0 of 50 |
| Continue-as-new built, then a wait, then returned | 1 | **1 of 10** |

**Result:** yes, in one case. `NewContinueAsNewError` encodes its input at once, but the SDK sends it only when the workflow returns. If the workflow waits in between, the input can be built during a replay and sent after it. E6-7 (a) therefore forbids the wait, and the guard checks the input again at the return.

The [test](#test) is below. The details are in [the review](../../critique/security-round2.md). Not covered: ADK, the real converter and guard.

## Test

```go
package spike

// Can a value encoded while workflow.IsReplaying is true reach the history?
import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"sync/atomic"
)

var marks atomic.Int64

type dc struct {
	converter.DataConverter
	ctx workflow.Context
}

func (d dc) WithWorkflowContext(ctx workflow.Context) converter.DataConverter {
	return dc{d.DataConverter, ctx}
}
func (d dc) WithContext(context.Context) converter.DataConverter { return dc{d.DataConverter, nil} }
func (d dc) ToPayload(v any) (*commonpb.Payload, error) {
	if d.ctx != nil && workflow.IsReplaying(d.ctx) {
		marks.Add(1)
		return d.DataConverter.ToPayload("REPLAY-MARK")
	}
	return d.DataConverter.ToPayload(v)
}
func (d dc) ToPayloads(vs ...any) (*commonpb.Payloads, error) {
	out := &commonpb.Payloads{}
	for _, v := range vs {
		p, err := d.ToPayload(v)
		if err != nil {
			return nil, err
		}
		out.Payloads = append(out.Payloads, p)
	}
	return out, nil
}

func echo(_ context.Context, s string) (string, error) { return s, nil }

func opts(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 5 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
}

func child(ctx workflow.Context, s string) (string, error) { return s, nil }

// normal: every command is built and sent in the same step.
func normal(ctx workflow.Context, s string) (string, error) {
	ctx = opts(ctx)
	if s == "second" {
		return "done", nil
	}
	var r string
	for i := 0; i < 3; i++ {
		if err := workflow.ExecuteActivity(ctx, "echo", "text").Get(ctx, &r); err != nil {
			return "", err
		}
		_ = workflow.SideEffect(ctx, func(workflow.Context) any { return "side" }).Get(&r)
		_ = workflow.Sleep(ctx, 50*time.Millisecond)
	}
	if err := workflow.ExecuteChildWorkflow(ctx, "child", "text").Get(ctx, &r); err != nil {
		return "", err
	}
	return "", workflow.NewContinueAsNewError(ctx, "normal", "second")
}

// early: the continue-as-new is built, then the workflow waits, then returns it.
func early(ctx workflow.Context, s string) (string, error) {
	if s != "first" {
		return "got " + s, nil
	}
	can := workflow.NewContinueAsNewError(ctx, "early", "second")
	_ = workflow.Sleep(ctx, 50*time.Millisecond)
	return "", can
}

func TestMark(t *testing.T) {
	worker.SetStickyWorkflowCacheSize(0) // every step is a full replay
	srv, err := testsuite.StartDevServer(context.Background(), testsuite.DevServerOptions{LogLevel: "error"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = srv.Stop() }()
	cl, err := client.Dial(client.Options{HostPort: srv.FrontendHostPort(), DataConverter: dc{converter.GetDefaultDataConverter(), nil}})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	w := worker.New(cl, "q", worker.Options{})
	w.RegisterWorkflowWithOptions(normal, workflow.RegisterOptions{Name: "normal"})
	w.RegisterWorkflowWithOptions(early, workflow.RegisterOptions{Name: "early"})
	w.RegisterWorkflowWithOptions(child, workflow.RegisterOptions{Name: "child"})
	w.RegisterActivityWithOptions(echo, activity.RegisterOptions{Name: "echo"})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	for _, name := range []string{"normal", "early"} {
		marks.Store(0)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		run, err := cl.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: name, TaskQueue: "q"}, name, "first")
		if err != nil {
			t.Fatal(err)
		}
		first := run.GetRunID()
		var got string
		err = run.Get(ctx, &got)
		var te *temporal.TimeoutError
		_ = errors.As(err, &te)
		var events, hits, failed int
		it := cl.GetWorkflowHistory(ctx, name, first, false, enumspb.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for it.HasNext() {
			e, err := it.Next()
			if err != nil {
				t.Fatal(err)
			}
			events++
			if e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_FAILED {
				failed++
			}
			if strings.Contains(e.String(), "REPLAY-MARK") {
				hits++
				t.Logf("  %s: mark in %s", name, e.GetEventType())
			}
		}
		t.Logf("%s: result=%q err=%v encodes-in-replay=%d events=%d failed-tasks=%d events-with-mark=%d", name, got, err, marks.Load(), events, failed, hits)
		cancel()
	}
}
```
