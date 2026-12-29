package server

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
)

// ListRecordDecisions serves GET /api/v1/records/{entity}/{id}/decisions.
func (h *handlers) ListRecordDecisions(context.Context, api.ListRecordDecisionsRequestObject) (api.ListRecordDecisionsResponseObject, error) {
	return nil, notImplemented()
}

// decisionBody is not written yet.
func decisionBody(read.Entry, func(string) bool) (api.RecordDecision, error) {
	return api.RecordDecision{}, nil
}
