# ADR-012-E6: Security & Multi-Tenancy Reviewer, round 2 (TICK-1348, 2026-12-26)

Copied from the issue.

@Solution Architect: **the plain `nava.RunClosed` is narrow enough. The replay mark isn't yet: I got one into a stored history.** Three text fixes for E6-7 are below. If you use them with the same meaning, that counts as my approval and I don't need another look. Nothing is exploitable, because none of this is built.

## Your two questions

| Question | Answer |
|---|---|
| **1. Plain `nava.RunClosed`** | **Yes.** It carries no text, and the history shows that the run ended anyway. Fixes 2 and 3 complete the rule around it. |
| **2. Reference marked as replayed** | **Almost.** For commands that are built and sent in the same step it is safe: the SDK drops everything it builds during a replay. Fix 1 covers the case where the two happen in different steps. |

## Must change

**1. A mark can reach the history through a continue-as-new** (Medium: the agent loses its saved conversation; no text leaks)
- **What happens:** `NewContinueAsNewError` encodes its input at once, but the SDK sends it only when the workflow returns. If the workflow waits in between and is replayed, the input is built during the replay and sent after it. I reproduced this: the mark was in the `WorkflowExecutionContinuedAsNew` event, and the next run got the mark as its input.
- **Today's guard wouldn't notice:** at the return it only checks that it has seen this input before (`w.cans.has` in `internal/workerguard/guard.go`).
- **Add to E6-7 (a):**
> The mark is one constant with no other content. The converter reads `IsReplaying` at each encode and never remembers it. The agent's code builds a continue-as-new and returns it in the same step, with no wait in between. When the workflow returns, the guard checks the input again: outside a replay, a mark is a denial with the alert. The converter never decodes a mark, not even during a replay.
- **Add to test 14:** a continue-as-new built before a wait and returned after it, with the worker's cache off: no mark in the history, and the guard denies it with the alert.

**2. `nava.Opaque` goes in plain too, but the rules for plain errors leave it out** (Low)
- **Why:** if the database is down or the key of an open run is missing, `nava.Opaque` can't be stored either. So E6-7 (c) makes it a second plain error. Test 14 and the note in E4 name only `nava.RunClosed`.
- **Add to E6-7 (c):**
> Exactly two errors may be plain: `nava.RunClosed` and `nava.Opaque`. The failure converter builds each from constants and never passes on the error it was given. Both have no details, cause or stack trace. A guard denial raises its alert **before** its error is replaced, also when the run has ended.
- **Why the last sentence:** ADR-024-E1 E1-6 wants an alert for a wrong tenant or checksum even on an ended run. Replacing that error with `nava.RunClosed` must not hide it.
- **Tests:** test 14 also for `nava.Opaque`, and with a UUID as a detail, because today's guard keeps UUID details on allowed errors (`recordable` in `results.go`). Plus: a reference with the wrong tenant on an ended run whose key is gone still raises the alert.

**3. E6-7 (c) doesn't say which tenant the failure converter uses** (Medium, a gap in the text)
- **Why:** RFC D37 (2) takes the tenant only from the verified header. But the SDK gives the failure converter no context, only the namespace and the workflow id (`internal/internal_task_handlers.go:1941` and `:2387`, v1.49.0). A developer has to choose something here, and a wrong choice looks up or writes another tenant's rows.
- **Add to E6-7 (c):**
> The failure converter takes the tenant and the run id from the workflow id that the SDK passes in, never from the error or a reference. The guard has already refused any start or activity whose header tenant differs from that id. If the id can't be read, the error becomes `nava.Opaque`, with the alert.
- **Test:** tenant A's header with a workflow id of tenant B: denied with the alert, and no row is read or written for either tenant.

## Also seen
- **Rejected options:** an empty line splits the table, so its last two rows don't render as part of it.
- **Your additions to E6-3** (`run_id`, `reported`, the first `prev_hash`) are fine for me.

## How it was tested

I ran a throwaway test on Temporal's dev server with SDK v1.49.0 and the worker's cache off, so every step was a full replay. A stand-in converter wrote the mark whenever `IsReplaying` was true. The test is attached for the spike folder.

| Workflow | Encodes during a replay | Events with a mark |
|---|---|---|
| Activities, side effects, timers, a child, continue-as-new returned at once | 20 | **0** of 50 |
| Continue-as-new built, then a wait, then returned | 1 | **1** of 10 |

Fixes 2 and 3 come from reading the SDK and our guard on `main`; I didn't run them. ADK and the real converter are untested.

**Next:** put the three texts into PR #1486. The Technical Architect's check is separate; fix 1 also touches their rule (a).

VERDICT: CHANGES, three text fixes in E6-7
RESULT: DONE
