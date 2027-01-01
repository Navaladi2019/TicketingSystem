# SP-F2: do 32 file transfers at once slow down creating tickets?

**Open: not measured yet.** The harness is built and ran end to end on small data. The [method](../../../../reviews/tick-2021-sp-f2-method.md) is approved. The measurement needs a CPU slot from the owner (TICK-2021).

**Question.** With 32 transfers of 25 MiB running through `nava-core`, does the p95 of ticket creation stay at or below 50 ms, for the large and for the small tenants?

Method, commands and pass lines: [`bench/adr033-spf2/README.md`](../../../../../bench/adr033-spf2/README.md).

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
- **Not known:** whether 28 is reached without a cap. Only the slot's smoke run can show that.
