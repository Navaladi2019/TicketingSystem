package spike

// SP-3 (TICK-1340), Q2 interpreter side and Q4 retry timing. The workflow
// mirrors internal/workflow/interp: NextStep, continue-as-new only between
// NextStep and the wait, then one relative timer. Throwaway: kept as evidence, not built in CI.

import (
	"context"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

type waitIn struct {
	Instant   bool // false: WaitSeconds from NextStep's clock; true: deadline - workflow.Now
	ForceCAN  bool
	Continued bool
}

type waitDirective struct {
	End         bool
	WaitSeconds int32
	DeadlineMS  int64
}

type waitStub struct {
	mu       sync.Mutex
	deadline map[string]time.Time
	ended    map[string]time.Time
	started  map[string]chan struct{}
	attempt0 map[string]time.Time
}

func (s *waitStub) nextStep(ctx context.Context) (waitDirective, error) {
	id := activity.GetInfo(ctx).WorkflowExecution.ID
	s.mu.Lock()
	due := s.deadline[id]
	if ch := s.started[id]; ch != nil {
		close(ch)
		s.started[id] = nil
	}
	s.mu.Unlock()
	time.Sleep(1500 * time.Millisecond) // the window in which the workflow worker dies
	now := time.Now()                   // RFC D11: now from NextStep
	if !now.Before(due) {
		s.mu.Lock()
		s.ended[id] = now
		s.mu.Unlock()
		return waitDirective{End: true}, nil
	}
	return waitDirective{WaitSeconds: int32(math.Ceil(due.Sub(now).Seconds())), DeadlineMS: due.UnixMilli()}, nil
}

func waitWF(ctx workflow.Context, in waitIn) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{TaskQueue: "sp3-act", StartToCloseTimeout: 10 * time.Second})
	for {
		var d waitDirective
		if err := workflow.ExecuteActivity(ctx, "sp3.NextStep").Get(ctx, &d); err != nil {
			return err
		}
		if d.End {
			return nil
		}
		if in.ForceCAN && !in.Continued {
			in.Continued = true
			return workflow.NewContinueAsNewError(ctx, "sp3.wait", in)
		}
		wait := time.Duration(d.WaitSeconds) * time.Second
		if in.Instant {
			wait = time.UnixMilli(d.DeadlineMS).Sub(workflow.Now(ctx))
			if wait < time.Second {
				wait = time.Second
			}
		}
		if err := workflow.NewTimer(ctx, wait).Get(ctx, nil); err != nil {
			return err
		}
	}
}

func TestSP3AsyncWaitDeadline(t *testing.T) {
	stub := &waitStub{deadline: map[string]time.Time{}, ended: map[string]time.Time{}, started: map[string]chan struct{}{}}
	act := worker.New(st.bare, "sp3-act", worker.Options{})
	act.RegisterActivityWithOptions(stub.nextStep, activity.RegisterOptions{Name: "sp3.NextStep"})
	if err := act.Start(); err != nil {
		t.Fatal(err)
	}
	defer act.Stop()
	newWF := func() worker.Worker {
		w := worker.New(st.bare, "sp3-wf", worker.Options{})
		w.RegisterWorkflowWithOptions(waitWF, workflow.RegisterOptions{Name: "sp3.wait"})
		if err := w.Start(); err != nil {
			t.Fatal(err)
		}
		return w
	}
	const horizon, outage = 10 * time.Second, 6 * time.Second
	for _, c := range []struct {
		name             string
		in               waitIn
		outage           bool
		maxLate, minLate time.Duration
	}{
		{"nextstep_now/continue_as_new", waitIn{ForceCAN: true}, false, 2 * time.Second, 0},
		{"nextstep_now/worker_outage", waitIn{}, true, 99 * time.Second, 4 * time.Second},
		{"workflow_now/worker_outage", waitIn{Instant: true}, true, 2 * time.Second, 0},
		{"workflow_now/continue_as_new", waitIn{Instant: true, ForceCAN: true}, false, 2 * time.Second, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWF()
			id := "sp3-wait-" + uuid.NewString()
			ch := make(chan struct{})
			due := time.Now().Add(horizon)
			stub.mu.Lock()
			stub.deadline[id], stub.started[id] = due, ch
			stub.mu.Unlock()
			run, err := st.bare.ExecuteWorkflow(t.Context(), client.StartWorkflowOptions{ID: id, TaskQueue: "sp3-wf"}, "sp3.wait", c.in)
			if err != nil {
				t.Fatal(err)
			}
			if c.outage {
				<-ch
				w.Stop() // dies while NextStep runs
				time.Sleep(outage)
				w = newWF()
			}
			defer w.Stop()
			if err := st.bare.GetWorkflow(t.Context(), id, "").Get(t.Context(), nil); err != nil {
				t.Fatal(err)
			}
			_ = run
			stub.mu.Lock()
			late := stub.ended[id].Sub(due)
			stub.mu.Unlock()
			runs := len(chain(t, id))
			t.Logf("SP3-Q2b case=%s runs=%d outage=%v deadline_late_by=%s", c.name, runs, c.outage, late.Round(100*time.Millisecond))
			if late > c.maxLate || late < c.minLate {
				t.Errorf("late by %s, want %s..%s", late, c.minLate, c.maxLate)
			}
		})
	}
}

