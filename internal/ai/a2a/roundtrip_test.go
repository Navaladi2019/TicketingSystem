package a2a_test

import (
	"cmp"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

func TestSync(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, start("sync", "m-1")))

	if s.TaskID == "" || s.ContextID != runKey || s.State != external.StateCompleted {
		t.Fatalf("snapshot = %+v", s)
	}
	if len(s.Artifacts) != 1 || s.Artifacts[0].ID == "" {
		t.Fatalf("artifacts = %+v", s.Artifacts)
	}
	if want := []external.Part{{Text: "RESULT-sync"}, {Data: json.RawMessage(`{"ok":true}`)}}; !reflect.DeepEqual(s.Artifacts[0].Parts, want) {
		t.Errorf("parts = %+v, want %+v", s.Artifacts[0].Parts, want)
	}
	if !slices.Equal(s.MessageIDs, []string{"m-1"}) {
		t.Errorf("message ids = %q, want only the caller's", s.MessageIDs)
	}
}

func TestAsyncIsPolled(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	req := start("slow", "m-1")
	req.Async = true
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, req))
	if s.State.Terminal() {
		t.Fatalf("an async start waited for the end: %+v", s)
	}
	ref.release <- struct{}{}
	for s.State != external.StateCompleted {
		if t.Context().Err() != nil || s.State.Terminal() {
			t.Fatalf("snapshot = %+v", s)
		}
		time.Sleep(5 * time.Millisecond)
		s = must[external.Snapshot](t)(a.Get(t.Context(), ref.card, s.TaskID))
	}
	if len(s.Artifacts) != 1 || s.Artifacts[0].Parts[0].Text != "RESULT-slow" {
		t.Errorf("artifacts = %+v", s.Artifacts)
	}
}

// Two questions: Get returns every message id of the history, and QuestionID
// changes with the question.
func TestInputRequiredRounds(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, start("ask", "m-0")))
	sent, asked := []string{"m-0"}, []string{}
	for _, round := range []string{"1", "2"} {
		s = must[external.Snapshot](t)(a.Get(t.Context(), ref.card, s.TaskID))
		if s.State != external.StateInputRequired || s.Question != "question-"+round {
			t.Fatalf("round %s: %+v", round, s)
		}
		if s.QuestionID == "" || slices.Contains(asked, s.QuestionID) {
			t.Fatalf("round %s: question id %q is empty or was used before: %q", round, s.QuestionID, asked)
		}
		asked = append(asked, s.QuestionID)
		id := s.TaskID
		s = must[external.Snapshot](t)(a.Continue(t.Context(), ref.card, external.ContinueRequest{
			TaskID: id, RunKey: runKey, MessageID: "m-" + round, RunToken: runToken, Parts: []external.Part{{Text: "answer"}},
		}))
		if s.TaskID != id {
			t.Fatalf("task id changed from %s to %s", id, s.TaskID)
		}
		sent = append(sent, "m-"+round)
	}
	s = must[external.Snapshot](t)(a.Get(t.Context(), ref.card, s.TaskID))
	if s.State != external.StateCompleted || s.Question != "" || s.QuestionID != "" {
		t.Fatalf("snapshot = %+v", s)
	}
	for _, id := range append(sent, asked...) {
		if !slices.Contains(s.MessageIDs, id) {
			t.Errorf("message id %s is missing from %q", id, s.MessageIDs)
		}
	}
	for _, r := range ref.seen() {
		if strings.Contains(r.path+string(r.body), "historyLength") {
			t.Errorf("historyLength was sent: %s %s", r.path, r.body)
		}
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	req := start("slow", "m-1")
	req.Async = true
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, req))
	for _, call := range []string{"first", "again"} {
		got := must[external.Snapshot](t)(a.Cancel(t.Context(), ref.card, s.TaskID))
		if got.TaskID != s.TaskID || got.State != external.StateCanceled {
			t.Fatalf("%s cancel = %+v", call, got)
		}
	}
	b, _ := local(t, as("reg-B", ref.url))
	_, err := b.Cancel(t.Context(), ref.card, s.TaskID)
	wantCode(t, err, external.CodeTaskNotFound)
}

