package authz

// Command inspection for RespondWorkflowTaskCompleted from nava-worker: ADR-001
// Annex A.2 TA-B3 with its continue-as-new clause replaced by erratum E1 (plan
// task T27b). The API gate (policy.go) has already passed when this runs, so the
// request targets namespace `nava`; this checks that no command in it reaches
// another tenant, and (ADR-001-A1 D9c) that no command or StickyAttributes hands
// work to a workflow type or task queue off the workload allow-list.

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	commandpb "go.temporal.io/api/command/v1"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	protocolpb "go.temporal.io/api/protocol/v1"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	updatepb "go.temporal.io/api/update/v1"
	"go.temporal.io/api/workflowservice/v1"
	tokenspb "go.temporal.io/server/api/token/v1"
)

const respondWorkflowTaskCompleted = wf + "RespondWorkflowTaskCompleted"

// TenantHeader is the workflow header the worker's ContextPropagator sets to the
// tenant id, as a default-converter (json/plain) string payload.
const TenantHeader = "nava-tenant"

// TenantSearchAttribute is the visibility-only tenant search attribute.
const TenantSearchAttribute = "NavaTenantId"

// Command deny reasons (erratum E1), used as the `reason` log field and metric tag.
const (
	ReasonTaskToken         = "task_token_invalid"
	ReasonNoTenantPrefix    = "workflow_id_no_tenant"
	ReasonCommandNotAllowed = "command_not_allowed"
	ReasonCrossTenant       = "command_cross_tenant"
	ReasonCommandNamespace  = "command_namespace"
	ReasonTenantHeader      = "continue_as_new_header"
	ReasonActivityHeader    = "activity_header"
	ReasonChildHeader       = "child_header"
	ReasonCronSchedule      = "continue_as_new_cron"
	// ReasonChildCron is a child start that sets a CronSchedule (TICK-576).
	ReasonChildCron = "child_cron"
	// ReasonChildRetryPolicy is a child start that sets a workflow RetryPolicy
	// (TICK-576).
	ReasonChildRetryPolicy = "child_retry_policy"
	ReasonTenantSearchAttr = "search_attribute_tenant"
	ReasonMalformedRequest = "request_malformed"
	ReasonProtocolMessage  = "protocol_message_not_allowed"
)

// Values of the `command` metric tag besides the command names below.
// commandStickyAttributes tags a denied response-level StickyAttributes (D9c);
// commandMessage tags a denied update protocol message (D9h-failures), whose
// command_index is its position in Messages.
const (
	commandNone             = "none"
	commandUnknown          = "unknown"
	commandStickyAttributes = "StickyAttributes"
	commandMessage          = "Message"
)

// commandNames is every command type of go.temporal.io/api v1.53.0 (unchanged since v1.50.1), by the name
// used for the `command` metric tag and log field. A type added by a later API
// version is tagged `unknown` (and denied, since it is not in allowedCommands).
var commandNames = map[enumspb.CommandType]string{
	enumspb.COMMAND_TYPE_UNSPECIFIED:                                "Unspecified",
	enumspb.COMMAND_TYPE_SCHEDULE_ACTIVITY_TASK:                     "ScheduleActivityTask",
	enumspb.COMMAND_TYPE_REQUEST_CANCEL_ACTIVITY_TASK:               "RequestCancelActivityTask",
	enumspb.COMMAND_TYPE_START_TIMER:                                "StartTimer",
	enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION:                "CompleteWorkflowExecution",
	enumspb.COMMAND_TYPE_FAIL_WORKFLOW_EXECUTION:                    "FailWorkflowExecution",
	enumspb.COMMAND_TYPE_CANCEL_TIMER:                               "CancelTimer",
	enumspb.COMMAND_TYPE_CANCEL_WORKFLOW_EXECUTION:                  "CancelWorkflowExecution",
	enumspb.COMMAND_TYPE_REQUEST_CANCEL_EXTERNAL_WORKFLOW_EXECUTION: "RequestCancelExternalWorkflowExecution",
	enumspb.COMMAND_TYPE_RECORD_MARKER:                              "RecordMarker",
	enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION:         "ContinueAsNewWorkflowExecution",
	enumspb.COMMAND_TYPE_START_CHILD_WORKFLOW_EXECUTION:             "StartChildWorkflowExecution",
	enumspb.COMMAND_TYPE_SIGNAL_EXTERNAL_WORKFLOW_EXECUTION:         "SignalExternalWorkflowExecution",
	enumspb.COMMAND_TYPE_UPSERT_WORKFLOW_SEARCH_ATTRIBUTES:          "UpsertWorkflowSearchAttributes",
	enumspb.COMMAND_TYPE_PROTOCOL_MESSAGE:                           "ProtocolMessage",
	enumspb.COMMAND_TYPE_MODIFY_WORKFLOW_PROPERTIES:                 "ModifyWorkflowProperties",
	enumspb.COMMAND_TYPE_SCHEDULE_NEXUS_OPERATION:                   "ScheduleNexusOperation",
	enumspb.COMMAND_TYPE_REQUEST_CANCEL_NEXUS_OPERATION:             "RequestCancelNexusOperation",
}

