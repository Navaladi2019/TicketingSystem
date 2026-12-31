//go:build spike

package openaicompat_test

// SP-1 (TICK-1342, RFC-030 §10): the adapter against a real local server.
//
//	SPIKE_MODEL_URL=http://127.0.0.1:11434/v1 SPIKE_MODEL_NAME=<model> \
//	  go test -tags spike -run TestSP1 -count=1 -v -timeout 60m ./internal/ai/model/openaicompat/
//
// SPIKE_MODEL_KEY is an API key for a hosted server. The proxy sends it, never
// the adapter, and no log line holds it. SPIKE_PAUSE_MS waits before each call,
// for a server with a rate limit. SPIKE_MAX_CALLS skips the rest of
// TestSP1_02, whose length depends on the model, after that many calls.
//
// Without SPIKE_MODEL_URL it runs against the stub in spike_stub_test.go, which
// proves the harness and nothing about a real server. A broken C2 rule fails a
// test. What the model or the server does is logged on a line with "SP1|".

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
)

// exchange is one request as the server answered it.
type exchange struct {
	status int
	body   []byte
	took   time.Duration
}

func (e exchange) usage() (in, out int64) {
	var b struct {
		Usage struct {
			In  int64 `json:"prompt_tokens"`
			Out int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(e.body, &b)
	return b.Usage.In, b.Usage.Out
}

// finish is the finish_reason on the wire, which a failed call does not return.
func (e exchange) finish() string {
	var b struct {
		Choices []struct {
			Reason string `json:"finish_reason"`
		} `json:"choices"`
	}
	if json.Unmarshal(e.body, &b) != nil || len(b.Choices) == 0 {
		return "none"
	}
	return b.Choices[0].Reason
}

// unreported is the tokens in the server's total that are in neither count,
// such as thinking tokens.
func (e exchange) unreported() int64 {
	var b struct {
		Usage struct {
			Total int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(e.body, &b)
	in, out := e.usage()
	return max(0, b.Usage.Total-in-out)
}

func (e exchange) errorText() string {
	var b struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	body := bytes.TrimSpace(e.body)
	if bytes.HasPrefix(body, []byte("[")) { // Gemini wraps its errors in a list
		body = bytes.TrimSuffix(bytes.TrimPrefix(body, []byte("[")), []byte("]"))
	}
	_ = json.Unmarshal(body, &b)
	return cmp.Or(b.Error.Message, string(body))
}

// rig is the adapter, a recording proxy, and the server behind it.
type rig struct {
	t       *testing.T
	adapter *openaicompat.Adapter
	spans   *tracetest.InMemoryExporter
	base    string // the server's API root
	name    string
	key     string
	stub    bool
	proxy   string

	// edit changes the request the adapter wrote; reply changes the answer.
	edit  func(body map[string]any)
	reply func(e exchange) (int, []byte)
	// calls, when set, counts the calls against SPIKE_MAX_CALLS.
	calls *atomic.Int64
	// sent receives a value when a request goes to the server.
	sent chan struct{}

	mu     sync.Mutex
	last   exchange
	bodies [][]byte // every request, as the server got it
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, base: os.Getenv("SPIKE_MODEL_URL"), name: os.Getenv("SPIKE_MODEL_NAME"), key: os.Getenv("SPIKE_MODEL_KEY"), sent: make(chan struct{}, 2)}
	if r.base == "" {
		srv := httptest.NewServer(newStub())
		t.Cleanup(srv.Close)
		r.base, r.name, r.key, r.stub = srv.URL+"/v1", stubModel, stubKey, true
	}
	r.base = strings.TrimSuffix(r.base, "/")
	r.adapter, r.spans = adapter(t)
	r.proxy = serve(t, r.forward)
	return r
}

func (r *rig) forward(w http.ResponseWriter, in *http.Request) {
	payload, err := io.ReadAll(in.Body)
	if err != nil {
		return
	}
	if r.edit != nil {
		var body map[string]any
		if err := json.Unmarshal(payload, &body); err != nil {
			r.t.Errorf("the adapter sent no JSON: %v", err)
			return
		}
		r.edit(body)
		payload, _ = json.Marshal(body)
	}
	r.mu.Lock()
	r.bodies = append(r.bodies, payload)
	r.mu.Unlock()
	// The adapter hanging up ends in.Context(), which hangs up on the server.
	out, err := http.NewRequestWithContext(in.Context(), http.MethodPost, r.base+strings.TrimPrefix(in.URL.Path, "/v1"), bytes.NewReader(payload))
	if err != nil {
		r.t.Error(err)
		return
	}
	out.Header = in.Header.Clone()
	out.Header.Del("Accept-Encoding") // so that the client decompresses the answer
	if r.key != "" {
		out.Header.Set("Authorization", "Bearer "+r.key)
	}
	start := time.Now()
	select {
	case r.sent <- struct{}{}:
	default: // only the cancel probe reads it
	}
	resp, err := http.DefaultClient.Do(out)
	if err != nil {
		if in.Context().Err() == nil {
			r.t.Errorf("the server is unreachable: %v", err)
		}
		return
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return
	}
	e := exchange{resp.StatusCode, body, time.Since(start)}
	r.mu.Lock()
	r.last = e
	r.mu.Unlock()
	status := e.status
	if r.reply != nil {
		status, body = r.reply(e)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (r *rig) requests() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]map[string]any, len(r.bodies))
	for i, b := range r.bodies {
		if err := json.Unmarshal(b, &out[i]); err != nil {
			r.t.Error(err)
		}
	}
	return out
}

func (r *rig) lastExchange() exchange {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.last
}

func (r *rig) request(prompt string, maxTokens int) model.ChatRequest {
	return model.ChatRequest{
		Model:           model.ModelRef{Origin: model.OriginInstallation, BaseURL: r.proxy, Name: r.name, Price: &model.Price{Input: 1_000_000, Output: 1_000_000}},
		Messages:        []model.Message{{Role: model.RoleUser, Text: prompt}},
		MaxOutputTokens: maxTokens,
	}
}

// chat sends req and checks that the usage is the one the server reported.
func (r *rig) chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	r.t.Helper()
	if limit := os.Getenv("SPIKE_MAX_CALLS"); r.calls != nil && limit != "" && r.calls.Add(1) > int64(envInt(r.t, "SPIKE_MAX_CALLS", 1)) {
		r.t.Skipf("SPIKE_MAX_CALLS=%s is used up", limit)
	}
	r.mu.Lock()
	r.last = exchange{}
	r.mu.Unlock()
	if ms := os.Getenv("SPIKE_PAUSE_MS"); ms != "" {
		time.Sleep(time.Duration(envInt(r.t, "SPIKE_PAUSE_MS", 1)) * time.Millisecond)
	}
	resp, err := r.adapter.Chat(ctx, req)
	if e := r.lastExchange(); e.status == http.StatusOK && r.reply == nil {
		in, out := e.usage()
		n := e.unreported()
		if in > 0 {
			out += n // the provider bills them as output
		}
		if n > 0 {
			r.log("usage", "the server's total holds %d tokens that are in neither count (in=%d out=%d); the adapter reports in=%d out=%d", n, in, out-n, resp.Usage.InputTokens, resp.Usage.OutputTokens)
		}
		if in == 0 || out == 0 {
			r.log("usage", "the server reported in=%d out=%d; the adapter estimated in=%d out=%d", in, out, resp.Usage.InputTokens, resp.Usage.OutputTokens)
			if !resp.Usage.Estimated {
				r.t.Error("a missing token count is not marked Estimated")
			}
		} else if u := resp.Usage; u.InputTokens != in || u.OutputTokens != out || u.Estimated {
			r.t.Errorf("usage = %+v, the server reported in=%d out=%d", u, in, out)
		}
	}
	return resp, err
}

// mustChat is chat for a call that has to succeed.
func (r *rig) mustChat(req model.ChatRequest) model.ChatResponse {
	r.t.Helper()
	resp, err := r.chat(r.t.Context(), req)
	if err != nil {
		e := r.lastExchange()
		r.t.Fatalf("%v; the server answered %d %s", err, e.status, clip(string(e.body)))
	}
	return resp
}

func (r *rig) log(item, format string, args ...any) {
	r.t.Helper()
	target := "real"
	if r.stub {
		target = "STUB"
	}
	line := fmt.Sprintf(format, args...)
	if r.key != "" {
		line = strings.ReplaceAll(line, r.key, "[key]")
	}
	r.t.Logf("SP1| %s | %s | %s", target, item, line)
}

// noProviderText checks that text is in no error of err's chain and no span.
func (r *rig) noProviderText(err error, text string) {
	r.t.Helper()
	if text == "" {
		r.t.Error("the server sent no error text, so there is nothing to look for")
		return
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		if strings.Contains(fmt.Sprintf("%v %#v", e, e), text) {
			r.t.Errorf("provider text in the error: %v", e)
		}
	}
	if spans := r.spans.GetSpans(); len(spans) == 0 || strings.Contains(fmt.Sprintf("%+v", spans), text) {
		r.t.Errorf("no span, or provider text in one: %+v", spans)
	}
}

var signature = regexp.MustCompile(`("thought_signature":\s*")[^"]*`)

func clip(s string) string {
	s = signature.ReplaceAllString(s, "${1}...")
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return strconv.Quote(s)
}

func envInt(t *testing.T, name string, fallback int) int {
	t.Helper()
	v := os.Getenv(name)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		t.Fatalf("%s = %q, want a positive number", name, v)
	}
	return n
}

