# SP-1: what apps add to saving a ticket

**Status: measured on 31 December 2026 and 1 January 2027, with gaps. Decided on 1 January 2027 by the Technical Architect, confirmed by the Technical Lead.** Method, commands and pass lines: [`bench/adr026-sp1/README.md`](../../../../../bench/adr026-sp1/README.md).

**Question:** does a ticket create on a `gaps` type, with 8 clients, stay at or under 50 ms p95 when one app handler matches, and within 1 ms of today when none does?

## Decisions

| Question | Decision |
|---|---|
| How many handlers? | **At most 3 per ticket type and event,** counted over all apps. Handlers whose `when` is false count too. It is a starting limit: raising it later breaks nothing |
| How are the rows written? | **With one statement per save,** fallback (a), in the record's own transaction. Fallback (b) is rejected |
| The miss with 0 matching handlers? | **Accepted until TICK-1758 measures it.** The 1 ms line stays; it is not widened to 2 ms. TICK-1758's timed run measures 3 handlers of which none matches, with the cheaper match. If that misses, it is fixed there |

- **Milliseconds decide, not percent,** because the added work per save is a fixed amount. That the added milliseconds are the same on the reference machine is reasoned, not measured.
- **The limit of 3** rests on the large tenant and on `gaps` types. For `gapless` types the limit of 3 is assumed: only the round trips were counted, no valid time exists.
- **The limit is enforced when an app's handlers are written** (TICK-1753), never when a ticket is saved.

The rest of this page is the evidence and the recommendation as they were before the decision.

## Answer

**With one matching handler: yes, on this machine.** With none: not shown.

| Case | Result |
|---|---|
| 1 handler, 50 ms line | **Pass.** 18.4 ms with a statement each, 16.8 ms with one statement (a). "Today" is only 15.3 ms here, so this line decides little |
| 0 handlers, no row, 1 ms line | Small tenants **pass** (-1.27 to +0.36 ms). Large tenant **not resolved** (-2.09 to +2.82 ms) |
| 0 handlers match out of 10, 1 ms line | Small tenants **miss** (+1.07 to +1.90 ms). Large tenant **not resolved** (+0.67 to +1.12 ms). The match was then made cheaper, but **there is no valid measurement of that fix** |
| 10 handlers | 28.3 ms with a statement each, 18.0 ms with (a) |
| `gapless` creates | **No valid time.** Both attempts ran while the host limited the machine to one core |

### Recommendation

**Insert with one statement per save, fallback (a), and start with a limit of 3 handlers per ticket type and event.**

- **Why (a):** it stays at 4 round trips whatever the number of handlers, where a statement each takes 25 at 10. At 10 handlers it adds 2.75 ms instead of 13.04 ms. It writes the same rows in the same transaction, so D6's promise holds: no event is lost or sent for a save that was rolled back.
- **Why not (b):** it adds the least (+1.02 ms), but moves the match out of the save's transaction, which departs from D6. The gain over (a) is smaller than the noise.
- **Why 3:** it is the only count that is clearly below the 2.8 ms the reference machine has to spare. Clearly is a narrow word here: 1.58 ms added, 1.19 ms of noise, so it clears the line by 0.03 ms. 5 and 10 are not resolved.
- **Raising a limit later is easy; lowering it breaks customers' apps.** With (a), the added time rises slowly (1.58, 2.23 and 2.75 ms for 3, 5 and 10), so a measurement on the reference machine may well allow more.
- **The relay points the same way.** It starts about 180 rows a second for one tenant. So one tenant can keep up about 59 saves a second with 3 handlers, 35 with 5 and 18 with 10 before its executions queue up (worked out, not measured).

**One disagreement was left to the Technical Architect, who decided for milliseconds.** In percent, every count is above the reference machine's 5.9% headroom, even 1 handler with (a) (+10.4%). In milliseconds, 3 is below it. I go by milliseconds, because the added work is a fixed amount per save and "today" is three times as fast here. That is a judgement, not a measurement.

**What this rests on.** This rests on the large tenant and on `gaps` types. For `gapless` types the limit of 3 is assumed: only the round trips were counted, no valid time exists.

### What this differs from in RFC-052