// A server may refuse to cancel a task that has ended. Its state is then read.
func TestCancelOfAnEndedTaskReadsIt(t *testing.T) {
	t.Parallel()
	for state, want := range map[string]external.Code{"TASK_STATE_COMPLETED": "", "TASK_STATE_WORKING": external.CodeUnsupported} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()
			url := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					writeError(w, http.StatusBadRequest, "TASK_NOT_CANCELABLE")
					return
				}
				_, _ = io.WriteString(w, `{"id":"t-1","contextId":"c","status":{"state":"`+state+`"}}`)
			})
			a, _ := local(t, a2a.Config{})
			s, err := a.Cancel(t.Context(), cardFor(url), "t-1")
			if want != "" {
				wantCode(t, err, want)
				return
			}
			if err != nil || s.State != external.StateCompleted {
				t.Fatalf("cancel = %+v, %v", s, err)
			}
		})
	}
}

func TestFindByRunKey(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	s := must[external.Snapshot](t)(a.Start(t.Context(), ref.card, start("ask", "m-1")))
	other := start("ask", "m-2")
	other.RunKey = "another-run"
	must[external.Snapshot](t)(a.Start(t.Context(), ref.card, other))

	found := must[[]external.Snapshot](t)(a.FindByRunKey(t.Context(), ref.card, runKey))
	if len(found) != 1 || found[0].TaskID != s.TaskID || !slices.Contains(found[0].MessageIDs, "m-1") {
		t.Errorf("found = %+v, want task %s with m-1", found, s.TaskID)
	}
	b, _ := local(t, as("reg-B", ref.url))
	if found = must[[]external.Snapshot](t)(b.FindByRunKey(t.Context(), ref.card, runKey)); len(found) != 0 {
		t.Errorf("another caller found %+v", found)
	}
}

// The server ignores the contextId filter and spreads its tasks over pages.
func TestFindByRunKeyDropsOtherRuns(t *testing.T) {
	t.Parallel()
	task := func(id, ctx string) string {
		return `{"id":"` + id + `","contextId":"` + ctx + `","status":{"state":"TASK_STATE_WORKING"}}`
	}
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("pageToken") == "" {
			_, _ = io.WriteString(w, `{"tasks":[`+task("t-1", "another-run")+`,null,`+task("t-2", "")+`],"nextPageToken":"p2"}`)
			return
		}
		_, _ = io.WriteString(w, `{"tasks":[`+task("t-3", runKey)+`,`+task("t-4", runKey+"0")+`]}`)
	})
	a, _ := local(t, a2a.Config{})
	found := must[[]external.Snapshot](t)(a.FindByRunKey(t.Context(), cardFor(url), runKey))
	if len(found) != 1 || found[0].TaskID != "t-3" {
		t.Errorf("found = %+v, want only t-3", found)
	}
}

// Servers write "no tasks" in three ways.
func TestFindByRunKeyNone(t *testing.T) {
	t.Parallel()
	a, _ := local(t, a2a.Config{})
	for _, body := range []string{`{"tasks":[]}`, `{"tasks":null}`, `{}`} {
		if found := must[[]external.Snapshot](t)(a.FindByRunKey(t.Context(), cardFor(answer(t, http.StatusOK, body)), runKey)); len(found) != 0 {
			t.Errorf("%s: found %+v", body, found)
		}
	}
}

// Pages without end are an error, never a partial answer: the caller would
// take a missing task for one that was never started.
func TestFindByRunKeyEndlessPages(t *testing.T) {
	t.Parallel()
	a, _ := local(t, a2a.Config{})
	_, err := a.FindByRunKey(t.Context(), cardFor(answer(t, http.StatusOK, `{"tasks":[],"nextPageToken":"again"}`)), runKey)
	wantCode(t, err, external.CodeTooLarge)
}

