# Field index: the coordinator, the barrier and the backfill (P7-05)

TICK-745, S21 (TICK-739). ADR-006 D9, D10, R11; PLAN-007 D-7-12, D-7-15.
Code: `internal/fieldindex/backfill` (workflows and activities; `remove.go`
for the removal, TICK-750),
`internal/fieldindex/coordinator.go` (the names the relay uses),
`internal/relay/dispatch.go` (the `field_index.backfill` dispatch). Builds on
P7-02 (`docs/data/field-index-trigger.md`) and P7-04 (the outbox row).

A field flagged after its type already has records reaches `ready` with
every existing value in its side table. A record written at any moment across
either flip is in the side table afterwards.

## Flow

```mermaid
sequenceDiagram
    participant P as publish (P7-04)
    participant R as nava-relay
    participant C as coordinator<br/>t:<tenant>:field_index.coordinator
    participant B as FieldIndexBackfill<br/>t:<tenant>:field_index.backfill.run:<field>:<version>
    participant DB as PostgreSQL (nava_worker)
    P->>DB: registry row = backfilling + outbox row (one tx)
    R->>C: SignalWithStart field_index.enqueue {op, field_id, requested_version, outbox_id}
    Note over C: dedup on outbox id (Seen) and (field, version)
    C->>DB: Classify: registry state
    C->>B: child, one at a time per tenant
    B->>DB: Barrier: pg_current_snapshot() once, poll pg_xact_status
    loop batches of 1,000, adaptive pause
        B->>DB: InTenantTx: registry FOR SHARE, ids FOR SHARE, DELETE + INSERT coerce, progress
    end
    B->>DB: flip ready, progress 100
    B->>DB: Barrier
```

## The pieces

| Piece | What it does |
|---|---|
| Relay | A `field_index.backfill` row is a `SignalWithStart` of the tenant's coordinator, never a start of the backfill. `field_id` comes from the payload, `requested_version` from `target_seq`, and the outbox id from the row. The tenant is the row's: a payload `tenant_id` that differs fails closed, and the row is marked dead with no Temporal call (TICK-748 condition). The coordinator refuses such a start payload too. Reuse policy `ALLOW_DUPLICATE`: the coordinator completes when idle, and the next row starts it again. |
| Coordinator | One per tenant. Dedups each item on its outbox id (`workerguard.AppliedSignals`, kept across continue-as-new) and on `(field, requested_version)` within a run. One item at a time, in arrival order: `Classify` reads the registry row (`backfilling` → backfill child, `removing` → `FieldIndexRemove` child (below), `ready` or gone → nothing). It continues as new after 100 items with the rest still queued, and completes after 5 minutes idle. A failed child is logged as a `Warn` line with `alert=true` and the field id (TICK-974), and the queue moves on. |
| Child id | `t:<tenant>:field_index.backfill.run:<field>:<version>`. The activities read the field and the pinned version from it, not from an argument. Version 0 means not pinned: an item carried across continue-as-new. |
| Barrier | One snapshot, taken once: `pg_current_snapshot()`'s xip **plus** every xid from its `xmax` up to a fence xid the barrier takes right after it that is still in progress. `pg_snapshot_xip` alone misses a running transaction whose xid is the newest assigned, because `xmax` then equals it (`1869:1869:` with 1869 running; found in TICK-745 testing). The xids are kept in the heartbeat details, and the barrier polls `pg_xact_status` 1 s apart, backing off to 10 s, holding no connection between polls. Heartbeat timeout 30 s: a lost worker's attempt is retried from the same snapshot. A cancel ends the wait at once. For a backfill child, a registry row that is removed, set to `removing` or moved to another version ends the wait at the next poll. `field_index_barrier_slow` (metric, plus a log line with `alert=true`) fires once after 15 minutes, and the barrier keeps waiting. |
| Batch | One `InTenantTx`. (a) The registry row `FOR SHARE`: stop unless it is `backfilling` at the pinned version. (b) The next ids after the cursor, `ORDER BY id LIMIT 1000 FOR SHARE`. (c) DELETE the field's side rows for those ids, then INSERT `record_field_coerce` rows, all in SQL. (d) Progress as a whole percentage, at most 99. The type's records are counted once per child per worker, on the first batch; the worker keeps that total and the done count in memory and each later batch adds its own records to them, so no batch scans the whole type (TICK-991). A miss (another worker, a restart, a retried batch) counts the type once more. The counts never go into the cursor: activity arguments and results are references only (CI-7). The INSERT also returns how many values it skipped because they did not coerce (non-null values minus rows written, as the trigger counts them); once the transaction has committed, the activity adds that count to `nava_field_index_uncoerced_total{entity_definition}`, the trigger's counter (TICK-974). The activity sees it through `backfill.UncoercedCounter`; nava-worker passes the instance `recordports.NewWriter` registered, since the backfill may not import the pipeline (D-3-6). The count is a metric only: the result stays `{cursor}` / `{}` (CI-5c). |
| Pause | Starts at 500 ms. Its only input is the batch duration the workflow measures (`workflow.Now()` around the activity). The signal is the median of the last 5 batches; the baseline starts at the first full window and follows the signal by at most 1/64 a batch, up or down, so slow drift is followed rather than read as contention (TICK-991: a fastest-batch baseline ratcheted the pause to its 10 s cap and a 400k field took about an hour). A signal over 1.5× the baseline doubles the pause, up to 4 s; within 1.25× halves it, down to 500 ms; in between it holds. A sudden doubling backs off for about 18 batches, then eases as the baseline follows. The P7-07 measurement (TICK-747, re-scored in TICK-992) checks the +25% live-write p95 against the real histogram. |
| Ready | Flips to `ready` with progress 100, only while still `backfilling` at the pinned version. The barrier runs again afterwards. |

