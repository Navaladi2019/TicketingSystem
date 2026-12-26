package interp_test

// SP-3 (TICK-1340), question 3: what a release N-1 interpreter does when a
// Directive of an AI kind reaches it. Throwaway spike code: kept as evidence, not built in CI.

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

func TestSP3AIKindOnReleaseNMinus1(t *testing.T) {
	step := uuid.New()
	for _, kind := range []workerguard.Kind{"agent_turn", "agent_wait", "ext_start", "ext_poll"} {
		for _, guard := range []bool{true, false} {
			name := string(kind) + map[bool]string{true: "/guard_on_both_sides", false: "/activity_on_release_N"}[guard]
			t.Run(name, func(t *testing.T) {
				opts := []harnessOption{}
				if !guard {
					// The activity ran on a release-N worker whose guard knows the
					// kind; only the workflow side is N-1.
					opts = append(opts, withoutGuard())
				}
				h := newHarness(t, tenantA, opts...)
				var calls atomic.Int32
				h.env.RegisterActivityWithOptions(func(context.Context, interp.StepRef) (workerguard.Directive, error) {
					calls.Add(1)
					return workerguard.Directive{Step: step, Kind: kind, WaitSeconds: 60, Signal: &step, Next: &step, OnTimeout: &step}, nil
				}, activity.RegisterOptions{Name: interp.NextStepActivity})
				h.start(uuid.New(), uuid.New())
				err := h.env.GetWorkflowError()
				var app *temporal.ApplicationError
				ok := errors.As(err, &app)
				t.Logf("SP3-Q3 kind=%s guard=%v completed=%v NextStep attempts=%d err=%v type=%q nonRetryable=%v",
					kind, guard, h.env.IsWorkflowCompleted(), calls.Load(), err, func() string {
						if ok {
							return app.Type()
						}
						return ""
					}(), ok && app.NonRetryable())
				if err == nil {
					t.Fatal("an N-1 interpreter acted on an AI kind")
				}
			})
		}
	}
}
