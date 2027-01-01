package claimcheck

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/proto"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/seal"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/backfill"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// same is the claim-check converter, compared at every call with the one the
// workers have without it.
type same struct {
	converter.DataConverter
	t        *testing.T
	compared *atomic.Int64
}

func (s same) WithWorkflowContext(ctx workflow.Context) converter.DataConverter {
	return same{s.DataConverter.(workflow.ContextAware).WithWorkflowContext(ctx), s.t, s.compared} //nolint:forcetypeassert // it is
}

func (s same) WithContext(ctx context.Context) converter.DataConverter {
	return same{s.DataConverter.(workflow.ContextAware).WithContext(ctx), s.t, s.compared} //nolint:forcetypeassert // it is
}

func (s same) compare(got, want proto.Message, gotErr, wantErr error) {
	s.compared.Add(1)
	if (gotErr == nil) != (wantErr == nil) || !proto.Equal(got, want) {
		s.t.Errorf("got %v %v, want %v %v", got, gotErr, want, wantErr)
	}
}

func (s same) ToPayload(v any) (*commonpb.Payload, error) {
	got, err := s.DataConverter.ToPayload(v)
	want, wantErr := workerguard.DataConverter().ToPayload(v)
	s.compare(got, want, err, wantErr)
	return got, err
}

func (s same) ToPayloads(vs ...any) (*commonpb.Payloads, error) {
	got, err := s.DataConverter.ToPayloads(vs...)
	want, wantErr := workerguard.DataConverter().ToPayloads(vs...)
	s.compare(got, want, err, wantErr)
	return got, err
}

// The recorded histories of every other workflow on the worker replay as
// before, and every payload has the bytes it had.
func TestOtherWorkflowsReplayUnchanged(t *testing.T) {
	for dir, register := range map[string]func(worker.WorkflowReplayer){
		"../../workflow/testdata/histories":            func(r worker.WorkflowReplayer) { interp.RegisterWorkflow(r) },
		"../../audit/seal/testdata/histories":          func(r worker.WorkflowReplayer) { seal.RegisterWorkflow(r) },
		"../../fieldindex/backfill/testdata/histories": func(r worker.WorkflowReplayer) { backfill.RegisterWorkflow(r) },
	} {
		paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
		if err != nil || len(paths) == 0 {
			t.Fatalf("no histories in %s: %v", dir, err)
		}
		var compared atomic.Int64
		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				h, err := client.HistoryFromJSON(bytes.NewReader(b), client.HistoryJSONOptions{})
				if err != nil {
					t.Fatal(err)
				}
				e := newEnv(t, newMemory())
				var o client.Options
				e.c.ConfigureClient(&o)
				wo := WorkerOptions(worker.Options{}, e.guard, &shim{c: e.c})
				r, err := worker.NewWorkflowReplayerWithOptions(worker.WorkflowReplayerOptions{
					Interceptors: wo.Interceptors, ContextPropagators: []workflow.ContextPropagator{workerguard.Propagator{}},
					DataConverter: same{o.DataConverter, t, &compared}, FailureConverter: o.FailureConverter,
				})
				if err != nil {
					t.Fatal(err)
				}
				register(r)
				if err := r.ReplayWorkflowHistoryWithOptions(nil, h, worker.ReplayWorkflowHistoryOptions{OriginalExecution: workflow.Execution{
					ID: h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes().GetWorkflowId(), RunID: "replay",
				}}); err != nil {
					t.Error(err)
				}
				e.wantNoAlerts()
				if got := e.store.take(); got != (counts{}) {
					t.Errorf("the store was asked: %+v", got)
				}
			})
		}
		if compared.Load() == 0 {
			t.Errorf("%s: no payload was compared", dir)
		}
	}
}

// An activity of another workflow type on the same worker.
func TestOtherWorkflowTypesPassUnchanged(t *testing.T) {
	type ref struct {
		ID string `json:"id"`
	}
	e := newEnv(t, newMemory())
	f := aitest.NewFrontend(t)
	wo := WorkerOptions(worker.Options{}, e.guard, &shim{c: e.c})
	wo.Interceptors = wo.Interceptors[len(wo.Interceptors)-1:] // the guard has rules for the values
	id := ref{"0192f3a0-0000-7000-8000-000000000001"}
	e.startWorkerWith(f, wo, func(w worker.Worker) {
		w.RegisterWorkflowWithOptions(func(ctx workflow.Context, in ref) (out ref, err error) {
			err = workflow.ExecuteActivity(withOptions(ctx), "echo", in).Get(ctx, &out)
			return out, err
		}, workflow.RegisterOptions{Name: "nava.other"})
		w.RegisterActivityWithOptions(func(_ context.Context, in ref) (ref, error) { return in, nil }, activity.RegisterOptions{Name: "echo"})
	})
	f.Start(workerguard.WorkflowID(tenantA, "nava.other", e.newRun(tenantA).ID), "nava.other", tenantA.String(), plainOf(t, id))
	last := f.AwaitClose()
	want := plainOf(t, id)
	for _, ev := range append(f.History(), last) {
		for _, ps := range []*commonpb.Payloads{
			ev.GetActivityTaskScheduledEventAttributes().GetInput(), ev.GetActivityTaskCompletedEventAttributes().GetResult(),
			ev.GetWorkflowExecutionCompletedEventAttributes().GetResult(),
		} {
			if ps != nil && !proto.Equal(ps.GetPayloads()[0], want) {
				t.Errorf("event %s", ev)
			}
		}
	}
	if last.GetWorkflowExecutionCompletedEventAttributes() == nil || e.store.take() != (counts{}) {
		t.Errorf("ended with %s, or the store was asked", last)
	}
}

