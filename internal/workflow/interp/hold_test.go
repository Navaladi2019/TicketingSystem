package interp_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// The hold of a suspended tenant's workflows (ADR-016 D6, TICK-1490), behind
// the real worker guard. The same over a real PostgreSQL, with the tenant
// suspended by SQL, is internal/records/pipeline/hold_integration_test.go.

const (
	stateActive    = "active"
	stateSuspended = "suspended"
)

// errStateRead is a failed read of tenants.state.
var errStateRead = errors.New("adapter: tenant state unavailable")

// tenantStates is a TenantStates: script answers the first reads in order
// ("" is a failed read), then state does, per tenant; unset, active.
type tenantStates struct {
	mu     sync.Mutex
	script []string
	state  map[uuid.UUID]string
	reads  int
}

func (s *tenantStates) State(_ context.Context, tenant uuid.UUID) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if len(s.script) > 0 {
		next := s.script[0]
		s.script = s.script[1:]
		if next == "" {
			return "", errStateRead
		}
		return next, nil
	}
	if st, ok := s.state[tenant]; ok {
		return st, nil
	}
	return stateActive, nil
}

func (s *tenantStates) set(tenant uuid.UUID, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == nil {
		s.state = map[uuid.UUID]string{}
	}
	s.state[tenant] = state
}

// activeTenants is every tenant active, for the tests of everything else.
type activeTenants struct{}

func (activeTenants) State(context.Context, uuid.UUID) (string, error) { return stateActive, nil }

func withTenants(s interp.TenantStates) harnessOption {
	return func(c *harnessConfig) { c.tenants = s }
}

// held is fixture-v1 for tenant with a high-priority record, over states: a
// 5 s timer, then a day's wait for approve, which writes once; the timeout
// path writes nothing.
func held(t *testing.T, tenant uuid.UUID, states interp.TenantStates) (*harness, fixture, uuid.UUID, uuid.UUID) {
	t.Helper()
	h := newHarness(t, tenant, withTenants(states))
	h.env.SetWorkflowRunTimeout(90 * day)
	h.env.SetTestTimeout(time.Minute)
	f := fixtureV1(t)
	version, record := uuid.New(), uuid.New()
	h.install(tenant, version, f)
	h.putRecord(tenant, record, map[string]any{"priority": "high"})
	return h, f, version, record
}

// count is how many times the run scheduled the activity name.
func (h *harness) count(name string) int {
	n := 0
	for _, s := range h.scheduledOptions() {
		if s.activity == name {
			n++
		}
	}
	return n
}

// CI-6: suspended for 24 hours across a step, the run completes once after
// reactivation, with one write and no guard alert. The timer of the step
// before and the signal it waits for both arrive while it is held, the signal
// twice; each is acted on once. Tenant B's run goes from start to end
// meanwhile.
func TestHoldCompletesOnceAfterReactivation(t *testing.T) {
	states := &tenantStates{}
	h, f, version, record := held(t, tenantA, states)
	approve := uuid.New()
	h.env.RegisterDelayedCallback(func() { states.set(tenantA, stateSuspended) }, 2*time.Second)
	h.signalAt(time.Hour, approve, f.id(t, def.SignalKey("approve")))
	h.signalAt(2*time.Hour, approve, f.id(t, def.SignalKey("approve")))
	h.env.RegisterDelayedCallback(func() {
		if n := len(h.calls()); n != 0 {
			t.Errorf("%d writes while tenant A is suspended, want 0", n)
		}
		b, fb, versionB, recordB := held(t, tenantB, states)
		b.signalAt(time.Hour, uuid.New(), fb.id(t, def.SignalKey("approve")))
		b.start(versionB, recordB)
		b.wantCompleted()
		if n := len(b.calls()); n != 1 {
			t.Errorf("tenant B wrote %d times while A is suspended, want 1", n)
		}
	}, 12*time.Hour)
	h.env.RegisterDelayedCallback(func() { states.set(tenantA, stateActive) }, 2*time.Second+day)
	h.start(version, record)
	h.wantCompleted()

	calls := h.calls()
	if len(calls) != 1 || !calls[0].Applied || calls[0].Key != interp.IdempotencyKey(h.workflowID, f.id(t, "mark_approved")) {
		t.Errorf("writes %+v, want mark_approved applied once", calls)
	}
	if got, limit := h.elapsed(), 2*time.Second+day+5*time.Minute; got < 2*time.Second+day || got > limit {
		t.Errorf("completed after %v, want within 5 minutes of the reactivation (%v at most)", got, limit)
	}
	if n := h.count(interp.AwaitTenantActiveActivity); n != 1 {
		t.Errorf("%s scheduled %d times, want 1: one hold", interp.AwaitTenantActiveActivity, n)
	}
}

