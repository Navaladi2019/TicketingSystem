package openaicompat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/contracttest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// secret stands for whatever a provider writes: it must reach no error or span.
const secret = "PROVIDER-SECRET-TEXT"

func adapter(t *testing.T) (*openaicompat.Adapter, *tracetest.InMemoryExporter) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	tel, err := telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(spans), telemetry.WithSampler(sdktrace.AlwaysSample()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.WithoutCancel(t.Context())) })
	a, err := openaicompat.New(tel)
	if err != nil {
		t.Fatal(err)
	}
	return a, spans
}

func request(origin model.Origin, baseURL string) model.ChatRequest {
	return model.ChatRequest{
		Model:    model.ModelRef{Origin: origin, BaseURL: baseURL, Name: "contract"},
		Messages: []model.Message{{Role: model.RoleUser, Text: "hello"}},
	}
}

func serve(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func wantCode(t *testing.T, err error, code model.ErrorCode) {
	t.Helper()
	pe, ok := errors.AsType[*model.ProviderError](err)
	if !ok || pe.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func noSecret(t *testing.T, err error, spans *tracetest.InMemoryExporter) {
	t.Helper()
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(fmt.Sprintf("%v %#v", e, e), secret) {
			t.Errorf("provider text in the error: %v", e)
		}
	}
	got := spans.GetSpans()
	if len(got) == 0 {
		t.Error("no span was exported")
	}
	if strings.Contains(fmt.Sprintf("%+v", got), secret) {
		t.Errorf("provider text in a span: %+v", got)
	}
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, func(t *testing.T, steps ...fake.Step) (model.Provider, model.ModelRef) {
		f := fake.NewServer(steps...)
		srv := httptest.NewServer(f)
		t.Cleanup(func() {
			srv.Close()
			if r := f.Report(); r.Remaining != 0 || len(r.Unexpected) != 0 {
				t.Errorf("fake model: %+v", r)
			}
		})
		a, _ := adapter(t)
		return a, model.ModelRef{Origin: model.OriginInstallation, BaseURL: srv.URL + "/v1", Name: "contract"}
	})
}

// The bytes on the wire, checked without the fake, which the adapter's own
// author wrote.
func TestRequestOnTheWire(t *testing.T) {
	t.Parallel()
	var path, contentType string
	var body map[string]any
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		path, contentType = r.Method+" "+r.URL.Path, r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}]}`)
	})
	a, _ := adapter(t)
	req := request(model.OriginInstallation, url+"/")
	req.Messages = append(req.Messages,
		model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "t", Arguments: json.RawMessage(`{"a":1}`)}}},
		model.Message{Role: model.RoleTool, ToolCallID: "c1", Text: "ok"})
	req.Tools = []model.ToolSpec{{Name: "t", Description: "d", Parameters: json.RawMessage(`{"type":"object"}`)}}
	req.OutputSchema = json.RawMessage(`{"type":"object"}`)
	if _, err := a.Chat(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	if path != "POST /v1/chat/completions" || contentType != "application/json" {
		t.Errorf("sent %q as %q", path, contentType)
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(`{
		"model":"contract","max_tokens":4096,
		"messages":[
			{"role":"user","content":"hello"},
			{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"t","arguments":"{\"a\":1}"}}]},
			{"role":"tool","content":"ok","tool_call_id":"c1"}],
		"tools":[{"type":"function","function":{"name":"t","description":"d","parameters":{"type":"object"}}}],
		"response_format":{"type":"json_schema","json_schema":{"name":"output","strict":false,"schema":{"type":"object"}}}
	}`), &want); err != nil {
		t.Fatal(err)
	}
	if g, w := fmt.Sprint(body), fmt.Sprint(want); g != w {
		t.Errorf("body =\n%s\nwant\n%s", g, w)
	}
}

// extra_content is kept when it is an object. Anything else is no reason to
// fail the call.
func TestProviderDataDecoded(t *testing.T) {
	t.Parallel()
	for extra, want := range map[string]string{
		``:                               "",
		`"extra_content":null,`:          "",
		`"extra_content":"x",`:           "",
		`"extra_content":[{"a":1}],`:     "",
		`"extra_content":7,`:             "",
		`"extra_content":{"a":{"b":1}},`: `{"a":{"b":1}}`,
	} {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"tool_calls":[{"id":"1",`+extra+`"function":{"name":"t","arguments":"{}"}}]}}]}`)
		})
		a, _ := adapter(t)
		got, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
		if err != nil || len(got.ToolCalls) != 1 {
			t.Errorf("%s: %+v, %v; want one call", extra, got, err)
			continue
		}
		if d := got.ToolCalls[0].ProviderData; string(d) != want || (want == "") != (d == nil) {
			t.Errorf("%s: provider data = %q, want %q", extra, d, want)
		}
	}
}

