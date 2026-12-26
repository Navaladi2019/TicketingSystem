# The revised retry rule, tested in both server modes

**Run:** 2026-12-25, Solution Architect, TICK-1341. a2a-go v2.9.0, HTTP+JSON, local mode and cluster mode with in-memory stores, go1.27.5, Windows 11. Throwaway code. The test holds our side (attempts, valid token) in memory. No CPU slot.
**Question:** does the rule in ADR-012-E2-1 and E2-2 notice every case where the wrong attempt landed?

| # | Case | Result, both modes |
|---|---|---|
| 1 | The send landed, our worker stopped | `landed`, nothing sent again, one action |
| 2 | The send never left | `not landed`, resent, one action |
| 3 | F1: the first send arrives between the read and the resend | The resend is refused, with a different error per mode. The next read says `conflict`, and so does the last poll |
| 4 | As 3, but our worker stops before the resend | `conflict` |
| 5 | The agent has already asked question 2 | `landed`, nothing sent again |
| 6 | As 3, and the resend is accepted as the answer to question 2 | `conflict` |
| 7 | The agent returns no history | Not landed: `conflict`, nothing sent. Landed: `landed` |
| 9 | A normal run with two questions and no retry, ids and attempts as in E2-3 | Both rounds count. **If "replaced" meant "any earlier attempt", both rounds would be `conflict`** (Technical Architect, R1) |
| 10 | Round 1 is retried and finishes. Its replaced send arrives in round 2 | Accepted by the server, one tool call refused, `conflict` |
| 8 | Read at once after an accepted send | **Cluster mode: "not landed" in 18 of 100** (five runs: 7, 3, 2, 2, 4 of 20). Local mode: 0 of 100 |

**A failure on the way.** The first two versions of the test read right after the send. In cluster mode, case 7 failed once and case 1 once, for the reason in case 8: an accepted answer isn't visible at once. The rule now waits until an attempt has a minimum age (30 s proposed, 300 ms in the test). With it, cases 1 to 8 passed in five runs in a row. Cases 9 and 10 were added in round 2 and run once in each mode, together with cases 1 to 8, all passed.

**Not measured:** a cluster with a real database and queue, and servers not built on a2a-go.

## Raw output (first of the five runs)

