package authz

// TICK-1574 (ADR-019 D11, annex 2, PLAN-019 P19-01): the date sweep runs as
// workflow type date.sweep on nava-tq, one chain per tenant. It has the start
// rules of audit.seal: nava-relay starts it on nava-tq under a `t:<tenant>:`
// workflow id, and nothing else does. It is start-only: each run books the
// next one through the outbox under the tenant's date_sweep_head lock, so no
// worker command may name it, and a child or continue-as-new of date.sweep is
// denied. No run can then start another outside the lock.

import (
	"testing"

	commandpb "go.temporal.io/api/command/v1"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/server/common/authorization"
)

const (
	dateSweepType = "date.sweep"
	// sweepRunA is one run of tenantA's sweep chain.
	sweepRunA = "t:tenantA:date.sweep:7"
)

// Positive: the relay starts (and signal-with-starts) a sweep run on nava-tq,
// and the worker polls that queue; no new queue.
func TestRelayStartsDateSweep(t *testing.T) {
	requireWorkloadAllow(t, Relay, wf+"StartWorkflowExecution", interpreterStart(sweepRunA, dateSweepType))
	requireWorkloadAllow(t, Relay, wf+"SignalWithStartWorkflowExecution", auditSealSignalWithStart(sweepRunA, dateSweepType))
	if got := workflowTypeQueue(dateSweepType); got != "nava-tq" {
		t.Fatalf("workflowTypeQueue(date.sweep) = %q, want nava-tq", got)
	}
}

// Negative: no identity but the relay may start date.sweep.
func TestDateSweepStartedByRelayOnly(t *testing.T) {
	start := interpreterStart(sweepRunA, dateSweepType)
	sws := auditSealSignalWithStart(sweepRunA, dateSweepType)
	for _, id := range []Identity{Worker, Core, Operator} {
		t.Run(string(id), func(t *testing.T) {
			requireAPIDeny(t, id, wf+"StartWorkflowExecution", start)
			requireAPIDeny(t, id, wf+"SignalWithStartWorkflowExecution", sws)
		})
	}
	decision, _, _ := authorizeAs(t, "", wf+"StartWorkflowExecution", start)
	if decision != authorization.DecisionDeny {
		t.Fatalf("no identity: decision = %v, want deny", decision)
	}
}

// Negative: the relay may start date.sweep only on nava-tq, as a NORMAL
// queue; schema-backfill, the other platform queue, is no side door.
func TestDateSweepOtherQueuesDenied(t *testing.T) {
	for _, c := range []struct {
		name   string
		tq     string
		kind   enumspb.TaskQueueKind
		normal string
		reason string
	}{
		{"empty queue", "", enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"schema-backfill queue", schemaBackfillQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"own-name queue", "date-sweep", enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"look-alike queue", "nava-tq ", enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"sticky kind", "nava-tq", enumspb.TASK_QUEUE_KIND_STICKY, "nava-tq", ReasonTaskQueueKind},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := interpreterStart(sweepRunA, dateSweepType)
			start.TaskQueue = tqOf(c.tq, c.kind, c.normal)
			requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", start, c.reason)
			sws := auditSealSignalWithStart(sweepRunA, dateSweepType)
			sws.TaskQueue = tqOf(c.tq, c.kind, c.normal)
			requireWorkloadDeny(t, Relay, wf+"SignalWithStartWorkflowExecution", sws, c.reason)
		})
	}
}

// Negative: a sweep run must name a tenant in its workflow id.
func TestDateSweepNeedsTenantPrefix(t *testing.T) {
	for _, id := range []string{"date.sweep:7", "t::date.sweep:7", "t:tenantA", "", "tenantA:date.sweep:7"} {
		t.Run(id, func(t *testing.T) {
			requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", interpreterStart(id, dateSweepType), ReasonNoTenantPrefix)
		})
	}
}

// Negative: the allow-list is exact match.
func TestDateSweepLookAlikeTypesDenied(t *testing.T) {
	for _, wt := range []string{"date.sweep2", "date.Sweep", "date.sweep ", " date.sweep", "date_sweep", "date-sweep", "date", "sweep", "date.sweep:7", "date.due"} {
		t.Run(wt, func(t *testing.T) { requireTypeDenied(t, wt) })
	}
}

