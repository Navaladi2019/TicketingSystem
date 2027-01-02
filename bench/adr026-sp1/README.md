# SP-1 of ADR-026: what apps add to saving a ticket

Throwaway bench for TICK-1748. No production file changes: the changed save path is `save-path.patch`, applied to the commit in `BASE` in a worktree under `bin/sp1/src`. Results go to [`docs/adr/ADR-026/spikes/sp1/`](../../docs/adr/ADR-026/spikes/sp1/README.md).

## Commands

All are `sh bench/adr026-sp1/run.sh <command>`.

| Command | What it does | Needs the slot |
|---|---|---|
| `check` | Correctness tests on 20,000 executions | No |
| `trial` | The whole slot on small data: plans, 16 untimed saves per state, very short pairs and rounds, 20 relay rows. Its times mean nothing | No |
| `pack FILE` | The patched code as `FILE.tar.gz`, about 5 MB. It has no `.git`, login or key file | No |
| `build` | Test binary and relay images, in the pinned Go images | No |
| `slot` | The measurement, then the relay run, then the tables | **Yes**; refuses without `NAVA_SP1_SLOT=1` |
| `start` | `slot` in the background, so a lost login doesn't end it | **Yes** |
| `status` | Whether it runs, and what is missing | No |
| `report [DIR]` | Tables from the raw output | No |

`python bench/adr026-sp1/test_report.py` tests the report's verdicts on made-up numbers.

`NAVA_SP1_ONLY` runs only the tables whose name matches a regular expression. `'^create'` leaves out updates, which the Technical Architect judges from the small-data cost pass and the create tables.

## The slot on InstaBox

The machine is `nava-bench`: Linux, 4 cores, 8 GB, 20 GB of disk. It needs Docker with Compose. It gets the packed code and nothing else.

1. Here: `sh bench/adr026-sp1/run.sh pack sp1`, then copy `sp1.tar.gz` over.
2. There, before the slot: `tar xzf sp1.tar.gz && cd sp1 && sh bench/adr026-sp1/run.sh build`. In a packed copy, `build` ends by deleting its Go files **and all of Docker's build cache**, because the disk is small.
3. In the slot: `NAVA_SP1_SLOT=1 NAVA_SP1_ONLY='^create' sh bench/adr026-sp1/run.sh start`.
4. Until it is finished: `NAVA_SP1_ONLY='^create' sh bench/adr026-sp1/run.sh status`. This also keeps the machine awake. After each table, copy `bin/sp1/slot` off.

**After a cut,** repeat step 3. Only what is missing runs.

- The output folder has one file for each pair, for each table's rounds and for each table's cost pass. A file gets its final name only when it is complete.
- The rounds of one table are one unit, because they are compared with "today" of the same session. A cut there costs at most 55 minutes.
- Each table starts on a new database, so a table that runs after a cut starts from the same size as any other. The table with 3 and 5 handlers is one of them.
- If the machine is paused during a pair or a round and then goes on, that pair or round is repeated.
- **A lost database:** if PostgreSQL stops during a pair or a table's last round, its file can still be finished, with the flag "failed saves", and `start` then skips it. Look at `error_text`. If the database was gone, move that file out of the folder and run `start` again. Do this only for a lost database, never because of the numbers, and name the file in the results.

**What was different in the slot of 31 December 2026.** This is what the machine needed, and one later decision.

- **Disk:** the harness was planned for 200 saves a second. The first minutes gave about 780, and the database grew 5.4 MB a second with 11 GB free, so a whole table on one database would have filled the disk.
- **Rounds of 30 s, not 60 s** (`NAVA_PERF_SECONDS=30`), on a database of their own. `slot-drive.sh` ran beside `run.sh`: after a table's three pairs it ended the test once and started it again. The pairs are unchanged. It also ends the test when less than 1.5 GB is free.
- **3 and 5 handlers** became a fixed part during the run. Only the choice of tables changed, not how a save or a round works. The new test was built elsewhere; `slot-more.sh` puts it in place when the planned tables are finished, and starts it.
- **The host's CPU limit:** InstaBox can hold a free machine to one core after about an hour of load, here after 72 and after 37 minutes. Run `slot-steal.sh` beside the measurement from the start, and judge with `steal_check.py`: more than 5% in a counted round, or in a 20 s group of a pair, makes the whole table limited. `slot-again.sh` measures units again into a folder of their own.
- **Docker** kept its data on the root disk (7 GB free) and saw 2 of the 4 cores. Its data folder was moved to `/data` and Docker was restarted before `build`.
- The harness log says "400 tenants". That is a fixed text of the older test; the database had 20.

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

