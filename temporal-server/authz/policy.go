package authz

// The API allow-list of ADR-001 Annex A.2, plus the `nava-operator` row pinned in
// TICK-83 grooming, written method by method from the service descriptors of
// go.temporal.io/api v1.53.0 (WorkflowService, OperatorService) and
// go.temporal.io/server v1.29.7 (AdminService). Wildcards in the ADR are expanded
// here so that a Temporal upgrade that adds a method denies it until someone
// classifies it: policy_test.go fails while any descriptor method is missing from
// both allowList and deniedByDefault, or listed in both.

import (
	"regexp"
	"sort"
)

const (
	wf  = "/temporal.api.workflowservice.v1.WorkflowService/"
	op  = "/temporal.api.operatorservice.v1.OperatorService/"
	adm = "/temporal.server.api.adminservice.v1.AdminService/"
)

// healthCheck is not a Temporal API. It is allowed for every caller so that
// probes work; it reveals only whether the frontend is serving.
const healthCheck = "/grpc.health.v1.Health/Check"

// allowList is every API each identity may call. System is absent: it may call
// everything, in any namespace.
var allowList = map[Identity][]string{
	Relay: {
		wf + "GetSystemInfo",
		wf + "StartWorkflowExecution",
		wf + "SignalWorkflowExecution",
		wf + "SignalWithStartWorkflowExecution",
	},
	Core: {
		wf + "GetSystemInfo",
		wf + "RequestCancelWorkflowExecution",
		wf + "UpdateWorkflowExecution",
		wf + "QueryWorkflow",
		wf + "DescribeWorkflowExecution",
		wf + "GetWorkflowExecutionHistory",
	},
	Worker: {
		wf + "GetSystemInfo",
		wf + "DescribeNamespace",
		wf + "ShutdownWorker",
		wf + "PollWorkflowTaskQueue",
		wf + "PollActivityTaskQueue",
		// RespondWorkflowTask*
		wf + "RespondWorkflowTaskCompleted",
		wf + "RespondWorkflowTaskFailed",
		// RespondActivityTask*, task-token forms only. The *ById forms act on any
		// workflow id without a task token, and M1 has no async completion (T27c).
		wf + "RespondActivityTaskCompleted",
		wf + "RespondActivityTaskFailed",
		wf + "RespondActivityTaskCanceled",
		wf + "RecordActivityTaskHeartbeat",
		wf + "RespondQueryTaskCompleted",
		wf + "GetWorkflowExecutionHistory",
		wf + "DescribeWorkflowExecution", // the hourly check for dead runs (ADR-024 D7)
		wf + "RecordWorkerHeartbeat",
	},
	// The nava-offboard command (ADR-022 D10). Both requests are inspected
	// further (workloadChecks). It has no GetSystemInfo, which the SDK's
	// high-level client calls first, so its adapter uses the raw service client.
	Offboard: {
		wf + "ListWorkflowExecutions",
		wf + "TerminateWorkflowExecution",
	},
	// Reads (Describe*, List*, Count*, Get*) of the three services, and two
	// operational calls named one by one. The Nexus endpoint reads are denied:
	// the grooming row denies "the Nexus endpoint calls" and M1 has no Nexus.
	// The admin Get*ReplicationMessages calls are denied too: the caller's ack
	// position moves replication ack levels, so they are writes (TICK-53 review).
	// The operator-network restriction is T28's; the Authorizer cannot see it.
	Operator: {
		wf + "DescribeNamespace",
		wf + "ListNamespaces",
		wf + "GetWorkflowExecutionHistory",
		wf + "GetWorkflowExecutionHistoryReverse",
		wf + "ListOpenWorkflowExecutions",
		wf + "ListClosedWorkflowExecutions",
		wf + "ListWorkflowExecutions",
		wf + "ListArchivedWorkflowExecutions",
		wf + "CountWorkflowExecutions",
		wf + "GetSearchAttributes",
		wf + "DescribeWorkflowExecution",
		wf + "DescribeTaskQueue",
		wf + "GetClusterInfo",
		wf + "GetSystemInfo",
		wf + "ListTaskQueuePartitions",
		wf + "DescribeSchedule",
		wf + "ListScheduleMatchingTimes",
		wf + "ListSchedules",
		wf + "GetWorkerBuildIdCompatibility",
		wf + "GetWorkerVersioningRules",
		wf + "GetWorkerTaskReachability",
		wf + "DescribeDeployment",
		wf + "DescribeWorkerDeploymentVersion",
		wf + "ListDeployments",
		wf + "GetDeploymentReachability",
		wf + "GetCurrentDeployment",
		wf + "DescribeWorkerDeployment",
		wf + "ListWorkerDeployments",
		wf + "DescribeBatchOperation",
		wf + "ListBatchOperations",
		wf + "DescribeWorkflowRule",
		wf + "ListWorkflowRules",
		wf + "ListWorkers",
		wf + "TerminateWorkflowExecution",

		op + "ListSearchAttributes",
		op + "ListClusters",
		op + "AddSearchAttributes", // T28 registers NavaTenantId

		adm + "DescribeMutableState",
		adm + "DescribeHistoryHost",
		adm + "GetShard",
		adm + "ListHistoryTasks",
		adm + "GetSearchAttributes",
		adm + "DescribeCluster",
		adm + "ListClusters",
		adm + "ListClusterMembers",
		adm + "GetDLQMessages",
		adm + "GetTaskQueueTasks",
		adm + "GetNamespace",
		adm + "GetDLQTasks",
		adm + "DescribeDLQJob",
		adm + "ListQueues",
		adm + "DescribeTaskQueuePartition",
	},
}