// Without an object to send, the request has no extra_content at all, so a
// server that does not know the field sees no change.
func TestProviderDataOnTheWire(t *testing.T) {
	t.Parallel()
	for data, want := range map[string]string{
		"":            `{"function":{"arguments":"{}","name":"t"},"id":"c1","type":"function"}`,
		"null":        `{"function":{"arguments":"{}","name":"t"},"id":"c1","type":"function"}`,
		`{ "a" : 1 }`: `{"extra_content":{"a":1},"function":{"arguments":"{}","name":"t"},"id":"c1","type":"function"}`,
	} {
		var body struct {
			Messages []struct {
				ToolCalls []any `json:"tool_calls"`
			} `json:"messages"`
		}
		url := serve(t, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
		})
		a, _ := adapter(t)
		req := request(model.OriginInstallation, url)
		req.Messages = append(req.Messages,
			model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(data)}}},
			model.Message{Role: model.RoleTool, ToolCallID: "c1", Text: "ok"})
		if _, err := a.Chat(t.Context(), req); err != nil {
			t.Errorf("%q: %v", data, err)
			continue
		}
		if got, _ := json.Marshal(body.Messages[1].ToolCalls[0]); string(got) != want {
			t.Errorf("%q: sent %s, want %s", data, got, want)
		}
	}
}

func TestStatusMapping(t *testing.T) {
	t.Parallel()
	for status, c := range map[int]struct {
		code  model.ErrorCode
		retry bool
	}{
		300: {model.CodeBadRequest, false}, 304: {model.CodeBadRequest, false},
		400: {model.CodeBadRequest, false}, 401: {model.CodeAuth, false}, 403: {model.CodeAuth, false},
		404: {model.CodeBadRequest, false}, 408: {model.CodeBadRequest, false},
		413: {model.CodeTooLarge, false}, 422: {model.CodeBadRequest, false}, 429: {model.CodeRateLimited, false},
		500: {model.CodeUpstream, true}, 503: {model.CodeUpstream, true}, 504: {model.CodeTimeout, true},
	} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-Error", secret)
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"message":"`+secret+`"}}`)
			})
			a, spans := adapter(t)
			_, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
			wantCode(t, err, c.code)
			if pe, _ := errors.AsType[*model.ProviderError](err); pe.Retryable() != c.retry {
				t.Errorf("Retryable = %v, want %v", pe.Retryable(), c.retry)
			}
			noSecret(t, err, spans)
		})
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	t.Parallel()
	for _, status := range []int{300, 301, 302, 303, 307, 308} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			followed := false
			target := serve(t, func(http.ResponseWriter, *http.Request) { followed = true })
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", target+"/"+secret)
				w.WriteHeader(status)
			})
			a, spans := adapter(t)
			_, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
			wantCode(t, err, model.CodeBadRequest)
			if !errors.Is(err, model.ErrEndpointRefused) {
				t.Errorf("error = %v, want ErrEndpointRefused", err)
			}
			if followed {
				t.Error("the redirect was followed")
			}
			noSecret(t, err, spans)
		})
	}
}

func TestBadResponses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body string
		want model.ErrorCode
	}{
		"not JSON":       {secret, model.CodeUpstream},
		"empty":          {"", model.CodeUpstream},
		"no choice":      {`{"error":"` + secret + `"}`, model.CodeUpstream},
		"trailing data":  {`{"choices":[{"message":{"content":"x"}}]}` + secret, model.CodeUpstream},
		"wrong type":     {`{"choices":"` + secret + `"}`, model.CodeUpstream},
		"arguments":      {`{"choices":[{"message":{"tool_calls":[{"id":"1","function":{"name":"t","arguments":"` + secret + `"}}]}}]}`, model.CodeSchema},
		"provider data":  {`{"choices":[{"message":{"tool_calls":[{"id":"1","extra_content":{"s":"` + secret + `"},"function":{"name":"t","arguments":"["}}]}}]}`, model.CodeSchema},
		"negative usage": {`{"choices":[{"message":{"content":"x"}}],"usage":{"prompt_tokens":-5,"completion_tokens":1}}`, model.CodeUpstream},
		"absurd usage":   {`{"choices":[{"message":{"content":"x"}}],"usage":{"prompt_tokens":1,"completion_tokens":9000000000000000000}}`, model.CodeUpstream},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.body) })
			a, spans := adapter(t)
			_, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
			wantCode(t, err, c.want)
			noSecret(t, err, spans)
		})
	}
}

// net/http quotes a malformed status line in its error.
func TestMalformedHTTPLeaksNothing(t *testing.T) {
	t.Parallel()
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		_, _ = c.Read(make([]byte, 4096))
		_, _ = io.WriteString(c, secret+"\r\n\r\n")
	}()
	a, spans := adapter(t)
	_, err = a.Chat(t.Context(), request(model.OriginInstallation, "http://"+l.Addr().String()))
	wantCode(t, err, model.CodeUpstream)
	noSecret(t, err, spans)
}

func TestFinishReasons(t *testing.T) {
	t.Parallel()
	for wire, want := range map[string]model.FinishReason{
		"stop": model.FinishStop, "length": model.FinishLength,
		"content_filter": model.FinishContentFilter, "eos_token": model.FinishOther, "": model.FinishOther,
	} {
		url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"x"},"finish_reason":"`+wire+`"}]}`)
		})
		a, _ := adapter(t)
		got, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
		if err != nil || got.Finish != want {
			t.Errorf("%q: finish = %q, %v; want %q", wire, got.Finish, err, want)
		}
	}
}

