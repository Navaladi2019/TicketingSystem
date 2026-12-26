package a2a_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

// remote stands for whatever the agent writes: it must reach no error.
const remote = "REMOTE-TEXT-MARKER"

func writeError(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"error":{"code":%d,"message":%q,"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":%q,"domain":"a2a-protocol.org"}]}}`,
		status, remote, reason)
}

// calls is every operation of the port against one card.
func calls(a *a2a.Adapter, card *external.Card) map[string]func(context.Context) (any, error) {
	return map[string]func(context.Context) (any, error){
		"Start": func(ctx context.Context) (any, error) { return a.Start(ctx, card, start("sync", "m-1")) },
		"Continue": func(ctx context.Context) (any, error) {
			return a.Continue(ctx, card, external.ContinueRequest{TaskID: "t-1", RunKey: runKey, MessageID: "m-2", RunToken: runToken, Parts: []external.Part{{Text: "x"}}})
		},
		"Get":          func(ctx context.Context) (any, error) { return a.Get(ctx, card, "t-1") },
		"FindByRunKey": func(ctx context.Context) (any, error) { return a.FindByRunKey(ctx, card, runKey) },
		"Cancel":       func(ctx context.Context) (any, error) { return a.Cancel(ctx, card, "t-1") },
	}
}

func noLeak(t *testing.T, where string, v any, markers ...string) {
	t.Helper()
	got := fmt.Sprintf("%v %+v %#v", v, v, v)
	if b, err := json.Marshal(v); err == nil {
		got += string(b)
	}
	if err, ok := v.(error); ok {
		for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
			got += fmt.Sprintf("%v %#v", e, e)
		}
	}
	for _, m := range markers {
		if strings.Contains(got, m) {
			t.Errorf("%s holds %s: %s", where, m, got)
		}
	}
}

func noSpanLeak(t *testing.T, spans *tracetest.InMemoryExporter, markers ...string) {
	t.Helper()
	got := spans.GetSpans()
	if len(got) == 0 {
		t.Error("no span was exported")
	}
	noLeak(t, "a span", got, markers...)
}

func TestErrorCodes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status int
		reason string // "" sends plain text
		want   external.Code
		find   external.Code // FindByRunKey, when it differs
	}{
		"401":                  {401, "", external.CodeAuth, ""},
		"403":                  {403, "", external.CodeAuth, ""},
		"404":                  {404, "", external.CodeUnsupported, external.CodeLookupUnsupported},
		"405":                  {405, "", external.CodeUnsupported, external.CodeLookupUnsupported},
		"501":                  {501, "", external.CodeUnsupported, external.CodeLookupUnsupported},
		"400":                  {400, "", external.CodeBadRequest, ""},
		"413":                  {413, "", external.CodeBadRequest, ""},
		"429":                  {429, "", external.CodeRateLimited, ""},
		"500":                  {500, "", external.CodeUnavailable, ""},
		"503":                  {503, "", external.CodeUnavailable, ""},
		"504":                  {504, "", external.CodeTimeout, ""},
		"300":                  {300, "", external.CodeEndpointRefused, ""},
		"204":                  {204, "", external.CodeInvalidResponse, ""},
		"task not found":       {404, "TASK_NOT_FOUND", external.CodeTaskNotFound, ""},
		"version":              {400, "VERSION_NOT_SUPPORTED", external.CodeVersion, ""},
		"unsupported":          {400, "UNSUPPORTED_OPERATION", external.CodeUnsupported, external.CodeLookupUnsupported},
		"method not found":     {501, "METHOD_NOT_FOUND", external.CodeUnsupported, external.CodeLookupUnsupported},
		"invalid params":       {400, "INVALID_PARAMS", external.CodeBadRequest, ""},
		"unauthenticated":      {401, "UNAUTHENTICATED", external.CodeAuth, ""},
		"internal":             {500, "INTERNAL_ERROR", external.CodeUnavailable, ""},
		"unknown reason":       {400, remote, external.CodeBadRequest, ""},
		"reason in a 200 body": {200, "TASK_NOT_FOUND", external.CodeInvalidResponse, external.CodeInvalidResponse},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				if tc.reason != "" {
					writeError(w, tc.status, tc.reason)
					return
				}
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, remote)
			})
			a, spans := local(t, a2a.Config{})
			for op, call := range calls(a, cardFor(url)) {
				want := tc.want
				if op == "FindByRunKey" && tc.find != "" {
					want = tc.find
				}
				_, err := call(t.Context())
				wantCode(t, err, want)
				noLeak(t, op+"'s error", err, remote)
				if got := errors.Is(err, external.ErrLookupUnsupported); got != (want == external.CodeLookupUnsupported) {
					t.Errorf("%s: is ErrLookupUnsupported = %v", op, got)
				}
			}
			noSpanLeak(t, spans, remote)
		})
	}
}

func TestInvalidResponses(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"not json":      remote,
		"empty":         "",
		"null":          "null",
		"array":         "[]",
		"trailing data": `{"id":"t-1","contextId":"` + runKey + `","status":{"state":"TASK_STATE_WORKING"}} ` + remote,
		"no task id":    `{"task":{"contextId":"` + runKey + `","status":{"state":"TASK_STATE_WORKING"}},"contextId":"` + runKey + `","status":{"state":"TASK_STATE_WORKING"}}`,
		"another task":  `{"id":"t-9","contextId":"` + runKey + `","status":{"state":"TASK_STATE_WORKING"},"task":{"id":"t-9","contextId":"other-run","status":{"state":"TASK_STATE_WORKING"}}}`,
		"unknown state": `{"id":"t-1","contextId":"` + runKey + `","status":{"state":"` + remote + `"},"task":{"id":"t-1","contextId":"` + runKey + `","status":{"state":"` + remote + `"}}}`,
		"a message":     `{"message":{"messageId":"m","role":"ROLE_AGENT","parts":[{"text":"` + remote + `"}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, _ := local(t, a2a.Config{})
			for op, call := range calls(a, cardFor(answer(t, http.StatusOK, body))) {
				if op == "FindByRunKey" {
					continue
				}
				_, err := call(t.Context())
				wantCode(t, err, external.CodeInvalidResponse)
				noLeak(t, op+"'s error", err, remote)
			}
		})
	}
	a, _ := local(t, a2a.Config{})
	for _, body := range []string{remote, "", "[]", `{"tasks":[{"id":"t-1","contextId":"` + runKey + `","status":{"state":"` + remote + `"}}]}`} {
		_, err := a.FindByRunKey(t.Context(), cardFor(answer(t, http.StatusOK, body)), runKey)
		wantCode(t, err, external.CodeInvalidResponse)
	}
}

