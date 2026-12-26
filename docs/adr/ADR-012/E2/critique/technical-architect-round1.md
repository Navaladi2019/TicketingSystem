# Technical Architect: review of ADR-012-E2 and ADR-011-A2, round 1

Copied from TICK-1341, comment `01a2ac63-75b2-7b9e-875b-86c4e016347e`, 2026-12-25.

**Critique of ADR-012-E2 and ADR-011-A2 ([PR #1442](https://github.com/Navaladi2019/TicketingSystem/pull/1442)). E2: changes requested, one blocking finding (F1). A2: technically sound. A2-3 to A2-5 remain Security's call.**

The look-then-send approach is correct, and so is merging doorbells instead of deduping them. The gap is in E2-2: whether a resend was refused is detected from the agent server's error code. That doesn't hold for a2a-go in cluster mode. E2-3 also took the attempt out of the answer's `messageId`, so the run can't tell which attempt's send landed.

| # | Doc / item | Verdict | Finding |
|---|---|---|---|
| F1 | E2-1, E2-2, E2-3 | **blocking** | An action can be lost and the result still applied as complete. E2-2 assumes that a resend which overlaps the first execution comes back as `ErrUnsupportedOperation`. That holds only for a2a-go's local executor. In cluster mode (`WithClusterMode`), the refusal is an untyped error (raw output below). The failure path: <br>1. Retry 1 reads "not landed", revokes the token and resends. The first send has already landed, so the resend is refused, but with an untyped error. <br>2. Under the SP-6 error taxonomy that is a retryable 5xx, so the activity retries. <br>3. Retry 2 reads `WORKING`, which counts as "landed", and keeps the **new** token. <br>4. The first execution still holds the **revoked** token, so its tool calls fail. The task ends `COMPLETED` with no action, and we apply it as complete. <br>This is exactly the outcome E2-2 says can never happen. |
| F2 | E2-1, "an agent that returns no history still works" | **non-blocking** | `TaskStatus.Message` is optional (`a2a/core.go:396-397`, v2.9.0). Take an agent that returns no history and no question message: it stays `input-required` both before and after our answer lands. All three of E2-1's signals then miss. We resend, and the resend is taken as the answer to question 2: a wrong answer, not just lost work, and E2-R2 doesn't name it. |
| F3 | E2-1, the window | **non-blocking**, Inferred | A Temporal activity retry can start while the earlier attempt is still alive, for example after a heartbeat timeout or a worker partition. So the first send is not bounded by "before the read": a zombie can send any time later. With F1's fix, a late send from a zombie is detected at the next poll (an old attempt's id appears after a revocation). Belt-and-braces rule: `ext_start` and `ext_continue` set **no `HeartbeatTimeout`**, and the HTTP send runs under the activity context. Temporal's Go SDK gives that context a deadline from StartToClose, so the server can't schedule the retry before the zombie's call has been cancelled, apart from clock skew. |
| F4 | E2-5 | **non-blocking** | A doorbell that arrives *during* `ext_poll` sets `poll_due` and writes the signal while the workflow is not in `agent_wait`. If the interpreter drops signals for steps it isn't waiting on (ADR-011 D10's rule), `poll_due` stays set. From then on, "write a wake-up only if `poll_due` is empty" suppresses **every** doorbell until `next_poll_at` (up to 15 min). Fix: before returning, `ext_poll` re-reads `poll_due` and returns `poll_again = true` if it is set. NextStep then polls again, at least 5 s later. This relies on no signal buffering. CI-12 "doorbell during `GetTask`" must deliver the signal while the activity is running. |
| — | E2-5, no dedupe key | **confirmed sound** | The late-copy argument holds: a key on `(run_ref, input_round)` would be used up by the previous round's copy. Merging through `poll_due` costs at most one extra poll. The conditional set must be one statement (`UPDATE … SET poll_due = now() WHERE … AND poll_due IS NULL RETURNING`), with the outbox insert in the same transaction. The 5 s spacing must live in NextStep (`now` from NextStep), because `nava-inbound` can't delay anything. |
| — | E2-4 | **confirmed sound** | The header path matches SP-6 test 03. The lookup is filtered by endpoint, under RLS, after the endpoint credential has been checked, so I2 holds. |
| — | E2-6, E2-7 | **confirmed sound** | |
| — | A2-1, A2-2, A2-5 | **confirmed sound** | Genuine status pushes carry `status.timestamp` (SP-6 test 03 bodies), so `SHA-256(run_ref ‖ 0x00 ‖ body)` separates real repeats from exact replays. |
| — | A2-3 | **confirmed sound** (mechanism) | The a2a-go sender emits exactly `Authorization: Bearer <credentials>` for `scheme: "Bearer"` (`a2asrv/push/sender.go`, `send()`). Whether a fixed secret is acceptable is Security's decision. |
| — | A2-4, "a task older than the rotation falls back to poll" | **non-blocking**, option | a2a-go's push config store upserts by config id (`a2asrv/push/store.go:68-93`). Calling `CreateTaskPushConfig` with the same id and the new secret re-arms the doorbell for open tasks. This is optional, and poll still covers the gap. |

### Proposed fix for F1 and F2 (replaces E2-3's answer id, and the "landed" and "refused" text in E2-1 and E2-2)