func TestResponseCap(t *testing.T) {
	t.Parallel()
	const head, tail = `{"choices":[{"message":{"content":"`, `"}}]}`
	for name, c := range map[string]struct {
		size int
		want model.ErrorCode
	}{
		"at the cap": {model.MaxResponseBytes, ""},
		"over":       {model.MaxResponseBytes + 1, model.CodeTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			url := serve(t, func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, head+strings.Repeat("x", c.size-len(head)-len(tail))+tail)
			})
			a, _ := adapter(t)
			_, err := a.Chat(t.Context(), request(model.OriginInstallation, url))
			if c.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, c.want)
		})
	}
}

// Cancelling ends the call and closes the connection, before the headers and
// in the middle of the body.
func TestCancellationStopsTheCall(t *testing.T) {
	t.Parallel()
	for _, midBody := range []bool{false, true} {
		t.Run(fmt.Sprintf("midBody=%v", midBody), func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stopped := make(chan struct{})
			url := serve(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if midBody {
					_, _ = io.WriteString(w, `{"choices":[`)
					_ = http.NewResponseController(w).Flush()
				}
				cancel()
				<-r.Context().Done()
				close(stopped)
			})
			a, _ := adapter(t)
			_, err := a.Chat(ctx, request(model.OriginInstallation, url))
			wantCode(t, err, model.CodeTimeout)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("error = %v, want context.Canceled", err)
			}
			select {
			case <-stopped:
			case <-time.After(10 * time.Second):
				t.Error("the HTTP call is still running")
			}
		})
	}
}

func TestDeadline(t *testing.T) {
	t.Parallel()
	url := serve(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	a, _ := adapter(t)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := a.Chat(ctx, request(model.OriginInstallation, url))
	wantCode(t, err, model.CodeTimeout)
	if pe, _ := errors.AsType[*model.ProviderError](err); !pe.Retryable() {
		t.Error("a timeout is not retryable")
	}
}

// Not parallel: the port freed by Close could go to another test's server.
func TestUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	a, _ := adapter(t)
	_, err := a.Chat(t.Context(), request(model.OriginInstallation, srv.URL))
	wantCode(t, err, model.CodeUpstream)
}

func TestBadBaseURL(t *testing.T) {
	t.Parallel()
	a, _ := adapter(t)
	for _, u := range []string{
		"", "::", "models.example.com/v1", "ftp://models.example.com", "https://",
		"https://user:pw@models.example.com/v1", "https://models.example.com/v1?key=x", "https://models.example.com/v1#x",
	} {
		_, err := a.Chat(t.Context(), request(model.OriginInstallation, u))
		if pe, ok := errors.AsType[*model.ProviderError](err); !ok || pe.Code != model.CodeBadRequest {
			t.Errorf("%q: error = %v, want bad_request", u, err)
		}
	}
}

