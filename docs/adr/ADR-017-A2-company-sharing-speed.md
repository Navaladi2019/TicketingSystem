---
type: adr-amendment
id: ADR-017-A2
title: "Amendment A2 to ADR-017 (changes amendment A1): what the speed test changed in company sharing. The session check keeps its plan and leaves out the target states; a move reads them itself"
status: ACCEPTED
date: 2026-12-29
accepted: 2026-12-29 (Solution Architect verdict, TICK-1919, PR #1578)
issue: TICK-1919
rfc: "none of its own. It changes RFC-059 rev 3 (docs/adr/ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md), as recorded in ADR-017-A1"
supersedes: none
amends: "[[ADR-017-A1-company-ticket-sharing]] A1-2, \"The lock\" rule 3, \"The database check\", Consequences (index size), RR26; RFC-059 N2, §4 (lock rule 3), §6 (index size, trigger function), CI-C6, CI-C10, CI-C14"
evidence: "docs/adr/ADR-017/A1/spikes/speed/README.md (full-size run and rerun, 2026-12-29); docs/adr/ADR-017/A2/spikes/kept-plan.sql and its output"
deciders: "Solution Architect (author); Technical Architect (approves with the changes that this revision makes, 2026-12-29); Product Manager, on vknavaladi's behalf (accepts the two close results, 2026-12-29)"
---

# ADR-017 amendment A2: what the speed test changed in company sharing

**Status: ACCEPTED, 2026-12-29,** by the Solution Architect. The Technical Architect approves it with four changes, which are in. The Product Manager, whom vknavaladi asked to decide, accepted [the two close results](#two-close-results-accepted). **Nothing in it is built.**

> **Invariants source.** The project description is empty, so the check against the project is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: all hold.

## In plain words

- **What changes:** ticket sharing between colleagues isn't built yet, and we change how it will be. The check of who a customer is and what they may do runs on every click, and gets much faster. In return, changing the state of a colleague's ticket gets a little slower than we had planned, because one question moves there. Raising a ticket that will be shared takes one trip to the database less. Who may see or do what stays the same.
- **Why:** a test with 2 million tickets showed that the check was too slow as designed. Every customer would have waited longer on every click, even those whose company shares nothing.
- **What you'll see when it's done:** nothing new on the screen. In the test, the check typically took 0.9 to 2.4 thousandths of a second, depending on the person. Today's check, without sharing, takes 3.6 to 9.0.
- **Codes used below:** *Tenant* = an organisation that uses our product. *Session check* = the database query that runs on every request of a customer and says who they are (`checkSQL`). *Move* = changing a ticket's state, such as reopening. *Target state* = the state it moves to. *Customer group* = people of one customer company with rights on its tickets. *Type* = ticket type. `K` = the company whose groups the caller is in, or nothing. `See`, `Reply`, `Move` (in code type) = what the caller's groups allow, by type; `Move` is the list of target states they may use. *Stamp* = the company saved on a ticket. *Unsharing* = clearing the stamps of a person who was moved out of a company; until it is finished, that company's sharing is off. *The lock* = one for each tenant. It makes raising a stamped ticket and changing a person's company wait for each other. *Company arm* = the part of an access condition that lets in colleagues. *Plan* = the steps PostgreSQL chooses for a query; choosing them is *planning*. *Kept plan* = a plan that is used again and not chosen anew. *Sequential scan* = reading a whole table. *Guard* = the two measures below that keep a plan good when it was made on an empty table. *Explainer* = the administrator's page that says why someone can or can't see a ticket. *p50, p95* = the median, and the time that 95 of 100 requests stay under. `nava-core` = our API. `nava_app` = its database role. `floor()` = the code that adds the limit for customers to every access rule. `records_stamp_check()` = the function that checks a stamp when a ticket is raised or its requester changes; two triggers on `records` call it. `company_shared` = the tenant's switch for sharing one ticket type. *PgBouncer* = the program that shares database connections. *CI-C*n* = tests of [RFC-059](ADR-017/A1/rfc/RFC-059-customer-company-ticket-sharing.md) §11; N2 = its rule for where `K` and the rights come from; RR*n* = accepted risks; A1-*n* = decisions of [ADR-017-A1](ADR-017-A1-company-ticket-sharing.md). TICK-1920 = the story that builds sharing.

**Where this file and ADR-017-A1 or RFC-059 differ, this file wins.** Everything else in them stays, including all access conditions.

## Decision

| # | Decision |
|---|---|
| **A2-1 · The session check keeps its plan** | Its statement is prepared once on each connection, on first use, and its plan is kept. **In `nava-core`, only this statement and the reads of A2-3 do that,** never the pool or the role: `nava_app` keeps `force_custom_plan`, because a kept plan once made a list take 398 ms (`db/grants.yaml`). The one kept plan inside the database is A2-6. How: [below](#how-a-plan-is-kept). |
| **A2-2 · It no longer reads target states** | It returns `K`, `See` and `Reply`, still in one row. `Move` isn't loaded. **If `Move` hasn't been loaded, there is no company arm for a move.** So code that forgets to load it gives less, never more. |
| **A2-3 · `Move` is read when it is needed** | In the transaction of the request itself. `POST …/transitions` asks one question: is **this** target state allowed on this type? `GET …/transitions` reads the list. The answer is loaded once and used for the comment and for the move. **Only for a colleague's ticket:** the caller has a `K`, it is the ticket's stamp, and they aren't its requester. **One shared function decides this,** here and for the limit on moves (A1-15), so the two can't disagree about which moves count. Nobody else pays for it. |
| **A2-4 · One set of conditions** | The conditions of N2 are written once in SQL and shared by the session check, both reads of `Move` and the explainer. What each read must also check: [below](#what-every-read-of-move-checks). |
| **A2-5 · Raising a stamped ticket** | The lock and the lookup of the company go to the database in **one round trip, still as two statements in this order.** This needs the isolation level `READ COMMITTED`, which we use: the second statement then sees everything committed before the lock was granted. |
| **A2-6 · The stamp's trigger keeps its plan** | The migration sets `plan_cache_mode = force_generic_plan` and `enable_seqscan = off` on the function `records_stamp_check()`. Its body, its lock and both triggers stay as they are, and it stays `VOLATILE`. |
| **A2-7 · Unchanged** | A1's two new indexes on `records`, its statistic with the default target, the two sorts allowed, the 170 ms limit on counting, and all maximums (10 groups for a person, 20 types in a group, 20 states and 1,000 bytes in a list). |

**N2 now reads:** "Only the session check sets `K`, `See` and `Reply`, on every request. For a request, only the two reads of A2-3 set `Move`, in the transaction that uses it. The one other place is the explainer: it fills all four through the same shared SQL." The sentence it replaces said that the session check sets all of them.

### How a plan is kept

The session check runs in a short transaction of its own, before the request's. These statements go in the batch that already starts it with `BEGIN`, so there is no extra round trip. A read of `Move` sends the same five as one batch inside the request's transaction, which is its one round trip after the first use.

```sql
SET LOCAL plan_cache_mode = force_generic_plan;
SET LOCAL enable_seqscan = off;
-- the prepared statement
SET LOCAL plan_cache_mode TO DEFAULT;   -- back to the role's setting in db/grants.yaml
SET LOCAL enable_seqscan TO DEFAULT;
```

- **The rights are looked up group by group:** `CROSS JOIN LATERAL (… OFFSET 0)`, as in `case6-session-AC.sql` ([`harness/sql/golden/`](ADR-017/A1/spikes/speed/harness/sql/golden/case6-session-AC.sql)). Together with `enable_seqscan = off`, this keeps a plan usable that was made while **the rights table** was empty: 255 pages, against 170,368 with neither. Turning off sequential scans alone read 904,215. It does **not** help when **all** tables of the check were empty (RR32).
- **Every returned column is cast to its type,** for example `i.method::text` (`i` is `external_identity`, the table of outside users). Otherwise a migration that changes a column's type makes the kept statement fail with `0A000 cached plan must not change result type`. We checked this on PostgreSQL 16.10: without the cast it fails, with it the statement goes on. So no retry is needed. **Casts stand only in the `SELECT` list,** never in `WHERE` or `JOIN`, where one could stop an index from being used.
- **Prepared on first use, once for each connection:** `Conn.Prepare` just before the batch, which pgx answers from memory when the statement is already there. So the first use on a connection costs one round trip more, and later ones nothing. If preparing fails, that customer's request fails, and the connection stays usable. The reads of `Move` work the same way, inside the request's transaction: if preparing fails there, the transaction is rolled back and nothing is written. **Staff share these connections, so they never depend on a statement that only customers need.** Migrations still run before the code, as today. PgBouncer passes a prepared statement on to whichever server connection it uses; this worked in the test with 8 clients at once.
- `db.ParseFailureCloser` stays on the pool. Without it, PgBouncer closes a connection when a statement is prepared again after its first attempt failed (TICK-550).

### What every read of `Move` checks

1. All conditions of N2: the tenant's and the company's sharing are on, the company is enabled, no unsharing is in progress, and the person signed in through the company's own connection, or with an emailed code in the last 24 hours at a domain the company has now.
2. **The caller's company is still the session's `K`** (`i.customer_id = K`). Otherwise, someone moved to another company within the request would get the new company's rights on a ticket of the old one.
3. **The type is shared now** (`company_shared`).

A right, or a company, that is lost between the session check and this read gives "no". A right added in between never opens a ticket, because *see* still comes from the session check.

**The explainer has no session.** It gives the shared SQL the person and the current time as the time of sign-in. That is A1's "as for a fresh sign-in".

```mermaid
sequenceDiagram
  participant M as Member
  participant C as nava-core
  participant D as PostgreSQL
  M->>C: cancel Bob's ticket
  C->>D: session check with a kept plan, own transaction
  D-->>C: K, See, Reply
  C->>D: BEGIN, read the ticket
  Note over C: Bob's ticket, stamped K, type in See
  C->>D: is "cancelled" allowed on this type, for K?
  D-->>C: yes
  C->>D: write the move, COMMIT
  C-->>M: done
```

## Context it rests on

2 million tickets, two runs on a laptop that was also doing other work. PostgreSQL had 4 cores and 8 GB. Numbers are ms; bold is over the limit. "At the maximum" means 10 groups with 20 types each and 20 states of 50 bytes for each type.

| What | Limit | As A1 has it, run 1 / run 2 | With this amendment, run 1 / run 2 |
|---|---|---|---|
| Company lists and counts, p95 | 50 | 6.3 / 6.0 | unchanged |
| Session check, 10 groups at the maximum, more at p50 | 0.5 | **10.46 / 6.50** | **0.73** / 0.43 |
| The same, more at p95 | 1 | **12.93 / 11.71** | **1.05** / 0.90 |
| Session check, person whose company doesn't share, more at p50 | 0.5 | **0.76 / 0.68** | -0.06 / -0.07 |
| Raising a stamped ticket, more at p50 | 1 | **1.29** / 0.59 | 0.34 / 0.63 |
| Move, 10 groups at the maximum, more at p50 | 1 | 0.51 / 0.54 | **1.19** / 0.83 |

- **The session check is compared with today's check planned equally often,** so that A2-1 can't hide what sharing costs. Compared with today's check as it is, the new one is faster for everyone.
- **A move gets slower than in A1,** because the cost of reading the states goes there. A customer moves a ticket far less often than they click.
- **A2-5 and A2-6 make it safer that raising a ticket stays under its limit; they don't always make it faster.** In run 1, only both together met the limit; each alone missed (1.23 and 1.08). In run 2 every version passed, and the differences were within the noise.
- **Not measured:** checks 2 and 3 above, the casts, and the move as a whole through the API. The timed read had the other conditions of N2. I expect no visible difference, because checks 2 and 3 use rows that the read already has, and the Technical Architect agrees that tests are enough. The times also leave out the first use on a connection.

**The two estimates in A1, now measured**

| A1 said | Measured |
|---|---|
| Two new indexes: about 95 MB for 500,000 stamped tickets | **96 MB** when built at once, **134 MB** after the tickets were loaded one by one, which is closer to daily use |
| RR26: a page can take about 1.3 s | **0.52 s,** with the pages in memory and 3 processes. It is slower with a cold cache or one process. It applies only to a rule on a field without a usable index; a rule on the staff group has one and took 6 to 9 ms at p95 |

## Two close results, accepted

Each missed its limit in run 1 and passed in run 2, for a person in 10 groups at the maximum. Both plans use only index lookups; what is left is work. **Decided on 2026-12-29: accepted, and the maximums stay.** vknavaladi asked the Product Manager to decide (TICK-1919).

| Extra time | Limit | Run 1 | Run 2 |
|---|---|---|---|
| A move, p50 | 1 ms | **1.19** | 0.83 |
| Session check, p50 / p95 | 0.5 / 1 ms | **0.73 / 1.05** | 0.43 / 0.90 |

With short lists of states, the session check of the same person also just missed once (0.52 at p50, limit 0.5).

- **Why:** only the largest case we allow went over, by less than a quarter of a millisecond, in one of two runs on a busy laptop. The new check is faster than today's for everyone.
- **Rejected: lower the maximums,** to fewer than 10 groups for a person or 20 types in a group. That would restrict customers with many teams, and its effect on a move would need one more test.

## Consequences

- **The build tasks of TICK-1920 follow this file.** The contract `identity.Principal.Company` loses "the target states per type, filled by the session check". It gets the target states of one type, empty until A2-3 loads them.
- **`floor()` checks the type too:** target states loaded for one type give nothing on another.
- **A1-1, A1-15 and CI-C14 hold:** the conditions, the limit on moves, and one session row for a person in 10 groups.
- **A2-1 also helps without sharing.** It may ship earlier, as a change of its own to today's check, with the guard, the casts, and the parts of CI-C15 and CI-C16 about the session check. This record doesn't require it; the Technical Lead settles it in the plan.
- **`ANALYZE` has to run after a bulk import of outside users, after `pg_restore` and after `pg_upgrade`** (RR32). None of them is sure to leave usable statistics. We have no restore runbook yet; the backup and restore work (TICK-1732, TICK-1794) has to include this step.
- **Rollback:** the older code doesn't use the kept statements. The setting on the trigger's function can stay.

## API test scenarios

No operation, status or field is added or changed. A1's scenarios stay. These come on top:

| Operation | Scenarios |
|---|---|
| `POST /records/{entity}/{id}/transitions` | Colleague's ticket, state on the list: 200. The right is taken away after the session check and before the read: 403, nothing written. The type stops being shared in between: 403, nothing written. The member is moved to another company in between: 403, also if a group there allows this state. With a comment: both or neither. **The requester changes between the read and the move** (the caller's own ticket becomes Bob's): 412, nothing written, because the move checks the ticket's version. A replay moves once. Another tenant: 404 |
| `GET /records/{entity}/{id}/transitions` | Shows exactly the states that the `POST` accepts, for own and for colleagues' tickets |
| `POST /records/{entity}` | Shared type: stamped with the company that is current when the lock is granted. A replay makes one ticket |

**Tests for the build** (HTTP against PostgreSQL unless stated)

| # | Test | Catches |
|---|---|---|
| **CI-C6**, added | Mutants that must fail: a move whose `Move` was never loaded gets the arm; `Move` loaded for one type is used for another; a read of `Move` without check 2, or without check 3 | Forgotten or mixed-up rights |
| **CI-C10**, added | A create waits for the lock while its requester is moved to another company, then sees the **new** company. Mutant that must fail: the same under `REPEATABLE READ` | A stamp for the old company |
| **CI-C15**, new | Prepare the session check, both reads of `Move` and the trigger's lookup while their tables are empty. `EXPLAIN` of each kept plan shows no `Seq Scan` (this also catches a cast in a `JOIN`), and the rights are looked up by tenant **and** group. `records_stamp_check()` has both settings; a later `CREATE OR REPLACE` that drops them fails the test | A plan that goes bad as tables grow |
| **CI-C16**, new | After the session check, `plan_cache_mode` and `enable_seqscan` have the role's values again. On one connection: run the check, change the type of a returned column, run it again: it works. **Make preparing fail** (take away `nava_app`'s right to read one table of the check): the customer's request fails, and a staff request on the same connection works | Settings that leak into other queries; an outage after a migration; staff locked out by a customer's statement |
| **CI-C17**, new | For every combination of N2's conditions, the session check, both reads of `Move` and the explainer give the same answer | Conditions that drift apart |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **RR26** (Low), changed | A rule that few of a company's tickets match, on a field without a usable index, can make a page slow: 0.52 s for 200,000 tickets, measured with the pages in memory | Postgres & Data Modeling Specialist | A slow-query report |
| **RR32** (Low: availability only, and only after rare work by our own operators), new | **A plan made on empty tables stays bad while they fill up.** With every table of the session check empty at first, each check with a kept plan ran into the test's stop at 5 s. So outside users can't work until the database refreshes its statistics. No data is exposed. **Remedy:** end every bulk import and every `pg_restore` with `ANALYZE`, and every `pg_upgrade` with `vacuumdb --all --analyze-in-stages`, before customers are let in; if it happens anyway, run `ANALYZE` on the tables of the check. PostgreSQL drops a kept plan when the statistics of its tables change, so the next request gets a new one (checked in `kept-plan.sql`). **CI-C15 guards the plan's shape, but can't prove the order of all 12 joins,** so the remedy is still needed | Technical Lead | The first tool that imports outside users in bulk, the first restore or `pg_upgrade` of a live system, or a report of slow requests in a new system |
| **RR33** (Low), new, accepted | A person in 10 groups at the maximum may wait up to 0.23 ms longer than our limit for a session check at p50 (0.05 at p95), and 0.19 ms for a move at p50 | Solution Architect | Requests in production show that a person in many groups waits noticeably longer, or someone asks for a higher maximum |

A slower round trip to the database than the test's 0.07 to 0.18 ms makes every extra statement cost more. That is why A2-5 saves one.

## Rejected options

| Option | Why |
|---|---|
| Session check as in A1 | Missed its limits for everyone, also for people whose company shares nothing |
| Keep the plan, and still read the target states ("A" in the report. "C" is A2-2 and A2-3, so this amendment is "A with C") | 2.56 to 3.57 ms more at p50 for 10 groups |
| Keep the plan, and add up the states in SQL ("D") | 9.18 ms more in the small test: PostgreSQL unpacks and sorts 4,000 states each time |
| Read the rights in a second statement ("B") | One more round trip for everyone in a group, and expected to gain nothing over a kept plan. Dropped before the full test |
| A move reads all its states | 1.68 to 2.24 ms more; one question costs 0.83 to 1.19 |
| Keep plans for the whole pool or role | Lists need a plan for each tenant's own values |
| Prepare the statement when a connection opens, as in the test | If that ever fails, no connection opens, and staff are locked out too |
| Retry once after `0A000` | Through PgBouncer the retry may get the same broken statement (inferred, not tested). The cast prevents the error |
| A larger statistics target (200) | At full size it made the estimate for the smallest company worse, over the limit (at most 10 times off), and `ANALYZE` takes twice as long |
| Put the lookup of the company in the lock's statement | It would read the company as it was before the lock was granted |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Internal query mechanics; no limit, API, setting or upgrade path that a tenant sees changes. Parity: I1–I9 unchanged.