// allowedCommands is the written allow-list of E1. Every other type is denied:
// Unspecified, the Nexus commands, and any type a later API version adds.
var allowedCommands = map[enumspb.CommandType]bool{
	enumspb.COMMAND_TYPE_SCHEDULE_ACTIVITY_TASK:                     true,
	enumspb.COMMAND_TYPE_REQUEST_CANCEL_ACTIVITY_TASK:               true,
	enumspb.COMMAND_TYPE_START_TIMER:                                true,
	enumspb.COMMAND_TYPE_CANCEL_TIMER:                               true,
	enumspb.COMMAND_TYPE_RECORD_MARKER:                              true,
	enumspb.COMMAND_TYPE_COMPLETE_WORKFLOW_EXECUTION:                true,
	enumspb.COMMAND_TYPE_FAIL_WORKFLOW_EXECUTION:                    true,
	enumspb.COMMAND_TYPE_CANCEL_WORKFLOW_EXECUTION:                  true,
	enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION:         true,
	enumspb.COMMAND_TYPE_START_CHILD_WORKFLOW_EXECUTION:             true,
	enumspb.COMMAND_TYPE_SIGNAL_EXTERNAL_WORKFLOW_EXECUTION:         true,
	enumspb.COMMAND_TYPE_REQUEST_CANCEL_EXTERNAL_WORKFLOW_EXECUTION: true,
	enumspb.COMMAND_TYPE_UPSERT_WORKFLOW_SEARCH_ATTRIBUTES:          true,
	enumspb.COMMAND_TYPE_MODIFY_WORKFLOW_PROPERTIES:                 true,
	enumspb.COMMAND_TYPE_PROTOCOL_MESSAGE:                           true,
}

// commandDenial is why a workflow task response was denied. Only reason and
// command are metric tags; the ids go to the log line (and so the alert) only.
type commandDenial struct {
	reason  string
	command string // a commandNames value, commandUnknown, commandNone, commandStickyAttributes or commandMessage
	index   int    // position in Commands (in Messages for commandMessage), or -1 for the whole response
	// workflowID is the task token's; target is the command's target id.
	workflowID, target string
	detail             string
}

