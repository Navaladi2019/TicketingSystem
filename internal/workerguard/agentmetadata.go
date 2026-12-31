package workerguard

import (
	"time"

	"go.temporal.io/sdk/workflow"
)

// An event's user metadata (a summary, and a child's details) is free text for
// Temporal's UI, and the SDK records it with a converter that doesn't know the
// workflow's type. In nava.agent it is dropped, not refused: it changes nothing
// in the run, a library may set it, and the SDK itself names its timers.

func noActivitySummary(ctx workflow.Context) workflow.Context {
	if !isAgentWorkflow(ctx) {
		return ctx
	}
	o := workflow.GetActivityOptions(ctx)
	if o.Summary == "" {
		return ctx
	}
	o.Summary = ""
	return workflow.WithActivityOptions(ctx, o)
}

func noLocalActivitySummary(ctx workflow.Context) workflow.Context {
	if !isAgentWorkflow(ctx) {
		return ctx
	}
	o := workflow.GetLocalActivityOptions(ctx)
	if o.Summary == "" {
		return ctx
	}
	o.Summary = ""
	return workflow.WithLocalActivityOptions(ctx, o)
}

// noChildSummary also covers the start of an agent by another workflow: the
// child's own history gets the metadata too.
func noChildSummary(ctx workflow.Context, childType string) workflow.Context {
	if !isAgentWorkflow(ctx) && childType != AgentWorkflowType {
		return ctx
	}
	o := workflow.GetChildWorkflowOptions(ctx)
	if o.StaticSummary == "" && o.StaticDetails == "" {
		return ctx
	}
	o.StaticSummary, o.StaticDetails = "", ""
	return workflow.WithChildOptions(ctx, o)
}

// NewTimerWithOptions also gets the timers of workflow.Sleep and of the Await
// functions.
func (o *workflowOutbound) NewTimerWithOptions(ctx workflow.Context, d time.Duration, options workflow.TimerOptions) workflow.Future {
	if isAgentWorkflow(ctx) {
		options.Summary = ""
	}
	return o.Next.NewTimerWithOptions(ctx, d, options)
}
