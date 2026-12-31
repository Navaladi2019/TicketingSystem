# SP-1: what apps add to saving a ticket

**Status: harness ready, not measured.** There is no latency number and no recommendation yet. Both need a CPU slot (TICK-1748). The method, the commands and the pass lines are in [`bench/adr026-sp1/README.md`](../../../../../bench/adr026-sp1/README.md).

**Question:** does a ticket create on a `gaps` type, with 8 clients, stay at or under 50 ms p95 when one app handler matches, and within 1 ms of today when none does?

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

## Still to come from the slot

The p95 difference of 0 handlers with its interval, p50, p95 and p99 per state, the relay's rows a second for one tenant, the highest number of handlers that passes, one recommendation, and the SP-1 rows in [`docs/budgets.md`](../../../../budgets.md).
