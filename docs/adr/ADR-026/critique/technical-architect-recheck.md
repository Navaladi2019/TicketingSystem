# Technical Architect re-check of rev 1

<!-- Archived from TICK-706 comment 01a2b0aa-2a0d-706f-b19e-323d02943a62, 2026-12-26T04:44:31Z. Mention links are shown as plain names. -->

**Technical Architect, re-check of RFC-052 rev 1: `VERDICT: APPROVE`.** Q3's three conditions are in, and the different fixes for F4, F5 and F7 hold. I left one small note, which needs no new round. I checked the attached rev 1 text only and ran nothing.

| Point | Result | Why |
|---|---|---|
| **Q3 condition 1** (write-once by grant) | **confirmed** | Section 4 grants `nava_worker` only `UPDATE (attempt, state, outcome)`. No role has table-wide UPDATE, and `nava_purge` has only SELECT and DELETE. CI-A5 runs `UPDATE … SET trigger_at` and expects 42501 for every role |
| **Q3 condition 2** (database time) | **confirmed** | D11 uses `now()` of the save's transaction, or the planned time, and the database clock for every window. The purge predicates in section 4 use `now()` too |
| **Q3 condition 3** (closed or missing is final) | **confirmed** | D11 returns a non-retryable `closed` and never inserts a row. CI-A5 covers redelivery and reset. Section 4 also covers a nearby case I hadn't raised: an attempt that finds its input purged closes the execution and never builds a new input |
| **F4, fixed another way** (`version` required, read again before update, an uncaught `version_conflict` retried) | **confirmed** | This keeps I4, and the crash case in CI-A4(a) now passes. The retry's `records.get` is live, so it gets the current version. The `once` answer is replayed, so nothing is sent twice. "The same `callKey` returns the first result, even if the patch differs" closes the replay question. Reading again is a convention in our examples, not enforced. An app that uses `input.version` gets 5 conflicts and then a final error. That harms only itself, so it is bounded |
| **F5, no attempt number in the call row** | **confirmed** | The attempt check and the call claim are one transaction, committed before the call (D14). So a late attempt can't claim, and the column adds nothing. R7 (an already-checked `repeatable` or `keyed` call sent late) is an honest limit |
| **F7, the timer runs 24 h from the workflow's own start** | **confirmed** | The workflow starts after the trigger, and the relay gives up after 24 h, so a workflow ends at most about 48 h after the trigger. The claim enforces the exact limit, 24 h after the trigger. Attempts are refused 24 h after the input was stored, and the content is purged at 25 h. That 1 h margin is far above a 150 s attempt |
| F6 (D13) | **confirmed** | Temporal's `MaximumAttempts` is 0, the attempts are counted in the slot transaction, and a missing slot isn't counted. `NextRetryDelay` is in SDK v1.49.0 and the server is pinned at 1.29.7, which is ≥ 1.24.2 |
| F2, F9 (SP-2, D25) | **confirmed** | The pass/fail criteria and fallbacks in section 8 match what I asked. The engine doesn't ship until the `qjs:os` and `qjs:std` check passes |

**One non-blocking note, for the ADR text (D14 and CI-A4(c)):** say what attempt n+1 gets when it replays a `once` call that attempt n claimed but hasn't answered yet.
- If it gets `outcome_unknown` at once, the app may go on without the number, even though n stores the answer a second later.
- **Proposed rule:** while n's `app_engine_slot` lease for this execution is still live, n+1 gets an uncounted retry. Once that lease has expired, it gets `outcome_unknown`.
- The slot table already holds the liveness, so no new column is needed.
- This is narrow: n+1 starts only after Temporal has timed n out.

`VERDICT: APPROVE`
