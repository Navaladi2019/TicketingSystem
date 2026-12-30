package runcheck_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
)

// fakeActs stands in for Book and Check under their registered names.
type fakeActs struct {
	book  func(context.Context) error
	check func(context.Context) error

	mu         sync.Mutex
	bookCalls  int
	checkCalls int
	infos      map[string]activity.Info
}

func (f *fakeActs) register(env *testsuite.TestWorkflowEnvironment) {
	env.RegisterActivityWithOptions(func(ctx context.Context) error {
		f.mu.Lock()
		f.bookCalls++
		f.mu.Unlock()
		if f.book == nil {
			return nil
		}
		return f.book(ctx)
	}, activity.RegisterOptions{Name: runcheck.BookActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context) error {
		f.mu.Lock()
		f.checkCalls++
		f.mu.Unlock()
		if f.check == nil {
			return nil
		}
		return f.check(ctx)
	}, activity.RegisterOptions{Name: runcheck.CheckActivity})
	f.infos = map[string]activity.Info{}
	env.SetOnActivityStartedListener(func(info *activity.Info, _ context.Context, _ converter.EncodedValues) {
		f.mu.Lock()
		f.infos[info.ActivityType.Name] = *info
		f.mu.Unlock()
	})
}

// recorder records the commands the workflow asks for.
type recorder struct {
	interceptor.WorkerInterceptorBase
	mu        sync.Mutex
	children  []string
	continues int
	order     []string
	options   map[string]workflow.ActivityOptions
}

func (r *recorder) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	return &recIn{Next: next, r: r}
}

type recIn struct {
	interceptor.WorkflowInboundInterceptorBase
	r *recorder
}

func (i *recIn) Init(out interceptor.WorkflowOutboundInterceptor) error {
	return i.Next.Init(&recOut{Next: out, r: i.r})
}

type recOut struct {
	interceptor.WorkflowOutboundInterceptorBase
	r *recorder
}

func (o *recOut) ExecuteActivity(ctx workflow.Context, activityType string, args ...any) workflow.Future {
	o.r.mu.Lock()
	o.r.order = append(o.r.order, activityType)
	if o.r.options == nil {
		o.r.options = map[string]workflow.ActivityOptions{}
	}
	o.r.options[activityType] = workflow.GetActivityOptions(ctx)
	o.r.mu.Unlock()
	return o.Next.ExecuteActivity(ctx, activityType, args...)
}

func (o *recOut) ExecuteChildWorkflow(ctx workflow.Context, t string, args ...any) workflow.ChildWorkflowFuture {
	o.r.mu.Lock()
	o.r.children = append(o.r.children, t)
	o.r.mu.Unlock()
	return o.Next.ExecuteChildWorkflow(ctx, t, args...)
}

func (o *recOut) NewContinueAsNewError(ctx workflow.Context, wfn any, args ...any) error {
	o.r.mu.Lock()
	o.r.continues++
	o.r.mu.Unlock()
	return o.Next.NewContinueAsNewError(ctx, wfn, args...)
}

func runWorkflow(t *testing.T, f *fakeActs, rec *recorder, extra ...interceptor.WorkerInterceptor) (*testsuite.TestWorkflowEnvironment, error) {
	t.Helper()
	var s testsuite.WorkflowTestSuite
	env := s.NewTestWorkflowEnvironment()
	env.SetWorkerOptions(worker.Options{DeadlockDetectionTimeout: time.Minute, Interceptors: append([]interceptor.WorkerInterceptor{rec}, extra...)})
	tenant, o := uuid.New(), uuid.Must(uuid.NewV7())
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "t:" + tenant.String() + ":run.check:" + o.String()})
	runcheck.RegisterWorkflow(env)
	f.register(env)
	env.ExecuteWorkflow(runcheck.WorkflowType, outbox.Delivery{OutboxID: o, KindVersion: 1, Payload: []byte(`{}`)})
	if !env.IsWorkflowCompleted() {
		t.Fatal("the workflow did not complete")
	}
	return env, env.GetWorkflowError()
}

// The workflow runs Book, then Check, returns nothing, starts no child and
// never continues as new, on every path (ADR-024 D7; the
// Authorizer sees only the id, so this test enforces it).
func TestWorkflowBooksThenChecksAndStartsNothing(t *testing.T) {
	for name, f := range map[string]*fakeActs{
		"both ok":      {},
		"check fails":  {check: func(context.Context) error { return errors.New("page read failed") }},
		"book retried": {book: retryOnce()},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{}
			_, err := runWorkflow(t, f, rec)
			if (err != nil) != (f.check != nil) {
				t.Errorf("workflow error %v", err)
			}
			if _, ok := errors.AsType[*workflow.ContinueAsNewError](err); ok || len(rec.children) != 0 || rec.continues != 0 {
				t.Errorf("children %v, continue-as-new %d; want none", rec.children, rec.continues)
			}
			if f.checkCalls == 0 || len(rec.order) < 2 || rec.order[0] != runcheck.BookActivity || rec.order[1] != runcheck.CheckActivity {
				t.Errorf("activities %v (check ran %d), want Book then Check", rec.order, f.checkCalls)
			}
		})
	}
}

