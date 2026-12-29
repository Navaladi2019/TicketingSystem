package authz

// TICK-1946 (ADR-024 D7 "Dead runs", P24-03): the hourly check finds runs that
// ended without telling us. It needs two policy entries. nava-worker may
// describe one workflow under a tenant prefix (D9e, as for history reads), and
// the check runs as workflow type run.check on nava-tq with the start rules of
// date.sweep: only nava-relay starts it, under a `t:<tenant>:` id.

import (
	"testing"

	commandpb "go.temporal.io/api/command/v1"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/server/common/authorization"
)

const (
	describeAPI  = wf + "DescribeWorkflowExecution"
	runCheckType = "run.check"
	// runCheckA is one hourly check of tenantA: t:<tenant>:run.check:<outbox id>.
	runCheckA = "t:tenantA:run.check:7"
)

func describeRequest(id string) *workflowservice.DescribeWorkflowExecutionRequest {
	return &workflowservice.DescribeWorkflowExecutionRequest{Namespace: Namespace,
		Execution: &commonpb.WorkflowExecution{WorkflowId: id}}
}

// Positive: any id under a tenant prefix. The policy cannot tell one tenant
// from another, so tenantB's id passes too: PR 2's port keeps tenants apart.
func TestWorkerDescribesTenantRun(t *testing.T) {
	for _, id := range []string{wfA, runCheckA, "t:tenantA:nava.agent:7", "t:tenantB:nava.interpreter:1"} {
		t.Run(id, func(t *testing.T) {
			called, err := callUnary(t, peerCtx(string(Worker), true), describeAPI, describeRequest(id))
			requireAllowed(t, called, err)
			requireWorkloadAllow(t, Worker, describeAPI, describeRequest(id))
		})
	}
}

// Negative: an id without the prefix, an empty one, or one of Temporal's own.
func TestWorkerDescribeNeedsTenantPrefix(t *testing.T) {
	for _, id := range append(systemWorkflowIDs(), "", "t:", "t::x", "t:tenantA", "T:tenantA:x", "tenantA:x", " "+wfA,
		"nava.interpreter:1", "temporal-sys-scheduler:"+wfA) {
		t.Run(id, func(t *testing.T) {
			called, err := callUnary(t, peerCtx(string(Worker), true), describeAPI, describeRequest(id))
			requireDenied(t, called, err)
			requireWorkloadDeny(t, Worker, describeAPI, describeRequest(id), ReasonNoTenantPrefix)
		})
	}
	// A run id names no tenant, so it does not replace the workflow id.
	req := describeRequest("")
	req.Execution.RunId = "0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90"
	requireWorkloadDeny(t, Worker, describeAPI, req, ReasonNoTenantPrefix)
	requireWorkloadDeny(t, Worker, describeAPI,
		&workflowservice.DescribeWorkflowExecutionRequest{Namespace: Namespace}, ReasonNoTenantPrefix)
}

// Negative: a request of another type, or none, and another namespace.
func TestWorkerDescribeMalformedAndNamespace(t *testing.T) {
	requireWorkloadDeny(t, Worker, describeAPI, nil, ReasonMalformedRequest)
	requireWorkloadDeny(t, Worker, describeAPI, &workflowservice.GetWorkflowExecutionHistoryRequest{Namespace: Namespace,
		Execution: &commonpb.WorkflowExecution{WorkflowId: wfA}}, ReasonMalformedRequest)
	for _, ns := range []string{"", "default", "temporal-system", "NAVA"} {
		req := describeRequest(wfA)
		req.Namespace = ns
		called, err := callUnary(t, peerCtx(string(Worker), true), describeAPI, req)
		requireDenied(t, called, err)
	}
}

// Negative: the worker asks about one run it can name. It still cannot find
// runs, or end, cancel or reset one, and no other identity gains the call.
func TestWorkerDescribeOpensNothingElse(t *testing.T) {
	exec := &commonpb.WorkflowExecution{WorkflowId: wfA}
	for name, req := range map[string]any{
		"ListWorkflowExecutions":         &workflowservice.ListWorkflowExecutionsRequest{Namespace: Namespace},
		"ListOpenWorkflowExecutions":     &workflowservice.ListOpenWorkflowExecutionsRequest{Namespace: Namespace},
		"ListClosedWorkflowExecutions":   &workflowservice.ListClosedWorkflowExecutionsRequest{Namespace: Namespace},
		"ListArchivedWorkflowExecutions": &workflowservice.ListArchivedWorkflowExecutionsRequest{Namespace: Namespace},
		// The Scan message is deprecated; List has the same fields.
		"ScanWorkflowExecutions":         &workflowservice.ListWorkflowExecutionsRequest{Namespace: Namespace},
		"CountWorkflowExecutions":        &workflowservice.CountWorkflowExecutionsRequest{Namespace: Namespace},
		"TerminateWorkflowExecution":     &workflowservice.TerminateWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"RequestCancelWorkflowExecution": &workflowservice.RequestCancelWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"ResetWorkflowExecution":         &workflowservice.ResetWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
	} {
		t.Run(name, func(t *testing.T) { requireAPIDeny(t, Worker, wf+name, req) })
	}
	for _, id := range []Identity{Relay, Offboard} {
		t.Run(string(id), func(t *testing.T) { requireAPIDeny(t, id, describeAPI, describeRequest(offboardID)) })
	}
}

