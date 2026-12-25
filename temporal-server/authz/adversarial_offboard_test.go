package authz

// Adversarial tests for ADR-022 D10 (PLAN-022 CI-12, identity part): the
// nava-offboard certificate may list one tenant's running workflows and
// terminate workflows under a tenant prefix, and nothing else. They run through
// Temporal's own interceptor, except where the deny reason is asserted.
//
// The certificate names no tenant, so the server cannot tell tenant A's
// offboarding from tenant B's (ADR-022 R5, AR-TICK-38-04). The refusal of
// another tenant's id is the adapter's: internal/offboard/temporalruns.

import (
	"strings"
	"testing"

	commonpb "go.temporal.io/api/common/v1"
	querypb "go.temporal.io/api/query/v1"
	"go.temporal.io/api/workflowservice/v1"
)

const (
	offboardTenant = "0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90"
	offboardID     = "t:" + offboardTenant + ":nava.interpreter:1"
	offboardQuery  = "WorkflowId STARTS_WITH 't:" + offboardTenant + ":' AND ExecutionStatus = 'Running'"

	terminateAPI = wf + "TerminateWorkflowExecution"
	listAPI      = wf + "ListWorkflowExecutions"
)

func terminateRequest(id string) *workflowservice.TerminateWorkflowExecutionRequest {
	return &workflowservice.TerminateWorkflowExecutionRequest{Namespace: Namespace,
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: id}, Reason: "offboarding"}
}

func listRequest(query string) *workflowservice.ListWorkflowExecutionsRequest {
	return &workflowservice.ListWorkflowExecutionsRequest{Namespace: Namespace, Query: query}
}

func TestOffboardListsAndTerminatesOneTenant(t *testing.T) {
	ctx := peerCtx("nava-offboard", true)
	called, err := callUnary(t, ctx, listAPI, listRequest(offboardQuery))
	requireAllowed(t, called, err)
	for _, id := range []string{offboardID, "t:" + offboardTenant + ":field_index.coordinator"} {
		called, err = callUnary(t, ctx, terminateAPI, terminateRequest(id))
		requireAllowed(t, called, err)
	}
	next := listRequest(offboardQuery)
	next.PageSize, next.NextPageToken = 1000, []byte("next")
	requireWorkloadAllow(t, Offboard, listAPI, next)
}

// The attacks a stolen nava-offboard certificate would try first, each with a
// tenant's well-formed workflow id: the API alone is refused.
func TestAdversarialOffboardOtherCallsDenied(t *testing.T) {
	ctx := peerCtx("nava-offboard", true)
	exec := &commonpb.WorkflowExecution{WorkflowId: offboardID}
	for name, req := range map[string]any{
		"StartWorkflowExecution": &workflowservice.StartWorkflowExecutionRequest{Namespace: Namespace, WorkflowId: offboardID,
			WorkflowType: &commonpb.WorkflowType{Name: platformType()}, TaskQueue: interpreterQueue()},
		"SignalWithStartWorkflowExecution": &workflowservice.SignalWithStartWorkflowExecutionRequest{Namespace: Namespace, WorkflowId: offboardID,
			WorkflowType: &commonpb.WorkflowType{Name: platformType()}, TaskQueue: interpreterQueue()},
		"SignalWorkflowExecution":        &workflowservice.SignalWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"QueryWorkflow":                  &workflowservice.QueryWorkflowRequest{Namespace: Namespace, Execution: exec, Query: &querypb.WorkflowQuery{QueryType: "state"}},
		"ResetWorkflowExecution":         &workflowservice.ResetWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"DeleteWorkflowExecution":        &workflowservice.DeleteWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"RequestCancelWorkflowExecution": &workflowservice.RequestCancelWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"UpdateWorkflowExecution":        &workflowservice.UpdateWorkflowExecutionRequest{Namespace: Namespace, WorkflowExecution: exec},
		"DescribeWorkflowExecution":      &workflowservice.DescribeWorkflowExecutionRequest{Namespace: Namespace, Execution: exec},
		"GetWorkflowExecutionHistory":    &workflowservice.GetWorkflowExecutionHistoryRequest{Namespace: Namespace, Execution: exec},
		"CountWorkflowExecutions":        &workflowservice.CountWorkflowExecutionsRequest{Namespace: Namespace, Query: offboardQuery},
		// The Scan message is deprecated; List has the same fields.
		"ScanWorkflowExecutions": &workflowservice.ListWorkflowExecutionsRequest{Namespace: Namespace, Query: offboardQuery},
		"StartBatchOperation":    &workflowservice.StartBatchOperationRequest{Namespace: Namespace, VisibilityQuery: offboardQuery},
		"GetSystemInfo":          &workflowservice.GetSystemInfoRequest{},
	} {
		t.Run(name, func(t *testing.T) {
			called, err := callUnary(t, ctx, wf+name, req)
			requireDenied(t, called, err)
		})
	}
}