// A run already waiting when its tenant is suspended: the signal, or the
// wait's timeout, arrives while the tenant is suspended and is acted on once,
// after reactivation.
func TestHoldActsOnceOnWhatArrivedDuringAWait(t *testing.T) {
	for _, c := range []struct {
		name   string
		signal bool
		writes int
	}{
		{"signal", true, 1},
		{"timeout", false, 0}, // on_timeout ends the run without a write
	} {
		t.Run(c.name, func(t *testing.T) {
			states := &tenantStates{}
			h, f, version, record := held(t, tenantA, states)
			h.env.RegisterDelayedCallback(func() { states.set(tenantA, stateSuspended) }, time.Minute)
			if c.signal {
				h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
			}
			h.env.RegisterDelayedCallback(func() { states.set(tenantA, stateActive) }, 2*day)
			h.start(version, record)
			h.wantCompleted()
			if n := len(h.calls()); n != c.writes {
				t.Errorf("%d writes, want %d", n, c.writes)
			}
			if h.elapsed() < 2*day {
				t.Errorf("completed after %v, before the reactivation", h.elapsed())
			}
			if n := h.count(interp.AwaitTenantActiveActivity); n != 1 {
				t.Errorf("%d holds, want 1", n)
			}
		})
	}
}

// Suspended between NextStep and ApplyStep: ApplyStep is held, writes nothing
// and is run again with the same input, so its key is the same. Suspended
// again before the repeated step, the run is held again: no limit on rounds.
func TestHoldAtApplyStepAndTwice(t *testing.T) {
	states := &tenantStates{script: []string{
		stateActive, stateActive, stateActive, // cool_off, is_high, mark_approved
		stateSuspended, stateSuspended, stateActive, // ApplyStep held; one poll, then active
		stateSuspended, stateActive, // suspended again before the repeat
	}}
	h, f, version, record := held(t, tenantA, states)
	h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
	h.start(version, record)
	h.wantCompleted()
	if n := h.count(interp.AwaitTenantActiveActivity); n != 2 {
		t.Errorf("%d holds, want 2", n)
	}
	if n := h.count(interp.ApplyStepActivity); n != 3 {
		t.Errorf("ApplyStep scheduled %d times, want 3 (held, held, run)", n)
	}
	calls := h.calls()
	if len(calls) != 1 || calls[0].Key != interp.IdempotencyKey(h.workflowID, f.id(t, "mark_approved")) {
		t.Errorf("writes %+v, want one under the step's key", calls)
	}
}

// The wait's options are the contract's: no end but reactivation.
func TestAwaitTenantActiveOptions(t *testing.T) {
	h, f, version, record := held(t, tenantA, &tenantStates{script: []string{stateSuspended}})
	h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
	h.start(version, record)
	h.wantCompleted()
	want := &temporal.RetryPolicy{
		InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: 5 * time.Minute, MaximumAttempts: 1 << 30,
	}
	seen := false
	for _, s := range h.scheduledOptions() {
		if s.activity != interp.AwaitTenantActiveActivity {
			continue
		}
		seen = true
		if !reflect.DeepEqual(s.options.RetryPolicy, want) {
			t.Errorf("RetryPolicy %+v, want %+v", s.options.RetryPolicy, want)
		}
		if s.options.StartToCloseTimeout != 10*time.Second || s.options.ScheduleToCloseTimeout != 0 {
			t.Errorf("timeouts: start-to-close %v, schedule-to-close %v; want 10s and none",
				s.options.StartToCloseTimeout, s.options.ScheduleToCloseTimeout)
		}
	}
	if !seen {
		t.Fatalf("%s was never scheduled", interp.AwaitTenantActiveActivity)
	}
	wantRetryPolicy(t, h, interp.NextStepActivity, interp.ApplyStepActivity)
}

