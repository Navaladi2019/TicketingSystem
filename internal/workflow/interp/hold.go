package interp

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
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
	tenantActive    = "active"
	tenantSuspended = "suspended"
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

// TenantStates reads tenants.state of the activity's verified tenant. A
// failed read is an ordinary retryable error, never a state. The real adapter
// is workerguard.TenantStates.
type TenantStates interface {
	State(ctx context.Context, tenantID uuid.UUID) (string, error)
}

// errNoTenantStates: Activities.Tenants is nil. A step never runs without the
// suspension check.
var errNoTenantStates = errors.New("interp: no TenantStates port")

// AwaitTenantActive returns nil when the activity's tenant is active.
func (a *Activities) AwaitTenantActive(context.Context) error { return nil }

// Hold says what a suspended tenant does to an activity.
type Hold int

// The two declarations.
const (
	// Held: the activity refuses to run for a suspended tenant.
	Held Hold = iota + 1
	// Exempt: the activity runs whatever the tenant's state.
	Exempt
)

// ActivityHolds declares every activity nava-worker registers.
func ActivityHolds() map[string]Hold { return map[string]Hold{} }
