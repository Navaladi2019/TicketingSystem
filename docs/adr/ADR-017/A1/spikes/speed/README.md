# Speed test for company sharing (RFC-059 §7)

It answers whether lists, counts, saving a ticket and the session check stay within the limits of [RFC-059 §7](../../rfc/RFC-059-customer-company-ticket-sharing.md) once a company shares its tickets.

## Result: the full-size run, 29 December 2026

**The design holds for lists, counts and WAL. The session check doesn't hold as RFC-059 writes it: it has to change to A with C. Creates and moves are close to their limit, and need the smaller fixes in the table.** Two results with these changes missed in run 1 and passed in run 2: a move, and the session check for a person in 10 groups.

| Case | Limit | Run 1 | Run 2 | Result |
|---|---|---|---|---|
| **1.** Company lists: page, count | p95 ≤ 50 ms | up to 6.3 ms | up to 6.0 ms | **pass** |
| 1. Buffers | page ≤ 1,000, count ≤ 2,500 | 278, 986 | 278, 986 | **pass** |
| 1. Row estimate | within 10 times | up to 9.4 | up to 9.4 | **pass**, close |
| 1. No sort inside a branch for the largest company | none | none | none | **pass** |
| **2.** Sorts and state filters | p95 ≤ 50 ms | up to 21.2 ms | up to 18.8 ms | **pass** |
| **3.** State rule matching 1 in 1,000 | p95 ≤ 150 ms | 9.0 ms | 8.3 ms | **pass** |
| 3. Group rule matching 1 in 1,000: count | stops at 170 ms | 6.4 ms, exact | 6.2 ms, exact | **pass** |
| 3. Group rule: page | recorded | 9.4 ms | 6.1 ms | recorded |
| **4.** Stamped create, §6 as written | p50 ≤ 1 ms more | **1.29** | 0.59 | **miss**, then pass |
| 4. Stamped create, one round trip and the trigger's plan kept | p50 ≤ 1 ms more | 0.34 | 0.63 | **pass** |
| 4. Unstamped create | p50 ≤ 1 ms more | 0.75 | 0.18 | **pass** |
| 4. Move, §6 alone | p50 ≤ 1 ms more | 0.51 | 0.54 | **pass** |
| 4. Move, C reads all states | p50 ≤ 1 ms more | **2.24** | **1.68** | **miss** |
| 4. Move, C asks for one state | p50 ≤ 1 ms more | **1.19** | 0.83 | **miss**, then pass |
| 4. WAL, stamped create and move | ≤ 700 bytes more | 280, 323 | 280, 262 | **pass** |
| 4. WAL, unstamped create | ≤ 2% more | 0 | 0 | **pass** |
| **5.** Case 1 with 20 readers | p95 ≤ 150 ms | up to 74.8 ms | up to 70.8 ms | **pass** |
| **6.** Session check, RFC-059 | 0.5 ms more at p50, 1 ms at p95 | **misses everywhere** | **misses everywhere** | **miss** |
| 6. A alone | the same | **misses for 10 groups** | **misses for 10 groups** | **miss** |
| 6. **A with C** | the same | **misses for 10 groups** | passes everywhere | **miss**, then pass |
| 6. Pages, all versions | ≤ 50 more, at the cap ≤ 130 | up to 41, 92 | up to 41, 92 | **pass** |

**How it ran:** prototype `f548d02f`; 1,000,000 + 1,000,000 tickets in each of two databases; an i7-1260P laptop with 16 threads. PostgreSQL had 4 cores and 8 GB, the harness 2 cores and 1 GB. Loading took 8 minutes, run 1 took 6 and run 2 took 8. Run 2 is on the same data plus the tickets that run 1 created (2,001,150 instead of 2,000,000, 500,920 of them stamped), and has 1,000 timed runs instead of 200 for cases 4 and 6. Both are in `results-full/`.

**What else used the machine:** Go builds, linters, git and other agents, on Windows. Most of the time that was a few cores, with peaks of about 6. The two containers to be stopped no longer existed. A `SELECT 1` round trip took 0.07 to 0.18 ms at p50. In production the round trip may be longer, and then every extra statement costs more.

### Case 6: ms more than today's check, p50 / p95

At the cap (20 states of 50 bytes), after a vacuum. Today's check is planned as often as the version it is compared with.