// Cancelling a held workflow ends it at once, with nothing written.
func TestCancelEndsTheHold(t *testing.T) {
	h, _, version, record := held(t, tenantA, &tenantStates{state: map[uuid.UUID]string{tenantA: stateSuspended}})
	h.env.RegisterDelayedCallback(h.env.CancelWorkflow, 2*time.Hour)
	h.start(version, record)
	if !h.env.IsWorkflowCompleted() {
		t.Fatal("the cancelled run did not end")
	}
	var canceled *temporal.CanceledError
	if err := h.env.GetWorkflowError(); !errors.As(err, &canceled) {
		t.Errorf("error %v, want cancelled", err)
	}
	if n := h.count(interp.AwaitTenantActiveActivity); n != 1 {
		t.Errorf("%d holds, want 1: the run was cancelled while held", n)
	}
	if h.elapsed() != 2*time.Hour {
		t.Errorf("ended after %v, want at the cancel (2h)", h.elapsed())
	}
	if n := len(h.calls()); n != 0 {
		t.Errorf("%d writes, want 0", n)
	}
}

// A failed state read is an ordinary retryable error: the attempt is retried,
// nothing is held, and the run ends as if it had not happened. One that never
// clears fails the run after ActivityMaxAttempts, as any adapter fault does.
func TestFailedStateReadIsRetried(t *testing.T) {
	t.Run("clears", func(t *testing.T) {
		states := &tenantStates{script: []string{"", ""}}
		h, f, version, record := held(t, tenantA, states)
		h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
		h.start(version, record)
		if err := h.env.GetWorkflowError(); err != nil {
			t.Fatalf("workflow error: %v", err)
		}
		if n := h.count(interp.AwaitTenantActiveActivity); n != 0 {
			t.Errorf("%d holds on a failed read, want 0", n)
		}
		if n := len(h.calls()); n != 1 {
			t.Errorf("%d writes, want 1", n)
		}
		// Two failed and one good read of the first step, then one for each of
		// the other activities.
		if want := 2 + h.count(interp.NextStepActivity) + h.count(interp.ApplyStepActivity); states.reads != want {
			t.Errorf("%d state reads, want %d: one per attempt", states.reads, want)
		}
	})
	t.Run("never clears", func(t *testing.T) {
		states := &tenantStates{script: make([]string, 2*interp.ActivityMaxAttempts)}
		h, _, version, record := held(t, tenantA, states)
		h.start(version, record)
		wantOpaque(t, h.env.GetWorkflowError())
		if states.reads != interp.ActivityMaxAttempts {
			t.Errorf("%d reads, want %d", states.reads, interp.ActivityMaxAttempts)
		}
	})
}

// Any other failure of a step is not a hold: a rejection fails the run at
// once and await_tenant_active never runs.
func TestOtherErrorsAreNotHeld(t *testing.T) {
	h, _, version, _ := held(t, tenantA, activeTenants{})
	h.start(version, uuid.New()) // no such record
	wantRejected(t, h.env.GetWorkflowError(), workerguard.RejectNotFound)
	if n := h.count(interp.AwaitTenantActiveActivity); n != 0 {
		t.Errorf("%d holds, want 0", n)
	}
}

// wantSuspendedError: err is the tenant_suspended failure with its fixed
// message and no details.
func wantSuspendedError(t *testing.T, err error, nonRetryable bool) {
	t.Helper()
	var app *temporal.ApplicationError
	if !errors.As(err, &app) || app.Type() != workerguard.ErrTypeTenantSuspended {
		t.Fatalf("error %v, want type %s", err, workerguard.ErrTypeTenantSuspended)
	}
	if app.NonRetryable() != nonRetryable || app.HasDetails() || app.Unwrap() != nil || app.Message() != "tenant is suspended" {
		t.Errorf("error %q: non-retryable %v, details %v, cause %v; want the fixed message, non-retryable %v, neither",
			app.Message(), app.NonRetryable(), app.HasDetails(), app.Unwrap(), nonRetryable)
	}
}