// rawTelemetry records spans as the adapter sets them, before the platform's
// export filter.
func rawTelemetry() (*telemetry.Telemetry, *tracetest.InMemoryExporter) {
	spans := tracetest.NewInMemoryExporter()
	return &telemetry.Telemetry{
		TracerProvider: sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans)),
		MeterProvider:  metricnoop.NewMeterProvider(),
		Propagator:     propagation.TraceContext{},
	}, spans
}

func TestSpan(t *testing.T) {
	t.Parallel()
	f := httptest.NewServer(fake.NewServer(
		fake.Step{Reply: fake.Reply{Text: secret, InputTokens: 12, OutputTokens: 3}},
		fake.Step{Reply: fake.Reply{Error: model.CodeRateLimited}},
	))
	t.Cleanup(f.Close)
	tel, spans := rawTelemetry()
	a, err := openaicompat.New(tel)
	if err != nil {
		t.Fatal(err)
	}
	call := func() (tracetest.SpanStub, map[attribute.Key]attribute.Value) {
		t.Helper()
		spans.Reset()
		req := request(model.OriginInstallation, f.URL+"/v1")
		req.Messages[0].Text = secret
		_, _ = a.Chat(t.Context(), req)
		all := spans.GetSpans()
		if strings.Contains(fmt.Sprintf("%+v", all), secret) {
			t.Error("prompt or answer text in a span")
		}
		i := slices.IndexFunc(all, func(s tracetest.SpanStub) bool { return s.Name == "ai.model.chat" })
		if i < 0 {
			t.Fatal("no ai.model.chat span")
		}
		attrs := map[attribute.Key]attribute.Value{}
		for _, kv := range all[i].Attributes {
			attrs[kv.Key] = kv.Value
		}
		return all[i], attrs
	}

	span, attrs := call()
	want := map[attribute.Key]attribute.Value{
		"gen_ai.request.model":       attribute.StringValue("contract"),
		"gen_ai.usage.input_tokens":  attribute.Int64Value(12),
		"gen_ai.usage.output_tokens": attribute.Int64Value(3),
	}
	if !maps.Equal(attrs, want) || span.Status.Code != codes.Unset {
		t.Errorf("successful call: attributes %v, status %v; want %v and no status", attrs, span.Status, want)
	}
	if !span.EndTime.After(span.StartTime) {
		t.Error("the span has no duration")
	}

	span, attrs = call()
	if got := attrs["error.type"].AsString(); got != "rate_limited" || span.Status.Code != codes.Error {
		t.Errorf("failed call: error.type %q, status %v", got, span.Status)
	}
}

// A tenant types its model's name, which may be a pasted key or an email in
// the shape of a name, so a tenant's span never holds it. An operator's does.
func TestSpanModelName(t *testing.T) {
	t.Parallel()
	const name = "sk-ant-api03-pasted-key"
	for origin, want := range map[model.Origin]string{
		model.OriginInstallation: name, model.OriginTenant: "_OTHER", "": "_OTHER",
	} {
		a, spans := adapter(t)
		tel, raw := rawTelemetry()
		rawAdapter, err := openaicompat.New(tel)
		if err != nil {
			t.Fatal(err)
		}
		req := request(origin, "https://127.0.0.1:1/v1")
		req.Model.Name = name
		_, _ = a.Chat(t.Context(), req)
		_, _ = rawAdapter.Chat(t.Context(), req)
		for _, got := range []tracetest.SpanStubs{spans.GetSpans(), raw.GetSpans()} {
			i := slices.IndexFunc(got, func(s tracetest.SpanStub) bool { return s.Name == "ai.model.chat" })
			if i < 0 {
				t.Fatalf("origin %q: no ai.model.chat span", origin)
			}
			if !slices.Contains(got[i].Attributes, attribute.String("gen_ai.request.model", want)) {
				t.Errorf("origin %q: attributes %v, want model %q", origin, got[i].Attributes, want)
			}
			if want != name && strings.Contains(fmt.Sprintf("%+v", got), name) {
				t.Errorf("origin %q: the name is in a span", origin)
			}
		}
	}
}
