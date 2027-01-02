# Spike: does the time limit cancel the request to the model?

> By the Technical Architect, archived from TICK-2004, comment of 2027-01-01T05:03:22Z. The code ran as a temporary test file and isn't part of the product.

**Result: yes, after 120 s.** With production settings the fake model saw the connection close after 1 min 59.99 s, both when it never answered and when it sent one byte every 500 ms. The HTTP client's own limit (120 s) fires before the activity's (130 s). With three attempts there were three requests, each closed at its limit.

Run at `6a3707b` with Temporal Go SDK v1.49.0, googleadk v1.0.0, ADK v2.8.0, Go 1.27.5 and a Temporal dev server on Windows 11.

Rerun: copy the file into `internal/ai/model/openaicompat/`, then run `TA_FULL=1 go test ./internal/ai/model/openaicompat/ -run TestTADeadline -count=1 -v`. It takes about 2 min, mostly waiting. `NAVA_TEMPORAL_CLI` can point to a cached CLI.

```
[scaled-silent]  StartToClose=3s attempts=1 | ended 3.45s, activity StartToClose timeout
                 entries=1, requests=1, request 1: connection closed by client 3s after it arrived
[scaled-trickle] StartToClose=3s attempts=1 | ended 3.46s, activity StartToClose timeout
                 entries=1, requests=1, request 1: closed by client 3s after it arrived
[scaled-silent-3-attempts] StartToClose=2s attempts=3 | ended 9.45s
                 entries=3, requests=3, closed after 2s / 2.01s / 2s
[prod-silent]    StartToClose=2m10s HB=15s attempts=1 | ended 2m0.44s,
                 model provider: timeout ... context deadline exceeded
                 entries=1, requests=1, closed by client 1m59.99s after it arrived
[prod-trickle]   same | ended 2m0.41s, closed by client 1m59.99s after it arrived
--- PASS: TestTADeadline (122.44s)
```

```go
package openaicompat_test

// THROWAWAY SPIKE (Technical Architect, TICK-2004). Never commit.
// Does the model activity's time limit cancel the HTTP request itself?

import (
	"context"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.temporal.io/googleadk"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	adkmodel "google.golang.org/adk/v2/model"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

type obs struct {
	mu      sync.Mutex
	arrived []time.Time
	closed  []time.Time
}

func (o *obs) add(a, c time.Time) { o.mu.Lock(); o.arrived = append(o.arrived, a); o.closed = append(o.closed, c); o.mu.Unlock() }

// hang never answers. trickle sends 200 and one byte every 500 ms, forever.
func fakeModel(mode string, o *obs) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a := time.Now()
		_, _ = io.Copy(io.Discard, r.Body) // so the server notices the client closing
		if mode == "trickle" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			for {
				select {
				case <-r.Context().Done():
					o.add(a, time.Now())
					return
				case <-time.After(500 * time.Millisecond):
					if _, err := w.Write([]byte(" ")); err != nil {
						o.add(a, time.Now())
						return
					}
					w.(http.Flusher).Flush()
				}
			}
		}
		<-r.Context().Done()
		o.add(a, time.Now())
	}))
}

// llm is stored's shape: the activity's ctx goes to Adapter.Chat.
type llm struct {
	a       *openaicompat.Adapter
	base    string
	entered *atomic.Int32
	errOut  chan error
}

func (llm) Name() string { return "nava" }
func (l llm) GenerateContent(ctx context.Context, _ *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		l.entered.Add(1)
		dl, _ := ctx.Deadline()
		_ = dl
		_, err := l.a.Chat(ctx, model.ChatRequest{
			Model:    model.ModelRef{Origin: model.OriginInstallation, BaseURL: l.base, Name: "m"},
			Messages: []model.Message{{Role: model.RoleUser, Text: "hi"}},
		})
		select {
		case l.errOut <- err:
		default:
		}
		if err != nil {
			yield(nil, err)
			return
		}
		yield(&adkmodel.LLMResponse{TurnComplete: true}, nil)
	}
}

func TestTADeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	opts := testsuite.DevServerOptions{ClientOptions: &client.Options{Namespace: "default"}, LogLevel: "error"}
	if p := os.Getenv("NAVA_TEMPORAL_CLI"); p != "" {
		opts.ExistingPath = p
	}
	srv, err := testsuite.StartDevServer(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Stop()
	c := srv.Client()

	full := os.Getenv("TA_FULL") == "1"
	type tc struct {
		name, mode  string
		startToClose time.Duration
		attempts    int32
	}
	cases := []tc{
		{"scaled-silent", "hang", 3 * time.Second, 1},
		{"scaled-trickle", "trickle", 3 * time.Second, 1},
		{"scaled-silent-3-attempts", "hang", 2 * time.Second, 3},
	}
	if full {
		// The production options of adkhost.start and openaicompat.New.
		cases = append(cases, []tc{
			{"prod-silent", "hang", 130 * time.Second, 1},
			{"prod-trickle", "trickle", 130 * time.Second, 1},
		}...)
	}
	var wg sync.WaitGroup
	for _, k := range cases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o := &obs{}
			fm := fakeModel(k.mode, o)
			defer fm.Close()
			tel, err := telemetry.New(ctx, config.Telemetry{})
			if err != nil {
				t.Error(err)
				return
			}
			ad, err := openaicompat.New(tel)
			if err != nil {
				t.Error(err)
				return
			}
			entered := &atomic.Int32{}
			errOut := make(chan error, 8)
			acts, err := googleadk.NewActivities(googleadk.Config{Models: map[string]googleadk.ModelFactory{
				"nava": func(context.Context, string) (adkmodel.LLM, error) {
					return llm{a: ad, base: fm.URL + "/v1", entered: entered, errOut: errOut}, nil
				},
			}})
			if err != nil {
				t.Error(err)
				return
			}
			q := "ta-" + k.name
			w := worker.New(c, q, worker.Options{})
			acts.Register(w)
			wf := func(ctx workflow.Context) error {
				ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
					StartToCloseTimeout: k.startToClose, HeartbeatTimeout: 15 * time.Second,
					RetryPolicy: &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute, MaximumAttempts: k.attempts},
				})
				in := map[string]any{"Model": "nava", "Request": map[string]any{"Model": "nava"}}
				return workflow.ExecuteActivity(ctx, googleadk.InvokeModelActivityName, in).Get(ctx, nil)
			}
			w.RegisterWorkflowWithOptions(wf, workflow.RegisterOptions{Name: "wf-" + k.name})
			if err := w.Start(); err != nil {
				t.Error(err)
				return
			}
			defer w.Stop()
			began := time.Now()
			run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{TaskQueue: q}, "wf-"+k.name)
			if err != nil {
				t.Error(err)
				return
			}
			wfErr := run.Get(ctx, nil)
			ended := time.Since(began)
			time.Sleep(500 * time.Millisecond)
			o.mu.Lock()
			defer o.mu.Unlock()
			t.Logf("[%s] StartToClose=%s attempts=%d | workflow ended after %s, err=%v", k.name, k.startToClose, k.attempts, ended.Round(10*time.Millisecond), wfErr)
			t.Logf("[%s] activity entries=%d, HTTP requests seen=%d", k.name, entered.Load(), len(o.arrived))
			for i := range o.arrived {
				t.Logf("[%s]   request %d: connection closed by client %s after it arrived", k.name, i+1, o.closed[i].Sub(o.arrived[i]).Round(10*time.Millisecond))
			}
			for len(errOut) > 0 {
				e := <-errOut
				t.Logf("[%s]   Chat returned: %T %v", k.name, e, e)
			}
		}()
	}
	wg.Wait()
}
```