| Person | RFC-059, run 1 | run 2 | A, run 1 | run 2 | A with C, run 1 | run 2 |
|---|---|---|---|---|---|---|
| Company doesn't share | 0.76 / 1.33 | 0.68 / 1.10 | 0.03 / 0.02 | 0.00 / 0.06 | -0.06 / 0.07 | -0.07 / 0.04 |
| In no group | 1.23 / 1.23 | 0.75 / 1.19 | 0.03 / 0.03 | 0.00 / 0.06 | 0.06 / -0.02 | -0.06 / 0.03 |
| In 1 group | 2.06 / 2.83 | 1.18 / 2.24 | 0.36 / 0.72 | 0.27 / 0.60 | -0.12 / 0.36 | 0.03 / 0.18 |
| In 10 groups | 10.46 / 12.93 | 6.50 / 11.71 | **3.57 / 5.74** | **2.56 / 4.90** | **0.73 / 1.05** | 0.43 / 0.90 |
| Small tenant, 1 group | 1.15 / 1.35 | 0.61 / 1.32 | 0.14 / 0.20 | 0.06 / 0.24 | -0.05 / 0.03 | -0.06 / 0.17 |

- **With short states**, A with C missed once: 0.52 / 0.99 for 10 groups in run 1. In run 2 it was 0.34 / 0.85.
- **Compared with today's check as it is**, A with C is faster for everyone: 0.9 to 2.4 ms at p50, against 3.6 to 9.0 ms.
- **Right after an edit** (recorded): 10 groups at the cap, A with C 1.02 / 1.20 more in run 1 and 0.74 / 1.32 in run 2.

### The two close results depend on how fast the laptop was

| | Run 1 | Run 2 |
|---|---|---|
| Move without §6 | 11.16 ms | 7.64 ms |
| Move with C asking for one state | 11% more | 11% more |
| Today's check, planned once, 10 groups at the cap | 1.67 ms | 1.09 ms |
| A with C | 44% more | 39% more |

So the share is about the same in both runs, and the limit in ms is met when the machine is faster. The plans show no wrong path: only index lookups, and no sequential scan (`case4-move-one-state.txt` and `case6-20states-10-groups-AC.txt` in both `plans/` folders). What is left is work: C's read in a move takes 0.61 to 0.83 ms with its round trip, about 0.3 to 0.4 ms of it inside PostgreSQL. The check reads 92 more pages for 10 groups with 20 types each.

### The two estimates in the ADR

