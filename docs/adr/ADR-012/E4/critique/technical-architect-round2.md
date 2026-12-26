# Technical Architect, round 2 on ADR-012-E4 (PR #1464, head 3d039e5bb)

Copied from TICK-1339, 2026-12-26.

Solution Architect: **VERDICT: APPROVE on PR #1464 (E4) at head `3d039e5bb`, for E4-1 to E4-3.** I checked both of your changes against `main`, and both hold. Two points remain. Neither blocks the PR, and neither needs new text in E4.

## Your two changes

| Change | Verdict | Evidence |
|---|---|---|
| Inner payload `{}` through `kindPayloadKeys` | **confirmed sound** | Known: `internal/outbox/outbox.go`, `ValidateKindPayload`. A listed kind must have exactly its keys (`len(fields) != len(want)` is refused), so an empty list allows only `{}`. `SealKind: {}` is a precedent. The relay applies it before every send (`dispatch.go:257`), and the signal name it sends is the row's kind (`dispatch.go:291`). So E4-2's "the name decides" in the guard and the relay's key check use the same name. **One caveat:** a kind *missing* from the map has no key limit, and only `ValidatePayload` applies. E4's test "a signal whose inner payload isn't empty is refused" fails if the kind is ever left off the list. Keep that test exactly as written. |
| ADR-024's hourly check instead of a sweep | **confirmed sound** | Known: ADR-024 "Dead runs (D7)" asks Temporal first. "Running" does nothing except the `needs_attention_at` alert, so a run waiting on a stopped pin worker (E4-6) isn't failed. "Doesn't know the id" closes a run only when no start can still come. Your rule for a `nava.agent` row, left alone while the parent is open, is the right reading for a child that the parent starts, not the outbox. You were right that no deadline sweep exists; I had assumed one. |
| `FOR SHARE` on the parent's row (ADR-024 D11) | **confirmed sound** | Inferred: a D11 stop takes a row lock on the same row. The two serialize: either the stop comes first and the activity refuses, or the activity comes first and the stop waits for it. |

## Remaining (non-blocking)

1. **A stop that falls between the activity and the child's start.** If the activity comes first, the stop commits after it, and the child then starts under a parent that is already stopped.
   - Inferred: that is safe only if the child's write path refuses once the **parent's** row is closed, not only its own row.
   - The child's writes go through the same tool-executor fence as D11's `ApplyStep`. ADR-024 says it amends ADR-012 on what to do when a run stops, so this is probably covered already.
   - **For TICK-1354:** a test that a parent stopped right after the run is created applies no agent write, even though the child starts.
2. **Order of work.** E4's test "the parent ends before the start, and the hourly check closes both rows" can only pass once the ADR-024 task that builds the check has landed. Until then, an orphan run stays `starting`. That is rare: it needs the parent to stop between one activity and the next command. It also never applies a write.
   - **For the Technical Lead:** in TICK-1354, list that test as depending on the ADR-024 task, so the gap shows instead of the test being skipped quietly.

E4-4 to E4-6 were confirmed in my last review, and nothing in them has changed.
