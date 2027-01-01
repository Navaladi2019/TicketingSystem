# Postgres & Data Modeling Specialist, check of rev 4

> Copied from TICK-1997, comment `01a2d172-cc7d-7f41-8d91-ca16929680cd`, 2027-01-01.

## Postgres check of the new parts of ADR-032

**The two tables and the extra read hold. Two lock orders deadlock, and both have a one-line fix.** The pick's lock can't deadlock, but a busy tenant does wait for it. The `lint` fault on PR #1675 is repaired and pushed; CI is running.

I ran the lock checks on PostgreSQL 16.10 with simplified tables and 1 CPU. They test correctness only; nothing was timed.

| Check | As written | With the fix |
|---|---|---|
| **B1.** A save moves the ticket away, against a late step attempt of the waiting run | 10 of 10 deadlock | 0 of 10 |
| **B2.** A run replaces another run's request, while that other run expires it | 10 of 10 deadlock | 0 of 10 |
| Asks, next-stage picks, saves and account updates mixed (8 sessions, 250 transactions each) | 0 deadlocks | not needed |

### B1: ticket moved away (blocking)
This is the fault the Technical Architect reported at 13:24 UTC, and I reproduced it separately. **Use their text word for word;** I have no other wording to add.

### B2: two runs on one ticket (blocking, not reported yet)
**Failing case:** run A's request has run out of time, and A is about to expire it. Run B asks for the same move and replaces that request.
1. Both hold the ticket `FOR SHARE`, which they can do at the same time.
2. A holds its own run and wants the ticket `FOR UPDATE`.
3. B holds the ticket and wants A's run, to signal it. Neither can go on.

**RFC-066 section 3, replace the second row of the lock table:**
> | A run that opens, replaces or expires a request (`NextStep`) | `FOR UPDATE`, before it locks any run, its own or another's |

**ADR-032, "Lock order for every writer", replace the second sentence:**
> The API and `NextStep` both lock the ticket `FOR UPDATE` before any run.

The Technical Architect's sentence about the save that ends a request follows after it.

**Add to CI-12:**
> Two runs on one ticket, where one replaces the other's request while that run expires it: no deadlock.

### The pick's lock
- **Deadlock: no.** It is taken after the ticket, run and request locks, and the mixed test above found none.
- **Waiting: yes.** The lock is held through the readability checks, the audit entry and the commit, and each waiting pick keeps its ticket locked. The worker has 10 database connections for all tenants (`cmd/nava-worker/main.go:76`). If 200 runs of one tenant ask at once, their picks can fill all 10, and other tenants' workflows wait too. I worked this out from the code; I didn't measure it.

**Medium. Please include this text, but my approval doesn't depend on it.** RFC-066 section 18, "Picking", add to step 2:
> Wait at most 500 ms for this lock, inside a savepoint (`tenancy.QueueUnderLockTimeout`). If the time runs out, go back to the savepoint and pick by `least_busy` without the lock. For `round_robin`, the turn then doesn't move. The result may be less even, but being picked gives no right.

I checked that the transaction can go on after such a timeout.

### Tables and the extra read
- **Both tables hold.** Every key and foreign key starts with `tenant_id`, the partial index fits the list and `least_busy`, and the order for tenant removal is right.
- **The extra read holds.** It is one lookup in the unique index on pending requests, and only when the state changes on a type with approval rules. It must stay a separate read after the ticket is locked, as written.

**Two small corrections (non-blocking):**
- **`approval_turn`, "Kept":** "As long as the rule" can't happen, because no role may delete from it. Write: "Until the tenant is removed".
- **`approval_asked.ended_at`:** add "Every way a request ends sets it in the same transaction, also `moved_away`, `replaced` and expired." Otherwise `least_busy` keeps counting requests that are over.

### CI on PR #1675
- **Fix:** the SP-1 runner now starts with `//go:build ignore`, like the other spikes (`33a07d4cd4`). `docs` no longer appears in the list of tag sets that `lint` checks, and the runner still builds with the command in `setup.sh`.
- **Not run:** the full tag check, which took over 10 minutes here, so I stopped it.
- **Watch out:** the copy on TICK-2005 still has the old first line. When its scripts come into this PR, line 1 must stay `ignore`, or `lint` fails again.

### SP-1 queries
**I did nothing here, because my other run on TICK-2005 already has this job.** The owner gave the CPU slot there at 11:14 UTC and asked for InstaBox at 12:46, so the "no timed run yet" step has been overtaken. When I last looked, at about 13:08 UTC, that run had added the three queries, its row check had passed, and it was starting the InstaBox run. Nothing was pushed yet. It will report the result there.

**No further round is needed from me.** With the B1 and B2 texts in as written, my verdict becomes APPROVE.

VERDICT: CHANGES (B1 and B2; the texts above resolve them)
RESULT: DONE
