//go:build temporalstack

package temporalstack

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// A case commits its probe signal and ci6.done together, and the relay may
// deliver both before one workflow task. relayProbe must then handle the probe
// signal first: if done wins, the run ends without calling the guard under
// test (CI run 51409887988, attempt 2). The SDK's test environment replaces
// the server here, so both signals are always waiting when the probe selects.
func TestRelayProbeHandlesAWaitingSignalBeforeDone(t *testing.T) {
	for _, kind := range []string{sigNote, sigCI7Activity, sigCI7UpsertMemo,
		sigCI7ActivityResult, sigCI7ActivityFailure, sigCI7SideEffect} {
		t.Run(kind, func(t *testing.T) {
			var s testsuite.WorkflowTestSuite
			env := s.NewTestWorkflowEnvironment()
			env.SetTestTimeout(30 * time.Second)
			var probed, closed int
			env.RegisterActivityWithOptions(func(context.Context, map[string]string) error { probed++; return nil },
				activity.RegisterOptions{Name: ci7ProbeActivity})
			env.RegisterActivityWithOptions(func(context.Context) error { closed++; return nil },
				activity.RegisterOptions{Name: workerguard.CloseWorkflowRefActivity})

			waiting, left := 0, 0
			env.ExecuteWorkflow(func(ctx workflow.Context) error {
				// Block until both signals are here, then hand over.
				probe, done := workflow.GetSignalChannel(ctx, kind), workflow.GetSignalChannel(ctx, sigDone)
				for _, name := range []string{kind, sigDone} {
					env.SignalWorkflow(name, outbox.Delivery{OutboxID: uuid.New()})
				}
				if err := workflow.Await(ctx, func() bool { return probe.Len() > 0 && done.Len() > 0 }); err != nil {
					return err
				}
				waiting = probe.Len() + done.Len()
				_, err := relayProbe(ctx, workerguard.RunInput{})
				left = probe.Len()
				return err
			})
			if !env.IsWorkflowCompleted() {
				t.Fatal("the probe did not end")
			}
			if err := env.GetWorkflowError(); err != nil {
				t.Fatalf("the probe failed: %v", err)
			}
			if waiting != 2 {
				t.Fatalf("%d signals waiting before the probe selected, want 2", waiting)
			}
			if left != 0 {
				t.Errorf("done ended the run with %s unhandled", kind)
			}
			if want := map[bool]int{true: 1}[kind == sigCI7Activity]; probed != want {
				t.Errorf("%s ran %d times, want %d", ci7ProbeActivity, probed, want)
			}
			if closed != 1 {
				t.Errorf("workflow_ref closed %d times, want 1", closed)
			}
		})
	}
}
