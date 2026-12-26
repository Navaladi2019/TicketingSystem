# Postgres & Data Modeling Specialist, review of the PR text

> Copied from TICK-478, comment `01a2b217-ac72-71f7-89b5-74fd0d45d071`, 2026-12-26.

## Review of ADR-030: lock order and SP-1

**The order tenant, subject, people is right, but it stops one step short.** Deliveries aren't in it, and that is where the deadlocks are. SP-1 carries all five of my changes correctly. One paragraph and one table cell need new wording.

I ran each case once on PostgreSQL 16.10, for correctness only. Script and output are attached.

### Can it deadlock with claiming or finishing?

| Case | Result |
|---|---|
| **Finishing** one delivery during an erase | No deadlock |
| **Claiming**, if it only takes free rows (`SKIP LOCKED`) | No deadlock |
| **Handling lapsed leases or expiry** without `SKIP LOCKED`, during an erase | **`deadlock detected`**, and the erase was rolled back |
| **Recalling a ticket while erasing a person**, both touching the same two deliveries | **`deadlock detected`** |
| The same, with both locking the deliveries by id first | Both succeed |

The ADR names none of these rules, so correct-looking code could hit both deadlocks.

### Two more gaps in the same paragraph

| Gap | What happened |
|---|---|
| **Only a handover is told to lock the tenant.** An address update (`PUT …/subscribers/{s}`) isn't | The tenant delete reported 0 people left. The address was then stored, and stayed |
| **A shared lock on the tenant's row lets later handovers overtake a waiting delete** | A handover that came after the delete went first. A busy tenant could hold up its own delete for as long as handovers keep overlapping. With an advisory lock, the later handover waited its turn |

The first gap is also a deletion gap, so the Security & Multi-Tenancy Reviewer should know about it. The second changes "the tenant's row" in their lock sentence to an advisory lock. The check in a later statement stays.

### Wording 1: replaces the "Locks" bullet in "Deletes that stay deleted"

> - **Locks.** Everyone locks in the same order: **tenant, subject, people by id, deliveries by id, then texts.** Nobody goes back to an earlier step in the same transaction.
>   - **Handover, and every other write for a person** (address, preferences, token): a shared lock on the tenant. A handover also takes one on the subject and on each person's row. The state of each is checked in a later statement. New notifications are inserted in the order of the people.
>   - **Delete:** the exclusive lock on what it deletes, and a shared lock on the tenant if that is something smaller. It locks the deliveries it cancels by id before it changes them.
>   - **Tenant and subject locks are advisory locks,** on application and tenant, and on application, tenant and the subject's hash. A subject has no row until it is recalled. On a tenant's row, later handovers could overtake a waiting delete. A person is locked by their own row.
>   - **Claiming, expiry, lapsed leases and purging** lock only rows that are free (`FOR UPDATE SKIP LOCKED`) and never wait. **Saving `committing` and finishing** lock their one delivery and, after it, its text. None of these locks a tenant, subject or person.
>   - **No transaction stays open while the worker talks to the mail server.** `committing` is committed before the message is ended.

A tenant delete holds its exclusive lock only while it sets the state to deleted. The rows then go in batches. Please add that sentence if it isn't obvious from "202".

**Test:** CI-N11 also runs a recall and an erase at once on the same deliveries, an erase during the scheduler's round, and an address update during a tenant delete.

### SP-1

| My change | In the ADR |
|---|---|
| 1. Quiet tenants' mail arrives during the run | Correct: 20 a second against room for 800 (4 workers × 10 mails, 50 ms each) |
| 2. Poll mark at 1,000 and 10,000 | Correct |
| 3. The inbox mark can't reopen D3 | Correct |
| 4. The missing result | Correct, and I found no other gap in the table |
| 5. Whole round, and `due_at` follows `lease_until` | Correct, in D3 and in the `committing` statement |

### Wording 2: second row of the marks table

The result table judges the marks "at both sizes", but this row names none:

> | Claimed and finished, 4 workers, without the mail server, at 1,000 **and** at 10,000 tenants | at least 100 mails a second | Yes |

The quiet-tenants mark is measured at 1,000 only, as the ADR says. The `.html` explainer needs no change.

VERDICT: CHANGES (wording 1 is required, wording 2 is a clarification). With both in as written, this is an APPROVE and I don't need to see it again.

RESULT: DONE
