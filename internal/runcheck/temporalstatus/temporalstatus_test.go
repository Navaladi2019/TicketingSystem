package temporalstatus

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"

	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/runchecktest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const someID = "t:0b9f4c1e-7a52-4d3b-9c68-2f1e5a7d8b90:nava.interpreter:1"

// frontend answers every describe with resp or err.
func frontend(resp **runchecktest.Response, err *error) *runchecktest.Frontend {
	return &runchecktest.Frontend{Answer: func(context.Context, string) (*runchecktest.Response, error) {
		if err != nil && *err != nil {
			return nil, *err
		}
		return *resp, nil
	}}
}

func described(s enumspb.WorkflowExecutionStatus, task *workflowpb.PendingWorkflowTaskInfo, acts ...*workflowpb.PendingActivityInfo) *workflowservice.DescribeWorkflowExecutionResponse {
	return &workflowservice.DescribeWorkflowExecutionResponse{
		WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Status: s}, PendingWorkflowTask: task, PendingActivities: acts}
}

func TestEveryTemporalStatus(t *testing.T) {
	want := map[enumspb.WorkflowExecutionStatus]runcheck.Status{
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:          runcheck.Running,
		enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW: runcheck.Running,
		enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:        runcheck.Completed,
		enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:           runcheck.Failed,
		enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:        runcheck.TimedOut,
		enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:         runcheck.Stopped,
		enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:       runcheck.Stopped,
	}
	var resp *runchecktest.Response
	f := frontend(&resp, nil)
	r := Runs{Client: runchecktest.Dial(t, f)}
	for n, name := range enumspb.WorkflowExecutionStatus_name {
		s := enumspb.WorkflowExecutionStatus(n)
		resp = described(s, nil)
		got := r.describe(context.Background(), someID)
		if got.Status != want[s] { // a status this table lacks is NoAnswer
			t.Errorf("%s: %v, want %v", name, got.Status, want[s])
		}
		if (got.Status == runcheck.NoAnswer) != (got.Reason != "") {
			t.Errorf("%s: answer %+v: a reason goes with no_answer and nothing else", name, got)
		}
	}
	for _, req := range f.Asks() {
		if req.GetNamespace() != "nava" || req.GetExecution().GetWorkflowId() != someID || req.GetExecution().GetRunId() != "" {
			t.Fatalf("request %v, want namespace nava, id %s and no run id", req, someID)
		}
	}
}

// Only the pending workflow task's attempt crosses the port.
func TestTheAttemptIsTheWorkflowTasks(t *testing.T) {
	running := enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
	resp := described(running, &workflowpb.PendingWorkflowTaskInfo{Attempt: 6})
	r := Runs{Client: runchecktest.Dial(t, frontend(&resp, nil))}
	if got := r.describe(context.Background(), someID); got.WorkflowTaskAttempt != 6 {
		t.Errorf("%+v, want attempt 6", got)
	}
	resp = described(running, nil, &workflowpb.PendingActivityInfo{Attempt: 40})
	if got := r.describe(context.Background(), someID); got.WorkflowTaskAttempt != 0 {
		t.Errorf("%+v: an activity's attempt counted", got)
	}
}

// Only a real NotFound says that Temporal does not know the run. Every other
// error is no answer, with the kind of error and none of its text.
func TestErrors(t *testing.T) {
	const secret = "acme-secret-text"
	var err error
	r := Runs{Client: runchecktest.Dial(t, frontend(nil, &err))}
	for name, c := range map[string]struct {
		err  error
		want runcheck.Answer
	}{
		"not found":     {serviceerror.NewNotFound(secret), runcheck.Answer{Status: runcheck.Unknown}},
		"no namespace":  {serviceerror.NewNamespaceNotFound(secret), runcheck.Answer{Reason: "NotFound"}},
		"denied":        {serviceerror.NewPermissionDenied(secret, secret), runcheck.Answer{Reason: "PermissionDenied"}},
		"bad argument":  {serviceerror.NewInvalidArgument(secret), runcheck.Answer{Reason: "InvalidArgument"}},
		"unavailable":   {serviceerror.NewUnavailable(secret), runcheck.Answer{Reason: "Unavailable", Silent: true}},
		"timeout there": {serviceerror.NewDeadlineExceeded(secret), runcheck.Answer{Reason: "DeadlineExceeded", Silent: true}},
	} {
		err = c.err
		if got := r.describe(context.Background(), someID); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

func TestATimeoutHereIsNoAnswer(t *testing.T) {
	r := Runs{Client: runchecktest.Dial(t, &runchecktest.Frontend{Answer: func(ctx context.Context, _ string) (*runchecktest.Response, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}})}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if got, want := r.describe(ctx, someID), (runcheck.Answer{Reason: "DeadlineExceeded", Silent: true}); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// The context's own error, which has no gRPC code, is a timeout too.
func TestAContextsTimeoutIsNoAnswer(t *testing.T) {
	want := runcheck.Answer{Reason: "DeadlineExceeded", Silent: true}
	if got := failed(fmt.Errorf("describe: %w", context.DeadlineExceeded)); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// Without the guard's tenant nothing is read and nothing is asked.
func TestNoVerifiedTenant(t *testing.T) {
	f := frontend(nil, nil)
	if got, err := (Runs{Client: runchecktest.Dial(t, f)}).Status(context.Background(), uuid.New()); !errors.Is(err, tenancy.ErrNoTenant) || got != (runcheck.Answer{}) {
		t.Errorf("%+v, %v; want ErrNoTenant", got, err)
	}
	if asks := f.Asks(); len(asks) != 0 {
		t.Errorf("asked about %v", asks)
	}
}
