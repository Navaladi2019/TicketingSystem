---
title: "Core: cascade bounds (I9)"
section: system
status: delivered
normative: docs/adr/ADR-001-A5-i9-cycle-suppress-start.md
sources: [docs/adr/ADR-001-A5-i9-cycle-suppress-start.md, docs/adr/ADR-004-E1-cascade-entries-and-diff-truncated.md, docs/architecture/record-write-pipeline.md, internal/records/cascade/cascade.go, internal/records/pipeline/pipeline.go, internal/records/pipeline/eventsink/eventsink.go, internal/records/pipeline/audit.go, internal/platform/config/config.go, internal/records/actionrun/workflows.go, internal/records/cascade/retrystart.go, internal/outbox/retrystart.go]
packages: [internal/records/cascade, internal/records/pipeline, internal/records/actionrun]
adrs: [ADR-001, ADR-001-A5, ADR-004-E1, ADR-012, ADR-024, ADR-019, ADR-019-A3, ADR-024-E3]
stories: [S36, S80, S90, S88]
invariants: [I9, I6, I7]
tables: [cascade_start, records, audit_log, outbox]
tests: [TestEventSink_TwoWritesInOneCascadeStartOnce, TestCI10_G_SignalPingPongBetweenTwoRunsStopsAtDepth9, TestDepthZeroWritesMintTheirOrigin, TestWorkflowWriteAtDepthZeroIsInvalidEntry, TestCI10_DepthBeyondLimitRejectedAndAuditedOnTheRunner, TestCI10_TooDeepUpdateOfAnotherTenantsRecordLeaksNothing, TestCI10_StartKeyIsPerTenant, TestCI10_ConcurrentClaimsOfOneKey, TestCI10_RetriedActivityCreatesNoSecondStart, TestCI10_SiblingAndSelfRetriggeringWritesAreNotCycles, TestCI10_WriteBackToTriggeringRecordCommits, TestClaimStartReadsTheKeyFromTheRecord, TestCIA17CycleEntries, TestTooDeepAuditFailure, TestActionStartsAWorkflow, TestActionSkipsAWorkflowThatIsSwitchedOff, TestActionAndWorkflowThatCallEachOtherStop, TestActionWhoseSaveAlreadyStartsTheWorkflow, TestClaimRetryStartOnlyInItsRoute, TestTwoRetriesAtOnce, TestTheIndexLetsOneRetryIn, TestEnqueueRetryStartNeedsAClaim]
---

## Purpose

A record write can start a workflow, which can write a record, which can start
another workflow. ADR-001 I9 bounds that chain two ways: every write carries a
causation (origin id and depth) and a write deeper than the limit is refused,
and a workflow definition starts at most once per (tenant, origin, record).
This page shows where both checks run inside the write pipeline.

## Entry point

- Depth: `Pipeline.perform` in `internal/records/pipeline/pipeline.go`
  compares `Command.Causation.Depth` with `config.CascadeDepthLimit`
  (`internal/platform/config/config.go`) before any statement but the tenant
  read.
- Start key: `cascade.ClaimStart(ctx, tx, cascade.Key)` in
  `internal/records/cascade/cascade.go`, called by the event sink in the
  triggering write's transaction; a repeat is audited by
  `pipeline.AuditSuppressed`.

