---
title: "Field-index workflows: backfill, removal, promote and demote"
section: workflows
status: in-progress
build: production
workflows: [field_index.coordinator, field_index.backfill.run, field_index.remove.run, field_index.promote.run, field_index.demote.run]
activities: [field_index.Barrier, field_index.Classify, field_index.Batch, field_index.Ready, field_index.RemoveBatch, field_index.Retire, field_index.RemoveStorage, field_index.PromoteSweep, field_index.PromoteStorage, field_index.PromoteReady, field_index.PurgeSide, field_index.DemoteRebuild, field_index.DemoteStorage, field_index.DemoteReady, field_index.ClearSlot, field_index.FreeSlot]
adrs: [ADR-006, ADR-006-E1, ADR-006-A3, ADR-001]
stories: [S21, S22, S21d]
invariants: [I1, I2, I4, I6, I7]
packages: [internal/fieldindex, internal/fieldindex/backfill, internal/relay, cmd/nava-worker]
sources:
  - docs/data/field-index-backfill.md
  - docs/data/worker-plan-cache-mode.md
  - docs/data/field-index-measured.md
  - docs/temporal-server.md
  - internal/fieldindex/coordinator.go
  - internal/fieldindex/backfill/activities.go
  - internal/fieldindex/backfill/workflow.go
  - internal/fieldindex/backfill/batch.go
  - internal/fieldindex/backfill/remove.go
  - internal/fieldindex/backfill/slot.go
  - internal/fieldindex/backfill/slot_batch.go
  - docs/data/promoted-slots.md
  - internal/relay/dispatch.go
  - internal/outbox/outbox.go
tests: [TestR1WriterAcrossTheFlip, TestOtherTenantsFieldWritesNothing, TestVersionBumpMidBackfill, TestBackfillCountsUncoercedValues, TestBarrierHeartbeatKeepsWaitSetBounds, TestBarrierWaitsForTheNewestXID, TestBarrierResumesItsSnapshot, TestOnlyFieldindexNamesItsWorkflowTypes, TestRemoveEmptiesTheFieldAndDeletesItsRow, TestRemoveWaitsForTheTenantsBackfill, TestRemoveCannotReachAnotherTenantsField, TestR3WriterAcrossTheFlip, TestR3WritersAcrossTheFlipAndTheDeletes, TestRemoveShapesAreReferencesOnly, TestPromoteThenDemote, TestPromoteRaceAcrossBothFlips, TestDemoteRaceAcrossBothFlips, TestWriterOpenAcrossTheStartFlip, TestTransitionReplayIsANoOp, TestTransitionBatchRetriedAfterCommit, TestPromoteStopsWhenTheFieldIsRemoved, TestTransitionsLeaveOtherTenantsSlot, TestOnlyTheWorkerRoleRunsTheTransitions, TestUnflagPromotedNullsEverySlotValueBeforeTheSlotIsFreed, TestUnflagMidPromotionClearsThePartialSweep, TestRemoveVersionGateCoversEveryNewCommand, TestRemoveOnTheDefaultVersionStillRemovesAnUnpromotedField, TestReplayRemoveHistories, TestRemoveHistoriesShape]
---

The backfill (S21) and the removal (S22) are on `main`. **Promote, demote and
the removal's slot steps are on the story branch `TICK-1212/promoted-slots`
(S21d), not yet on `main`.** Normative notes:
[promoted-slots.md](../../../data/promoted-slots.md) (S21d) and
[field-index-backfill.md](../../../data/field-index-backfill.md) (P7-05,
TICK-745, with TICK-974, TICK-976, TICK-980 and TICK-991). Measurements:
[field-index-measured.md](../../../data/field-index-measured.md).

When a publish flags a field on a type that already has records, the field's
registry row starts in `backfilling` and every list filter on it answers
`422 field_not_ready`. This workflow copies the existing values into the
[side table](../database/field-index.md) and flips the row to `ready`. A record
written at any moment across either flip is in the side table afterwards.

## Flow

