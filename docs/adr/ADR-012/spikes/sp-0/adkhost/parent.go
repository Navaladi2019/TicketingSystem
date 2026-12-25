package adkhost

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ParentType is the interpreter's type; Parent stands for its agent step.
const ParentType = "nava.interpreter"

// ChildID is the id of the nava.agent run of run.
func ChildID(tenant, run uuid.UUID) string {
	return "t:" + tenant.String() + ":" + claimcheck.AgentIDKind + run.String()
}

// NewParent returns the parent, starting its child on queue.
func NewParent(queue string) func(workflow.Context, Start) (*Result, error) {
	return func(ctx workflow.Context, in Start) (*Result, error) {
		tenant, err := workerguard.TenantOf(workflow.GetInfo(ctx).WorkflowExecution.ID)
		if err != nil {
			return nil, err
		}
		cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{WorkflowID: ChildID(tenant, in.RunID), TaskQueue: queue})
		var res Result
		if err := workflow.ExecuteChildWorkflow(cctx, claimcheck.WorkflowType, in).Get(ctx, &res); err == nil {
			return &res, nil
		}
		// The run is failed loudly: a row, an alert, and the on_error edge.
		actx := workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: toolTimeout, RetryPolicy: &temporal.RetryPolicy{InitialInterval: 200 * time.Millisecond},
		})
		if err := workflow.ExecuteActivity(actx, "agent.MarkFailed", in).Get(ctx, nil); err != nil {
			return nil, err
		}
		return &Result{RunID: in.RunID}, nil
	}
}

// RegisterParent puts the parent on w.
func RegisterParent(w worker.Registry, db *rows.DB, log *slog.Logger, agentQueue string) {
	w.RegisterWorkflowWithOptions(NewParent(agentQueue), workflow.RegisterOptions{Name: ParentType})
	w.RegisterWorkflowWithOptions(probe, workflow.RegisterOptions{Name: ProbeType})
	w.RegisterActivityWithOptions(func(ctx context.Context, in Start) error {
		t, ok := workerguard.TenantFromContext(ctx)
		if !ok {
			return errors.New("no tenant")
		}
		log.Error("ALERT agent run failed", "run_id", in.RunID)
		return db.CloseRun(ctx, t, in.RunID, "failed", "on_error")
	}, activity.RegisterOptions{Name: "agent.MarkFailed"})
}

// ProbeType starts a nava.agent child of any tenant, to test the guard.
const ProbeType = "spike.probe"

// Probe is its input.
type Probe struct {
	Tenant uuid.UUID `json:"tenant"`
	RunID  uuid.UUID `json:"run_id"`
}

func probe(ctx workflow.Context, in Probe) error {
	cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{WorkflowID: ChildID(in.Tenant, in.RunID)})
	return workflow.ExecuteChildWorkflow(cctx, claimcheck.WorkflowType, Start{RunID: in.RunID}).Get(ctx, nil)
}