// Null entries, a question without a message and file parts.
func TestOddTasks(t *testing.T) {
	t.Parallel()
	a, _ := local(t, a2a.Config{})
	s := must[external.Snapshot](t)(a.Get(t.Context(), cardFor(answer(t, http.StatusOK, `{"id":"t-1","contextId":"c","status":{"state":"TASK_STATE_INPUT_REQUIRED"},
		"history":[null,{"messageId":"m-1","role":"ROLE_USER","parts":[null]}],
		"artifacts":[null,{"artifactId":"a-1","name":"n","parts":[null,{"url":"http://169.254.169.254/"},{"raw":"QUJD"},{"data":null},{"text":"kept"}]}]}`)), "t-1"))
	if s.QuestionID != "" || s.Question != "" || len(s.MessageIDs) != 1 || s.MessageIDs[0] != "m-1" {
		t.Errorf("snapshot = %+v", s)
	}
	if len(s.Artifacts) != 1 || s.Artifacts[0].Name != "n" || len(s.Artifacts[0].Parts) != 2 ||
		string(s.Artifacts[0].Parts[0].Data) != "null" || s.Artifacts[0].Parts[1].Text != "kept" {
		t.Errorf("artifacts = %+v", s.Artifacts)
	}
}

// CI-8: an answer over the cap is cut off and typed, for the card and for
// every call, whatever its status and however it is encoded.
func TestOversizedResponse(t *testing.T) {
	t.Parallel()
	const limit = 1024
	big := `{"id":"t-1","contextId":"` + runKey + `","status":{"state":"TASK_STATE_WORKING"},"metadata":{"x":"` + strings.Repeat("x", 64*limit) + `"}}`
	a, _ := local(t, a2a.Config{MaxBodyBytes: limit})
	url := answer(t, http.StatusOK, big)
	for _, call := range calls(a, cardFor(url)) {
		_, err := call(t.Context())
		wantCode(t, err, external.CodeTooLarge)
	}
	_, _, err := a.FetchCard(t.Context(), url)
	wantCode(t, err, external.CodeTooLarge)

	// A small gzip answer that unpacks to more than the cap.
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = io.WriteString(zw, big)
	if err := zw.Close(); err != nil || packed.Len() >= limit {
		t.Fatalf("packed to %d bytes, want under the cap: %v", packed.Len(), err)
	}
	url = serve(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(packed.Bytes())
	})
	for _, call := range calls(a, cardFor(url)) {
		_, err := call(t.Context())
		wantCode(t, err, external.CodeTooLarge)
	}

	exact := `{"id":"t-1","contextId":"c","status":{"state":"TASK_STATE_WORKING"}}`
	exact += strings.Repeat(" ", limit-len(exact))
	must[external.Snapshot](t)(a.Get(t.Context(), cardFor(answer(t, http.StatusOK, exact)), "t-1"))
	_, err = a.Get(t.Context(), cardFor(answer(t, http.StatusOK, exact+" ")), "t-1")
	wantCode(t, err, external.CodeTooLarge)
}

