# Promoted filter slots on `records` (TICK-1216, S21d T1)

ADR-006-A3 A3-1, as restated by ADR-006-E4 E4-1 (a) and (b) (E3-4 adopted
P-1 and P-2). This page covers the schema T1 ships: the columns, the ten
partial indexes, the column grants and the `derived` audit class. The trigger
that fills the slots is T3 (TICK-1219), the registry's slot column is T2a
(TICK-1217), and the read path is T5 (TICK-1221).

## Evidence first

The DDL is the DDL SP-4 measured (TICK-1213, PR #999 at `07423414`,
`docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/`). Setup: PostgreSQL 16.10,
`shared_buffers` 2 GB, `work_mem` 4 MB, `jit` off; 16-CPU WSL2 Docker VM; an
800k-record seed plus a 400k-record type, later copied up to 2.78M.

| What | Measured | Source |
|---|---|---|
| `ALTER TABLE records ADD COLUMN` ×6, one statement | 7 ms, `AccessExclusiveLock`, no rewrite | `sp4-raw.md` (a) |
| `CREATE INDEX CONCURRENTLY`, one slot index, all rows NULL | 530–647 ms each, `ShareUpdateExclusiveLock` only | `sp4-raw.md` (a) |
| Index size once the 400k type is promoted into all five slots | group 51–95 MB, plain 43–78 MB per slot | `sp4-results.md` |
| Equality page on a promoted field (12 cells) | 51 rows per slot scan, 72.6–129.1 ms | E3-4 (c) |
| No-ACL broad page, plain index | 51 rows, 72.6 ms at 400k, 116.1 ms at 2.78M | E3-4 (c) |
| Line 1a, insert with 1 promoted field, ops/s vs D7 | 0.954 (group), 0.936 (group + plain) | E3-3 |
| Line 2a, promoted update, p95 vs D7 | 1.076 / 1.207 in SP-4; 1.019 / 0.978 in the 5-rep rerun | E3-4 (d) |
| Line 3, delete, p95 vs D7 | 1.441 / 1.475, accepted as residual R-g | E3-1, E3-2 |

On ship, nothing writes a slot until T3, so all ten indexes are empty. A
partial index on an all-NULL column holds no entries. The build scans the
heap twice per index (CONCURRENTLY) and blocks no writer. Write
amplification starts only for types that promote a field: one extra entry
per index of that field's slot on each insert or on each update that changes
the slot value or `updated_at` (`px_list_at`). Lines 1a and 2a above give the
cost.

## Schema

```mermaid
erDiagram
    entity_definitions ||--o{ records : "types"
    groups ||--o{ records : "assignment_group_id"
    records {
        uuid tenant_id PK "FORCE RLS"
        uuid id PK
        uuid entity_definition_id FK
        uuid assignment_group_id FK
        timestamptz updated_at
        jsonb data "source of every slot"
        float8 px_num_1 "slot 1, derived"
        float8 px_num_2 "slot 2, derived"
        text px_text_1 "slot 3, COLLATE C, derived"
        text px_text_2 "slot 4, COLLATE C, derived"
        timestamptz px_ts_1 "slot 5, derived"
        timestamptz px_list_at "updated_at when any slot is set, else NULL"
    }
```

All six columns are nullable and have no default. Slot numbers 1–5 map to
`px_num_1`, `px_num_2`, `px_text_1`, `px_text_2`, `px_ts_1` in that order.
T2a's registry CHECK relies on that order.

## Indexes (exactly E4-1 (b))

For each slot `<s>`, both partial `WHERE <s> IS NOT NULL` and built
`CONCURRENTLY`. Each slot has its own `NO TRANSACTION` file,
`20261130120100` to `20261130120500`:

| Name | Key | Serves |
|---|---|---|
| `records_<s>_grp` | `(tenant_id, entity_definition_id, <s>, assignment_group_id, px_list_at DESC, id DESC)` | a page under a row ACL with a group branch |
| `records_<s>_plain` | `(tenant_id, entity_definition_id, <s>, px_list_at DESC, id DESC)` | a page with no ACL, or with no group branch |

