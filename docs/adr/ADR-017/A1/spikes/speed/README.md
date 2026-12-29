# Speed test for company sharing (RFC-059 §7)

**Status: the harness works; the full-size run has not been done.** It needs a CPU slot from the owner, after the Technical Architect has confirmed that the SQL in [`harness/sql/golden/`](harness/sql/golden/) is the engine's. This file will hold the report.

It answers whether lists, counts, saving a ticket and the session check stay within the limits of [RFC-059 §7](../../rfc/RFC-059-customer-company-ticket-sharing.md) once a company shares its tickets.

## Run it

Needs git, Go, Docker and a POSIX shell (Git Bash works). From this folder:

```sh
./run.sh up            # check out the prototype branch, build, start two containers
./run.sh setup 10000   # 1% of the data; without a number: 1,000,000 + 1,000,000 tickets
./run.sh all           # or: ./run.sh case 1 ... case 6, sizes, statistics
./run.sh report        # the tables
./run.sh down          # remove both containers and their data
```

Each case can run alone and saves its own file in `results/`, with the plans in `results/plans/`. A noisy cell is marked, not dropped: its two halves differ by more than 25% at p50. `CPUS` (4), `MEMORY` (8g), `RUNS` (200) and `EVERY` (every combination in case 6) can be set.

## What is here

| Path | What |
|---|---|
| Branch `TICK-1919/spike-prototype` | The code under test: `d41ccf76`, the Technical Architect's prototype, and the harness in `bench/adr017-a1-speed`. **Never merged** |
| `harness/` | A copy of that harness for the record. The Go files are `.go.txt`, because two tests of the platform read every `.go` file in the repository, also those with the build tag `ignore` |
| `harness/sql/golden/` | The SQL to check, written by a golden test from the engine: page and count of cases 1 to 3, the session check today and as RFC-059 has it, and its candidates (`case6-session-A`, `-AC`, `-B-first`, `-B-second`, `-BC-second`, `-C`, and `case6-move-C`) |
| `harness/sql/schema.sql` | RFC-059 §6. `S6:` marks each place where §6 differs from the older spike files |
| `harness/sql/seed.sql`, `groups_seed.sql` | The data of §7 |
| `results-1pct/` | The 1% run: tables in `report.md`, raw numbers, plans |
| `plan-on-empty.sh` | A separate test of candidate A, below. Its output is `results-1pct/plan-on-empty.txt` |

## How it measures

- **Time** is the whole Go call as `nava_app` under row-level security, transaction included: `store.List` for a page, the count that `store.List` runs for a count, the pipeline for a create and a move, `portalsession.PGStore.Check` for the session check. 30 warm-up runs, then 200 timed ones. Case 5: 20 readers with 50 runs each.
- **Plans and buffers** come from separate `EXPLAIN (ANALYZE, BUFFERS)` runs of the same SQL and values.
- **Case 4** runs in turns on two databases with the same tickets: `nava` with §6 and `nava_base` without.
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

| Candidate | What it does |
|---|---|
| **A** | Prepares the check's statement on each connection, and lifts the role's setting for that statement only (`SET LOCAL`, in the same round trip). PgBouncer is already set up for prepared statements (`max_prepared_statements = 100`), but the harness connects without PgBouncer, so that isn't tested |
| **B** | Reads the rights in a second statement, only if the company shares |
| **C** | The check reads which types a person may see and answer, not the states. A move reads the states for its type in its own transaction |

The limits are judged against today's check **planned as often as the candidate's**. The tables also show the difference to today's check as it is now.

## The 1% run, 29 December 2026

10,000 + 10,000 tickets on an i7-1260P laptop (16 threads) that was also busy with other containers. **List and write times at this size say nothing about the limits.** Case 6 does: its tables have their full size here.

**Case 6, after a vacuum: ms more at p50 than today's check. The limit is 0.5, and 1 at p95.**

| Person | RFC-059 | B | C | A | **A with C** |
|---|---|---|---|---|---|
| Company doesn't share | 0.69 to 0.87 | 0.03 to 0.13 | 0.66 to 0.83 | -0.07 to -0.01 | **-0.10 to -0.09** |
| In no group | 0.60 to 1.39 | 0.94 to 2.17 | 0.58 to 0.95 | 0.03 to 0.11 | **-0.06 to 0.07** |
| In 1 group | 0.95 to 1.59 | 1.74 to 1.92 | 1.05 to 1.14 | 0.18 to 0.36 | **0.05 to 0.06** |
| In 10 groups | 3.52 to 8.61 | 3.76 to 8.18 | 1.34 to 2.35 | 1.66 to 2.76 | **0.48 to 0.83** |
| Small tenant, 1 group | 0.66 to 2.19 | 1.12 to 2.83 | 0.62 to 1.95 | 0.10 to 0.23 | **0.04 to 0.15** |

- **A with C is the best, and it still misses for a person in 10 groups:** 1.36 and 2.86 ms more at p95, on a noisy machine. In the run before, it passed at the cap (0.47 and 0.93) and missed with short states. The small tenant missed once at p95 (1.52, noisy).
- **The whole check gets faster:** 1.0 to 2.9 ms at p50 with A and C, against 4.7 to 10.2 ms for today's check. Most of that is A, and it would help without company sharing too.
- **B with A or C isn't worth it.** With A it was slower than A alone for everyone whose company shares (`case6-every-combination.json`, from an earlier commit).
- **C moves some cost to the move:** reading the states took 1.26 ms at p50, for 10 groups at the cap. The whole move took 10.72 ms instead of 9.40. RFC-059 has no limit for it.

**A's risk: a plan is kept while its tables grow.** The same plan served the large and the small tenant, with 40 and 39 pages for a person in one group with short states. But a plan made on an empty table is bad once the table has grown:

| What was empty when the plan was made | Before the next vacuum | After it |
|---|---|---|
| The rights table, A without a guard | 170,368 pages, 446 ms at p50 | 114 pages |
| The rights table, **A as built here** | 255 pages, 5.5 ms | 121 pages |
| Every table of the check (`plan-on-empty.sh`) | **Every reused plan was stopped after 5 s, today's check included** | 0.6 to 2.8 ms |

- The guard has two parts: the plan is made without sequential scans, and the rights are looked up group by group (`OFFSET 0`). Turning off sequential scans alone made it worse: 904,215 pages.
- A plain `VACUUM` made PostgreSQL plan again, so autovacuum should end the bad time. **The danger is many rows arriving before autovacuum runs, above all a bulk import into an empty system.** If A ships, such an import has to end with `ANALYZE` or `VACUUM`.

**The other cases**

| Result | Numbers | Candidate |
|---|---|---|
| **Case 1 misses the row estimate for a company with 10,000 tickets** | 6 or 7 rows planned, 75 real: 10.7 to 12.5 times off, limit 10. The statistic has 100 places by default, and the 99 other tenants' unstamped tickets compete for them. At full size the proportions are the same | Target 200: 51 planned, 1.5 times off. The count took 2.87 ms at p50, against 3.97 |
| **Case 4: a stamped create misses its time limit** | 1.07 to 3.04 ms more at p50 in the last four runs, limit 1; the machine was noisy. WAL: 280 bytes more for a create, 264 for a move, limit 700; 0 for an unstamped create | None yet: the full-size run decides |
| **Case 5: one cell missed** | 154.96 ms at p95 for page 1 of the company with 10,000 tickets, limit 150, noisy. It passed in the runs before | None: the full-size run decides |

"Fewer groups or types", the RFC's answer to a miss in case 6, doesn't help a person in no group with the RFC's own statement. With A and C it does fit, if 10 groups still miss.
