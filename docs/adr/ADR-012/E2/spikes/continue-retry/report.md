# Follow-up to SP-6: a retried answer to an external agent

**Run:** 2026-12-25, Solution Architect, TICK-1341. a2a-go v2.9.0 reference server, HTTP+JSON, go1.27.5, Windows 11. Throwaway code, no timing claims, no CPU slot.
**Question:** when `ext_continue` is retried, does it help to send a new run token and a new `messageId`?

| # | Case | Result |
|---|---|---|
| A | `GetTask` before and after an answer lands | Before: `INPUT_REQUIRED`, with the question's message id in `status.message`. After: `WORKING`, and the history holds our `messageId`. So a retry can see whether the first send landed. |
| B1 | The retry overlaps the first execution, old token kept | The server refuses the second send (`task execution is already in progress`). One action staged. |
| B2, B3 | The retry overlaps, and we have already changed the token (same or new `messageId`) | The second send is refused, and the first execution's tool call is refused too. **No action staged: the work is lost, and the task still ends `COMPLETED`.** |
| C | The first send never arrived, the retry has a new token and `messageId` | One execution, one action staged. |
| D | An answer to a finished task | Refused: `task in a terminal state`. The SDK gives B and D the same sentinel, `ErrUnsupportedOperation`. |

SP-6 test 07 adds one more case: when the first answer has already led to a **second question**, a resend of answer 1 is accepted as the answer to question 2 (third execution).

**Conclusion:** look at the task first, and change the token only when the look shows that the answer did not land.

**Not measured:** servers not built on a2a-go.

## Raw output

```text
=== RUN   TestA_WhatGetTaskShows
    continue_retry_test.go:128: before continue: state=TASK_STATE_INPUT_REQUIRED statusMessageId="01a2ac26-e31b-7ce9-8419-8ad6d46aeeb4" history=[ROLE_USER:start-1]
    continue_retry_test.go:137: continue err=<nil>
    continue_retry_test.go:128: after continue : state=TASK_STATE_WORKING statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-e31b-7ce9-8419-8ad6d46aeeb4 ROLE_USER:cont-2]
    continue_retry_test.go:128: at the end     : state=TASK_STATE_COMPLETED statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-e31b-7ce9-8419-8ad6d46aeeb4 ROLE_USER:cont-2]
    continue_retry_test.go:142: continue on a completed task: err=executor setup failed: failed to load exec ctx: task in a terminal state "TASK_STATE_COMPLETED": this operation is not supported
--- PASS: TestA_WhatGetTaskShows (1.42s)
=== RUN   TestB_OverlappingRetry
=== RUN   TestB_OverlappingRetry/same_messageId,_same_token
    continue_retry_test.go:161: send1 err=<nil> | send2 err=task execution is already in progress | executions saw tokens [tok-2] | staged with [tok-2] | refused []
    continue_retry_test.go:128: end: state=TASK_STATE_COMPLETED statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-e746-71c6-b061-0a0a2663efc0 ROLE_USER:cont-2]
=== RUN   TestB_OverlappingRetry/same_messageId,_new_token
    continue_retry_test.go:161: send1 err=<nil> | send2 err=task execution is already in progress | executions saw tokens [tok-2] | staged with [] | refused [tok-2]
    continue_retry_test.go:128: end: state=TASK_STATE_COMPLETED statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-ed87-790e-b37e-0b339aa52b45 ROLE_USER:cont-2]
=== RUN   TestB_OverlappingRetry/new_messageId,_new_token
    continue_retry_test.go:161: send1 err=<nil> | send2 err=task execution is already in progress | executions saw tokens [tok-2] | staged with [] | refused [tok-2]
    continue_retry_test.go:128: end: state=TASK_STATE_COMPLETED statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-f3c7-7675-b5ef-1f02b6c897d4 ROLE_USER:cont-2]
--- PASS: TestB_OverlappingRetry (4.91s)
    --- PASS: TestB_OverlappingRetry/same_messageId,_same_token (1.58s)
    --- PASS: TestB_OverlappingRetry/same_messageId,_new_token (1.60s)
    --- PASS: TestB_OverlappingRetry/new_messageId,_new_token (1.72s)
=== RUN   TestC_RetryAfterFirstNeverArrived
    continue_retry_test.go:175: err=<nil> executions=[tok-3] staged=[tok-3] refused=[]
    continue_retry_test.go:128: end: state=TASK_STATE_COMPLETED statusMessageId="" history=[ROLE_USER:start-1 ROLE_AGENT:01a2ac26-fa6f-7462-b9e8-de587fad6a9d ROLE_USER:cont-3]
--- PASS: TestC_RetryAfterFirstNeverArrived (0.54s)
PASS
ok  	spike	39.114s
```

## Code

Rerun: save as `continue_retry_test.go` in an empty module, `go get github.com/a2aproject/a2a-go/v2@v2.9.0`, then `GOTOOLCHAIN=go1.27.5 go test -mod=mod -count=1 -v ./...`.

