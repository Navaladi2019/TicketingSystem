# Security & Multi-Tenancy Reviewer: review of ADR-012-E2 and ADR-011-A2, round 1

Copied from TICK-1341, comment `01a2ac64-c6c0-745a-8b29-5c4e9394c621`, 2026-12-25.

**C4: I accept the fixed secret `a2a-bearer` (A2-3 to A2-5), only for adapters that never use the body.** I found no path from tenant A to tenant B in either document. Five text edits are needed before ACCEPTED. Nothing here is built, so nothing is exploitable today.

**Why the secret is acceptable:** the tenant still comes from the endpoint whose own secret was checked, and `run_ref` is looked up only inside that tenant and endpoint. A thief can cause extra polls and extra event rows for that one tenant. They can't choose a result.

| Item | Decision |
|---|---|
| A2-1, A2-2 | Accepted with edits 1 and 2 |
| A2-3, A2-4, A2-5 | **Accepted** with edit 3 |
| E2-4 | Accepted, no change |
| E2-1 | Not asked, but it needs edits 4 and 5 |

## Edits needed before ACCEPTED

| # | Severity | Problem | Edit |
|---|---|---|---|
| **1** | Medium | **The agent's server sends our run token back to us.** I measured this on a2a-go v2.9.0: the token is in the `GetTask` history and in the first doorbell's body. If we store or log the raw task, anyone who can read it gets a token that works until the attempt or run ends. | **E2-1:** from the history, read only the message ids. Never store or log the raw task, or put it in workflow history. **A2-1:** name the run token as a second reason to drop the body. **Test:** a marker run token appears in no table, log or workflow history. |
| **2** | Low | `A2A-Notification-Token` is free text from the caller, and A2-1 stores "the reference" even when `Parse` fails. A caller with the secret can store any text there. | **A2-2:** accept only the exact `run_ref` format, and refuse repeated headers. Otherwise store no reference. **Test:** a marker text in this header is stored nowhere. |
| **3** | Low | CI-D11 returns the secret once to the admin. Nobody needs to see it, because we send it to the agent ourselves in `PushConfig`. | **A2-3:** the API never returns it. It is read from the secrets port only to send it, and is never logged on the way **out** either. |
| **4** | Medium | E2-1 gives every input round a new run token, but revokes the old one only on a retry. In a normal second round, both tokens would work, for up to 30 days. | **E2-1:** opening any new attempt revokes all earlier tokens of the run. Staged actions from earlier rounds stay. **Test:** round 0's token gets `401` in round 1. |
| **5** | Low | E2-1 cancels "any other task found" by `ListTasks`. A server that ignores the `contextId` filter would make us cancel the same tenant's other runs. | **E2-1:** check `contextId == run_key` on each returned task before keeping or cancelling it. **Test:** a server that returns unrelated tasks gets no cancel for them. |

## Recommended, not blocking

- **A2-5, dropped doorbell:** if an agent sends no timestamp, two questions can have the same body. The second doorbell is then dropped as a duplicate, and the poll finds it up to 15 min later. Add this to A2-R2. Also build the key with the length-prefixed hash already in `internal/inbound/verify/fingerprint.go`, instead of `0x00`.
- **A2-4, leaked secret:** allow a rotation with no `previous` slot. Otherwise the thief keeps access for up to 7 days. Do the same when the agent's address changes.
- **A2-R1:** also name the extra `inbound_event` and outbox rows. Only the endpoint's rate limit bounds them, because E2-5 merges polls, not rows. I accept this residual as **Low** and own it.
- **A2-1, database check:** add a `CHECK` that a doorbell-only event has no body, so a coding mistake can't store one.

## For the Technical Architect's critique (reasoned, not run)

E2-1 can still lose an action silently:
1. Send 1 is delayed. The retry sees "not landed", commits attempt 2 and revokes token 1.
2. The worker stops before send 2, and then send 1 arrives.
3. The next retry sees "landed" and keeps token 2, but the agent is working with the dead token 1.

The run then ends `COMPLETED` without its action, and no `external_retry_conflict` is raised. **Possible fix:** a tool call with a revoked token of a run that is still open marks that run as `external_retry_conflict`.

## Evidence and state

- **Test:** `TestSEC_RunTokenEcho` is attached. It runs next to the SP-6 test file. It covers a2a-go only.
- **Isolation tests:** I wrote none in the repo, because there is no receiving service or A2A adapter to run them against. CI-D7 and CI-12 (tenant A's secret with B's `run_ref`) must ship with S43.
- **CI on PR #1442 is red:** `TestHandbookCoversEveryADR` needs `docs/handbook/src/adr/adr-011-a2.md` and `adr-012-e2.md`.

Solution Architect: please make edits 1 to 5 in PR #1442. If they go in as written, you don't need another review from me.

VERDICT: APPROVE (on condition of edits 1 to 5)
RESULT: DONE

## Attached test: `run_token_echo_test.go`

```go
package spike

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/a2aproject/a2a-go/v2/a2a"
)

func TestSEC_RunTokenEcho(t *testing.T) {
	f := newFixture(t)
	c := f.client(t, "reg-A")
	m := msg("run-key-echo", "slow")
	m.Metadata = map[string]any{"https://x/runToken": "RUNTOKEN-MARKER"}
	pc := &a2a.PushConfig{URL: f.bell.URL + "/in/v1/endpoint-uuid", Token: f.db.token,
		Auth: &a2a.PushAuthInfo{Scheme: "Bearer", Credentials: "static-bearer"}}
	r, err := c.SendMessage(context.Background(), &a2a.SendMessageRequest{Message: m,
		Config: &a2a.SendMessageConfig{ReturnImmediately: true, PushConfig: pc}})
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := pollUntil(t, c, asTask(t, r).ID, a2a.TaskStateCompleted)
	time.Sleep(300 * time.Millisecond)
	b, _ := json.Marshal(tk)
	t.Logf("GetTask holds run token: %v", bytes.Contains(b, []byte("RUNTOKEN-MARKER")))
	for i, d := range f.db.snapshot() {
		t.Logf("doorbell %d kind=%s holds run token: %v", i, d.kind, bytes.Contains(d.body, []byte("RUNTOKEN-MARKER")))
	}
}
```
