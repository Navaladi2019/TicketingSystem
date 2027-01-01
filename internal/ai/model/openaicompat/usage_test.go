package openaicompat_test

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// expiring is a context whose deadline passes when the test says so.
type expiring struct {
	context.Context //nolint:containedctx // it is the context
	done            chan struct{}
}

func (c expiring) Done() <-chan struct{} { return c.done }

func (c expiring) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return c.Context.Err()
	}
}

// Every attempt the provider may bill reports its usage, failed ones included
// (RFC-030 D6): its own counts when plausible, else an estimate.
func TestUsageOfEveryAttempt(t *testing.T) {
	t.Parallel()
	const estimate = -1 // stands for the request's input estimate
	reply := func(status int, body string) func(http.ResponseWriter, *http.Request, func()) {
		return func(w http.ResponseWriter, _ *http.Request, _ func()) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
	stall := func(before string) func(http.ResponseWriter, *http.Request, func()) {
		return func(w http.ResponseWriter, r *http.Request, stop func()) {
			_, _ = io.Copy(io.Discard, r.Body)
			if before != "" {
				_, _ = io.WriteString(w, before)
				_ = http.NewResponseController(w).Flush()
			}
			stop()
			<-r.Context().Done()
		}
	}
	text := strings.Repeat("word", 500)
	for name, c := range map[string]struct {
		handler   func(w http.ResponseWriter, r *http.Request, stop func())
		cancel    bool // stop cancels instead of passing the deadline
		code      model.ErrorCode
		in, out   int64
		estimated bool
	}{
		"over the cap":            {handler: reply(200, strings.Repeat("x", model.MaxResponseBytes+1)), code: model.CodeTooLarge, in: estimate, estimated: true},
		"not a chat completion":   {handler: reply(200, "<html>"), code: model.CodeUpstream, in: estimate, estimated: true},
		"no choices, usage":       {handler: reply(200, `{"usage":{"prompt_tokens":900,"completion_tokens":4000}}`), code: model.CodeUpstream, in: 900, out: 4000},
		"negative count":          {handler: reply(200, `{"choices":[{"message":{"content":"`+text+`"}}],"usage":{"prompt_tokens":-5,"completion_tokens":7}}`), code: model.CodeUpstream, in: estimate, out: 7, estimated: true},
		"deadline before headers": {handler: stall(""), code: model.CodeTimeout, in: estimate, estimated: true},
		"deadline in the body":    {handler: stall(`{"choices":[`), code: model.CodeTimeout, in: estimate, estimated: true},
		"cancelled":               {handler: stall(""), cancel: true, code: model.CodeTimeout, in: estimate, estimated: true},
		"only input reported":     {handler: reply(200, `{"choices":[{"message":{"content":"`+text+`"}}],"usage":{"prompt_tokens":100}}`), in: 100, out: 500, estimated: true},
		"only output reported":    {handler: reply(200, `{"choices":[{"message":{"content":"`+text+`"}}],"usage":{"completion_tokens":300}}`), in: estimate, out: 300, estimated: true},
		"no output to count":      {handler: reply(200, `{"choices":[{"message":{"content":""}}],"usage":{"prompt_tokens":100}}`), in: 100},
		"thinking tokens":         {handler: reply(200, `{"choices":[{"message":{"content":"Paris"}}],"usage":{"prompt_tokens":7,"completion_tokens":1,"total_tokens":62}}`), in: 7, out: 55},
		"only thinking tokens":    {handler: reply(200, `{"choices":[{"message":{"content":"Paris"}}],"usage":{"prompt_tokens":9,"total_tokens":22}}`), in: 9, out: 13},
		"total without input":     {handler: reply(200, `{"choices":[{"message":{"content":"Paris"}}],"usage":{"completion_tokens":1,"total_tokens":62}}`), in: estimate, out: 1, estimated: true},
		"total under the parts":   {handler: reply(200, `{"choices":[{"message":{"content":"Paris"}}],"usage":{"prompt_tokens":7,"completion_tokens":5,"total_tokens":3}}`), in: 7, out: 5},
		"absurd total":            {handler: reply(200, `{"choices":[{"message":{"content":"Paris"}}],"usage":{"prompt_tokens":7,"completion_tokens":5,"total_tokens":9000000000000000000}}`), in: 7, out: 5},
		"connection dropped":      {handler: func(http.ResponseWriter, *http.Request, func()) { panic(http.ErrAbortHandler) }, code: model.CodeUpstream, in: estimate, estimated: true},
		"non-200":                 {handler: reply(500, `{"usage":{"prompt_tokens":900,"completion_tokens":4000}}`), code: model.CodeUpstream},
		"redirect":                {handler: func(w http.ResponseWriter, r *http.Request, _ func()) { http.Redirect(w, r, "/x", http.StatusFound) }, code: model.CodeBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			if !c.cancel {
				e := expiring{Context: t.Context(), done: make(chan struct{})}
				ctx, stop = e, func() { close(e.done) }
			}
			url := serve(t, func(w http.ResponseWriter, r *http.Request) { c.handler(w, r, stop) })
			a, _ := adapter(t)
			req := request(model.OriginInstallation, url)
			req.Model.Price = &model.Price{Input: 1_000_000, Output: 2_000_000}
			resp, err := a.Chat(ctx, req)
			if c.code == "" && err != nil {
				t.Fatal(err)
			}
			if c.code != "" {
				wantCode(t, err, c.code)
			}
			in := c.in
			if in == estimate {
				in = int64(req.EstimateInputTokens())
			}
			want := model.Usage{InputTokens: in, OutputTokens: c.out, CostMicros: new(in + 2*c.out), Estimated: c.estimated}
			if in == 0 && c.out == 0 {
				want = model.Usage{CostMicros: new(int64)} // not billed
			}
			if !reflect.DeepEqual(resp.Usage, want) {
				t.Errorf("usage = %+v, want %+v", resp.Usage, want)
			}
		})
	}
}

// A call that never reached the provider costs nothing.
func TestNoUsageWhenNothingWasSent(t *testing.T) {
	t.Parallel()
	a, _ := adapter(t)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for name, c := range map[string]struct {
		ctx context.Context //nolint:containedctx // a table of calls
		req model.ChatRequest
	}{
		"refused address": {t.Context(), request(model.OriginTenant, "https://10.1.2.3/v1")},
		"unreachable":     {t.Context(), request(model.OriginInstallation, "http://127.0.0.1:1/v1")},
		"cancelled":       {cancelled, request(model.OriginInstallation, "http://127.0.0.1:1/v1")},
	} {
		resp, err := a.Chat(c.ctx, c.req)
		if err == nil || resp.Usage != (model.Usage{}) {
			t.Errorf("%s, no price: usage = %+v, %v; want an error and an unknown cost", name, resp.Usage, err)
		}
		c.req.Model.Price = &model.Price{Input: 1_000_000, Output: 2_000_000}
		resp, err = a.Chat(c.ctx, c.req)
		if err == nil || !reflect.DeepEqual(resp.Usage, model.Usage{CostMicros: new(int64)}) {
			t.Errorf("%s: usage = %+v, %v; want an error and a cost of 0", name, resp.Usage, err)
		}
	}
}
