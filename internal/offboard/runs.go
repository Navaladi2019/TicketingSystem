// Package offboard holds the steps of the nava-offboard command, which removes
// a tenant that has left (ADR-022). It is core: it reaches Temporal, Keycloak
// and the database only through its ports.
package offboard

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

var errNoTenant = errors.New("offboard: no tenant")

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
		return errNoTenant
	}
	if !strings.HasPrefix(workflowID, WorkflowIDPrefix(tenant)) {
		return fmt.Errorf("%w: %q, tenant %s", ErrForeignWorkflowID, workflowID, tenant)
	}
	return nil
}

// EndAllRuns is the D10 fixpoint: list (port + workflow_ref ids), terminate each,
// repeat until two lists >= 5 s apart are both empty. One pass is not enough: a
// run can continue as new or start a child between the list and the terminate.
//
// A list is empty when the port lists no run and every workflow_ref id has been
// terminated by this call. The rows themselves stay open, because only the
// workflow closes its row and a terminated one never does.
//
// ended counts the workflow ids the port listed, each once. A run only
// workflow_ref names is ended but not counted: the port does not say whether it
// was still open. lastTerminate is the time of the last Terminate, those
// included, and zero when there was none; temporal_history_expires_by counts
// from it. On an error both report what was done before it.
func EndAllRuns(ctx context.Context, runs TenantRuns, refs WorkflowRefs, tenant uuid.UUID, clock Clock) (ended int, lastTerminate time.Time, err error) {
	if tenant == uuid.Nil {
		return 0, time.Time{}, errNoTenant
	}
	terminated, counted := map[string]bool{}, map[string]bool{}
	var quietSince time.Time // when the first of the current empty lists ended
	for {
		listedAt := clock.Now()
		listed, pending, err := listRuns(ctx, runs, refs, tenant, terminated)
		if err != nil {
			return len(counted), lastTerminate, err
		}
		if len(listed)+len(pending) == 0 {
			if quietSince.IsZero() {
				quietSince = clock.Now()
			}
			wait := quietPeriod - listedAt.Sub(quietSince)
			if wait <= 0 {
				return len(counted), lastTerminate, nil
			}
			if err := clock.Sleep(ctx, min(wait, quietPeriod)); err != nil {
				return len(counted), lastTerminate, fmt.Errorf("offboard: wait for the second list: %w", err)
			}
			continue
		}
		quietSince = time.Time{}
		for i, id := range slices.Concat(listed, pending) {
			if err := runs.Terminate(ctx, tenant, id, TerminateReason); err != nil {
				return len(counted), lastTerminate, fmt.Errorf("offboard: terminate %s: %w", id, err)
			}
			terminated[id], lastTerminate = true, clock.Now()
			if i < len(listed) {
				counted[id] = true
			}
		}
		if err := clock.Sleep(ctx, relistDelay); err != nil {
			return len(counted), lastTerminate, fmt.Errorf("offboard: wait for the next list: %w", err)
		}
	}
}

// listRuns returns the ids the port lists, and the workflow_ref ids it does not
// list that are not in terminated. An id outside the tenant is an error before
// any run is ended.
func listRuns(ctx context.Context, runs TenantRuns, refs WorkflowRefs, tenant uuid.UUID, terminated map[string]bool) (listed, pending []string, err error) {
	listed, err = runs.ListOpen(ctx, tenant)
	if err != nil {
		return nil, nil, fmt.Errorf("offboard: list open runs: %w", err)
	}
	refIDs, err := refs.OpenWorkflowIDs(ctx, tenant)
	if err != nil {
		return nil, nil, fmt.Errorf("offboard: read workflow_ref: %w", err)
	}
	for _, id := range slices.Concat(listed, refIDs) {
		if err := CheckWorkflowID(tenant, id); err != nil {
			return nil, nil, err
		}
	}
	for _, id := range refIDs {
		if !terminated[id] && !slices.Contains(listed, id) && !slices.Contains(pending, id) {
			pending = append(pending, id)
		}
	}
	return listed, pending, nil
}