// Negative: a worker command may not name date.sweep. A child or a
// continue-as-new of date.sweep, from an interpreter run or from a sweep run,
// is denied as workflow_type_not_allowed, so a compromised worker cannot fork
// a second chain around the head's lock.
func TestWorkerCommandsCannotNameDateSweep(t *testing.T) {
	tok := taskToken(t, wfA)
	sweepTok := taskToken(t, sweepRunA)
	child := func(workflowID string) *commandpb.Command {
		cmd := interpreterChild(workflowID, jsonString("tenantA"))
		cmd.GetStartChildWorkflowExecutionCommandAttributes().WorkflowType.Name = dateSweepType
		return cmd
	}
	can := func() *commandpb.Command {
		cmd := interpreterContinueAsNew(jsonString("tenantA"))
		cmd.GetContinueAsNewWorkflowExecutionCommandAttributes().WorkflowType.Name = dateSweepType
		return cmd
	}
	canInheritQueue := can()
	canInheritQueue.GetContinueAsNewWorkflowExecutionCommandAttributes().TaskQueue = nil

	for _, c := range []denyCase{
		{name: "interpreter starts a sweep child", req: respond(tok, child("t:tenantA:date.sweep:8")),
			reason: ReasonWorkflowType, command: "StartChildWorkflowExecution", workflowID: wfA,
			target: "t:tenantA:date.sweep:8", commandIdx: "0"},
		{name: "sweep starts a sweep child", req: respond(sweepTok, child("t:tenantA:date.sweep:8")),
			reason: ReasonWorkflowType, command: "StartChildWorkflowExecution", workflowID: sweepRunA,
			target: "t:tenantA:date.sweep:8", commandIdx: "0"},
		{name: "interpreter continues as a sweep", req: respond(tok, can()),
			reason: ReasonWorkflowType, command: "ContinueAsNewWorkflowExecution", workflowID: wfA, commandIdx: "0"},
		{name: "sweep continues as a sweep", req: respond(sweepTok, can()),
			reason: ReasonWorkflowType, command: "ContinueAsNewWorkflowExecution", workflowID: sweepRunA, commandIdx: "0"},
		{name: "sweep continues as a sweep, inherited queue", req: respond(sweepTok, canInheritQueue),
			reason: ReasonWorkflowType, command: "ContinueAsNewWorkflowExecution", workflowID: sweepRunA, commandIdx: "0"},
	} {
		t.Run(c.name, func(t *testing.T) { requireCommandDeny(t, c) })
	}
	_, _, logs := authorizeWorker(t, respond(tok, can()))
	if len(logs) != 1 || logs[0]["detail"] != `workflow type "date.sweep" is start-only` {
		t.Fatalf("log detail = %v, want the start-only detail", logs)
	}
}

// Positive and negative: a sweep run keeps its ordinary commands, and the E1
// tenant checks hold for it, so tenantA's sweep cannot act as tenantB.
func TestDateSweepRunKeepsOrdinaryCommandsAndTenantChecks(t *testing.T) {
	sweepTok := taskToken(t, sweepRunA)
	requireCommandAllow(t, respond(sweepTok, scheduleActivity(jsonString("tenantA"))))
	requireCommandAllow(t, respond(sweepTok, &commandpb.Command{CommandType: enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION}))
	for _, c := range []denyCase{
		{name: "activity as tenant B", req: respond(sweepTok, scheduleActivity(jsonString("tenantB"))),
			reason: ReasonActivityHeader, command: "ScheduleActivityTask"},
		{name: "signal tenant B sweep", req: respond(sweepTok, signalExternal(Namespace, "t:tenantB:date.sweep:7")),
			reason: ReasonCrossTenant, command: "SignalExternalWorkflowExecution", target: "t:tenantB:date.sweep:7"},
	} {
		c.workflowID, c.commandIdx = sweepRunA, "0"
		t.Run(c.name, func(t *testing.T) { requireCommandDeny(t, c) })
	}
	requireWorkloadDeny(t, Relay, wf+"SignalWorkflowExecution", &workflowservice.SignalWorkflowExecutionRequest{
		Namespace: Namespace, SignalName: "event", WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: "date.sweep:7"}},
		ReasonNoTenantPrefix)
}
