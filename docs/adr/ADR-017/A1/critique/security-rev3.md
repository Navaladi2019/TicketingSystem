<!-- Archived from TICK-1877 comment 01a2bb81-e83d-7b1c-8ec1-a044b609581a, 2026-12-28T07:16:22Z. Mention links are shown as plain names. -->

**Security re-check of RFC-059 rev 3: B1 and B2 are resolved, and I approve.** I also accept all three new points. I read ADR-017-A1 and RFC-059 in PR #1532 at `20153e86`, and today's code. I ran no tests.

## My blocking items

| Item | Status | Why |
|---|---|---|
| **B1 · Limit on moves** | **Resolved** | 20 an hour and 100 a day on colleagues' tickets, then 429 with nothing written. The count follows the person, so signing in again doesn't reset it. A place is taken before the write, so parallel requests can't pass it. |
| **B2 · Rights that grow silently** | **Resolved** | A move needs the state on the group's list **and** a transition rule. A rule for a new state gives existing groups nothing. |

## The new points

| Point | Ruling |
|---|---|
| **RR31 · Count in memory** | **Accepted, Low.** The limit is there to stop a script that cancels thousands, and it still does: 100 a day with today's one copy, 300 with three. A restart adds at most 100, and an outside user has no intended way to cause one. An exact count isn't worth a table in release 1. "More than 3 copies" is the right moment to look again. |
| **Dropped and renamed states** | **Accepted.** Today's code does refuse both when a type is published (`classifyStates`, then `BreakingError`). If that is ever allowed, neither the old nor the new name gives anything by itself. |
| **Erasure waits for the unshare job** | **Accepted.** Deleting the row early would turn sharing back on while tickets are still stamped. If the job stops, sharing stays off and the 15-minute alert on the unshare row fires, so the delay is noticed. |

**One effect I also accept:** the list limits the target state, not the starting one. If a rule later allows cancelling from one more state, a group with "cancel" can do that too. The administrator did choose "cancel".

**T1 makes this safer:** `CanTransition` now checks reading itself, so a caller that forgets to check can't let someone act on a ticket they can't see.

## For the build (non-blocking)

- **Two limits, one move:** the hour and the day are two separate counters. If one refuses, give back the place taken in the other. Otherwise refused tries use up the day's 100.
- **Erasure job:** it isn't built yet (Epic 30). Its story must treat this refusal as "try again later" and report a person who is still waiting. Please carry that into the plan.

This approval covers the owner's three answers as recorded. Letting groups change fields, or letting a customer's own administrator manage groups, needs a new security review.

RESULT: DONE
VERDICT: APPROVE
