---
title: "Core: record numbering (gaps and gapless)"
section: system
status: delivered
normative: docs/adr/ADR-005-record-numbering.md
sources: [docs/adr/ADR-005-record-numbering.md, docs/adr/ADR-005-E1-first-create-race-in-expand-window.md, docs/data/record-counters-scope-key.md, docs/architecture/number-format-compiler.md, internal/records/numbering/numbering.go, internal/records/numbering/template.go, docs/architecture/record-write-pipeline.md, docs/architecture/tenant-tx-batching.md, internal/records/pipeline/alloc.go, internal/records/pipeline/pipeline.go, internal/records/pipeline/batch.go, internal/records/store/numbering.go, internal/tenancy/alloc.go, internal/entitytypes/entitytypes.go, cmd/nava-core/allocator.go, internal/records/numbering/scope.go, internal/records/numbering/disjoint.go, internal/records/numbering/format.go, internal/entitytypes/numbering.go, internal/server/records.go, docs/data/number-formats.md, docs/budgets.md, docs/security/s19-field-number-attacks.md]
packages: [internal/records/pipeline, internal/records/store, internal/records/numbering, internal/tenancy, cmd/nava-core]
stories: [S10, S17, S18, S19]
adrs: [ADR-005, ADR-005-E1, ADR-005-E2, ADR-001, ADR-004]
invariants: [I4, I8]
operations: [createRecord]
tables: [record_counters, entity_definitions, entity_definition_versions, numbering_epochs, records]
tests: [TestRefusedCreatesLeaveTheCounter, TestCreateReplayTakesNoNumber, TestCreateTakesItsNumberInATransactionOfItsOwn, TestRolledBackCreateLeavesAGap, TestCreateRollsBackAtEveryStage, TestAllocationIsTheCreatesAndDatesTheRecord, TestAllocationTransactionIsTenantScoped, TestCreateChecksTheAllocation, TestAllocationTimeoutIsRetryableAndMeasured, TestAllocatorPoolDoesNotStarveThePool, TestAllocatorPoolRefusesABypassRLSRole, TestRolledBackCreateNumberIsReused, TestModeSwitchNeverReusesANumber, TestNumberingModesDoNotInterfere, TestNumbersPerTenantAndType, TestConcurrentCreatesNumberWithoutGapsThroughPgBouncer, TestRenderDefault, TestCompileDefaultIsEpochZeroWithEmptyScope, TestP602CreateContinuesTheTwoColumnCounter, TestP605FirstCreateWaitsForTheWinner, TestP605OtherScopeDoesNotBlockTheDefault, TestP602ConcurrentFirstCreatesAllSucceed, TestConcurrentFirstCreatesOfATypeAllSucceed, TestScopeKeyAt, TestDisjointProperty, TestRenderRefuseOverflow, TestNumberFormatAttackNoTwoEpochsRenderOneString, TestNumberFormatAttackLinkRaceNeverForksAnEpoch, TestNumberSpaceExhaustedCreateAppendsOneEntryPerRefusal, TestNumberSpaceExhaustedEntryIsAppendedOnTheAPIPoolAfterTheCreate, TestAllocatorPoolRunsOnlyAllocations, TestFieldTokenADRExample, TestFieldOnlyScope, TestFieldTokenNeedsBind, TestSQLBindsFieldCodes, TestFieldTokenCompileRefuses, TestFieldCardinalityCap, TestHeadOfNextCharacterSet, TestFieldTokenBranchesHaveIndependentSequences, TestFieldOnlyScopeIsNeverPurged, TestFieldTokenPublishRules, TestFieldTokenKeptLinkIsRechecked, TestFieldTokenDisjointnessReadsTheStoredNextSet, TestFieldTokenNewBranchKeepsTheEpoch, TestCreateBindsAFieldFormatAfterValidation]
---

## Purpose

