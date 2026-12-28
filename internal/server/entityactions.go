package server

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// GetEntityTypeActions serves GET /api/v1/entity-types/{key}/actions.
func (h *handlers) GetEntityTypeActions(context.Context, api.GetEntityTypeActionsRequestObject) (api.GetEntityTypeActionsResponseObject, error) {
	return nil, notImplemented()
}

// GetEntityTypeActionsVersion serves GET /api/v1/entity-types/{key}/actions/versions/{n}.
func (h *handlers) GetEntityTypeActionsVersion(context.Context, api.GetEntityTypeActionsVersionRequestObject) (api.GetEntityTypeActionsVersionResponseObject, error) {
	return nil, notImplemented()
}

// PutEntityTypeActions serves PUT /api/v1/entity-types/{key}/actions.
func (h *handlers) PutEntityTypeActions(context.Context, api.PutEntityTypeActionsRequestObject) (api.PutEntityTypeActionsResponseObject, error) {
	return nil, notImplemented()
}