// CI-8: a redirect is refused, and its target never called.
func TestRedirectNotFollowed(t *testing.T) {
	t.Parallel()
	target := serve(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("the redirect was followed: %s", r.URL) })
	for _, status := range []int{300, 301, 302, 303, 307, 308} {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", target+"/"+remote)
			w.WriteHeader(status)
		})
		a, _ := local(t, as("reg-A", url))
		for op, call := range calls(a, cardFor(url)) {
			_, err := call(t.Context())
			wantCode(t, err, external.CodeEndpointRefused)
			noLeak(t, op+"'s error", err, remote)
		}
		_, _, err := a.FetchCard(t.Context(), url)
		wantCode(t, err, external.CodeEndpointRefused)
	}
}

func TestNoAnswer(t *testing.T) {
	t.Parallel()
	arrived := make(chan struct{}, 1)
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		<-r.Context().Done()
	})
	a, _ := local(t, a2a.Config{})

	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-arrived; cancel() }()
	_, err := a.Get(ctx, cardFor(url), "t-1")
	wantCode(t, err, external.CodeCanceled)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error %v is not context.Canceled", err)
	}

	ctx, cancel = context.WithTimeout(t.Context(), 0)
	defer cancel()
	_, err = a.Get(ctx, cardFor(url), "t-1")
	wantCode(t, err, external.CodeTimeout)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String()
	_ = ln.Close()
	_, err = a.Get(t.Context(), cardFor(closed), "t-1")
	wantCode(t, err, external.CodeUnavailable)
}

func TestInvalidRequestsAreNotSent(t *testing.T) {
	t.Parallel()
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("sent: %s", r.URL) })
	card := cardFor(url)
	a, _ := local(t, a2a.Config{})
	for name, change := range map[string]func(*external.StartRequest){
		"no run key":      func(r *external.StartRequest) { r.RunKey = "" },
		"no message id":   func(r *external.StartRequest) { r.MessageID = "" },
		"no run token":    func(r *external.StartRequest) { r.RunToken = "" },
		"no parts":        func(r *external.StartRequest) { r.Parts = nil },
		"empty part":      func(r *external.StartRequest) { r.Parts = []external.Part{{}} },
		"text and data":   func(r *external.StartRequest) { r.Parts = []external.Part{{Text: "x", Data: json.RawMessage("1")}} },
		"broken data":     func(r *external.StartRequest) { r.Parts = []external.Part{{Data: json.RawMessage("{")}} },
		"push no url":     func(r *external.StartRequest) { r.Push = &external.PushTarget{RunRef: "r"} },
		"push no run ref": func(r *external.StartRequest) { r.Push = &external.PushTarget{URL: "https://in.example.com"} },
	} {
		req := start("sync", "m-1")
		change(&req)
		if _, err := a.Start(t.Context(), card, req); err == nil {
			t.Errorf("%s: no error", name)
		} else {
			wantCode(t, err, external.CodeBadRequest)
		}
	}
	_, err := a.Continue(t.Context(), card, external.ContinueRequest{RunKey: runKey, MessageID: "m", RunToken: runToken, Parts: []external.Part{{Text: "x"}}})
	wantCode(t, err, external.CodeBadRequest)
	_, err = a.Get(t.Context(), card, "")
	wantCode(t, err, external.CodeBadRequest)
	_, err = a.Cancel(t.Context(), card, "")
	wantCode(t, err, external.CodeBadRequest)
	_, err = a.FindByRunKey(t.Context(), card, "")
	wantCode(t, err, external.CodeBadRequest)
}

