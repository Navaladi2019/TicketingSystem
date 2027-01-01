package claimcheck

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The ways around the converter, from the security review. The SDK encodes some
// values without a workflow or activity context, and there the converter can't
// tell that they are a nava.agent's.

// Temporal's history is shared by all tenants, and a summary is an event's
// user_metadata in it.
func TestSummariesOfAnAgentHoldNoText(t *testing.T) {
	for name, wf := range map[string]func(workflow.Context, AgentInput) (*AgentResult, error){
		"activity": func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
			o := workflow.GetActivityOptions(withOptions(ctx))
			o.Summary = secretText
			err := workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, o), "turn", "prompt").Get(ctx, nil)
			return &AgentResult{RunID: in.RunID}, err
		},
		"timer": func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
			_ = workflow.NewTimerWithOptions(ctx, time.Hour, workflow.TimerOptions{Summary: secretText})
			err := workflow.ExecuteActivity(withOptions(ctx), "turn", "prompt").Get(ctx, nil)
			return &AgentResult{RunID: in.RunID}, err
		},
		"local activity": func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
			ctx = workflow.WithLocalActivityOptions(ctx, workflow.LocalActivityOptions{StartToCloseTimeout: time.Second, Summary: secretText})
			err := workflow.ExecuteLocalActivity(ctx, func(context.Context) error { return nil }).Get(ctx, nil)
			return &AgentResult{RunID: in.RunID}, err
		},
		"side effect": func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
			workflow.SideEffectWithOptions(ctx, workflow.SideEffectOptions{Summary: secretText}, func(workflow.Context) any { return nil })
			return &AgentResult{RunID: in.RunID}, nil
		},
		"await": func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
			workflow.Go(ctx, func(ctx workflow.Context) {
				_, _ = workflow.AwaitWithOptions(ctx, workflow.AwaitOptions{Timeout: time.Hour, TimerOptions: workflow.TimerOptions{Summary: secretText}},
					func() bool { return false })
			})
			err := workflow.ExecuteActivity(withOptions(ctx), "turn", "prompt").Get(ctx, nil)
			return &AgentResult{RunID: in.RunID}, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			f := e.begin(e.newRun(tenantA), wf, turn)
			f.Await("end or failed task", func() bool { return f.Closed || len(f.TaskFails) > 0 })
			if len(f.TaskFails) > 0 {
				t.Errorf("a summary failed the task:\n%s", f.Dump())
			}
			e.wantNoText(f)
		})
	}
}

// An activity that finishes later is completed through the client, which has no
// activity context.
func TestAsyncCompletionOfAnAgentHoldsNoText(t *testing.T) {
	for name, fail := range map[string]error{"result": nil, "error": errors.New(secretText)} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			f := e.begin(e.newRun(tenantA), oneTurn, func(ctx context.Context, _ string) (string, error) {
				var result any
				if fail == nil {
					result = secretText
				}
				token := activity.GetInfo(ctx).TaskToken
				if err := activity.GetClient(ctx).CompleteActivity(context.WithoutCancel(ctx), token, result, fail); err != nil {
					t.Log(err)
				}
				return "", activity.ErrResultPending
			})
			f.Await("end or failed task", func() bool { return f.Closed || len(f.TaskFails) > 0 })
			e.wantNoText(f)
		})
		t.Run(name+", from outside", func(t *testing.T) {
			e := newEnv(t, newMemory())
			f := e.begin(e.newRun(tenantA), oneTurn, func(ctx context.Context, _ string) (string, error) {
				var result any
				if fail == nil {
					result = secretText
				}
				token, c := activity.GetInfo(ctx).TaskToken, activity.GetClient(ctx)
				if err := c.CompleteActivity(context.Background(), token, result, fail); err != nil {
					return "", err // refused: nothing was sent
				}
				return "", activity.ErrResultPending
			})
			f.Await("end or failed task", func() bool { return f.Closed || len(f.TaskFails) > 0 })
			e.wantNoText(f)
		})
	}
}