func TestAdversarialOffboardTerminateNeedsTenantPrefix(t *testing.T) {
	upper := strings.ToUpper(offboardTenant)
	for name, id := range map[string]string{
		"empty id":                   "",
		"no prefix":                  "nava.interpreter:1",
		"bare tenant":                offboardTenant + ":x",
		"no rest separator":          "t:" + offboardTenant,
		"longer tenant (t:<A>x:)":    "t:" + offboardTenant + "x:1",
		"shorter tenant":             "t:" + offboardTenant[:35] + ":1",
		"tenant is not a uuid":       "t:A:1",
		"empty tenant":               "t::1",
		"wildcard tenant":            "t:%:1",
		"upper-case tenant":          "t:" + upper + ":1",
		"upper-case prefix":          "T:" + offboardTenant + ":1",
		"braced uuid":                "t:{" + offboardTenant + "}:1",
		"uuid without dashes":        "t:" + strings.ReplaceAll(offboardTenant, "-", "") + ":1",
		"leading space":              " " + offboardID,
		"leading newline":            "\n" + offboardID,
		"prefix on the second line":  "x\n" + offboardID,
		"prefix not at the start":    "x" + offboardID,
		"system scheduler":           schedulerID,
		"system deployment":          deploymentID,
		"system deployment version":  deploymentVersionID,
		"system id holding a tenant": "temporal-sys-scheduler:" + offboardID,
	} {
		t.Run(name, func(t *testing.T) {
			called, err := callUnary(t, peerCtx("nava-offboard", true), terminateAPI, terminateRequest(id))
			requireDenied(t, called, err)
			requireWorkloadDeny(t, Offboard, terminateAPI, terminateRequest(id), ReasonNoTenantPrefix)
		})
	}
}

// A link names a second workflow id. The adapter sends none, so any is refused,
// a link to the same tenant included.
func TestAdversarialOffboardTerminateLinksDenied(t *testing.T) {
	for name, l := range map[string]*commonpb.Link{
		"same tenant":     workflowLink(offboardID),
		"system workflow": workflowLink(schedulerID),
		"batch job":       {Variant: &commonpb.Link_BatchJob_{BatchJob: &commonpb.Link_BatchJob{JobId: "job"}}},
		"empty":           {},
	} {
		t.Run(name, func(t *testing.T) {
			req := terminateRequest(offboardID)
			req.Links = []*commonpb.Link{l}
			requireWorkloadDeny(t, Offboard, terminateAPI, req, ReasonLinks)
		})
	}
}

