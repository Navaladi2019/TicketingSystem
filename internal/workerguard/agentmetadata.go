package workerguard

import (
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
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

// Some options are free text that a command carries into the shared history as
// it is. In nava.agent they are refused, not dropped: they change what the
// command does, and neither our code nor ADK sets them.

// agentActivityOptionsOK: an agent's activity has the SDK's own id and no
// fairness key.
func agentActivityOptionsOK(ctx workflow.Context) bool {
	if !isAgentWorkflow(ctx) {
		return true
	}
	o := workflow.GetActivityOptions(ctx)
	return o.ActivityID == "" && o.Priority.FairnessKey == ""
}

// agentChildOutcome is the same rule for a child that an agent starts, and
// lets it set no search attribute but NavaTenantId.
func agentChildOutcome(ctx workflow.Context, o workflow.ChildWorkflowOptions, tenant uuid.UUID) string {
	if !isAgentWorkflow(ctx) {
		return outcomeAllow
	}
	if o.Priority.FairnessKey != "" {
		return outcomeRecordData
	}
	//nolint:staticcheck // SA1019: the untyped map is deprecated, but a workflow can still set it.
	if !onlyTenantAttribute(o.SearchAttributes) ||
		o.TypedSearchAttributes.Size() > 0 && !onlyTenantUpdates([]temporal.SearchAttributeUpdate{o.TypedSearchAttributes.Copy()}, tenant) {
		return outcomeSearchAttribute
	}
	return outcomeAllow
}

func onlyTenantAttribute(attributes map[string]any) bool {
	for name := range attributes {
		if name != TenantSearchAttribute {
			return false
		}
	}
	return true
}

// onlyTenantUpdates: every update sets NavaTenantId to tenant and nothing else.
// Each is applied alone, because the SDK doesn't show an unset attribute, whose
// name would still be recorded.
func onlyTenantUpdates(updates []temporal.SearchAttributeUpdate, tenant uuid.UUID) bool {
	for _, u := range updates {
		after := temporal.NewSearchAttributes(u)
		if v, ok := after.GetKeyword(tenantSearchAttributeKey()); !ok || v != tenant.String() || after.Size() != 1 {
			return false
		}
	}
	return true
}