```mermaid
sequenceDiagram
    participant P as publish (nava-core)
    participant R as nava-relay
    participant C as coordinator<br/>t:tenant:field_index.coordinator
    participant B as backfill child<br/>t:tenant:field_index.backfill.run:field:version
    participant DB as PostgreSQL (nava_worker)
    P->>DB: registry row = backfilling + outbox row field_index.backfill (one tx)
    R->>C: SignalWithStart field_index.enqueue
    C->>DB: Classify: read the registry state
    C->>B: start child, one at a time per tenant
    B->>DB: Barrier: wait for transactions open at the flip
    loop batches of 1,000 records, adaptive pause
        B->>DB: one InTenantTx: re-check state, DELETE + INSERT via record_field_coerce, progress
    end
    B->>DB: flip to ready, progress 100
    B->>DB: Barrier again
```

## The pieces

| Piece | What it does |
|---|---|
| Outbox row | Kind `field_index.backfill`, written only by `outbox.EnqueueFieldIndexBackfill` in the publish transaction. Dedupe key `field_index.backfill:<field>:<version>`. |
| Relay | Never starts the backfill. It signal-with-starts the tenant's coordinator. The tenant is the outbox row's: a payload `tenant_id` that differs fails closed, the row is marked dead, and Temporal is not called. |
| Coordinator | One per tenant (`t:<tenant>:field_index.coordinator`). Dedups on the outbox id and on `(field, requested_version)`, runs one child at a time in arrival order, continues as new after 100 items, and completes after 5 minutes idle. A failed child is a `Warn` log line with `alert=true` and the field id, and the queue moves on. |
| Backfill child | `t:<tenant>:field_index.backfill.run:<field>:<version>`. The activities read the field and pinned version from the workflow id, never from an argument. |
| Barrier | Takes `pg_current_snapshot()` once, plus a fence xid right after it, and waits until every transaction in the snapshot's `xip` and in `[xmax, fence)` has ended ([ADR-006-E1](../adr/adr-006-e1.md)). The heartbeat keeps only the bounds `{xip, lo, hi}`, so it stays a fixed size however many xids were handed out (TICK-980; `TestBarrierHeartbeatKeepsWaitSetBounds` holds it under 512 bytes). Polls `pg_xact_status` 1 s apart, backing off to 10 s, holding no connection between polls. A lost worker resumes from the same snapshot. A removed or re-versioned registry row ends the wait at the next poll. After 15 minutes it raises `field_index_barrier_slow` once and keeps waiting. |
| Batch | One `InTenantTx`: the registry row `FOR SHARE` (stop unless still `backfilling` at the pinned version), the next 1,000 ids `FOR SHARE`, DELETE then INSERT from `record_field_coerce`, progress as a whole percentage capped at 99. Values that did not coerce are added to `nava_field_index_uncoerced_total` after the commit (TICK-974). Activity arguments and results are references only (`{cursor}`), never data. |
| Pause | Starts at 500 ms and is driven only by the batch duration the workflow measures. It doubles (to 4 s) when the median of the last 5 batches is over 1.5× a slowly following baseline, and halves (down to 500 ms) within 1.25× (TICK-991). |
| Ready | Flips to `ready`, progress 100, only if still `backfilling` at the pinned version, then runs the barrier again. |

`nava_worker` plans with `plan_cache_mode = force_custom_plan`
(`db/grants.yaml`, TICK-990): under the default, the keyset step switched to a
generic plan that took 821 ms per batch instead of 17 ms.

## Why no record is missed

A writer that inserted a record before the flip to `backfilling` committed saw
no registry row, so the trigger copied nothing; if it commits after the batch
passed its id, that record would be missed. Such a writer held an xid when the
flip committed, so it is in the barrier's wait set, and the batches start only
after it ends. Every later write sees the registry row, because writers run
READ COMMITTED (the trigger refuses anything else, TICK-979) and the trigger's
registry read takes its own snapshot. `TestR1WriterAcrossTheFlip` proves it
both ways: with the barrier replaced by a no-op, the same schedule leaves
exactly one record missing.

