package authz

// TICK-1339 (PLAN-013 P13-01, ADR-012 D1a, RFC-030 D3-ADK (1), (5)): the agent
// loop runs as workflow type nava.agent, a child of the interpreter, on one
// queue per ADK pin.

import (
	"testing"

	commandpb "go.temporal.io/api/command/v1"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/server/common/authorization"
)

const (
	agentType  = "nava.agent"
	agentQueue = "nava-agent-gadk1.0.0-adk2.8.0"
	agentA     = "t:tenantA:nava.agent:7"
	// interpreterA is an interpreter run's id, the one kind that starts agents.
	interpreterA = "t:tenantA:nava.interpreter:1"
)

func agentChild(target, queue string) *commandpb.Command {
	cmd := startChild(Namespace, target)
	a := cmd.GetStartChildWorkflowExecutionCommandAttributes()
	a.WorkflowType = &commonpb.WorkflowType{Name: agentType}
	a.TaskQueue = tqOf(queue, enumspb.TASK_QUEUE_KIND_NORMAL, "")
	return cmd
}

func agentContinueAsNew(queue string) *commandpb.Command {
	cmd := interpreterContinueAsNew(jsonString("tenantA"))
	a := cmd.GetContinueAsNewWorkflowExecutionCommandAttributes()
	a.WorkflowType = &commonpb.WorkflowType{Name: agentType}
	a.TaskQueue = tqOf(queue, enumspb.TASK_QUEUE_KIND_NORMAL, "")
	return cmd
}

// Positive: the interpreter starts an agent as a child on its pin's queue, the
// agent continues as itself there, the worker polls the queue, and the relay
// signals it.
func TestAgentRunsAsInterpreterChild(t *testing.T) {
	requireCommandAllow(t, respond(taskToken(t, interpreterA), agentChild(agentA, agentQueue)))
	requireCommandAllow(t, respond(taskToken(t, agentA), agentContinueAsNew(agentQueue)))
	inherited := agentContinueAsNew(agentQueue)
	inherited.GetContinueAsNewWorkflowExecutionCommandAttributes().TaskQueue = nil
	requireCommandAllow(t, respond(taskToken(t, agentA), inherited))
	requireCommandAllow(t, respond(taskToken(t, agentA), scheduleActivity(jsonString("tenantA"))))
	tq := tqOf(agentQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "")
	requireWorkloadAllow(t, Worker, wf+"PollWorkflowTaskQueue",
		&workflowservice.PollWorkflowTaskQueueRequest{Namespace: Namespace, TaskQueue: tq})
	requireWorkloadAllow(t, Worker, wf+"PollActivityTaskQueue",
		&workflowservice.PollActivityTaskQueueRequest{Namespace: Namespace, TaskQueue: tq})
	requireWorkloadAllow(t, Relay, wf+"SignalWorkflowExecution", &workflowservice.SignalWorkflowExecutionRequest{
		Namespace: Namespace, WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: agentA}})
}

// Negative: no identity starts an agent directly: not the relay (child-only),
// and nava-core, nava-operator and nava-offboard may neither start nor signal
// anything.
func TestAgentCannotBeStartedDirectly(t *testing.T) {
	start := &workflowservice.StartWorkflowExecutionRequest{Namespace: Namespace, WorkflowId: agentA,
		WorkflowType: &commonpb.WorkflowType{Name: agentType}, TaskQueue: tqOf(agentQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "")}
	signalStart := &workflowservice.SignalWithStartWorkflowExecutionRequest{Namespace: Namespace, WorkflowId: agentA,
		WorkflowType: start.WorkflowType, TaskQueue: start.TaskQueue}
	signal := &workflowservice.SignalWorkflowExecutionRequest{Namespace: Namespace,
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: agentA}}
	requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", start, ReasonWorkflowType)
	requireWorkloadDeny(t, Relay, wf+"SignalWithStartWorkflowExecution", signalStart, ReasonWorkflowType)
	for _, id := range []Identity{Core, Operator, Offboard, Worker} {
		for api, req := range map[string]any{
			"StartWorkflowExecution": start, "SignalWithStartWorkflowExecution": signalStart, "SignalWorkflowExecution": signal,
		} {
			if d, _, _ := authorizeAs(t, id, wf+api, req); d != authorization.DecisionDeny {
				t.Errorf("%s %s: %v, want deny", id, api, d)
			}
		}
	}
}

// Positive: removing a tenant ends its agent runs too (ADR-022 D10).
func TestOffboardEndsAgentRun(t *testing.T) {
	requireWorkloadAllow(t, Offboard, terminateAPI, terminateRequest("t:"+offboardTenant+":nava.agent:7"))
}