// inspectCommands returns nil if every command in the response stays inside the
// task's tenant, or the first denial. The whole response is denied either way.
func inspectCommands(request any) *commandDenial {
	req, ok := request.(*workflowservice.RespondWorkflowTaskCompletedRequest)
	if !ok || req == nil {
		return &commandDenial{reason: ReasonMalformedRequest, command: commandNone, index: -1,
			detail: fmt.Sprintf("request type %T", request)}
	}
	workflowID, tenant, d := taskTokenTenant(req.GetTaskToken())
	if d != nil {
		return d
	}
	// D9c: StickyAttributes name the queue the workflow's next task goes to.
	if sa := req.GetStickyAttributes(); sa != nil {
		if reason, detail := checkStickyTaskQueue(sa.GetWorkerTaskQueue()); reason != "" {
			return &commandDenial{reason: reason, command: commandStickyAttributes, index: -1,
				workflowID: workflowID, detail: detail}
		}
	}
	// D9h-failures: a query result's failure names only the tenant's children.
	results := req.GetQueryResults()
	for _, k := range slices.Sorted(maps.Keys(results)) {
		if reason, id := checkFailureChildren(results[k].GetFailure(), tenant); reason != "" {
			return &commandDenial{reason: reason, command: commandNone, index: -1,
				workflowID: workflowID, target: id, detail: "query result " + childFailureDetail}
		}
	}
	if d := checkMessages(req.GetMessages(), tenant); d != nil {
		d.workflowID = workflowID
		return d
	}
	for i, cmd := range req.GetCommands() {
		if reason, target, detail := checkCommand(cmd, tenant, workflowID); reason != "" {
			return &commandDenial{reason: reason, command: commandName(cmd.GetCommandType()), index: i,
				workflowID: workflowID, target: target, detail: detail}
		}
	}
	return nil
}

// taskTokenTenant decodes a token.v1.Task task token and returns its workflow id
// and that id's tenant, or the denial: the token does not decode, or the id has
// no `t:<tenant>:` prefix. It is E1's first bullet, which D9d (ADR-001-A2)
// applies to every nava-worker task-token API.
func taskTokenTenant(taskToken []byte) (workflowID, tenant string, d *commandDenial) {
	token := &tokenspb.Task{}
	if err := token.Unmarshal(taskToken); err != nil {
		return "", "", &commandDenial{reason: ReasonTaskToken, command: commandNone, index: -1, detail: err.Error()}
	}
	workflowID = token.GetWorkflowId()
	tenant, ok := tenantOf(workflowID)
	if !ok {
		return workflowID, "", &commandDenial{reason: ReasonNoTenantPrefix, command: commandNone, index: -1, workflowID: workflowID}
	}
	return workflowID, tenant, nil
}

// childFailureDetail is the log detail of a D9h-failures deny.
const childFailureDetail = "child failure workflow id"

// checkMessages is D9h-failures for update protocol messages, on
// RespondWorkflowTaskCompleted and RespondWorkflowTaskFailed. A message body
// is a google.protobuf.Any. At server v1.29.7 it must be an update Acceptance,
// Rejection or Response (service/history/workflow/update/update.go
// OnProtocolMessage), and a Rejection's or Response's failure is written to
// history, so its child failures must name the tenant's workflows. Any other
// body, or one that does not decode, is denied: the drift golden expands only
// these three (anyBodies in policy_test.go).
func checkMessages(msgs []*protocolpb.Message, tenant string) *commandDenial {
	for i, m := range msgs {
		if reason, target, detail := checkMessage(m, tenant); reason != "" {
			return &commandDenial{reason: reason, command: commandMessage, index: i, target: target, detail: detail}
		}
	}
	return nil
}

func checkMessage(m *protocolpb.Message, tenant string) (reason, target, detail string) {
	body := m.GetBody()
	var failure *failurepb.Failure
	var err error
	switch name := body.MessageName(); name {
	case "temporal.api.update.v1.Acceptance":
		err = body.UnmarshalTo(&updatepb.Acceptance{})
	case "temporal.api.update.v1.Rejection":
		r := &updatepb.Rejection{}
		err = body.UnmarshalTo(r)
		failure = r.GetFailure()
	case "temporal.api.update.v1.Response":
		r := &updatepb.Response{}
		err = body.UnmarshalTo(r)
		failure = r.GetOutcome().GetFailure()
	default:
		return ReasonProtocolMessage, "", "message body type " + strconv.Quote(truncate(string(name), maxLoggedName))
	}
	if err != nil {
		return ReasonProtocolMessage, "", "message body: " + err.Error()
	}
	if reason, id := checkFailureChildren(failure, tenant); reason != "" {
		return reason, id, "update " + childFailureDetail
	}
	return "", "", ""
}

