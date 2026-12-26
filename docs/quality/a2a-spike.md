---
title: "SP-6: A2A v1.x round trips and the Go SDK pin"
spike: SP-6 (RFC-030 §10)
issue: TICK-1341 (P13-03)
adr: ADR-012 D4 (RFC-030 D8 to D13), D5 (RFC-030 D12)
measured: 2026-12-25
versions: "github.com/a2aproject/a2a-go/v2 v2.9.0 (A2A protocol 1.0), Go 1.27.5 windows/amd64"
author: Technical Architect
---

# SP-6: A2A v1.x round trips and the Go SDK pin

**Verdict: the A2A path holds, with four design changes.** Sync, async poll, async push, two `input-required` rounds, cancel and the `contextId` lookup all work against the a2a-go v2.9.0 reference server over HTTP+JSON. **`contextId` lookup on retry: YES** (`ListTasks{contextId}`, scoped to the caller). Four things the RFC assumed do not hold:

1. **messageId is not an idempotency key.** A resent new-task message makes a second task. A resent answer to `input-required` is kept out of the history, but the agent runs again. RFC D13 guards retried *starts* only, so a retried `ext_continue` can still stage the same action twice.
2. **Push bodies carry result data.** Every task event is pushed (4 deliveries for one task), and the artifact event holds the full result text.
3. **The push body has no place for our `run_ref`.** The body is the fixed A2A `StreamResponse`. The only per-task field the client controls is `PushConfig.token`, which arrives in the `A2A-Notification-Token` header.
4. **Stock A2A senders can use none of the D27 schemes.** The a2a-go push sender sends a static `Authorization: Bearer|Basic <credentials>` and `A2A-Notification-Token`, and nothing else. Under D12 as written, every agent built on the reference SDK runs poll-only.

**SDK pin:** `github.com/a2aproject/a2a-go/v2 v2.9.0`, Apache-2.0. Use the SDK. Do not write a thin client. Production code imports only `a2a`, `a2aclient` and `a2aclient/agentcard`. `a2asrv` is used only in tests, as the fake agent.

## Setup

| Item | Value |
|---|---|
| SDK | `github.com/a2aproject/a2a-go/v2 v2.9.0`, published 2026-11-17, commit `c746bfd5e4db3806d423d0cea15dbf0919f9bbfa`, `a2a.Version = "1.0"` |
| Licence | Apache-2.0 (`LICENSE` in the module root) |
| Go | 1.27.5 (repo toolchain). The SDK needs Go 1.26 or later. |
| Server | a2a-go `a2asrv.NewHandler` + `NewRESTHandler` (HTTP+JSON binding), in-memory task store, `push.NewInMemoryStore` + `push.NewHTTPPushSender{AllowPrivateNetworks: true}` (loopback test only) |
| Client | `a2aclient.NewFromEndpoints(..., TransportProtocolHTTPJSON)`, `WithRESTTransport(http.Client)` with a Bearer round-tripper |
| Caller identity | Server interceptor maps `Authorization: Bearer <name>` to `a2asrv.User`. Two callers, `reg-A` and `reg-B` |
| Doorbell | A test receiver that stands in for `nava-inbound` at the protocol level: constant-time `A2A-Notification-Token` check, uniform 401, SHA-256(body) dedupe |
| Machine | Windows 11, 16 logical CPUs. No timing claims are made, so no CPU slot was needed. |
| Framework-built agent | **Not run.** No Python or ADK toolchain on the runner, so it was not cheap. Agents built on other SDKs are **Inferred** below and are not measured. |

## Answers per item

Known means observed in the run or cited from SDK v2.9.0 source. Inferred means reasoned but not run.

