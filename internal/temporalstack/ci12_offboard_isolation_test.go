//go:build temporalstack

package temporalstack

// CI-12 (ADR-022 D10, PLAN-022 P22-05) against the compose Temporal: the
// nava-offboard certificate and the real adapter end every run of tenant A and
// touch nothing of tenant B. The outbox part of CI-12 is P22-06's.

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	querypb "go.temporal.io/api/query/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/offboard"
	"github.com/Navaladi2019/TicketingSystem/internal/offboard/temporalruns"
)

const (
	offboardCN       = "nava-offboard"
	coordinatorType  = "field_index.coordinator"
	backfillRunType  = "field_index.backfill.run"
	continuesEvery   = 200 * time.Millisecond
	offboardHeld     = "held"
	offboardTimer    = "timer"
	offboardContinue = "continue"
)

// offboardBody is registered as nava.interpreter: a run held on a signal, a run
// on a 30-day timer, or one that keeps continuing as new.
func offboardBody(ctx workflow.Context, mode string) error {
	switch mode {
	case offboardTimer:
		return workflow.Sleep(ctx, 30*24*time.Hour)
	case offboardContinue:
		if err := workflow.Sleep(ctx, continuesEvery); err != nil {
			return err
		}
		return workflow.NewContinueAsNewError(ctx, platformType, mode)
	default:
		workflow.GetSignalChannel(ctx, "never").Receive(ctx, nil)
		return nil
	}
}

func offboardCoordinator(ctx workflow.Context, _ string) error {
	tenant := strings.SplitN(workflow.GetInfo(ctx).WorkflowExecution.ID, ":", 3)[1]
	cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID: "t:" + tenant + ":" + backfillRunType + ":1", TaskQueue: taskQueue,
	})
	return workflow.ExecuteChildWorkflow(cctx, backfillRunType, offboardHeld).Get(cctx, nil)
}

// offboardTenant starts one of each kind of run for a new tenant and waits
// until the child is open and the chain has continued at least once.
func offboardTenant(ctx context.Context, t *testing.T, relay, core client.Client) (uuid.UUID, []string) {
	t.Helper()
	tenant := uuid.New()
	id := func(rest string) string { return offboard.WorkflowIDPrefix(tenant) + rest }
	start := func(id, wt, mode string) client.WorkflowRun {
		run, err := relay.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id, TaskQueue: taskQueue}, wt, mode)
		if err != nil {
			t.Fatalf("start %s: %v", id, err)
		}
		return run
	}
	for _, mode := range []string{offboardHeld, offboardTimer} {
		start(id(platformType+":"+mode), platformType, mode)
	}
	first := start(id(platformType+":"+offboardContinue), platformType, offboardContinue)
	start(id(coordinatorType), coordinatorType, "")

	ids := []string{id(platformType + ":" + offboardHeld), id(platformType + ":" + offboardTimer),
		id(platformType + ":" + offboardContinue), id(coordinatorType), id(backfillRunType + ":1")}
	awaitTrue(ctx, t, "the child of "+id(coordinatorType)+" is open", func() bool {
		desc, err := core.DescribeWorkflowExecution(ctx, ids[4], "")
		return err == nil && desc.GetWorkflowExecutionInfo().GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
	})
	awaitTrue(ctx, t, ids[2]+" has continued as new", func() bool {
		desc, err := core.DescribeWorkflowExecution(ctx, ids[2], "")
		return err == nil && desc.GetWorkflowExecutionInfo().GetExecution().GetRunId() != first.GetRunID()
	})
	slices.Sort(ids)
	return tenant, ids
}

