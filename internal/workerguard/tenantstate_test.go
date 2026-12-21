package workerguard

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The tenant_suspended failure (ADR-016 D6) reaches the history as itself and
// is no guard deny: withheld, the interpreter could not recognise it and
// every held workflow would fail for good.
func TestTenantSuspendedPassesUnchanged(t *testing.T) {
	for name, c := range map[string]struct {
		err          error
		nonRetryable bool
	}{
		"held step":  {TenantSuspended(), true},
		"still held": {TenantStillSuspended(), false},
	} {
		t.Run(name, func(t *testing.T) {
			changed, out := recordable(c.err)
			var app *temporal.ApplicationError
			if changed || !errors.As(out, &app) || app.Type() != ErrTypeTenantSuspended || app.NonRetryable() != c.nonRetryable || app.HasDetails() {
				t.Fatalf("recorded as %v (changed %v), want it unchanged, non-retryable %v, no details", out, changed, c.nonRetryable)
			}
			if !IsTenantSuspended(out) {
				t.Error("IsTenantSuspended = false")
			}
		})
	}
	h := newHarness(t, idOf(tenantA))
	h.env.RegisterActivityWithOptions(func(context.Context) error { return TenantSuspended() }, activity.RegisterOptions{Name: "step"})
	h.env.ExecuteWorkflow(func(ctx workflow.Context) error {
		if err := runActivity(ctx, false, "step"); !IsTenantSuspended(err) {
			return errors.New("workflow code cannot recognise the hold")
		}
		return nil
	})
	if err := h.env.GetWorkflowError(); err != nil {
		t.Error(err)
	}
	h.wantNoAlerts()
}

// The type carries no other text: one built with another message, a cause or
// details keeps none of it.
func TestTenantSuspendedWithOtherTextIsWithheld(t *testing.T) {
	for name, err := range map[string]error{
		"other message": temporal.NewNonRetryableApplicationError("suspended: "+recordData, ErrTypeTenantSuspended, nil),
		"cause":         temporal.NewNonRetryableApplicationError(tenantSuspendedMessage, ErrTypeTenantSuspended, errors.New(recordData)),
	} {
		t.Run(name, func(t *testing.T) {
			changed, out := recordable(err)
			var app *temporal.ApplicationError
			if !changed || !errors.As(out, &app) || app.Type() != ErrTypeOpaque {
				t.Errorf("recorded as %v (changed %v), want %s", out, changed, ErrTypeOpaque)
			}
		})
	}
	if IsTenantSuspended(nil) || IsTenantSuspended(errors.New("tenant_suspended")) || IsTenantSuspended(Rejected(RejectNotFound)) {
		t.Error("IsTenantSuspended accepts another error")
	}
}

// State reads nothing, and opens no transaction, for a tenant the guard did
// not verify (the nil pool would panic).
func TestTenantStatesRefusesAnotherTenant(t *testing.T) {
	a, b := tenantA, uuid.New()
	for name, ctx := range map[string]context.Context{
		"no verified tenant": context.Background(),
		"another tenant":     ContextWithTenant(context.Background(), b),
	} {
		if st, err := (TenantStates{}).State(ctx, a); !errors.Is(err, tenancy.ErrNoTenant) || st != "" {
			t.Errorf("%s: %q, %v; want %v", name, st, err, tenancy.ErrNoTenant)
		}
	}
}
