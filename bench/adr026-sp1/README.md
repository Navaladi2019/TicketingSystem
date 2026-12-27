# SP-1 of ADR-026: what apps add to saving a ticket

Throwaway bench for TICK-1748. No production file changes: the changed save path is `save-path.patch`, applied to the commit in `BASE` in a worktree under `bin/sp1/src`. Results go to [`docs/adr/ADR-026/spikes/sp1/`](../../docs/adr/ADR-026/spikes/sp1/README.md).

## Commands

| Command | What it does | Needs a CPU slot |
|---|---|---|
| `sh bench/adr026-sp1/run.sh build` | Patched source, test binary and relay images. Uses the pinned Go image, not the host's Go | No |
| `sh bench/adr026-sp1/run.sh check` | Correctness tests, plans, and 16 untimed saves in every state, on 20,000 executions | No |
| `NAVA_SP1_SLOT=1 sh bench/adr026-sp1/run.sh slot` | The measurement, then the relay run, then the tables | **Yes**; refuses without the variable |
| `sh bench/adr026-sp1/run.sh report DIR` | Tables from the raw output | No |

`NAVA_SP1_ONLY` runs only the tables whose name matches a regular expression. `'^create, gaps'` leaves out updates and `gapless`.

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
- **Rounds:** 60 s per state, 5 rounds, the first thrown away. The order moves by one state each round. The result is the median of the rounds' p95.
- **Nothing voids a round.** A slow host or storage probe, autovacuum still running, other busy containers, failed saves and "today" over 50 ms are flags on the line.
- **If 10 handlers miss** for create on `gaps`, 3 and 5 run too, with a "today" of their own.
- **Cost per save** comes from a separate pass that isn't timed: 200 saves, 1 client, PostgreSQL's own counters. Buffers leave out the system catalogs. WAL includes background writes, so read it as a rough number.
- **Relay:** the real `nava-relay`, PgBouncer and Temporal of `compose.yaml` in the project `nava-sp1-relay`, with `fsync` on; 10,000 waiting rows of one tenant, 3 times. The rows have kind `nava.interpreter`, because Temporal's authorizer refuses `nava.app` today. No worker runs, so nothing executes what the relay starts.

## Pass lines

| Case | Line |
|---|---|
| Create, `gaps`, 0 handlers, both variants | p95 within 1 ms of today |
| Create, `gaps`, 1 handler | p95 at most 50 ms. If today is over 50 ms: at most 2.8 ms more than today, flagged |
| Create, `gaps`, 10 handlers | Same line. The highest count that passes becomes the limit |
| Updates, `gapless` | Reported, no line |

## Cost of the slot

- 8 clients and PostgreSQL share the host's 16 cores. Nothing else heavy should run.
- Estimated from the program, not measured: 175 rounds of about 70 s (3.4 h), 45 min for seeding and the cost pass, 15 min for the relay. **About 4.5 h, and 5.5 h if the tables with 3 and 5 handlers run.**
- With `NAVA_SP1_ONLY='^create, gaps'`, which holds every pass line: about 2.5 h, or 3.5 h with 3 and 5 handlers.
