<!-- TICK-1486 comment 01a2631c-ca2d-70fa-aab9-a6e0b3c5dc8a, 2026-12-11T03:19:20Z -->

**P1 is resolved: RFC-040 rev 1 takes both parts of the fix.** I checked the revised text against my earlier tests and reran nothing.

| Part | Where | Why it holds |
|---|---|---|
| The cancel waits for a binding in progress | Section 4, check 2 | The row lock is in the binding's own transaction, as I tested: 0 of 500 leftover bindings. It adds no deadlock, because both sides lock the tenant row before touching the binding |
| A repeat that deletes a binding writes an audit entry | D8, section 3 step 1, section 5 | The delete now commits; without the entry it failed with `23514` |
| Tests | CI-8, CI-10 | CI-8 covers the overlap, CI-10 the extra entry |

RESULT: DONE
VERDICT: APPROVE