```text
=== RUN   Test1_Landed
=== RUN   Test1_Landed/cluster=false
    rule_test.go:189: retry reads                                    landed
    rule_test.go:176: staged=[tok1] refused=[]
    rule_test.go:192: last poll                                      landed
=== RUN   Test1_Landed/cluster=true
    rule_test.go:189: retry reads                                    landed
    rule_test.go:176: staged=[tok1] refused=[]
    rule_test.go:192: last poll                                      landed
--- PASS: Test1_Landed (4.21s)
    --- PASS: Test1_Landed/cluster=false (2.62s)
    --- PASS: Test1_Landed/cluster=true (1.59s)
=== RUN   Test2_NeverLeft
=== RUN   Test2_NeverLeft/cluster=false
    rule_test.go:202: retry reads                                    not landed
    rule_test.go:176: staged=[tok2] refused=[]
    rule_test.go:208: last poll                                      landed
=== RUN   Test2_NeverLeft/cluster=true
    rule_test.go:202: retry reads                                    not landed
    rule_test.go:176: staged=[tok2] refused=[]
    rule_test.go:208: last poll                                      landed
--- PASS: Test2_NeverLeft (3.05s)
    --- PASS: Test2_NeverLeft/cluster=false (1.46s)
    --- PASS: Test2_NeverLeft/cluster=true (1.59s)
=== RUN   Test3_LateFirstSend
=== RUN   Test3_LateFirstSend/cluster=false
    rule_test.go:218: retry 1 reads                                  not landed
    rule_test.go:222: resend error: task execution is already in progress
    rule_test.go:224: retry 2 reads                                  conflict
    rule_test.go:176: staged=[] refused=[tok1]
    rule_test.go:227: last poll (TASK_STATE_COMPLETED)               conflict
=== RUN   Test3_LateFirstSend/cluster=true
    rule_test.go:218: retry 1 reads                                  not landed
    rule_test.go:222: resend error: failed to create work item: failed to acquire a lease: lease for this type of job is already taken
    rule_test.go:224: retry 2 reads                                  conflict
    rule_test.go:176: staged=[] refused=[tok1]
    rule_test.go:227: last poll (TASK_STATE_COMPLETED)               conflict
--- PASS: Test3_LateFirstSend (2.78s)
    --- PASS: Test3_LateFirstSend/cluster=false (1.40s)
    --- PASS: Test3_LateFirstSend/cluster=true (1.38s)
=== RUN   Test4_LateFirstSendNoResend
=== RUN   Test4_LateFirstSendNoResend/cluster=false
    rule_test.go:176: staged=[] refused=[tok1]
    rule_test.go:240: retry reads                                    conflict
=== RUN   Test4_LateFirstSendNoResend/cluster=true
    rule_test.go:176: staged=[] refused=[tok1]
    rule_test.go:240: retry reads                                    conflict
--- PASS: Test4_LateFirstSendNoResend (2.59s)
    --- PASS: Test4_LateFirstSendNoResend/cluster=false (1.31s)
    --- PASS: Test4_LateFirstSendNoResend/cluster=true (1.28s)
=== RUN   Test5_SecondQuestion
=== RUN   Test5_SecondQuestion/cluster=false
    rule_test.go:251: retry reads (TASK_STATE_INPUT_REQUIRED)        landed
=== RUN   Test5_SecondQuestion/cluster=true
    rule_test.go:251: retry reads (TASK_STATE_INPUT_REQUIRED)        landed
--- PASS: Test5_SecondQuestion (0.49s)
    --- PASS: Test5_SecondQuestion/cluster=false (0.25s)
    --- PASS: Test5_SecondQuestion/cluster=true (0.24s)
=== RUN   Test6_ResendAnswersQuestion2
=== RUN   Test6_ResendAnswersQuestion2/cluster=false
    rule_test.go:263: resend error: <nil>
    rule_test.go:176: staged=[tok2] refused=[]
    rule_test.go:266: last poll (TASK_STATE_COMPLETED)               conflict
=== RUN   Test6_ResendAnswersQuestion2/cluster=true
    rule_test.go:263: resend error: <nil>
    rule_test.go:176: staged=[tok2] refused=[]
    rule_test.go:266: last poll (TASK_STATE_COMPLETED)               conflict
--- PASS: Test6_ResendAnswersQuestion2 (2.99s)
    --- PASS: Test6_ResendAnswersQuestion2/cluster=false (1.48s)
    --- PASS: Test6_ResendAnswersQuestion2/cluster=true (1.51s)
=== RUN   Test7_NoHistory
=== RUN   Test7_NoHistory/cluster=false
    rule_test.go:276: not landed, no history                         conflict
    rule_test.go:280: landed, no history, read at once               landed
    rule_test.go:283: landed, no history, read after a wait          landed
=== RUN   Test7_NoHistory/cluster=true
    rule_test.go:276: not landed, no history                         conflict
    rule_test.go:280: landed, no history, read at once               conflict
    rule_test.go:283: landed, no history, read after a wait          landed
--- PASS: Test7_NoHistory (1.00s)
    --- PASS: Test7_NoHistory/cluster=false (0.49s)
    --- PASS: Test7_NoHistory/cluster=true (0.51s)
=== RUN   Test8_VisibilityLag
=== RUN   Test8_VisibilityLag/cluster=false
    rule_test.go:300: read at once says "not landed" after an accepted send: 0 of 20
=== RUN   Test8_VisibilityLag/cluster=true
    rule_test.go:300: read at once says "not landed" after an accepted send: 7 of 20
--- PASS: Test8_VisibilityLag (3.83s)
    --- PASS: Test8_VisibilityLag/cluster=false (2.40s)
    --- PASS: Test8_VisibilityLag/cluster=true (1.42s)
```

## Code

