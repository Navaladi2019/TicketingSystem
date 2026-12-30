package server

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/api"
)

// The workflow runs of a record, one run, and the stop (ADR-024 D7, D8, D11,
// D12; TICK-1958). What a reader may see of a run is decided by
// internal/workflow/visibility and nowhere else.

// ListRecordRuns serves GET /api/v1/records/{entity}/{id}/runs.
func (h *handlers) ListRecordRuns(context.Context, api.ListRecordRunsRequestObject) (api.ListRecordRunsResponseObject, error) {
	return nil, notImplemented()
}

// GetWorkflowRun serves GET /api/v1/workflow-runs/{id}.
func (h *handlers) GetWorkflowRun(context.Context, api.GetWorkflowRunRequestObject) (api.GetWorkflowRunResponseObject, error) {
	return nil, notImplemented()
}

// StopWorkflowRun serves POST /api/v1/workflow-runs/{id}:stop.
func (h *handlers) StopWorkflowRun(context.Context, api.StopWorkflowRunRequestObject) (api.StopWorkflowRunResponseObject, error) {
	return nil, notImplemented()
}
