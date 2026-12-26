package fake_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/contracttest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
)

func ref() model.ModelRef {
	return model.ModelRef{Origin: model.OriginInstallation, BaseURL: "http://fake.invalid/v1", Name: "contract"}
}

func TestContract(t *testing.T) {
	t.Parallel()
	contracttest.Run(t, func(t *testing.T, steps ...fake.Step) (model.Provider, model.ModelRef) {
		return fake.New(t, steps...), ref()
	})
}

// recorder is a TB that records failures instead of failing.
type recorder struct {
	failures []string
	cleanups []func()
}

func (r *recorder) Helper()                   {}
func (r *recorder) Errorf(f string, a ...any) { r.failures = append(r.failures, fmt.Sprintf(f, a...)) }
func (r *recorder) Cleanup(f func())          { r.cleanups = append(r.cleanups, f) }
func (r *recorder) finish() {
	for _, f := range r.cleanups {
		f()
	}
}
func request(text string) model.ChatRequest {
	return model.ChatRequest{Model: ref(), Messages: []model.Message{{Role: model.RoleUser, Text: text}}}
}

func TestUnexpectedRequestFailsTheTest(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]fake.Expect{
		"model":    {Model: "other"},
		"role":     {LastRole: model.RoleTool},
		"contains": {LastContains: "goodbye"},
		"tools":    {Tools: []string{"t"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := &recorder{}
			p := fake.New(r, fake.Step{Expect: e})
			if _, err := p.Chat(t.Context(), request("hello")); err == nil {
				t.Error("the request was answered")
			}
			if len(r.failures) != 1 {
				t.Errorf("failures = %q, want one", r.failures)
			}
		})
	}
	t.Run("past the end", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		if _, err := fake.New(r).Chat(t.Context(), request("hello")); err == nil || len(r.failures) != 1 {
			t.Errorf("err = %v, failures = %q", err, r.failures)
		}
	})
}

func TestUnplayedStepFailsTheTest(t *testing.T) {
	t.Parallel()
	r := &recorder{}
	fake.New(r, fake.Step{})
	r.finish()
	if len(r.failures) != 1 {
		t.Errorf("failures = %q, want one", r.failures)
	}
}

func do(t *testing.T, h http.Handler, method, path, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	b, _ := io.ReadAll(w.Body)
	return w.Code, string(b)
}

func TestServerScriptAndReport(t *testing.T) {
	t.Parallel()
	s := fake.NewServer()
	const chat = `{"model":"m","max_tokens":10,"messages":[{"role":"user","content":"hello"}]}`

	if code, _ := do(t, s, "GET", "/healthz", ""); code != http.StatusOK {
		t.Errorf("healthz = %d", code)
	}
	if code, _ := do(t, s, "POST", "/v1/chat/completions", chat); code != http.StatusBadRequest {
		t.Errorf("a request without a script = %d, want 400", code)
	}
	if r := s.Report(); len(r.Unexpected) != 1 {
		t.Errorf("report = %+v, want one unexpected request", r)
	}
	if code, _ := do(t, s, "PUT", "/fake/script", `[{"expect":{"model":"m"},"reply":{"text":"one"}},{"reply":{"text":"two"}}]`); code != http.StatusNoContent {
		t.Fatalf("loading a script = %d, want 204", code)
	}
	if code, body := do(t, s, "POST", "/v1/chat/completions", chat); code != http.StatusOK || !strings.Contains(body, `"one"`) {
		t.Errorf("answer = %d %s", code, body)
	}
	_, body := do(t, s, "GET", "/fake/report", "")
	var r fake.Report
	if err := json.Unmarshal([]byte(body), &r); err != nil || r.Remaining != 1 || len(r.Unexpected) != 0 {
		t.Errorf("report = %s, want one step left and a clean slate (%v)", body, err)
	}
}

func TestServerRefusesWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	s := fake.NewServer(fake.Step{})
	for _, body := range []string{`{`, `{"model":"m","messages":[],"surprise":1}`} {
		if code, _ := do(t, s, "POST", "/v1/chat/completions", body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", body, code)
		}
	}
	if r := s.Report(); len(r.Unexpected) != 2 || r.Remaining != 1 {
		t.Errorf("report = %+v, want two unexpected and the step unplayed", r)
	}
	if code, _ := do(t, s, "PUT", "/fake/script", `[{"replly":{}}]`); code != http.StatusBadRequest {
		t.Errorf("a misspelt script = %d, want 400", code)
	}
	if r := s.Report(); r.Remaining != 1 {
		t.Error("a refused script replaced the old one")
	}
}

// Gemini answers 400 to a tool result whose call lost its provider data
// (measured in TICK-1342). The step stays unplayed, so a corrected request
// still works.
func TestProviderDataMustComeBack(t *testing.T) {
	t.Parallel()
	// The number is the first whole number a float64 cannot hold.
	const data = `{"google":{"signature":"abc"},"n":1,"big":[9007199254740993]}`
	call := func(data string) []model.ToolCall {
		return []model.ToolCall{{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(data)}}
	}
	result := model.Message{Role: model.RoleTool, ToolCallID: "c1", Text: "ok"}
	renamed := func(data string) []model.Message {
		c := call(data)
		c[0].ID = "other"
		return []model.Message{{Role: model.RoleAssistant, ToolCalls: c}, {Role: model.RoleTool, ToolCallID: "other", Text: "ok"}}
	}
	for name, c := range map[string]struct {
		history []model.Message
		ok      bool
	}{
		"same":            {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(data)}, result}, true},
		"reformatted":     {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(`{ "n": 1.0, "big": [9007199254740993.0], "google": {"signature": "abc"} }`)}, result}, true},
		"another call":    {[]model.Message{{Role: model.RoleTool, ToolCallID: "c0", Text: "ok"}}, true},
		"missing":         {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call("")}, result}, false},
		"null":            {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call("null")}, result}, false},
		"altered":         {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(`{"google":{"signature":"abd"},"n":1,"big":[9007199254740993]}`)}, result}, false},
		"number rounded":  {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(`{"google":{"signature":"abc"},"n":1,"big":[9007199254740992]}`)}, result}, false},
		"number as text":  {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(`{"google":{"signature":"abc"},"n":"1","big":[9007199254740993]}`)}, result}, false},
		"id changed":      {renamed(""), false},
		"only id changed": {renamed(data), false},
		"field dropped":   {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call(`{"google":{"signature":"abc"},"big":[9007199254740993]}`)}, result}, false},
		"call left out":   {[]model.Message{result}, false},
		"no tool results": {[]model.Message{{Role: model.RoleAssistant, ToolCalls: call("")}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := &recorder{}
			p := fake.New(r,
				fake.Step{Reply: fake.Reply{ToolCalls: []fake.ToolCall{{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(data)}}}},
				fake.Step{Reply: fake.Reply{Text: "done"}})
			req := request("hello")
			if _, err := p.Chat(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			req.Messages = append(req.Messages, c.history...)
			_, err := p.Chat(t.Context(), req)
			if c.ok {
				if err != nil || len(r.failures) != 0 {
					t.Fatalf("err = %v, failures = %q", err, r.failures)
				}
				return
			}
			if pe, ok := errors.AsType[*model.ProviderError](err); !ok || pe.Code != model.CodeBadRequest || len(r.failures) != 1 {
				t.Errorf("err = %v, failures = %q; want bad_request and one failure", err, r.failures)
			}
			if strings.Contains(fmt.Sprint(r.failures), "abc") {
				t.Errorf("the failure quotes the data: %q", r.failures)
			}
		})
	}
}

