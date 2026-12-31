package workerguard

import (
	"testing"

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
