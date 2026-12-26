package a2a_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/a2aproject/a2a-go/v2/a2asrv/push"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const (
	runKey    = "tenant-x:run-0001:step-7"
	runToken  = "RUN-TOKEN-MARKER"
	cardPath  = "/.well-known/agent-card.json"
	restBound = "HTTP+JSON"
)

// ---------- the reference agent of SP-6 (docs/quality/a2a-spike.md) ----------

type agent struct{ release chan struct{} }

func text(m *sdk.Message) string {
	if m == nil || len(m.Parts) == 0 {
		return ""
	}
	return m.Parts[0].Text()
}

func userTurns(t *sdk.Task) int {
	n := 0
	for _, m := range t.History {
		if m.Role == sdk.MessageRoleUser {
			n++
		}
	}
	return n
}

// Execute asks two questions in mode "ask", waits for release in mode "slow"
// and answers at once in every other mode.
func (a agent) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[sdk.Event, error] {
	return func(yield func(sdk.Event, error) bool) {
		mode, turns := text(ec.Message), 1
		if ec.StoredTask == nil {
			if !yield(sdk.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
		} else {
			mode, turns = "ask", userTurns(ec.StoredTask)
		}
		if mode == "ask" && turns <= 2 {
			q := sdk.NewMessageForTask(sdk.MessageRoleAgent, ec, sdk.NewTextPart("question-"+strconv.Itoa(turns)))
			yield(sdk.NewStatusUpdateEvent(ec, sdk.TaskStateInputRequired, q), nil)
			return
		}
		if mode == "slow" {
			if !yield(sdk.NewStatusUpdateEvent(ec, sdk.TaskStateWorking, nil), nil) {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-a.release:
			}
		}
		yield(sdk.NewArtifactEvent(ec, sdk.NewTextPart("RESULT-"+mode), sdk.NewDataPart(map[string]any{"ok": true})), nil)
		yield(sdk.NewStatusUpdateEvent(ec, sdk.TaskStateCompleted, nil), nil)
	}
}

func (agent) Cancel(_ context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[sdk.Event, error] {
	return func(yield func(sdk.Event, error) bool) {
		yield(sdk.NewStatusUpdateEvent(ec, sdk.TaskStateCanceled, nil), nil)
	}
}

// callers maps "Authorization: Bearer <name>" to a user, as the agent's own
// check of our credential would.
type callers struct {
	a2asrv.PassthroughCallInterceptor
}

func (callers) Before(ctx context.Context, cc *a2asrv.CallContext, _ *a2asrv.Request) (context.Context, any, error) {
	if v, ok := cc.ServiceParams().Get("authorization"); ok && len(v) > 0 {
		cc.User = a2asrv.NewAuthenticatedUser(strings.TrimPrefix(v[0], "Bearer "), nil)
	}
	return ctx, nil, nil
}

type request struct {
	path    string
	version string
	body    []byte
}

// reference is the reference server. It records every request it gets.
type reference struct {
	url     string
	card    *external.Card
	release chan struct{} // one send ends one "slow" task

	mu       sync.Mutex
	requests []request
}

func (r *reference) seen() []request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]request(nil), r.requests...)
}

func newReference(t *testing.T) *reference {
	t.Helper()
	ref := &reference{release: make(chan struct{})}
	rest := a2asrv.NewRESTHandler(a2asrv.NewHandler(agent{release: ref.release},
		a2asrv.WithCallInterceptors(callers{}),
		a2asrv.WithPushNotifications(push.NewInMemoryStore(),
			push.NewHTTPPushSender(&push.HTTPSenderConfig{AllowPrivateNetworks: true}))))
	ref.url = serve(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(strings.NewReader(string(body)))
		ref.mu.Lock()
		ref.requests = append(ref.requests, request{path: r.Method + " " + r.URL.RequestURI(), version: r.Header.Get("A2A-Version"), body: body})
		ref.mu.Unlock()
		rest.ServeHTTP(w, r)
	})
	ref.card = cardFor(ref.url)
	return ref
}

// ---------- helpers ----------

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

// answer serves one fixed response to every request.
func answer(t *testing.T, status int, body string) string {
	t.Helper()
	return serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
}

func cardJSON(url, binding, version string) string {
	return `{"name":"agent","capabilities":{"pushNotifications":true},"supportedInterfaces":[{"url":"` + url +
		`","protocolBinding":"` + binding + `","protocolVersion":"` + version + `"}]}`
}

func cardFor(url string) *external.Card {
	return &external.Card{Raw: json.RawMessage(cardJSON(url, restBound, "1.0"))}
}

func newTelemetry(t *testing.T) (*telemetry.Telemetry, *tracetest.InMemoryExporter) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(spans), telemetry.WithSampler(sdktrace.AlwaysSample()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.WithoutCancel(t.Context())) })
	return tel, spans
}

type bearer struct {
	name string
	next http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.name)
	return b.next.RoundTrip(r)
}

// as sends the bearer credential name to the agent at url.
func as(name, url string) a2a.Config {
	return a2a.Config{Credential: &a2a.Credential{BaseURL: url, Wrap: func(next http.RoundTripper) http.RoundTripper { return bearer{name, next} }}}
}

// local returns an adapter that may reach the test's servers on loopback. It
// is the shipped one except for its egress policy.
func local(t *testing.T, cfg a2a.Config) (*a2a.Adapter, *tracetest.InMemoryExporter) {
	t.Helper()
	tel, spans := newTelemetry(t)
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := a2a.NewForTest(out, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a, spans
}

func start(mode, messageID string) external.StartRequest {
	return external.StartRequest{RunKey: runKey, MessageID: messageID, RunToken: runToken, Parts: []external.Part{{Text: mode}}}
}

func wantCode(t *testing.T, err error, code external.Code) {
	t.Helper()
	e, ok := errors.AsType[*external.Error](err)
	if !ok || e.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}
