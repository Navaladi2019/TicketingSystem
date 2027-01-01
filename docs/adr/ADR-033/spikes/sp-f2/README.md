# SP-F2: do 32 file transfers at once slow down creating tickets?

**Open: not measured yet.** The harness is built and ran end to end on small data. The measurement needs the method review and a CPU slot from the owner (TICK-2021).

**Question.** With 32 transfers of 25 MiB running through `nava-core`, does the p95 of ticket creation stay at or below 50 ms, for the large and for the small tenants?

Method, commands and pass lines: [`bench/adr033-spf2/README.md`](../../../../../bench/adr033-spf2/README.md).

## What the harness check showed, 2027-01-01

On small data: 6 tenants, 6,000 records in the large one, `fsync` off for PostgreSQL. Machine: i7-1260P, 16 logical CPUs, 24 GiB for Docker, `postgres:16.10`, `versity/versitygw:v1.12.0`, Go 1.27.5. Other agents' containers were running, and every line is flagged for that.

| Check | Result | Output |
|---|---|---|
| Correctness, files of 25 MiB | 9 of 9 tests pass. One changed byte stops a download: none of that block is sent. No database connection is held while an upload or a download stands still for 1.5 s | [`tests.txt`](harness-check/tests.txt) |
| The routes broken on purpose, in five ways | A test fails each time | [`break.txt`](harness-check/break.txt) |
| Trial of the whole slot, files of 2.5 MiB | Complete for both tables and both deployments. 32 transfers were open at every sample, and blocks moved in every interval. No save failed | [`trial-tables.md`](harness-check/trial-tables.md), raw `.jsonl` beside it |

The trial's times mean nothing, so they aren't written down.
