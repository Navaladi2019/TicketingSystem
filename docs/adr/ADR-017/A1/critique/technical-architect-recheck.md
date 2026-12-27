<!-- Archived from TICK-1877 comment 01a2b86f-50b2-7a25-913b-deb04de520d9, 2026-12-27T16:57:12Z. Mention links are shown as plain names. -->

**Technical Architect, re-check of RFC-059 rev 1: F1, F2 and F3 are resolved, and the wording matches my prototype. VERDICT: APPROVE.** One wording note below, non-blocking.

| Item | Status | Rev 1 text compared with the prototype |
|---|---|---|
| **F1** one branch per arm | **Resolved** | §2's List row says what the prototype does: it merges only under the same arm, own arm first, never merges two arms, and gives the same result when run twice. That last part matters because `readBranches`, `readList` and `compileRead` all call it again. An explicit arm id instead of my key by column name is the better choice. CI-C2 now includes the mutant (today's `oneBranch`) and the run-twice check. **Known:** with one arm, the prototype's output has the same shape as today's. The full `authz` suite passed on it, including the floor and guest-floor golden tests. So the claim that SQL for a customer with no `K` doesn't change holds. |
| **F2** P′ | **Resolved** | "every test on `requester_id` answered as if the requester were me, then folded" is `spPrime(…, false)` exactly. The "requester is Bob" case is now false, which was the 1-row difference in my matrix. "Built as a copy" is written in, and so is the CI-C2 mutant for the old wording. |
| **F3** shared types at read time | **Resolved** | In N2, `Principal` carries `K` together with the types shared now, and `floor()` adds the arm only for those types. CI-C3 covers "switch off the type, with tickets already stamped". |
| F4, F5, Row builders, CI-C13 (non-blocking) | Taken | §2's Explainer row, §7, §2's One-ticket row, and §2 and §11. |

**New in rev 1, within my scope (non-blocking, a wording fix):** §2 line 53 still says the two arms sit outside the OR "as one unit that is never split (`isFloor`)". Line 73 now says the opposite, and line 73 is correct: each arm is a unit, and the two arms are never merged. Proposed wording for line 53:

> **Why a tenant's rule can't widen it:** each arm sits outside the OR of the rules, as its own unit that is never split (`isFloor`), and `oneBranch` never merges two arms. A rule can only remove tickets.

**A note for the build (no change to the RFC needed):** row 43 writes `(own OR company) AND P′`. In the prototype, branch 1 uses `P` and branch 2 uses `P′`. The two are equivalent: on a ticket the caller requested, `P′` and `P` give the same answer. Keeping `P` on branch 1 keeps its SQL identical to today's own-tickets SQL, which is what the SQL in §2 lines 57-62 already shows.

**Outside my scope:** I didn't review the pause, `external_unshare`, the lock or the triggers. Those belong to Security and Postgres.

VERDICT: APPROVE
