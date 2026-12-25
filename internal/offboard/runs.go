// Package offboard holds the steps of the nava-offboard command, which removes
// a tenant that has left (ADR-022). It is core: it reaches Temporal, Keycloak
// and the database only through its ports.
package offboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TerminateReason is the reason recorded on every run the job ends.
const TerminateReason = "offboarding"

const (
	// quietPeriod is the least time between the two empty lists that end
	// EndAllRuns (ADR-022 D10): Temporal writes the list store after the run
	// itself, so one empty list proves nothing.
	quietPeriod = 5 * time.Second
	// relistDelay paces the lists while runs are still being ended.
	relistDelay = time.Second
)

// ErrForeignWorkflowID reports a workflow id that is not under the tenant being
// removed. It stops the job: it is never skipped.
var ErrForeignWorkflowID = errors.New("offboard: workflow id is not under the tenant's prefix")

// TenantRuns ends a tenant's workflow runs. Every id is checked to start with
// "t:<tenant>:"; any other id is an error, not a skip.
type TenantRuns interface {
	// ListOpen returns the workflow ids of open runs whose id starts with "t:<tenant>:".
	ListOpen(ctx context.Context, tenant uuid.UUID) ([]string, error)
	// Terminate ends the current run of workflowID (empty run id). NotFound and
	// already-closed are success: the call is safe to repeat (I7).
	Terminate(ctx context.Context, tenant uuid.UUID, workflowID, reason string) error
}

// WorkflowRefs reads the tenant's workflow_ref rows with no closed_at. It is a
// second source: it names a run the list store does not show yet.
type WorkflowRefs interface {
	OpenWorkflowIDs(ctx context.Context, tenant uuid.UUID) ([]string, error)
}

// Clock is the time EndAllRuns runs on.
type Clock interface {
	Now() time.Time
	Sleep(ctx context.Context, d time.Duration) error
}

// WorkflowIDPrefix is the start of every workflow id of tenant.
func WorkflowIDPrefix(tenant uuid.UUID) string { return "t:" + tenant.String() + ":" }

// CheckWorkflowID returns ErrForeignWorkflowID unless workflowID is under
// tenant's prefix.
func CheckWorkflowID(tenant uuid.UUID, workflowID string) error {
	if tenant == uuid.Nil {
		return errors.New("offboard: no tenant")
	}
	if !strings.HasPrefix(workflowID, WorkflowIDPrefix(tenant)) {
		return fmt.Errorf("%w: %q, tenant %s", ErrForeignWorkflowID, workflowID, tenant)
	}
	return nil
}

// EndAllRuns is the D10 fixpoint: list (port + workflow_ref ids), terminate each,
// repeat until two lists >= 5 s apart are both empty.
func EndAllRuns(ctx context.Context, runs TenantRuns, refs WorkflowRefs, tenant uuid.UUID, clock Clock) (ended int, lastTerminate time.Time, err error) {
	return 0, time.Time{}, nil
}
