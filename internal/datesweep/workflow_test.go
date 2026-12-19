package datesweep_test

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
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// fakeActs stands in for Book and Sweep under their registered names.
type fakeActs struct {
	book  func(context.Context) error
	sweep func(context.Context) error

	mu         sync.Mutex
	bookCalls  int
	sweepCalls int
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
	}, activity.RegisterOptions{Name: datesweep.BookActivity})
	env.RegisterActivityWithOptions(func(ctx context.Context) error {
		f.mu.Lock()
		f.sweepCalls++
		f.mu.Unlock()
		if f.sweep == nil {
			return nil
		}
		return f.sweep(ctx)
	}, activity.RegisterOptions{Name: datesweep.SweepActivity})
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
	env.SetWorkerOptions(worker.Options{Interceptors: append([]interceptor.WorkerInterceptor{rec}, extra...)})
	tenant, o := uuid.New(), uuid.Must(uuid.NewV7())
	env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "t:" + tenant.String() + ":date.sweep:" + o.String()})
	datesweep.RegisterWorkflow(env)
	f.register(env)
	env.ExecuteWorkflow(datesweep.WorkflowType, outbox.Delivery{OutboxID: o, KindVersion: 1, Payload: []byte(`{}`)})
	if !env.IsWorkflowCompleted() {
		t.Fatal("the workflow did not complete")
	}
	return env, env.GetWorkflowError()
}

// The workflow runs Book, then Sweep, returns nothing, starts no child and
// never continues as new, on every path (ADR-019 annex 2, "Authorizer"; the
// Authorizer sees only the id, so this test enforces it).
func TestWorkflowBooksThenSweepsAndStartsNothing(t *testing.T) {
	for name, f := range map[string]*fakeActs{
		"both ok":      {},
		"sweep fails":  {sweep: func(context.Context) error { return errors.New("page read failed") }},
		"book retried": {book: retryOnce()},
	} {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{}
			_, err := runWorkflow(t, f, rec)
			if (err != nil) != (f.sweep != nil) {
				t.Errorf("workflow error %v", err)
			}
			if _, ok := errors.AsType[*workflow.ContinueAsNewError](err); ok || len(rec.children) != 0 || rec.continues != 0 {
				t.Errorf("children %v, continue-as-new %d; want none", rec.children, rec.continues)
			}
			if f.sweepCalls == 0 || len(rec.order) < 2 || rec.order[0] != datesweep.BookActivity || rec.order[1] != datesweep.SweepActivity {
				t.Errorf("activities %v (sweep ran %d), want Book then Sweep", rec.order, f.sweepCalls)
			}
		})
	}
}

// Sweep runs even when Book booked nothing; a retry of Book after its commit
// books nothing and returns nil, and Sweep still runs once.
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
	pb, ps := rec.options[datesweep.BookActivity].RetryPolicy, rec.options[datesweep.SweepActivity].RetryPolicy
	if pb == nil || pb.MaximumAttempts != 0 || pb.MaximumInterval != time.Minute {
		t.Errorf("Book retry policy %+v, want no attempt limit and a 1 min backoff cap", pb)
	}
	if ps == nil || ps.MaximumAttempts != 3 {
		t.Errorf("Sweep retry policy %+v, want 3 attempts", ps)
	}
	b, s := f.infos[datesweep.BookActivity], f.infos[datesweep.SweepActivity]
	if b.StartToCloseTimeout != 10*time.Second {
		t.Errorf("Book start-to-close %v, want 10s", b.StartToCloseTimeout)
	}
	if s.StartToCloseTimeout != 50*time.Minute || s.HeartbeatTimeout != time.Minute {
		t.Errorf("Sweep start-to-close %v heartbeat %v, want 50m and 1m", s.StartToCloseTimeout, s.HeartbeatTimeout)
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

func TestRunOf(t *testing.T) {
	tenant, o := uuid.New(), uuid.Must(uuid.NewV7())
	got, err := datesweep.RunOf("t:" + tenant.String() + ":date.sweep:" + o.String())
	if err != nil || got != o {
		t.Fatalf("RunOf = %s, %v; want %s", got, err, o)
	}
	for _, id := range []string{
		"t:" + tenant.String() + ":audit.seal:" + o.String(),
		"t:" + tenant.String() + ":date.sweep:" + strings.ToUpper(o.String()),
		"t:" + tenant.String() + ":date.sweep:" + uuid.Nil.String(),
		"date.sweep:" + o.String(),
		"t:" + tenant.String() + ":date.sweep:",
	} {
		if got, err := datesweep.RunOf(id); err == nil {
			t.Errorf("RunOf(%q) = %s, want an error", id, got)
		}
	}
}

// NAVA_DATE_SWEEP_INTERVAL: 1 minute to 1 hour, default 1 hour; anything
// else stops the worker at start.
func TestIntervalFromEnv(t *testing.T) {
	lookup := func(v string, set bool) func(string) (string, bool) {
		return func(k string) (string, bool) {
			if k != datesweep.IntervalEnv {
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
		got, err := datesweep.IntervalFromEnv(lookup(c.v, c.set))
		if (err == nil) != c.ok || (c.ok && got != c.want) {
			t.Errorf("%q (set %v): %v, %v; want %v, ok %v", c.v, c.set, got, err, c.want, c.ok)
		}
		if err != nil && strings.Contains(err.Error(), c.v) && c.v != "" && c.v != "0" {
			t.Errorf("%q: the error quotes the value: %v", c.v, err)
		}
	}
}