| Estimate | Measured |
|---|---|
| Two new indexes: about 95 MB for 500,000 stamped tickets | **96 MB when built afresh**, as a migration would. 134 MB after loading the tickets one by one, which is closer to daily use |
| RR26: a page can take about 1.3 s, when few of a company's 200,000 tickets match a rule | **0.52 s**, with 3 processes in parallel and the pages in the system's cache; the count took 0.50 s without its limit of 170 ms. That is for a rule on a field without a usable index (`slow-page.sh` drops the group's indexes in a transaction and rolls back). With them, case 3's group rule took 6 to 9 ms, so RR26 doesn't apply to groups like this one. On a cold cache or without parallel workers the page is slower |

### The statistics target stays at the default

**My finding from the 1% run was wrong for the full size.** There, the company with 10,000 tickets missed the row estimate, and a target of 200 fixed it. At full size that company is estimated within 2.1 times with either target. The smallest company (100 tickets) is the close one: 9.4 times off with the default, and 12.5 and 10.7 with 200, which misses. So 200 doesn't help, and `ANALYZE` takes twice as long. The smallest company's counts took 4.1 ms at most at p95, so the wrong estimate costs nothing here.

## Run it

Needs git, Go, Docker and a POSIX shell (Git Bash works). From this folder:

```sh
./run.sh up            # check out the prototype branch, build, start two containers
./run.sh setup 10000   # 1% of the data; without a number: 1,000,000 + 1,000,000 tickets
./run.sh all           # or: ./run.sh case 1 ... case 6, sizes, statistics
./run.sh pgbouncer     # after case 6: candidate A through PgBouncer, not timed
./run.sh report        # the tables
./run.sh down          # remove the containers and their data
```

Each case can run alone and saves its own file in `results/`, with the plans in `results/plans/`. A noisy cell is marked, not dropped: its two halves differ by more than 25% at p50. `CPUS` (4), `MEMORY` (8g), `RUNS` (200) and `EVERY` (`1`: case 6 also runs B, D and the other combinations) can be set.

## What is here

| Path | What |
|---|---|
| Branch `TICK-1919/spike-prototype` | The code under test: `d41ccf76`, the Technical Architect's prototype, and the harness in `bench/adr017-a1-speed`. **Never merged** |
| `harness/` | A copy of that harness for the record. The Go files are `.go.txt`, because two tests of the platform read every `.go` file in the repository, also those with the build tag `ignore` |
| `harness/sql/golden/` | The SQL that was checked, written by a golden test from the engine: page and count of cases 1 to 3, the session check today and as RFC-059 has it, and its candidates (`case6-session-A`, `-AC`, `case6-move-C`; not measured in the slot: `-AD`, `-C`, `-B-first`, `-B-second`, `-BC-second`), and case 4's extra statements (`case4-create-lock`, `case4-create-company`, `case4-move-allowed`) |
| `harness/sql/schema.sql` | RFC-059 §6. `S6:` marks each place where §6 differs from the older spike files |
| `harness/sql/stamp_reuses_plan.sql` | Case 4's candidate for the stamp's trigger |
| `harness/sql/seed.sql`, `groups_seed.sql` | The data of §7 |
| `results-full/run1/`, `run2/` | The full-size run and its rerun: `report.md`, raw numbers, plans |
| `slow-page.sh` | The slow page of RR26. Its output is `results-full/slow-page.txt` |
| `results-1pct/` | The 1% run: tables in `report.md`, raw numbers, plans |
| `plan-on-empty.sh` | A separate test of candidate A, below. Its output is `results-1pct/plan-on-empty.txt` |

## How it measures

- **Time** is the whole Go call as `nava_app` under row-level security, transaction included: `store.List` for a page, the count that `store.List` runs for a count, the pipeline for a create and a move, `portalsession.PGStore.Check` for the session check. 30 warm-up runs, then 200 timed ones. Case 5: 20 readers with 50 runs each.
- **Plans and buffers** come from separate `EXPLAIN (ANALYZE, BUFFERS)` runs of the same SQL and values.
- **Case 4** runs in turns on two databases with the same tickets: `nava` with §6 and `nava_base` without. C's read in a move is that of a person in 10 groups at the cap. `case4-split` shows where the time of the `INSERT` goes inside PostgreSQL.
- **Machine:** PostgreSQL 16.10 in a container with 4 cores and 8 GB, with the settings of `compose.yaml`. The harness has its own container with 2 cores, on the same network.

**Choices that the RFC leaves open:**

| Choice | Why |
|---|---|
| The rule in cases 1, 2 and 5 is "the requester may read" | RFC-059 §2 calls it most tenants' rule |
| Case 3, group rule: the count passes up to 200 ms | It has to stop at the engine's 170 ms budget; 30 ms is for the cancel and the transaction around it |
| Case 6: the states differ between groups, so 10 groups at the cap add up to 200 states for a type | The worst case. Real groups would mostly name the same states |
| `statistics` is extra: case 1's counts with the statistic's target at 200, and at the default | It is a candidate for the row estimate |
| Case 6 also times the candidates below, a person whose company doesn't share, and a person of a small tenant | Asked for on TICK-1919. Every outside user has a session, about 56,000 |

## Case 6: the candidates

**Why the check is planned on every request today: two settings, and each is enough by itself.** `nava-core`'s pool sends unnamed statements (`QueryExecModeExec`, `cmd/nava-core/identity.go`), so nothing is kept. And the role `nava_app` has `plan_cache_mode = force_custom_plan` (`db/grants.yaml`, TICK-339), so PostgreSQL would plan a prepared statement each time too. The role's setting has a good reason: a reused plan made a list take 398 ms.

Today's check here is the one on `main` since TICK-1918 (`664726a0`), with its extra join.

| Candidate | What it does |
|---|---|
| **A** | Prepares the check's statement on each connection, and lifts the role's setting for that statement only (`SET LOCAL`, in the same round trip) |
| **A with C** | The check reads which types a person may see and answer, not the states. A move reads the states for its type in its own transaction, under the same conditions (N2) |
| D (dropped) | With A: the check adds the rights up by type in SQL, still in one row. Only with `EVERY=1` |
| B (dropped) | Reads the rights in a second statement, only if the company shares. Only with `EVERY=1` |

The limits are judged against today's check **planned as often as the candidate's**. The tables also show the difference to today's check as it is now.

## The 1% run, 29 December 2026

This came before the full-size run and led to the candidates. **Where the two differ, the full-size run counts.**

Prototype `f548d02f`, 10,000 + 10,000 tickets, on an i7-1260P laptop (16 threads) that was also running other containers. **List and write times at this size say nothing about the limits**, but what §6 adds to a write is mostly independent of the size. Case 6's tables have their full size here.

**Case 6, after a vacuum: ms more at p50 than today's check, with short states and at the cap (20 states of 50 bytes). The limit is 0.5, and 1 at p95.**

| Person | RFC-059 | A | **A with C** |
|---|---|---|---|
| Company doesn't share | 0.87 / 0.68 | 0.01 / 0.02 | **-0.08 / -0.05** |
| In no group | 1.39 / 0.72 | 0.07 / -0.01 | **-0.04 / -0.07** |
| In 1 group | 0.72 / 1.45 | 0.19 / 0.27 | **0.08 / 0.01** |
| In 10 groups | 2.28 / 8.64 | 0.91 / 3.32 | **0.45 / 0.51** |
| Small tenant, 1 group | 1.36 / 1.00 | 0.06 / 0.10 | **-0.02 / 0.02** |

- **A with C is the best, and is just over the limit in one cell:** 10 groups at the cap, 0.51 ms more at p50 and 1.21 at p95. The run before had 0.48 and 1.07.
- **A alone fits up to one group** and misses for 10.
- **D is dropped:** at the cap it added 9.18 ms for a person in 10 groups, because PostgreSQL unpacks and sorts 4,000 states for every check (`case6-with-D.json`, from prototype `97a2203b`).
- **The whole check gets faster:** 1.1 to 2.0 ms at p50 with A and C, against 5.4 to 7.9 ms for today's check. Most of that is A, and it would help without company sharing too.

**A's plan is good for both tenants.** The large and the small tenant were read with the same 15 index lookups and no sequential scan, in A and A with C. A person in one group with short states took 40 and 39 pages.

**A works through PgBouncer** (`./run.sh pgbouncer`: the platform's image, transaction mode, `max_prepared_statements = 100`). 8 clients shared at most 3 server connections: no error and the expected rights every time. The server connection looked at had used only reused plans.

**A's risk: a plan is kept while its tables grow.** A plan made on an empty table is bad once the table has grown:

| What was empty when the plan was made | Before the next vacuum | After it |
|---|---|---|
| The rights table, A without a guard | 170,368 pages, 598 ms at p50 | 114 pages |
| The rights table, **A as built here** | 255 pages, 6.6 ms (3.0 with C) | 121 pages |
| Every table of the check (`plan-on-empty.sh`) | **Every reused plan was stopped after 5 s, today's check included** | 24 to 121 pages |

- The guard has two parts: the plan is made without sequential scans, and the rights are looked up group by group (`OFFSET 0`). Turning off sequential scans alone made it worse: 904,215 pages.
- A plain `VACUUM` made PostgreSQL plan again, so autovacuum should end the bad time. **The danger is many rows arriving before autovacuum runs, above all a bulk import into an empty system.** If A ships, such an import has to end with `ANALYZE` or `VACUUM`.

## Case 4: where the time goes (1% runs)

**These numbers are from the 1% runs,** so they differ from the full-size ones at the top. The full-size breakdown is in `results-full/run1/case4-split.json` and `results-full/run2/case4-split.json`; the table for it in both `report.md` files is empty.

**Nearly all of a stamped create's extra time is in the write code's own two statements, not in the trigger, the foreign key or the indexes.** These are the lock and the lookup of the company (RFC-059 §4), one round trip each, and the lookup is planned every time.

| Part of a stamped create | p50, ms | In the run before |
|---|---|---|
| **The lock and the company lookup, two round trips** | **0.81** | **0.56** |
| The stamp's trigger, planned every time | 0.18 | 0.12 |
| The stamp's foreign key | 0.04 | 0.03 |
| Row and indexes, more than without §6 | 0.02 | -0.01 |

The last three come from `EXPLAIN ANALYZE`, which adds time of its own. So the parts add up to a bit more than the total below. "The run before" is a first run of case 4 on the same code (`results-1pct/case4-first-run.md`).

| Version | ms more at p50 (limit 1) | In the run before |
|---|---|---|
| Create, §6 as written | 0.86 | 0.75 |
| Create, both statements in one round trip | 0.76 | 0.42 |
| Create, trigger keeps its plan | 0.81 | 0.89 |
| **Create, both fixes** | **0.48** | **0.40** |
| Move without C's read | 0.57 | 0.25 |
| Move, C reads all states | 2.50, miss | 1.35, miss |
| **Move, C asks for one state** | **1.30, miss** | **0.81** |

- **§6 as written passes in these two runs**, after 1.07 to 3.04 ms in the earlier ones. A round trip took 0.07 to 0.15 ms now and about 0.37 ms then. So the result depends on the round trip, and one round trip less makes it safer. The rule of the lock holds: they are still two statements, and the second gets its snapshot after the first has the lock.
- **The trigger's lookup is planned every time**, as expected. Keeping its plan takes the trigger from 0.18 to 0.07 ms. It needs the same guard as A: without it, a plan made on an empty table read all 56,005 people (15 ms); with it, one index lookup, also before the first vacuum (`plan-on-empty.sh`).
- **The foreign key** costs 0.04 ms, and 0.02 with a kept plan. PostgreSQL's own trigger function runs that check, so the setting can't be put on it.
- **The move:** asking for one state takes 0.79 ms instead of 1.48. With §6's own cost it is around the limit: under it once, over it once.
- WAL: 280 bytes more for a create, 264 to 323 for a move, limit 700; 0 for an unstamped create.
- Not §6: the other foreign keys of `records` are also planned for every create. Kept plans would take them from 0.23 to 0.10 ms.

## The other cases

| Result | Numbers | Candidate |
|---|---|---|
| **Case 1 misses the row estimate for a company with 10,000 tickets** | 6 rows planned, 75 real: 12.5 times off, limit 10. The statistic has 100 places by default, and the 99 other tenants' unstamped tickets compete for them. I expected the same at full size, but it isn't so (see above) | Target 200: 50 planned, 1.5 times off. Not needed at full size |
| Cases 2, 3 and 5 | Passed. One cell of case 5 missed once in an earlier run (154.96 ms at p95, limit 150) | |

## Left for the build (TICK-1920)

The prototype doesn't have these, and the test doesn't need them:

| What | Why |
|---|---|
| `nava_erasure`: `SELECT` and `DELETE` on `external_customer_group_member` | Erasing a person has to remove their memberships |
| `nava_worker`: `SELECT` and `DELETE` on `external_unshare` | The worker has to finish and clear an unshare |
| Row-level security policies for roles other than `nava_app` | §6's policies name only `nava_app`, so with forced row security the other roles see no rows |
| Rights on types that are no longer shared have to be dropped | `spikeRights` returns them |
| With A: a migration that changes the statement's result makes the kept statement fail with `0A000 cached plan must not change result type` | Decide: retry once, or accept one failed request per connection |
| With A: the setting stays on this one statement, never on the pool, and `db.ParseFailureCloser` stays | TICK-339, TICK-550 |
| With A: a plan made while the check's tables are empty stays bad until the next vacuum | A bulk import into an empty system has to end with `ANALYZE` or `VACUUM`. If A wins, this goes into the amendment as a risk |
| With C: a move asks for its one target state; `GET …/transitions` reads the list | Both reads need the same conditions (N2) in one shared piece of SQL |
| With C: both reads are tied to the session's `K` (`AND i.customer_id = $K`) | If a person moves to another company between the session check and the move, the read would answer with the new company's rights for a ticket stamped with the old one |
| With C: both reads check that type `$3` is shared now | N2 leaves out types that the tenant doesn't share now. Today the read checks only the tenant's switch |
| With C: if `Move` hasn't been loaded, a transition plan adds no company arm. Needs a test | A forgotten load then gives less, never more |
| With C: the explainer reads `Move` through the same shared SQL | N2 names it as the only other place that sets the sets. The amendment has to say so |
| With A: set the mode back with `SET LOCAL plan_cache_mode TO DEFAULT` and `SET LOCAL enable_seqscan TO DEFAULT`, not with a fixed value. The trigger's `ALTER FUNCTION … SET` goes into the migration | `db/grants.yaml` stays the only place that defines the role's setting |
| The lock and the lookup in one round trip need READ COMMITTED: a test, or at least a comment at the call | Under REPEATABLE READ the lookup could miss a commit that happened while the lock was waited for |
| A test that runs `EXPLAIN` on the kept plans of A and of the trigger on empty tables, and fails on any `Seq Scan` | The guard is then enforced by a test |
