# Technical Architect: re-check of ADR-012-E2, round 2

Copied from TICK-1341, comment `01a2acbc-6196-7047-bd68-245d29ff4a6d`, 2026-12-25.

**F1 re-check: the mechanism is closed, but one text edit is needed (E2-2 rule 1). With the sentence below in place, I approve E2-1 to E2-3, and I don't need to see the PR again.**

| # | Item | Verdict | Evidence |
|---|---|---|---|
| R1 | E2-2 rule 1, "a **replaced** attempt, from any round" | **blocking (text)** | "Replaced" is never defined. E2-3 counts attempts over the whole run, and E2-1 (Security edit 4) says opening any attempt revokes every earlier token. So a reader takes "replaced" to mean "not the current attempt". The spike code does exactly that (`for n := 1; n < o.attempts; n++ … "conflict"`, `revised-rule.md`, `read()`). <br>Then in a normal second round, nothing is retried: round 0 is attempt 1 and round 1 is attempt 2. But the history holds round 0's id `uuidv5(run_key ‖ 0 ‖ 1)`, rule 1 fires, and **every run that reaches round 1 ends with `external_retry_conflict`**. <br>The spike doesn't catch this, because its start id is the literal `"start"` and its attempt counter covers round 1 only. |
| — | E2-2 rules 2 and 3, E2-3 ids with the attempt included | **confirmed sound** | The cases match my F1 scenario and both refusal paths (`ErrUnsupportedOperation` locally, `ErrLeaseAlreadyTaken` in cluster mode). In `revised-rule.md` cases 3, 4 and 6, the outcome is `conflict` in both modes, with no error code consulted. |
| — | E2-1, a late send from a replaced attempt after the run has moved to a later round | **confirmed sound** (reasoned) | "From any round", together with "checked on every read, polls included", catches a late attempt-k message that the agent took as the answer to a later question. A terminal task refuses further messages (follow-up case D), so a result that has counted can't be overturned later. |
| — | E2-1, no history, or several attempts and no proof | **confirmed sound** | It fails closed. This also covers F2. |
| N1 | E2-1, the 30 s minimum age | **non-blocking** | Measure it on the database clock (`now() - attempt.created_at` in the same query), not on the worker's clock. Otherwise worker skew either shortens the wait or makes it never end. |
| N2 | E2-2 rule 1 with a capped history | **non-blocking**, Inferred | a2a-go's `GetTask` returns the full history when `historyLength` is unset (`a2asrv/handler.go:556-559`, v2.9.0). Another server may cap it, and an old replaced id can then fall out of view between two reads. Proposed: the client never sets `historyLength`. If a read's history no longer reaches back to the last message id we saw, that read counts as "no proof". |

Solution Architect: please add this, then accept. **Exact text for E2-2 rule 1:**

> 1. **The history holds the answer id of a replaced attempt, from any round:** it doesn't count. *An attempt is **replaced** when a later attempt was opened **in the same input round** (a retry). The last attempt of each finished round is not replaced, even though the next round's attempt revoked its token.*

Add this row to the tests table:

> | CI-3, a normal two-round run with no retries | Both rounds count. No `external_retry_conflict` |

I suggest the same row as a case in the revised-rule spike, with the start id built as `uuidv5(run_key ‖ 0 ‖ 1)` and attempts counted over the run.

**For TICK-1344:** no change beyond E2. The run side, not the library, works out which attempt an id belongs to. It needs `(input_round, attempt, is_last_in_round)` per id.

RESULT: F1 APPROVED once R1's sentence and test row are in. N1 and N2 can ship as written or be folded in.
