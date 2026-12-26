# Which retry setting fits E2-1's 30 s window?

**Answer:** a fixed interval as long as the window (`InitialInterval` = window, `BackoffCoefficient` 1). It is the only setting of the three that also survives one failed read.

Measured 2026-12-26 for ADR-012-E5. It continues SP-3's `TestSP3RetryWindowVsAttempts` (TICK-1340). `go.temporal.io/sdk` v1.49.0, Temporal CLI 1.11.0 (server 1.33.0, in memory), Windows 11 laptop. The window is scaled from 30 s to 6 s. The external agent is a stub inside the activity, not an A2A server. `StartToClose` is 2 s, and there are 3 attempts (RFC D6).

Each first send reaches the agent. "Lost reply" returns an error at once. "Worker died" never reports, so `StartToClose` ends the attempt.

```text
case="lost reply" setting=default  failed_reads=0 ok=false sends=1 too_early=2 reads=0 elapsed=3.3s
case="lost reply" setting=delay    failed_reads=0 ok=true sends=1 too_early=1 reads=1 elapsed=6.3s
case="lost reply" setting=interval failed_reads=0 ok=true sends=1 too_early=0 reads=1 elapsed=6.1s
case="worker died" setting=default  failed_reads=0 ok=false sends=1 too_early=2 reads=0 elapsed=5.1s
case="worker died" setting=delay    failed_reads=0 ok=true sends=1 too_early=1 reads=1 elapsed=6.2s
case="worker died" setting=interval failed_reads=0 ok=true sends=1 too_early=0 reads=1 elapsed=8.1s
case="lost reply" setting=delay    failed_reads=1 ok=false sends=1 too_early=1 reads=1 elapsed=6.2s
case="lost reply" setting=interval failed_reads=1 ok=true sends=1 too_early=0 reads=2 elapsed=12.2s
```

- `default`: Temporal's 1 s, 2 s. `delay`: the "too early" error sets `NextRetryDelay`. `interval`: the chosen setting.
- With `delay`, the "too early" answer uses one attempt, so one failed read is enough to fail the step.
- With `interval`, "too early" never fired, also after a dead worker, because Temporal waits the interval after a timeout as well.
- Not tested: the real 30 s window, or default backoff with a failed read (it already fails without one).

**Rerun:** save the code below in an empty directory as `retry_test.go`, then `go mod init sp3retry && go get go.temporal.io/sdk@v1.49.0 && go mod tidy && go test -count=1 -v .` (about 70 s; it downloads the Temporal CLI the first time).

## Code

```go
// ADR-012-E5: which retry setting keeps D6's 3 attempts outside E2-1's window?
// Continues SP-3's TestSP3RetryWindowVsAttempts. Window scaled from 30 s to 6 s.
// "lost reply": the first send lands and returns an error at once.
// "worker died": the first send lands and the activity never reports, so
// StartToClose (2 s, shorter than the window) ends it.
package sp3retry

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

const window = 6 * time.Second

type in struct {
	Case      string // "lost reply" or "worker died"
	Setting   string // "default", "delay" (NextRetryDelay on "too early"), "interval" (InitialInterval = window)
	ReadFails int    // number of reads that fail before the agent's system answers
}

type state struct {
	opened                 time.Time
	sends, tooEarly, reads int
}

func TestRetrySettings(t *testing.T) {
	srv, err := testsuite.StartDevServer(t.Context(), testsuite.DevServerOptions{LogLevel: "error"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	c := srv.Client()
	var mu sync.Mutex
	runs := map[string]*state{}
	ext := func(ctx context.Context, p in) (string, error) {
		id := activity.GetInfo(ctx).WorkflowExecution.ID
		mu.Lock()
		s := runs[id]
		if s == nil {
			runs[id] = &state{opened: time.Now(), sends: 1}
			mu.Unlock()
			if p.Case == "worker died" {
				<-ctx.Done()
				time.Sleep(time.Second) // reports nothing in time
			}
			return "", errors.New("reply lost")
		}
		defer mu.Unlock()
		if age := time.Since(s.opened); age < window {
			s.tooEarly++
			o := temporal.ApplicationErrorOptions{}
			if p.Setting == "delay" {
				o.NextRetryDelay = window - age + 100*time.Millisecond
			}
			return "", temporal.NewApplicationErrorWithOptions("too early", "retry_window", o)
		}
		s.reads++
		if s.reads <= p.ReadFails {
			return "", errors.New("read failed")
		}
		return "landed", nil
	}
	wf := func(ctx workflow.Context, p in) (string, error) {
		rp := &temporal.RetryPolicy{MaximumAttempts: 3}
		if p.Setting == "interval" {
			rp.InitialInterval, rp.BackoffCoefficient = window, 1
		}
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: 2 * time.Second, RetryPolicy: rp})
		var out string
		err := workflow.ExecuteActivity(ctx, "ext", p).Get(ctx, &out)
		return out, err
	}
	w := worker.New(c, "q", worker.Options{})
	w.RegisterWorkflowWithOptions(wf, workflow.RegisterOptions{Name: "wf"})
	w.RegisterActivityWithOptions(ext, activity.RegisterOptions{Name: "ext"})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	for _, tc := range []struct {
		p      in
		wantOK bool
	}{
		{in{"lost reply", "default", 0}, false},
		{in{"lost reply", "delay", 0}, true},
		{in{"lost reply", "interval", 0}, true},
		{in{"worker died", "default", 0}, false},
		{in{"worker died", "delay", 0}, true},
		{in{"worker died", "interval", 0}, true},
		{in{"lost reply", "delay", 1}, false},
		{in{"lost reply", "interval", 1}, true},
	} {
		begin := time.Now()
		r, err := c.ExecuteWorkflow(t.Context(), client.StartWorkflowOptions{TaskQueue: "q"}, "wf", tc.p)
		if err != nil {
			t.Fatal(err)
		}
		var out string
		err = r.Get(t.Context(), &out)
		mu.Lock()
		s := *runs[r.GetID()]
		mu.Unlock()
		t.Logf("case=%q setting=%-8s failed_reads=%d ok=%v sends=%d too_early=%d reads=%d elapsed=%s", tc.p.Case, tc.p.Setting, tc.p.ReadFails, err == nil, s.sends, s.tooEarly, s.reads, time.Since(begin).Round(100*time.Millisecond))
		if (err == nil) != tc.wantOK || s.sends != 1 {
			t.Errorf("want ok=%v with one send, got err=%v sends=%d", tc.wantOK, err, s.sends)
		}
	}
}
```