Every record gets a human number, unique and increasing per tenant, entity
type and scope. Numbers come from one `record_counters` upsert on
`(tenant_id, entity_definition_id, scope_key)`; there is no sequence (ADR-001
I8). A type with no linked format uses the default (`numbering.Default()`:
`{prefix}{seq:7}`, epoch 0, scope key `''`, `INC0000001`). Since S18 a type
version can pin a published number format (`{prefix}-{yyyy}{MM}{seq:4}`,
`VISA-2026110001`); the version snapshots the compiled format, so a create
never reads the format tables (see the
[compiler note](../../../architecture/number-format-compiler.md) and
[number formats](../../../data/number-formats.md)). A type's `numbering_mode`
picks where the upsert runs:

- `gaps` (default, ADR-005 L2s): in a transaction of its own on the allocator
  pool, committed before the record is inserted. The counter row is locked for
  one round trip. A create that fails after its number leaves a **gap by
  design**.
- `gapless` (ADR-005 L1): last in the create's own write batch, so a rollback
  gives the number back, at the cost of holding the counter lock until the
  create commits.

The decision and its rules are in the normative ADR-005 and the numbering
section of
[record-write-pipeline.md](../../../architecture/record-write-pipeline.md).

## Entry point

- `write.create` in `internal/records/pipeline/pipeline.go` reads
  `Compiled.NumberingMode()` and calls `write.allocate` (`alloc.go`) for a
  `gaps` type.
- `PoolRunner.Allocate` -> `tenancy.AllocTx` -> `store.QueueAllocate`
  (`internal/records/store/numbering.go`).