// Q4 timing: E2-1 refuses a retry within the guard window of the last
// attempt; D6 gives ext_start 3 attempts. With the SDK's default backoff
// (1 s, x2) a fast failure uses all three inside the window. The window is
// scaled from 30 s to 6 s.
func TestSP3RetryWindowVsAttempts(t *testing.T) {
	const window = 6 * time.Second
	var mu sync.Mutex
	opened := map[string]time.Time{}
	sent := map[string]int{}
	extStart := func(ctx context.Context, useDelay bool) (string, error) {
		info := activity.GetInfo(ctx)
		id := info.WorkflowExecution.ID
		mu.Lock()
		defer mu.Unlock()
		at, retry := opened[id]
		if !retry {
			opened[id] = time.Now()                   // attempt row committed before the send
			sent[id]++                                // the remote takes the message and stages its action...
			return "", errors.New("connection reset") // ...and the reply is lost
		}
		if age := time.Since(at); age < window {
			if useDelay {
				return "", temporal.NewApplicationErrorWithOptions("too early", "retry_window", temporal.ApplicationErrorOptions{NextRetryDelay: window - age + 200*time.Millisecond})
			}
			return "", temporal.NewApplicationError("too early", "retry_window")
		}
		return "landed: no second send", nil // GetTask shows the first send
	}
	wf := func(ctx workflow.Context, useDelay bool) (string, error) {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: 20 * time.Second, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 3}, // D6
		})
		var out string
		err := workflow.ExecuteActivity(ctx, "sp3.ExtStart", useDelay).Get(ctx, &out)
		return out, err
	}
	w := worker.New(st.bare, "sp3-ext", worker.Options{})
	w.RegisterWorkflowWithOptions(wf, workflow.RegisterOptions{Name: "sp3.ext"})
	w.RegisterActivityWithOptions(extStart, activity.RegisterOptions{Name: "sp3.ExtStart"})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	for _, useDelay := range []bool{false, true} {
		id := "sp3-ext-" + uuid.NewString()
		begin := time.Now()
		run, err := st.bare.ExecuteWorkflow(t.Context(), client.StartWorkflowOptions{ID: id, TaskQueue: "sp3-ext"}, "sp3.ext", useDelay)
		if err != nil {
			t.Fatal(err)
		}
		var out string
		err = run.Get(t.Context(), &out)
		mu.Lock()
		n := sent[id]
		mu.Unlock()
		t.Logf("SP3-Q4 next_retry_delay=%v result=%q err=%v sends=%d elapsed=%s", useDelay, out, err, n, time.Since(begin).Round(100*time.Millisecond))
		if useDelay && (err != nil || n != 1) {
			t.Errorf("with NextRetryDelay: err %v, sends %d", err, n)
		}
		if !useDelay && err == nil {
			t.Error("default backoff did not exhaust the attempts: the finding did not reproduce")
		}
	}
}