- **Same harness as the budget row** "Create, 8 clients, `gaps` type" (`internal/server/records_perf_integration_test.go`): in-process handler, 8 clients, a PostgreSQL container with 2 GB `shared_buffers` and `fsync` on. For the smaller machine, `effective_cache_size` is 4 GB instead of 6 and `max_wal_size` 2 GB instead of 8. `harness.patch` adds this spike's test and makes three seed sizes readable from the environment; the defaults stay.
- **Data: one pod, which is 20 tenants.** One large tenant with 400,000 records and 19 small ones with 1,000 each, the sizes of the budget row. 1,000,000 executions: 100,000 in the large tenant, the rest spread over the other 19. The large tenant has 20 apps and 50 handlers, the others 5 and 5.
- **Tenants:** the large tenant in every table. The small tenants also run for create on `gaps`, because the row's 47.2 ms is theirs. With only 19 of them, each gets thousands of new tickets during its table, so they don't stay small. Today and the other states alternate, so this reaches all of them.
- **Other machine, other numbers:** the 47.2 ms come from 16 cores and 400 tenants. Results are compared only with "today" of the same run, as added time in ms and in percent.
- **0 handlers on `gaps`: in pairs.** Rounds of the same code differ by more than the 1 ms this line allows. So one run switches between today and the other handler every 5 s, in the order A B B A, for 8 minutes (96 blocks). All 8 clients stop between two blocks. Both sides save over the same `app_trigger` rows, which today never reads.
    - Three pairs, for the large and for the small tenants: today / no row, today / today, today / 10 false. Today / today is the same code twice and shows the noise.
    - The result is the difference in p95 with a 95% interval, from 2,000 resamples of whole blocks. The four blocks of one A B B A stay together, because they share the same drift. In a simulation with made-up drift, resampling single blocks gave intervals up to 1.7 times as wide.
- **Everything else: in rounds.** 60 s per state (30 s in the slot, see above), 5 rounds, the first thrown away. The result is the median of the rounds' p95.
    - Before each round and each pair: `VACUUM (ANALYZE)` on `outbox`, `app_execution`, `records` and `app_trigger`, a wait for autovacuum, then `CHECKPOINT`.
    - The order changes each round. In the counted rounds, today follows a different state each time and never comes first; `TestSP1Order` checks that.
- **Nothing voids a round or a pair.** A slow host or storage probe, autovacuum still running, other busy containers, failed saves and "today" over 50 ms are flags on the line.
- **Noise, for every table** (Quality, Testing & CI Advisor, set before the results): the larger of the far end of the today / today interval and the largest distance of a counted "today" round from the median of "today". Tables on `gapless` have no such pair, so theirs comes from the rounds alone. If the added p95 is closer to 2.8 ms than that, the result is "not resolved against 2.8 ms".
- **A limit of 30 s rounds:** autovacuum and checkpoints fall into some rounds and not into others. Single rounds may differ more, and the cost of 10 handlers under long, steady load may be slightly understated.
- **3 and 5 handlers always run** for create on `gaps`, large and small tenants, in both shapes, with a "today" of their own. (Until 20:20 UTC on 31 December 2026 they ran only if 10 missed. The Technical Lead changed that before any handler result was read: on a fast machine 10 can pass 50 ms and still add more than the reference machine has to spare, 2.8 ms or 5.9%.)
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

## Time in the slot

8 clients, PostgreSQL and the test share the 4 cores. Nothing else may run on the machine.

Estimated from the program, not measured, for `NAVA_SP1_ONLY='^create'`:

| Part | Minutes |
|---|---|
| Seeding, 3 databases | 24 |
| 6 pairs of 8 minutes | 52 |
| 95 rounds of 60 s, each with about 10 s for `VACUUM` and 10 s for the rest | 127 |
| Cost pass, 23 states | 13 |
| Relay, 3 times 10,000 rows | 25 |
| **Total** | **241, about 4 h** |
| If 10 handlers miss for the large and the small tenants | 73 more, and 16 for two databases: **about 5.5 h** |

Both fit in one run of at most 8 hours. `build` comes before that.

**Disk:** `slot` wants 10 GB free before it starts. In the trial a save took roughly 8 KB. A table with 54 minutes of saves then needs about 6 GB at 200 saves a second, plus about 2 GB of seed and 2 GB of WAL. `machine.txt` records the free disk, `host.txt` the size of every database.

The 10 s for `VACUUM` is a guess for full-size tables. Every line of the raw output has the real figure (`prep_seconds`).