Every index starts with `tenant_id`, so a tenant's predicate always uses the
index. T5's predicate on a slot (`<s> = $v`, `<s> < $v` and so on) is strict,
so it implies `<s> IS NOT NULL`. `nava_app` runs with
`plan_cache_mode = force_custom_plan`, so the planner can match the partial
index against the literal value (E4-2).

## Grants (CI-A3-4)

| Role | `SELECT (px_*)` | `UPDATE (px_*)` |
|---|---|---|
| `nava_app` | yes (table-level SELECT) | no |
| `nava_worker` | yes (table-level SELECT) | yes: the promote and demote sweeps (A3-5) |
| any other role | no | no |

`nava_app`'s writes change the slots only through T3's BEFORE trigger.
Column privileges are checked against the statement's target list, not
against values a trigger assigns. `TestTICK1216PxGrants` checks every
non-superuser role in the cluster through `has_column_privilege`, then runs
the real `UPDATE` as `nava_app` (refused, 42501) and as `nava_worker`
(allowed).

Both writer roles keep table-level `INSERT` on `records`. A value supplied
for `px_*` on insert is overwritten by T3's BEFORE trigger. Until T3 ships,
nothing reads a slot.

## Audit: the `derived` class

`db/audited-tables.yaml` gains a `derived:` section. `records.px_*` is listed
there as "derived from `records.data` (and `updated_at`), rebuildable".

- CI-A3 accepts a derived column as updatable even though `audited_columns`
  does not list it, so the commit check's `UPDATE OF` list does not change. A
  sweep that only rewrites slots needs no audit entry: the value is already
  audited in `data`.