Rerun: save as `rule_test.go` in an empty module, `go get github.com/a2aproject/a2a-go/v2@v2.9.0`, then `GOTOOLCHAIN=go1.27.5 go test -mod=mod -count=1 -v ./...`.

```go
// TICK-1341 (throwaway, never production): the revised retry rule of ADR-012-E2
// against a2a-go v2.9.0, local and cluster mode.
package spike

import (
	"context"
	"fmt"
	"iter"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/a2aproject/a2a-go/v2/a2asrv/eventqueue"
	"github.com/a2aproject/a2a-go/v2/a2asrv/taskstore"
	"github.com/a2aproject/a2a-go/v2/a2asrv/workqueue"
)

// tools: our tool surface. Only the current token may stage.
type tools struct {
	mu              sync.Mutex
	valid           string
	staged, refused []string
}

func (s *tools) set(t string) { s.mu.Lock(); s.valid = t; s.mu.Unlock() }
func (s *tools) stage(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t == s.valid {
		s.staged = append(s.staged, t)
	} else {
		s.refused = append(s.refused, t)
	}
}

// ag asks `questions` questions, then works for `think`, stages one action and completes.
type ag struct {
	s         *tools
	questions int
	think     time.Duration
}

func (a *ag) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		asked := 0
		if ec.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
		} else {
			for _, m := range ec.StoredTask.History {
				if m.Role == a2a.MessageRoleUser {
					asked++
				}
			}
			asked-- // the start message; the stored history already has this answer
		}
		if asked < a.questions {
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateInputRequired,
				a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart(fmt.Sprintf("q%d", asked+1)))), nil)
			return
		}
		if !yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil) {
			return
		}
		time.Sleep(a.think)
		tok, _ := ec.Message.Metadata["runToken"].(string)
		a.s.stage(tok)
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
	}
}
func (a *ag) Cancel(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCanceled, nil), nil)
	}
}

// ours: the state our database would hold for round 1.
type ours struct {
	t        *testing.T
	c        *a2aclient.Client
	s        *tools
	task     a2a.TaskID
	question string
	attempts int
}

func id(n int) string  { return fmt.Sprintf("round1-attempt%d", n) }
func tok(n int) string { return fmt.Sprintf("tok%d", n) }

func (o *ours) newAttempt() int { o.attempts++; o.s.set(tok(o.attempts)); return o.attempts }
func (o *ours) send(n int) error {
	_, err := o.c.SendMessage(context.Background(), &a2a.SendMessageRequest{
		Message: &a2a.Message{ID: id(n), TaskID: o.task, ContextID: "rk", Role: a2a.MessageRoleUser,
			Parts: a2a.ContentParts{a2a.NewTextPart("answer")}, Metadata: map[string]any{"runToken": tok(n)}},
		Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	return err
}

// read applies the revised E2-1 rule. noHistory simulates an agent that returns none.
func (o *ours) read(noHistory bool) (verdict string, state a2a.TaskState) {
	tk, err := o.c.GetTask(context.Background(), &a2a.GetTaskRequest{ID: o.task})
	if err != nil {
		o.t.Fatal(err)
	}
	var ids []string
	if !noHistory {
		for _, m := range tk.History {
			ids = append(ids, m.ID)
		}
	}
	for n := 1; n < o.attempts; n++ {
		if slices.Contains(ids, id(n)) {
			return "conflict", tk.Status.State // a superseded attempt landed
		}
	}
	current := slices.Contains(ids, id(o.attempts))
	moved := tk.Status.State != a2a.TaskStateInputRequired || (tk.Status.Message != nil && tk.Status.Message.ID != o.question)
	switch {
	case current, moved && o.attempts == 1:
		return "landed", tk.Status.State
	case moved:
		return "conflict", tk.Status.State // several attempts and no proof which one landed
	case !slices.Contains(ids, "start"):
		return "conflict", tk.Status.State // no history: "not landed" can't be shown
	}
	return "not landed", tk.Status.State
}

func start(t *testing.T, cluster bool, questions int) *ours {
	s := &tools{}
	var opts []a2asrv.RequestHandlerOption
	if cluster {
		opts = append(opts, a2asrv.WithClusterMode(a2asrv.ClusterConfig{QueueManager: eventqueue.NewInMemoryManager(),
			WorkQueue: workqueue.NewInMemory(nil), TaskStore: taskstore.NewInMemory(nil)}))
	}
	srv := httptest.NewServer(a2asrv.NewRESTHandler(a2asrv.NewHandler(&ag{s: s, questions: questions, think: 500 * time.Millisecond}, opts...)))
	t.Cleanup(srv.Close)
	c, err := a2aclient.NewFromEndpoints(context.Background(),
		[]*a2a.AgentInterface{a2a.NewAgentInterface(srv.URL, a2a.TransportProtocolHTTPJSON)},
		a2aclient.WithRESTTransport(&http.Client{Timeout: 10 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{Message: &a2a.Message{ID: "start", ContextID: "rk",
		Role: a2a.MessageRoleUser, Parts: a2a.ContentParts{a2a.NewTextPart("go")}}})
	if err != nil {
		t.Fatal(err)
	}
	tk := r.(*a2a.Task)
	return &ours{t: t, c: c, s: s, task: tk.ID, question: tk.Status.Message.ID}
}

func both(t *testing.T, f func(t *testing.T, cluster bool)) {
	for _, cl := range []bool{false, true} {
		t.Run(fmt.Sprintf("cluster=%v", cl), func(t *testing.T) { f(t, cl) })
	}
}
func want(t *testing.T, step, got, exp string) {
	t.Helper()
	t.Logf("%-46s %s", step, got)
	if got != exp {
		t.Errorf("%s: got %q, want %q", step, got, exp)
	}
}
func (o *ours) end(staged int) {
	time.Sleep(1200 * time.Millisecond)
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	o.t.Logf("staged=%v refused=%v", o.s.staged, o.s.refused)
	if len(o.s.staged) != staged {
		o.t.Errorf("staged %d, want %d", len(o.s.staged), staged)
	}
}

// 1: the send landed, our worker stopped before it knew.
func Test1_Landed(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 1)
		_ = o.send(o.newAttempt())
		time.Sleep(300 * time.Millisecond) // the rule's minimum age of an attempt
		v, _ := o.read(false)
		want(t, "retry reads", v, "landed")
		o.end(1)
		v, _ = o.read(false)
		want(t, "last poll", v, "landed")
	})
}

// 2: the send never left.
func Test2_NeverLeft(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 1)
		o.newAttempt()
		v, _ := o.read(false)
		want(t, "retry reads", v, "not landed")
		if err := o.send(o.newAttempt()); err != nil {
			t.Fatal(err)
		}
		o.end(1)
		v, _ = o.read(false)
		want(t, "last poll", v, "landed")
	})
}

// 3 (F1): the first send arrives between the read and the resend.
func Test3_LateFirstSend(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 1)
		o.newAttempt()
		v, _ := o.read(false)
		want(t, "retry 1 reads", v, "not landed")
		o.newAttempt()
		_ = o.send(1)
		time.Sleep(50 * time.Millisecond)
		t.Logf("resend error: %v", o.send(2))
		v, _ = o.read(false)
		want(t, "retry 2 reads", v, "conflict")
		o.end(0)
		v, st := o.read(false)
		want(t, fmt.Sprintf("last poll (%s)", st), v, "conflict")
	})
}

// 4 (Security): as 3, but our worker stops before the resend.
func Test4_LateFirstSendNoResend(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 1)
		o.newAttempt()
		o.newAttempt()
		_ = o.send(1)
		o.end(0)
		v, _ := o.read(false)
		want(t, "retry reads", v, "conflict")
	})
}

// 5 (Technical Lead): the agent has already asked question 2.
func Test5_SecondQuestion(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 2)
		_ = o.send(o.newAttempt())
		time.Sleep(200 * time.Millisecond)
		v, st := o.read(false)
		want(t, fmt.Sprintf("retry reads (%s)", st), v, "landed")
	})
}

// 6: late first send, question 2 asked, and the resend is taken as its answer.
func Test6_ResendAnswersQuestion2(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 2)
		o.newAttempt()
		o.newAttempt()
		_ = o.send(1)
		time.Sleep(200 * time.Millisecond)
		t.Logf("resend error: %v", o.send(2))
		o.end(1)
		v, st := o.read(false)
		want(t, fmt.Sprintf("last poll (%s)", st), v, "conflict")
	})
}

// 7 (F2): an agent that returns no history is never sent an answer twice.
func Test7_NoHistory(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		o := start(t, cl, 1)
		o.newAttempt()
		v, _ := o.read(true)
		want(t, "not landed, no history", v, "conflict")
		o2 := start(t, cl, 1)
		_ = o2.send(o2.newAttempt())
		v, _ = o2.read(true)
		t.Logf("%-46s %s", "landed, no history, read at once", v) // cluster mode: not visible yet
		time.Sleep(300 * time.Millisecond)
		v, _ = o2.read(true)
		want(t, "landed, no history, read after a wait", v, "landed")
	})
}

// 8: how long after an accepted send the answer stays invisible.
func Test8_VisibilityLag(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		late := 0
		for i := 0; i < 20; i++ {
			o := start(t, cl, 1)
			if err := o.send(o.newAttempt()); err != nil {
				t.Fatal(err)
			}
			if v, _ := o.read(false); v == "not landed" {
				late++
			}
		}
		t.Logf("read at once says \"not landed\" after an accepted send: %d of 20", late)
	})
}
```