// An agent whose card marks our profile as required refuses every call that
// does not name it in the A2A-Extensions header.
func TestRequiredProfile(t *testing.T) {
	t.Parallel()
	enforcer, err := a2asrv.NewAgentCardEnforcer(&sdk.AgentCard{Capabilities: sdk.AgentCapabilities{
		Extensions: []sdk.AgentExtension{{URI: "urn:nava:a2a:arp:v1", Required: true}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	rest := a2asrv.NewRESTHandler(a2asrv.NewHandler(agent{}, a2asrv.WithCallInterceptors(callers{}, enforcer)))
	url := serve(t, rest.ServeHTTP)
	card := cardFor(url)
	a, _ := local(t, as("reg-A", url))

	s, err := a.Start(t.Context(), card, start("ask", "m-1"))
	if err != nil {
		t.Errorf("Start: %v", err)
	}
	// Without a task each call below still shows its own refusal.
	id := cmp.Or(s.TaskID, "t-1")
	if _, err = a.Continue(t.Context(), card, external.ContinueRequest{
		TaskID: id, RunKey: runKey, MessageID: "m-2", RunToken: runToken, Parts: []external.Part{{Text: "answer"}},
	}); err != nil {
		t.Errorf("Continue: %v", err)
	}
	if _, err = a.Get(t.Context(), card, id); err != nil {
		t.Errorf("Get: %v", err)
	}
	if found, err := a.FindByRunKey(t.Context(), card, runKey); err != nil || len(found) != 1 {
		t.Errorf("FindByRunKey: %+v, %v", found, err)
	}
	// Cancel a task that is running, not the one above. The SDK's server answers
	// with a question before it has closed that execution, and refuses a cancel
	// that comes in between.
	slow := start("slow", "m-3")
	slow.Async = true
	if s, err = a.Start(t.Context(), card, slow); err != nil {
		t.Errorf("Start of a slow task: %v", err)
	}
	if s, err = a.Cancel(t.Context(), card, cmp.Or(s.TaskID, "t-1")); err != nil || s.State != external.StateCanceled {
		t.Errorf("Cancel: %+v, %v", s, err)
	}
}

// The bytes we send, read without the SDK.
func TestStartOnTheWire(t *testing.T) {
	t.Parallel()
	ref := newReference(t)
	a, _ := local(t, as("reg-A", ref.url))
	req := start("ask", "m-1")
	req.Async = true
	req.Parts = append(req.Parts, external.Part{Data: json.RawMessage(`{"n":12345678901234567890}`)})
	req.Push = &external.PushTarget{URL: "https://in.example.com/in/v1/e", RunRef: "run-ref", Bearer: "endpoint-secret"}
	must[external.Snapshot](t)(a.Start(t.Context(), ref.card, req))

	sent := ref.seen()[0]
	if sent.path != "POST /message:send" || sent.version != "1.0" {
		t.Errorf("request = %s, version %q", sent.path, sent.version)
	}
	if !strings.Contains(string(sent.body), "12345678901234567890") {
		t.Errorf("a number lost digits: %s", sent.body)
	}
	var got, want map[string]any
	if err := json.Unmarshal(sent.body, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{
		"configuration": {"returnImmediately": true, "taskPushNotificationConfig": {
			"taskId": "", "url": "https://in.example.com/in/v1/e", "token": "run-ref",
			"authentication": {"scheme": "Bearer", "credentials": "endpoint-secret"}}},
		"message": {"messageId": "m-1", "contextId": "`+runKey+`", "role": "ROLE_USER",
			"extensions": ["urn:nava:a2a:arp:v1"], "metadata": {"urn:nava:a2a:arp:v1/runToken": "`+runToken+`"},
			"parts": [{"text": "ask"}, {"data": {"n": 12345678901234567890}}]}}`), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("body = %s", sent.body)
	}
}

func TestInterfaceTenantIsInThePath(t *testing.T) {
	t.Parallel()
	var path string
	url := serve(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		_, _ = io.WriteString(w, `{"id":"a/b","contextId":"c","status":{"state":"TASK_STATE_WORKING"}}`)
	})
	card := &external.Card{Raw: json.RawMessage(strings.Replace(cardJSON(url+"/base", restBound, "1.0"), `"url"`, `"tenant":"acme","url"`, 1))}
	a, _ := local(t, a2a.Config{})
	must[external.Snapshot](t)(a.Get(t.Context(), card, "a/b"))
	if path != "/base/acme/tasks/a%2Fb" {
		t.Errorf("path = %s", path)
	}
}