- `gapless`: `store.QueueInsertNumbered` in `write.writeCreate` (`batch.go`).
- Mode change: `entitytypes.Store.SetNumberingMode`.
- Format: `defs.NumberFormat` (`entitytypes.Store.NumberFormat`) reads the
  compiled snapshot pinned on the create's definition version, or
  `numbering.Default()` when none is pinned. The upsert computes the scope key
  (`''`, `e<epoch>` or `e<epoch>|d:<date part>`), the date part and
  `period_end` in SQL from `now()` in the tenant's time zone
  (`tenants.time_zone`, or the format's override).
- Exhausted scope: under `overflow: refuse`, `Compiled.Fits` fails and the
  create returns `ErrNumberSpaceExhausted` (`gaps`: after `allocate` in
  `pipeline.go`; `gapless`: in `writeCreate`, `batch.go`). After the create's
  transaction has ended, `internal/server/records.go` appends one
  `number_space_exhausted` audit entry on the API pool (ADR-004-E9 R2b).
- First creates of a counter: since M3 (S18, TICK-670) the 3-column key is
  the only unique index, so they serialise on it with no retry (ADR-005-E1's
  race, and S17's retry for it, are gone).
- Pool wiring: `cmd/nava-core/allocator.go` (`NAVA_ALLOCATOR_DATABASE_URL`).

```mermaid
sequenceDiagram
    participant C as write.create (API pool tx)
    participant A as PoolRunner.Allocate
    participant T as tenancy.AllocTx (allocator pool)
    participant P as PostgreSQL
    C->>C: masks, defaults, validate, state, CanWrite, unique, group
    alt numbering_mode = gaps
        C->>A: allocate(createTx, definition), bounded by AllocTimeout
        A->>T: tenant = TenantOf(createTx)
        T->>P: one send: BEGIN; set_config; SET LOCAL synchronous_commit = off;<br/>record_counters upsert RETURNING next - 1, now(); COMMIT
        T-->>C: Allocation (tenant, type, scope key, epoch, n, instant)
        C->>C: check allocation is this create's; created_at = instant
        C->>P: INSERT record with format.RenderParts(prefix, date part, n), audit, COMMIT
        Note over C,P: failure after the allocation: n is a gap
    else numbering_mode = gapless
        C->>P: write batch: record_counters upsert + INSERT record, audit, COMMIT
        Note over C,P: rollback gives n back
    end
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Take the number only after the replay check, validation, the write check and the unique and group checks | `write.create` | I4: a refused, invalid or replayed create never moves the counter | `TestRefusedCreatesLeaveTheCounter`, `TestCreateReplayTakesNoNumber` |
| 2 | `gaps`: allocate in its own transaction on the allocator pool; tenant from the create's transaction, never a parameter | `write.allocate`, `PoolRunner.Allocate`, `tenancy.AllocTx`, `store.QueueAllocate` | ADR-005 A1, A2, A4 | `TestCreateTakesItsNumberInATransactionOfItsOwn`, `TestAllocationTransactionIsTenantScoped` |
| 3 | Check the allocation names this create's tenant, type, scope and epoch; store its `now()` as `created_at` | `write.allocate` | ADR-005 A2, A7 | `TestCreateChecksTheAllocation`, `TestAllocationIsTheCreatesAndDatesTheRecord` |
| 4 | Give up past the allocation timeout with `ErrRetryable`; record acquire and total time | `PoolRunner.Allocate`, `AllocMetrics` | ADR-005 A5, A8 | `TestAllocationTimeoutIsRetryableAndMeasured` |
| 5 | The allocator pool is separate from the API pool and logs in as `nava_app` only | `tenancy.AllocPoolConfig`, `tenancy.CheckAllocatorRole` | ADR-005 A3; I3 | `TestAllocatorPoolDoesNotStarveThePool`, `TestAllocatorPoolRefusesABypassRLSRole` |
| 6 | A failure after the allocation commits leaves a gap; numbers are never reused | `gaps_integration_test.go` | Gaps by design | `TestRolledBackCreateLeavesAGap`, `TestCreateRollsBackAtEveryStage` |
| 7 | `gapless`: upsert last in the write batch; rollback returns the number | `store.QueueInsertNumbered` | ADR-005 L1 | `TestRolledBackCreateNumberIsReused`, `TestConcurrentCreatesNumberWithoutGapsThroughPgBouncer` |
| 8 | A mode change applies to creates that start after it; both modes upsert the same row | `entitytypes.Store.SetNumberingMode` | No number used twice | `TestModeSwitchNeverReusesANumber`, `TestNumberingModesDoNotInterfere` |
| 9 | Render `<prefix><7 digits>`, growing past 7; lists sort on `created_at` | `numbering.Compiled.RenderAt` | Unique per tenant and type | `TestRenderDefault`, `TestNumbersPerTenantAndType` |
| 10 | Upsert on the 3-column key, `record_counters_pkey` since M3 and the only unique index: concurrent first creates of a counter wait on it and take the UPDATE arm, with no retry | `store.QueueAllocate`, `store.QueueInsertNumbered` | ADR-005 §4.2 M3; READ COMMITTED only (ADR-005-E1) | `TestP605FirstCreateWaitsForTheWinner`, `TestP605OtherScopeDoesNotBlockTheDefault`, `TestP602ConcurrentFirstCreatesAllSucceed`, `TestConcurrentFirstCreatesOfATypeAllSucceed` |
| 12 | A linked format: scope key, date part and `period_end` from `now()` in the tenant's zone, in the upsert | `numbering.Compiled.Scope`, `store.QueueAllocate` (`upsertSQL`) | ADR-005 §3.6, A7 | `TestScopeKeyAt` |
| 13 | Two epochs of one type never render the same string: a link is refused with `number_format_overlap` unless its literal head is disjoint from every earlier epoch | `numbering.Disjoint`, the definition publish | ADR-005 §3.3 | `TestDisjointProperty`, `TestNumberFormatAttackNoTwoEpochsRenderOneString`, `TestNumberFormatAttackLinkRaceNeverForksAnEpoch` |
| 14 | `overflow: refuse`: a counter past `{seq:N}` is `409 number_space_exhausted`; one audit entry per refusal, on the API pool after the create ends | `write.exhausted`, `handlers.auditExhausted` | ADR-004-E9 R2b | `TestRenderRefuseOverflow`, `TestNumberSpaceExhaustedCreateAppendsOneEntryPerRefusal`, `TestNumberSpaceExhaustedEntryIsAppendedOnTheAPIPoolAfterTheCreate` |
| 15 | Only allocations run on the allocator pool | test guard | `docs/budgets.md` allocator-pool rule | `TestAllocatorPoolRunsOnlyAllocations` |
| 16 | Field tokens (S19): the create binds the stored format to the record's codes after defaults and validation; the scope key gains `\|f:<code>` per token after the date part, as a bound parameter | `numbering.Compiled.Bind`, `write.create`, `store.QueueAllocate` | ADR-005 §3.4, §4.1; a field-only scope has `period_end` NULL | `TestCreateBindsAFieldFormatAfterValidation`, `TestFieldTokenBranchesHaveIndependentSequences`, `TestFieldOnlyScopeIsNeverPurged`, `TestSQLBindsFieldCodes` |
| 17 | Field-token compile rules: codes `^[A-Z0-9]{1,10}$`, a separator between two field tokens, no code touching `{seq:N}` under grow, at most 1,000 distinct-code combinations | `numbering.CompileFormat` | ADR-005 §4.3; a code is readable back out of the number | `TestFieldTokenCompileRefuses`, `TestFieldCardinalityCap`, `TestFieldTokenADRExample` |
| 18 | Type publish rules per token, on every publish that links or keeps a field format: required, `x-nava-immutable`, an enum of strings all mapped, not masked or secret | `entitytypes.checkFieldTokens` | ADR-005 §3.4 rules 1-4 (Sec C5-C7), I5 | `TestFieldTokenPublishRules`, `TestFieldTokenKeptLinkIsRechecked` |
| 19 | Disjointness with field tokens: a stored head is compared as if a code (`[A-Z0-9]`) followed; only a refused pair reads the epoch's snapshot for its real next set. A mapping change keeps the epoch | `numbering.Disjoint`, `numbering.Compiled.HeadOf`, `entitytypes.epochSnapshot` | ADR-005 §3.3 (N1) | `TestHeadOfNextCharacterSet`, `TestFieldTokenDisjointnessReadsTheStoredNextSet`, `TestFieldTokenNewBranchKeepsTheEpoch` |
| 11 | The default format keeps the old counter (epoch 0, scope `''`); a counter row written by the pre-S17 build is continued | `numbering.Default`, `store.NextNumber` | No existing number moves | `TestCompileDefaultIsEpochZeroWithEmptyScope`, `TestP602CreateContinuesTheTwoColumnCounter` |

## Errors

| Error | HTTP |
|---|---|
| `ErrRetryable` (allocation past its timeout) | `503 retry_later`, nothing committed but possibly the number (a gap) |
| allocation not this create's (tenant, type, scope, epoch) | `500 internal_error` (a bug, never expected) |
| `entitytypes.ErrInvalidNumberingMode` | refused before anything is written |
| `ErrNumberSpaceExhausted` (`overflow: refuse`, the scope is full) | `409 number_space_exhausted`, naming the type and scope; a `gaps` counter has moved (the number is a gap), a `gapless` one has not |
| `ErrNumberTaken` (a number already on a record, never expected) | `500 internal_error` |
| `*FormatError` on a field token (S19: grammar, separator, code shape, `cardinality`) | `422 number_format_invalid`, naming the rule and pointer |
| `*entitytypes.FieldTokenError` (S19: a token's property breaks `required`, `immutable`, `enum` or `masked`) | `422 number_format_invalid` at `/definition/schema/properties/<key>` |
| `ErrUnbound`, `ErrFieldUnmapped` (a field format not bound, or a value with no code; the publish refuses both, never expected) | `500 internal_error` |

## Notes

- Metrics: `nava_numbering_alloc_acquire_seconds`,
  `nava_numbering_alloc_seconds` and `nava_numbering_alloc_timeouts`.
  `nava_numbering_first_create_retries` (S17) was removed with M3.
- Stories: [S17](../stories/s17.md), [S18](../stories/s18.md), [S19](../stories/s19.md) (field tokens, story branch).
- Field tokens and the masks they must never leak: [S19 attack rows](../../../security/s19-field-number-attacks.md); the immutable rule is on [core-write-pipeline](core-write-pipeline.md), the mask re-check on [core-masks](core-masks.md).
- Metric `records_number_space_exhausted_total` (no tenant or type label) counts refusals.
- Measured create latency under both modes: [benchmarks page](../benchmarks/index.md).

## Links

- Table `record_counters`: [database section](../database/index.md).
- The allocator transaction: [core-tenancy](core-tenancy.md).
- The surrounding write: [core-write-pipeline](core-write-pipeline.md).
