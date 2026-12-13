---
title: "Field index: registry, side tables and the records trigger"
section: database
status: in-progress
adrs: [ADR-006, ADR-006-E1, ADR-006-A2, ADR-006-E2, ADR-006-A3, ADR-006-E3, ADR-006-E4, ADR-015]
stories: [S21, S22, S29, S21d, S59]
tables: [record_index_fields, rfv_text, rfv_num, rfv_ts, rfv_bool]
invariants: [I1, I3, I8]
packages: [internal/fieldindex, internal/fieldindex/promote, internal/records/pipeline, internal/records/store]
sources:
  - docs/data/field-index.md
  - docs/data/field-index-trigger.md
  - docs/adr/ADR-006-filterable-tenant-fields.md
  - internal/fieldindex/fieldindex.go
  - internal/records/pipeline/fieldindex.go
  - db/grants.yaml
  - db/audited-tables.yaml
  - internal/records/store/list.go
  - docs/adr/ADR-006-A2-count-time-budget.md
  - docs/data/adr-006-a2-gate.md
  - docs/data/promoted-slots.md
tests: [TestTICK1217SlotChecksMatchFieldindex, TestTICK1219ForgedSlotValuesAreRecomputed, TestPublishSixthFlagCountsPromotedFields, TestP701LeakproofCatalog, TestP701Grants, TestP701TenantIsolationAndKeys, TestP701MigrationDownUp, TestP702TriggerMatchesRecompute, TestP702CoerceRulesAcrossSessions, TestP702AuditBytesUnchanged, TestP702UncoercedValuesAreCounted, TestUncoercedValueIsCountedNotRaised, TestP705cRecordsWriteRequiresReadCommitted, TestP705cRecordsTriggerCatalog]
---