// untouched fails the test if a held step reaches any other port.
type untouched struct{ t *testing.T }

func (u untouched) Load(context.Context, uuid.UUID, uuid.UUID) (*interp.Version, error) {
	u.t.Error("a held step loaded the definition")
	return nil, interp.ErrNotFound
}

func (u untouched) Read(context.Context, uuid.UUID, uuid.UUID) (map[string]any, int64, error) {
	u.t.Error("a held step read the record")
	return nil, 0, interp.ErrNotFound
}

func (u untouched) SavePosition(context.Context, uuid.UUID, uuid.UUID, workerguard.Position) error {
	u.t.Error("a held step saved the run's position")
	return nil
}

// activityEnv registers an Activities on a TestActivityEnvironment, which is
// not a worker.ActivityRegistry.
type activityEnv struct {
	worker.ActivityRegistry
	env *testsuite.TestActivityEnvironment
}

func (a activityEnv) RegisterActivityWithOptions(act any, o activity.RegisterOptions) {
	a.env.RegisterActivityWithOptions(act, o)
}

// Each activity declared Held refuses a suspended tenant before it reaches
// any other port; with no state reader it fails too, never runs unchecked.
func TestHeldActivitiesCheckFirst(t *testing.T) {
	ref := interp.StepRef{DefinitionVersionID: uuid.New(), RecordID: uuid.New(), Step: uuid.New(), Cause: uuid.New()}
	run := func(t *testing.T, name string, states interp.TenantStates) error {
		t.Helper()
		var s testsuite.WorkflowTestSuite
		env := s.NewTestActivityEnvironment()
		env.SetWorkerOptions(worker.Options{BackgroundActivityContext: tenantCtx()})
		(&interp.Activities{
			Definitions: untouched{t}, Records: untouched{t}, Writer: noWrites{t}, Waits: untouched{t}, Tenants: states,
		}).Register(activityEnv{env: env})
		_, err := env.ExecuteActivity(name, ref)
		return err
	}
	n := 0
	for name, hold := range interp.ActivityHolds() {
		if hold != interp.Held || !strings.HasPrefix(name, interp.WorkflowType) {
			continue
		}
		n++
		t.Run(name, func(t *testing.T) {
			wantSuspendedError(t, run(t, name, &tenantStates{state: map[uuid.UUID]string{tenantA: stateSuspended}}), true)
			if err := run(t, name, nil); err == nil || !strings.Contains(err.Error(), "no TenantStates port") {
				t.Errorf("with no state reader: %v, want it refused", err)
			}
		})
	}
	if n != 3 {
		t.Errorf("%d activities are declared held, want NextStep, ApplyStep and StartAgent", n)
	}
}

// AwaitTenantActive returns nil only for an active tenant.
func TestAwaitTenantActive(t *testing.T) {
	a := func(state string) *interp.Activities {
		return &interp.Activities{Tenants: &tenantStates{script: []string{state}}}
	}
	if err := a(stateActive).AwaitTenantActive(tenantCtx()); err != nil {
		t.Errorf("active: %v", err)
	}
	wantSuspendedError(t, a(stateSuspended).AwaitTenantActive(tenantCtx()), false)
	for _, state := range []string{"", "provisioning"} {
		err := a(state).AwaitTenantActive(tenantCtx())
		if err == nil || workerguard.IsTenantSuspended(err) {
			t.Errorf("state %q: %v, want an ordinary error", state, err)
		}
	}
	if err := a(stateActive).AwaitTenantActive(context.Background()); err == nil {
		t.Error("no verified tenant: accepted")
	}
	if err := (&interp.Activities{}).AwaitTenantActive(tenantCtx()); err == nil {
		t.Error("no state reader: accepted")
	}
}
