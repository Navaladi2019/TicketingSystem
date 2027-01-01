package interp

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// A suspended tenant's workflows are held at their next step and go on after
// reactivation (ADR-016 D6, TICK-1490). NextStep and ApplyStep refuse a
// suspended tenant before they read or write anything else; the interpreter
// then runs AwaitTenantActive, which retries until the tenant is active, and
// runs the same step again (executeStep, workflow.go).

// AwaitTenantActiveActivity is the registered name of AwaitTenantActive.
const AwaitTenantActiveActivity = "await_tenant_active"

// The tenant states the hold reads (tenants.state). Any other state is
// neither held nor active: a step runs, and AwaitTenantActive keeps waiting.
const (
	tenantActive = "active"
	// TenantSuspendedState is the state that holds a workflow.
	TenantSuspendedState = "suspended"
)

// The poll of AwaitTenantActive: up to five minutes after a reactivation the
// workflow goes on. awaitMaxAttempts is explicit, and large enough never to
// be reached (2^30 polls at five minutes each), because a hold has no end
// but reactivation or cancellation.
const (
	awaitInitialInterval = time.Second
	awaitBackoff         = 2.0
	awaitMaximumInterval = 5 * time.Minute
	awaitMaxAttempts     = 1 << 30
	awaitStartToClose    = 10 * time.Second
)

// AwaitTenantActiveRetryPolicy is the explicit RetryPolicy of
// AwaitTenantActive.
func AwaitTenantActiveRetryPolicy() *temporal.RetryPolicy {
	return &temporal.RetryPolicy{
		InitialInterval:    awaitInitialInterval,
		BackoffCoefficient: awaitBackoff,
		MaximumInterval:    awaitMaximumInterval,
		MaximumAttempts:    awaitMaxAttempts,
	}
}

// AwaitTenantActiveOptions are the options every workflow runs AwaitTenantActive
// with.
func AwaitTenantActiveOptions() workflow.ActivityOptions {
	return workflow.ActivityOptions{StartToCloseTimeout: awaitStartToClose, RetryPolicy: AwaitTenantActiveRetryPolicy()}
}

// TenantStates reads tenants.state of the activity's verified tenant. A
// failed read is an ordinary retryable error, never a state. The real adapter
// is workerguard.TenantStates.
type TenantStates interface {
	State(ctx context.Context, tenantID uuid.UUID) (string, error)
}

// errNoTenantStates: Activities.Tenants is nil. A step never runs without the
// suspension check.
var errNoTenantStates = errors.New("interp: no TenantStates port")

// errNotActive: the tenant is neither active nor suspended. A plain error, so
// AwaitTenantActive is retried.
var errNotActive = errors.New("interp: tenant is not active")

// tenantState reads the state of the tenant the activity guard verified, the
// same source load takes the tenant from.
func (a *Activities) tenantState(ctx context.Context) (string, error) {
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return "", errNoTenant()
	}
	if a.Tenants == nil {
		return "", errNoTenantStates
	}
	return a.Tenants.State(ctx, tenant)
}

// refuseSuspended is the first thing NextStep and ApplyStep do: for a
// suspended tenant it returns workerguard.TenantSuspended.
func (a *Activities) refuseSuspended(ctx context.Context) error {
	state, err := a.tenantState(ctx)
	if err != nil {
		return err
	}
	if state == TenantSuspendedState {
		return workerguard.TenantSuspended()
	}
	return nil
}

// AwaitTenantActive returns nil when the activity's tenant is active. While
// it is suspended it fails with the retryable workerguard.TenantStillSuspended,
// and its retry policy makes the next attempt the next poll. It takes no
// input and writes nothing.
func (a *Activities) AwaitTenantActive(ctx context.Context) error {
	state, err := a.tenantState(ctx)
	switch {
	case err != nil:
		return err
	case state == tenantActive:
		return nil
	case state == TenantSuspendedState:
		return workerguard.TenantStillSuspended()
	}
	return errNotActive
}

// executeStep runs the NextStep, ApplyStep or StartAgent activity on ref and decodes its
// result into out (nil for none). When the step was refused because the
// tenant is suspended, it waits for the tenant and runs the same step again
// with the same input, as often as it takes; a refused step wrote nothing,
// and ApplyStep's write is keyed on workflow id and step in any case. Any
// other error is returned as is.
//
// It needs no workflow.GetVersion: no history recorded before the hold
// existed can contain the one failure that leads to AwaitTenantActive, so
// their commands are unchanged (TestReplayRecordedHistories).
func executeStep(ctx workflow.Context, name string, ref StepRef, out any) error {
	for {
		err := workflow.ExecuteActivity(ctx, name, ref).Get(ctx, out)
		if !workerguard.IsTenantSuspended(err) {
			return err
		}
		if err := awaitTenantActive(ctx); err != nil {
			return err
		}
	}
}

