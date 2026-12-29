---
title: "Records"
section: database
status: delivered
tables: [records, record_write_keys]
adrs: [ADR-001, ADR-004, ADR-010, ADR-006-A1, ADR-006, ADR-006-A3, ADR-006-E3, ADR-006-E4, ADR-015, ADR-013-A2, ADR-024]
stories: [S31, S21b, S21, S29, S21d, S59, S76, S90]
sources: [docs/data/org-units.md, docs/data/org-unit-closure.md, docs/data/records-list-indexes.md, docs/data/records-list-bench.md, docs/data/record-write-keys-per-principal.md, internal/server/records_list_watch.go, internal/server/records_list_backfill.go, docs/data/promoted-slots.md, internal/server/records_list.go, internal/server/records_list_index.go, docs/data/category-fields.md, db/migrations/20261211070200_records_dormant_data.sql, internal/records/store/store.go, internal/records/store/list.go, internal/records/pipeline/wayout.go, db/migrations/20261229124400_record_write_keys_way_out.sql]
tests: [TestTICK1882WriteKeys, TestStoredRowsOfASavedChangeAndOfNoWrite, TestNoWriteRowsAreTheirTenantsOwn, TestListFilterOnADefaultFindsUnrewrittenRecordsWhilePending, TestListFilterOnADefaultIsTheSameInTheORShapeAndTheUnionShape, TestListFilterOnADefaultAfterDoneAndWithFailedRecords, TestListFilterWindowIsPerTenantAndRefusesABadValue, TestListFilterUnionShapePlanReadsTheQueueAndNoSeqScanOnRecords, TestListFilterWindowDoesNotReturnAStoredNullOrANonCoercibleValue, TestTICK1216PxGrants, TestTICK1216MigrationDownUp, TestTICK1219ForgedSlotValuesAreRecomputed, TestListSlotFilterEqualsSideFilter, TestListSlotFilterPagesOnPxListAtAndID, TestListSlotFilterPlanReadsOnlyThePage, TestListWindowOnAPromotedFieldMatchesTheSlotAndTheAbsentCase, TestListWindowOnAPromotedFieldDoesNotReturnAStoredNullOrANonCoercibleValue, TestListRecordsEmptyFilter, TestListRecordsEmptyFilterPaging, TestListRecordsEmptyGroupPlans]
---

`records` holds every tenant's tickets and other entities in one table.
Attributes are split two ways:

- **Promoted columns** are the attributes every type has and that lists
  filter and sort on: `entity_definition_id`, `number`, `state`,
  `requester_id`, `assignee_id`, `assignment_group_id`, `created_at` and
  `updated_at`, plus `version` for `If-Match`. Each has a type, a foreign key
  where it names another row, and a B-tree index where a list needs one.
- **`data jsonb`** holds the rest: the fields the type's JSON Schema defines.
  The service validates it against the schema version in `schema_version`.
  The diagram shows it as one attribute. Nothing indexes `data`, and there
  are no expression indexes (PLAN-003 D25). Filterable fields ([ADR-006](../adr/adr-006.md), S21): a flagged field's values are copied into typed side tables, described in [Field index](field-index.md) and [below](#filters-on-data-fields).