- **Limit:** 3 instead of 10 event handlers per ticket type (§5).
- **Insert shape:** D6's rows stay; they are written by one statement instead of one each.
- **`app_trigger.app_id`:** one more column, see below.

## What is missing

1. **With handlers, no small-tenant table is usable as a result.** Only the large tenant's are, and of those only the table for 3 and 5 handlers is checked against the 5% rule (point 4). That matters because today's tightest figure, 47.2 ms, is a small tenant's.
2. **The fix for the miss at 0 handlers isn't shown to work.** See "0 handlers".
3. **`gapless` has counts, but no times.**
4. **The steal log starts on 1 January at 00:41 UTC.** For the tables of the first evening, only InstaBox's own CPU record could be checked. It shows no hold before 21:27 UTC, but it misses short losses. In the large tenant's "no row" pair, saves fell to 62% and 53% of normal for 40 s (20:21:30 to 20:22:10 UTC), and InstaBox's record shows a steady 91% in that time. The host is the likely cause; that isn't proven. So the six pairs and the table for 1 and 10 handlers are **not checked against the 5% rule**. The limit and the insert shape don't depend on them: the table for 3 and 5 handlers is fully checked.

## Machine and run

- **InstaBox machine `nava-bench`:** 4 virtual CPUs (AMD EPYC), 8 GB, 20 GB disk, kernel 6.18.60, Docker 29.8.2, PostgreSQL 16.10 with `fsync` on. Clients, server code and database share the 4 cores.
- **Data:** 20 tenants, one with 400,000 records and 19 with 1,000; 1 million `app_execution` rows; 145 `app_trigger` rows.
- **Not comparable with 47.2 ms,** which comes from 16 cores and 400 tenants. Compare only with "today" of the same table.
- **Rounds of 30 s, not 60 s,** because 60 s would have filled the disk. Approved by the Quality, Testing & CI Advisor. The limit of this: single rounds may differ more, and the cost of 10 handlers under long, steady load may be slightly understated.
- **No save failed** in any table, and no file was moved away.