// awaitTenantActive runs AwaitTenantActive until the tenant is active or the
// workflow is cancelled.
func awaitTenantActive(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, AwaitTenantActiveOptions())
	return workflow.ExecuteActivity(ctx, AwaitTenantActiveActivity).Get(ctx, nil)
}

// Hold says what a suspended tenant does to an activity.
type Hold int

// The two declarations.
const (
	// Held: the activity refuses to run for a suspended tenant.
	Held Hold = iota + 1
	// Exempt: the activity runs whatever the tenant's state.
	Exempt
)

// ActivityHolds declares every activity nava-worker registers, by its
// registered name (CI-7). A new activity is added here with its answer to:
// may it run for a suspended tenant? TestEveryActivityIsHeldOrExempt
// (cmd/nava-worker) fails without it. An activity declared Held must call
// refuseSuspended first (TestHeldActivitiesCheckFirst), or, for an agent's, be
// refused by the interceptor of adkhost (TestSuspendedTenantHoldsItsAgent), and the workflow that
// runs it must wait and run it again, as executeStep does. The names are
// literals: most of their packages are not ones the interpreter imports.
func ActivityHolds() map[string]Hold {
	return map[string]Hold{
		// A customer's workflow steps.
		NextStepActivity:   Held,
		ApplyStepActivity:  Held,
		StartAgentActivity: Held,
		// What became of an agent: they read or close its rows, and the run then
		// waits at its next NextStep.
		AgentOutcomeActivity: Exempt,
		EndAgentActivity:     Exempt,
		// The wait itself.
		AwaitTenantActiveActivity: Exempt,
		// A run that reaches its end while suspended still closes its ref.
		workerguard.CloseWorkflowRefActivity: Exempt,
		// An agent's own activities, held by its host's interceptor.
		"nava.agent.Prepare":    Held,
		"googleadk.InvokeModel": Held,
		"nava.agent.Read":       Held,
		"nava.agent.Propose":    Held,
		"nava.agent.Apply":      Held,
		"nava.agent.Decisions":  Held,
		"nava.agent.Expire":     Held,
		"nava.agent.Answer":     Held,
		"nava.agent.Left":       Held,
		"nava.agent.Finish":     Exempt,
		// The date sweep (S77). The workflows it starts are held at their
		// first NextStep.
		"date.sweep.Book":  Exempt,
		"date.sweep.Sweep": Exempt,
		// The hourly check for dead runs (ADR-024 D7): it only closes or flags
		// rows of runs that ended or stand still already.
		"run.check.Book":  Exempt,
		"run.check.Check": Exempt,
		// Audit sealing: entries written before, and by, a suspension are
		// sealed on time.
		"audit.seal.Reschedule": Exempt,
		"audit.seal.Seal":       Exempt,
		// Field-index jobs.
		"field_index.Barrier":        Exempt,
		"field_index.Classify":       Exempt,
		"field_index.Batch":          Exempt,
		"field_index.Ready":          Exempt,
		"field_index.RemoveBatch":    Exempt,
		"field_index.Retire":         Exempt,
		"field_index.PromoteSweep":   Exempt,
		"field_index.PromoteStorage": Exempt,
		"field_index.PromoteReady":   Exempt,
		"field_index.PurgeSide":      Exempt,
		"field_index.DemoteRebuild":  Exempt,
		"field_index.DemoteStorage":  Exempt,
		"field_index.DemoteReady":    Exempt,
		"field_index.ClearSlot":      Exempt,
		"field_index.FreeSlot":       Exempt,
		"field_index.RemoveStorage":  Exempt,
		// Schema-backfill jobs.
		"schema_backfill.Slot":     Exempt,
		"schema_backfill.Admitted": Exempt,
		"schema_backfill.Barrier":  Exempt,
		"schema_backfill.Fill":     Exempt,
		"schema_backfill.Page":     Exempt,
		"schema_backfill.End":      Exempt,
		"schema_backfill.CheckR6":  Exempt,
	}
}