- Manifest validation rejects a derived column that is in `audited_columns`
  (the audit diff) or in `metadata.PayloadColumns()` (the record payload,
  and so every entry's content and diff).
  `TestPayloadExprReadsOnlyPayloadColumns` pins the payload expression to
  that list.

## Migration and rollback

- `20261130120000_records_px_slots.sql` (transactional,
  `lock_timeout = 5s`): expand step, catalogue-only `ADD COLUMN`.
- Five `NO TRANSACTION` index files. A failed build leaves an `INVALID`
  index, and the re-run drops it before building again.
- Down drops the indexes `CONCURRENTLY`, then the columns. Their column
  grants go with them. `TestTICK1216MigrationDownUp` covers the round trip.
- No per-field or per-tenant DDL (I8): a promotion changes a registry row and
  runs a sweep, never DDL.

## Registry: `storage` and `slot` (TICK-1217, S21d T2a)

ADR-006-A3 A3-2 and A3-5. Migration `20261130130000_field_index_slots.sql`.
`record_index_fields` records where a field's filter reads and which slot
the field holds.

```mermaid
erDiagram
    entity_definitions ||--o{ record_index_fields : "flags"
    record_index_fields ||..o| records : "slot n names px_<n>"
    record_index_fields {
        uuid tenant_id PK "FORCE RLS"
        uuid id PK
        uuid entity_definition_id FK
        text field_key
        text value_type "text, num, ts, bool"
        text state "backfilling, ready, removing, promoting, demoting"
        text storage "side (default) or slot; routes reads"
        smallint slot "NULL or 1-5; unique per tenant and type"
    }
```

| Rule | Where | SQLSTATE |
|---|---|---|
| `storage IN ('side','slot')`, `NOT NULL DEFAULT 'side'` | `record_index_fields_storage_check` | 23514 / 23502 |
| `slot BETWEEN 1 AND 5` | `record_index_fields_slot_range_check` | 23514 |
| slot matches type: num 1–2, text 3–4, ts 5, bool none | `record_index_fields_slot_type_check` | 23514 |
| `storage = 'slot'` needs a slot | `record_index_fields_storage_slot_check` | 23514 |
| one field per slot per (tenant, type) | unique `record_index_fields_slot_key (tenant_id, entity_definition_id, slot) WHERE slot IS NOT NULL` | 23505 |
| only scalar fields are promoted | **not in the database**: the registry has no `ord`; the T2b endpoint (TICK-1218) refuses an array field | — |

`storage = 'side'` with a slot set is legal: the slot stays held from
`promoting` until the demote sweep has cleared `px_<n>` (A3-5 demote step 6).
`fieldindex.SlotColumn`, `ValueType.Slots`, `Storages` and the two new
states mirror the CHECKs; `TestTICK1217SlotChecksMatchFieldindex` pins them
against the catalogue.

**Grants.** `nava_app`: `UPDATE (slot)` added, for the T2b promotion path
(it already updates `state`); never `storage`. Its INSERT is narrowed from
table-level to the eight columns publish writes (`tenant_id, id,
entity_definition_id, field_key, value_type, state, progress,
requested_version`), so an insert cannot name `storage` or `slot` (42501) and
a new row always starts `side`/`NULL`. `nava_worker`:
`UPDATE (storage, slot)` added, for the transitions' storage flips and the
final slot clear. Audit stays `exempt` with the reason extended: the operator
promotion is audited in its own transaction, the transitions' writes are
workflow bookkeeping.

**Cost.** The registry holds one row per flagged field, bounded by the
`tenant_limits` quotas. The unique index is partial on `slot IS NOT NULL`, so
it holds at most five entries per entity type and is empty on ship. A write
to an unslotted row adds no entry. The CHECKs are evaluated per row write
and read only that row. Not built `CONCURRENTLY`: on a table this size the
build is a few milliseconds under `lock_timeout = 5s`, and keeping it in the
column migration's transaction keeps down/up atomic.

**Existing rows** read `storage = 'side'`, `slot = NULL` (constant default,
no rewrite). Existing readers treat `promoting` and `demoting` like `ready`,
and nothing writes either state until T2b. Down refuses (23514) while a row
is in a transition state, and raises (55000) while a row has
`storage = 'slot'`, since its side rows were purged. `TestTICK1217MigrationOnExistingRows` and
`TestTICK1217MigrationDownUp` cover both directions.

## Operator promotion and the slot guard (TICK-1218, S21d T2b)

`POST /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/promote`
and `.../demote` (`promoteField`, `demoteField`) run on the `nava-onboard`
process, on its `nava_app` pool, in one `InTenantTx` for the path's tenant
(`internal/fieldindex/promote`). One transaction:

1. claims the `Idempotency-Key` in `idempotency_keys` under
   `promote.OperatorPrincipal(operator)` (UUIDv5); a completed key with the
   same request hash replays the stored 202, another hash is 409
   `idempotency_key_reuse`;
2. takes the tenant's `field_index.promote` advisory lock, so the slot pick
   and both quota counts see every earlier commit;
3. locks the registry row (`FOR UPDATE`) and checks the current definition:
   unknown type or field 404, not flagged 400 `field_not_filterable`, bool or
   array 422 `field_not_promotable`;
4. promote: `ready` + `side` + no slot, else 409 `field_index_busy`; at most
   10 slotted rows in the tenant and a free slot of the value type on the
   type, else 422 `index_quota_exceeded`; sets the lowest free slot and
   `promoting`. Demote: `ready` + `slot`, else 409; sets `demoting` and keeps
   the slot;
5. writes the `field_index.promote` / `field_index.demote` outbox row
   (`{tenant_id, field_id}`, `target_seq` = `requested_version`, dedupe key
   per request) and one config audit entry under `tenant_limits`, actor
   `operator:<subject>`, the registry row before/after and the reason in the
   diff.

A refused request rolls back with its key claim and writes nothing. Until
T4 (TICK-1220) the relay has no workflow for the two kinds.

**Slot guard** (`20261130140000_field_index_slot_guard.sql`):
`record_index_fields_slot_guard`, `BEFORE UPDATE OF slot ... WHEN (OLD.slot
IS DISTINCT FROM NEW.slot)`. For `current_user = 'nava_app'` the only slot
change allowed is `ready`/`side`/`NULL` to a slot with `state = 'promoting'`
in the same statement; anything else is 42501. `nava_worker` (the
transitions, including the demote's final clear) and the owner are not
checked. Unflagging a field that is `promoting` or `demoting` is 409
`field_index_busy` in publish (`entitytypes.refuseTransitioning`).

## Write path (TICK-1219, S21d T3)

ADR-006-A3 A3-4, with E3-4 (a) (P-1 adopted: the trigger also fires on
`updated_at`). Migration `20261201120000_records_px_slots_trigger.sql`.

**Evidence.** SP-4 measured this trigger shape (`sp4_slot_sync`, `BEFORE
INSERT OR UPDATE OF data, updated_at`; `sp4-raw.md` (a)): `CREATE TRIGGER`
took 6 ms under `ShareRowExclusiveLock`, and lines 1a (insert, 0.936–0.954 of
D7) and 2a (promoted update, 0.978–1.019 of D7 in the 5-rep rerun) in the
table above were run with it in place. The shipped trigger adds one indexed
registry read per fired row (`record_index_fields_key`, the same read D4's
AFTER trigger already does) and assigns six columns. No new benchmark was
run for this task; a re-measure of write latency needs a CPU slot.

```mermaid
erDiagram
    record_index_fields ||..o{ records : "BEFORE: px_slot from data (slot, or promoting/demoting)"
    record_index_fields ||..o{ rfv_side_tables : "AFTER: side rows (side and backfilling/ready, or promoting/demoting)"
    records ||--o{ rfv_side_tables : "record_id"
    records {
        jsonb data
        timestamptz updated_at
        float8 px_num_1
        float8 px_num_2
        text px_text_1
        text px_text_2
        timestamptz px_ts_1
        timestamptz px_list_at "updated_at when any px_* is set"
    }
```

| Registry `storage` / `state` | `px_<slot>` (BEFORE) | side rows (AFTER) |
|---|---|---|
| `side` / `backfilling`, `ready` | NULL | yes |
| `side` / `promoting`, `demoting` | yes | yes |
| `slot` / `promoting`, `demoting` | yes | yes |
| `slot` / `ready` | yes | no |
| `side` / `removing` | NULL | no |
| `slot` / `removing` | yes | no |

- **Never keeps an incoming value.** The BEFORE trigger sets all six columns
  on every row it fires for: the derived value, or NULL. A writer naming
  `px_*` in an `INSERT` (both writer roles keep table-level `INSERT`) or
  `nava_worker` naming it next to `data` in an `UPDATE` stores what `data`
  gives. `TestTICK1219ForgedSlotValuesAreRecomputed`.
- **Scalars only.** An array value (never promoted; T2b refuses one) gives
  NULL in the slot.
- **`px_list_at`** is `updated_at` when any slot is non-NULL, else NULL
  (CI-A3-7), including after an `UPDATE` of `updated_at` alone.
- **D5.** A value that does not coerce stores NULL and is counted once in
  `nava.field_index_uncoerced`: by the AFTER trigger for a field it writes
  side rows for, by the BEFORE trigger only for a `slot` field outside a
  transition, and only on insert or when the value changed.
- **E1-5.** Both triggers raise 25000 unless the transaction is READ
  COMMITTED. An `UPDATE` of `updated_at` alone is now checked too.
  `TestP705cRecordsTriggerCatalog` now allows a second registry reader only
  if it opens with the guard, and requires exactly one BEFORE ROW
  `records_px_slots_sync`.
- **Sweeps.** A column-list `UPDATE` that names neither `data` nor
  `updated_at` fires neither trigger, so the A3-5 sweeps (T4) set `px_<s>`
  and `px_list_at` themselves.
- **Migrator writes.** `nava_migrator` sees no registry row under FORCE RLS,
  so a data migration that writes records as the owner stores NULL in every
  slot (as it writes no side row). Run the promote sweep afterwards.
- **Rollback.** Down drops the BEFORE trigger and restores
  `20261127110200`'s AFTER body. `TestTICK1219MigrationDownUp`.

## Transitions: FieldIndexPromote and FieldIndexDemote (TICK-1220, S21d T4)

ADR-006-A3 A3-5, I4, I6, I7. Code: `internal/fieldindex/backfill/slot.go`
(workflows) and `slot_batch.go` (steps). The operator route (T2b) does step 1
and writes a `field_index.promote` or `field_index.demote` outbox row. The
relay signal-with-starts the tenant's `field_index.coordinator` with an
`OpPromote` or `OpDemote` item. `Classify` reads the registry row and starts
`field_index.promote.run` for `promoting`, or `field_index.demote.run` for
`demoting`, as a child under `t:<tenant>:<type>:<field>:<requested_version>`.
The child runs one at a time per tenant, beside no backfill or removal.
Both types are child-only in `temporal-server/authz`.

```mermaid
stateDiagram-v2
    direction LR
    state "ready / side, no slot" as RS
    state "promoting / side, slot" as PS
    state "promoting / slot" as PP
    state "ready / slot" as RP
    state "demoting / slot" as DS
    state "demoting / side" as DD
    state "ready / side, slot" as RD
    RS --> PS: T2b promote (1)
    PS --> PP: barrier, sweep px (2-3), flip storage (4)
    PP --> RP: barrier, flip ready (5), barrier
    RP --> RP: purge side rows (6)
    RP --> DS: T2b demote (1)
    DS --> DD: barrier, rebuild side rows (2), flip storage (3)
    DD --> RD: barrier, flip ready (4), barrier
    RD --> RS: px NULL sweep (5), free slot (6)
```

| Step | SQL (one `InTenantTx` as `nava_worker`, READ COMMITTED) | Acts only while |
|---|---|---|
| Promote sweep | keyset of 1,000 record ids, then `UPDATE records SET px_<s> = <trigger's value>, px_list_at = …` | `promoting` |
| Promote flips | `storage = 'slot'`; then `state = 'ready'` | `promoting` / `side`; `promoting` / `slot` |
| Purge | `DELETE` up to 1,000 of the field's side rows (D11 step 3) | `ready` / `slot` |
| Demote rebuild | keyset `FOR SHARE`, delete and insert the batch's side rows (D10) | `demoting` |
| Demote flips | `storage = 'side'`; then `state = 'ready'` | `demoting` / `slot`; `demoting` / `side` |
| NULL sweep | `UPDATE … SET px_<s> = NULL` on up to 1,000 rows `WHERE px_<s> IS NOT NULL` (the slot's partial index) | `ready` / `side` with a slot |
| Free slot | `slot = NULL` only `WHERE NOT EXISTS` a record of the type with `px_<s>` set | `ready` / `side` with a slot |

- **I4.** The sweeps are column-list `UPDATE`s that name `px_<s>` and
  `px_list_at` only. Neither records trigger fires, and `data`, `version`,
  `updated_at` and the audit log are unchanged (CI-A3-3,
  `TestPromoteThenDemote`). Under READ COMMITTED an `UPDATE` that meets a row
  a writer changed waits for it, then computes its `SET` from the newer row.
  Only `nava_worker` can run them: as `nava_app` the sweep, the storage flip
  and the slot release fail (`TestOnlyTheWorkerRoleRunsTheTransitions`).
  The two static guards name the exception narrowly. The D-3-6 gate
  (`internal/records/arch_test.go`, `slotSweeper`) allows `slot_batch.go`
  one verb on one table: an `UPDATE records` whose `SET` list names only
  `px_*` and `px_list_at`. That is why the sweeps name all five slot columns
  and take the slot as a parameter, never splicing a column into `SET`. The
  S22 JSONB guard (`s22JSONBAllowed`) lists `slot_batch.go` beside
  `batch.go`, because both read `data` to derive a value.
- **Races (CI-A3-5).** Writes between a sweep or rebuild batch and the
  storage flip, and between that flip and `ready`, leave no missing and no
  stale value (`TestPromoteRaceAcrossBothFlips`,
  `TestDemoteRaceAcrossBothFlips`, and the load tests
  `TestWritersAcrossPromote`, `TestWritersAcrossPromoteAndDemote`). A writer
  open across step 1 is waited for by the first barrier. With the barrier
  stubbed out, its record is missing, so the test catches a regression
  (`TestWriterOpenAcrossTheStartFlip`).
- **I6, I7.** A replayed outbox row is deduplicated by the coordinator. A
  later row for a finished transition classifies as nothing, and the child
  run directly changes nothing (`TestTransitionReplayIsANoOp`). The
  coordinator's dedupe key now includes the op, so a promote and the demote
  that follows it at one `requested_version` both run.
- **Resume.** A run continues as new every 1,000 batches. During the sweep
  or rebuild it carries `SlotInput.Cursor` and skips the first barrier. In
  the last step it carries `Tail`. A batch whose worker was lost after commit
  is retried and converges (`TestTransitionBatchRetriedAfterCommit`).
- **Stops.** Every step re-reads the row `FOR SHARE` and does nothing outside
  its state. An unflag mid-promotion (`removing`) stops the sweep and leaves
  the row to FieldIndexRemove (`TestPromoteStopsWhenTheFieldIsRemoved`).
  The removal then frees the slot as below (`TestUnflagMidPromotionClearsThePartialSweep`).
- **Cross-tenant.** A promotion and a demotion in tenant A leave tenant B's
  slot values, side rows, registry and record bytes on the same slot, type
  key and field key unchanged. A child of A that names B's field finds no row
  (`TestTransitionsLeaveOtherTenantsSlot`).
- **Not measured here.** The sweep's live-write cost (R-c, D10's +25%) was
  measured by TICK-1205 for promote. Demote and WAL volume are not measured;
  a measurement run needs a CPU slot.

## Unflag of a promoted field (TICK-1222, S21d T6)

ADR-006-A3 A3-5 (unflag) and PLAN-007-A3 D-7A3-5: `storage = side` plus the
barrier, then a direct NULL sweep, inside FieldIndexRemove
(`internal/fieldindex/backfill/remove.go`). Demote-then-remove would rebuild
every side row of the type and then purge them all.

```mermaid
flowchart LR
    A["publish: state = removing"] --> B["RemoveStorage: storage = side"]
    B --> C["Barrier (D9)"]
    C --> D{"slot held?"}
    D -- yes --> E["ClearSlot (T4): px_s = NULL, batches of 1,000, D10 pause"]
    E --> F{"FreeSlot: NOT EXISTS px_s of the type?"}
    F -- no --> E
    F -- "yes: slot = NULL" --> G["RemoveBatch, Retire (D11)"]
    D -- no --> G
```

- After the barrier the BEFORE trigger writes no `px_<s>` for the field: its
  predicate (`storage = 'slot' OR state IN ('promoting', 'demoting')`) is
  false, and the AFTER trigger writes no side row in `removing`.
- `ClearSlot` and `FreeSlot` are T4's activities. They run in a demotion
  child with the row `ready`, and in a removal child with the row
  `removing`. `freeSlotSQL` takes the state as a parameter.
- `Retire` deletes the registry row only `WHERE slot IS NULL`. A row that
  still holds a slot is not deleted, so its slot is never freed with values
  in it.
- Re-flagging while the removal runs answers 409 `field_index_busy`, as in
  S22. A promoted field still counts against the D12 flag quota (A3-3,
  `TestPublishSixthFlagCountsPromotedFields`).
- Tests (`unflag_promoted_integration_test.go`): every `px_<s>` is NULL in
  the transaction that frees the slot, under concurrent writes and across
  continue-as-new. A write during the sweep does not refill `px_<s>`. A
  different field promoted into the freed slot never matches the old values.
  Unflag mid-promotion is covered, and a replay of the remove outbox row is a
  no-op.
