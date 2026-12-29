package server

import (
	"context"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// runActionPattern is the mux pattern of runRecordAction.
const runActionPattern = "POST " + baseURL + "/api/v1/records/{entity}/{id}/actions/{key}"

// RunRecordAction serves POST /api/v1/records/{entity}/{id}/actions/{key}.
func (h *handlers) RunRecordAction(context.Context, api.RunRecordActionRequestObject) (api.RunRecordActionResponseObject, error) {
	return nil, notImplemented()
}

func (r *notFoundResponse) VisitRunRecordActionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