## Why a record is never missed (R1)

A writer that inserted a record before the flip to `backfilling` committed
saw no registry row, so its trigger copied nothing. If it commits after the
batch passed its id, the record is missed. That writer had an xid when the
flip committed, so it is in the barrier's snapshot, and the batches start
only after it ends. Every later write sees the registry row: writers run
READ COMMITTED, and the trigger's registry read is a statement of a volatile
plpgsql function, so it takes its own snapshot. `TestR1WriterAcrossTheFlip`
proves it both ways: with the barrier replaced by a no-op, the same schedule
leaves exactly one record missing.

## Removal: FieldIndexRemove (P7-10, TICK-750)

ADR-006 D8, D11, R3. A publish that drops `x-nava-filterable` from a
property flips the field's registry row to `removing` (at the publishing
version) and writes one `field_index.remove` outbox row, in the publish
transaction (`entitytypes.retireFilterable`). The row has the backfill row's
shape: payload `{tenant_id, field_id}`, `requested_version` in `target_seq`
and the dedupe key, because `outbox_payload_check` admits only UUID values.
From that commit on, the trigger writes nothing for the field and a filter on
it answers 400 `field_not_filterable`. A flag on a field still `removing`
answers 409 `field_index_busy`. Deleting a flagged property outright is a
breaking change, refused as `schema_breaking_change`.

The relay delivers the row like a backfill row, as an `op: remove` item to the
same per-tenant coordinator, so a removal never runs beside a backfill of the
same tenant (D-7-12). `field_index.remove.run` is in the Authorizer's
`childOnlyWorkflowTypes`.

```mermaid
sequenceDiagram
    participant P as publish
    participant C as coordinator
    participant X as FieldIndexRemove<br/>t:<tenant>:field_index.remove.run:<field>:<version>
    participant DB as PostgreSQL (nava_worker)
    P->>DB: registry row = removing + field_index.remove outbox row (one tx)
    C->>X: child, after any backfill ahead of it
    X->>DB: RemoveStorage: storage = side (no-op unless promoted)
    X->>DB: Barrier
    opt the row still holds a slot (A3-5, TICK-1222)
        loop until FreeSlot finds no px_<s> left
            X->>DB: ClearSlot: px_<s> = NULL, up to 1,000 (D10 pause)
            X->>DB: FreeSlot: slot = NULL WHERE NOT EXISTS px_<s> of the type
        end
    end
    loop until a batch deletes fewer than 1,000
        X->>DB: RemoveBatch: InTenantTx, DELETE up to 1,000 side rows
    end
    X->>DB: Retire: DELETE registry row WHERE NOT EXISTS side rows
    Note over X,DB: side rows left: back to RemoveBatch
```

**Why no side row survives (R3).** A writer whose trigger read the row as
`ready` before the flip committed may still insert a side row after the
deletes passed it. That writer has an xid at the flip, so the barrier waits
for it. Every later statement reads `removing` and writes nothing. If such a
row did get through, the side tables' FKs refuse Retire's DELETE, and the
retried steps delete it. `TestR3WriterAcrossTheFlip` proves both ways: with
the barrier replaced by a no-op, Retire fails on the FK (a guard deny that
pages) before the retry cleans up.

