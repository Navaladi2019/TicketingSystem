//go:build lintfixture

package lintfixture

import (
	"context"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
)

// ActivityClient takes the Temporal client out of an activity's context, with
// which it could describe another tenant's run. forbidigo must reject it
// (ADR-024 D7, TICK-1946).
func ActivityClient(ctx context.Context) client.Client {
	return activity.GetClient(ctx)
}
