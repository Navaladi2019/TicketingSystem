# Check: an activity's error when the run's key is gone (ADR-012-E6, E6-7)

**Question:** an activity of an ended run returns `nava.RunClosed`. Our design stores error texts in `agent_payload` too, which needs the run's key. What happens if the key is gone?
**Answer:** the workflow never gets the error. The Temporal SDK (v1.49.0, our pin) panics while it encodes the error, catches that, and panics again while it encodes the panic. It then sends no answer, and the activity runs into its timeout. If `nava.RunClosed` goes out plain, with one fixed text, the workflow gets it at once.

Run by the Solution Architect on 2026-12-26 (TICK-1348), on Temporal's dev server.

| Case | What the workflow saw |
|---|---|
| Error encoded, key gone | a `StartToClose` timeout, after the full 3 s set in the test |
| Error sent plain | `nava.RunClosed`, within half a second |

- [Test](#test): to run it again, copy it to a package in this repository as `missing_key_test.go`.
- [Output](#output): the result lines of the run, without stack traces and ids.
- **In the SDK's source:** `internal/failure_converter.go:205-207` (panic on an encode error), `internal/internal_task_handlers.go:2439-2456` (the panic is caught and encoded again), `internal/internal_worker_base.go:688` (the second panic is only logged).

**Not covered:** ADK, our real converter and guard. The test's converter refuses every encode, also an empty list of details, which the real one may let through. The error's text would still need the key.

## Test

```go
// Throwaway check for ADR-012-E6 (E6-7): what the Temporal SDK does with an
// activity error when the claim-check converter can't encode, because the
// run's key is gone.
package spike

import (
	"context"
	"errors"
	"testing"
	"time"

	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	failurepb "go.temporal.io/api/failure/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

const runClosed = "nava.RunClosed"

var errNoKey = errors.New("no key")

// noKey refuses every encode, as our converter would without the run's key.
type noKey struct{ converter.DataConverter }

func (noKey) ToPayload(any) (*commonpb.Payload, error)      { return nil, errNoKey }
func (noKey) ToPayloads(...any) (*commonpb.Payloads, error) { return nil, errNoKey }

func encoding() converter.FailureConverter {
	return temporal.NewDefaultFailureConverter(temporal.DefaultFailureConverterOptions{
		DataConverter: noKey{converter.GetDefaultDataConverter()}, EncodeCommonAttributes: true,
	})
}

// fixed is the rule of E6-7 (c): nava.RunClosed goes out plain, with one fixed text.
type fixed struct{ converter.FailureConverter }

func (f fixed) ErrorToFailure(err error) *failurepb.Failure {
	var app *temporal.ApplicationError
	if errors.As(err, &app) && app.Type() == runClosed {
		return temporal.GetDefaultFailureConverter().ErrorToFailure(
			temporal.NewNonRetryableApplicationError("run closed", runClosed, nil))
	}
	return f.FailureConverter.ErrorToFailure(err)
}

func act(context.Context) error {
	return temporal.NewNonRetryableApplicationError("run closed", runClosed, nil)
}

func wf(ctx workflow.Context) (string, error) {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 3 * time.Second, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	err := workflow.ExecuteActivity(ctx, "act").Get(ctx, nil)
	var app *temporal.ApplicationError
	var to *temporal.TimeoutError
	switch {
	case errors.As(err, &app):
		return "application error " + app.Type(), nil
	case errors.As(err, &to):
		return "timeout " + to.TimeoutType().String(), nil
	}
	return "other", nil
}

func TestMissingKey(t *testing.T) {
	srv, err := testsuite.StartDevServer(context.Background(), testsuite.DevServerOptions{LogLevel: "error"})
	if err != nil {
		t.Skip("no dev server: ", err)
	}
	defer func() { _ = srv.Stop() }()
	for _, c := range []struct {
		name, want string
		fc         converter.FailureConverter
	}{
		{"encoded", "timeout " + enumspb.TIMEOUT_TYPE_START_TO_CLOSE.String(), encoding()},
		{"fixed", "application error " + runClosed, fixed{encoding()}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cl, err := client.Dial(client.Options{HostPort: srv.FrontendHostPort(), FailureConverter: c.fc})
			if err != nil {
				t.Fatal(err)
			}
			defer cl.Close()
			w := worker.New(cl, c.name, worker.Options{})
			w.RegisterWorkflow(wf)
			w.RegisterActivityWithOptions(act, activity.RegisterOptions{Name: "act"})
			if err := w.Start(); err != nil {
				t.Fatal(err)
			}
			defer w.Stop()
			start := time.Now()
			run, err := cl.ExecuteWorkflow(context.Background(), client.StartWorkflowOptions{TaskQueue: c.name}, wf)
			if err != nil {
				t.Fatal(err)
			}
			var got string
			if err := run.Get(context.Background(), &got); err != nil {
				t.Fatal(err)
			}
			t.Logf("workflow saw %q after %.1fs", got, time.Since(start).Seconds())
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestErrorToFailurePanics(t *testing.T) {
	defer func() { t.Logf("recovered: %v", recover()) }()
	encoding().ErrorToFailure(act(context.Background()))
	t.Fatal("no panic")
}
```

## Output

```text
=== RUN   TestMissingKey
=== RUN   TestMissingKey/encoded
2026/12/26 19:55:21 ERROR Activity panic. Namespace default TaskQueue encoded ActivityType act Attempt 1 PanicError no key 
2026/12/26 19:55:21 ERROR Unhandled panic. Namespace default TaskQueue encoded WorkerType ActivityWorker PanicError no key 
    missing_key_test.go:107: workflow saw "timeout StartToClose" after 3.3s
=== RUN   TestMissingKey/fixed
    missing_key_test.go:107: workflow saw "application error nava.RunClosed" after 0.4s
--- PASS: TestMissingKey (25.69s)
    --- PASS: TestMissingKey/encoded (4.15s)
    --- PASS: TestMissingKey/fixed (0.42s)
=== RUN   TestErrorToFailurePanics
    missing_key_test.go:116: recovered: no key
--- PASS: TestErrorToFailurePanics (0.00s)
PASS
ok  	github.com/Navaladi2019/TicketingSystem/internal/zz_spike	27.640s
```