func awaitTrue(ctx context.Context, t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); !ok(); {
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

type noRefs struct{}

func (noRefs) OpenWorkflowIDs(context.Context, uuid.UUID) ([]string, error) { return nil, nil }

// openRefs is the workflow_ref rows with no closed_at.
type openRefs []string

func (r openRefs) OpenWorkflowIDs(context.Context, uuid.UUID) ([]string, error) { return r, nil }

func offboardRuns(t *testing.T) *temporalruns.Runs {
	t.Helper()
	runs, err := temporalruns.Dial(address(), clientTLS(t, pairOf(t, offboardCN)), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runs.Close)
	return runs
}

func startOffboardWorker(t *testing.T) {
	t.Helper()
	wc := dial(t, "nava-worker", func(o *client.Options) {
		o.ContextPropagators = []workflow.ContextPropagator{tenantPropagator{}}
	})
	w := worker.New(wc, taskQueue, worker.Options{})
	for name, body := range map[string]any{platformType: offboardBody, backfillRunType: offboardBody, coordinatorType: offboardCoordinator} {
		w.RegisterWorkflowWithOptions(body, workflow.RegisterOptions{Name: name})
	}
	startPlatformWorker(t, w)
}

// awaitListed waits until the list of tenant's open runs is want, which is
// sorted: visibility is written after the run.
func awaitListed(ctx context.Context, t *testing.T, runs *temporalruns.Runs, tenant uuid.UUID, want []string) {
	t.Helper()
	awaitTrue(ctx, t, fmt.Sprintf("the list shows %v", want), func() bool {
		got, err := runs.ListOpen(ctx, tenant)
		slices.Sort(got)
		return err == nil && slices.Equal(got, want)
	})
}

// checkEnded reports every run of ids that is not terminated. The coordinator
// may have failed instead: it returns its child's error, so it fails by itself
// when the child is ended first and the worker handles that before the
// coordinator's own turn (TICK-1944).
func checkEnded(ctx context.Context, t *testing.T, core client.Client, ids []string) {
	t.Helper()
	for _, id := range ids {
		desc, err := core.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			t.Errorf("describe %s: %v", id, err)
			continue
		}
		st := desc.GetWorkflowExecutionInfo().GetStatus()
		if st == enumspb.WORKFLOW_EXECUTION_STATUS_FAILED && strings.HasSuffix(id, ":"+coordinatorType) {
			continue
		}
		if st != enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED {
			t.Errorf("%s: status %v, want TERMINATED", id, st)
		}
	}
}

func TestCI12_EndAllRunsEndsOneTenantOnly(t *testing.T) {
	ctx := ci6Context(t)
	startOffboardWorker(t)
	relay, core, runs := dial(t, "nava-relay"), dial(t, "nava-core"), offboardRuns(t)
	tenantA, idsA := offboardTenant(ctx, t, relay, core)
	tenantB, idsB := offboardTenant(ctx, t, relay, core)
	// B is ended the same way after the checks below, so nothing is left open.
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, _, err := offboard.EndAllRuns(cctx, runs, noRefs{}, tenantB, offboard.SystemClock{}); err != nil {
			t.Errorf("cleanup of tenant B: %v", err)
		}
	})
	awaitListed(ctx, t, runs, tenantA, idsA)
	awaitListed(ctx, t, runs, tenantB, idsB)

	before := time.Now()
	ended, last, err := offboard.EndAllRuns(ctx, runs, noRefs{}, tenantA, offboard.SystemClock{})
	if err != nil {
		t.Fatal(err)
	}
	// The child ends with its parent, so it may be gone before its own turn;
	// it was in the first list either way.
	if ended != len(idsA) || last.Before(before) || time.Since(last) < 5*time.Second {
		t.Errorf("ended = %d, lastTerminate = %v; want %d, and at least 5 s ago", ended, last, len(idsA))
	}
	if open, err := runs.ListOpen(ctx, tenantA); err != nil || len(open) != 0 {
		t.Errorf("tenant A still has %v open, %v", open, err)
	}
	checkEnded(ctx, t, core, idsA)
	for _, id := range idsB {
		desc, err := core.DescribeWorkflowExecution(ctx, id, "")
		if err != nil {
			t.Errorf("describe %s: %v", id, err)
		} else if st := desc.GetWorkflowExecutionInfo().GetStatus(); st != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
			t.Errorf("tenant B's %s: status %v, want RUNNING", id, st)
		}
	}

	// Repeat: safe on ended runs, and nothing is left to end.
	if err := runs.Terminate(ctx, tenantA, idsA[0], offboard.TerminateReason); err != nil {
		t.Errorf("Terminate on an ended run: %v", err)
	}
	if ended, _, err := offboard.EndAllRuns(ctx, runs, noRefs{}, tenantA, offboard.SystemClock{}); err != nil || ended != 0 {
		t.Errorf("second EndAllRuns: ended = %d, %v; want 0", ended, err)
	}
}

