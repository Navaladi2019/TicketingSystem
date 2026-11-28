package schemabackfill

import (
	"context"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/worker"
)

// SetAfterRecord installs the test-only hook that runs after each record's
// transaction has committed.
func SetAfterRecord(a *Activities, f func(ctx context.Context, record uuid.UUID) error) {
	a.afterRecord = f
}

// RegisterAdmit registers Admit on its own, as AdmitActivity, for the
// probes that run the admission without a slot. Production never registers
// it: only Slot runs it.
func RegisterAdmit(a *Activities, r worker.ActivityRegistry) {
	r.RegisterActivityWithOptions(a.Admit, activity.RegisterOptions{Name: AdmitActivity})
}

// SetBeforeAdmit installs the test-only hook that runs before the pending →
// filling UPDATE.
func SetBeforeAdmit(a *Activities, f func(ctx context.Context)) { a.beforeAdmit = f }

// SetBeforeRewrite installs the test-only hook that runs before each
// record's transaction and returns the context it runs in.
func SetBeforeRewrite(a *Activities, f func(ctx context.Context, record uuid.UUID) context.Context) {
	a.beforeRewrite = f
}

// The job's reads, for the CI-3 (5) no-tenant check.
const (
	LockJobSQL = lockJobSQL
	PageSQL    = pageSQL
	FillSQL    = fillSQL
)
