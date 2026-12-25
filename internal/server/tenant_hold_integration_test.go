//go:build integration

// TICK-1495 (S67 P16-07, ADR-016 D6 with D4): a held workflow end to end. The
// state is changed through the operator route (PUT .../state), not by SQL;
// the hold is TICK-1490's await_tenant_active activity, reading tenants.state
// as nava_worker through workerguard.TenantStates. The clock is the Temporal
// test environment's, so the 24 hours are simulated.

package server_test

import (
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/testsuite"
	sdkworker "go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

const heldTimerWorkflow = "tick1495.held_timer"

// heldTimer is a workflow of one timer and one guarded step: the step is what
// the interpreter does at its next step when its tenant is suspended, which is
// to wait in AwaitTenantActive and then go on. It sets *ranAt to when the step
// ran: the guard lets a workflow return no time (only a JSON object of UUIDs).
func heldTimer(ranAt *time.Time) func(workflow.Context) error {
	return func(ctx workflow.Context) error {
		if err := workflow.Sleep(ctx, time.Hour); err != nil {
			return err
		}
		ao := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: 10 * time.Second,
			RetryPolicy:         interp.AwaitTenantActiveRetryPolicy(),
		})
		if err := workflow.ExecuteActivity(ao, interp.AwaitTenantActiveActivity).Get(ctx, nil); err != nil {
			return err
		}
		*ranAt = workflow.Now(ctx)
		return nil
	}
}

// CI-6 over the operator route: tenant A's workflow, whose timer runs out
// while A is suspended, does not go on until A is reactivated and then goes on
// within five minutes; tenant B's workflow, run from start to end while A is
// suspended, is not held.
func TestHeldWorkflowResumesAfterReactivationThroughTheRoute(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	v.addDomain(t, a, "a.test")
	workerPool := roleLoginPool(t, "nava_worker", 4)

	g, err := workerguard.New(slog.New(slog.DiscardHandler), sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	newEnv := func(tenant uuid.UUID, ranAt *time.Time) *testsuite.TestWorkflowEnvironment {
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestWorkflowEnvironment()
		env.SetWorkerOptions(workerguard.WorkerOptions(sdkworker.Options{DeadlockDetectionTimeout: 10 * time.Second}, g))
		env.SetContextPropagators([]workflow.ContextPropagator{workerguard.Propagator{}})
		env.SetDataConverter(workerguard.DataConverter())
		// The guard takes the tenant from the workflow id, as the relay names it.
		env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: "t:" + tenant.String() + ":" + outbox.InterpreterKind + ":" + uuid.NewString()})
		env.SetWorkflowRunTimeout(90 * 24 * time.Hour)
		env.SetTestTimeout(2 * time.Minute)
		p, err := converter.GetDefaultDataConverter().ToPayload(tenant.String())
		if err != nil {
			t.Fatal(err)
		}
		env.SetHeader(&commonpb.Header{Fields: map[string]*commonpb.Payload{workerguard.TenantHeader: p}})
		env.RegisterWorkflowWithOptions(heldTimer(ranAt), workflow.RegisterOptions{Name: heldTimerWorkflow})
		(&interp.Activities{Tenants: workerguard.TenantStates{Pool: workerPool}}).Register(env)
		(&workerguard.Activities{Pool: workerPool}).Register(env)
		return env
	}

	runB := func() {
		var ranB time.Time
		env := newEnv(b, &ranB)
		env.ExecuteWorkflow(heldTimerWorkflow)
		if !env.IsWorkflowCompleted() {
			t.Error("tenant B's workflow did not complete")
		}
		if err := env.GetWorkflowError(); err != nil {
			t.Errorf("tenant B's workflow while A is suspended: %v", err)
		}
	}

	var ranAt time.Time
	envA := newEnv(a, &ranAt)
	began := envA.Now()
	const suspendedAt, reactivatedAt = 30 * time.Minute, 24*time.Hour + 30*time.Minute
	envA.RegisterDelayedCallback(func() {
		if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != http.StatusOK {
			t.Errorf("suspend = %d %s", rec.Code, rec.Body)
		}
	}, suspendedAt)
	envA.RegisterDelayedCallback(runB, 12*time.Hour)
	envA.RegisterDelayedCallback(func() {
		if rec := v.put(t, a, `"2"`, reactivateBody); rec.Code != http.StatusOK {
			t.Errorf("reactivate = %d %s", rec.Code, rec.Body)
		}
	}, reactivatedAt)
	envA.ExecuteWorkflow(heldTimerWorkflow)

	if !envA.IsWorkflowCompleted() {
		t.Fatal("tenant A's workflow did not complete")
	}
	if err := envA.GetWorkflowError(); err != nil {
		t.Fatalf("tenant A's workflow: %v", err)
	}
	if took := ranAt.Sub(began); took < reactivatedAt || took > reactivatedAt+5*time.Minute {
		t.Errorf("A's step ran %v after the start, want within 5 minutes after the reactivation at %v", took, reactivatedAt)
	}
	if state, version := v.tenantRow(t, a); state != "active" || version != 3 {
		t.Errorf("tenant A = %s v%d, want active v3", state, version)
	}
	v.wantUntouched(t, b)
}
