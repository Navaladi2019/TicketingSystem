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

Each case can run alone and saves its own file in `results/`, with the plans in `results/plans/`. A noisy cell is marked, not dropped: its two halves differ by more than 25% at p50. `CPUS` (4), `MEMORY` (8g) and `RUNS` (200) can be set.

## What is here

| Path | What |
|---|---|
| Branch `TICK-1919/spike-prototype` | The code under test: `d41ccf76`, the Technical Architect's prototype, and the harness in `bench/adr017-a1-speed`. **Never merged** |
| `harness/` | A copy of that harness for the record. The Go files have the build tag `ignore`; only the branch compiles |
| `harness/sql/golden/` | The SQL to check, written by a golden test from the engine: page and count of cases 1 to 3, and the session check with and without rights |
| `harness/sql/schema.sql` | RFC-059 §6. `S6:` marks each place where §6 differs from the older spike files |
| `harness/sql/seed.sql`, `groups_seed.sql` | The data of §7 |
| `results-1pct/` | The 1% run: tables in `report.md`, raw numbers, plans |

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
| `statistics` is extra and recorded only | It measures a candidate fix, below |

## The 1% run, 29 December 2026

10,000 + 10,000 tickets on an i7-1260P laptop (16 threads) that was also busy with other containers. **List and write times at this size say nothing about the limits.** Three results don't depend on the number of tickets, or keep their proportions, so they are worth reading before the slot:

| Result | Numbers | Candidate |
|---|---|---|
| **Case 6 misses its time limit, also for a person in no group.** The group tables have their full size here | After a vacuum, at p50: 0.54 to 0.93 ms more in no group, 0.61 to 3.19 in one, 2.01 to 9.27 in ten. Limit 0.5. The pages are within their limits: at most 90 more of 130. PostgreSQL plans the statement on every request: 3.3 to 9.7 ms for planning, 0.3 to 1.4 for running it | Not measured: plan the statement once per connection; read the rights in a second statement, only for a person whose company shares; add up the states only when a ticket is moved. Adding up 4,000 states in Go took 3.1 ms by itself |
| **Case 1 misses the row estimate for a company with 10,000 tickets** | 6 rows planned, 75 real: 12.5 times off, limit 10. The statistic has 100 places by default, and the 99 other tenants' unstamped tickets compete for them. At full size the proportions are the same | `ALTER STATISTICS … SET STATISTICS 200`: 50 planned for 75, 1.5 times off |
| **Case 4: a stamped create is close to its limit** | 1.07 ms more at p50, limit 1; both sides were noisy. WAL: 280 bytes more for a create, 264 for a move, limit 700; 0 for an unstamped create | None yet: the full-size run decides |

"Fewer groups or types", the RFC's answer to a miss in case 6, wouldn't help the person who is in no group.