// A local activity's result and error are in a marker.
func TestLocalActivityOfAnAgentHoldsNoText(t *testing.T) {
	for name, fail := range map[string]error{"result": nil, "error": errors.New(secretText)} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantA)
			f := e.begin(run, func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
				ctx = workflow.WithLocalActivityOptions(ctx, workflow.LocalActivityOptions{
					StartToCloseTimeout: time.Second, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
				})
				_ = workflow.ExecuteLocalActivity(ctx, func(context.Context) (string, error) { return secretText, fail }).Get(ctx, nil)
				return &AgentResult{RunID: in.RunID}, nil
			}, turn)
			f.Await("end or failed task", func() bool { return f.Closed || len(f.TaskFails) > 0 })
			e.wantNoText(f)
			if !strings.Contains(f.Dump(), "LocalActivity") {
				t.Errorf("no marker, so this shows nothing:\n%s", f.Dump())
			}
		})
	}
}

// ADR-012-E6 test 16 for an activity: the header says A, the workflow id B. The
// error text must not be stored in B's run either.
func TestActivityHeaderOfAnotherTenant(t *testing.T) {
	for name, header := range map[string]*commonpb.Payload{"tenant A": plainOf(t, tenantA.String()), "missing": nil} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			run := e.newRun(tenantB)
			f := aitest.NewFrontend(t)
			f.Hold = true
			e.startWorker(f, agent(oneTurn, func(context.Context, string) (string, error) {
				t.Error("the activity ran")
				return "", errors.New(secretText)
			}))
			f.Start(idOf(run), workerguard.AgentWorkflowType, tenantB.String(), plainOf(t, AgentInput{RunID: run.ID}))
			f.Await("activity", func() bool { return len(f.Activities) > 0 && f.Started == 0 })
			f.Mu.Lock()
			fields := map[string]*commonpb.Payload{}
			if header != nil {
				fields[workerguard.TenantHeader] = header
			}
			f.Activities[0].Header = &commonpb.Header{Fields: fields}
			e.store.take()
			rows := e.mem.rows(run)
			f.Hold = false
			f.Notify()
			f.Mu.Unlock()
			f.Await("failed activity", func() bool { return hasActivityFailure(f.Events) })
			if got := activityFailure(t, f); got.GetApplicationFailureInfo().GetType() != workerguard.ErrTypeOpaque {
				t.Errorf("the activity failed with %s", got)
			}
			if got := e.mem.rows(run); got != rows {
				t.Errorf("%d new rows in tenant B's run", got-rows)
			}
			if len(e.alerts()) == 0 {
				t.Error("no alert")
			}
		})
	}
}

// With the workflow's id the converter knows whose activity it is, and a
// workflow of another type isn't touched.
func TestClientReportsOnAnActivity(t *testing.T) {
	e := newEnv(t, newMemory())
	dc := &dataConverter{c: e.c}
	agentID := idOf(e.newRun(tenantA))
	for name, tc := range map[string]struct {
		id     string
		refuse bool
	}{
		"no workflow":      {"", true},
		"agent":            {agentID, true},
		"another workflow": {"t:" + tenantA.String() + ":nava.interpreter:x", false},
	} {
		t.Run(name, func(t *testing.T) {
			got := dc.WithSerializationContext(converter.ActivitySerializationContext{WorkflowID: tc.id})
			before := len(e.alerts())
			_, err := got.ToPayloads(secretText)
			_, err1 := got.ToPayload(secretText)
			if (err != nil) != tc.refuse || (err1 != nil) != tc.refuse {
				t.Errorf("got %v and %v, want refused = %v", err, err1, tc.refuse)
			}
			if alerted := len(e.alerts()) > before; alerted != tc.refuse {
				t.Errorf("alert = %v, want %v", alerted, tc.refuse)
			}
			if _, err := got.ToPayloads(nil); err != nil {
				t.Errorf("an empty value: %v", err)
			}
		})
	}
}

// Both options are part of the command, and no converter sees them.
func TestActivityOptionsOfAnAgentHoldNoText(t *testing.T) {
	for name, set := range map[string]func(*workflow.ActivityOptions){
		"activity id":  func(o *workflow.ActivityOptions) { o.ActivityID = secretText },
		"fairness key": func(o *workflow.ActivityOptions) { o.Priority.FairnessKey = secretText },
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, newMemory())
			f := e.begin(e.newRun(tenantA), func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
				o := workflow.GetActivityOptions(withOptions(ctx))
				set(&o)
				_ = workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, o), "turn", "prompt").Get(ctx, nil)
				return &AgentResult{RunID: in.RunID}, nil
			}, turn)
			f.Await("end or failed task", func() bool { return f.Closed || len(f.TaskFails) > 0 })
			e.wantNoText(f)
			if len(e.alerts()) == 0 {
				t.Error("no alert")
			}
		})
	}
}
