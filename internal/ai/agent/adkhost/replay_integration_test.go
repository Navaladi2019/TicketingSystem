//go:build integration

package adkhost

import (
	historypb "go.temporal.io/api/history/v1"
	"go.temporal.io/sdk/workflow"
)

func (r *rig) execution(h *historypb.History) workflow.Execution {
	started := h.GetEvents()[0].GetWorkflowExecutionStartedEventAttributes()
	return workflow.Execution{ID: r.id(), RunID: started.GetOriginalExecutionRunId()}
}