// runs is how often a probe that depends on the model's choices is repeated.
func runs(t *testing.T) int { return envInt(t, "SPIKE_RUNS", 5) }

func TestSP1_00_Server(t *testing.T) {
	r := newRig(t)
	root := strings.TrimSuffix(r.base, "/v1")
	for _, url := range []string{root + "/api/version", root + "/version", r.base + "/models"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		if err != nil {
			t.Fatal(err)
		}
		if r.key != "" && strings.HasPrefix(url, r.base) {
			req.Header.Set("Authorization", "Bearer "+r.key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		r.log("server", "%s: %d %s", strings.TrimPrefix(url, root), resp.StatusCode, clip(string(body)))
	}
}

func TestSP1_01_TextAndUsage(t *testing.T) {
	r := newRig(t)
	resp := r.mustChat(r.request("What is the capital of France? One word.", 256))
	if resp.Message.Text == "" || resp.Finish != model.FinishStop {
		t.Errorf("response = %+v, want text and stop", resp)
	}
	r.log("text", "%s, finish %s, usage %+v, %s", clip(resp.Message.Text), resp.Finish, resp.Usage, r.lastExchange().took)
}

const (
	triageSchema = `{"type":"object","additionalProperties":false,"required":["priority","category"],
		"properties":{"priority":{"enum":["P1","P2","P3","P4"]},"category":{"enum":["hardware","software","access"]}}}`
	// wideSchema uses what OpenAI's strict mode refuses: an optional property,
	// open additionalProperties, and patterns and lengths.
	wideSchema = `{"type":"object","required":["title","tags"],
		"properties":{"title":{"type":"string","maxLength":20},
		"tags":{"type":"array","minItems":3,"maxItems":3,"items":{"type":"string","pattern":"^[a-z]{3,8}$"}},
		"due":{"type":"string","format":"date"}}}`
)

func ticketTools() []model.ToolSpec {
	return []model.ToolSpec{
		{Name: "get_ticket", Description: "Reads one ticket by its key", Parameters: json.RawMessage(`{"type":"object","required":["key"],"properties":{"key":{"type":"string"}}}`)},
		{Name: "list_queues", Description: "Lists the names of all queues"},
	}
}

const maxTurns = 5

// ticketResult is what every call of a tool returns.
const ticketResult = `{"key":"INC-4711","summary":"The zeppelin mooring mast is broken","priority":"P2","category":"hardware"}`

// A step that has both tools and an output schema can send the schema at
// different times. The prompt, the tools and the tool result are the same in
// every pattern.
func TestSP1_02_ToolRoundTrip(t *testing.T) {
	const (
		toolsOnly   = "tools only"
		schemaLast  = "B schema last" // tools until the model answers in text, then the schema without tools
		schemaAll   = "A schema in every turn"
		schemaAfter = "C schema after result" // tools alone in turn 1, then both
	)
	var calls atomic.Int64
	sent := map[string][]map[string]any{} // the requests of each pattern's first run
	for _, pattern := range []string{toolsOnly, schemaLast, schemaAll, schemaAfter} {
		t.Run(pattern, func(t *testing.T) {
			r := newRig(t)
			r.calls = &calls
			var called, answered int
			n := runs(t)
			for run := range n {
				req := r.request("Read ticket INC-4711 with the tool, then say what is broken, its priority and its category.", 1024)
				req.Tools = ticketTools()
				var resp model.ChatResponse
				var err error
				seen := map[string]int{} // how often each call was made
				turns := 0
				ask := func() {
					turns++
					resp, err = r.chat(t.Context(), req)
					e := r.lastExchange()
					if e.status != http.StatusOK {
						t.Errorf("the server refused turn %d: %d %s", turns, e.status, clip(string(e.body)))
					}
					did := "text"
					for _, c := range resp.ToolCalls {
						key := c.Name + string(c.Arguments)
						seen[key]++
						did = fmt.Sprintf("%s (time %d)", key, seen[key])
					}
					if err != nil {
						did = err.Error()
					}
					r.log(pattern, "run %d turn %d: %s, finish %s", run+1, turns, did, e.finish())
				}
				for turns < maxTurns {
					req.OutputSchema = nil
					if pattern == schemaAll || (pattern == schemaAfter && turns > 0) {
						req.OutputSchema = json.RawMessage(triageSchema)
					}
					ask()
					if err != nil || len(resp.ToolCalls) == 0 {
						break
					}
					req.Messages = append(req.Messages, resp.Message)
					for _, c := range resp.ToolCalls {
						req.Messages = append(req.Messages, model.Message{Role: model.RoleTool, ToolCallID: c.ID, Text: ticketResult})
					}
				}
				if pattern == schemaLast && err == nil && len(resp.ToolCalls) == 0 {
					req.Messages = append(req.Messages, resp.Message,
						model.Message{Role: model.RoleUser, Text: "Give your final answer in the required format."})
					req.Tools, req.OutputSchema = nil, json.RawMessage(triageSchema)
					ask()
				}
				if len(seen) > 0 {
					called++
				}
				want := `"P2"` // Chat has checked the schema
				if pattern == toolsOnly {
					want = "mooring"
				}
				ok := err == nil && len(resp.ToolCalls) == 0 && strings.Contains(resp.Message.Text, want)
				if ok {
					answered++
				}
				r.log(pattern, "run %d, %d requests, right answer %v, last text %s", run+1, turns, ok, clip(resp.Message.Text))
				if run == 0 {
					sent[pattern] = r.requests()
				}
			}
			r.log(pattern, "of %d runs: %d called a tool, %d ended in the right answer", n, called, answered)
			if pattern == toolsOnly && answered == 0 {
				t.Error("no run finished the round trip")
			}
		})
	}
	a, b := sent[schemaAll], sent[schemaLast]
	if len(a) > 1 && len(b) > 1 {
		sameButForSchema(t, a, b)
	}
}

// sameButForSchema checks that two patterns differ only in response_format in
// turn 1, and give the model the same tool result in turn 2.
func sameButForSchema(t *testing.T, a, b []map[string]any) {
	t.Helper()
	if a[0]["response_format"] == nil || b[0]["response_format"] != nil {
		t.Error("the schema is not the difference between A and B")
	}
	delete(a[0], "response_format")
	if !reflect.DeepEqual(a[0], b[0]) {
		t.Errorf("turn 1 differs in more than the schema:\n%v\n%v", a[0], b[0])
	}
	result := func(body map[string]any) any {
		messages := body["messages"].([]any)
		return messages[len(messages)-1].(map[string]any)["content"]
	}
	if x, y := result(a[1]), result(b[1]); x != y || x != ticketResult {
		t.Errorf("tool results differ: %v and %v", x, y)
	}
}

// The prompts never ask for JSON, so an answer that matches is the server's
// doing. "none" is the control: it should not match.
func TestSP1_03_OutputSchema(t *testing.T) {
	setStrict := func(body map[string]any) {
		body["response_format"].(map[string]any)["json_schema"].(map[string]any)["strict"] = true
	}
	for _, schema := range []struct{ name, schema string }{{"simple", triageSchema}, {"wide", wideSchema}} {
		for _, mode := range []struct {
			name string
			edit func(map[string]any)
		}{
			{"strict false", nil},
			{"strict true", setStrict},
			{"none", func(body map[string]any) { delete(body, "response_format") }},
		} {
			t.Run(schema.name+"/"+mode.name, func(t *testing.T) {
				r := newRig(t)
				r.edit = mode.edit
				n := runs(t)
				limit := 2048 // a thinking model spends hundreds of tokens before it answers
				if mode.name == "none" {
					limit = 256 // prose, which matches at no length
				}
				matched := 0
				var took time.Duration
				for range n {
					req := r.request("The printer on the third floor is on fire. How would you describe this ticket?", limit)
					req.OutputSchema = json.RawMessage(schema.schema)
					resp, err := r.chat(t.Context(), req)
					e := r.lastExchange()
					took += e.took
					if err == nil {
						matched++
						continue
					}
					r.log("schema "+schema.name+", "+mode.name, "%v, %d tokens, %s", err, resp.Usage.OutputTokens, clip(string(e.body)))
					if e.status == http.StatusOK {
						wantCode(t, err, model.CodeSchema)
					}
				}
				r.log("schema "+schema.name+", "+mode.name, "%d of %d answers matched, mean %s", matched, n, took/time.Duration(n))
			})
		}
	}
}

func TestSP1_04_MaxTokens(t *testing.T) {
	const limit = 16
	for _, field := range []string{"max_tokens", "max_completion_tokens"} {
		t.Run(field, func(t *testing.T) {
			r := newRig(t)
			r.edit = func(body map[string]any) {
				v, ok := body["max_tokens"]
				if !ok {
					t.Error("the adapter sent no max_tokens")
				}
				delete(body, "max_tokens")
				body[field] = v
			}
			resp, err := r.chat(t.Context(), r.request("Write a long story about a printer.", limit))
			e := r.lastExchange()
			_, out := e.usage()
			r.log(field, "status %d, %d tokens for a limit of %d, finish %q, %v", e.status, out, limit, resp.Finish, err)
			if field == "max_tokens" && (err != nil || out > limit || resp.Finish != model.FinishLength) {
				t.Errorf("max_tokens was not honoured: %s", clip(string(e.body)))
			}
		})
	}
}

const endless = "Count from 1 to 5000 in words, one number per line. Do not stop early."

// The adapter does not stream, so there is one moment to cancel: while the
// server generates. A follow-up call shows whether the server stopped too: a
// server with one slot that still generates keeps it waiting.
func TestSP1_05_Cancel(t *testing.T) {
	r := newRig(t)
	after := 5 * time.Second
	if r.stub {
		after = 200 * time.Millisecond
	}
	short := r.request("Say hello.", 8)
	r.mustChat(short)
	baseline := r.lastExchange().took
	<-r.sent

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled := make(chan time.Time, 1)
	go func() {
		<-r.sent
		time.Sleep(after)
		cancelled <- time.Now()
		cancel()
	}()
	resp, err := r.chat(ctx, r.request(endless, model.MaxOutputTokens))
	if ctx.Err() == nil {
		t.Fatalf("the call ended before it was cancelled: %v, %s", err, clip(string(r.lastExchange().body)))
	}
	returned := time.Since(<-cancelled)
	wantCode(t, err, model.CodeTimeout)
	pe, _ := errors.AsType[*model.ProviderError](err)
	if !errors.Is(err, context.Canceled) || pe.Retryable() {
		t.Errorf("error = %v (retryable %v), want context.Canceled, not retryable", err, pe.Retryable())
	}
	if resp.Usage.InputTokens == 0 || !resp.Usage.Estimated {
		t.Errorf("usage of the cancelled call = %+v, want an estimate", resp.Usage)
	}
	if returned > time.Second {
		t.Errorf("Chat returned %s after the cancel", returned)
	}
	start := time.Now()
	_, err = r.chat(t.Context(), short)
	r.log("cancel during a call", "returned after %s; a short call took %s before and %s after (%v)", returned, baseline, time.Since(start), err)
	r.log("cancel mid-stream", "not applicable: the adapter does not stream")
}

func TestSP1_06_Deadline(t *testing.T) {
	r := newRig(t)
	limit := 5 * time.Second
	if r.stub {
		limit = 200 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	start := time.Now()
	resp, err := r.chat(ctx, r.request(endless, model.MaxOutputTokens))
	took := time.Since(start)
	wantCode(t, err, model.CodeTimeout)
	pe, _ := errors.AsType[*model.ProviderError](err)
	if !errors.Is(err, context.DeadlineExceeded) || !pe.Retryable() || !resp.Usage.Estimated {
		t.Errorf("error = %v (retryable %v), usage %+v", err, pe.Retryable(), resp.Usage)
	}
	r.log("timeout", "deadline %s, returned after %s: %v, usage %+v", limit, took, err, resp.Usage)
}

// An input over the server's context: does the server refuse it, or drop the
// start of it and answer?
func TestSP1_07_InputOverContext(t *testing.T) {
	size := envInt(t, "SPIKE_SERVER_CONTEXT", 2048)
	r := newRig(t)
	filler := strings.Repeat("The printer on the third floor needs more paper today. ", size/8) // about 11 tokens each
	req := r.request("The code word is ZEPPELIN. "+filler+"What is the code word?", 16)
	resp, err := r.chat(t.Context(), req)
	e := r.lastExchange()
	in, _ := e.usage()
	r.log("input over the context", "context %d, estimated input %d: status %d, %v, the server counted %d, knows the start of the input: %v, %s",
		size, req.EstimateInputTokens(), e.status, err, in, strings.Contains(strings.ToUpper(resp.Message.Text), "ZEPPELIN"), e.took)
}

// No call can make a model write 1 MiB in 4096 tokens, so the proxy pads the
// server's own answer with white space.
func TestSP1_08_ResponseCap(t *testing.T) {
	r := newRig(t)
	for _, over := range []int{0, 1} {
		size := 0
		r.reply = func(e exchange) (int, []byte) {
			size = len(e.body)
			return e.status, append(bytes.Clone(e.body), bytes.Repeat([]byte(" "), max(0, model.MaxResponseBytes+over-size))...)
		}
		resp, err := r.chat(t.Context(), r.request("Say hello.", 8))
		if over == 0 && err != nil {
			t.Errorf("an answer at the cap: %v", err)
		}
		if over == 1 {
			wantCode(t, err, model.CodeTooLarge)
		}
		r.log("response cap", "a real answer of %d bytes padded to the cap plus %d: %v, usage %+v", size, over, err, resp.Usage)
	}
}

func TestSP1_09_Errors(t *testing.T) {
	var realError exchange // the server's own error, reused below
	for _, c := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"unknown model", func(b map[string]any) { b["model"] = "sp1-no-such-model" }},
		{"malformed messages", func(b map[string]any) { b["messages"] = "sp1-not-a-list" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.edit = c.edit
			resp, err := r.chat(t.Context(), r.request("hello", 8))
			e := r.lastExchange()
			realError = e
			r.log("error, "+c.name, "the server answered %d %s; the adapter: %v", e.status, clip(string(e.body)), err)
			want := model.CodeBadRequest
			if e.status >= 500 {
				want = model.CodeUpstream
			}
			wantCode(t, err, want)
			if u := resp.Usage; u.InputTokens != 0 || u.OutputTokens != 0 || u.CostMicros == nil || *u.CostMicros != 0 {
				t.Errorf("usage = %+v for an error status, want none, at a cost of 0", resp.Usage)
			}
			r.noProviderText(err, e.errorText())
		})
	}

	// A healthy server gives none of these on request, so the proxy sends the
	// status with the server's own error body.
	for status, want := range map[int]model.ErrorCode{
		401: model.CodeAuth, 413: model.CodeTooLarge, 429: model.CodeRateLimited,
		500: model.CodeUpstream, 503: model.CodeUpstream, 504: model.CodeTimeout,
	} {
		t.Run(fmt.Sprintf("injected %d", status), func(t *testing.T) {
			r := newRig(t)
			r.reply = func(exchange) (int, []byte) { return status, realError.body }
			_, err := r.chat(t.Context(), r.request("hello", 8))
			wantCode(t, err, want)
			r.noProviderText(err, realError.errorText())
			r.log(fmt.Sprintf("error, injected %d", status), "%v", err)
		})
	}
}

// RFC-030 has a code for a refused key: auth. A server that answers 400 instead
// is reported as bad_request, and only the log shows it.
func TestSP1_10_BadKey(t *testing.T) {
	r := newRig(t)
	if r.key == "" {
		t.Skip("the server takes no key")
	}
	r.key = "sp1-not-a-key"
	_, err := r.chat(t.Context(), r.request("hello", 8))
	e := r.lastExchange()
	r.log("error, bad key", "the server answered %d %s; the adapter: %v", e.status, clip(string(e.body)), err)
	if err == nil {
		t.Fatal("the server accepted a bad key")
	}
	r.noProviderText(err, e.errorText())
}

// Gemini puts a thought_signature in a tool call's extra_content and wants it
// back. "sent" returns it reformatted, as a jsonb column would. "stripped" is
// the control: the proxy removes it from the second turn.
func TestSP1_11_ProviderData(t *testing.T) {
	for _, mode := range []string{"sent", "stripped"} {
		t.Run(mode, func(t *testing.T) {
			r := newRig(t)
			req := r.request("Read ticket INC-4711 with the tool, then say what is broken.", 1024)
			req.Tools = ticketTools()
			resp := r.mustChat(req)
			if len(resp.ToolCalls) == 0 {
				t.Fatalf("turn 1 called no tool: %s", clip(resp.Message.Text))
			}
			if resp.ToolCalls[0].ProviderData == nil {
				t.Skip("the server sent no provider data")
			}
			r.log("provider data", "%d bytes with the first of %d calls", len(resp.ToolCalls[0].ProviderData), len(resp.ToolCalls))
			for i, c := range resp.Message.ToolCalls {
				var values any
				if json.Unmarshal(c.ProviderData, &values) == nil {
					resp.Message.ToolCalls[i].ProviderData, _ = json.MarshalIndent(values, "", "  ")
				}
			}
			req.Messages = append(req.Messages, resp.Message)
			for _, c := range resp.ToolCalls {
				req.Messages = append(req.Messages, model.Message{Role: model.RoleTool, ToolCallID: c.ID, Text: `{"summary":"The zeppelin mooring mast is broken"}`})
			}
			stripped := 0
			if mode == "stripped" {
				r.edit = func(body map[string]any) { stripped = stripExtra(body) }
			}
			got, err := r.chat(t.Context(), req)
			e := r.lastExchange()
			r.log("provider data "+mode, "turn 2: status %d, %v, %s", e.status, err, clip(string(e.body)))
			if mode == "stripped" && stripped == 0 {
				t.Error("the adapter sent no extra_content")
			}
			if mode == "sent" && (err != nil || !strings.Contains(got.Message.Text, "mooring")) {
				t.Errorf("turn 2 = %+v, %v", got, err)
			}
		})
	}
}

func stripExtra(body map[string]any) int {
	n := 0
	messages, _ := body["messages"].([]any)
	for _, m := range messages {
		calls, _ := m.(map[string]any)["tool_calls"].([]any)
		for _, c := range calls {
			call := c.(map[string]any)
			if _, ok := call["extra_content"]; ok {
				delete(call, "extra_content")
				n++
			}
		}
	}
	return n
}