| # | Item | Verdict | Evidence (test, raw line) | K/I |
|---|---|---|---|---|
| 1 | Sync call | **confirmed sound** | `TestSP6_01_Sync`: `state=TASK_STATE_COMPLETED ctx=run-key-sync artifacts="RESULT-sync"`. The client-supplied `contextId` is kept for a new task (`a2asrv/agentexec.go:303-306`). | Known |
| 2 | Async, poll | **confirmed sound** | `TestSP6_02_AsyncPoll`: `returnImmediately` gives `TASK_STATE_SUBMITTED`, then `completed after 13 GetTask calls`. | Known |
| 3 | Async, push | **non-blocking** (data in the doorbell) | `TestSP6_03_AsyncPush`: 4 deliveries for one task (`task` SUBMITTED, `statusUpdate` WORKING, `artifactUpdate` with `"RESULT-slow SECRET-FIELD=4111"`, `statusUpdate` COMPLETED). `result data present in push body: true`. Headers: `Authorization: Bearer <credentials>` and `A2A-Notification-Token`. No signature header. | Known |
| 4 | Second `input-required` round | **confirmed sound** | `TestSP6_04`: `round 1 … "question-1"`, `round 2 … "question-2"`, then `COMPLETED … after 3 user turns`. The task id is unchanged across continuations. | Known |
| 5 | Cancel | **confirmed sound** | `TestSP6_05`: a working task gives `TASK_STATE_CANCELED`. Cancelling it again gives `err=<nil>` (idempotent in the reference server, not `TaskNotCancelable`). Another caller gets `task not found`. | Known |
| 6 | `contextId` lookup on retry (D13) | **confirmed sound: YES** | `TestSP6_06`: a fresh client with the same credential runs `ListTasks(contextId=run_key)` and gets `1 task(s)`, the orphan `TASK_STATE_WORKING`, which it then cancels. Another caller gets `0 task(s)`. Tasks are filtered by authenticated user (`a2asrv/taskstore/inmemory.go:226-233`). Agents with no `ListTasks` or no caller scoping use the D13 cancel fallback. | Known (a2a-go). Inferred for other servers |
| 7 | `messageId` dedupe | **blocking for async continue (D13)** | `TestSP6_07`: the same `messageId` on a new task gives `task1=…183 task2=…8c8 same=false` and `tasks in context: 2`. The same `messageId` on a continuation gives `2 user turns` (history deduped) but `executions started: 3`, so the agent ran again. Source: `agentexec.go:244-246` skips the history append only. | Known |
| 8 | Push/poll race | **non-blocking** (design note) | `TestSP6_08`, 20 runs of sync+push: `terminal doorbell before SendMessage returned in 19`, and `doorbell after result already known in 20`. A doorbell can arrive before we have stored `remote_task_id`, and nearly always arrives after the poll already knows the result. | Known |
| 9 | D27 schemes for push | **verify-by-spike for non-Go servers. Known no for a2a-go** | `a2asrv/push/sender.go` (v2.9.0) `send()`: it sets `Content-Type`, `A2A-Notification-Token` = `PushConfig.Token`, and `Authorization` for `bearer` or `basic` only. `hmac-sha256`: **no** (no `webhook-id`/`webhook-timestamp`/`webhook-signature`, and no body signing). `mtls-pinned`: **no** in the stock `HTTPPushSender` (it builds its own `http.Client` with no client-certificate option, though a custom `push.Sender` could). `provider-jwt`: **no** (nothing in the push path mints a JWT, and `a2acrypto` signs agent cards only). | Known (a2a-go). Inferred for others |
| 10 | Forged and replayed doorbells (protocol level) | **non-blocking**, given D12's data-free doorbell | `TestSP6_09`: forged with no token gives `401`, wrong token `401`. **Forged body with the right (stolen) token gives `202`**, because the token is not bound to the body. Exact replay gives `200`, `dupes=1`, caught only by SHA-256(body) dedupe. The protocol has no timestamp or nonce, so no replay window can be checked. | Known |
| 11 | Version negotiation | **confirmed sound** | `TestSP6_01`: the server saw `a2a-version-headers=[1.0]` from the SDK client. | Known |

## Design changes (for the Solution Architect)

**C1 (from item 7): close the retried-continue gap in D13.** Today a retried `ext_continue` re-runs the remote agent under the same attempt and run token, so it can stage the same comment twice. That is the failure D13 names. Options:

- (a) Treat every `ext_continue` retry as a new attempt: revoke the token and void actions staged under the previous attempt *in the current input round*. This reuses D13's mechanism.
- (b) The tool surface dedupes staged actions on `(tenant_id, run_id, input_round, action_fingerprint)`.
- (c) Check-then-send: `GetTask` first, and resend only if our `messageId` is missing from the history. This only narrows the window, because the first send may still be in flight.

The cheapest mechanical fix is (a). **The review found that (a) alone is not enough: see the review addendum below.**

**C2 (from items 3 and 9): the `run_ref` goes in `PushConfig.token`, not in the body.** The D12 text "the doorbell body carries an opaque `run_ref`" cannot be met, because the body is the fixed A2A `StreamResponse`. Proposed: `PushConfig.token = run_ref` (a 128-bit random value, per run and input round), received as the `A2A-Notification-Token` header. The consumer resolves it under RLS, filtered by `endpoint_id`. The body's `taskId` and `state` are untrusted hints. They may filter which deliveries signal (terminal and `input-required` only), because a lie costs at most one extra poll or one missed signal, and the poll backoff (15 min cap) catches a missed one.

**C3 (from item 3): do not keep push bodies.** The `artifactUpdate` push holds the result. `adapter.Parse` should keep only `taskId`, `contextId`, `state` and the delivery hash, and drop the body. On a parse failure, ADR-011 D10's "unparsed event with the raw body" must store the hash only for this adapter, or result text lands in `inbound_event` outside `agent_turn` retention.

**C4 (from item 9): decide doorbell auth for real A2A agents.** As D12 is written, agents on stock SDKs run poll-only. Options:

