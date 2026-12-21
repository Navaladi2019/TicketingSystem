package server

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// RestartDateSweep serves POST /api/v1/workflows/date-sweep:restart (ADR-019
// D11, P19-05). One nava_app transaction: the tenant-admin check first, then
// datesweep.RestartAudited under the head lock, and the idempotency key
// completed in the same transaction. The tenant is the token's. A refused
// call returns before the key completes in its transaction; the middleware
// stores its 409, as for chain:reseed.
func (h *handlers) RestartDateSweep(ctx context.Context, _ api.RestartDateSweepRequestObject) (api.RestartDateSweepResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var resp api.RestartDateSweep200JSONResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		res, err := datesweep.RestartAudited(ctx, tx, p.TenantID, p.PrincipalID)
		if err != nil {
			return err
		}
		resp = api.RestartDateSweep200JSONResponse{RestartId: res.RestartID, SweepOutboxId: res.OutboxID}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitRestartDateSweepResponse)
	})
	if err != nil {
		return nil, h.restartError(ctx, err)
	}
	return resp, nil
}

// restartError maps the errors of the restart transaction to their problem.
// ErrTenantMismatch cannot happen while the tenant comes from the token; if it
// does it is an internal invariant breach: it is logged, and the answer is the
// standard 500 with no tenant detail.
func (h *handlers) restartError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, datesweep.ErrAlive):
		return &problemError{problem.DateSweepAlive, nil, err}
	case errors.Is(err, datesweep.ErrNoChain):
		return &problemError{problem.DateSweepAbsent, nil, err}
	case errors.Is(err, datesweep.ErrTenantMismatch):
		h.log.ErrorContext(ctx, "date sweep restart: tenant is not the transaction's, an internal invariant breach")
		return &problemError{problem.InternalError, nil, errors.New("date sweep restart: internal invariant breach")}
	}
	return err
}