// Negative: only an interpreter run starts one: not another platform
// workflow, and not an agent (no agent starts an agent).
func TestAgentParentIsTheInterpreter(t *testing.T) {
	for _, parent := range []string{
		agentA, "t:tenantA:field_index.coordinator", "t:tenantA:field_index.backfill.run:1",
		schemaBackfillA, "t:tenantA:audit.seal:1", "t:tenantA:date.sweep:1", runCheckA,
		// TICK-1977 (SP-0 F9): an id that names no platform type is no interpreter run.
		"t:tenantA:wf:1", "t:tenantA:nava.agent.x:1", "t:tenantA:",
		"t:tenantA:nava.interpreter", "t:tenantA:nava.interpreter.x:1",
	} {
		t.Run(parent, func(t *testing.T) {
			target := "t:tenantA:nava.agent:8"
			requireCommandDeny(t, denyCase{req: respond(taskToken(t, parent), agentChild(target, agentQueue)),
				reason: ReasonWorkflowType, command: "StartChildWorkflowExecution", workflowID: parent, target: target, commandIdx: "0"})
		})
	}
	requireCommandDeny(t, denyCase{req: respond(taskToken(t, interpreterA), agentContinueAsNew(agentQueue)),
		reason: ReasonWorkflowType, command: "ContinueAsNewWorkflowExecution", workflowID: interpreterA, commandIdx: "0"})
}

// Positive and negative (TICK-1977): the parent rule trusts the parent's id, so
// an id under t:<tenant>:nava.interpreter: is an interpreter run on every way a
// run is made: a start, a signal-with-start, a child and a continue-as-new.
func TestInterpreterIDIsReserved(t *testing.T) {
	signalStart := func(wt string) *workflowservice.SignalWithStartWorkflowExecutionRequest {
		return &workflowservice.SignalWithStartWorkflowExecutionRequest{Namespace: Namespace, WorkflowId: interpreterA,
			SignalName: "event", WorkflowType: &commonpb.WorkflowType{Name: wt}, TaskQueue: interpreterQueue()}
	}
	child := func(wt string) *commandpb.Command {
		cmd := interpreterChild(interpreterA, jsonString("tenantA"))
		cmd.GetStartChildWorkflowExecutionCommandAttributes().WorkflowType.Name = wt
		return cmd
	}
	const other = "field_index.coordinator"

	requireWorkloadAllow(t, Relay, wf+"StartWorkflowExecution", interpreterStart(interpreterA, interpreterType))
	requireWorkloadAllow(t, Relay, wf+"SignalWithStartWorkflowExecution", signalStart(interpreterType))
	requireCommandAllow(t, respond(taskToken(t, wfA), child(interpreterType)))
	requireCommandAllow(t, respond(taskToken(t, interpreterA), interpreterContinueAsNew(jsonString("tenantA"))))

	requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", interpreterStart(interpreterA, other), ReasonWorkflowType)
	requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", interpreterStart(interpreterA, "date.sweep"), ReasonWorkflowType)
	requireWorkloadDeny(t, Relay, wf+"SignalWithStartWorkflowExecution", signalStart(other), ReasonWorkflowType)
	requireCommandDeny(t, denyCase{req: respond(taskToken(t, wfA), child(other)), reason: ReasonWorkflowType,
		command: "StartChildWorkflowExecution", workflowID: wfA, target: interpreterA, commandIdx: "0"})
	can := interpreterContinueAsNew(jsonString("tenantA"))
	can.GetContinueAsNewWorkflowExecutionCommandAttributes().WorkflowType.Name = other
	requireCommandDeny(t, denyCase{req: respond(taskToken(t, interpreterA), can), reason: ReasonWorkflowType,
		command: "ContinueAsNewWorkflowExecution", workflowID: interpreterA, commandIdx: "0"})
}

// Negative: an agent of another tenant.
func TestAgentCrossTenantChildDenied(t *testing.T) {
	target := "t:tenantB:nava.agent:7"
	requireCommandDeny(t, denyCase{req: respond(taskToken(t, interpreterA), agentChild(target, agentQueue)),
		reason: ReasonCrossTenant, command: "StartChildWorkflowExecution", workflowID: interpreterA, target: target, commandIdx: "0"})
}

// Negative: the type and the queue belong together, and the id form to the
// type, so a pin's queue is no side door and an unpinned queue is refused.
func TestAgentQueueAndIDAreBound(t *testing.T) {
	tok := taskToken(t, interpreterA)
	for _, q := range []string{"nava-tq", "schema-backfill", "nava-agent-", "nava-agent-gadk1.0.0-adk2.9.0"} {
		requireCommandDeny(t, denyCase{req: respond(tok, agentChild(agentA, q)), reason: ReasonTaskQueue,
			command: "StartChildWorkflowExecution", workflowID: interpreterA, target: agentA, commandIdx: "0"})
	}
	other := interpreterChild("t:tenantA:wf:1:child", jsonString("tenantA"))
	other.GetStartChildWorkflowExecutionCommandAttributes().TaskQueue = tqOf(agentQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "")
	requireCommandDeny(t, denyCase{req: respond(tok, other), reason: ReasonTaskQueue,
		command: "StartChildWorkflowExecution", workflowID: interpreterA, target: "t:tenantA:wf:1:child", commandIdx: "0"})
	requireCommandDeny(t, denyCase{req: respond(tok, interpreterChild(agentA, jsonString("tenantA"))), reason: ReasonWorkflowType,
		command: "StartChildWorkflowExecution", workflowID: interpreterA, target: agentA, commandIdx: "0"})
	requireCommandDeny(t, denyCase{req: respond(tok, agentChild("t:tenantA:wf:9", agentQueue)), reason: ReasonWorkflowType,
		command: "StartChildWorkflowExecution", workflowID: interpreterA, target: "t:tenantA:wf:9", commandIdx: "0"})
}
