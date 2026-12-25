package fake_test

import (
	"encoding/json"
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
