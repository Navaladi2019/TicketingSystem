package server

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

func WithOperatorExternalConnections(p *pgxpool.Pool, res onboard.Resolver, devHosts []string) Option {
	return func(o *options) {}
}

func (h *handlers) ListOperatorExternalConnections(ctx context.Context, req api.ListOperatorExternalConnectionsRequestObject) (api.ListOperatorExternalConnectionsResponseObject, error) {
	return nil, notImplemented()
}
func (h *handlers) CreateExternalConnection(ctx context.Context, req api.CreateExternalConnectionRequestObject) (api.CreateExternalConnectionResponseObject, error) {
	return nil, notImplemented()
}
func (h *handlers) PutExternalConnection(ctx context.Context, req api.PutExternalConnectionRequestObject) (api.PutExternalConnectionResponseObject, error) {
	return nil, notImplemented()
}
func (h *handlers) ListExternalConnections(ctx context.Context, req api.ListExternalConnectionsRequestObject) (api.ListExternalConnectionsResponseObject, error) {
	return nil, notImplemented()
}
