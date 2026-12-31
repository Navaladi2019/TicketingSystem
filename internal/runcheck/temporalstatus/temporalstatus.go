// Package temporalstatus implements runcheck.Runs with the worker's Temporal
// client (ADR-024 D7).
//
// The nava-worker certificate may describe any workflow whose id has a tenant
// prefix (temporal-server/authz, checkWorkerDescribe): the server proves that
// an id is a tenant's, never whose. That the id is the verified tenant's is
// proved here: it is built from the tenant of the worker guard and from a row
// read in that tenant's transaction.
package temporalstatus

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc/codes"

	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

const (
	// namespace is the installation's one Temporal namespace (ADR-001 D22).
	namespace = "nava"
	// callTimeout bounds one call: the raw client sets no deadline itself.
	callTimeout = 10 * time.Second
)

// Runs implements runcheck.Runs.
type Runs struct {
	// Pool is the worker's: the row is read as nava_worker, under RLS.
	Pool *pgxpool.Pool
	// Client is the worker's, with the nava-worker certificate.
	Client client.Client
}

var _ runcheck.Runs = Runs{}

// kindSQL names the tenant as RLS does.
const kindSQL = `SELECT kind FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2`

// Status implements runcheck.Runs.
func (r Runs) Status(ctx context.Context, run uuid.UUID) (runcheck.Answer, error) {
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return runcheck.Answer{}, tenancy.ErrNoTenant
	}
	var kind string
	err := workerguard.InTenantTx(ctx, r.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, kindSQL, tenant, run).Scan(&kind)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return runcheck.Answer{}, runcheck.ErrRunNotFound
	}
	if err != nil {
		return runcheck.Answer{}, fmt.Errorf("temporalstatus: read the run's kind: %w", err)
	}
	return r.describe(ctx, workerguard.WorkflowID(tenant, kind, run)), nil
}

// describe asks about the newest run of workflowID, which must come from
// Status: with no run id, a run that has just continued as new is found too.
func (r Runs) describe(ctx context.Context, workflowID string) runcheck.Answer {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	resp, err := r.Client.WorkflowService().DescribeWorkflowExecution(ctx, &workflowservice.DescribeWorkflowExecutionRequest{
		Namespace: namespace,
		Execution: &commonpb.WorkflowExecution{WorkflowId: workflowID},
	})
	if err != nil {
		return failed(err)
	}
	s := status(resp.GetWorkflowExecutionInfo().GetStatus())
	if s == runcheck.NoAnswer {
		return runcheck.Answer{Reason: "status"}
	}
	return runcheck.Answer{Status: s, WorkflowTaskAttempt: resp.GetPendingWorkflowTask().GetAttempt()}
}

// failed is the answer for an error of the call. Only the server's own "no
// such workflow" is Unknown: a missing namespace has a type of its own with
// the same gRPC code, and a refused or timed-out call says nothing.
func failed(err error) runcheck.Answer {
	if _, ok := errors.AsType[*serviceerror.NotFound](err); ok {
		return runcheck.Answer{Status: runcheck.Unknown}
	}
	code := serviceerror.ToStatus(err).Code()
	if errors.Is(err, context.DeadlineExceeded) {
		code = codes.DeadlineExceeded
	}
	return runcheck.Answer{Reason: code.String(), Silent: code == codes.DeadlineExceeded || code == codes.Unavailable}
}

func status(s enumspb.WorkflowExecutionStatus) runcheck.Status {
	switch s {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW:
		return runcheck.Running
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		return runcheck.Completed
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		return runcheck.Failed
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		return runcheck.TimedOut
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED, enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		return runcheck.Stopped
	default:
		return runcheck.NoAnswer
	}
}