```go
// TICK-1341 follow-up to SP-6 (throwaway, never production): what a retried
// ext_continue does when it carries a NEW messageId and a NEW run token.
package spike

import (
	"context"
	"iter"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
)

// toolSurface stands in for our tool API: only the current attempt's token may stage.
type toolSurface struct {
	mu      sync.Mutex
	valid   string
	staged  []string
	refused []string
}

func (s *toolSurface) rotate(tok string) { s.mu.Lock(); s.valid = tok; s.mu.Unlock() }
func (s *toolSurface) stage(tok string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok != s.valid {
		s.refused = append(s.refused, tok)
		return
	}
	s.staged = append(s.staged, tok)
}

type askAgent struct {
	s     *toolSurface
	think time.Duration
	mu    sync.Mutex
	runs  []string
}

func (a *askAgent) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if ec.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
			q := a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart("which team?"))
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateInputRequired, q), nil)
			return
		}
		tok, _ := ec.Message.Metadata["runToken"].(string)
		a.mu.Lock()
		a.runs = append(a.runs, tok)
		a.mu.Unlock()
		if !yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil) {
			return
		}
		time.Sleep(a.think)
		a.s.stage(tok) // the agent calls our tool surface with the token it was given
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
	}
}
func (a *askAgent) Cancel(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCanceled, nil), nil)
	}
}

func setup(t *testing.T, think time.Duration) (*askAgent, *toolSurface, *a2aclient.Client, *a2a.Task) {
	t.Helper()
	s := &toolSurface{valid: "tok-start"}
	ag := &askAgent{s: s, think: think}
	srv := httptest.NewServer(a2asrv.NewRESTHandler(a2asrv.NewHandler(ag)))
	t.Cleanup(srv.Close)
	c, err := a2aclient.NewFromEndpoints(context.Background(),
		[]*a2a.AgentInterface{a2a.NewAgentInterface(srv.URL, a2a.TransportProtocolHTTPJSON)},
		a2aclient.WithRESTTransport(&http.Client{Timeout: 20 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{Message: m("start-1", "", "tok-start")})
	if err != nil {
		t.Fatal(err)
	}
	tk := r.(*a2a.Task)
	if tk.Status.State != a2a.TaskStateInputRequired {
		t.Fatalf("state %s", tk.Status.State)
	}
	return ag, s, c, tk
}

func m(id string, task a2a.TaskID, tok string) *a2a.Message {
	return &a2a.Message{ID: id, TaskID: task, ContextID: "run-key", Role: a2a.MessageRoleUser,
		Parts: a2a.ContentParts{a2a.NewTextPart("network")}, Metadata: map[string]any{"runToken": tok}}
}

func send(c *a2aclient.Client, msg *a2a.Message) (*a2a.Task, error) {
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{Message: msg, Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	if err != nil {
		return nil, err
	}
	tk, _ := r.(*a2a.Task)
	return tk, nil
}

func get(t *testing.T, c *a2aclient.Client, id a2a.TaskID) *a2a.Task {
	t.Helper()
	tk, err := c.GetTask(context.Background(), &a2a.GetTaskRequest{ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func dump(t *testing.T, label string, tk *a2a.Task) {
	ids := []string{}
	for _, h := range tk.History {
		ids = append(ids, string(h.Role)+":"+h.ID)
	}
	q := ""
	if tk.Status.Message != nil {
		q = tk.Status.Message.ID
	}
	t.Logf("%s: state=%s statusMessageId=%q history=%v", label, tk.Status.State, q, ids)
}

// A: what GetTask shows before and after a continue lands (basis for check-before-resend).
func TestA_WhatGetTaskShows(t *testing.T) {
	_, s, c, tk := setup(t, 300*time.Millisecond)
	dump(t, "before continue", get(t, c, tk.ID))
	s.rotate("tok-2")
	_, err := send(c, m("cont-2", tk.ID, "tok-2"))
	t.Logf("continue err=%v", err)
	dump(t, "after continue ", get(t, c, tk.ID))
	time.Sleep(900 * time.Millisecond)
	dump(t, "at the end     ", get(t, c, tk.ID))
	_, err = send(c, m("cont-3", tk.ID, "tok-3"))
	t.Logf("continue on a completed task: err=%v", err)
}

// B: a retry overlaps the first execution, SAME token (today's text) vs NEW token (proposed).
func TestB_OverlappingRetry(t *testing.T) {
	for _, tc := range []struct{ name, id2, tok2 string }{
		{"same messageId, same token", "cont-2", "tok-2"},
		{"same messageId, new token", "cont-2", "tok-3"},
		{"new messageId, new token", "cont-3", "tok-3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ag, s, c, tk := setup(t, 500*time.Millisecond)
			s.rotate("tok-2")
			_, e1 := send(c, m("cont-2", tk.ID, "tok-2"))
			s.rotate(tc.tok2)
			_, e2 := send(c, m(tc.id2, tk.ID, tc.tok2))
			time.Sleep(1500 * time.Millisecond)
			ag.mu.Lock()
			s.mu.Lock()
			t.Logf("send1 err=%v | send2 err=%v | executions saw tokens %v | staged with %v | refused %v", e1, e2, ag.runs, s.staged, s.refused)
			s.mu.Unlock()
			ag.mu.Unlock()
			dump(t, "end", get(t, c, tk.ID))
		})
	}
}

// C: the first send's execution was lost with its caller before it staged; the retry must still work.
func TestC_RetryAfterFirstNeverArrived(t *testing.T) {
	ag, s, c, tk := setup(t, 50*time.Millisecond)
	s.rotate("tok-3") // attempt 2's send never left us
	_, err := send(c, m("cont-3", tk.ID, "tok-3"))
	time.Sleep(500 * time.Millisecond)
	t.Logf("err=%v executions=%v staged=%v refused=%v", err, ag.runs, s.staged, s.refused)
	dump(t, "end", get(t, c, tk.ID))
}
```