// TICK-1944: the child ends first and its parent fails before its own turn.
func TestCI12_EndAllRunsAfterTheCoordinatorFailed(t *testing.T) {
	ctx := ci6Context(t)
	startOffboardWorker(t)
	relay, core, runs := dial(t, "nava-relay"), dial(t, "nava-core"), offboardRuns(t)
	tenant, ids := offboardTenant(ctx, t, relay, core)
	coordinator := offboard.WorkflowIDPrefix(tenant) + coordinatorType
	child := offboard.WorkflowIDPrefix(tenant) + backfillRunType + ":1"

	if err := runs.Terminate(ctx, tenant, child, offboard.TerminateReason); err != nil {
		t.Fatalf("end the child: %v", err)
	}
	awaitTrue(ctx, t, coordinator+" has failed", func() bool {
		desc, err := core.DescribeWorkflowExecution(ctx, coordinator, "")
		return err == nil && desc.GetWorkflowExecutionInfo().GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_FAILED
	})
	open := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == coordinator || id == child })
	awaitListed(ctx, t, runs, tenant, open)

	// The list no longer shows the coordinator. Its workflow_ref row makes
	// EndAllRuns end it all the same, which must be no error on a closed run.
	ended, last, err := offboard.EndAllRuns(ctx, runs, openRefs{coordinator}, tenant, offboard.SystemClock{})
	if err != nil {
		t.Fatalf("EndAllRuns with the coordinator already closed: %v", err)
	}
	if ended != len(open) || last.IsZero() {
		t.Errorf("ended = %d, lastTerminate = %v; want %d and a time", ended, last, len(open))
	}
	if left, err := runs.ListOpen(ctx, tenant); err != nil || len(left) != 0 {
		t.Errorf("the tenant still has %v open, %v", left, err)
	}
	checkEnded(ctx, t, core, ids)
}

func TestCI12_OffboardCertificateLimitedToItsTwoCalls(t *testing.T) {
	ctx := ci6Context(t)
	relay, core := dial(t, "nava-relay"), dial(t, "nava-core")
	tenant := uuid.NewString()
	id := "t:" + tenant + ":" + platformType + ":victim"
	victim := startOnPlatformQueue(ctx, t, relay, id, time.Hour, "victim")
	exec := &commonpb.WorkflowExecution{WorkflowId: id, RunId: victim.GetRunID()}
	wf := workflowservice.NewWorkflowServiceClient(rawConnAs(t, offboardCN))

	_, err := wf.StartWorkflowExecution(ctx, &workflowservice.StartWorkflowExecutionRequest{Namespace: namespace,
		WorkflowId: "t:" + tenant + ":x", RequestId: uuid.NewString(), WorkflowType: platformTypeOf(), TaskQueue: platformQueue()})
	wantDenied(t, "nava-offboard StartWorkflowExecution", err)
	_, err = wf.SignalWorkflowExecution(ctx, &workflowservice.SignalWorkflowExecutionRequest{Namespace: namespace, WorkflowExecution: exec, SignalName: "x"})
	wantDenied(t, "nava-offboard SignalWorkflowExecution", err)
	_, err = wf.QueryWorkflow(ctx, &workflowservice.QueryWorkflowRequest{Namespace: namespace, Execution: exec, Query: &querypb.WorkflowQuery{QueryType: "x"}})
	wantDenied(t, "nava-offboard QueryWorkflow", err)
	_, err = wf.ResetWorkflowExecution(ctx, &workflowservice.ResetWorkflowExecutionRequest{Namespace: namespace, WorkflowExecution: exec,
		WorkflowTaskFinishEventId: 3, RequestId: uuid.NewString()})
	wantDenied(t, "nava-offboard ResetWorkflowExecution", err)

	for _, bad := range []string{"t:" + tenant + "x:1", "t:A:1", "temporal-sys-scheduler:nightly"} {
		_, err = wf.TerminateWorkflowExecution(ctx, &workflowservice.TerminateWorkflowExecutionRequest{Namespace: namespace,
			WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: bad}})
		wantDenied(t, "nava-offboard TerminateWorkflowExecution of "+bad, err)
	}
	for _, q := range []string{"", "ExecutionStatus = 'Running'", "WorkflowId STARTS_WITH 't:' AND ExecutionStatus = 'Running'"} {
		_, err = wf.ListWorkflowExecutions(ctx, &workflowservice.ListWorkflowExecutionsRequest{Namespace: namespace, Query: q})
		wantDenied(t, fmt.Sprintf("nava-offboard ListWorkflowExecutions %q", q), err)
	}
	// The certificate names no tenant (ADR-022 R5): the adapter is what keeps an
	// offboarding of one tenant off another's runs.
	if err := offboardRuns(t).Terminate(ctx, uuid.New(), id, offboard.TerminateReason); err == nil {
		t.Error("the adapter terminated another tenant's workflow")
	}
	if n := sweepOutsideAllowList(ctx, t, offboardCN); n < 100 {
		t.Errorf("only %d methods swept", n)
	}
	desc, err := core.DescribeWorkflowExecution(ctx, id, victim.GetRunID())
	if err != nil {
		t.Fatalf("describe the victim: %v", err)
	}
	if st := desc.GetWorkflowExecutionInfo().GetStatus(); st != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
		t.Errorf("victim status %v, want RUNNING", st)
	}
}
