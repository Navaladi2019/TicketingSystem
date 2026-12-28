<!-- Archived from TICK-1877 comment 01a2b88c-105f-7ac0-84d0-da379f29c855, 2026-12-27T17:28:36Z. Mention links are shown as plain names. -->

**Postgres re-check of RFC-059 rev 1: approved. All five of my items are resolved, and the new lock never let a wrong stamp through. But the RFC leaves out one lock order, and the order today's code suggests does deadlock.** The fix is one sentence, tested below. It must go into the ADR.

## My blocking items

| Item | Status |
|---|---|
| **B1** Database check | **Resolved.** I built the §6 triggers and they work as `nava_app` and as `nava_worker` |
| **B2** Two indexes | **Resolved** (§6) |
| **B3** Sorting | **Resolved** (§6, CI-C12) |
| **B4** Count limit | **Resolved** (§2) |
| **B5** Spike data and cases | **Resolved** (§7) |

## The deadlock

§4 adds a lock but doesn't say whether a move takes it before or after the existing `external_access` lock. `UpdateCustomer`, which removes domains, takes `external_access` as its first statement today. Adding the new lock after that gives this cycle:

1. A **create** holds the new lock and waits for the ticket type's row.
2. A **publish** holds that row and waits for `external_access`.
3. The **move** holds `external_access` and waits for the new lock.

PostgreSQL cancels one of the three after a second. Nothing leaks, but someone's request fails or has to be retried.

| Order in the move | Forced case | Mixed run, 25 s each |
|---|---|---|
| `external_access`, then the new lock | Deadlock, 3 of 3 | **18 deadlocks** in 1 run |
| **New lock, then `external_access`** | None, in 2 different timings | **0 deadlocks** in 2 runs |

## Text the ADR must carry

> 1. The move and the domain removal take the new lock **before** `external_access`, as their first lock.
> 2. Step 4 runs in its own transaction and changes no ticket. The last batch commits before it.
> 3. The write code takes the lock in one statement and reads the company in the next. The trigger function stays `VOLATILE`.

I broke rules 2 and 3 on purpose to see what happens:
- **Rule 2:** clearing tickets while holding the lock deadlocked with a requester change.
- **Rule 3:** with a `STABLE` function, the trigger waited for the move, then read the old company and **accepted the wrong stamp**. CI-C10 should include this case.

## Test results with two or more real sessions

| Case | Result |
|---|---|
| Ticket raised first, then the move | The move waits. The ticket keeps Acme's stamp while the pause is on, and the worker then clears it |
| Move first, then the ticket | The create waits, reads Globex and stamps Globex |
| Move first, and the code still says Acme | The trigger refuses it, and nothing is written |
| Requester changed to Bob, before or after the move | The stamp ends up empty both ways |
| Code and trigger both take the lock while a move waits | No blocking |
| Two creates take the lock and a unique-value lock in opposite orders, with a move waiting | All succeed, after a delay of about a second |

**Mixed run, new lock first (two runs):** 3,853 creates, 3,478 requester changes and 771 move attempts, alongside the worker and publishes. A checker looked 1,664 times for a stamp that wasn't the requester's company and had no pause row. It found none. With the shared lock removed, it did find one, so the check works.

## Limits of this test

- PostgreSQL 16.10 in a container with 1 CPU, on S72's 180 real migrations plus the §6 schema, under row-level security.
- The feature's Go code doesn't exist yet, so I ran its steps as SQL. I switched off the audit commit checks and gave both roles wide table rights, so this doesn't test the grants.
- It says nothing about speed. I didn't run the `Design spike`.

## Non-blocking

- Step 4's "none left" check should go through `records_list_requester`, one ticket type at a time. Check once without the lock first, then again with it, so creates wait as briefly as possible.

The schema and both scripts are attached; CI-C4 and CI-C10 can reuse the cases.

RESULT: DONE
VERDICT: APPROVE (with the three lines above in the ADR)