// The ids are only checked once a call had provider data.
func TestUnknownCallWithoutProviderData(t *testing.T) {
	t.Parallel()
	p := fake.New(t,
		fake.Step{Reply: fake.Reply{ToolCalls: []fake.ToolCall{{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`)}}}},
		fake.Step{Reply: fake.Reply{Text: "done"}})
	req := request("hello")
	if _, err := p.Chat(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	req.Messages = append(req.Messages,
		model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "other", Name: "t", Arguments: json.RawMessage(`{}`)}}},
		model.Message{Role: model.RoleTool, ToolCallID: "other", Text: "ok"})
	if _, err := p.Chat(t.Context(), req); err != nil {
		t.Error(err)
	}
}

// A number too large to work out is compared as written.
func TestProviderDataWithHugeNumber(t *testing.T) {
	t.Parallel()
	for sent, ok := range map[string]bool{`{"n":1e9999999}`: true, `{"n":1e9999998}`: false} {
		t.Run(sent, func(t *testing.T) {
			t.Parallel()
			call := fake.ToolCall{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(`{"n":1e9999999}`)}
			p := fake.New(&recorder{}, fake.Step{Reply: fake.Reply{ToolCalls: []fake.ToolCall{call}}}, fake.Step{Reply: fake.Reply{Text: "done"}})
			req := request("hello")
			if _, err := p.Chat(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			req.Messages = append(req.Messages, model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{
				{ID: "c1", Name: "t", Arguments: json.RawMessage(`{}`), ProviderData: json.RawMessage(sent)}}})
			if _, err := p.Chat(t.Context(), req); (err == nil) != ok {
				t.Errorf("err = %v, want accepted = %t", err, ok)
			}
		})
	}
}

func TestServerProviderData(t *testing.T) {
	t.Parallel()
	const script = `[{"reply":{"tool_calls":[{"id":"c1","name":"t","arguments":{},"provider_data":{"k":"v"}}]}},{"reply":{"text":"done"}}]`
	second := func(extra string) string {
		return `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function"` + extra +
			`,"function":{"name":"t","arguments":"{}"}}]},{"role":"tool","tool_call_id":"c1","content":"ok"}]}`
	}
	s := fake.NewServer()
	if code, body := do(t, s, "PUT", "/fake/script", script); code != http.StatusNoContent {
		t.Fatalf("loading a script = %d %s", code, body)
	}
	if code, body := do(t, s, "POST", "/v1/chat/completions", `{"model":"m","messages":[{"role":"user","content":"hello"}]}`); code != http.StatusOK || !strings.Contains(body, `"extra_content":{"k":"v"}`) {
		t.Fatalf("first turn = %d %s", code, body)
	}
	for _, extra := range []string{``, `,"extra_content":null`, `,"extra_content":"v"`, `,"extra_content":{"k":"w"}`} {
		if code, _ := do(t, s, "POST", "/v1/chat/completions", second(extra)); code != http.StatusBadRequest {
			t.Errorf("second turn with %q = %d, want 400", extra, code)
		}
	}
	if r := s.Report(); len(r.Unexpected) != 4 || r.Remaining != 1 {
		t.Errorf("report = %+v, want four unexpected and the step unplayed", r)
	}
	if code, body := do(t, s, "POST", "/v1/chat/completions", second(`,"extra_content":{"k":"v"}`)); code != http.StatusOK {
		t.Errorf("second turn with the data = %d %s", code, body)
	}
}

// A request without provider data must look as it did before the field existed.
func TestServerRefusesNullProviderData(t *testing.T) {
	t.Parallel()
	s := fake.NewServer(fake.Step{})
	body := `{"model":"m","messages":[{"role":"assistant","content":null,"tool_calls":[{"id":"x","type":"function","extra_content":null,"function":{"name":"t","arguments":"{}"}}]}]}`
	if code, _ := do(t, s, "POST", "/v1/chat/completions", body); code != http.StatusBadRequest {
		t.Errorf("extra_content null = %d, want 400", code)
	}
}
