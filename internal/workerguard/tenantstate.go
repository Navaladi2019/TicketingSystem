package workerguard

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// ErrTypeTenantSuspended is the ApplicationError type of an activity that
// held because its tenant is suspended (ADR-016 D6, TICK-1490). Only
// TenantSuspended and TenantStillSuspended build it, with one fixed message
// and no details, so the guard records it as is; without its
// failureTypeAllowed entry the interpreter could not tell a hold from a
// failure, and every held workflow would fail for good.
const ErrTypeTenantSuspended = "tenant_suspended"

// tenantSuspendedMessage is the one message the guard records with
// ErrTypeTenantSuspended.
const tenantSuspendedMessage = "tenant is suspended"

// TenantSuspended is the failure of a workflow step whose tenant is
// suspended. It is non-retryable, so a hold uses up no step attempt: the
// interpreter waits for the tenant and runs the step again.
func TenantSuspended() error { return tenantSuspended(true) }

// TenantStillSuspended is TenantSuspended, retryable: the failure of one
// poll of the activity that waits for the tenant.
func TenantStillSuspended() error { return tenantSuspended(false) }

// tenantSuspended is benign: a hold is expected, so the SDK logs it at debug
// level and does not count it as a failed activity.
func tenantSuspended(nonRetryable bool) error {
	return temporal.NewApplicationErrorWithOptions(tenantSuspendedMessage, ErrTypeTenantSuspended, temporal.ApplicationErrorOptions{
		NonRetryable: nonRetryable, Category: temporal.ApplicationErrorCategoryBenign,
	})
}

// IsTenantSuspended reports whether err, as workflow code receives it from an
// activity, is ErrTypeTenantSuspended.
func IsTenantSuspended(err error) bool {
	var app *temporal.ApplicationError
	return errors.As(err, &app) && app.Type() == ErrTypeTenantSuspended
}

// tenantStateSQL reads one tenant's state. The predicate is explicit as well
// as RLS's (tenants_tenant, TICK-480).
const tenantStateSQL = `SELECT state FROM tenants WHERE id = $1`

// TenantStates is interp.TenantStates over tenants.state (ADR-016 D6).
type TenantStates struct {
	Pool *pgxpool.Pool
}

// State returns the state of the activity's verified tenant, read in its own
// tenant transaction under RLS. tenantID must be that tenant; another one is
// tenancy.ErrNoTenant and nothing is read. No row is an error, never a state.
func (s TenantStates) State(ctx context.Context, tenantID uuid.UUID) (string, error) {
	tenant, ok := TenantFromContext(ctx)
	if !ok || tenant != tenantID {
		return "", tenancy.ErrNoTenant
	}
	var state string
	if err := InTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, tenantStateSQL, tenant).Scan(&state)
	}); err != nil {
		return "", fmt.Errorf("workerguard: read tenant state: %w", err)
	}
	return state, nil
}