// checkCommand returns "" if the command is allowed for a task of tenant, or
// the deny reason with the command's target workflow id, if it has one.
// Activities, children and continue-as-new must carry the task's tenant in the
// nava-tenant header; a NavaTenantId they set must be the task's tenant too.
// workflowID is the task's workflow, whose queue a child or continue-as-new
// with no queue inherits.
func checkCommand(cmd *commandpb.Command, tenant, workflowID string) (reason, target, detail string) {
	if !allowedCommands[cmd.GetCommandType()] {
		return ReasonCommandNotAllowed, "", ""
	}
	switch cmd.GetCommandType() {
	case enumspb.COMMAND_TYPE_SCHEDULE_ACTIVITY_TASK:
		a := cmd.GetScheduleActivityTaskCommandAttributes()
		if detail := checkTenantHeader(a.GetHeader(), tenant); detail != "" {
			return ReasonActivityHeader, "", detail
		}
		if reason, detail := checkCommandTaskQueue(a.GetTaskQueue()); reason != "" {
			return reason, "", detail
		}
	case enumspb.COMMAND_TYPE_START_CHILD_WORKFLOW_EXECUTION:
		a := cmd.GetStartChildWorkflowExecutionCommandAttributes()
		if reason, target, detail := checkTarget(a.GetNamespace(), a.GetWorkflowId(), tenant); reason != "" {
			return reason, target, detail
		}
		if detail := checkTenantHeader(a.GetHeader(), tenant); detail != "" {
			return ReasonChildHeader, a.GetWorkflowId(), detail
		}
		if !tenantSearchAttrOK(a.GetSearchAttributes(), tenant) {
			return ReasonTenantSearchAttr, a.GetWorkflowId(), ""
		}
		if reason, detail := checkCommandWorkload(a.GetWorkflowType(), a.GetTaskQueue(), workflowID); reason != "" {
			return reason, a.GetWorkflowId(), detail
		}
		if reason, detail := checkChildOnlyParent(a.GetWorkflowType().GetName(), workflowID, a.GetWorkflowId(), tenant, false); reason != "" {
			return reason, a.GetWorkflowId(), detail
		}
		if reason, detail := checkReservedID(a.GetWorkflowId(), a.GetWorkflowType().GetName()); reason != "" {
			return reason, a.GetWorkflowId(), detail
		}
		if reason, detail := checkChildSchedule(a.GetCronSchedule(), a.GetRetryPolicy()); reason != "" {
			return reason, a.GetWorkflowId(), detail
		}
	case enumspb.COMMAND_TYPE_SIGNAL_EXTERNAL_WORKFLOW_EXECUTION:
		a := cmd.GetSignalExternalWorkflowExecutionCommandAttributes()
		return checkTarget(a.GetNamespace(), a.GetExecution().GetWorkflowId(), tenant)
	case enumspb.COMMAND_TYPE_REQUEST_CANCEL_EXTERNAL_WORKFLOW_EXECUTION:
		a := cmd.GetRequestCancelExternalWorkflowExecutionCommandAttributes()
		return checkTarget(a.GetNamespace(), a.GetWorkflowId(), tenant)
	case enumspb.COMMAND_TYPE_CONTINUE_AS_NEW_WORKFLOW_EXECUTION:
		a := cmd.GetContinueAsNewWorkflowExecutionCommandAttributes()
		if a.GetCronSchedule() != "" {
			return ReasonCronSchedule, "", ""
		}
		if reason, id := checkFailureChildren(a.GetFailure(), tenant); reason != "" {
			return reason, id, childFailureDetail
		}
		if detail := checkTenantHeader(a.GetHeader(), tenant); detail != "" {
			return ReasonTenantHeader, "", detail
		}
		if !tenantSearchAttrOK(a.GetSearchAttributes(), tenant) {
			return ReasonTenantSearchAttr, "", ""
		}
		if reason, detail := checkCommandWorkload(a.GetWorkflowType(), a.GetTaskQueue(), workflowID); reason != "" {
			return reason, "", detail
		}
		if reason, detail := checkChildOnlyParent(a.GetWorkflowType().GetName(), workflowID, workflowID, tenant, true); reason != "" {
			return reason, "", detail
		}
		if reason, detail := checkReservedID(workflowID, a.GetWorkflowType().GetName()); reason != "" {
			return reason, "", detail
		}
	case enumspb.COMMAND_TYPE_FAIL_WORKFLOW_EXECUTION:
		if reason, id := checkFailureChildren(cmd.GetFailWorkflowExecutionCommandAttributes().GetFailure(), tenant); reason != "" {
			return reason, id, childFailureDetail
		}
	case enumspb.COMMAND_TYPE_RECORD_MARKER:
		if reason, id := checkFailureChildren(cmd.GetRecordMarkerCommandAttributes().GetFailure(), tenant); reason != "" {
			return reason, id, childFailureDetail
		}
	case enumspb.COMMAND_TYPE_UPSERT_WORKFLOW_SEARCH_ATTRIBUTES:
		a := cmd.GetUpsertWorkflowSearchAttributesCommandAttributes()
		if !tenantSearchAttrOK(a.GetSearchAttributes(), tenant) {
			return ReasonTenantSearchAttr, "", ""
		}
	}
	return "", "", ""
}

