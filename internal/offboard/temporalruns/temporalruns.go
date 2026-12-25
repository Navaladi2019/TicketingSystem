// Package temporalruns ends a tenant's workflow runs in Temporal with the
// nava-offboard certificate (ADR-022 D10). It is the only offboard package that
// imports the Temporal SDK.
//
// The server allows this certificate two calls only
// (temporal-server/authz/policy.go): ListWorkflowExecutions with exactly the
// query openRunsQuery builds, and TerminateWorkflowExecution of an id under a
// tenant prefix. The certificate names no tenant, so the check that an id is
// this tenant's is here.
package temporalruns

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"

	"github.com/Navaladi2019/TicketingSystem/internal/offboard"
)

const (
	// namespace is the installation's one Temporal namespace (ADR-001 D22).
	namespace = "nava"
	// identity is what the history shows as the caller; the server trusts only
	// the certificate.
	identity = "nava-offboard"
	// pageSize is the server's default maximum.
	pageSize = 1000
	// callTimeout bounds one call: the raw client sets no deadline itself.
	callTimeout = 30 * time.Second
)

// Runs implements offboard.TenantRuns.
type Runs struct {
	client client.Client
}

// openRunsQuery is the one query the server lets nava-offboard list with. It
// matches temporal-server/authz offboardListQuery, which is an exact match:
// change both together.
func openRunsQuery(tenant uuid.UUID) string {
	return "WorkflowId STARTS_WITH '" + offboard.WorkflowIDPrefix(tenant) + "' AND ExecutionStatus = 'Running'"
}

// Dial builds the client from the nava-offboard certificate in tlsConfig (see
// temporaltls.Load). The connection opens on the first call.
//
// Runs calls only the raw service client: the SDK's own methods ask the server
// for GetSystemInfo first, which this certificate may not call.
func Dial(address string, tlsConfig *tls.Config, log *slog.Logger) (*Runs, error) {
	if address == "" {
		return nil, errors.New("temporalruns: no Temporal address")
	}
	if tlsConfig == nil || len(tlsConfig.Certificates) == 0 {
		return nil, errors.New("temporalruns: no client certificate: the server knows nava-offboard only by it")
	}
	c, err := client.NewLazyClient(client.Options{
		HostPort:          address,
		Namespace:         namespace,
		Identity:          identity,
		Logger:            tlog.NewStructuredLogger(log),
		ConnectionOptions: client.ConnectionOptions{TLS: tlsConfig},
	})
	if err != nil {
		return nil, fmt.Errorf("temporalruns: create the client: %w", err)
	}
	return &Runs{client: c}, nil
}

// Close closes the connection.
func (r *Runs) Close() { r.client.Close() }

// ListOpen implements offboard.TenantRuns: each open workflow id once, in the
// order the server lists them.
func (r *Runs) ListOpen(ctx context.Context, tenant uuid.UUID) ([]string, error) {
	if tenant == uuid.Nil {
		return nil, errors.New("temporalruns: no tenant")
	}
	var ids []string
	seen := map[string]bool{}
	req := &workflowservice.ListWorkflowExecutionsRequest{Namespace: namespace, PageSize: pageSize, Query: openRunsQuery(tenant)}
	for {
		resp, err := r.list(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("temporalruns: list: %w", err)
		}
		for _, e := range resp.GetExecutions() {
			id := e.GetExecution().GetWorkflowId()
			if err := offboard.CheckWorkflowID(tenant, id); err != nil {
				return nil, err
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		if req.NextPageToken = resp.GetNextPageToken(); len(req.NextPageToken) == 0 {
			return ids, nil
		}
	}
}

func (r *Runs) list(ctx context.Context, req *workflowservice.ListWorkflowExecutionsRequest) (*workflowservice.ListWorkflowExecutionsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	return r.client.WorkflowService().ListWorkflowExecutions(ctx, req)
}

// Terminate implements offboard.TenantRuns. The empty run id makes the server
// end the current run, so one that has just continued as new is ended too.
func (r *Runs) Terminate(ctx context.Context, tenant uuid.UUID, workflowID, reason string) error {
	if err := offboard.CheckWorkflowID(tenant, workflowID); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, err := r.client.WorkflowService().TerminateWorkflowExecution(ctx, &workflowservice.TerminateWorkflowExecutionRequest{
		Namespace:         namespace,
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: workflowID},
		Reason:            reason,
		Identity:          identity,
	})
	// NotFound is a run that has ended or never was. A missing namespace has a
	// type of its own (NamespaceNotFound) and stays an error.
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("temporalruns: terminate: %w", err)
	}
	return nil
}
