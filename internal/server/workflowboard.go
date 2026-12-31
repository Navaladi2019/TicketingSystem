package server

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// GetWorkflowBoard serves GET /api/v1/workflow-definitions/{key}/board.
func (*handlers) GetWorkflowBoard(context.Context, api.GetWorkflowBoardRequestObject) (api.GetWorkflowBoardResponseObject, error) {
	return nil, notImplemented()
}