// A Book that can never succeed, such as one the guard refuses, ends the
// workflow with its error and without a Check.
func TestWorkflowEndsWhenBookIsRefused(t *testing.T) {
	f := &fakeActs{book: func(context.Context) error {
		return temporal.NewNonRetryableApplicationError("refused", "refused", nil)
	}}
	if _, err := runWorkflow(t, f, &recorder{}); err == nil {
		t.Error("the workflow succeeded")
	}
	if f.bookCalls != 1 || f.checkCalls != 0 {
		t.Errorf("Book ran %d times and Check %d, want 1 and 0", f.bookCalls, f.checkCalls)
	}
}

// Check runs even when Book booked nothing; a retry of Book after its commit
// books nothing and returns nil, and Check still runs once.
func retryOnce() func(context.Context) error {
	return func(ctx context.Context) error {
		if activity.GetInfo(ctx).Attempt == 1 {
			return errors.New("worker lost after commit")
		}
		return nil
	}
}

func TestWorkflowActivityOptions(t *testing.T) {
	f := &fakeActs{}
	rec := &recorder{}
	if _, err := runWorkflow(t, f, rec); err != nil {
		t.Fatal(err)
	}
	pb, ps := rec.options[runcheck.BookActivity].RetryPolicy, rec.options[runcheck.CheckActivity].RetryPolicy
	if pb == nil || pb.MaximumAttempts != 0 || pb.MaximumInterval != time.Minute {
		t.Errorf("Book retry policy %+v, want no attempt limit and a 1 min backoff cap", pb)
	}
	if ps == nil || ps.MaximumAttempts != 3 {
		t.Errorf("Check retry policy %+v, want 3 attempts", ps)
	}
	b, s := f.infos[runcheck.BookActivity], f.infos[runcheck.CheckActivity]
	if b.StartToCloseTimeout != 10*time.Second {
		t.Errorf("Book start-to-close %v, want 10s", b.StartToCloseTimeout)
	}
	if s.StartToCloseTimeout != 50*time.Minute || s.HeartbeatTimeout != time.Minute {
		t.Errorf("Check start-to-close %v heartbeat %v, want 50m and 1m", s.StartToCloseTimeout, s.HeartbeatTimeout)
	}
}

// The workflow's result is nothing: no date, count or text reaches the
// history from a successful run.
func TestWorkflowReturnsNothing(t *testing.T) {
	env, err := runWorkflow(t, &fakeActs{}, &recorder{})
	if err != nil {
		t.Fatal(err)
	}
	// A workflow that returns only an error records no result payload.
	var out any
	if err := env.GetWorkflowResult(&out); err == nil || !strings.Contains(err.Error(), "no data available") {
		t.Errorf("result %v (%v), want no data", out, err)
	}
}

// NAVA_RUN_CHECK_INTERVAL: 1 minute to 1 hour, default 1 hour; anything
// else stops the worker at start.
func TestIntervalFromEnv(t *testing.T) {
	lookup := func(v string, set bool) func(string) (string, bool) {
		return func(k string) (string, bool) {
			if k != runcheck.IntervalEnv {
				return "", false
			}
			return v, set
		}
	}
	for _, c := range []struct {
		v    string
		set  bool
		want time.Duration
		ok   bool
	}{
		{"", false, time.Hour, true},
		{"", true, time.Hour, true},
		{"1m", true, time.Minute, true},
		{"60m", true, time.Hour, true},
		{"15m", true, 15 * time.Minute, true},
		{"59s", true, 0, false},
		{"61m", true, 0, false},
		{"0", true, 0, false},
		{"-5m", true, 0, false},
		{"hourly", true, 0, false},
	} {
		got, err := runcheck.IntervalFromEnv(lookup(c.v, c.set))
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("%q (set %v): %v, %v; want %v, ok %v", c.v, c.set, got, err, c.want, c.ok)
		}
		if err != nil && strings.Contains(err.Error(), c.v) && c.v != "" && c.v != "0" {
			t.Errorf("%q: the error quotes the value: %v", c.v, err)
		}
	}
}
