//go:build integration

// CI-6 (ADR-016 D6, TICK-1490) over the real ports on a real PostgreSQL, as
// nava_worker under RLS and behind the real worker guard: a tenant suspended
// by SQL as nava_onboard has its workflow held at the next step, and the
// workflow goes on after reactivation. The clock is the test environment's,
// so the 24 hours are simulated.

package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/interceptor"
	"go.temporal.io/sdk/testsuite"
	sdkworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// pausedApplyDefinition writes once, an hour after it starts.
const pausedApplyDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "pause", "steps": [
    {"key": "pause", "type": "timer", "duration": "PT1H", "next": "apply"},
    {"key": "apply", "type": "update_record", "set": {"summary": "applied"}, "next": "done"},
    {"key": "done", "type": "end"}]}`

// guardLog collects the guard's log lines.
type guardLog struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *guardLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *guardLog) alerts() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Count(l.b.String(), `"alert":true`)
}

// signalHeader stands in for the relay's client: it puts the tenant's header on
// every signal, which the test environment sends without one.
type signalHeader struct {
	interceptor.WorkerInterceptorBase
	tenant uuid.UUID
}

func (s *signalHeader) InterceptWorkflow(_ workflow.Context, next interceptor.WorkflowInboundInterceptor) interceptor.WorkflowInboundInterceptor {
	in := &signalHeaderInbound{tenant: s.tenant}
	in.Next = next
	return in
}

type signalHeaderInbound struct {
	interceptor.WorkflowInboundInterceptorBase
	tenant uuid.UUID
}

func (s *signalHeaderInbound) HandleSignal(ctx workflow.Context, in *interceptor.HandleSignalInput) error {
	if fields := interceptor.WorkflowHeader(ctx); fields != nil {
		p, err := converter.GetDefaultDataConverter().ToPayload(s.tenant.String())
		if err != nil {
			return err
		}
		fields[workerguard.TenantHeader] = p
	}
	return s.Next.HandleSignal(ctx, in)
}

// interpRun is one nava.interpreter run of a tenant on a test environment
// wired as cmd/nava-worker wires its worker: the guard, the Propagator and
// the database ports.
type interpRun struct {
	env    *testsuite.TestWorkflowEnvironment
	logs   *guardLog
	tenant uuid.UUID
	record uuid.UUID
	ref    uuid.UUID
	start  outbox.Delivery
	// acts are the registered activities; a test may replace a port before it
	// starts the workflow.
	acts *interp.Activities
	w    worker
	v    *interp.Version
}

func newInterpRun(t *testing.T, e env, w worker, f tenantFixture, v *interp.Version) *interpRun {
	t.Helper()
	created := mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "printer"})
	r := &interpRun{logs: &guardLog{}, tenant: f.id, record: created.RecordID, w: w, v: v}
	r.ref, _ = openRun(t, e, f, r.record, false)
	cause := seedCauseRow(t, e, f.id, r.ref, uuid.New(), 0, time.Now())
	payload, err := json.Marshal(map[string]uuid.UUID{"definition_version_id": uuid.New(), "record_id": r.record})
	if err != nil {
		t.Fatal(err)
	}
	r.start = outbox.Delivery{OutboxID: cause, KindVersion: 1, Payload: payload}
	r.wire(t)
	return r
}

// wire gives r a new test environment on the same run, as the worker that
// takes up the run after a continue-as-new has.
func (r *interpRun) wire(t *testing.T) {
	t.Helper()
	g, err := workerguard.New(slog.New(slog.NewJSONHandler(r.logs, nil)), sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	var suite testsuite.WorkflowTestSuite
	r.env = suite.NewTestWorkflowEnvironment()
	r.env.SetWorkerOptions(workerguard.WorkerOptions(sdkworker.Options{
		DeadlockDetectionTimeout: 10 * time.Second,
		Interceptors:             []interceptor.WorkerInterceptor{&signalHeader{tenant: r.tenant}},
	}, g))
	r.env.SetContextPropagators([]workflow.ContextPropagator{workerguard.Propagator{}})
	r.env.SetDataConverter(workerguard.DataConverter())
	r.env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "t:" + r.tenant.String() + ":" + outbox.InterpreterKind + ":" + r.ref.String()})
	r.env.SetWorkflowRunTimeout(90 * 24 * time.Hour)
	r.env.SetTestTimeout(2 * time.Minute)
	p, err := converter.GetDefaultDataConverter().ToPayload(r.tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	r.env.SetHeader(&commonpb.Header{Fields: map[string]*commonpb.Payload{workerguard.TenantHeader: p}})
	interp.RegisterWorkflow(r.env)
	r.acts = &interp.Activities{
		Definitions: hookedDefinitions{v: r.v}, Records: r.w.reader, Writer: r.w.writer, Waits: r.w.waits,
		Causes: workerguard.CauseTracker{Pool: r.w.pool}, Tenants: workerguard.TenantStates{Pool: r.w.pool},
	}
	r.acts.Register(r.env)
	(&workerguard.Activities{Pool: r.w.pool}).Register(r.env)
}

// workflowWrites is how many history entries of the record a workflow made.
func (r *interpRun) workflowWrites(t *testing.T, e env) int {
	t.Helper()
	n := 0
	for _, h := range historyOf(t, e, r.tenant, r.record) {
		if h.Source == "workflow" {
			n++
		}
	}
	return n
}

// wantCompletedOnce: the run completed, wrote its record once, closed its
// workflow_ref and raised no guard alert.
func (r *interpRun) wantCompletedOnce(t *testing.T, e env) {
	t.Helper()
	if !r.env.IsWorkflowCompleted() {
		t.Fatal("the run did not complete")
	}
	if err := r.env.GetWorkflowError(); err != nil {
		t.Fatalf("workflow: %v", err)
	}
	if n := r.workflowWrites(t, e); n != 1 {
		t.Errorf("%d workflow writes, want 1", n)
	}
	if n := count(t, e.super, `SELECT count(*) FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NOT NULL`, r.tenant, r.ref); n != 1 {
		t.Error("the run's workflow_ref is not closed")
	}
	if n := r.logs.alerts(); n != 0 {
		t.Errorf("%d guard alerts, want 0:\n%s", n, r.logs.b.String())
	}
}

func TestSuspendedTenantsWorkflowIsHeldAndCompletesOnce(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	w := newWorker(t, e)
	onboard := newPool(t, serverPoolConfig(t, rolePoolDSN(t, e, "nava_onboard")))
	setState := func(f tenantFixture, state string) {
		if err := platformtest.SetTenantState(context.Background(), onboard, f.id, state); err != nil {
			t.Errorf("%s: %v", state, err)
		}
	}
	v := interpVersion(t, pausedApplyDefinition)
	run := newInterpRun(t, e, w, a, v)
	began := run.env.Now()
	const suspendedAt, reactivatedAt = 30 * time.Minute, 24*time.Hour + 30*time.Minute

	run.env.RegisterDelayedCallback(func() { setState(a, "suspended") }, suspendedAt)
	run.env.RegisterDelayedCallback(func() {
		if n := run.workflowWrites(t, e); n != 0 {
			t.Errorf("%d workflow writes while suspended, want 0", n)
		}
		// Tenant B's run, on the same worker pools, goes from start to end.
		other := newInterpRun(t, e, w, b, v)
		other.env.ExecuteWorkflow(interp.WorkflowType, other.start)
		other.wantCompletedOnce(t, e)
	}, 12*time.Hour)
	run.env.RegisterDelayedCallback(func() { setState(a, "active") }, reactivatedAt)
	run.env.ExecuteWorkflow(interp.WorkflowType, run.start)

	run.wantCompletedOnce(t, e)
	if took := run.env.Now().Sub(began); took < reactivatedAt || took > reactivatedAt+5*time.Minute {
		t.Errorf("completed after %v, want within 5 minutes of the reactivation at %v", took, reactivatedAt)
	}
}