```mermaid
flowchart TD
    W["pipeline.Write(cmd)"] --> CK["Command.check:<br/>depth 0 names no origin;<br/>workflow write never at depth 0"]
    CK --> D0{Depth == 0?}
    D0 -- yes --> MO[mint origin: uuid.NewV7]
    D0 -- no --> LIM{Depth > CascadeDepthLimit?}
    LIM -- yes --> TD["rejectTooDeep: appendTooDeep on the<br/>TxRunner, own committed transaction;<br/>return outbox.ErrCascadeTooDeep"]
    LIM -- no --> GO
    MO --> GO["write runs; records row stores<br/>causation_origin_id, causation_depth"]
    GO --> SK["EventSink.RecordChanged"]
    SK --> CS["cascade.ClaimStart: lock record row,<br/>INSERT cascade_start ON CONFLICT DO NOTHING"]
    CS -- claimed --> EN["outbox.EnqueueStart(claim)"]
    CS -- repeat --> AS["pipeline.AuditSuppressed:<br/>cascade_cycle entry, write commits"]
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Refuse a given origin at depth 0 and a workflow write at depth 0; mint the origin for a depth-0 write | `Command.check`, `Pipeline.perform` | Origin and depth never come from a request or payload (A5-3, A5-7) | `TestDepthZeroWritesMintTheirOrigin`, `TestWorkflowWriteAtDepthZeroIsInvalidEntry` |
| 2 | Refuse a write beyond the depth limit; write one `cascade_too_deep` audit entry in a transaction of its own on the `TxRunner`, committed before `Write` returns | `Pipeline.rejectTooDeep`, `appendTooDeep` (`audit.go`) | I9 depth bound; nothing in the caller's transaction changes | `TestCI10_DepthBeyondLimitRejectedAndAuditedOnTheRunner`, `TestCI10_TooDeepUpdateOfAnotherTenantsRecordLeaksNothing`, `TestTooDeepAuditFailure` |
| 3 | Store the causation on the record row with the write | `write.causation` | The start key is read from the row, never passed in | `TestClaimStartReadsTheKeyFromTheRecord` |
| 4 | Claim the start key K(tenant, origin, record, definition): lock the record row (naming the tenant), insert into `cascade_start` | `cascade.ClaimStart` | A5: at most one start per key; per tenant | `TestCI10_StartKeyIsPerTenant`, `TestCI10_ConcurrentClaimsOfOneKey`, `TestCI10_RetriedActivityCreatesNoSecondStart` |
| 5 | Claimed: enqueue the start through `outbox.EnqueueStart`, which only takes a claimed `cascade.Claim` | outbox producer | I6: starts only through the outbox | `TestCascadeStartGuards` |
| 6 | Repeat: enqueue nothing, append a `cascade_cycle` entry, let the write commit | `pipeline.AuditSuppressed` | A5-4: a cycle is suppressed, not failed | `TestCIA17CycleEntries`, `TestCI10_WriteBackToTriggeringRecordCommits`, `TestCI10_SiblingAndSelfRetriggeringWritesAreNotCycles` |

## A start by a named action (S80)

A [named action](../workflows/named-actions.md#starting-workflows) starts its workflows in the transaction of its save, with the same `cascade.ClaimStart` and `outbox.EnqueueStart` (`internal/records/actionrun/workflows.go`). The save is a person's, so it begins a new chain at depth 0.

| Case | What happens |
|---|---|
| First start in this chain | Claimed and started (`TestActionStartsAWorkflow`) |
| The save itself already started it, because the workflow's trigger fits too | Not started twice. One `cascade_cycle` entry, as the action's start is the second for this cause (`TestActionWhoseSaveAlreadyStartsTheWorkflow`) |
| Any other repeat for the same cause: from S81, when a workflow step runs an action | Not started, one `cascade_cycle` entry (`TestActionAndWorkflowThatCallEachOtherStop`) |
| The workflow is switched off | Not started, **not claimed**, no `cascade_cycle` entry (`TestActionSkipsAWorkflowThatIsSwitchedOff`) |

Through the API a run always begins a new cause (`internal/server/records_actions.go` never takes one from the request), so for now the save's own trigger is the only repeat.

In the last three cases the workflow's key is kept under `refused` in the `action_run` entry.

## A start by Retry (S88)

A person's **Retry** ([S88](../stories/s88.md), ADR-024 D9, PR #1636) books its run with `cascade.ClaimRetryStart` and `outbox.EnqueueRetryStart`. Only the retry route may use the claim (`TestClaimRetryStartOnlyInItsRoute`), and `EnqueueRetryStart` refuses to run without one (`TestEnqueueRetryStartNeedsAClaim`).

- **A new chain, at depth 0,** because a person asked for it. The audit entry keeps the failed run's origin, if it is still known.
- **A run that hit the depth limit can't be retried** (`not_retryable`). Otherwise Retry would be a way around the limit.
- **Once per failed run.** The claim locks the record, and only then reads the run, so it sees a retry that was saved while it waited. The unique index `workflow_ref_retry_of` refuses a second one in any case (`TestTwoRetriesAtOnce`, `TestTheIndexLetsOneRetryIn`).
- **Where it starts:** at the failed step. If the walk that failed there had already saved the step it chose, at that saved step ([ADR-024-E3](../adr/adr-024-e3.md) E3-5).
- **The workflow, its version, the record and the step come from the failed run's row,** read in the caller's tenant. The request only names the failed run.

Details: [outbox-producer.md](../../../architecture/outbox-producer.md#enqueueretrystart-tick-1968).

## Errors

| Error | Meaning |
|---|---|
| `outbox.ErrCascadeTooDeep` | depth past `config.CascadeDepthLimit`; joined with the audit failure if the entry could not be written. A workflow run that hits it fails, since S36 (PR #1529) with the code [`loop_limit`](../workflows/nava-interpreter.md#how-a-run-ends-s36) |
| `cascade.ErrRecordNotFound` | no such record in the transaction's tenant, or no tenant |
| `cascade.ErrNoOrigin` | the record row has no causation |
| `cascade.ErrInvalidKey` | no record or definition in the key; `AuditSuppressed` called with a claimed start |
| `cascade.ErrNotRetryable` | Retry: the run didn't fail, it hit the depth limit, or its failed step, definition or version isn't known |
| `cascade.ErrAlreadyRetried` | Retry: another run already retries this one |
| `cascade.ErrWorkflowOff` | Retry: the workflow is switched off |

The record routes return none of these, because they always write at depth 0. The retry route answers `cascade.ErrRecordNotFound` with 404, and the three Retry errors with 409 `not_retryable`, `already_retried` and `workflow_off`.

## Notes

- The limit's value lives only in `internal/platform/config/config.go`; this
  page does not copy it.

## Links

- The workflow side (outbox, relay, interpreter):
  [workflows section](../workflows/index.md).
- Tables `cascade_start`, `outbox`, `audit_log`:
  [database section](../database/index.md).
- The write this hangs off: [core-write-pipeline](core-write-pipeline.md).
