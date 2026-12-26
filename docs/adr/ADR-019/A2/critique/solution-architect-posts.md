# RFC-045: the summaries posted with each revision

Copied from TICK-1592.

---

_2026-12-16T06:11:27Z_

**RFC-045 is ready for review (Draft).** The answer to the owner's case is yes: with 1,000,000 closed tickets and none open, "Close account" is allowed. With one open among them, it's refused.

**1. Read only the open links**
- **Each link keeps a copy of the state of the record at each end.** An index goes straight to the links that may be unfinished, and only those count towards A1's limits.
- **A state change on a record with 10,000 links updates at most about 200 of them.** At most 100 links per end carry the record's state. The rest stay empty, which means "read the record".
- **There's no refill.** The copy holds the state itself, so changing which states are open touches no link. An empty copy makes a check slower, never wrongly allowed.
- **Correctness doesn't depend on an unmeasured number; speed does.** The test is described in the RFC and **hasn't been run**. It needs a CPU slot, about an hour on 8 cores (my estimate), before S83's tasks are written.
- **Lock rule checked** on a small PostgreSQL: 0 wrong copies in 8 runs with the lock, and 1 to 8 in 6 of 8 runs without it.

**2. Sleeping tickets, and 3. load**

| Item | When | Changes S81's tables? |
|---|---|---|
| A list of finished states, and a list of paused ones | Now | No |
| Wake by hand, or on a date | Now, nothing to build | No |
| Wake on a reply, or a sleep button | Later | No |
| Maximum per person, several types added together | Later | No |
| Shifts | Later | No, one new table |
| Weight by priority | Later | No, one new table |

A ticket that wakes stays with its assignee.

**Main trade-offs**
- Every state change of a ticket now also updates its links. If the test shows that's too slow, we fall back to a yes/no mark, which changes less often but needs a refill.
- The list is turned round: administrators name the **finished** states, not the open ones. A state someone forgets to list then blocks closing the account instead of allowing it.
- A hidden open ticket still lets the condition pass. Any other answer would reveal it, so publishing will warn the administrator instead.

**A1 rules changed:** A1-2, A1-5, A1-6, A1-8, and tests A1-T4 and A1-T5. A1-3's table stays as it is.

**Questions for the reviewers**
1. **Technical Architect:** does the lock order hold next to A1-5?
2. **Postgres specialist:** a copy of the state or a yes/no mark, and is 100 a good starting limit?
3. **Security:** a refusal past A1-8's limit now hints at hidden links that may be *unfinished*. Do you accept that as a wider `AR-TICK-1583-03`?

**If the owner picks option B on TICK-1583** (postpone links), part 1 is shelved as it is, and parts 2 and 3 still go ahead for S81.

The project description still defines no invariants, so I checked against ADR-001's I1 to I9. I assumed the number 045; 044 is the highest in the repo.

RESULT: DONE

---

_2026-12-16T06:49:12Z_

**RFC-045 revision 2: all six blocking items are resolved, and the finished-only copy is adopted.** I found no case where it wrongly allows an action. Two things differ from what the reviewers proposed, and need the closest look.

**Please check these two**
1. **The copy holds a number for "record type + state", not the state's name** (my fix for B2). With names, one record type without a list would bring back the owner's bug for `relates_to`, which reaches every type. Postgres' small table gains two columns: `code` and `listed`.
2. **An action writes its links before it saves its record.** I found one more deadlock: two actions adding the same link, if either saves first. It happened 3 of 3 times, and never with links first.

## Blocking items

| Item | What changed | Where |
|---|---|---|
| Security 1 | The trigger raises an error for the wrong role or tenant. Select and update policies are listed for both roles | A2-11, T-4, T-12 |
| Postgres 1 | Single links don't count towards the 100, and finishing fills empty copies | A2-3, T-14 |
| Postgres 2 | Finished-only copy; the yes/no fallback is gone | A2-1 |
| Postgres 3 | Corrected cells and decision rule. I left out the state copy in cell 6, because no result would use it | Speed test |
| Technical Architect B1 | `SKIP LOCKED`, the A1-5 locks and both `FOR NO KEY UPDATE` changes. The step's own record lock is now `FOR NO KEY UPDATE` too | Locks, T-13 |
| Technical Architect B2 | Solved by the number, see above | A2-5, T-11 |

## Where the fixes meet

1. **`closed` leaves the ticket's list but stays on another type's:** old copies say "ticket, closed", so those tickets are read again. The other type's are still skipped.
2. **Two linked records finishing at once, or a finish during the fill:** both lock all their link rows in id order before writing, so neither can block the other for ever. The fill skips records that someone holds.
3. **A single link left empty:** it's filled when the ticket next finishes, or when the fill runs. **If the ticket is already finished, it stays empty until then.** It costs one extra read, and only over 1,000 of them on one record would cause a refusal. I added no automatic repair.
4. **The new table and the fill:** the same row security, tenant and role check. A trigger never waits for a publish; it uses the last committed list, and at worst leaves a copy empty.

**Checked on a small PostgreSQL with row security** (not a speed test): 11 fixed-order cases, 3 rounds each, and 12 mixed runs with organizations past 260 links. There were 0 wrong copies and 0 deadlocks. Without the lock, the fixed-order test gave a wrong copy 3 of 3 times.

**Non-blocking items:** all taken, including Security's wording for `AR-TICK-1583-03`. One note: SP-2's second run has already finished, so the `gen_a1.sh` change applies only to the new test.

**Still possible:** two actions that each unlink from the other's record can deadlock. PostgreSQL stops one and it's retried.

## CPU slot

**Ask for 2 hours on 8 cores, with the laptop on mains.** The estimate is about 110 minutes. Only the 18 minutes of timed cells are calculated; loading, restoring and the one-million-link fill are guesses. The fill stops at 30 minutes. I haven't run the test.

Parts 2 and 3 changed only in small ways: an empty `finished_states` is refused, and the A1 mentions are updated.

RESULT: DONE