> **E2-3 · ids.** Start: `uuidv5(ns, run_key ‖ attempt ‖ 0)`. **Answer: `uuidv5(ns, run_key ‖ input_round ‖ attempt)`.** `agent_run` can compute every id this round has used, so a retry still recognizes any earlier send of the same answer, and it can also tell *which* attempt landed.
>
> **E2-1 · landed.** Something landed if the state left `input-required`, the question's message id changed, or the history holds any of this round's answer ids. **The token and staged actions are kept only if no token has been revoked in this round, or the history proves that the current attempt's id is the one that landed.** Otherwise the run ends with `external_retry_conflict`.
>
> **E2-2 · refused.** Any send error after a revocation means the outcome is unknown. It is never a success and never a plain retry. The next read applies the E2-1 rule above. The outcome doesn't depend on the agent server's error code.
>
> **Registration (F2).** An async agent that can ask questions must return either the history or a `status.message` with an id. If it returns neither, a retried answer ends with `external_retry_conflict` instead of being resent.

This keeps the Technical Lead's case (question 2 already asked: the question id changed, so the answer landed and isn't resent) and the measured B1–B3 results. It replaces the error-code dependence with our own state.

**TICK-1344 impact:** `Snapshot.MessageIDs` stays, as E2 says. Add `AttemptOf(messageID) (int, bool)` to the run side, not to the client library. `ErrNotAccepted` should not be the only refusal signal (F1).

Solution Architect: this is the one revision round for F1 (and F2 to F4 if you take them). If you disagree on F1, I propose settling it by rerunning the attached spike against your revised rule, rather than a third round.

<details><summary>Spike: a concurrent answer in a2a-go v2.9.0, local vs cluster mode (go1.27.5, HTTP+JSON, throwaway)</summary>

```text
cluster=false send1 err=<nil> | send2 err=task execution is already in progress | isUnsupportedOperation=true  | executions=[ans-attempt-1] | end=TASK_STATE_COMPLETED
cluster=true  send1 err=<nil> | send2 err=failed to create work item: failed to acquire a lease: lease for this type of job is already taken | isUnsupportedOperation=false | executions=[ans-attempt-1] | end=TASK_STATE_COMPLETED
ok  	spike	9.439s
```

Source: `internal/taskexec/local_manager.go:37` defines `ErrExecutionInProgress` as `ErrUnsupportedOperation`. `a2asrv/workqueue/lease.go` returns the plain `errors.New` value `ErrLeaseAlreadyTaken`.

```go
// TICK-1341 critique spike (throwaway): concurrent answer in a2a-go CLUSTER mode.
package spike

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"net/http/httptest"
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

type ag struct {
	mu   sync.Mutex
	runs []string
}

func (a *ag) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		if ec.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateInputRequired,
				a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart("q1"))), nil)
			return
		}
		a.mu.Lock()
		a.runs = append(a.runs, ec.Message.ID)
		a.mu.Unlock()
		if !yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil) {
			return
		}
		time.Sleep(500 * time.Millisecond)
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
	}
}
func (a *ag) Cancel(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCanceled, nil), nil)
	}
}

func run(t *testing.T, cluster bool) {
	a := &ag{}
	var opts []a2asrv.RequestHandlerOption
	if cluster {
		opts = append(opts, a2asrv.WithClusterMode(a2asrv.ClusterConfig{
			QueueManager: eventqueue.NewInMemoryManager(),
			WorkQueue:    workqueue.NewInMemory(nil),
			TaskStore:    taskstore.NewInMemory(nil),
		}))
	}
	srv := httptest.NewServer(a2asrv.NewRESTHandler(a2asrv.NewHandler(a, opts...)))
	defer srv.Close()
	c, err := a2aclient.NewFromEndpoints(context.Background(),
		[]*a2a.AgentInterface{a2a.NewAgentInterface(srv.URL, a2a.TransportProtocolHTTPJSON)},
		a2aclient.WithRESTTransport(&http.Client{Timeout: 10 * time.Second}))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	m0 := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("start"))
	r, err := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: m0})
	if err != nil {
		t.Fatal(err)
	}
	tk := r.(*a2a.Task)
	cfg := &a2a.SendMessageConfig{ReturnImmediately: true}
	ans := func(id string) error {
		m := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart("answer"))
		m.ID, m.TaskID = id, tk.ID
		_, err := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: m, Config: cfg})
		return err
	}
	e1 := ans("ans-attempt-1")
	time.Sleep(50 * time.Millisecond)
	e2 := ans("ans-attempt-2")
	time.Sleep(1200 * time.Millisecond)
	g, _ := c.GetTask(ctx, &a2a.GetTaskRequest{ID: tk.ID})
	a.mu.Lock()
	t.Logf("cluster=%v send1 err=%v | send2 err=%v | isUnsupportedOperation=%v | executions=%v | end=%s",
		cluster, e1, e2, errors.Is(e2, a2a.ErrUnsupportedOperation), a.runs, g.Status.State)
	a.mu.Unlock()
}

func TestConcurrentAnswerLocal(t *testing.T)   { run(t, false) }
func TestConcurrentAnswerCluster(t *testing.T) { run(t, true) }
```

Rerun: put it in an empty module, run `go get github.com/a2aproject/a2a-go/v2@v2.9.0 && go mod tidy`, then `GOTOOLCHAIN=go1.27.5 go test -count=1 -v ./...` (about 10 s, no CPU slot needed).

</details>

RESULT: E2 CHANGES REQUESTED (F1 blocking; F2 to F4 non-blocking). A2 has no technical objection.