- (a) Accept poll-only as the default and keep push for agents that add a D27 scheme themselves. Cost: up to 15 min latency at the backoff cap.
- (b) An ADR-011 amendment adding a doorbell-only scheme, `a2a-bearer`: a 256-bit endpoint-unique static secret in `Authorization: Bearer`, fingerprinted as `hmac-sha256` is (pepper), and allowed only for adapters whose payload is never used (D12). Replay protection becomes SHA-256(body) dedupe, with no timestamp window. A forged doorbell with a stolen secret gets at most one extra `GetTask`, with our credential, for a run on that endpoint.

This is Security's call under ADR-011, raised through the Solution Architect.

**C5 (from item 8, no ADR change): the consumer needs no remote task id.** D12's dedupe key `(tenant_id, registration_id, remote_task_id, input_round)` may meet a doorbell before `remote_task_id` is stored (19 of 20 in the sync+push case). Key it on `(tenant_id, run_ref, input_round)` instead. `ext_poll` with no stored task id calls `FindByRunKey` first.

## Review addendum (Technical Lead, 2026-12-25)

I reran the nine tests from the code below: 9 PASS in 15 s, same results (item 8 gave 20 of 20 instead of 19). One extra probe changes the advice on C1.

**C1(a) is not enough on its own, and as the ARP profile stands it makes things worse.** The profile derives `messageId` from `attempt`. If a continue retry is a new attempt, the resent answer gets a new `messageId`, so the agent does not recognise it. When the first send did arrive and the agent has moved on to its next question, the resent answer is recorded as the answer to **that** question:

```
send 1 of answer-1: state=TASK_STATE_INPUT_REQUIRED q="question-2" turns=2
send 2 of answer-1: state=TASK_STATE_COMPLETED artifacts="RESULT-ask after 3 user turns" turns=3
```

A person never saw question 2, and the run completed. Voiding staged actions does not undo that.

**Proposed for the Solution Architect's C1 decision** (reasoned, not run):

