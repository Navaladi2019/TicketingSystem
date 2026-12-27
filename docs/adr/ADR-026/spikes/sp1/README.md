# SP-1: what apps add to saving a ticket

**Status: harness ready, not measured.** There is no latency number and no recommendation yet. Both need a CPU slot (TICK-1748). The method, the commands and the pass lines are in [`bench/adr026-sp1/README.md`](../../../../../bench/adr026-sp1/README.md).

**Question:** does a ticket create on a `gaps` type, with 8 clients, stay at or under 50 ms p95 when one app handler matches, and within 1 ms of today when none does?

## What the small-data check shows

27 December 2026, PostgreSQL 16.10 in Docker, limited to 3 CPUs, `fsync` off, a 16-CPU Windows host shared with other work. **These are counts and plans, not speeds.**

### The three correctness checks pass

Raw output: [`harness-check/tests.txt`](harness-check/tests.txt).

| Check | Result |
|---|---|
| 1, 3 and 10 matching handlers give exactly that many executions and outbox rows, for create and update, `gaps` and `gapless`, each shape | Pass |
| A save that fails at COMMIT leaves no execution, outbox row or changed record | Pass |
| As `nava_app`, another tenant's handlers never match, even when they name this tenant's own ticket type | Pass |

The tests can fail. Broken on purpose, they gave:

| Break | Failure |
|---|---|
| `when` ignored | `10 executions, 10 outbox rows, 0 match rows; want none` |
| One outbox row dropped | `10 executions, 9 outbox rows, 0 match rows; want 10, 10, 0` |
| Tenant predicate and row-level security both removed | `40 rows booked, want none` |

The rollback check wasn't broken on purpose. It has a control instead: the same save without the forced failure does write its rows.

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

[`harness-check/plans.txt`](harness-check/plans.txt), as `nava_app` with forced row-level security, 1,000 tenants and 5,045 `app_trigger` rows. The handler lookup uses the primary keys of `app_trigger` and the key index of `entity_definitions`: 8 buffers for 10 handlers, 4 when there is none. With 20 tenants (145 rows) the planner read the whole table instead, which is normal at that size.

### Relay

20 waiting rows of one tenant all started in Temporal ([`harness-check/relay-20-rows.jsonl`](harness-check/relay-20-rows.jsonl)). That proves the wiring; 20 rows are too few for a rate.

## What differs from RFC-052

- **`app_trigger` has one more column, `app_id`.** `app_execution.app_id` must be filled by the save. Without the column, the lookup must also join `app_installation`.
- `app_installation` is a stub with the columns this bench needs, because ADR-025's table doesn't exist yet.

## Fallback (b) on the worker's side, not measured

The save writes one outbox row with the record's id and version. The worker then reads the handlers, evaluates `when`, and inserts the executions and their outbox rows. That has three costs:

- **It needs the values as of that save.** The record may have changed since. The worker would have to rebuild that version and its changed fields from the audit log, using the version in `target_seq`.
- **It sees the handlers of a later moment.** An app installed or removed between the save and the match changes what runs.
- **Every save of a type with any handler starts one more piece of work**, even if no `when` is true, and each execution starts one relay pass later.

## Still to come from the slot

p50, p95 and p99 per state, the relay's rows a second for one tenant, the highest number of handlers that passes, one recommendation, and the SP-1 rows in [`docs/budgets.md`](../../../../budgets.md).