- **Promoted filter slots** (S21d, on `main` since 2026-12-03): five typed columns that an operator may assign a heavy flagged field to, plus their sort key `px_list_at`. They are derived from `data`, never read into a payload. See [below](#promoted-filter-slots-s21d-story-branch).

**`org_unit_id` (S31, ADR-010 D8).** The org unit a record belongs to, for
the `under` access leaf ("tickets in my region"). The write pipeline sets it
once, on create, from the requester's primary unit, and records it in the
create audit entry. It is never recomputed: moving a person to another unit
leaves their old tickets where they were. NULL means no unit; such a record
is in nobody's region. A request body cannot set it: the schema compiler
refuses a property named `org_unit_id`, and the pipeline refuses a body that
names it with `422 field_not_writable` (`refuseOrgUnit`). It is not in a record's API body
or in its history (TICK-1119).
`nava_app` and `nava_worker` have no `UPDATE` on the column (TICK-1120): an
injection or a code bug in either service cannot move a ticket, not even inside
its own tenant (`TestTICK947RecordOrgUnitIsTenantScoped`).
The foreign key `records_org_unit_fkey` carries `tenant_id`, so a record
cannot name another tenant's unit, and units are tombstoned, never deleted
([Org units](org-units.md)). A write that changes it cannot commit without
the record's audit entry. Its index, `records_org_unit`, is
`(tenant_id, org_unit_id, entity_definition_id) WHERE org_unit_id IS NOT NULL`
(TICK-1032): tenants with no regions add nothing to it.

The list indexes all start with `(tenant_id, entity_definition_id)` and end
with the sort key and `id`, so every allowed sort is an ordered index scan
with no `Sort` node. The evidence is in `docs/data/records-list-indexes.md`,
linked from each index below.

**`records_list_updated` covers `org_unit_id` (ADR-010-A4, TICK-1158).** The
default-sort index is `(tenant_id, entity_definition_id, updated_at DESC, id
DESC) INCLUDE (org_unit_id)`. The key, and so the list sort it serves, is
unchanged. The `INCLUDE` lets the count of a region list in shape R
([Core: record ACL](../system/core-acl.md)) be an Index Only Scan of the
calling tenant's range for the type, instead of a read of the heap or of the
whole table. The page still reads the table. A filter the index does not hold
(`state IN (…)`, a data filter) or a negated R arm plans as before (A4-R2,
A4-R5).

- **Cost (A4-R4).** From about 77.8 to 95.6 bytes a row (+23 %), +2.3 % across
  the `records` indexes, from about 62 to 77 MB at 800,000 rows. WAL +31 bytes per
  update, +1.0 to 1.5 %. HOT updates were already lost to `updated_at`. The
  build took 1.3 s at 800,000 rows; at production size it is not measured.
  **Trigger:** the swap takes over 10 minutes in the stage rehearsal, or the
  `records` write p95 rises by more than 5 %.
- **The swap migration** `20261126120000_records_list_updated_covering.sql` is
  a NO TRANSACTION file: it builds `records_list_updated_v2` CONCURRENTLY,
  drops the old index CONCURRENTLY and renames v2 into its place. A leading
  `DO` block drops an INVALID or wrongly shaped v2, and renames a finished
  covering index to v2 so a re-run builds nothing. A run that stopped after
  the drop finishes with the rename. The Down mirrors it
  (`TestRecordsListUpdatedCoveringRerun`,
  `TestNoTransactionMigrationsAreIdempotent`).
- **It relies on the visibility map.** An Index Only Scan is cheap only while
  most of `records` is all-visible. If autovacuum falls behind (`n_dead_tup`
  above 20 % of `n_live_tup`, or no autovacuum for 24 h) while R lists slow
  down, that is A3-R2's trigger 4.

`record_write_keys` makes a pipeline write idempotent: a retry finds the key
and its audit entry instead of writing twice. `records` is audited.
`record_write_keys` is exempt, because the write it deduplicates is
audited, and a `no_write` row records a step that changed nothing.

## The way out of a workflow step (S90)

[S90](../stories/s90.md) (ADR-024 D14; TICK-1882, TICK-1881). A workflow step
that may [go on after a refused change](../workflows/nava-interpreter.md#a-refused-change-that-goes-on-s90)
stores which way it left, on its row in `record_write_keys`. A repeat of the
step reads the row and leaves the same way.

| `action` | `way_out` | `audit_entry_id` |
|---|---|---|
| `create` | always empty | required |
| `update` | empty, or the way out of the step that saved the change | required |
| `no_write` (new): the step finished and changed nothing | required | may be empty |

- `way_out` is `next`, `on_rejected` or `on_no_match`. Nothing writes
  `on_no_match` yet.
- On a `no_write` row, `version` is the record's version at which the change
  was refused.
- Three CHECKs hold these rules (`TestTICK1882WriteKeys`). A `no_write` row is
  never taken for a saved change (`TestStoredRowsOfASavedChangeAndOfNoWrite`),
  and is its tenant's own (`TestNoWriteRowsAreTheirTenantsOwn`).
- Migration `20261229124400`. Its down refuses while a `no_write` row exists.

## Set-aside values: `dormant_data` (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D5; TICK-1461, TICK-1464). `records.dormant_data jsonb`, nullable, holds the values a ticket **set aside** when it left a category: the category's fields the new one lacks, keyed by the category left.

```json
{"hardware": {"device_model": "X1", "serial_number": "SN-42"}}
```

When the ticket returns to Hardware, the [write pipeline](../system/core-write-pipeline.md#categories-s59) moves the values back into `data` and clears that entry. NULL means nothing is set aside, and is what every record stored before S59 has. The migration (`20261211070200`) rewrote no table.

| Point | How |
|---|---|
| Who writes it | `nava_app` and `nava_worker` (`UPDATE (dormant_data)`), only on a category change |
| Audit | In `records.audited_columns` and the commit check's `UPDATE OF` list: an update of it needs an audit entry in the same transaction. It is **not** a payload column, so it is in no entry's diff or `content_sha256` |
| Who reads it | `store.ReadDormant`, by record id, on a category change only, at the version the write read, without a row lock. Not in `store.Record`, any API body, the list page (its column list names its columns) or the field index |
| Indexes | none |
| Tenant isolation | `records`' forced row-level security covers it (`TestTICK1461DormantData`) |
| Down | Drops the column: every set-aside value is lost for good |

**It is personal data nobody can see.** A set-aside value can be a name, a device serial or anything else a category field holds, and no API returns or deletes it. Erasure of a person's data must clear it, and a person's data export must include it, marked as set aside, when Epic 30 builds them (accepted risk AR-TICK-1457-02; see [Audit export and erasure](../security/08-exports-erasure.md#set-aside-category-values-s59)).

## Diagram

<!-- gen:er area=records -->

## Tables

<!-- gen:tables area=records -->

## The empty filter (S76)

[ADR-013-A2](../adr/adr-013-a2.md) A2-2, built by [S76](../stories/s76.md) (TICK-1531). It serves the workspace's **No group** tab.

- **What it does.** `filter[<property>][empty]=true` on `GET /api/v1/records/{entity}` adds `r.<column> IS NULL`, ANDed with the policy predicate and the other filters. It works only on a property mapped to `assignment_group_id`, `assignee_id` or `requester_id` (`def.FixedColumns()`). With `[eq]` or `[in]` on the same property it matches nothing.
- **Refusals,** all `400` and all before any record is read. Parsing comes first, then the mask check, so a bad value on a masked property is `validation_failed`:

| Case | Code | `errors[0]` |
|---|---|---|
| `state`, a `data` property, or any other property that is not one of the three | `validation_failed` | pointer `/filter/<property>`, rule `operator` |
| Unknown or secret property | `validation_failed` | rule `unknown` |
| Any value but `true` | `validation_failed` | rule `type` |
| Key repeated | `validation_failed` | rule `repeated` |
| Masked property | `masked_field` | the same answer whether or not a record matches, and no total (`s10MaskOracle`) |

- **Sort order.** `IS NULL` does not fix a column for sorting the way `= value` does, so without help PostgreSQL walks `records_list_updated` and discards every row that has a group. When the list has no data-field filter, each walked arm's `ORDER BY` therefore starts with `r.<column>`, in the sort's direction (`DESC NULLS FIRST` / `ASC NULLS LAST`): for a page sorted by `updated_at`, on the first filtered of assignment group, assignee, requester; for a page sorted by `state`, on the assignment group only. The column is `NULL` in every row, so the order, the `sort_key` and the cursor do not change; a cursor from the unfiltered list is `400 invalid_cursor`. The page and the count then use `records_list_group` or `records_list_group_state` with no `Sort` node (`TestListRecordsEmptyGroupPlans`, 20,000 rows, no timing). In the ADR's spike one page read 7 buffers instead of 16,049.
- Any other sort is unchanged.

## Filters on data fields

Since S21 (on `main`), a list filter
on a `data` field is resolved against the [field-index
registry](field-index.md) after the masked-field check: not flagged is `400
field_not_filterable` for every type (the seed fields `incident.priority`,
`request.priority` and `change.risk` are flagged; the JSONB scan is gone),
`backfilling` is `422
field_not_ready` with `index_progress`, and `ready` compiles to one correlated
`EXISTS` per field on the typed side table, inside the list statement that
carries the row ACL (ADR-006 D6, D7; TICK-746, TICK-989). All bounds on one
field share the one `EXISTS`, so on an array field a single element must
satisfy every bound. See the [S21 story page](../stories/s21.md).

## Watching slow filtered lists (S21b, story branch)

On the `TICK-1006/d13-watch` branch (not yet on `main`), every list with at
least one indexed data-field filter is timed from the start of the handler to
the response (ADR-006-A1 A1-4,
`internal/server/records_list_watch.go`, TICK-1007):

- **Histogram** `nava.records.list.data_filter`, in Prometheus
  `nava_records_list_data_filter_seconds`. Two labels. `row_acl` (`true` or
  `false`): `false` when one read policy admits every row for this caller (an
  admin under the seeded ACL, TICK-1231), `true` otherwise. `phase` (S21c,
  ADR-006-A4 A4-5, TICK-1298, TICK-1306, TICK-1099): `request` (the whole
  list; the only phase the alert reads), `page` and `count` (the store's two
  statements), `count_acquire` and `count_serial` (the count leg's wait, and
  a count that ran after the page instead), and the edge phases `serve`,
  `auth`, `write` and `acquire`; see the
  [observability page](../operations/observability.md#field-index-s21-story-branch).
  No tenant, type, field or value label. The buckets are 25, 50, 75, 100,
  125, 150, 175, 200, 250, 350, 500 ms, 1 s and 2 s; 350 ms must stay an
  edge, because the alert reads `le="0.35"`.
- **Which lists are observed.** Only a list whose list query ran. A request
  refused before any SQL (`masked_field`, `field_not_filterable`,
  `field_not_ready`, invalid input) is not observed. A list that fails after
  its query, for the data-filter timeout or for another reason (a store
  error, a cursor that cannot be encoded), is observed. A list with only
  fixed-column filters such as `filter[state]` is not. A list with no filter
  at all is timed into its own histogram,
  `nava_records_list_no_data_filter_seconds`, with the same labels, phases
  and buckets, so the alert never reads it (TICK-1310; the kit's no-filter
  controls).
- **Slow line.** A watched list slower than 350 ms writes one nava-core WARN
  line, `records list slow`, with `tenant_id`, `entity_definition_id`, `op`
  (the operators, sorted and comma-joined: `eq`, `in`, `lt`, `lte`, `gt`,
  `gte`, or `range` for a field with both bounds), `row_acl`, `storage`
  (`side` when every data filter reads a side table, `slot` when every one
  reads a promoted slot, `mixed` otherwise; ADR-006-A3 D-7A3-8, TICK-1226;
  the signal for R-a and R-e), `count` (the
  capped total; absent when the list has none, such as `total_state:
  unknown` or a failed query) and `duration_ms`. **It never carries a filter
  value, a field name or field id, the query string or a record id.** Every
  attribute is built in one function, `slowListAttrs`, so a new one is
  reviewed against this list.
- **What else is on the line.** In production the logger's context handler
  adds the request's `trace_id`, `span_id`, `request_id`, `principal_id`
  and a second `tenant_id` with the same value. None is request content.

**The request path (S21c).** Two changes cut list cost. The compile cache
helps every list; the statistic helps only lists whose row ACL renders a group
clause:

- **The type version is compiled once, not per list** (TICK-1245, PR #1037).
  The list handler used to run `metadata.Compile` on the entity-type version
  for every request; it is now cached. The no-filter control fell to 72.3 /
  76.1 ms (ACL / no ACL), and the 0.25% `in` cell without an ACL went from
  156.9 to 125.4 ms (`docs/reviews/tick-1245-list-request-path.md`).
- **An MCV statistic for the group ACL leaf** (TICK-1292, brought onto the
  S21c branch by TICK-1309, PR #1148). Migration
  `20261206140000_records_acl_group_mcv.sql` adds `CREATE STATISTICS
  records_acl_group_mcv (mcv) ON entity_definition_id, assignment_group_id`.
  Per-column statistics counted the group grant's non-NULL fraction twice
  and estimated Alice's 20,137-row group at 1,000, so her AND-filter page
  walked the whole group first. With the MCV list the estimate is the
  group's true share and the page reads the side rows first. `tenant_id` is
  left out on purpose, so plain tenant-and-type lists keep their plans
  (`docs/data/tick-1292-acl-group-estimate.md`).

The `RecordsDataFilterListSlow` alert reads the histogram; its runbook, from
the alert to the tenant, is on the [observability
page](../operations/observability.md#field-index-s21-story-branch). See the
[S21b story page](../stories/s21b.md).
**On a promoted field (S21d story branch, ADR-006-A3 A3-6, TICK-1221).** When
the registry row is `storage = 'slot'`, the same filter compiles to plain
column predicates on `records` instead of the `EXISTS`: `r.px_<s> = $v`,
`= ANY($v)`, `<`, `<=`, `>`, `>=`, in the same single statement as the row
ACL (`slotTerm`, `internal/server/records_list_index.go`). The column comes
from `fieldindex.SlotColumn`'s fixed set, never from the request; a slot row
with no valid slot renders `false`. A one-value `in` compiles to `=`, because
only an equality walks `(px_<s>, px_list_at, id)` in order. With the default
`updated_at` sort the page orders and pages by `(px_list_at, id)`
(`orderColumn`), so the slot index serves it with no sort node (E3-4 P-1).
There is no per-group `UNION ALL` merge (E3-6, E4-1). Masked fields, `422
field_not_ready` and `400 field_not_filterable` answer as on a side table.
`TestListSlotFilterEqualsSideFilter` shows the slot and side-table results are
equal; `TestListSlotFilterPlanReadsOnlyThePage` (CI-1) asserts at most 102 rows
per slot scan for equality, not an index name (E4-6).

## Promoted filter slots (S21d, story branch)

ADR-006-A3 A3-1, as built by E3-4 and E4-1 (TICK-1216, migrations
`20261202090000` to `20261202090500`). Normative note:
[promoted-slots.md](../../../data/promoted-slots.md).

| Column | Type | Slot |
|---|---|---|
| `px_num_1`, `px_num_2` | `double precision` | 1, 2 |
| `px_text_1`, `px_text_2` | `text COLLATE "C"` | 3, 4 |
| `px_ts_1` | `timestamptz` | 5 |
| `px_list_at` | `timestamptz` | the sort key: `updated_at` when any slot is set, else NULL |

All six are nullable with no default. A slot is local to its entity type:
tenant A's `incident` slot 1 and tenant B's slot 1 hold different fields.
Each slot has two partial indexes, both `WHERE px_<s> IS NOT NULL` and built
`CONCURRENTLY`, one `NO TRANSACTION` file per slot:

| Index | Key | Serves |
|---|---|---|
| `records_px_<s>_grp` | `(tenant_id, entity_definition_id, px_<s>, assignment_group_id, px_list_at DESC, id DESC)` | a page under a row ACL with a group branch |
| `records_px_<s>_plain` | `(tenant_id, entity_definition_id, px_<s>, px_list_at DESC, id DESC)` | a page with no ACL, or none with a group branch |

A type that promotes nothing adds no index entry.

- **Filled by a trigger.** `records_px_slots_sync` (`BEFORE INSERT OR UPDATE
  OF data, updated_at`, TICK-1219) sets all six columns on every row it fires
  for, from `data` through `record_field_coerce`, or NULL. A value a writer
  supplies is overwritten (`TestTICK1219ForgedSlotValuesAreRecomputed`). Which
  fields it fills follows the registry row; see [Field
  index](field-index.md#promoted-slots-s21d-story-branch).
- **Grants.** `nava_app` and `nava_worker` select them (table-level
  `SELECT`). Only `nava_worker` may `UPDATE` them, for the promote and demote
  sweeps. `nava_app` reaches them only through the trigger
  (`TestTICK1216PxGrants`).
- **Audit.** `records.px_*` is the `derived` class of
  `db/audited-tables.yaml`: updatable with no audit entry, refused in
  `audited_columns` and in the record payload. A sweep needs no audit entry,
  since the value is already audited in `data`. See [Roles and
  grants](roles-and-grants.md#audited-and-exempt-tables).
- **Migrator writes.** `nava_migrator` sees no registry row, so a data
  migration that writes `records` stores NULL in every slot. Run the promote
  sweep afterwards.
- **Rollback.** Down drops the indexes, then the columns
  (`TestTICK1216MigrationDownUp`). The registry migration's down refuses while
  a field reads from its slot.

## Filters while a default is being backfilled (S29, story branch)

While a schema backfill is open on a type, a filter on a field that the
newest job defaults also returns the records that still lack the field
(ADR-009 D12, S29, TICK-1192). The window is open from the publish until the
type's newest `schema_backfills` row (highest `target_version`) is `done`, and
it applies only when the filter is true for the default (the test runs inline
in SQL through `record_field_coerce`). "Lacks the field" means the key is
not in the stored JSON (`NOT (r.data ? key)`, the test the queue fill and
`ApplyDefaults` use), so a stored `null` or a value that does not coerce is
not absent: it has the key, the default does not stand in for it, and the list
agrees with GET (TICK-1200).

| Newest job | Shape |
|---|---|
| `pending` or `filling` (the queue cannot be trusted yet) | `(<stored predicate>) OR <field absent>` |
| `running` or `failed_records`, more than 1,000 queued plus failed | the same `OR` shape |
| `running` or `failed_records`, 1,000 or fewer | `(<stored>) UNION ALL (records joined to the queue and the failures, field absent, NOT <stored>)` |
| two or more filtered fields in the window | the `OR` shape for each, ANDed; never a `UNION ALL` |
| `done`, `superseded`, or no job | the filter is unchanged |

The row ACL, the keyset and the `ORDER BY` are in **both** arms of the `UNION
ALL`, and `total` (capped at 1,001) uses the same shape
(`store.ListQuery.UnionWhere`, `UnionCountWhere`). The job is read once per
list request, in the request's transaction as `nava_app`, and only when the
request filters on an indexed field (side table or slot) (`resolveWindow`,
`internal/server/records_list_backfill.go`). Proving tests:
`TestListFilterOnADefaultFindsUnrewrittenRecordsWhilePending`,
`TestListFilterOnADefaultIsTheSameInTheORShapeAndTheUnionShape`,
`TestListFilterOnADefaultAfterDoneAndWithFailedRecords`,
`TestListFilterWindowIsPerTenantAndRefusesABadValue`,
`TestListFilterUnionShapePlanReadsTheQueueAndNoSeqScanOnRecords`,
`TestListFilterWindowDoesNotReturnAStoredNullOrANonCoercibleValue`. S29 attack
row 3 checks both shapes across tenants and the ACL in the `UNION ALL` arm.

**On a promoted field (S21d story branch, TICK-1223).** The window works the
same way: `<stored>` is the slot predicate (`r.px_<s> …`), and the absent case
is still key presence (`NOT (r.data ? key)`). The `UNION ALL` second arm uses
`(<stored>) IS NOT TRUE` (`internal/server/records_list.go:278`), not `NOT
<stored>`: a record without the key has a NULL slot, so `NOT <stored>` was
NULL and dropped exactly the absent rows (a T5 bug, fixed by TICK-1223).
Inside a window the page orders by `updated_at`, which every row has, not by
`px_list_at`, which is NULL for the absent rows; the slot index is not used
meanwhile. `TestListWindowOnAPromotedFieldMatchesTheSlotAndTheAbsentCase`,
`TestListWindowOnAPromotedFieldDoesNotReturnAStoredNullOrANonCoercibleValue`,
`TestListWindowOnASlotNeverCrossesTenants`.