// checkChildSchedule is the TICK-573 start rule applied to a child
// (TICK-576): a child start may not make the server create runs on its own.
// A CronSchedule (any non-empty string, blank included) starts a child run on
// every tick, and a workflow RetryPolicy (any, an empty one included, which
// the server fills with its retrying defaults) starts one after every failure.
// The child stays in the task's tenant, so this is defence in depth behind the
// worker's in-process guard (internal/workerguard), which denies a child cron.
func checkChildSchedule(cron string, retry *commonpb.RetryPolicy) (reason, detail string) {
	switch reason, detail := checkStartSchedule(cron, retry); reason {
	case ReasonStartCron:
		return ReasonChildCron, detail
	case ReasonStartRetryPolicy:
		return ReasonChildRetryPolicy, detail
	default:
		return reason, detail
	}
}

// checkCommandWorkload is D9c for a child or continue-as-new: the workflow type
// is a platform type that is not start-only (an empty one is denied, not
// inherited), the task queue is empty (inherited) or a platform queue, and
// the queue it runs on, named or inherited from the task's workflow
// (inheritedQueue), is the type's own (workflowTypeQueue).
func checkCommandWorkload(wt *commonpb.WorkflowType, tq *taskqueuepb.TaskQueue, workflowID string) (reason, detail string) {
	if reason, detail := checkWorkflowType(wt.GetName()); reason != "" {
		return reason, detail
	}
	if name := wt.GetName(); inSet(startOnlyWorkflowTypes(), name) {
		return ReasonWorkflowType, "workflow type " + strconv.Quote(name) + " is start-only"
	}
	if reason, detail := checkCommandTaskQueue(tq); reason != "" {
		return reason, detail
	}
	queue := tq.GetName()
	if queue == "" {
		queue = inheritedQueue(workflowID)
	}
	return checkTypeQueue(wt.GetName(), queue)
}

// inheritedQueue is the queue a command with no queue runs on: its task's
// workflow's. A task token names no queue, so it is read from the workflow
// id. Only a schema.backfill id (t:<tenant>:schema.backfill:...) runs on
// schema-backfill: a relay start of the type must name the queue, and only
// with that id (checkStartRequest). A nava.agent id is a nava.agent run
// (checkReservedID), which runs on its pin's queue. Every other workflow runs
// on nava-tq.
func inheritedQueue(workflowID string) string {
	if isSchemaBackfillID(workflowID) {
		return workflowTypeQueue(schemaBackfillWorkflowType)
	}
	if tenant, ok := tenantOf(workflowID); ok && idKind(workflowID, tenant) == agentWorkflowType {
		return workflowTypeQueue(agentWorkflowType)
	}
	return workflowTypeQueue("")
}