// List is one exact string: a query that is merely equivalent is refused too.
func TestAdversarialOffboardListQueryIsExact(t *testing.T) {
	const prefix = "WorkflowId STARTS_WITH 't:" + offboardTenant + ":'"
	for name, q := range map[string]string{
		"empty":                     "",
		"every running workflow":    "ExecutionStatus = 'Running'",
		"no status":                 prefix,
		"other status":              prefix + " AND ExecutionStatus = 'Completed'",
		"widened with OR":           offboardQuery + " OR WorkflowId != ''",
		"ORDER BY appended":         offboardQuery + " ORDER BY StartTime",
		"OR before":                 "WorkflowId != '' OR " + offboardQuery,
		"every tenant":              "WorkflowId STARTS_WITH 't:' AND ExecutionStatus = 'Running'",
		"empty prefix":              "WorkflowId STARTS_WITH '' AND ExecutionStatus = 'Running'",
		"no closing colon":          strings.Replace(offboardQuery, ":' AND", "' AND", 1),
		"longer tenant (t:<A>x:)":   strings.Replace(offboardQuery, ":' AND", "x:' AND", 1),
		"tenant is not a uuid":      "WorkflowId STARTS_WITH 't:A:' AND ExecutionStatus = 'Running'",
		"upper-case tenant":         strings.Replace(offboardQuery, offboardTenant, strings.ToUpper(offboardTenant), 1),
		"quote breaks out":          "WorkflowId STARTS_WITH 't:" + offboardTenant + ":' OR 'a' = 'a' AND ExecutionStatus = 'Running'",
		"search attribute instead":  "NavaTenantId = '" + offboardTenant + "' AND ExecutionStatus = 'Running'",
		"reversed terms":            "ExecutionStatus = 'Running' AND " + prefix,
		"parenthesised":             "(" + offboardQuery + ")",
		"lower-case keywords":       strings.ToLower(offboardQuery),
		"double space":              strings.Replace(offboardQuery, " AND ", "  AND ", 1),
		"leading space":             " " + offboardQuery,
		"trailing space":            offboardQuery + " ",
		"trailing newline":          offboardQuery + "\n",
		"allowed query, then line":  offboardQuery + "\nOR WorkflowId != ''",
		"line, then allowed query":  "WorkflowId != '' OR\n" + offboardQuery,
		"trailing NUL":              offboardQuery + "\x00",
		"double-quoted prefix":      strings.ReplaceAll(offboardQuery, "'", `"`),
		"equality instead of start": "WorkflowId = '" + offboardID + "' AND ExecutionStatus = 'Running'",
	} {
		t.Run(name, func(t *testing.T) {
			called, err := callUnary(t, peerCtx("nava-offboard", true), listAPI, listRequest(q))
			requireDenied(t, called, err)
			requireWorkloadDeny(t, Offboard, listAPI, listRequest(q), ReasonListQuery)
		})
	}
}

// A request of the wrong type, or none, is refused, and so is another namespace.
func TestAdversarialOffboardMalformedAndNamespace(t *testing.T) {
	requireWorkloadDeny(t, Offboard, terminateAPI, nil, ReasonMalformedRequest)
	requireWorkloadDeny(t, Offboard, terminateAPI, listRequest(offboardQuery), ReasonMalformedRequest)
	requireWorkloadDeny(t, Offboard, listAPI, nil, ReasonMalformedRequest)
	requireWorkloadDeny(t, Offboard, listAPI, terminateRequest(offboardID), ReasonMalformedRequest)

	for _, ns := range []string{"", "default", "temporal-system", "NAVA"} {
		term, list := terminateRequest(offboardID), listRequest(offboardQuery)
		term.Namespace, list.Namespace = ns, ns
		for api, req := range map[string]any{terminateAPI: term, listAPI: list} {
			called, err := callUnary(t, peerCtx("nava-offboard", true), api, req)
			requireDenied(t, called, err)
		}
	}
}

// The new row gives nobody else the two calls, and an unverified certificate or
// a look-alike CN is no identity.
func TestAdversarialOffboardIdentityOnly(t *testing.T) {
	for _, id := range []Identity{Relay, Core, Worker} {
		requireAPIDeny(t, id, terminateAPI, terminateRequest(offboardID))
		requireAPIDeny(t, id, listAPI, listRequest(offboardQuery))
	}
	for _, cn := range []string{"nava_offboard", "NAVA-OFFBOARD", " nava-offboard", "nava-offboard.x", "nava-offboar"} {
		called, err := callUnary(t, peerCtx(cn, true), listAPI, listRequest(offboardQuery))
		requireDenied(t, called, err)
	}
	called, err := callUnary(t, peerCtx("nava-offboard", false), listAPI, listRequest(offboardQuery))
	requireDenied(t, called, err)
}