## Tenant isolation

- Temporal: `field_index.coordinator` and `field_index.backfill.run` are on
  the server's platform allow-list. `field_index.backfill.run` is
  **child-only**: a relay `StartWorkflowExecution` or
  `SignalWithStartWorkflowExecution` of it is denied, so no backfill runs
  around the coordinator's one-per-tenant rule (see [Temporal
  authorization](../security/05-temporal.md)).
- Only `internal/fieldindex` names these workflow types
  (`TestOnlyFieldindexNamesItsWorkflowTypes`).
- A coordinator item naming another tenant's field finds no registry row under
  RLS, so nothing runs and nothing is written
  (`TestOtherTenantsFieldWritesNothing`). Attack row 3b drives the real
  coordinator and backfill with a forged payload (see [S21 attack
  paths](../stories/s21.md#attack-paths)).

## Removal

**S22, on `main`** (ADR-006 D8, D11, R3; TICK-750), with the S21d rework for a
promoted field below. Normative: the removal section of
[field-index-backfill.md](../../../data/field-index-backfill.md).

A publish that drops `x-nava-filterable` from a property is accepted (`201`).
In the publish transaction the field's registry row flips to `removing` at the
publishing version, and one `field_index.remove` outbox row is written
(`outbox.EnqueueFieldIndexRemove`; payload `{tenant_id, field_id}`, the version
in `target_seq` and the dedupe key). From that commit on:

- a filter on the field answers `400 field_not_filterable`;
- the records trigger writes no side row for it;
- flagging it again answers `409 field_index_busy` until the removal ends, and
  is accepted with a fresh backfill afterwards.

Deleting a flagged property outright is still refused, as `422
schema_breaking_change`, because removing a property is breaking.

```mermaid
sequenceDiagram
    participant P as publish
    participant R as nava-relay
    participant C as coordinator
    participant X as remove child<br/>t:tenant:field_index.remove.run:field:version
    participant DB as PostgreSQL (nava_worker)
    P->>DB: registry row = removing + field_index.remove outbox row (one tx)
    R->>C: SignalWithStart, item op: remove
    C->>X: child, after any backfill queued ahead of it
    X->>DB: RemoveStorage: storage = side (version 1; no-op unless promoted)
    X->>DB: Barrier
    opt the row still holds a slot (S21d, version 1)
        loop until FreeSlot finds no px_s left
            X->>DB: ClearSlot: px_s = NULL on up to 1,000 rows (D10 pause)
            X->>DB: FreeSlot: slot = NULL only WHERE NOT EXISTS px_s of the type
        end
    end
    loop until a batch deletes fewer than 1,000
        X->>DB: RemoveBatch: one InTenantTx, DELETE up to 1,000 side rows
    end
    X->>DB: Retire: DELETE the registry row only if NOT EXISTS a side row and slot IS NULL
    Note over X,DB: a side row is left: back to RemoveBatch
```

- **Same coordinator.** The removal is an item on the tenant's coordinator, so
  it never runs beside a backfill of the same tenant
  (`TestRemoveWaitsForTheTenantsBackfill`).
- **Child-only.** `field_index.remove.run` is on the platform allow-list and in
  `childOnlyWorkflowTypes`: neither the relay nor an interpreter can start it.
- **Why no side row survives (R3).** A writer that read the row as `ready`
  before the flip holds an xid at the flip, so the barrier waits for it; every
  later write reads `removing` and writes nothing. If a row still got through,
  the side tables' foreign keys refuse Retire's delete and the batches run
  again. `TestR3WriterAcrossTheFlip` shows it both ways: with the barrier
  replaced by a no-op, Retire is refused by the foreign key.
- **History.** Results are `{pending: <field id>}` or `{}`, references only. A
  run continues as new after 1,000 steps.

### Unflag of a promoted field (S21d, story branch)

ADR-006-A3 A3-5 and PLAN-007-A3 D-7A3-5 (T6, TICK-1222). The removal first
sets `storage = 'side'` (`RemoveStorage`), then runs the barrier. From then on
the BEFORE trigger, whose predicate is `storage = 'slot' OR state IN
('promoting', 'demoting')`, writes no `px_<s>` for the field. T4's `ClearSlot`
and `FreeSlot` then empty the slot as a demotion does, with the row expected
in `removing`. `FreeSlot` frees the slot only if no record of the type holds a
value in it: the check and the release are one statement, and a value found
sends the run back to `ClearSlot`. Only then do the side rows go and the row
retire. A demote-then-remove would rebuild every side row only to purge it.
`TestUnflagPromotedNullsEverySlotValueBeforeTheSlotIsFreed` reads every
`px_<s>` in the transaction that frees the slot, while writers run; a field
promoted into the freed slot never matches the old values.

### The version gate (`tick-1222-unflag-slot`)

`FieldIndexRemove` was already on `main` (S22), so its new commands sit behind
`workflow.GetVersion(ctx, "tick-1222-unflag-slot", DefaultVersion, 1)`. This
follows the rule in the [decision log](../../../delivery/decision-log.md)
(TICK-1242): a workflow type already on `main` whose command sequence changes
gets a gate named after the task, and a test of the old branch.

| Version | Who takes it | Sequence |
|---|---|---|
| `DefaultVersion` | a removal recorded before the new worker rolled out | S22's: barrier → `RemoveBatch` batches → `Retire`. No storage flip, no slot sweep, no pause after `Retire`. Right for it, because no field held a slot before S21d |
| 1 | every new run, and every run continued as new | `RemoveStorage` → barrier → (`ClearSlot` / `FreeSlot` while a slot is held) → batches → `Retire`; a `Retire` that finds work left waits one second before the next batch |

The one-second pause is a timer, which is a new command, so it is behind the
gate too. `Retire` logs a `Warn` if the row still holds a slot. Proofs:
`TestRemoveVersionGateCoversEveryNewCommand`,
`TestRemoveOnTheDefaultVersionStillRemovesAnUnpromotedField`, and the replay
gate `TestReplayRemoveHistories`, which replays three removal histories
recorded before the gate (`internal/fieldindex/backfill/testdata/histories/`)
against today's worker. With the gate bypassed all three fail with TMPRL1100.
More histories: `make fieldindex-record-histories` (a developer target, never
CI; append-only).

`field_index.promote.run` and `field_index.demote.run` are new types and need
no gate. T4's coordinator change (the op in the dedupe key) still replays older
coordinator histories.

## Promote and demote (S21d, story branch)

ADR-006-A3 A3-5, I4, I6, I7 (T4, TICK-1220). Code:
`internal/fieldindex/backfill/slot.go` (workflows) and `slot_batch.go`
(steps). The operator route ([S21d](../stories/s21d.md)) sets the registry row
to `promoting` with a slot, or to `demoting`, and writes a
`field_index.promote` or `field_index.demote` outbox row in the same
transaction. The relay signal-with-starts the tenant's coordinator with an
`OpPromote` or `OpDemote` item. `Classify` starts `field_index.promote.run` or
`field_index.demote.run` as a child,
`t:<tenant>:<type>:<field>:<requested_version>`, one at a time per tenant,
beside no backfill or removal.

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
    RS --> PS: operator promote
    PS --> PP: barrier, sweep px, flip storage
    PP --> RP: barrier, flip ready, barrier
    RP --> RP: purge side rows
    RP --> DS: operator demote
    DS --> DD: barrier, rebuild side rows, flip storage
    DD --> RD: barrier, flip ready, barrier
    RD --> RS: px NULL sweep, free slot
```

| Activity | One `InTenantTx` as `nava_worker`, READ COMMITTED | Acts only while |
|---|---|---|
| `PromoteSweep` | keyset of 1,000 record ids, then `UPDATE records SET px_<s> = <the trigger's value>, px_list_at = …` | `promoting` |
| `PromoteStorage`, `PromoteReady` | `storage = 'slot'`; then `state = 'ready'` | `promoting` / `side`; `promoting` / `slot` |
| `PurgeSide` | delete up to 1,000 of the field's side rows | `ready` / `slot` |
| `DemoteRebuild` | keyset `FOR SHARE`, delete and insert the batch's side rows (D10) | `demoting` |
| `DemoteStorage`, `DemoteReady` | `storage = 'side'`; then `state = 'ready'` | `demoting` / `slot`; `demoting` / `side` |
| `ClearSlot` | `px_<s> = NULL` on up to 1,000 rows `WHERE px_<s> IS NOT NULL` | `ready` (demote) or `removing` (unflag), `side`, slot held |
| `FreeSlot` | `slot = NULL` only `WHERE NOT EXISTS` a record of the type with `px_<s>` set | same |

- **No missing or stale value (CI-A3-5).** While the field moves, every write
  lands in both storages. A writer open across the start flip is waited for
  by the first barrier; with the barrier stubbed out its record is missing
  (`TestWriterOpenAcrossTheStartFlip`). Writes between a batch and the storage
  flip, and between that flip and `ready`, leave no missing and no stale
  value (`TestPromoteRaceAcrossBothFlips`, `TestDemoteRaceAcrossBothFlips`).
- **I4.** The sweeps are column-list `UPDATE`s naming only `px_*` and
  `px_list_at`, so neither records trigger fires, and `data`, `version`,
  `updated_at` and the audit log stay unchanged (`TestPromoteThenDemote`). The
  D-3-6 architecture gate allows `slot_batch.go` exactly that one statement
  shape; the slot is a parameter, never spliced into `SET`.
- **Only the worker.** As `nava_app` the sweep, the storage flip and the slot
  release fail (`TestOnlyTheWorkerRoleRunsTheTransitions`). Both types are
  child-only in `temporal-server/authz` (`TestTransitionsAreChildOnly`).
- **I6, I7.** Every step re-reads the row `FOR SHARE` and does nothing outside
  its state. A replayed outbox row is deduplicated by the coordinator, whose
  dedupe key now includes the op, so a promote and the demote after it at the
  same `requested_version` both run (`TestTransitionReplayIsANoOp`). A batch
  whose worker was lost after commit converges on retry
  (`TestTransitionBatchRetriedAfterCommit`).
- **Resume.** A run continues as new every 1,000 batches, carrying the sweep
  cursor or the last step's `Tail`.
- **Unflag mid-promotion.** The field turns `removing`, the sweep stops, and
  the removal frees the slot (`TestPromoteStopsWhenTheFieldIsRemoved`,
  `TestUnflagMidPromotionClearsThePartialSweep`).
- **Cross-tenant.** A transition in tenant A leaves tenant B's slot values,
  side rows, registry and record bytes unchanged, on the same slot, type key
  and field key (`TestTransitionsLeaveOtherTenantsSlot`).

**Measured** (SP-4 (e), 400k records, live mix of 8 clients): promote sweep
13 min 49 s, +5.9% live p95; demote 10 min 10 s, +2.5%; both within D10's
+25%. On the S21d kit's fresh stack a 400k promote reached `ready` 568 s after
the `202`, and a demote took 1,367–1,670 s. `REINDEX CONCURRENTLY` of one slot
index raised live p95 to 964.9 ms for 6.8 s: operator action only, off-peak
(`AR-TICK-1206-02`). See [Benchmarks](../benchmarks/index.md).

## Measured (TICK-992, reference machine, story head `9ec4e1f5`)

| Measure | Result |
|---|---|
| 400k-record field, alone | 8 min 14 s, 417 batches, batch p50 163 ms, diff 0 |
| Same, under 8 clients of live writes | 10 min 26 s, diff 0 |
| Live-write p95 during the backfill (D10: ≤ +25%) | −7.4% against the control before, +4.8% against the control after: met |

## Known limits

- The keyset walks `records (tenant_id, id)` filtered by type, so a tenant with
  many types reads past other types' rows.
- Progress is approximate: the type is counted once per child per worker.
- The uncoerced count is at least once: a retried batch counts its skipped
  values again. It is an alerting rate, not a ledger.