## Cases 9 and 10

Raw output:

```text
=== RUN   Test9_NormalRounds
=== RUN   Test9_NormalRounds/cluster=false
    rounds_test.go:85: round 1 (TASK_STATE_INPUT_REQUIRED)            counts
    rounds_test.go:87:   same, if replaced meant any earlier attempt  conflict
    rounds_test.go:85: round 2 (TASK_STATE_WORKING)                   counts
    rounds_test.go:87:   same, if replaced meant any earlier attempt  conflict
    rule_test.go:180: staged=[tok3] refused=[]
    rounds_test.go:91: last poll (TASK_STATE_COMPLETED)               counts
=== RUN   Test9_NormalRounds/cluster=true
    rounds_test.go:85: round 1 (TASK_STATE_INPUT_REQUIRED)            counts
    rounds_test.go:87:   same, if replaced meant any earlier attempt  conflict
    rounds_test.go:85: round 2 (TASK_STATE_WORKING)                   counts
    rounds_test.go:87:   same, if replaced meant any earlier attempt  conflict
    rule_test.go:180: staged=[tok3] refused=[]
    rounds_test.go:91: last poll (TASK_STATE_COMPLETED)               counts
--- PASS: Test9_NormalRounds (3.92s)
    --- PASS: Test9_NormalRounds/cluster=false (2.04s)
    --- PASS: Test9_NormalRounds/cluster=true (1.89s)
=== RUN   Test10_LateSendInLaterRound
=== RUN   Test10_LateSendInLaterRound/cluster=false
    rounds_test.go:105: round 1 after a retry (TASK_STATE_INPUT_REQUIRED) counts
    rounds_test.go:107: late send error: <nil>
    rule_test.go:180: staged=[] refused=[tok2]
    rounds_test.go:110: last poll (TASK_STATE_COMPLETED)               conflict
=== RUN   Test10_LateSendInLaterRound/cluster=true
    rounds_test.go:105: round 1 after a retry (TASK_STATE_INPUT_REQUIRED) counts
    rounds_test.go:107: late send error: <nil>
    rule_test.go:180: staged=[] refused=[tok2]
    rounds_test.go:110: last poll (TASK_STATE_COMPLETED)               conflict
--- PASS: Test10_LateSendInLaterRound (3.07s)
    --- PASS: Test10_LateSendInLaterRound/cluster=false (1.55s)
    --- PASS: Test10_LateSendInLaterRound/cluster=true (1.53s)
```

