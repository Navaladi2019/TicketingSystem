package workerguard

import (
	"context"
	"testing"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

// A child's summary and details are in the parent's history and in the child's,
// so they are dropped if either is a nava.agent.
func TestChildMetadataOfAnAgent(t *testing.T) {
	const other = "nava.interpreter"
	for name, tc := range map[string]struct {
		parent, child string
		dropped       bool
	}{
		"agent starts a child":  {AgentWorkflowType, other, true},
		"agent is started":      {other, AgentWorkflowType, true},
		"no agent (TODO-013)":   {other, other, false},
		"agent starts an agent": {AgentWorkflowType, AgentWorkflowType, true},
	} {
		t.Run(name, func(t *testing.T) {
			var suite testsuite.WorkflowTestSuite
			env := suite.NewTestWorkflowEnvironment()
			var got workflow.ChildWorkflowOptions
			env.RegisterWorkflowWithOptions(func(ctx workflow.Context) error {
				ctx = workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{WorkflowID: "id", StaticSummary: "text", StaticDetails: "text"})
				got = workflow.GetChildWorkflowOptions(noChildSummary(ctx, tc.child))
				return nil
			}, workflow.RegisterOptions{Name: tc.parent})
			env.ExecuteWorkflow(tc.parent)
			if err := env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if dropped := got.StaticSummary == "" && got.StaticDetails == ""; dropped != tc.dropped || got.WorkflowID != "id" {
				t.Errorf("got %+v, want dropped = %v", got, tc.dropped)
			}
		})
	}
}

func TestAgentActivityOptions(t *testing.T) {
	for name, tc := range map[string]struct {
		opts workflow.ActivityOptions
		ok   bool
	}{
		"plain":           {workflow.ActivityOptions{}, true},
		"priority number": {workflow.ActivityOptions{Priority: temporal.Priority{PriorityKey: 2}}, true},
		"activity id":     {workflow.ActivityOptions{ActivityID: "customer text"}, false},
		"fairness key":    {workflow.ActivityOptions{Priority: temporal.Priority{FairnessKey: "customer text"}}, false},
	} {
		for _, kind := range []string{AgentWorkflowType, "nava.interpreter"} {
			t.Run(name+", "+kind, func(t *testing.T) {
				ok := tc.ok || kind != AgentWorkflowType
				id := WorkflowID(tenantA, kind, tenantB)
				h := newHarness(t, id)
				ran := false
				h.env.RegisterActivityWithOptions(func(context.Context) error {
					ran = true
					return nil
				}, activity.RegisterOptions{Name: "act"})
				h.env.RegisterWorkflowWithOptions(func(ctx workflow.Context) error {
					o := tc.opts
					o.StartToCloseTimeout = time.Minute
					err := workflow.ExecuteActivity(workflow.WithActivityOptions(ctx, o), "act").Get(ctx, nil)
					if !ok {
						wantGuardError(t, err, guardActivityArgs, outcomeRecordData)
						return nil
					}
					return err
				}, workflow.RegisterOptions{Name: kind})
				h.env.ExecuteWorkflow(kind)
				if err := h.env.GetWorkflowError(); err != nil {
					t.Fatal(err)
				}
				if ran != ok {
					t.Errorf("activity ran = %v, want %v", ran, ok)
				}
				if ok {
					h.wantNoAlerts()
				} else {
					h.wantDenyAlert(guardActivityArgs, outcomeRecordData, id)
				}
			})
		}
	}
}

func TestAgentSearchAttributes(t *testing.T) {
	custom := temporal.NewSearchAttributeKeyKeyword("customer text")
	own := tenantSearchAttributeKey().ValueSet(tenantA.String())
	typed := func(us ...temporal.SearchAttributeUpdate) func(workflow.Context) error {
		return func(ctx workflow.Context) error { return workflow.UpsertTypedSearchAttributes(ctx, us...) }
	}
	untyped := func(m map[string]any) func(workflow.Context) error {
		//nolint:staticcheck // SA1019: the untyped form is deprecated, but a workflow can still call it.
		return func(ctx workflow.Context) error { return workflow.UpsertSearchAttributes(ctx, m) }
	}
	for name, tc := range map[string]struct {
		upsert func(workflow.Context) error
		ok     bool
	}{
		"own tenant":           {typed(own), true},
		"own tenant, untyped":  {untyped(map[string]any{TenantSearchAttribute: tenantA.String()}), true},
		"another set":          {typed(custom.ValueSet("x")), false},
		"another unset":        {typed(custom.ValueUnset()), false},
		"another beside ours":  {typed(own, custom.ValueSet("x")), false},
		"another, untyped":     {untyped(map[string]any{"customer text": "x"}), false},
		"beside ours, untyped": {untyped(map[string]any{TenantSearchAttribute: tenantA.String(), "customer text": "x"}), false},
	} {
		t.Run(name, func(t *testing.T) {
			id := agentID(tenantA)
			h := newHarness(t, id)
			runAgent(t, h, func(ctx workflow.Context) error {
				err := tc.upsert(ctx)
				if !tc.ok {
					wantGuardError(t, err, guardSearchAttribute, outcomeSearchAttribute)
					return nil
				}
				return err
			})
			if err := h.env.GetWorkflowError(); err != nil {
				t.Fatal(err)
			}
			if tc.ok {
				h.wantNoAlerts()
			} else {
				h.wantDenyAlert(guardSearchAttribute, outcomeSearchAttribute, id)
			}
		})
	}
}

func TestChildOptionsOfAnAgent(t *testing.T) {
	custom := temporal.NewSearchAttributeKeyKeyword("customer text")
	for name, tc := range map[string]struct {
		opts workflow.ChildWorkflowOptions
		want string
	}{
		"none":       {workflow.ChildWorkflowOptions{}, outcomeAllow},
		"own tenant": {workflow.ChildWorkflowOptions{TypedSearchAttributes: temporal.NewSearchAttributes(tenantSearchAttributeKey().ValueSet(tenantA.String()))}, outcomeAllow},
		"another":    {workflow.ChildWorkflowOptions{TypedSearchAttributes: temporal.NewSearchAttributes(custom.ValueSet("x"))}, outcomeSearchAttribute},
		"another beside ours": {workflow.ChildWorkflowOptions{TypedSearchAttributes: temporal.NewSearchAttributes(
			tenantSearchAttributeKey().ValueSet(tenantA.String()), custom.ValueSet("x"))}, outcomeSearchAttribute},
		"untyped":      {workflow.ChildWorkflowOptions{SearchAttributes: map[string]any{"customer text": "x"}}, outcomeSearchAttribute}, //nolint:staticcheck // SA1019: still settable
		"fairness key": {workflow.ChildWorkflowOptions{Priority: temporal.Priority{FairnessKey: "customer text"}}, outcomeRecordData},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, agentID(tenantA))
			h.env.RegisterWorkflowWithOptions(func(workflow.Context) error { return nil }, workflow.RegisterOptions{Name: "child"})
			runAgent(t, h, func(ctx workflow.Context) error {
				o := tc.opts
				o.WorkflowID = idOf(tenantA)
				err := workflow.ExecuteChildWorkflow(workflow.WithChildOptions(ctx, o), "child").Get(ctx, nil)
				if tc.want != outcomeAllow {
					wantGuardError(t, err, guardChild, tc.want)
				}
				return nil
			})
			if tc.want == outcomeAllow {
				h.wantNoAlerts()
			}
		})
	}
}