// deniedByDefault is every descriptor method that no identity except System may
// call. It changes nothing at runtime (unlisted means denied); it exists so that
// the completeness test proves each method was classified on purpose.
var deniedByDefault = []string{
	wf + "RegisterNamespace",
	wf + "UpdateNamespace",
	wf + "DeprecateNamespace",
	wf + "ExecuteMultiOperation",
	wf + "RecordActivityTaskHeartbeatById",
	wf + "RespondActivityTaskCompletedById",
	wf + "RespondActivityTaskFailedById",
	wf + "RespondActivityTaskCanceledById",
	wf + "ResetWorkflowExecution",
	wf + "DeleteWorkflowExecution",
	wf + "ScanWorkflowExecutions",
	wf + "ResetStickyTaskQueue",
	wf + "CreateSchedule",
	wf + "UpdateSchedule",
	wf + "PatchSchedule",
	wf + "DeleteSchedule",
	wf + "UpdateWorkerBuildIdCompatibility",
	wf + "UpdateWorkerVersioningRules",
	wf + "SetCurrentDeployment",
	wf + "SetWorkerDeploymentCurrentVersion",
	wf + "DeleteWorkerDeployment",
	wf + "DeleteWorkerDeploymentVersion",
	wf + "SetWorkerDeploymentRampingVersion",
	wf + "UpdateWorkerDeploymentVersionMetadata",
	wf + "PollWorkflowExecutionUpdate",
	wf + "StartBatchOperation",
	wf + "StopBatchOperation",
	wf + "PollNexusTaskQueue",
	wf + "RespondNexusTaskCompleted",
	wf + "RespondNexusTaskFailed",
	wf + "UpdateActivityOptions",
	wf + "UpdateWorkflowExecutionOptions",
	wf + "PauseActivity",
	wf + "UnpauseActivity",
	wf + "ResetActivity",
	wf + "CreateWorkflowRule",
	wf + "DeleteWorkflowRule",
	wf + "TriggerWorkflowRule",
	// New at api v1.53.0 (ADR-001 A1, TICK-121): denied for every platform
	// identity, DescribeWorker included, until someone classifies them.
	wf + "DescribeWorker",
	wf + "FetchWorkerConfig",
	wf + "UpdateWorkerConfig",
	wf + "SetWorkerDeploymentManager",
	wf + "UpdateTaskQueueConfig",

	op + "RemoveSearchAttributes",
	op + "DeleteNamespace",
	op + "AddOrUpdateRemoteCluster",
	op + "RemoveRemoteCluster",
	op + "GetNexusEndpoint",
	op + "CreateNexusEndpoint",
	op + "UpdateNexusEndpoint",
	op + "DeleteNexusEndpoint",
	op + "ListNexusEndpoints",

	adm + "RebuildMutableState",
	adm + "ImportWorkflowExecution",
	adm + "CloseShard",
	adm + "RemoveTask",
	adm + "ReapplyEvents",
	adm + "GetReplicationMessages",
	adm + "GetNamespaceReplicationMessages",
	adm + "GetDLQReplicationMessages",
	adm + "AddSearchAttributes",
	adm + "RemoveSearchAttributes",
	adm + "AddOrUpdateRemoteCluster",
	adm + "RemoveRemoteCluster",
	adm + "PurgeDLQMessages",
	adm + "MergeDLQMessages",
	adm + "RefreshWorkflowTasks",
	adm + "ResendReplicationTasks",
	adm + "DeleteWorkflowExecution",
	adm + "PurgeDLQTasks",
	adm + "MergeDLQTasks",
	adm + "CancelDLQJob",
	adm + "AddTasks",
	adm + "DeepHealthCheck",
	adm + "SyncWorkflowState",
	adm + "GenerateLastHistoryReplicationTasks",
	adm + "ForceUnloadTaskQueuePartition",
	adm + "StreamWorkflowReplicationMessages",
	// Raw history skips the namespace gate ; GetWorkflowExecutionHistory covers the
	// operator need (TICK-59, Security Reviewer finding).
	adm + "GetWorkflowExecutionRawHistory",
	adm + "GetWorkflowExecutionRawHistoryV2",
}

