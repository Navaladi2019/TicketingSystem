# SP-F2: do 32 file transfers at once slow down creating tickets?

**FAIL, in one process and in two.** With 32 transfers running, the p95 of ticket creation was 343 ms (large tenant) and 998 ms (small tenants) in one process, and 743 ms and 933 ms with a second process. The line is 50 ms. "Today" was 29.8 and 36.4 ms.

**Question.** With 32 transfers of 25 MiB running through `nava-core`, does the p95 of ticket creation stay at or below 50 ms, for the large and for the small tenants?

Method, commands and pass lines: [`bench/adr033-spf2/README.md`](../../../../../bench/adr033-spf2/README.md).

## Result, 2027-01-02, 02:32 to 04:20 UTC

One laptop carries everything: the clients, `nava-core`, the store, PostgreSQL and one disk. i7-1260P, 16 logical CPUs, 24 GiB for Docker, WSL2 virtual disk, `postgres:16.10` with `fsync` on, `versity/versitygw:v1.12.0` with `--fsync` and TLS, Go 1.27.5. 400 tenants, 400,000 tickets in the large one. Median of 4 rounds of 60 s each, 8 clients.

| Table | State | p50 ms | p95 ms (each round) | Saves a second | MB/s up / down | Whole machine busy |
|---|---|---|---|---|---|---|
| Large tenant | today | 21.0 | **29.8** (25, 29, 37, 31) | 369 | | 35% |
| | 32 transfers, one process | 153.4 | **343.1** (374, 1861, 266, 312) | 30 | 154 / 386 | 57% |
| | 32 transfers, two processes | 71.4 | **742.9** (734, 651, 752, 929) | 45 | 133 / 210 | 33% |
| Small tenants | today | 21.2 | **36.4** (43, 29, 41, 32) | 335 | | 34% |
| | 32 transfers, one process | 153.4 | **997.8** (1044, 952, 340, 1171) | 25 | 123 / 360 | 47% |
| | 32 transfers, two processes | 80.2 | **933.1** (1128, 215, 739, 1601) | 40 | 112 / 184 | 32% |

- **The verdict doesn't hang on the noise:** the best single round with transfers was 215 ms.
- **Load:** 32 requests were open at every sample. The median moving bytes was 26 to 27 in one process and 16 to 17 in two. Under 28 is flagged, but doesn't soften a fail: more transfers wouldn't make tickets faster.
- **Nothing failed in the rounds:** no save and no transfer.
- **Memory of `nava-core`, peak:** 200 MiB with transfers, 176 MiB without. The second process used 180 MiB.

Full tables: [`results/tables.md`](results/tables.md). Raw output beside it.

## Why: the disk first, then the CPU

After the scored rounds, four diagnosis runs changed one thing each. They used the large tenant only and rounds of 20 s, and **they aren't scored**.

| Run | p95 ms, one process | p95 ms, two processes | "Today" in the same run | MB/s up + down, one / two | Seconds in which no block moved, one / two |
|---|---|---|---|---|---|
| Scored run, as designed | 343 | 743 | 30 | 540 / 343 | 48 / 49 of about 240 |
| Store without `--fsync` | 235 | 121 | 29 | 800 / 669 | 0 / 0 of about 80 |
| Files in memory, never on the disk | 211 | 116 | 25 | 853 / 706 | 0 / 0 |
| At most 2 CPUs for the store and 2 for the second process | 107 | 128 | 45 | 193 / 158 | 18 / 21 |
| Files in memory **and** those CPU limits | 50.5 | 51.7 | 38 | 366 / 313 | 0 / 5 |

- **Measured, disk:** one flush of PostgreSQL's log took 36 to 41 ms with transfers and 5 ms without. Without the store's flushes, or without its files on the disk, the long stalls are gone.
- **Measured, CPU:** with the disk out of the way, the machine was 86 to 96% busy and p95 was still 2 to 4 times the line.
- **Inferred:** a ticket save waits for its own flush behind the store's flushes on the same disk, and for a CPU behind hashing and TLS. So splitting the process alone can't fix it: both processes share the disk and the CPUs.
- **Not shown:** that any setup passes. Only the last row comes near 50 ms, in a run with a noisy "today", with slower transfers, and with files in memory, which is no way to keep them.
- **Not known:** how this looks when the store and PostgreSQL have disks of their own, or run on other machines.