// isSchemaBackfillID reports whether workflowID is t:<tenant>:schema.backfill:<rest>.
func isSchemaBackfillID(workflowID string) bool {
	tenant, ok := tenantOf(workflowID)
	if !ok {
		return false
	}
	rest := strings.TrimPrefix(workflowID, "t:"+tenant+":")
	after, ok := strings.CutPrefix(rest, schemaBackfillWorkflowType+":")
	return ok && after != ""
}

// checkChildOnlyParent is D9c's parent rule for a child-only type (TICK-750,
// TICK-753): only the task's tenant's field-index coordinator,
// t:<tenant>:field_index.coordinator, may start one as a child, and only a run
// of the same type, t:<tenant>:<type>:..., may continue as one. An interpreter
// run of the same tenant cannot run a backfill or a removal around the
// coordinator's one-at-a-time queue (D10.5, PLAN-007 D-7-12). nava.agent is
// started by an interpreter run instead (TICK-1339): the parent's id is
// t:<tenant>:nava.interpreter:..., which checkReservedID keeps for that type
// (TICK-1977). Any other type passes.
func checkChildOnlyParent(name, workflowID, target, tenant string, continueAsNew bool) (reason, detail string) {
	if !inSet(childOnlyWorkflowTypes(), name) {
		return "", ""
	}
	if continueAsNew {
		if strings.HasPrefix(workflowID, "t:"+tenant+":"+name+":") {
			return "", ""
		}
		return ReasonWorkflowType, "workflow type " + strconv.Quote(name) + " is child-only: only a run of it may continue as it"
	}
	if name == agentWorkflowType {
		if strings.HasPrefix(workflowID, "t:"+tenant+":"+interpreterWorkflowType+":") {
			return checkAgentID(target, tenant)
		}
		return ReasonWorkflowType, "workflow type " + strconv.Quote(name) + " is child-only: only an interpreter run may start it"
	}
	if workflowID == "t:"+tenant+":"+fieldIndexCoordinatorWorkflowType {
		return "", ""
	}
	return ReasonWorkflowType, "workflow type " + strconv.Quote(name) + " is child-only: only the tenant's coordinator may start it"
}

// checkAgentID: a nava.agent child has a t:<tenant>:nava.agent:<rest> id, so
// inheritedQueue and the parent rule can read the type from the id.
func checkAgentID(target, tenant string) (reason, detail string) {
	if after, ok := strings.CutPrefix(target, "t:"+tenant+":"+agentWorkflowType+":"); ok && after != "" {
		return "", ""
	}
	return ReasonWorkflowType, "workflow type " + strconv.Quote(agentWorkflowType) + " does not match the workflow id's nava.agent form"
}

// idKind is <kind> of a t:<tenant>:<kind>[:<rest>] id.
func idKind(workflowID, tenant string) string {
	kind, _, _ := strings.Cut(strings.TrimPrefix(workflowID, "t:"+tenant+":"), ":")
	return kind
}

