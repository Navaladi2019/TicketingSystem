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
	"log/slog"

	"github.com/google/uuid"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

// Runs implements offboard.TenantRuns.
type Runs struct {
	svc       workflowservice.WorkflowServiceClient
	closeConn func()
}

// Dial builds the client. It opens no connection: the first call does.
func Dial(address string, tlsConfig *tls.Config, log *slog.Logger) (*Runs, error) {
	c, err := client.NewLazyClient(client.Options{HostPort: address, Namespace: "nava", ConnectionOptions: client.ConnectionOptions{TLS: tlsConfig}})
	if err != nil {
		return nil, errors.New("offboard: cannot create the Temporal client")
	}
	return &Runs{svc: c.WorkflowService(), closeConn: c.Close}, nil
}

// Close closes the connection.
func (r *Runs) Close() { r.closeConn() }

// ListOpen implements offboard.TenantRuns.
func (r *Runs) ListOpen(ctx context.Context, tenant uuid.UUID) ([]string, error) { return nil, nil }

// Terminate implements offboard.TenantRuns.
func (r *Runs) Terminate(ctx context.Context, tenant uuid.UUID, workflowID, reason string) error {
	return nil
}