// Positive: the relay starts (and signal-with-starts) a check on nava-tq.
func TestRelayStartsRunCheck(t *testing.T) {
	requireWorkloadAllow(t, Relay, wf+"StartWorkflowExecution", interpreterStart(runCheckA, runCheckType))
	requireWorkloadAllow(t, Relay, wf+"SignalWithStartWorkflowExecution", auditSealSignalWithStart(runCheckA, runCheckType))
}

// Negative: no identity but the relay may start one.
func TestRunCheckStartedByRelayOnly(t *testing.T) {
	start := interpreterStart(runCheckA, runCheckType)
	sws := auditSealSignalWithStart(runCheckA, runCheckType)
	for _, id := range []Identity{Worker, Core, Operator, Offboard} {
		t.Run(string(id), func(t *testing.T) {
			requireAPIDeny(t, id, wf+"StartWorkflowExecution", start)
			requireAPIDeny(t, id, wf+"SignalWithStartWorkflowExecution", sws)
		})
	}
	if decision, _, _ := authorizeAs(t, "", wf+"StartWorkflowExecution", start); decision != authorization.DecisionDeny {
		t.Fatalf("no identity: decision = %v, want deny", decision)
	}
}

// Negative: only nava-tq, as a NORMAL queue.
func TestRunCheckOtherQueuesDenied(t *testing.T) {
	for _, c := range []struct {
		name, tq string
		kind     enumspb.TaskQueueKind
		normal   string
		reason   string
	}{
		{"empty queue", "", enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"schema-backfill queue", schemaBackfillQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"agent queue", agentQueue, enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"own-name queue", "run-check", enumspb.TASK_QUEUE_KIND_NORMAL, "", ReasonTaskQueue},
		{"sticky kind", "nava-tq", enumspb.TASK_QUEUE_KIND_STICKY, "nava-tq", ReasonTaskQueueKind},
	} {
		t.Run(c.name, func(t *testing.T) {
			start := interpreterStart(runCheckA, runCheckType)
			start.TaskQueue = tqOf(c.tq, c.kind, c.normal)
			requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", start, c.reason)
			sws := auditSealSignalWithStart(runCheckA, runCheckType)
			sws.TaskQueue = start.TaskQueue
			requireWorkloadDeny(t, Relay, wf+"SignalWithStartWorkflowExecution", sws, c.reason)
		})
	}
}

// Negative: a check names its tenant in its workflow id.
func TestRunCheckNeedsTenantPrefix(t *testing.T) {
	for _, id := range []string{"run.check:7", "t::run.check:7", "t:tenantA", "", "tenantA:run.check:7"} {
		t.Run(id, func(t *testing.T) {
			requireWorkloadDeny(t, Relay, wf+"StartWorkflowExecution", interpreterStart(id, runCheckType), ReasonNoTenantPrefix)
			requireWorkloadDeny(t, Relay, wf+"SignalWithStartWorkflowExecution", auditSealSignalWithStart(id, runCheckType), ReasonNoTenantPrefix)
		})
	}
}

// Negative: the allow-list is exact match.
func TestRunCheckLookAlikeTypesDenied(t *testing.T) {
	for _, wt := range []string{"run.check2", "run.Check", "run.check ", " run.check", "run_check", "run-check", "run", "check", "run.check:7"} {
		t.Run(wt, func(t *testing.T) { requireTypeDenied(t, wt) })
	}
}

// Negative: a worker command may not name run.check, from an interpreter run
// or from a check itself, so every check is a relay start.
func TestWorkerCommandsCannotNameRunCheck(t *testing.T) {
	const target = "t:tenantA:run.check:8"
	for _, from := range []string{wfA, runCheckA} {
		child := interpreterChild(target, jsonString("tenantA"))
		child.GetStartChildWorkflowExecutionCommandAttributes().WorkflowType.Name = runCheckType
		can := interpreterContinueAsNew(jsonString("tenantA"))
		can.GetContinueAsNewWorkflowExecutionCommandAttributes().WorkflowType.Name = runCheckType
		tok := taskToken(t, from)
		for _, c := range []denyCase{
			{name: from + " starts a child", req: respond(tok, child), command: "StartChildWorkflowExecution", target: target},
			{name: from + " continues as it", req: respond(tok, can), command: "ContinueAsNewWorkflowExecution"},
		} {
			c.reason, c.workflowID, c.commandIdx = ReasonWorkflowType, from, "0"
			t.Run(c.name, func(t *testing.T) {
				requireCommandDeny(t, c)
				_, _, logs := authorizeWorker(t, c.req)
				if len(logs) != 1 || logs[0]["detail"] != `workflow type "run.check" is start-only` {
					t.Fatalf("log detail = %v, want the start-only detail", logs)
				}
			})
		}
	}
}

// Positive and negative: a check keeps its ordinary commands, and the E1
// tenant checks hold for it.
func TestRunCheckKeepsOrdinaryCommandsAndTenantChecks(t *testing.T) {
	tok := taskToken(t, runCheckA)
	requireCommandAllow(t, respond(tok, scheduleActivity(jsonString("tenantA"))))
	requireCommandAllow(t, respond(tok, &commandpb.Command{CommandType: enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION}))
	requireCommandDeny(t, denyCase{req: respond(tok, scheduleActivity(jsonString("tenantB"))), reason: ReasonActivityHeader,
		command: "ScheduleActivityTask", workflowID: runCheckA, commandIdx: "0"})
}
