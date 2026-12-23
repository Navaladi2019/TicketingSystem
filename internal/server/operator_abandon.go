package server

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// Abandoner cancels a failed setup (onboard.Abandoner).
type Abandoner interface {
	Abandon(ctx context.Context, r onboard.AbandonRequest) (stateVersion int64, err error)
}

// WithOperatorAbandon turns POST /api/v1/operator/tenants/{tenant}/abandon on
// (ADR-018 D2). Without it the route answers 501.
func WithOperatorAbandon(a Abandoner) Option { return func(o *options) { o.abandoner = a } }

// AbandonTenant is a stub.
func (h *handlers) AbandonTenant(context.Context, api.AbandonTenantRequestObject) (api.AbandonTenantResponseObject, error) {
	return nil, notImplemented()
}