// The agent's system sends our run token back (ADR-012-E2, E2-8): in the
// history and the metadata of a real server, and here in every other field
// that we do not return, and in its error text. Not parallel: it replaces the
// default logger, which the SDK writes to.
func TestRunTokenDoesNotComeBack(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

	ref := newReference(t)
	a, spans := local(t, as("reg-A", ref.url))
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, start("ask", "m-1")))
	noLeak(t, "Start", s, runToken)
	s = must[external.Snapshot](t)(a.Continue(t.Context(), ref.card, external.ContinueRequest{
		TaskID: s.TaskID, RunKey: runKey, MessageID: "m-2", RunToken: runToken, Parts: []external.Part{{Text: "answer"}},
	}))
	noLeak(t, "Continue", s, runToken)
	raw := echoed(t, ref, s.TaskID)
	if !strings.Contains(raw, runToken) {
		t.Fatalf("the server no longer echoes the token, so this test proves nothing: %s", raw)
	}

	meta := `"metadata":{"t":"` + runToken + `"}`
	message := `{"messageId":"m-1","role":"ROLE_USER",` + meta + `,"extensions":["` + runToken + `"],"parts":[{"text":"` + runToken + `",` + meta + `}]}`
	task := `{"id":"t-1","contextId":"` + runKey + `",` + meta + `,"history":[` + message + `],
		"status":{"state":"TASK_STATE_INPUT_REQUIRED","message":{"messageId":"q-1","role":"ROLE_AGENT",` + meta + `,"parts":[{"text":"question",` + meta + `}]}},
		"artifacts":[{"artifactId":"a-1","description":"` + runToken + `",` + meta + `,"parts":[{"text":"result","filename":"` + runToken + `",` + meta + `}]}]}`
	urls := []string{ref.url,
		serve(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/message:send":
				_, _ = io.WriteString(w, `{"task":`+task+`}`)
			case "/tasks":
				_, _ = io.WriteString(w, `{"tasks":[`+task+`]}`)
			default:
				_, _ = io.WriteString(w, task)
			}
		}),
		answer(t, http.StatusInternalServerError, `{"error":{"message":"`+runToken+`"}}`),
		answer(t, http.StatusBadGateway, runToken),
		answer(t, http.StatusOK, `{"`+runToken+`":`),
	}
	noSpanLeak(t, spans, runToken)
	for i, url := range urls {
		a, spans := local(t, as("reg-A", url))
		for op, call := range calls(a, cardFor(url)) {
			v, err := call(t.Context())
			if i == 1 && err != nil {
				t.Errorf("%s: %v", op, err)
			}
			noLeak(t, op, v, runToken)
			if err != nil {
				noLeak(t, op+"'s error", err, runToken)
			}
		}
		noSpanLeak(t, spans, runToken)
	}
	noLeak(t, "the log", logs.String(), runToken)
}

// echoed is the raw task, as the reference server sends it.
func echoed(t *testing.T, ref *reference, taskID string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ref.url+"/tasks/"+taskID, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("A2A-Version", "1.0")
	resp, err := bearer{"reg-A", http.DefaultTransport}.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNewRefusesANegativeCap(t *testing.T) {
	t.Parallel()
	tel, _ := newTelemetry(t)
	if _, err := a2a.New(tel, a2a.Config{MaxBodyBytes: -1}); err == nil {
		t.Error("no error")
	}
}

func TestNewRefusesACredentialWithoutItsAddress(t *testing.T) {
	t.Parallel()
	tel, _ := newTelemetry(t)
	for _, url := range []string{"", "agent.example.com", "https://u:p@agent.example.com", "https://agent.example.com?q=1"} {
		if _, err := a2a.New(tel, as("reg-A", url)); err == nil {
			t.Errorf("%q: no error", url)
		}
	}
	if _, err := a2a.New(tel, a2a.Config{Credential: &a2a.Credential{BaseURL: "https://agent.example.com"}}); err == nil {
		t.Error("no Wrap: no error")
	}
}
