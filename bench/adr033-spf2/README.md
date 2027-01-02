# SP-F2 of ADR-033: do 32 file transfers at once slow down creating tickets?

Throwaway bench for TICK-2021. No production file changes: the changed `nava-core` is `nava-core.patch`, the test is `harness.patch`, and both are applied to the commit in `BASE` in a worktree under `bin/spf2/src`. Results go to [`docs/adr/ADR-033/spikes/sp-f2/`](../../docs/adr/ADR-033/spikes/sp-f2/README.md).

## Commands

All are `sh bench/adr033-spf2/run.sh <command>`. They need Docker; the tables need Python 3.

| Command | What it does | Needs the slot |
|---|---|---|
| `check` | Correctness tests with 25 MiB files on small data | No |
| `break` | Breaks the routes in five ways; each time a test must fail | No |
| `trial` | The whole slot on small data, with at most 2 CPUs for each container: the smoke run with 2 clients, then 2.5 MiB files, 2 clients and 2 rounds of 4 s. A STOP of the smoke run is printed, but doesn't end the trial. Its times mean nothing and aren't printed | No |
| `build` | Test binary and images | No |
| `slot` | The smoke run, the measurement, then the tables | **Yes**; refuses without `NAVA_SPF2_SLOT=1` |
| `probe NAME` | After `slot`: the large tenant's rounds of 20 s with one cause changed (`nofsync`, `memory`, `cap`, `memory-cap`). Not scored | **Yes** |
| `status` | What is missing | No |
| `report [DIR]` | Tables from the raw output | No |

`python bench/adr033-spf2/test_report.py` tests the report's verdicts on made-up numbers.

**In the slot:** `NAVA_SPF2_SLOT=1 sh bench/adr033-spf2/run.sh slot`, after `build`. After a cut, the same command goes on with what is missing. A file gets its final name only when it is complete, and the rounds of one table are one file, because they are compared with "today" of the same database. What a cut left of a file is kept as `<file>.cut-<time>`: the table runs again as a whole, and the rows already measured stay on record.

**Smoke run:** `slot` starts with small data, 2 rounds of 10 s per state, 8 clients, files of 25 MiB and the slot's own PostgreSQL and CPU settings, in the folder `smoke`. Its times aren't used. It stops the slot only if the harness is broken in any round:

| In a smoke round | Slot |
|---|---|
| No save succeeded, over 1% of the saves or transfers failed, or there are no rounds | Stops |
| No block moved in one direction | Stops |
| The median of `active` is under 28 | Goes on, prints a note |
| No file finished in one direction, but blocks moved: 10 s can be too short for a slow upload | Goes on, prints a note |

The counted rounds are judged more strictly (see "Pass line"). A failed smoke run is kept as `smoke.failed-<time>` and runs again at the next start.

**CPU limits:** the slot sets none. `run.sh` reads each container's real limit back from Docker, writes it to `machine.txt` and stops if it isn't the one asked for.

## What is compared

| State | Ticket creation goes to | Transfers go to | Connection pools |
|---|---|---|---|
| today | `core` | none | 20 |
| 32 transfers, one process | `core` | `core` | 20 |
| 32 transfers, two processes | `core16` | `files`, the same program | 16 and 4 |

All three processes run in every state, so an idle one costs the same everywhere. Each process also has the number allocator's own pool of 4, as `nava-core` has today. It isn't part of the 20: PgBouncer has a pool of its own for it (`nava_alloc`), and the content routes never use it.

## Method