// D9 workload allow-list (ADR-001 amendments A1 and A2, Annex A.2 sub-table). A
// request from nava-relay, nava-core or nava-worker that names a workflow type,
// a task queue or a workflow id is allowed only if every such field is
// allow-listed; there is no deny-list, so Temporal's own `temporal-sys-*`
// workloads are out by omission. System is exempt, as it is for the API
// allow-list, and nava-operator stays outside D9. Adding an entry is a policy
// PR with Security review; TestAllowListGolden prints both sets.
//
// nava.interpreter is the one generic workflow type that runs every workflow
// definition (PLAN-003 D-3-11, TICK-348), on the existing nava-tq: a new
// definition is data, not a new type, so it never needs a policy PR. It is the
// only entry: the M1 smoke types are gone (TICK-374), and the stack tests
// register their own bodies under this type, so they run the shipped policy.
//
// audit.seal is the R16 audit sealer (ADR-004 R18, TICK-438), on nava-tq with
// the same start rules: nava-relay starts it under a `t:<tenant>:` id. It is
// also in startOnlyWorkflowTypes (TICK-449 grooming): no worker command may
// name it, so a StartChildWorkflowExecution or ContinueAsNewWorkflowExecution
// of audit.seal is denied (D9c, commands.go). The sealer reschedules through
// the outbox, so every sealer run is a relay start the head fences.
//
// field_index.coordinator and field_index.backfill.run are the ADR-006 D10
// field-index backfill (PLAN-007 D-7-12, TICK-745), on nava-tq. The
// coordinator is the one per-tenant queue, `t:<tenant>:field_index.coordinator`:
// nava-relay signal-with-starts it from a field_index.backfill outbox row, and
// it continues as new after N items, so it is not start-only.
// field_index.backfill.run is the backfill itself and is in
// childOnlyWorkflowTypes: the coordinator starts it as a child, one at a time
// per tenant, and no relay start or signal-with-start may name it, so nothing
// runs a backfill around the coordinator's one-per-tenant rule (D10.5).
// field_index.remove.run is FieldIndexRemove (ADR-006 D11, TICK-750), the
// removal of an unflagged field's index: the coordinator starts it the same
// way, and it is child-only for the same reason, so a removal never runs
// beside a backfill of its tenant (PLAN-007 D-7-12).
// field_index.promote.run and field_index.demote.run are FieldIndexPromote
// and FieldIndexDemote (ADR-006-A3 A3-5, TICK-1220), a field's move between
// its side table and its slot: the coordinator starts them the same way, from
// a field_index.promote or field_index.demote outbox row, and they are
// child-only for the same reason, so a transition never runs beside another
// field-index child of its tenant.
//
// schema.backfill is the ADR-009 schema backfill (D2, PLAN-010 P10-03,
// TICK-920). nava-relay starts it from a schema.backfill outbox row under a
// `t:<tenant>:schema.backfill:<entity_definition_id>:<target_version>` id,
// on its own queue, schema-backfill, so the worker that polls that queue caps
// how many tenants' pages run at once (D7, D-10-4). It is in
// startOnlyWorkflowTypes: it never continues as new (R9) and no worker
// command may start it as a child, so every job is a relay start of a row the
// publish or the rollout migration wrote under RLS.
//
// date.sweep is the ADR-019 D11 date sweep (annex 2, PLAN-019 P19-01,
// TICK-1574), on nava-tq with the start rules of audit.seal: nava-relay starts
// it under a `t:<tenant>:` id, one chain per tenant. It is in
// startOnlyWorkflowTypes: each run books the next one through the outbox
// while it holds the tenant's date_sweep_head lock, so no worker command may
// start it as a child or continue as it, and no run can start another
// outside the lock.
//
// run.check is the hourly check for runs that ended without telling us
// (ADR-024 D7, TICK-1946), on nava-tq with the start rules of date.sweep:
// nava-relay starts it under a `t:<tenant>:run.check:<outbox id>` id. It is in
// startOnlyWorkflowTypes: no worker command may start it as a child or
// continue as it, so every check is a relay start of an outbox row.
//
// nava.agent is the agent loop (ADR-012 D1a, RFC-030 D3-ADK, TICK-1339): a
// child of an interpreter run, never a relay start, so it is in
// childOnlyWorkflowTypes with its own parent rule (checkChildOnlyParent). It
// runs on a queue per live ADK pin, agentTaskQueue: a pin bump is a workflow
// definition change, so an old run stays on its own pin's workers (D3-ADK
// (5)). Adding or removing a pin is a policy PR.
//
// The sets are built by functions, not held in package variables
// (gochecknoglobals, TICK-610): each call returns a fresh set, so no caller can
// widen the allow-list for another.
func platformTaskQueues() map[string]struct{} {
	return set("nava-tq", "schema-backfill", agentTaskQueue)
}

