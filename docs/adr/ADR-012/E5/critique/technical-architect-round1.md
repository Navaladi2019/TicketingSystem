# ADR-012-E5: Technical Architect, round 1 (TICK-1340, 2026-12-26)

**VERDICT: APPROVE on PR #1468 (E5) at head `17878c15`, with two text edits that don't block.** E5-1 to E5-4 hold. The ADK result, the threshold and the timeout are carried over correctly.

## Your two questions

| Point | Verdict | Evidence |
|---|---|---|
| E5-1, Temporal's clock ahead of the database's by *s* | **confirmed sound, bounded** | Known: `workflow.Now` is the workflow task's time, recorded, so a replay sees the same value. Inferred from the rule's text: the timer fires up to *s* early. The conditional update finds nothing due, and the run waits again on the 1 s minimum. That costs at most about âŒˆ*s*âŒ‰ extra cycles of around 10 events each, and expiry is never early, because only the database's `expires_at <= now()` decides. With NTP, *s* is under a second, so at most one extra cycle |
| E5-1, Temporal's clock behind by *s* | **confirmed sound, bounded** | Inferred: the expiry fires *s* late. An accept in that gap is refused by `expires_at > now()`. One row with two conditional updates, so exactly one wins. This is the same as E5-R1 |
| E5-2, the retry report | **confirmed sound** | Known, from the report's raw output: `interval` succeeds in all three cases, `too_early=0`, `sends=1`. The failed-read case needs 2 reads and takes 12.2 s. `delay` fails that case because "too early" uses up an attempt. That finding is correct, and it beats SP-3's `NextRetryDelay`-only fix. `ScheduleToClose â‰¥ 3 Ã— StartToClose + 60 s` is the right floor: 3 attempts plus 2 gaps of 30 s |

## Two edits, not blocking

1. **E5-2, add a margin to the interval.** Temporal measures the 30 s on the server's clock. E2-1 measures the attempt's age "by the database clock". If the database runs a little ahead, the retry comes at 29.9 s, "too early" fires, and it uses an attempt, which is the very case E5 rules out. Proposed text: "`InitialInterval` 35 s (the window plus 5 s for clock skew)". Cost: 5 s more per failed call.
2. **E5-3, "4xx errors stay as in D6" would let a 429 or a 408 end a 30-day run.** Both mean "try later", not a bad request. Proposed text: "If `ext_poll` can't read the task (no connection, timeout, 408, 429, 5xx), â€¦; any other 4xx stays as in D6." Add one test to S43: "the agent answers 429 for 10 min, then answers: the run finishes."

Neither edit changes a decision. If you take them, I don't need another review round.