- **Ticket creation** is the budget row "Create, 8 clients, `gaps` type" (`docs/budgets.md`): its seed (400 tenants, 400,000 records in the large one, 1,000 in each small one), its requests, 8 clients, PostgreSQL with 2 GB `shared_buffers` and `fsync` on. Two tables: the large tenant, and the small tenants.
- **Difference from the row: HTTP.** The row calls the handler inside the test process. Here every create is a real HTTP request to another container, because transfers and creates must share a process. So "today" is measured again, and its p95 isn't comparable with the row's 42.4 and 47.2 ms.
- **Transfers:** 32 places, each starting its next file as soon as the last one ends. 22 are staff (8 people), 10 are outside users (4 people); half up, half down; 4 tenants, of which one is the large one. Files are 25 MiB of random bytes. Clients read and write as fast as they can.
- **Upload:** sign-in, visibility query, claim of the attempt, commit. Then the bytes, with one SHA-256 per 1 MiB block and one of the whole file, and no database connection. Then one transaction: rights again, object stored, attachment with its hashes, audit entry, outbox row.
- **Download:** sign-in and visibility query. The first block is read and checked, then the audit entry is committed, then bytes are sent. Every block is checked before it is sent.
- **Made by the load program, not by a route:** the reservation an upload needs, and the deletion of each uploaded object, so the disk doesn't fill. Both are extra work for PostgreSQL and the store that runs beside the transfers.
- **Store:** `versity/versitygw:v1.12.0` with `--fsync` and TLS 1.3, files in a Docker volume on the same machine, client `aws-sdk-go-v2` with its defaults (a trailing checksum on uploads).
- **Rounds:** 60 s per state, 5 rounds, the first thrown away. The result is the median of the 4 rounds' p95. Before each round: `VACUUM (ANALYZE)`, a wait for autovacuum, `CHECKPOINT`, 50 creates to warm up, and a wait until all 32 transfers run. In the counted rounds, "today" never comes first and follows each other state twice (`TestSPF2Order`).
- **Noise:** "today" against itself in 96 blocks of 5 s in the order A B B A, with a 95% interval from 2,000 resamples. The noise of a table is the larger of that interval's far end and the largest distance of a "today" round from the median of "today". This is SP-1's rule (TICK-1748). For a deployment's verdict, the largest distance of its own rounds from their median counts too, because rounds under load can differ more.
- **Nothing voids a round.** Flags on the line: slow host or storage probe, autovacuum still running, other containers, a paused machine, more than 5% CPU taken by the host, failed saves, failed transfers, fewer than 30 transfers open at some second, and fewer than 28 moving bytes in the median of a round.
- **Proof of load,** sampled every second and saved in the raw output: transfers open at the clients (`running`), transfers moving bytes in the server (`active`), files finished, blocks hashed and checked. Only `active` proves load: a request that waits for a database connection is open but moves nothing. The tables also show how many requests waited for a connection on average, and the seconds in which no block moved.
- **The two sums behind a reservation** (RFC-067 §3): 200 runs each at 20,000 and 50,000 files in one tenant, all from today, one in five by an outside user, as `nava_app` with row-level security, with `EXPLAIN (ANALYZE, BUFFERS)` in `plans.txt`.

## Pass line

The first line of the tables gives each deployment one verdict, with the p95, the distance to 50 ms and the noise of both tables.

| Result | First line |
|---|---|
| Median p95 at most 50 ms in the large **and** the small tenants | `PASS` |
| The same, but transfers or saves are missing in a counted round | `PASS NOT PROVEN: <reason>`; the Technical Architect rules |
| Over 50 ms in one of them, and "today" isn't. Also when transfers are missing: more of them wouldn't make it faster | `FAIL` |
| Over 50 ms, and "today" is too | `THE TECHNICAL ARCHITECT RULES`: the line shows whether the added p95 is less or more than 2.8 ms, or closer to it than the noise |
| A table wasn't measured | `NOT COMPLETE` |

- **Transfers are missing** if, in a round, the median of `active` is under 28, no file finished in one direction, or failed transfers are over 1% of the files finished.
- **Saves are missing** if none succeeded or over 1% failed. This counts for "today" too.
- **Any other flag** on that deployment's rounds: `, with flagged rounds: <reason>` after the verdict.
- **Distance to 50 ms not larger than the noise:** `, WITHIN THE NOISE`. The line stays at 50 ms.
- **MB/s of two processes as a percentage of one process** stands beside the second verdict. A much lower figure means that tickets stay fast because files are slower.

The second deployment decides only if the first fails.

## What this doesn't measure

- Places per person and tenant, the type check, retries, and virus scanning.
- A proxy, PgBouncer and a browser between the client and `nava-core`.
- A Keycloak token. Sign-in here is the test's own table of tokens.
- Ticket creation apart from the load program. One program moves the 32 clients' bytes and times the creates, so its own delay can be in the p95. That makes a pass harder, not easier. If both deployments fail, look at `CPU driver` first.
- Slow clients. They hold a place longer but use less CPU at a time, so fast clients are the harder case for ticket creation.
- Another machine. Clients, `nava-core`, the store and PostgreSQL share the 16 logical CPUs here; the tables show what each used.
- The two sums in a database with many tenants' files. Here the tables hold little more than the two measured tenants, so PostgreSQL may read a whole table where it would use an index in production. `plans.txt` shows which.

## Time and disk in the slot

Estimated, not measured. The rest of a round (`prep_seconds`, probes, warm-up, waiting for the transfers) was 1 to 4 s on small data and is taken as 20 s here; seeding at full size hasn't run yet.

| Part, for each of the two tables | Minutes |
|---|---|
| Seeding | 10 |
| The two sums (first table only) | 1 |
| Noise: 96 blocks of 5 s | 9 |
| 15 rounds of 60 s, each with about 20 s around it | 20 |
| **Total for both tables** | **about 80** |
| Smoke run, once, before the tables. It took 8 minutes in the trial | 8 |

**Ask for 2 hours**, with all 16 logical CPUs and nothing else running. `build` comes before that.

**Disk:** keep 25 GB free. A save took about 7 KB in the trial, so at 1,000 saves a second a table grows by about 10 GB; the seed, WAL (at most about 8 GB) and roughly 2 GB of files come on top. Each table starts on a new database and an empty store.