Code, next to `rule_test.go`. In that file, `start` now calls `startWithID`, which takes the start message's id as a parameter and is otherwise the same function.

```go
// TICK-1341 (throwaway): E2-2 over a whole run. Ids hold round and attempt,
// and attempts count from 1 over the run, as in ADR-012-E2-3.
package spike

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

type sent struct{ round, attempt int }

func (s sent) id() string  { return fmt.Sprintf("round%d-attempt%d", s.round, s.attempt) }
func (s sent) tok() string { return fmt.Sprintf("tok%d", s.attempt) }

type wholeRun struct {
	o        *ours
	attempts []sent // attempts[0] is the start: round 0, attempt 1
}

func (w *wholeRun) open(round int) sent {
	s := sent{round, len(w.attempts) + 1}
	w.attempts = append(w.attempts, s)
	w.o.s.set(s.tok()) // revokes every earlier token
	return s
}
func (w *wholeRun) send(s sent) error {
	_, err := w.o.c.SendMessage(context.Background(), &a2a.SendMessageRequest{
		Message: &a2a.Message{ID: s.id(), TaskID: w.o.task, ContextID: "rk", Role: a2a.MessageRoleUser,
			Parts: a2a.ContentParts{a2a.NewTextPart("answer")}, Metadata: map[string]any{"runToken": s.tok()}},
		Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	return err
}

// counts applies E2-2. anyEarlier is the wrong reading of "replaced": every attempt but the current one.
func (w *wholeRun) counts(anyEarlier bool) (string, a2a.TaskState) {
	tk, err := w.o.c.GetTask(context.Background(), &a2a.GetTaskRequest{ID: w.o.task})
	if err != nil {
		w.o.t.Fatal(err)
	}
	var ids []string
	for _, m := range tk.History {
		ids = append(ids, m.ID)
	}
	cur, inRound := w.attempts[len(w.attempts)-1], 0
	for i, a := range w.attempts {
		if a.round == cur.round {
			inRound++
		}
		replaced := i+1 < len(w.attempts) && w.attempts[i+1].round == a.round
		if anyEarlier {
			replaced = i+1 < len(w.attempts)
		}
		if replaced && slices.Contains(ids, a.id()) {
			return "conflict", tk.Status.State
		}
	}
	if inRound == 1 || slices.Contains(ids, cur.id()) {
		return "counts", tk.Status.State
	}
	return "conflict", tk.Status.State
}

func startRun(t *testing.T, cl bool, questions int) *wholeRun {
	o := startWithID(t, cl, questions, sent{0, 1}.id())
	return &wholeRun{o: o, attempts: []sent{{0, 1}}}
}

const lag = 300 * time.Millisecond

// 9 (R1): two questions, nothing retried.
func Test9_NormalRounds(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		w := startRun(t, cl, 2)
		for round := 1; round <= 2; round++ {
			if err := w.send(w.open(round)); err != nil {
				t.Fatal(err)
			}
			time.Sleep(lag)
			v, st := w.counts(false)
			want(t, fmt.Sprintf("round %d (%s)", round, st), v, "counts")
			v, _ = w.counts(true)
			want(t, "  same, if replaced meant any earlier attempt", v, "conflict")
		}
		w.o.end(1)
		v, st := w.counts(false)
		want(t, fmt.Sprintf("last poll (%s)", st), v, "counts")
	})
}

// 10: round 1 is retried and finishes; its replaced send arrives in round 2.
func Test10_LateSendInLaterRound(t *testing.T) {
	both(t, func(t *testing.T, cl bool) {
		w := startRun(t, cl, 2)
		late := w.open(1) // never arrived in time
		if err := w.send(w.open(1)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(lag)
		v, st := w.counts(false)
		want(t, fmt.Sprintf("round 1 after a retry (%s)", st), v, "counts")
		w.open(2) // committed, not yet sent
		t.Logf("late send error: %v", w.send(late))
		w.o.end(0)
		v, st = w.counts(false)
		want(t, fmt.Sprintf("last poll (%s)", st), v, "conflict")
	})
}
```