**Unflag of a promoted field (ADR-006-A3 A3-5, PLAN-007-A3 D-7A3-5,
TICK-1222).** The removal first sets `storage = 'side'`, then runs the
barrier. From then on the records BEFORE trigger, whose predicate is
`storage = 'slot' OR state IN ('promoting', 'demoting')`, no longer fills
`px_<s>`. T4's `ClearSlot` and `FreeSlot` activities (`slot_batch.go`) then
run as for a demotion, with the row expected in `removing` instead of
`ready`. `FreeSlot` clears `slot` only if no record of the type holds a
value in `px_<s>`: the assertion and the release are one statement. A value
found sends the run back to `ClearSlot`, so the next field given the slot
never matches a stale value. Only then do the side rows go and the row
retire, and `Retire` also refuses a row that still holds a slot.
`TestUnflagPromotedNullsEverySlotValueBeforeTheSlotIsFreed` reads every
`px_<s>` in the transaction that frees the slot while writers run.

**Versioning (TICK-1222 review).** `FieldIndexRemove` shipped with S22, so
the new steps sit behind `workflow.GetVersion(ctx, "tick-1222-unflag-slot",
DefaultVersion, 1)`. A removal recorded before the upgrade replays on
`DefaultVersion` and keeps S22's sequence (barrier, batches, Retire). That
sequence is right for it, because no field held a slot before S21d. New runs
and runs continued as new take version 1. On version 1 only, a `Retire` that
finds work left is followed by a one-second pause, not an immediate batch.
The pause is a timer, which is a new command, so it sits behind the gate.
`Retire` logs a `Warn` if the row still holds a slot.
(`TestRemoveVersionGateCoversEveryNewCommand`,
`TestRemoveOnTheDefaultVersionStillRemovesAnUnpromotedField`.)

Results are `Pending{pending: <field id>}` while work is left and `{}` once
done: the worker guard admits UUIDs only, so no count or boolean. A run
continues as new after 1,000 steps and runs the barrier again (one poll).
Every step reads the field and value type from the registry row and does
nothing once the row is gone or not `removing`.

## Security conditions (PR #734 review)

1. Only `internal/fieldindex` names the field-index workflow types; the relay may name the coordinator. `internal/fieldindex/names_test.go` fails otherwise.
2. The coordinator's tenant is its workflow id's. An item with another tenant's `field_id` finds no registry row under RLS: no child runs, and nothing is written (`TestOtherTenantsFieldWritesNothing`).
3. The batch re-reads the state and the version in its own `InTenantTx` (`TestVersionBumpMidBackfill`).

## Design deviations (TICK-745)

The worker guard (`internal/workerguard`, CI-7) records only references in
histories, and the guard stays unchanged:

1. A batch returns `{"cursor": uuid}`, or `{}` when it is done or stopped.
   Progress is written to the registry in the batch transaction, not
   returned. This is narrower than D10.3.
2. The child input is `{"field_id"}`, plus a `cursor` on a continued run
   (every 1,000 batches, to bound the history). The version comes from the
   child id, and the state from the registry.
3. Across continue-as-new the coordinator carries `{"pending": [field ids]}`
   in `RunInput.Refs`. The op is re-read by `Classify`, and the child runs
   unpinned.
4. The barrier polls inside one activity attempt instead of failing and
   retrying on a server timer. The guard records a non-allow-listed activity
   failure as an alerting `record_data` deny, so retry-driven polls would
   page on every barrier.
5. The workflows live in `internal/fieldindex/backfill`, not
   `internal/fieldindex`. `internal/metadata` imports the leaf, which must
   stay free of a database driver and of Temporal. The barrier activity is
   `backfill.BarrierActivity` (`field_index.Barrier`).

## Known limits

- **Keyset on the primary key.** The keyset walks `records (tenant_id, id)`
  filtered by type, so a tenant with many types reads past the other types'
  rows. There is no new index (migrations are the Postgres specialist's);
  TICK-747 measures it.
- **Progress is approximate.** The type is counted once per child per
  worker; records created or deleted afterwards are not in the total, so the
  percentage can drift a little (it stays at most 99 until `ready`). A
  worker restart or a retried batch costs one more count of the type.
- **The uncoerced count is at least once.** A batch whose transaction
  committed but whose activity result was lost is retried from the same
  cursor and counts its skipped values again. Likewise, a live write that
  the trigger counted while the field was `backfilling` is counted again
  when a later batch rewrites that record. The counter is an alerting rate,
  not a ledger.
- **REPEATABLE READ writers are not covered.** A writer whose snapshot
  predates the flip but whose first write comes after the barrier's snapshot
  is not covered. No record writer runs REPEATABLE READ today.