// loopOf is an agent step of n turns, each a model call and two tool calls,
// then a sleep, then one more model call.
func loopOf(n int) any {
	return func(ctx workflow.Context, in AgentInput) (*AgentResult, error) {
		ctx = withOptions(ctx)
		call := func(prompt string) workflow.Future { return workflow.ExecuteActivity(ctx, "turn", prompt) }
		answer := ""
		for i := range n {
			if err := call("turn "+strconv.Itoa(i)+" "+secretText).Get(ctx, &answer); err != nil {
				return nil, err
			}
			tools := []workflow.Future{call("tool a " + answer), call("tool b " + answer)}
			for _, f := range tools {
				if err := f.Get(ctx, &answer); err != nil {
					return nil, err
				}
			}
		}
		if err := workflow.Sleep(ctx, time.Hour); err != nil {
			return nil, err
		}
		if err := call("last "+answer).Get(ctx, &answer); err != nil {
			return nil, err
		}
		return &AgentResult{RunID: in.RunID}, nil
	}
}

// TestColdReplayBudget (docs/budgets.md): a history of about 2,800 events (the
// continue-as-new threshold of 2,000 and one full step of 776), an empty cache
// and a second per call of the store. The whole replay, and the next command's
// new text, fit into one workflow task of 10 s, with at most 5 s in the store.
func TestColdReplayBudget(t *testing.T) {
	const (
		delay     = time.Second
		wantTotal = 10 * time.Second
		wantStore = 5 * time.Second
	)
	measure := func(turns, atLeast int) counts {
		e := newEnv(t, newMemory())
		run := e.newRun(tenantA)
		f := aitest.NewFrontend(t)
		f.Sticky = true // build the history without replays
		stop := e.startWorker(f, agent(loopOf(turns), turn))
		f.Start(idOf(run), workerguard.AgentWorkflowType, tenantA.String(), plainOf(t, AgentInput{RunID: run.ID}))
		f.AwaitTimer()
		stop()
		events := len(f.History())
		if events < atLeast {
			t.Fatalf("%d turns make %d events, want %d", turns, events, atLeast)
		}

		// Another worker process: nothing in its cache.
		f.Mu.Lock()
		f.Sticky = false
		f.Hold = true // the new activity would use the store too
		f.RunID = "cold-" + f.RunID
		f.Mu.Unlock()
		e.store.set(false, delay)
		e.store.take()
		e.startWorker(f, agent(loopOf(turns), turn))
		begun := time.Now()
		f.FireTimers()
		f.Await("end of the replay", func() bool {
			return f.Started == 0 && !f.TaskDue && len(f.TaskFails) == 0 && lastScheduled(f.Events) > events
		})
		took := time.Since(begun)
		got := e.store.take()
		inStore := time.Duration(got.loads+got.saves+got.states) * delay
		t.Logf("%d turns, %d events, %d texts: replay and one new command in %s, %s of it in the store (%d reads, %d writes)",
			turns, events, e.mem.rows(run), took.Round(10*time.Millisecond), inStore, got.loads, got.saves)
		if took > wantTotal || inStore > wantStore {
			t.Errorf("over the budget of %s, and %s in the store", wantTotal, wantStore)
		}
		if n := f.FailedTasks(); n != 0 {
			t.Errorf("%d workflow tasks failed", n)
		}
		e.wantNoAlerts()
		return got
	}
	small, large := measure(10, 100), measure(170, 2776) // how many tasks the events take varies a little
	if small != large {
		t.Errorf("the round trips grow with the turns: %+v, then %+v", small, large)
	}
}

func lastScheduled(events []*historypb.HistoryEvent) int {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].GetActivityTaskScheduledEventAttributes() != nil {
			return i + 1
		}
	}
	return 0
}