**InstaBox limits a free machine.** After [about an hour of load](https://instabox.sh/docs/limits) it can be held to one core. That happened twice: from 21:27:30 UTC on 31 December, after 72 minutes, and from about 05:25 UTC on 1 January, after 37 minutes.

**The rule for a limited table,** set before any repeated result was read: if the host takes more than 5% of the CPU in one counted round, the whole table is limited; for pairs, the same for each A B B A group of 20 s. It is applied as written, even where a round is only just over.

| Part | Program | Verdict |
|---|---|---|
| Six pairs, 31 December | First | **Not checked against the 5% rule.** One pair has a 40 s slowdown that InstaBox's record doesn't show, see "What is missing", point 4 |
| Large tenant, 1 and 10 handlers, 31 December | First | **Not checked against the 5% rule** |
| Large tenant, 3 and 5 handlers, 1 January | First | **Valid,** at most 1.6% |
| Small tenants, all handlers, 31 December | First | Limited to one core |
| Small tenants, all handlers, repeated 1 January | First | **Limited** by the 5% rule: 5.6% in one round; 7.8% and 6.3% in two |
| Pairs today / today and "10 false", 1 January | With the cheaper match | **Limited** by the 5% rule: worst groups 6.7% to 13.2% |
| `gapless`, 31 December and 1 January | First; then with the cheaper match | Limited to one core, both times |

**Two more things to know:**
- Copying a 33 MB file to the machine overlapped round 1 of "10, a statement each" and the first 2 seconds of round 1 of "10, one statement (a)", large tenant. Both stay in.
- I saw the first p95 values of the large tenant before I wrote the report code for the noise rule. The rule itself was already set.

## Results with handlers, large tenant

Create on a `gaps` type, 8 clients, 4 counted rounds of 30 s per state. p95 is the median of the rounds.

| State | p50 | p95 | p99 | Added p95 | 50 ms line | Against 2.8 ms |
|---|---|---|---|---|---|---|
| **Table 1,** noise 2.27 ms: today | 9.5 | 15.3 | 18.4 | | | |
| 1, a statement each | 11.6 | 18.4 | 21.8 | +3.16 ms (+20.7%) | pass | not resolved |
| 1, one statement (a) | 10.6 | 16.8 | 19.9 | +1.58 ms (+10.4%) | pass | not resolved |
| 10, a statement each | 21.0 | 28.3 | 31.5 | +13.04 ms (+85.5%) | pass | **more** |
| 10, one statement (a) | 11.7 | 18.0 | 21.0 | +2.75 ms (+18.1%) | pass | not resolved |
| One outbox row (b) | 10.2 | 16.3 | 19.6 | +1.02 ms (+6.7%) | pass | not resolved |
| **Table 2,** noise 1.19 ms: today | 9.5 | 15.6 | 19.8 | | | |
| 3, a statement each | 13.6 | 20.1 | 23.2 | +4.54 ms (+29.2%) | pass | **more** |
| 3, one statement (a) | 10.7 | 17.1 | 20.3 | +1.58 ms (+10.1%) | pass | **less** |
| 5, a statement each | 15.4 | 22.2 | 25.7 | +6.68 ms (+43.0%) | pass | **more** |
| 5, one statement (a) | 11.2 | 17.8 | 21.1 | +2.23 ms (+14.3%) | pass | not resolved |

Noise is the larger of the far end of the today / today interval and the largest distance of a "today" round from its median. "Not resolved" means closer to 2.8 ms than that.

## 0 handlers, in pairs

Added p95 against today, 96 blocks of 5 s, 95% interval. Line: at most 1 ms.

| Pair | Large tenant | Small tenants |
|---|---|---|
| Today / no row | +0.46 ms (-2.09 to +2.82): not resolved | -0.25 ms (-1.27 to +0.36): **pass** |
| Today / 10 whose `when` is false | +0.89 ms (+0.67 to +1.12): not resolved | +1.46 ms (+1.07 to +1.90): **miss** |
| Today / today, the noise | -0.04 ms (-0.44 to +0.30) | -0.02 ms (-0.19 to +0.15) |

**What was changed after the miss:** every save parsed all 10 conditions from JSON again, and listed the changed fields even when no handler fired. Now each condition is parsed once and kept, and the list is built only when a handler needs it. The correctness tests pass.

**What the new pairs say: nothing valid.** They are limited by the 5% rule. For the large tenant, today also differed from itself (+0.20 to +1.44 ms), which alone makes "10 false" not resolved. For information only:

| Limited, not a result | Large tenant | Small tenants |
|---|---|---|
| Today / 10 whose `when` is false, with the change | +0.81 ms (+0.12 to +1.30) | +0.79 ms (+0.02 to +1.44) |
| Today / today | +0.71 ms (+0.20 to +1.44) | +0.02 ms (-0.18 to +0.17) |

- Don't subtract one session from the other: these are two sessions.
- They are for a warm cache with one entry, because all 10 test handlers have the same condition. The first save after a restart still parses. The real code (TICK-1758) needs this cache with a size limit.

**Options given to the Technical Architect, who chose the first** and keeps the 1 ms line for TICK-1758's timed run:

| Option | What it means |
|---|---|
| **Accept it with the limit of 3** (my preference) | The case that missed has 10 handlers waiting. With a limit of 3 it can't occur. "3 false" wasn't measured; that it costs less than "10 false" is an inference |
| Measure the pairs again on a machine without a CPU limit | About 35 minutes. It would settle the 1 ms line for both tenant sizes |
| Allow 2 ms for a type with handlers of which none fires | Changes the budget. The first session's whole intervals lie below 2 ms |

## Small tenants with handlers: marked extra information, not a result

The repeat of 1 January, limited by the 5% rule. InstaBox's own record shows no hold in that time.

| State | Added p95, small tenants (limited) | Large tenant (3 and 5 valid; 1 and 10 not checked against the 5% rule) |
|---|---|---|
| 1, a statement each | +3.13 ms | +3.16 ms |
| 1, one statement (a) | +2.21 ms | +1.58 ms |
| 3, a statement each | +4.93 ms | +4.54 ms |
| 3, one statement (a) | +1.60 ms | +1.58 ms |
| 5, a statement each | +7.31 ms | +6.68 ms |
| 5, one statement (a) | +3.66 ms | +2.23 ms |
| 10, a statement each | +12.91 ms | +13.04 ms |
| 10, one statement (a) | +3.12 ms | +2.75 ms |

- **They point the same way on the shape:** (a) adds less than a statement each at every count.
- **They agree roughly on the added time.** The largest difference is 5 handlers with (a), 1.43 ms more here, and that state had a limited round.
- **Which way the limited rounds push:** in the table for 1 and 10, the limited round belongs to "10, one statement (a)" and can only make (a) look slower. In the table for 3 and 5, one is "today", which can make the added time look too small. So that table supports no limit.

## `gapless`: counts only

- (a) and (b) stay at 4 round trips, like today. A statement each takes 6 with 1 handler and 24 with 10.
- **The times are not usable.** On one core, "today" had a p95 of 175 ms. In both attempts, 10 handlers with a statement each were by far the slowest (462 and 487 ms). That fits how `gapless` works: saves of one type wait for each other, so every round trip inside the save is paid by all of them. How large the effect is on four cores was not measured.

## Cost of one create, 1 client, full data

| State, large tenant, `gaps` | Round trips | Statements | Buffers | WAL |
|---|---|---|---|---|
| Today | 4 | 19 | 165 | 8.4 kB |
| 0 handlers, 10 false | 4 | 20 | 170 | 8.4 kB |
| 1, a statement each / (a) | 7 / 4 | 22 / 21 | 201 / 201 | 10.3 kB / 10.3 kB |
| 3, a statement each / (a) | 11 / 4 | 26 / 21 | 221 / 221 | 13.5 kB / 13.5 kB |
| 5, a statement each / (a) | 15 / 4 | 30 / 21 | 266 / 266 | 17.1 kB / 16.7 kB |
| 10, a statement each / (a) | 25 / 4 | 40 / 21 | 476 / 476 | 27.9 kB / 26.8 kB |
| One outbox row (b) | 4 | 21 | 175 | 9.2 kB |

Each matching handler costs about 1.8 kB of WAL in either shape. Updates weren't timed; their counts are in the small-data check below.

## Relay

The real `nava-relay` against the stack's Temporal, 10,000 waiting rows of one tenant, three times: **178, 176 and 190 rows a second.** All rows started, none was retried. This ran on 1 January at 00:36 UTC, before the steal log began.

## Raw output

Everything is in [`results/`](results/): `first/` (31 December, and 3 and 5 handlers for the large tenant), `again/` (small tenants repeated), `fixed/` (last part), the steal log, and InstaBox's CPU record (`host-cpu.json`).

- Tables made from it: [`tables-valid.md`](results/tables-valid.md) and [`tables-limited.md`](results/tables-limited.md).
- Unpack the pairs with `gunzip`, then `python bench/adr026-sp1/report.py FOLDER`. It takes the noise from the today / today pair in the same folder, so put the first small-tenant pair beside the files of `again/`.
- Steal per round and group: `python bench/adr026-sp1/steal_check.py STEAL.log host-cpu.json FOLDER`.

## What the small-data check shows

27 December 2026, PostgreSQL 16.10 in Docker, limited to 3 CPUs, `fsync` off, a 16-CPU Windows host shared with other work. **These are counts and plans, not speeds.**

### The correctness checks pass

Raw output: [`harness-check/tests.txt`](harness-check/tests.txt).

| Check | Result |
|---|---|
| 1, 3 and 10 matching handlers give exactly that many executions and outbox rows, for create and update, `gaps` and `gapless`, each shape | Pass |
| A save that fails at COMMIT leaves no execution, outbox row or changed record | Pass |
| With 1 of 10 handlers already claimed for the same record and origin, 9 executions and 9 outbox rows are added, one statement each and fallback (a) (D17) | Pass |
| As `nava_app`, another tenant's handlers never match, even when they name this tenant's own ticket type | Pass |

The tests can fail. Broken on purpose, they gave:

| Break | Failure |
|---|---|
| `when` ignored | `10 executions, 10 outbox rows, 0 match rows; want none` |
| One outbox row dropped | `10 executions, 9 outbox rows, 0 match rows; want 10, 10, 0` |
| Tenant predicate and row-level security both removed | `40 rows booked, want none` |
| The outbox row written although the handler was already claimed, in each shape | `added 9 executions, 10 outbox rows, 0 match rows; want 9, 9, 0` |
| A pair that never switches | `blocks ABBAABBA, 0 failed saves, 50 executions; want ABBAABBA, 0, 105` |
| The same order in every round | `today follows "1 outbox row (b)" in two counted rounds` |

The rollback check wasn't broken on purpose. It has a control instead: the same save without the forced failure does write its rows.

The tests also ran with the Linux binary in a container with 4 CPUs and 8 GB, unpacked from `run.sh pack`. `TestSP1Resume` cuts a table at every unit and checks that only the missing ones run.

### Cost of one create on a `gaps` type

Large tenant, 20 tenants, 20,000 executions, 16 saves per state, 1 client. All 35 states: [`harness-check/costs.jsonl`](harness-check/costs.jsonl).

| State | Round trips | Statements | Buffers |
|---|---|---|---|
| Today | 4 | 19 | 127 |
| 0 handlers, no row | 4 | 20 | 132 |
| 0 handlers, 10 whose `when` is false | 4 | 20 | 135 |
| 1 handler, a statement each | 7 | 22 | 157 |
| 10 handlers, a statement each | **25** | 40 | 375 |
| 1 handler, one statement (a) | 4 | 21 | 166 |
| 10 handlers, one statement (a) | **4** | 21 | 382 |
| One outbox row, worker matches (b) | 4 | 21 | 152 |

- (a) does the same page work as "each", without the extra round trips. Whether that is enough is what the slot measures.
- An update takes 20 round trips today, 22 with 1 handler and 40 with 10 in state "each". With (a) or (b) it stays at 20.

### Plans

As `nava_app` with forced row-level security.

| `app_trigger` | How the handler lookup reads it | Buffers, 10 handlers / none |
|---|---|---|
| One pod, 20 tenants, 145 rows on 5 pages ([`plans.txt`](harness-check/plans.txt)) | The whole table, because it is that small | 10 / 7 |
| 1,000 tenants, 5,045 rows ([`plans-1000-tenants.txt`](harness-check/plans-1000-tenants.txt)) | The primary key | 8 / 4 |

So the slot measures the whole-table read, as one pod would do it. The index takes over when the table grows.

### Relay

20 waiting rows of one tenant all started in Temporal ([`harness-check/relay-20-rows.jsonl`](harness-check/relay-20-rows.jsonl)). That proves the wiring; 20 rows are too few for a rate.

### The whole run, on small data

`run.sh trial` runs everything the slot runs: 6 pairs with 8 blocks of 0.2 s and 2 clients, one round of 0.2 s in each of the 19 states, the cost pass and 20 relay rows ([`trial-report.md`](harness-check/trial-report.md)). **None of its times is a result:** today differed from itself by 24 ms.

- **On a small Linux machine:** built from the packed code, without git, in a container with 4 CPUs and 8 GB.
- **Cut on purpose:** the run was killed in the first table, with its database still up. The next start ran only the missing files and left the finished ones as they were. A second start beside a running one was refused.
- **A miss at 10 handlers,** faked in the raw output, made the table of 3 and 5 handlers run.
- **Switching:** a test runs a pair whose second handler books one execution per save. The executions equal the saves of that handler's blocks, and the blocks ran in the order A B B A A B B A.
- **Order:** in the counted rounds, today follows a different state each time.
- **Verdicts:** on made-up numbers with drift, 0 ms added reads "pass", 3 ms "miss" and 1 ms "not resolved".

## What differs from RFC-052

- **`app_trigger` has one more column, `app_id`.** `app_execution.app_id` must be filled by the save. Without the column, the lookup must also join `app_installation`.
- `app_installation` is a stub with the columns this bench needs, because ADR-025's table doesn't exist yet.

## Fallback (b) on the worker's side, not measured

**(b) departs from D6.** D6 says that the record's own transaction checks for a match. In (b) that transaction only asks whether the type has any handler for the event, and writes one outbox row with the record's id and version. The match on `when` and `fields` moves to the worker, which then inserts the executions and their outbox rows.

- **The worker must compare two versions.** The record may have changed again before the worker runs. So it needs the values at the version in `target_seq` and those of the version before it, not the current ones. The outbox row names the record and the version, which is enough to find both.
- **It sees the handlers of a later moment.** An app installed or removed between the save and the match changes what runs.
- **Every save of a type with any handler starts one more piece of work,** even if no `when` is true. Each execution starts one relay pass later.