// checkReservedID binds the field-index ids to their types on every run
// (TICK-750 security review): wherever a run is created (a start, a
// signal-with-start, a child) and on continue-as-new, which keeps the id and
// may name a new type. t:<tenant>:field_index.coordinator is a
// field_index.coordinator run only, and an id under t:<tenant>:<type>: is a
// run of that type only, for nava.interpreter (TICK-1977) and every child-only
// type, so checkChildOnlyParent can trust the parent's id.
// An id with no tenant prefix passes here; the callers deny it on their own.
func checkReservedID(workflowID, name string) (reason, detail string) {
	tenant, ok := tenantOf(workflowID)
	if !ok {
		return "", ""
	}
	rest := strings.TrimPrefix(workflowID, "t:"+tenant+":")
	if rest == fieldIndexCoordinatorWorkflowType && name != fieldIndexCoordinatorWorkflowType {
		return ReasonWorkflowType, "workflow id " + strconv.Quote(truncate(workflowID, maxLoggedName)) +
			" is reserved for workflow type " + strconv.Quote(fieldIndexCoordinatorWorkflowType)
	}
	reserved := childOnlyWorkflowTypes()
	reserved[interpreterWorkflowType] = struct{}{}
	for wt := range reserved {
		if strings.HasPrefix(rest, wt+":") && name != wt {
			return ReasonWorkflowType, "workflow id " + strconv.Quote(truncate(workflowID, maxLoggedName)) +
				" is reserved for workflow type " + strconv.Quote(wt)
		}
	}
	return "", ""
}

// checkCommandTaskQueue is D9c for a command's task queue: Kind NORMAL or
// UNSPECIFIED, so the server never reads NormalName (tqid.PartitionFromProto
// rejects one on a non-sticky queue), and a name that is empty (the command
// inherits the workflow's queue) or a platform queue.
func checkCommandTaskQueue(tq *taskqueuepb.TaskQueue) (reason, detail string) {
	switch tq.GetKind() {
	case enumspb.TASK_QUEUE_KIND_NORMAL, enumspb.TASK_QUEUE_KIND_UNSPECIFIED:
	default:
		return ReasonTaskQueueKind, "task queue kind " + tq.GetKind().String()
	}
	if name := tq.GetName(); name != "" && !inSet(platformTaskQueues(), name) {
		return ReasonTaskQueue, "task queue " + strconv.Quote(truncate(name, maxLoggedName))
	}
	return "", ""
}

// checkTarget allows a target in namespace `nava` (or "", which Temporal
// resolves to the task's own namespace, already gated to `nava`) whose
// workflow id carries the task's tenant prefix.
func checkTarget(namespace, workflowID, tenant string) (reason, target, detail string) {
	if namespace != "" && namespace != Namespace {
		return ReasonCommandNamespace, workflowID, "target namespace " + truncate(namespace, maxLoggedNamespace)
	}
	if got, ok := tenantOf(workflowID); !ok || got != tenant {
		return ReasonCrossTenant, workflowID, ""
	}
	return "", "", ""
}

// checkTenantHeader returns "" if the header's nava-tenant is the tenant, or
// why not, for the log line's detail.
func checkTenantHeader(h *commonpb.Header, tenant string) string {
	got, ok := payloadString(h.GetFields()[TenantHeader])
	if !ok {
		return "header missing or not a json/plain string"
	}
	if got != tenant {
		return "header tenant differs from the task's"
	}
	return ""
}

// tenantSearchAttrOK reports whether NavaTenantId is unset or is the tenant.
func tenantSearchAttrOK(sa *commonpb.SearchAttributes, tenant string) bool {
	p, set := sa.GetIndexedFields()[TenantSearchAttribute]
	if !set {
		return true
	}
	got, ok := payloadString(p)
	return ok && got == tenant
}

// tenantOf returns the tenant of a `t:<tenant>:<rest>` workflow id.
func tenantOf(workflowID string) (string, bool) {
	rest, ok := strings.CutPrefix(workflowID, "t:")
	if !ok {
		return "", false
	}
	tenant, _, ok := strings.Cut(rest, ":")
	if !ok || tenant == "" {
		return "", false
	}
	return tenant, true
}

// payloadString decodes a default-converter string payload (json/plain).
// Anything else, including a JSON list, does not decode.
func payloadString(p *commonpb.Payload) (string, bool) {
	if p == nil || string(p.GetMetadata()["encoding"]) != "json/plain" {
		return "", false
	}
	var s string
	if err := json.Unmarshal(p.GetData(), &s); err != nil {
		return "", false
	}
	return s, true
}

func commandName(t enumspb.CommandType) string {
	if name, ok := commandNames[t]; ok {
		return name
	}
	return commandUnknown
}
