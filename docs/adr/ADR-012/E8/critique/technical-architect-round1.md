# Technical Architect, round 1

> Archived from TICK-2004, comment of 2027-01-01T05:03:22Z. "RFC-065" below is now RFC-068.

**Critique round 1, Technical Architect: RFC-065, question 2 and bypass paths.** The limit does cancel the HTTP request. The test below shows it. In production the request ends at **120 s**, not 130 s: the HTTP client's own timeout fires first, and the activity's 130 s deadline is the backstop. I found no path that reaches the model without going through `asking.prepare`, retries included. Two non-blocking text fixes, one non-blocking guard.

Read at `origin/TICK-1331/s38-agent-step` @ `6a3707b` (PR #1664 merged). Temporal Go SDK v1.49.0, googleadk v1.0.0, ADK v2.8.0, Go 1.27.5, Temporal dev server (CLI bundled with SDK 1.49.0), Windows 11.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | The time limit cancels the HTTP request (R4, Open 2) | **confirmed sound** | Spike below, with a real Temporal server and the real `openaicompat.Adapter` inside `googleadk.InvokeModel`. The fake model never answers, or sends 200 and then one byte every 500 ms. In every case the **server saw the client close the connection** at the limit. | Known |
| F2 | "runs until … 130 s" (R4) | **non-blocking**: the wording is wrong | With production settings (StartToClose 130 s, heartbeat 15 s, `openaicompat.New`), both the silent and the trickling call were closed at **1m59.99s**. The error was `model provider: timeout … context deadline exceeded`, not a StartToClose timeout. `http.Client.Timeout` = 120 s (`openaicompat.go:27`, `telemetry/outbound.go:230`) covers the whole request, body included. The Temporal deadline (`sdk internal/activity.go:490`, a local `context.WithDeadline` at `internal_task_handlers.go:2467`) covers the rest of the activity (prepare and record around the call). | Known |
| F3 | A retry passes the check again (R1 "retries included", test 3) | **confirmed sound** | Each Temporal attempt is a new `InvokeModel` → `stored.ask` → `Turns.Ask` → `asking.prepare` → `build` (`activities.go:173`, `turns.go:64-80`). Spike with 3 attempts: 3 activity entries, 3 HTTP requests, each closed at 2 s. So a check in `prepare`/`build` runs before every attempt. `OutboundClient.Do` (`outbound.go:245`) does no retry of its own, and the ADK model factory (`stored`) has no retry loop. | Known |
| F4 | No other path reaches the model | **confirmed sound** (today) | The only production `Provider.Chat` call is `turns.go:80`. The only caller of `Turns.Ask` is `adkhost/activities.go:173`. `openaicompat.New` and `a2a.New` aren't wired into any binary yet (`grep` outside `_test.go` finds nothing). A stored turn (`q.No < len(turns)`) returns its reply without a call. | Known |
| F5 | F4 stays true once S40, the design assistant (A1) and A2A (S41/S43) are wired | **non-blocking**: holds by discipline, not mechanically | Nothing stops a new caller from using `model.Provider.Chat` directly and skipping `prepare`. Proposal for the E8 PR: a `depguard` rule in `.golangci.yml` (or a test that lists importers) so that only `internal/ai/agent` may call `model.Provider.Chat`, and only `internal/ai/agent` and `cmd/` may import `openaicompat` and `a2a`. A1 and A2A then have to go through a check with the same settings read. | Inferred (none of these callers exists yet) |
| F6 | R4 "once the save has answered 200, no new check lets a call through" | **non-blocking**: holds, but say which call | `tenant_ai_settings` isn't locked by `prepare`. A `planSQL` that started before the save committed passes, and its request can go out just after the 200. That is the "checked just before" case, so the gap is **(end of the prepare transaction) + up to 120 s**, per attempt. Suggested R4 text below. | Known (code). Isolation is Read Committed as far as I can see (`tenancy.InTenantTx`, no option given), Inferred |
| F7 | A reply after the switch can still be stored (R4 with `record`) | **confirmed sound** as designed | `record` runs under `context.WithoutCancel` + 5 s (`turns.go:82`), so a reply that arrives just before the 120 s limit is still counted and stored. That only works if `readPlan` doesn't fail on the new columns, which the RFC already requires. Whether it *may* be stored is Security's question. | Known |
| F8 | A cancelled request stops the provider's work and cost | **non-blocking**: outside our control | Closing the connection is all the client can do. The provider may finish and bill. `count` already books the input estimate for `CodeTimeout` (`turns.go` `count`, TICK-1349). Nothing more leaves: the text left when the request was sent. | Known (our side), Inferred (provider side) |

## Proposed R4 text

> **What we promise (R4):** once the save has answered 200, no check that starts after it lets a call through. A call whose check ran before the save can still go out, and its HTTP request ends after at most **120 s** (`http.Client.Timeout` in `openaicompat`; the activity's 130 s deadline is the backstop, verified in TICK-2004). Each retry is checked again.

## Tests to add to the RFC's table

- **3b.** Off during a call that times out, with the fake model not answering → one request, the next attempt makes no request, `on_error`. This is the retry path F3 shows, with a switch added.
- A lint or importer test for F5 that fails when a package outside `internal/ai/agent` calls `Provider.Chat`.

No further spike is needed for question 2.

The spike is in [`../spikes/request-cancelled/README.md`](../spikes/request-cancelled/README.md).


VERDICT: **APPROVE WITH NON-BLOCKING CHANGES.** Question 2 is settled: the request is cancelled, at 120 s. Fix the R4 wording (F2, F6), add test 3b, and add the F5 guard in the E8 PR. Nothing blocks.
