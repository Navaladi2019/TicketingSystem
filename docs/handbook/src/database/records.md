---
title: "Records"
section: database
status: delivered
tables: [records, record_write_keys]
adrs: [ADR-001, ADR-004, ADR-010]
stories: [S31, S21, S29]
tests: [TestListFilterOnADefaultFindsUnrewrittenRecordsWhilePending, TestListFilterOnADefaultIsTheSameInTheORShapeAndTheUnionShape, TestListFilterOnADefaultAfterDoneAndWithFailedRecords, TestListFilterWindowIsPerTenantAndRefusesABadValue, TestListFilterUnionShapePlanReadsTheQueueAndNoSeqScanOnRecords, TestListFilterWindowDoesNotReturnAStoredNullOrANonCoercibleValue]
sources: [internal/server/records_list_backfill.go, docs/data/org-units.md, docs/data/org-unit-closure.md, docs/data/records-list-indexes.md, docs/data/records-list-bench.md, docs/data/record-write-keys-per-principal.md]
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
  are no expression indexes (PLAN-003 D25). Filterable fields ([ADR-006](../adr/adr-006.md)) are built on the S21 story branch, not yet on `main`: a flagged field's values are copied into typed side tables, described in [Field index](field-index.md) and [below](#filters-on-data-fields-s21-story-branch).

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
audited.

## Diagram

<!-- gen:er area=records -->

## Tables

<!-- gen:tables area=records -->

## Filters on data fields (S21, story branch)

On the `TICK-739/filterable-fields` branch (not yet on `main`), a list filter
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
request filters on a side-table field (`resolveWindow`,
`internal/server/records_list_backfill.go`). Proving tests:
`TestListFilterOnADefaultFindsUnrewrittenRecordsWhilePending`,
`TestListFilterOnADefaultIsTheSameInTheORShapeAndTheUnionShape`,
`TestListFilterOnADefaultAfterDoneAndWithFailedRecords`,
`TestListFilterWindowIsPerTenantAndRefusesABadValue`,
`TestListFilterUnionShapePlanReadsTheQueueAndNoSeqScanOnRecords`,
`TestListFilterWindowDoesNotReturnAStoredNullOrANonCoercibleValue`. S29 attack
row 3 checks both shapes across tenants and the ACL in the `UNION ALL` arm.
