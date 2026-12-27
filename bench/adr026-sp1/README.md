# SP-1 of ADR-026: what apps add to saving a ticket

Throwaway bench for TICK-1748. No production file changes: the changed save path is `save-path.patch`, applied to the commit in `BASE` in a worktree under `bin/sp1/src`. Results go to [`docs/adr/ADR-026/spikes/sp1/`](../../docs/adr/ADR-026/spikes/sp1/README.md).

## Commands

| Command | What it does | Needs a CPU slot |
|---|---|---|
| `sh bench/adr026-sp1/run.sh build` | Patched source, test binary and relay images. Uses the pinned Go image, not the host's Go | No |
| `sh bench/adr026-sp1/run.sh check` | On 20,000 executions: correctness tests, plans, 16 untimed saves in every state, and a very short trial of the pairs and rounds, marked as a trial | No |
| `NAVA_SP1_SLOT=1 NAVA_SP1_ONLY='^create' sh bench/adr026-sp1/run.sh slot` | The measurement, then the relay run, then the tables | **Yes**; refuses without the variable |
| `sh bench/adr026-sp1/run.sh report DIR` | Tables from the raw output | No |
| `python bench/adr026-sp1/test_report.py` | Tests of the report's verdicts, on made-up numbers | No |

`NAVA_SP1_ONLY` runs only the tables whose name matches a regular expression. `'^create'` leaves out updates, which the Technical Architect judges from the small-data cost pass and the create tables.

## What is compared

"Handlers" are rows of `app_trigger` on the ticket type for the saved event.

| State | Code | Handlers |
|---|---|---|
| today | The handler built without the option, so the unpatched path apart from nil checks | 0 |
| 0 handlers, no row | Patch | 0 |
| 0 handlers, 10 false | Patch | 10, whose `when` is false |
| N each | Patch: one `app_execution` INSERT and one outbox INSERT per handler, a round trip each (RFC-052 D6 as written) | N, all match |
| N one statement (a) | Patch: one statement inserts all executions and outbox rows, in a round trip the save already sends | N, all match |
| 1 outbox row (b) | Patch: one outbox row per save; the worker would match. Only the save is timed | 10 |

- `when` is one `eq` on `site`, a field the save sets. An update changes `site` and nothing else.
- The handler lookup joins the save's existing prefetch batch, so it adds a statement but no round trip.
- `when` is decided before the INSERT, on the values the INSERT must store. So a create with no match, or with (a) or (b), still writes in the commit's round trip. A create in state "each" can't.

## Method

- **Same harness as the budget row** "Create, 8 clients, `gaps` type" (`internal/server/records_perf_integration_test.go`): in-process handler, 8 clients, a PostgreSQL container with 2 GB `shared_buffers` and `fsync` on. `harness.patch` adds this spike's test and makes three seed sizes readable from the environment; the defaults stay.
- **Data:** the row's 400 tenants and 800,000 records, plus 600 tenants with app rows only. 1,000,000 executions, 100,000 of them in the measured tenant, which has 20 apps and 50 handlers. The others have 5 and 5.
- **Tenants:** the large tenant in every table. The small tenants also run for create on `gaps`, because the row's 47.2 ms is theirs.
- **0 handlers on `gaps`: in pairs.** Rounds of the same code differ by more than the 1 ms this line allows. So one run switches between today and the other handler every 5 s, in the order A B B A, for 8 minutes (96 blocks). All 8 clients stop between two blocks. Both sides save over the same `app_trigger` rows, which today never reads.
    - Three pairs, for the large and for the small tenants: today / no row, today / today, today / 10 false. Today / today is the same code twice and shows the noise.
    - The result is the difference in p95 with a 95% interval, from 2,000 resamples of whole blocks. The four blocks of one A B B A stay together, because they share the same drift. In a simulation with made-up drift, resampling single blocks gave intervals up to 1.7 times as wide.
- **Everything else: in rounds.** 60 s per state, 5 rounds, the first thrown away. The result is the median of the rounds' p95.
    - Before each round and each pair: `VACUUM (ANALYZE)` on `outbox`, `app_execution`, `records` and `app_trigger`, a wait for autovacuum, then `CHECKPOINT`.
    - The order changes each round. In the counted rounds, today follows a different state each time and never comes first; `TestSP1Order` checks that.
- **Nothing voids a round or a pair.** A slow host or storage probe, autovacuum still running, other busy containers, failed saves and "today" over 50 ms are flags on the line.
- **If 10 handlers miss** in either shape for create on `gaps`, 3 and 5 run in both shapes, with a "today" of their own.
- **Cost per save** comes from a separate pass that isn't timed: 200 saves, 1 client, PostgreSQL's own counters. Buffers leave out the system catalogs. WAL includes background writes, so read it as a rough number.
- **Relay:** the real `nava-relay`, PgBouncer and Temporal of `compose.yaml` in the project `nava-sp1-relay`, with `fsync` on; 10,000 waiting rows of one tenant, 3 times. The rows have kind `nava.interpreter`, because Temporal's authorizer refuses `nava.app` today. No worker runs, so nothing executes what the relay starts.

## Pass lines

| Case | Line |
|---|---|
| Create, `gaps`, 0 handlers, both variants | In pairs. **Pass:** the whole interval is at or below 1 ms. **Miss:** all of it is above. **Otherwise "not resolved":** the Technical Architect judges it from the interval and the cost pass |
| Create, `gaps`, 1 handler | p95 at most 50 ms |
| Create, `gaps`, 3, 5 and 10 handlers | Same line. The highest count that passes becomes the limit |
| `gapless` creates | Reported beside today, no line |

**Slow day:** if today is over 50 ms, 1 to 10 handlers may add at most 2.8 ms, and the table is flagged. The today / today interval stands beside that line. A result closer to the line than the far end of that interval is "not resolved". The pair compares blocks 5 s apart, so it probably shows less noise than there is between rounds; the p95 of every round is in the table too.

## Cost of the slot

8 clients and PostgreSQL share the host's 16 cores. Nothing else heavy should run, and the `nava` compose stack must be stopped.

Estimated from the program, not measured, for `NAVA_SP1_ONLY='^create'`:

| Part | Minutes |
|---|---|
| Seeding | 25 |
| 6 pairs of 8 minutes | 51 |
| 95 rounds of 60 s, each with about 10 s for `VACUUM` and 10 s for the rest | 127 |
| Cost pass, 23 states | 13 |
| Relay | 15 |
| **Total** | **231, about 3.9 h** |
| If 10 handlers miss for the large and the small tenants | 73 more, **about 5.1 h** |

The 10 s for `VACUUM` is a guess for full-size tables. Every line of the raw output has the real figure (`prep_seconds`).