1. The continue `messageId` does not include `attempt`: `uuidv5(ns, run_key ‖ input_round)`, stable across retries of one answer.
2. A retried `ext_continue` calls `GetTask` first. If our `messageId` is in the history, the answer was delivered: do not resend, go back to polling. This needs the agent to return history, so it is one more ARP field to require.
3. Only if it is missing, resend as a new attempt (C1(a): revoke the token, void this round's staged actions). This covers the first send still being in flight.

**Until C1, C2 and C4 are decided**, the `messageId`, `taskPushNotificationConfig` and doorbell auth rows of the ARP profile, and `StartRequest.Push`, are proposals. `Snapshot.UserTurns` alone cannot answer step 2: `Snapshot` would also need the user `messageId`s from the history.

**For P13-06:** the SDK quotes a non-JSON error body in its error text (`internal/rest/rest.go`, `FromRESTError`), so the adapter must map errors to its enum and never wrap the SDK error (RFC D6). The pin-list row lands in `docs/pins.md` with the `go.mod` change, in P13-06.

<details><summary>Probe code (add to the spike test file)</summary>

```go
func TestSP6_10_ContinueRetryNewMessageID(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	ctx := context.Background()
	r, err := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: msg("x-run", "ask")})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	for i := 1; i <= 2; i++ {
		m := msg("x-run", "answer-1") // a new messageId each time
		m.TaskID = tk.ID
		r, err = c.SendMessage(ctx, &a2a.SendMessageRequest{Message: m})
		if err != nil {
			t.Fatal(err)
		}
		k := asTask(t, r)
		t.Logf("send %d of answer-1: state=%s q=%q artifacts=%q turns=%d", i, k.Status.State, text(k.Status.Message), artifactText(k), userTurns(k))
	}
}
```

</details>

## ARP profile (A2A 1.0, the profile P13-06 and S41/S43 implement)

| Field | Rule |
|---|---|
| Binding | HTTP+JSON (`TransportProtocolHTTPJSON`). The pinned card must list an HTTP+JSON interface, otherwise registration fails with 422. Header `A2A-Version: 1.0`. |
| Card | Fetched once at registration through the egress guard (`agentcard.NewResolver(guardedClient)`, **never** `agentcard.DefaultResolver`, which has its own unguarded client), with a body cap, then pinned and hashed (D9). Signed cards are verified with `a2acrypto.Verifier` when present. |
| `message.messageId` | Deterministic: `uuidv5(ns, run_key ‖ attempt ‖ input_round)`. It gives history dedupe only, never execution dedupe (item 7). |
| `message.contextId` | `run_key`. Required. The agent must honour it on a new task. |
| `message.role`, `parts` | `ROLE_USER`. At least one part. Subject data as a `DataPart`, with masked fields absent (CI-6). |
| `message.metadata` | `{"<profile-extension-uri>/runToken": "<opaque token>"}`. It is the only place the run token travels, and it is never logged (SEC-N6). |
| `configuration.returnImmediately` | `false` for sync (D10), `true` for async (D11). |
| `configuration.taskPushNotificationConfig` | Push-capable async registrations only: `url = https://<inbound host>/in/v1/{endpoint_id}`, `token = run_ref` (C2), `authentication = {scheme: "Bearer", credentials: <endpoint secret>}` **only if C4(b) is adopted**. |
| Agent must implement | `SendMessage`, `GetTask`, `CancelTask`. `ListTasks` filtered by `contextId` and scoped to the caller is needed for the D13 lookup. Without it, the registration is marked `lookup = false` and D13 uses cancel-once-known. `capabilities.pushNotifications = true` for push. |
| Doorbell auth | Today none of D27 is reachable with stock SDKs (item 9). Push-capable means the agent uses a D27 scheme, or C4(b). |

## Client surface for P13-06 (`internal/ai/a2a`)

It is pure. It has no database and no Temporal, and it wraps `a2aclient.Client`. The transport is an `http.Client` built from the egress guard (D17), with a `RoundTripper` that caps response bodies. The SDK limits only error bodies (`internal/rest/rest.go:324`) and decodes success bodies with no limit.

```go
package a2a // internal/ai/a2a

type Config struct {
    HTTP          *http.Client // egress-guarded, redirects off, per-call timeout
    MaxBodyBytes  int64        // response cap (SEC-N2)
}

type Snapshot struct {
    TaskID    string
    ContextID string
    State     State  // submitted|working|input-required|auth-required|completed|failed|canceled|rejected
    Question  string // status message text on input-required
    Artifacts []Artifact
    UserTurns int    // input_round check
}

type StartRequest struct {
    RunKey, MessageID, RunToken string
    Parts       []Part
    Async       bool        // returnImmediately
    Push        *PushTarget // nil = poll-only: {URL, RunRef, Bearer}
}

type Client interface {
    FetchCard(ctx context.Context, baseURL string) (card *a2a.AgentCard, sha256 [32]byte, err error)
    Start(ctx context.Context, card *a2a.AgentCard, r StartRequest) (Snapshot, error)
    Continue(ctx context.Context, card *a2a.AgentCard, taskID, runKey, messageID, runToken string, parts []Part) (Snapshot, error)
    Get(ctx context.Context, card *a2a.AgentCard, taskID string) (Snapshot, error)
    FindByRunKey(ctx context.Context, card *a2a.AgentCard, runKey string) ([]Snapshot, error) // ListTasks{contextId}; ErrLookupUnsupported
    Cancel(ctx context.Context, card *a2a.AgentCard, taskID string) (Snapshot, error)        // idempotent on terminal
}
```

Error taxonomy, mapped from SDK sentinels:

- Retryable: `a2a.ErrTaskNotFound` on `Get` right after `Start` (consistency), transport errors, 5xx.
- Non-retryable: `ErrVersionNotSupported`, 401/403 (bad outbound credential), `ErrInvalidParams`, `ErrUnsupportedOperation` (continuing a terminal task).
- `FindByRunKey` returns `ErrLookupUnsupported` for 404/`ErrUnsupportedOperation` on `ListTasks`.

The P13-06 tests are the nine `TestSP6_*` cases below, rewritten against `Client` with an `a2asrv` fake.

## Pin-list entry (to paste)

| Module | Version | Licence | Reason | Known broken |
|---|---|---|---|---|
| `github.com/a2aproject/a2a-go/v2` | v2.9.0 | Apache-2.0 | A2A 1.0 client for ADR-012 D8. Production imports `a2a`, `a2aclient` and `a2aclient/agentcard` only. Their non-std deps are `google/uuid` v1.6.0 and `x/mod`, both already in our `go.mod` at the same or newer versions. The module adds `a2aproject/a2a-go v0.3.15` (compat), `google/jsonschema-go` and `go-cmp` to the graph, and bumps none of grpc, protobuf or genproto (ours are newer). Measured in SP-6 on 2026-12-25. | v1.0.0-alpha.* and v0.3.x speak A2A 0.3 (`blocking`, not `returnImmediately`). Do not use them. |

## How to rerun

```sh
mkdir sp6 && cd sp6
printf 'module spike\n\ngo 1.27.0\n' > go.mod
# save the test below as a2a_spike_test.go
GOTOOLCHAIN=go1.27.5 go get github.com/a2aproject/a2a-go/v2@v2.9.0 && go mod tidy
GOTOOLCHAIN=go1.27.5 go test -count=1 -v -run SP6 ./...
```

Expected: 9 PASS in about 16 s. The `t.Logf` lines above are the raw results.

<details><summary>Spike code: <code>a2a_spike_test.go</code> (throwaway, never production)</summary>

```go
// SP-6 (TICK-1341) throwaway spike: A2A v1.0 round trips against the a2a-go v2.9.0
// reference server, over the HTTP+JSON (REST) binding. Never production code.
package spike

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"iter"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"
	"github.com/a2aproject/a2a-go/v2/a2asrv"
	"github.com/a2aproject/a2a-go/v2/a2asrv/push"
)

// ---------- reference agent ----------

type agent struct{}

func text(m *a2a.Message) string {
	if m == nil {
		return ""
	}
	for _, p := range m.Parts {
		if t := p.Text(); t != "" {
			return t
		}
	}
	return ""
}

func userTurns(t *a2a.Task) int {
	n := 0
	if t == nil {
		return 0
	}
	for _, m := range t.History {
		if m.Role == a2a.MessageRoleUser {
			n++
		}
	}
	return n
}

var execCount sync.Map // contextID -> *int (executions started)

func (agent) Execute(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		v, _ := execCount.LoadOrStore(ec.ContextID, new(int))
		*(v.(*int))++
		mode := text(ec.Message)
		if ec.StoredTask == nil {
			if !yield(a2a.NewSubmittedTask(ec, ec.Message), nil) {
				return
			}
			if strings.HasPrefix(mode, "ask") {
				mode = "ask"
			}
		} else {
			mode = "ask" // continuation of an input-required task
		}
		switch {
		case mode == "sync":
			yield(a2a.NewArtifactEvent(ec, a2a.NewTextPart("RESULT-sync")), nil)
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
		case mode == "slow":
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil)
			time.Sleep(300 * time.Millisecond)
			yield(a2a.NewArtifactEvent(ec, a2a.NewTextPart("RESULT-slow SECRET-FIELD=4111")), nil)
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
		case mode == "block":
			yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateWorking, nil), nil)
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
				yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
			}
		case mode == "ask":
			// round 1 and 2 ask, the third user turn completes
			switch n := userTurns(ec.StoredTask) + boolInt(ec.StoredTask == nil); {
			case n <= 2:
				q := a2a.NewMessageForTask(a2a.MessageRoleAgent, ec, a2a.NewTextPart("question-"+itoa(n)))
				yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateInputRequired, q), nil)
			default:
				yield(a2a.NewArtifactEvent(ec, a2a.NewTextPart("RESULT-ask after "+itoa(n)+" user turns")), nil)
				yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCompleted, nil), nil)
			}
		}
	}
}

func (agent) Cancel(ctx context.Context, ec *a2asrv.ExecutorContext) iter.Seq2[a2a.Event, error] {
	return func(yield func(a2a.Event, error) bool) {
		yield(a2a.NewStatusUpdateEvent(ec, a2a.TaskStateCanceled, nil), nil)
	}
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
func itoa(n int) string { return strconv.Itoa(n) }

// authInterceptor maps "Authorization: Bearer <user>" to an authenticated a2asrv.User,
// standing in for the enterprise agent's own auth of OUR outbound credential.
type authInterceptor struct {
	a2asrv.PassthroughCallInterceptor
	mu       sync.Mutex
	versions []string
}

func (a *authInterceptor) Before(ctx context.Context, cc *a2asrv.CallContext, req *a2asrv.Request) (context.Context, any, error) {
	if v, ok := cc.ServiceParams().Get("authorization"); ok && len(v) > 0 {
		cc.User = a2asrv.NewAuthenticatedUser(strings.TrimPrefix(v[0], "Bearer "), nil)
	}
	if v, ok := cc.ServiceParams().Get(a2a.SvcParamVersion); ok {
		a.mu.Lock()
		a.versions = append(a.versions, strings.Join(v, ","))
		a.mu.Unlock()
	}
	return ctx, nil, nil
}

// ---------- doorbell receiver (protocol-level stand-in for nava-inbound) ----------

type delivery struct {
	at      time.Time
	headers http.Header
	body    []byte
	state   string
	kind    string
}

type doorbell struct {
	mu       sync.Mutex
	token    string // expected A2A-Notification-Token (endpoint-unique, 256-bit in prod)
	seen     map[string]bool
	accepted []delivery
	refused  int
	dupes    int
}

func (d *doorbell) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	got := r.Header.Get("A2A-Notification-Token")
	d.mu.Lock()
	defer d.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(got), []byte(d.token)) != 1 {
		d.refused++
		http.Error(w, "unauthorized", http.StatusUnauthorized) // uniform 401
		return
	}
	k := sha256.Sum256(body)
	key := hex.EncodeToString(k[:])
	if d.seen[key] {
		d.dupes++
		w.WriteHeader(http.StatusOK) // 200 duplicate, nothing written
		return
	}
	d.seen[key] = true
	var sr struct {
		StatusUpdate *struct {
			Status struct{ State string } `json:"status"`
		} `json:"statusUpdate"`
		ArtifactUpdate json.RawMessage `json:"artifactUpdate"`
		Task           json.RawMessage `json:"task"`
	}
	_ = json.Unmarshal(body, &sr)
	dl := delivery{at: time.Now(), headers: r.Header.Clone(), body: body}
	switch {
	case sr.StatusUpdate != nil:
		dl.kind, dl.state = "statusUpdate", sr.StatusUpdate.Status.State
	case sr.ArtifactUpdate != nil:
		dl.kind = "artifactUpdate"
	case sr.Task != nil:
		dl.kind = "task"
	}
	d.accepted = append(d.accepted, dl)
	w.WriteHeader(http.StatusAccepted)
}

func (d *doorbell) snapshot() []delivery {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]delivery(nil), d.accepted...)
}

// ---------- fixture ----------

type fixture struct {
	srv  *httptest.Server
	bell *httptest.Server
	db   *doorbell
	ai   *authInterceptor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ai := &authInterceptor{}
	h := a2asrv.NewHandler(agent{},
		a2asrv.WithCallInterceptors(ai),
		a2asrv.WithPushNotifications(push.NewInMemoryStore(),
			push.NewHTTPPushSender(&push.HTTPSenderConfig{AllowPrivateNetworks: true, FailOnError: false})),
	)
	mux := http.NewServeMux()
	mux.Handle("/", a2asrv.NewRESTHandler(h))
	f := &fixture{srv: httptest.NewServer(mux), ai: ai,
		db: &doorbell{token: "tok-endpoint-unique-0123456789abcdef", seen: map[string]bool{}}}
	f.bell = httptest.NewServer(f.db)
	t.Cleanup(func() { f.srv.Close(); f.bell.Close() })
	return f
}

type bearerRT struct{ user string }

func (b bearerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.user)
	return http.DefaultTransport.RoundTrip(r)
}

func (f *fixture) client(t *testing.T, user string) *a2aclient.Client {
	t.Helper()
	hc := &http.Client{Transport: bearerRT{user}, Timeout: 15 * time.Second}
	c, err := a2aclient.NewFromEndpoints(context.Background(),
		[]*a2a.AgentInterface{a2a.NewAgentInterface(f.srv.URL, a2a.TransportProtocolHTTPJSON)},
		a2aclient.WithRESTTransport(hc))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func msg(ctxID, body string) *a2a.Message {
	m := a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(body))
	m.ContextID = ctxID
	return m
}

func asTask(t *testing.T, r a2a.SendMessageResult) *a2a.Task {
	t.Helper()
	tk, ok := r.(*a2a.Task)
	if !ok {
		t.Fatalf("want *a2a.Task, got %T", r)
	}
	return tk
}

func artifactText(tk *a2a.Task) string {
	var s []string
	for _, a := range tk.Artifacts {
		for _, p := range a.Parts {
			s = append(s, p.Text())
		}
	}
	return strings.Join(s, "|")
}

func pollUntil(t *testing.T, c *a2aclient.Client, id a2a.TaskID, want a2a.TaskState) (*a2a.Task, int) {
	t.Helper()
	for i := 1; i <= 100; i++ {
		tk, err := c.GetTask(context.Background(), &a2a.GetTaskRequest{ID: id})
		if err != nil {
			t.Fatal(err)
		}
		if tk.Status.State == want {
			return tk, i
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("task %s never reached %s", id, want)
	return nil, 0
}

// ---------- 1. sync ----------

func TestSP6_01_Sync(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{Message: msg("run-key-sync", "sync")})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	t.Logf("sync: state=%s ctx=%s artifacts=%q a2a-version-headers=%v", tk.Status.State, tk.ContextID, artifactText(tk), f.ai.versions)
	if tk.Status.State != a2a.TaskStateCompleted || tk.ContextID != "run-key-sync" {
		t.Fatalf("sync failed: %+v", tk.Status)
	}
}

// ---------- 2. async, poll ----------

func TestSP6_02_AsyncPoll(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{
		Message: msg("run-key-poll", "slow"), Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	t.Logf("poll: first response state=%s id=%s", tk.Status.State, tk.ID)
	if tk.Status.State.Terminal() {
		t.Fatalf("ReturnImmediately returned a terminal task")
	}
	done, polls := pollUntil(t, c, tk.ID, a2a.TaskStateCompleted)
	t.Logf("poll: completed after %d GetTask calls, artifacts=%q", polls, artifactText(done))
}

// ---------- 3. async, push ----------

func TestSP6_03_AsyncPush(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	pc := &a2a.PushConfig{URL: f.bell.URL + "/in/v1/endpoint-uuid", Token: f.db.token,
		Auth: &a2a.PushAuthInfo{Scheme: "Bearer", Credentials: "static-bearer-we-issued"}}
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{
		Message: msg("run-key-push", "slow"),
		Config:  &a2a.SendMessageConfig{ReturnImmediately: true, PushConfig: pc}})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	pollUntil(t, c, tk.ID, a2a.TaskStateCompleted)
	time.Sleep(300 * time.Millisecond)
	ds := f.db.snapshot()
	for i, d := range ds {
		t.Logf("push %d: kind=%s state=%s auth=%q token-hdr-set=%v sig-hdrs=[webhook-signature=%q] body=%s",
			i, d.kind, d.state, d.headers.Get("Authorization"), d.headers.Get("A2A-Notification-Token") != "",
			d.headers.Get("Webhook-Signature"), d.body)
	}
	if len(ds) == 0 {
		t.Fatal("no push delivered")
	}
	var leaked bool
	for _, d := range ds {
		leaked = leaked || bytes.Contains(d.body, []byte("SECRET-FIELD"))
	}
	t.Logf("push: %d deliveries for one task; result data present in push body: %v", len(ds), leaked)
}

// ---------- 4. two input-required rounds ----------

func TestSP6_04_TwoInputRequiredRounds(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	ctx := context.Background()
	r, err := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: msg("run-key-ask", "ask")})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	id := tk.ID
	for round := 1; round <= 2; round++ {
		if tk.Status.State != a2a.TaskStateInputRequired {
			t.Fatalf("round %d: want input-required, got %s", round, tk.Status.State)
		}
		t.Logf("round %d: input-required, agent asked %q", round, text(tk.Status.Message))
		ans := msg("run-key-ask", "answer-"+itoa(round))
		ans.TaskID = id
		r, err = c.SendMessage(ctx, &a2a.SendMessageRequest{Message: ans})
		if err != nil {
			t.Fatal(err)
		}
		tk = asTask(t, r)
		if tk.ID != id {
			t.Fatalf("continuation changed task id %s -> %s", id, tk.ID)
		}
	}
	t.Logf("after 2 answers: state=%s artifacts=%q history=%d", tk.Status.State, artifactText(tk), len(tk.History))
	if tk.Status.State != a2a.TaskStateCompleted {
		t.Fatalf("want completed, got %s", tk.Status.State)
	}
}

// ---------- 5. cancel ----------

func TestSP6_05_Cancel(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	ctx := context.Background()
	r, err := c.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: msg("run-key-cancel", "block"), Config: &a2a.SendMessageConfig{ReturnImmediately: true}})
	if err != nil {
		t.Fatal(err)
	}
	tk := asTask(t, r)
	ct, err := c.CancelTask(ctx, &a2a.CancelTaskRequest{ID: tk.ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("cancel working task: state=%s", ct.Status.State)
	if ct.Status.State != a2a.TaskStateCanceled {
		t.Fatalf("want canceled, got %s", ct.Status.State)
	}
	_, err = c.CancelTask(ctx, &a2a.CancelTaskRequest{ID: tk.ID})
	t.Logf("cancel again (terminal): err=%v isNotCancelable=%v", err, errors.Is(err, a2a.ErrTaskNotCancelable))
	// cancel by another credential
	_, err = f.client(t, "reg-B").CancelTask(ctx, &a2a.CancelTaskRequest{ID: tk.ID})
	t.Logf("cancel by other caller: err=%v", err)
}

// ---------- 6. contextId lookup on retry ----------

func TestSP6_06_ContextIDLookupOnRetry(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	runKey := "tenant-x:run-0001:step-7"
	// attempt 1 starts the task, then "crashes" before persisting the remote task id.
	c1 := f.client(t, "reg-A")
	if _, err := c1.SendMessage(ctx, &a2a.SendMessageRequest{
		Message: msg(runKey, "block"), Config: &a2a.SendMessageConfig{ReturnImmediately: true}}); err != nil {
		t.Fatal(err)
	}
	// attempt 2: fresh client, same credential, only run_key known.
	c2 := f.client(t, "reg-A")
	lr, err := c2.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: runKey})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ListTasks(contextId=run_key) same caller: %d task(s)", len(lr.Tasks))
	if len(lr.Tasks) != 1 {
		t.Fatalf("contextId lookup failed: %d tasks", len(lr.Tasks))
	}
	orphan := lr.Tasks[0]
	t.Logf("found orphan id=%s state=%s", orphan.ID, orphan.Status.State)
	// other caller must not see it
	lrB, err := f.client(t, "reg-B").ListTasks(ctx, &a2a.ListTasksRequest{ContextID: runKey})
	t.Logf("ListTasks(contextId=run_key) other caller: %d task(s), err=%v", lenTasks(lrB), err)
	// D13: cancel the orphan
	ct, err := c2.CancelTask(ctx, &a2a.CancelTaskRequest{ID: orphan.ID})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("orphan cancelled: %s", ct.Status.State)
}

func lenTasks(r *a2a.ListTasksResponse) int {
	if r == nil {
		return 0
	}
	return len(r.Tasks)
}

// ---------- 7. messageId dedupe ----------

func TestSP6_07_MessageIDDedupe(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	ctx := context.Background()
	m := msg("run-key-dedupe", "sync")
	m.ID = "fixed-message-id-1"
	r1, err1 := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: m})
	r2, err2 := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: m})
	if err1 != nil || err2 != nil {
		t.Logf("errors: %v / %v", err1, err2)
	}
	if err1 == nil && err2 == nil {
		t1, t2 := asTask(t, r1), asTask(t, r2)
		t.Logf("new-task resend, same messageId: task1=%s task2=%s same=%v", t1.ID, t2.ID, t1.ID == t2.ID)
	}
	lr, _ := c.ListTasks(ctx, &a2a.ListTasksRequest{ContextID: "run-key-dedupe"})
	t.Logf("tasks in context after resend: %d", lenTasks(lr))

	// continuation resend: same messageId to an input-required task
	r, _ := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: msg("run-key-dedupe2", "ask")})
	tk := asTask(t, r)
	ans := msg("run-key-dedupe2", "answer-1")
	ans.ID, ans.TaskID = "fixed-answer-id", tk.ID
	ra, erra := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: ans})
	rb, errb := c.SendMessage(ctx, &a2a.SendMessageRequest{Message: ans})
	ta := asTaskOrNil(ra)
	tb := asTaskOrNil(rb)
	t.Logf("continuation resend same messageId: 1st state=%v err=%v; 2nd state=%v err=%v", st(ta), erra, st(tb), errb)
	if tb != nil {
		t.Logf("history after duplicate answer: %d user turns (2 means deduped)", userTurns(tb))
	}
	v, _ := execCount.Load("run-key-dedupe2")
	t.Logf("executions started in that context: %d", *(v.(*int)))
}

func asTaskOrNil(r a2a.SendMessageResult) *a2a.Task { tk, _ := r.(*a2a.Task); return tk }
func st(tk *a2a.Task) any {
	if tk == nil {
		return nil
	}
	return tk.Status.State
}

// ---------- 8. push / poll race ----------

func TestSP6_08_PushPollRace(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	pc := &a2a.PushConfig{URL: f.bell.URL + "/in/v1/endpoint-uuid", Token: f.db.token}
	var raceA, raceB int
	for i := 0; i < 20; i++ {
		f.db.mu.Lock()
		f.db.accepted = nil
		f.db.mu.Unlock()
		r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{
			Message: msg("run-key-race-"+itoa(i%10)+string(rune('a'+i)), "sync"),
			Config:  &a2a.SendMessageConfig{PushConfig: pc}})
		returned := time.Now()
		if err != nil {
			t.Fatal(err)
		}
		tk := asTask(t, r)
		time.Sleep(100 * time.Millisecond)
		ds := f.db.snapshot()
		for _, d := range ds {
			if d.state == string(a2a.TaskStateCompleted) && d.at.Before(returned) {
				raceA++ // terminal doorbell before the caller learned the task id
			}
		}
		if tk.Status.State == a2a.TaskStateCompleted && len(ds) > 0 {
			raceB++ // result already known via response AND doorbell(s) arrive: must be idempotent
		}
	}
	t.Logf("20 sync+push runs: terminal doorbell before SendMessage returned in %d; doorbell after result already known in %d", raceA, raceB)
}

// ---------- 9. forged and replayed doorbells ----------

func TestSP6_09_ForgedAndReplayedDoorbell(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	pc := &a2a.PushConfig{URL: f.bell.URL + "/in/v1/endpoint-uuid", Token: f.db.token}
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{
		Message: msg("run-key-forge", "slow"), Config: &a2a.SendMessageConfig{ReturnImmediately: true, PushConfig: pc}})
	if err != nil {
		t.Fatal(err)
	}
	pollUntil(t, c, asTask(t, r).ID, a2a.TaskStateCompleted)
	time.Sleep(200 * time.Millisecond)
	ds := f.db.snapshot()
	if len(ds) == 0 {
		t.Fatal("no genuine push")
	}
	genuine := ds[len(ds)-1]
	post := func(tok string, body []byte) int {
		req, _ := http.NewRequest(http.MethodPost, f.bell.URL+"/in/v1/endpoint-uuid", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if tok != "" {
			req.Header.Set("A2A-Notification-Token", tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	forgedBody := bytes.Replace(genuine.body, []byte("COMPLETED"), []byte("FAILED"), 1)
	t.Logf("forged, no token: %d", post("", forgedBody))
	t.Logf("forged, wrong token: %d", post("guess", forgedBody))
	t.Logf("forged body, right (stolen) token: %d  <- protocol cannot detect: token is not bound to body", post(f.db.token, forgedBody))
	t.Logf("exact replay: %d (dupes=%d) <- only caught by body-hash dedupe, no timestamp/nonce in protocol", post(f.db.token, genuine.body), f.db.dupes)
	t.Logf("refused=%d", f.db.refused)
}
```

</details>