Side tables are on `main` (S21, S22, S29). **Promoted slots, the registry's
`storage` and `slot` columns and the `promoting` / `demoting` states are S21d,
on `main` since 2026-12-03**; see
[Promoted slots](#promoted-slots-s21d-story-branch). The normative notes are
[field-index.md](../../../data/field-index.md) (tables, P7-01, TICK-741) and
[field-index-trigger.md](../../../data/field-index-trigger.md) (coercion and
trigger, P7-02, TICK-742, with the E1-5 guard from TICK-979). This page is a
summary.

A tenant field marked `x-nava-filterable` gets its values copied into one of
four typed **side tables**. `records.data` stays the only source of truth
(ADR-006 D1): the side rows are derived from it, in the same transaction, and
can always be rebuilt. No DDL runs per tenant or per field (I8).

## Tables

| Table | One row per | Key | Notes |
|---|---|---|---|
| `record_index_fields` (the registry) | flagged field of a type | `(tenant_id, id)`; unique `(tenant_id, entity_definition_id, field_key)` | `value_type` (`text`, `num`, `ts`, `bool`), `state` (`backfilling`, `ready`, `removing`; S21d adds `promoting`, `demoting`), `progress` 0–100, `requested_version`; S21d adds `storage` (`side` or `slot`) and `slot` (1–5) |
| `rfv_text` | value of a text field | `(tenant_id, record_id, field_id, ord)` | `value text COLLATE "C"`; coercion stores at most 2,000 bytes (no column CHECK) |
| `rfv_num` | value of a number field | same | `value double precision`, never `numeric` (R3) |
| `rfv_ts` | value of a date or date-time field | same | `value timestamptz` |
| `rfv_bool` | value of a boolean field | same | `value boolean` |

`ord` is the position in a top-level array, or 0 for a scalar. Each side table
has exactly two B-trees, both led by `tenant_id`: the primary key (the
trigger's per-record DELETE and the filter's `record_id = r.id` probe) and
`rfv_<t>_value (tenant_id, field_id, value, record_id)` (the filter's index
condition). Extended MCV statistics on `(tenant_id, field_id)`, and on
`(tenant_id, field_id, value)` for `text` and `bool` (target 10,000 for bool,
R12), give the planner per-tenant estimates.

Both foreign keys are `NO ACTION`: a record cannot be deleted while it has side
rows, and a registry row cannot be deleted while side rows remain.

The generated columns, indexes and policies are at the end of this page, from
the [schema snapshot](schema.md).

## Why the value types

Under forced RLS, PostgreSQL pushes a comparison below the tenant policy as an
index condition only when its operator is **leakproof**. The `=`, `<`, `<=`,
`>` and `>=` operators of `text`, `float8`, `timestamptz` and `bool` are
leakproof; `numeric`'s are not. Leakproofness belongs to the operator's
function; the text column uses `COLLATE "C"` so the filter's comparison
matches the value index. That is why `num`
is `double precision`. `TestP701LeakproofCatalog` pins the catalogue and fails
on any `numeric` column here.

## RLS and grants (ADR-006 D14)

All five tables are `ENABLE` and `FORCE` row-level security, with one policy
per command and role, each using exactly the canonical tenant predicate.

| Table | `nava_app` | `nava_worker` |
|---|---|---|
| `rfv_text`, `rfv_num`, `rfv_ts`, `rfv_bool` | SELECT, INSERT, DELETE | SELECT, INSERT, DELETE |
| `record_index_fields` | SELECT, INSERT (the eight publish columns: never `storage` or `slot`), UPDATE (`state`, `progress`, `requested_version`, `updated_at`, `slot`) | SELECT, UPDATE (`state`, `progress`, `updated_at`, `storage`, `slot`), DELETE |

The S21d grants (TICK-1217) are in the second row: `nava_app` sets `slot` for
the operator promotion, and the slot guard below limits how; `nava_worker`
flips `storage` and frees `slot` in the transitions. `nava_app`'s INSERT was
table-level before S21d.

No role may UPDATE a side table: the trigger and the backfill rewrite a value
as DELETE then INSERT. No role may change a registry row's tenant, id, type,
key or value type. `TestP701Grants` pins the exact grant set. The tenant
boundary is proven by `TestP701TenantIsolationAndKeys` and by the S21 attack
rows (see [the S21 story page](../stories/s21.md#attack-paths)).

All five tables are `exempt` in `db/audited-tables.yaml`: the side tables are
derived from audited `records.data` writes, and every registry change a user
makes is the audited entity-type publish in the same transaction. On S21d the
operator promotion that assigns a slot writes its own audit entry; the
transitions' `storage` and `slot` writes are workflow bookkeeping.

## Coercion: `record_field_coerce`

One SQL function, `record_field_coerce(v jsonb, value_type text)`, decides
what is stored. The trigger and the backfill both call it; Go never
re-implements it. It returns one row per value that coerces and **no row** for
anything else, so a bad value never fails a write (ADR-006 D5).

| `value_type` | Coerces | Does not coerce (examples) |
|---|---|---|
| `text` | a JSON string of at most 2,000 bytes | numbers, booleans, objects, longer strings |
| `num` | a JSON number that is a finite `float8` | `1e400`, `"1"`, `"NaN"` |
| `bool` | a JSON boolean | `"true"`, `1` |
| `ts` | RFC 3339 date-time with an explicit offset, or `YYYY-MM-DD` (00:00 UTC) | no offset, `+0100`, `01/02/2026`, `2026-02-30` |

`null`, an absent key, a nested array, an object, and array elements past ord
32,767 give no row for any type. The function pins `search_path`, `TimeZone`
and `DateStyle`, so the result does not depend on the session
(`TestP702CoerceRulesAcrossSessions`, 58 cases in four sessions, both roles).

## The records trigger

```mermaid
sequenceDiagram
    participant W as Writer (nava_app or nava_worker)
    participant R as records
    participant T as record_field_values_sync
    participant F as record_index_fields
    participant V as rfv_type
    W->>R: INSERT, or UPDATE ... SET data
    R->>T: AFTER ROW
    T->>T: refuse unless READ COMMITTED (25000, ADR-006-E1 E1-5)
    T->>F: fields of the type in backfilling or ready (under RLS)
    loop each field whose value changed (every field on INSERT)
        T->>V: DELETE the record's rows for the field (UPDATE only)
        T->>V: INSERT SELECT FROM record_field_coerce(...)
    end
    T-->>W: count values that did not coerce (transaction-local setting)
```

- `records_field_values_sync` is `AFTER INSERT OR UPDATE OF data ... FOR EACH
  ROW`, `SECURITY INVOKER`, so it sees exactly what the writer sees under RLS.
  It reads only the registry, `NEW` and `OLD`; never a side table.
- `records_field_values_purge` (`BEFORE DELETE`) clears all four tables for the
  record, so the `NO ACTION` FKs pass.
- A `removing` field is skipped; its rows belong to the removal workflow
  (S22, `field_index.remove.run`, see [Field-index
  backfill](../workflows/field-index-backfill.md#removal)). Nothing writes a
  new side row for it, so the removal's batched delete always ends.
- **READ COMMITTED only (TICK-979).** The first statement refuses a write at
  any other isolation level with SQLSTATE `25000`, naming [ADR-006-E1](../adr/adr-006-e1.md). The
  backfill's [snapshot barrier](../workflows/field-index-backfill.md) is sound
  only when the trigger's registry read takes a fresh snapshot, so a
  REPEATABLE READ or SERIALIZABLE write is refused instead of slipping past it.
  `TestP705cRecordsWriteRequiresReadCommitted` (26 assertions go red with the
  guard removed) and `TestP705cRecordsTriggerCatalog` (the trigger stays AFTER
  ROW and is the only one reading the registry) prove it.
- `TestP702TriggerMatchesRecompute` runs 400 random operations per writer role
  over two tenants and then requires the side tables to equal a recompute from
  `records.data`, both ways. `TestP702AuditBytesUnchanged` shows the audit rows
  and chain are byte-identical with and without flagged fields.

**`nava_migrator` sees no registry row.** A future data migration that writes
`records` as the migrator indexes nothing and must run the backfill afterwards.

## The uncoerced counter

A value that does not coerce is counted, not raised (ADR-006 R5). The trigger
adds the count to a transaction-local setting, `nava.field_index_uncoerced`,
a JSON object keyed by entity definition id (`{"<id>": n}`);
`tenancy.InTenantTx` reads it in the same batch as `COMMIT`, and only after the
commit succeeds the pipeline adds it to
`nava_field_index_uncoerced_total{entity_definition}`. A rolled-back
transaction counts nothing. Only writes to a type that flags a field register
the read, so other writes keep their statement budget. The backfill counts the
values it skips on the same counter (TICK-974). The label is the type's opaque
id: no tenant, no value. See [traces, logs and
metrics](../operations/observability.md).

## Totals on a filtered list (ADR-006-A2)

A broad filter under a narrowing row ACL can have a fast page and a slow
count: the count's plan follows the side table's visibility map, which a
backfill or bulk edits leave poor (TICK-1022). [ADR-006-A2](../adr/adr-006-a2.md)
caps the cost of the count instead of trying to predict it.
`internal/records/store/list.go` does this:

1. **The page always completes** and is read to the end (A2-3). A list
   transaction runs with `SET LOCAL max_parallel_workers_per_gather = 0`,
   page included (ADR-006-E2 E2-2, extended to the whole list by erratum
   E2-2a), scoped to the transaction only.
2. **First-page shortcut (A2-4).** On a first page (no cursor) with at most
   `limit` rows, the page is the whole result: `total` is its length,
   `total_state` is `exact`, and no count runs.
3. **Otherwise the count runs under a budget, beside the page
   ([ADR-006-A6](../adr/adr-006-a6.md)).** For a list with an indexed data
   filter, the count starts at the same time as the page, as a *leg* in a
   transaction of its own (`tenancy.InTenantTx`, tenant from the resolved
   principal, never from input) on nava-core's **count pool**
   (`NAVA_COUNT_DATABASE_URL`, `countMaxConns` = 8, through PgBouncer's
   `nava_count` entry, see [PgBouncer](../system/pgbouncer.md)). The leg runs
   `BEGIN`, the tenant, `SET LOCAL statement_timeout = '<CountBudget>'` and
   the worker setting, the one capped count statement, then `ROLLBACK`; no
   savepoint. Latency is about `handler + max(page, leg acquire + count)`,
   not the sum.
4. **Serial fallback (A6-3).** If the leg has no connection by the time the
   page has been read, the count runs after the page on the request's own
   transaction, as before A6: `SAVEPOINT list_count; SET LOCAL
   statement_timeout ...`, the count, `ROLLBACK TO SAVEPOINT list_count` on
   both paths. A full count pool costs time, never an error or a deadlock
   (a page connection never waits on a page connection). With
   `NAVA_COUNT_DATABASE_URL` unset every count takes this path.
5. **A short first page stops the leg (A6-5)** with a PostgreSQL
   `CancelRequest`, never by cancelling a context. A leg whose connection
   was sent a cancel is closed, not returned to the pool, so a late cancel
   can't reach the next transaction (S9, review M1). No leg outlives its
   request (A6-6). Lists with no data filter count after the page, without a
   budget.
6. **A 57014 (statement timeout) on the count** answers `200` with the
   complete page, `total: null` and `total_state: unknown`. Any other error,
   or a cancelled request, still fails the list.
7. **Otherwise** `total` is the count capped at 1,000: `exact` at or below,
   `capped` (with the deprecated `total_capped: true`) above.

**The budget that ships: `CountBudget` = 170 ms** (`store.CountBudget`), a
platform constant, not a setting (I8): E2-1's 350 − 94 − 6 − 35 − 40 = 175,
rounded down, with the count run without parallel workers. It replaced S21's
interim 140 ms with the server's parallel settings once the (3a) leak check
and the (3e) ABBA run passed (TICK-1097, TICK-1098; (3e) PASS in window 8,
2026-12-05, 0% `unknown` in both arms). A6-8 keeps 170 ms, and
[ADR-006-E8](../adr/adr-006-e8.md) confirms it: with the count beside the page,
A2-2's formula is 350 − 35 − 70 − 25 (leg acquire) − 9 − 40 = 171 ms, and the
page becomes a condition (p95 ≤ 244 ms; measured 87–107). If serial fallbacks
plus leg acquires over 25 ms pass 1% of budgeted counts (E8-3, read from
`count_serial`, `count_acquire` above `le="0.025"` and
`nava_records_list_count_path_total{path="fallback"}`), the serial formula's
92 ms governs and the decision goes to the CTO. Delivery:
[PLAN-007-A2](../../../delivery/plan-adr-006-a2.md),
[PLAN-007-E2](../../../delivery/plan-adr-006-e2.md). Measurements:
[A2 gate](../../../data/adr-006-a2-gate.md), the
[benchmarks page](../benchmarks/index.md) and the S21c gate on
[S21c](../stories/s21c.md).

### The driven count (ADR-006-A4 and A5)

The count's own SQL depends on who reads. For a caller who reads every row of
the type (`read.AllRows`, for example an admin), a list that filters on
exactly **one side-table field** with nothing beside it (a two-bound range is
still one field; no region shape,
no D12 window, no branches), the budgeted count starts from the value index
`rfv_<t>_value` instead of scanning `records` (A4-1;
`drivenCountStatement`):

```sql
WITH d AS MATERIALIZED (
  SELECT v.record_id FROM rfv_<t> v
  WHERE v.tenant_id = $1 AND v.field_id = <field> AND <cmp on v.value>
    AND NOT EXISTS (SELECT 1 FROM rfv_<t> w
                    WHERE w.tenant_id = v.tenant_id AND w.record_id = v.record_id
                      AND w.field_id = v.field_id AND w.ord < v.ord AND <cmp on w.value>
                    [OFFSET 0])                 -- range and in (A5-1)
  [ORDER BY v.value, v.record_id]               -- range only (A5-1)
  LIMIT 1001)
SELECT (SELECT count(*) FROM d) AS driven, count(*) AS passed
FROM d CROSS JOIN LATERAL (SELECT 1 FROM records r
  WHERE r.tenant_id = $1 AND r.entity_definition_id = $2
    AND r.id = d.record_id AND <full CountWhere>) x
```

- **Three forms (A5-1).** An equality, including a one-value `in`, keeps
  A4-1's text unchanged. An `in` of two or more values adds `OFFSET 0` inside
  the `NOT EXISTS` dedupe sub-select. A range adds `OFFSET 0` and
  `ORDER BY v.value, v.record_id`. `OFFSET 0` stops PostgreSQL 16 pulling the
  dedupe up into an anti-join that reads every match first (E7).
- **Reading the result (A4-2).** `passed = 1001` gives `capped`; `driven <
  1001` gives `exact` with `passed`; otherwise `unknown`.
- **The bound (A5-2).** The 1,001 limit counts **index entries**. For a
  scalar field the driver reads at most 1,001 entries and runs at
  most 1,001 `records_pkey` lookups, whatever the tenant's size. For an
  array field the driver can read up to 1,001 × the most matching elements
  in one record before the dedupe keeps 1,001; the 170 ms `CountBudget` caps
  that case.
- **Who keeps the walk (A4-4, R-A4-2).** A caller whose row ACL narrows the
  list keeps today's count statement; the driven form doubled Alice's count
  in the spike. Both legs bind `tenant_id = $1` and run under RLS, and the
  field id, operators and casts come from D7's compiled plan, never from the
  client (S6 (a)–(d), `TestDrivenCountTenantIsolation`,
  `TestDrivenCountNarrowingCallerKeepsTodaysStatement`).
- **Residuals.** R-A4-3 (a) an `in` matching nearly every row and (c) an
  array field with many matching elements per record may use up the budget
  and show "N+"; `rfv_text` / `rfv_ts` are not plan-checked. R-A5-1: broad
  range and `in` counts read about 3,100 buffers instead of 130–200.
  R-A5-2: retest `ORDER BY` for `in` after a PostgreSQL ≥ 17 upgrade. A
  driven count can also answer `unknown` right after a large backfill, until
  the side tables are analysed. All are cases of `AR-TICK-1022-01`; no new
  row.

Tests: `TestDrivenCountStates`, `TestDrivenCountArrays`,
`TestDrivenCountPlan` (A5-3: 2 `eq`, ranges of 1%, 33% and 100%, 2 `in`, in
three visibility states), `TestDrivenCountSelector`,
`TestSideCountLateCancelStaysWithItsList` (S9, also run through PgBouncer in
CI).

`unknown` is a threshold on the count's duration, which latency already shows,
so it adds no isolation signal (A2-6, `AR-TICK-1022-01`). Indexed lists label
`nava.records.list.indexed.duration` with `total_state`; the
`RecordsListTotalUnknown` alert fires above 5% `unknown` over an hour
([observability](../operations/observability.md#field-index-s21-story-branch)).

## While a default is being backfilled (S29)

A side-table filter on a field that a running schema backfill defaults also
matches the records with no side row for that field, in an `OR` or a `UNION
ALL` shape (ADR-009 D12). The rules are on [Records](records.md#filters-while-a-default-is-being-backfilled-s29-story-branch).
The trigger (D4) is unchanged: it indexes what is stored, and the backfill
stores the default through the normal write path.

## Promoted slots (S21d, story branch)

ADR-006-A3 A3-2 to A3-5 (TICK-1217, TICK-1219, TICK-1222). Normative note:
[promoted-slots.md](../../../data/promoted-slots.md). The slot columns
themselves are on [Records](records.md#promoted-filter-slots-s21d-story-branch).

An operator may move a heavy flagged field from its side table into one of
its type's five slot columns on `records`. `storage` says where filters read;
`state` says where writes go.

| Registry rule | Constraint | SQLSTATE |
|---|---|---|
| `storage IN ('side','slot')`, `NOT NULL DEFAULT 'side'` | `record_index_fields_storage_check` | 23514 / 23502 |
| `slot BETWEEN 1 AND 5` | `record_index_fields_slot_range_check` | 23514 |
| The slot matches the value type: `num` 1–2, `text` 3–4, `ts` 5, `bool` none | `record_index_fields_slot_type_check` | 23514 |
| `storage = 'slot'` needs a slot | `record_index_fields_storage_slot_check` | 23514 |
| One field per slot per (tenant, type) | unique `record_index_fields_slot_key (tenant_id, entity_definition_id, slot) WHERE slot IS NOT NULL` | 23505 |
| `nava_app` may change `slot` only from `ready` / `side` / NULL to a slot with `state = 'promoting'` in the same statement | trigger `record_index_fields_slot_guard` | 42501 |
| Only scalar fields are promoted | not in the database (no `ord` here): the operator route refuses an array | — |

`storage = 'side'` with a slot is legal: the slot stays held until the demote
or unflag sweep has emptied `px_<s>` for the whole type.
`TestTICK1217SlotChecksMatchFieldindex` pins the Go mirror
(`fieldindex.SlotColumn`, `ValueType.Slots`) against the catalogue.

**Which trigger writes what.** A second trigger, `records_px_slots_sync`
(`BEFORE INSERT OR UPDATE OF data, updated_at`), fills the slot of every field
whose row is `storage = 'slot'` or in a transition, and sets `px_list_at`. The
AFTER trigger above keeps writing side rows for `side` fields and for fields
in a transition. Both open with the READ COMMITTED guard (E1-5).

| `storage` / `state` | `px_<slot>` (BEFORE) | side rows (AFTER) |
|---|---|---|
| `side` / `backfilling`, `ready` | NULL | yes |
| `side` or `slot` / `promoting`, `demoting` | yes | yes |
| `slot` / `ready` | yes | no |
| `side` / `removing` | NULL | no |
| `slot` / `removing` | yes, until the removal flips `storage` to `side` | no |

Both triggers coerce through `record_field_coerce`, so a slot holds exactly
what the side table would. An array value gives NULL in the slot. A value that
does not coerce is NULL and is counted once on `nava.field_index_uncoerced`.

**Quotas.** Per type, the slots themselves (2 `num`, 2 `text`, 1 `ts`); per
tenant, at most 10 promoted fields (rows with a slot). A promoted field still
counts against the D12 flag quota of 5 per type and 50 per tenant
(`TestPublishSixthFlagCountsPromotedFields`). The operator route checks the
tenant cap first, then a free slot of the value type, under the tenant's
`field_index.promote` advisory lock.

**Unflag.** Publishing a version without the flag is refused with `409
field_index_busy` while the field is `promoting` or `demoting`
(`entitytypes.refuseTransitioning`). Otherwise it flips to `removing` as in
S22, and the removal empties the slot before freeing it; see [Field-index
workflows: removal](../workflows/field-index-backfill.md#removal).

## Categories and the quota (S59)

On the story branch `TICK-1460/s59-category-fields-api` (ADR-015 D9, amends ADR-006 D12; TICK-1462). A category field may be `x-nava-filterable` like a shared one, and uses the same registry row and side table: two categories that share a field name share its definition, so one name never has two value types.

- **Per type:** the shared flagged fields plus the largest category's, counted in the new version, stay within 5, or the tenant's raised limit up to 10. A ticket has only one category's fields, so the quota counts what one ticket can carry.
- **Registry rows per type:** at most 15, those being removed included, so a type cannot pile up side-table work across categories.
- **Per tenant:** 50, unchanged.
- Over any of them: `422 index_quota_exceeded`, nothing written (`TestCategoriesSearchQuota`). A category field's pointer is `/definition/categories/items/<category>/properties/<field>`.
- **Set-aside values are not indexed.** The trigger copies only `data`, so a filter on a field a ticket has set aside does not find it.
- **Cost:** saves at 15 registry rows are unmeasured (ADR-015 R5); existing runs cover up to 10 rows.

## Generated: diagram and tables

<!-- gen:er area=field-index -->

<!-- gen:tables area=field-index -->

## Related

- [Records](records.md), whose `data` column is the source.
- [Field-index backfill](../workflows/field-index-backfill.md): how a field
  flagged after data exists reaches `ready`.
- [ADR-006](../adr/adr-006.md), [ADR-006-A3](../adr/adr-006-a3.md), the
  [S21 story](../stories/s21.md) and the [S21d story](../stories/s21d.md).