In the last two rows, the limit of 2 CPUs on the second process doesn't apply to one process; there, only the store is limited.

## The two sums behind a reservation

As `nava_app` with row-level security, 200 runs each, all files from today.

| Sum | 20,000 files: p50 / p95 ms, staff | 50,000 files: p50 / p95 ms, staff |
|---|---|---|
| Storage | 3.5 / 4.4 | 8.6 / 9.3 |
| The day's amount | 5.9 / 9.4 | 22.5 / 24.6 |

Outside users are a little lower. At 50,000 files PostgreSQL reads the whole `attachments` table with 2 extra workers (4,601 buffers), because most rows belong to this tenant: [`results/plans.txt`](results/plans.txt).

## Flagged

- `tick1354-pg`, `tick1354-temporal` and `tick1354-tpg` ran throughout, at under 3% of one core together at the start. The owner hadn't answered whether they may be stopped.
- The UX Design Lead's run on TICK-2020 was allowed beside the slot.
- Something outside Docker freed about 14 GB on the host's disk between 03:45 and 04:04 UTC. "Today" was slower in the two runs with CPU limits, so read those two with care. The scored run had ended at 03:36.
- The storage probe was slow before 7 of the 24 counted rounds, "today" among them.
- 22 saves of "today" failed in the noise pair of the small tenants, all in one moment: the ticket number took longer than its limit of 200 ms. That is 0.01% of them, and no counted round was affected.
- Docker's virtual disk grew by about 27 GB during the run.

## Commands

`sh bench/adr033-spf2/run.sh build`, then with `NAVA_SPF2_SLOT=1`: `run.sh slot`, and `run.sh probe memory`, `probe memory-cap`, `probe cap`, `probe nofsync`, in that order.

## What the harness check showed, 2027-01-01, after the method review

On small data: 6 tenants, 6,000 records in the large one, `fsync` off for PostgreSQL. Machine: i7-1260P, 16 logical CPUs, 24 GiB for Docker, `postgres:16.10`, `versity/versitygw:v1.12.0`, Go 1.27.5. At most 2 CPUs for each container. Other agents' containers were running, and every line is flagged for that.

| Check | Result | Output |
|---|---|---|
| Correctness, files of 25 MiB | 9 of 9 tests pass. One changed byte stops a download: none of that block is sent. No database connection is held while an upload or a download stands still for 1.5 s | [`tests.txt`](harness-check/tests.txt) |
| The routes broken on purpose, in five ways | A test fails each time | [`break.txt`](harness-check/break.txt) |
| The report's verdicts on made-up rounds | 17 of 17 tests pass. No pass is printed when saves or transfers are missing | [`report-tests.txt`](harness-check/report-tests.txt) |
| Smoke run, files of 25 MiB | The harness works in all 12 rounds: no save or transfer failed. In all 8 rounds with transfers, fewer than 28 were moving bytes in the median. That is a note and doesn't stop the slot. See below | [`verdict.txt`](harness-check/smoke/verdict.txt) |
| Trial of the whole slot, files of 2.5 MiB | Complete for both tables and both deployments. Every round with transfers has the same flag as the smoke run | [`trial-tables.md`](harness-check/trial-tables.md), raw `.jsonl` beside it |

The trial's times mean nothing, so they aren't written down.

## Two findings from the repeated trial

**1. A bug in `run.sh` would have capped the slot at 2 CPUs for each container.** A helper overwrote the variable with the CPU limit, so the "no limit" of the slot would have become 2. Fixed: every container's limit is now read back from Docker, recorded, and compared with the one asked for.

**2. With that cap, 28 moving transfers weren't reached.**

| Smoke run, files of 25 MiB | Median of `active`, each round | Requests waiting for a connection, on average | CPU of the process with the transfers |
|---|---|---|---|
| One process | 26.5, 26.5, 26, 27 | 0 to 0.2 | 2.0 of 2 |
| Two processes | 19, 27, 14.5, 26.5 | 4.5 to 15.9 | 1.9 to 2.0 of 2 |

- **Measured:** the process that carries the transfers used all the CPU it was allowed, in every round.
- **Inferred:** requests wait for CPU before and after their bytes move, and with 4 connections they queue behind each other. Without a cap this should mostly go away.
- **Since answered by the slot:** no, 28 isn't reached without a cap either.