// workflowTypeQueue is the one queue each platform type runs on: schema.backfill
// on schema-backfill, nava.agent on its pin's queue, every other type on
// nava-tq. A start, child or
// continue-as-new that names another queue is denied (task_queue_not_allowed),
// so schema-backfill is no side door for another type, and schema.backfill
// never runs outside the worker that caps it (TICK-920, TICK-753 S29).
func workflowTypeQueue(workflowType string) string {
	switch workflowType {
	case schemaBackfillWorkflowType:
		return "schema-backfill"
	case agentWorkflowType:
		return agentTaskQueue
	}
	return "nava-tq"
}

// The types bound to their own queue.
const (
	schemaBackfillWorkflowType = "schema.backfill"
	agentWorkflowType          = "nava.agent"
)

// interpreterWorkflowType is the one parent type of nava.agent.
const interpreterWorkflowType = "nava.interpreter"

// agentTaskQueue is nava-agent-<pin> for the one live pin:
// go.temporal.io/googleadk v1.0.0 with google.golang.org/adk/v2 v2.8.0.
const agentTaskQueue = "nava-agent-gadk1.0.0-adk2.8.0"

func platformWorkflowTypes() map[string]struct{} {
	return set("nava.interpreter", "audit.seal", "field_index.coordinator", "field_index.backfill.run", "field_index.remove.run",
		"field_index.promote.run", "field_index.demote.run", "schema.backfill", "date.sweep", "run.check", agentWorkflowType)
}

// startOnlyWorkflowTypes is a subset of platformWorkflowTypes that only a
// relay start may name; a child or continue-as-new of one is denied.
func startOnlyWorkflowTypes() map[string]struct{} {
	return set("audit.seal", "schema.backfill", "date.sweep", "run.check")
}

// childOnlyWorkflowTypes is a subset of platformWorkflowTypes that only a
// worker command (a child or continue-as-new) may name; a relay start or
// signal-with-start of one is denied. It is disjoint from
// startOnlyWorkflowTypes. A field-index type's parent is the tenant's
// field_index.coordinator and nothing else, nava.agent's is an interpreter
// run, and only a run of the type may continue as it (checkChildOnlyParent,
// TICK-750, TICK-1339).
// fieldIndexCoordinatorWorkflowType is the one parent a child-only type may
// have (checkChildOnlyParent).
const fieldIndexCoordinatorWorkflowType = "field_index.coordinator"

func childOnlyWorkflowTypes() map[string]struct{} {
	return set("field_index.backfill.run", "field_index.remove.run", "field_index.promote.run", "field_index.demote.run", agentWorkflowType)
}

// stickyQueueName is the SDK's own sticky queue name, `<host>:<uuid>`
// (sdk-go v1.49.0 getWorkerTaskQueue). At server v1.29.7 a sticky partition and
// the normal root partition of the same name share a key (common/tqid), so a
// STICKY name must never be a queue another worker serves.
var stickyQueueName = regexp.MustCompile(`^[^/]+:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// offboardWorkflowID and offboardListQuery are all nava-offboard may name
// (ADR-022 D10): a workflow id under a tenant prefix, and the running workflows
// under one tenant prefix. The tenant is a lower-case canonical UUID, as the
// platform writes it in every workflow id. internal/offboard/temporalruns sends
// exactly this query: a change here needs the same change there.
var (
	offboardWorkflowID = regexp.MustCompile(`^t:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}:`)
	offboardListQuery  = regexp.MustCompile(`^WorkflowId STARTS_WITH 't:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}:' AND ExecutionStatus = 'Running'$`)
)

func set(items ...string) map[string]struct{} {
	s := make(map[string]struct{}, len(items))
	for _, it := range items {
		s[it] = struct{}{}
	}
	return s
}

func inSet(s map[string]struct{}, item string) bool {
	_, ok := s[item]
	return ok
}

// sortedKeys returns the set's entries in order, for the golden table.
func sortedKeys(s map[string]struct{}) []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
