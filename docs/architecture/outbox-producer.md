# Outbox producer

PLAN-001 T29 (TICK-70), ADR-001 I6, I9 and A.2 "Writing outbox rows".
Package `internal/outbox`. Decisions: `docs/delivery/decision-log.md`,
2026-10-25 "T29 carries the trace context through the outbox".

The producer never writes `records` (PLAN-003 D-3-6, TICK-411): the record
write pipeline's `UPDATE` is the one place `records.version` moves, and a
producer enqueues at the version that write gave the record. A pipeline
`EventSink` calls it, in the write's transaction:

```go
func (s sink) RecordChanged(ctx context.Context, tx pgx.Tx, ev pipeline.Event) error {
    _, err := outbox.EnqueueAtVersion(ctx, tx, outbox.Entry{
        Kind: "ticket.approval", KindVersion: 1, DedupeKey: eventID.String(), RecordID: ev.RecordID,
        Target:    outbox.TargetStart{Kind: "ticket.approval"},
        Causation: ev.Causation,
        Payload:   json.RawMessage(`{"ticket_id":"…"}`),
    }, ev.Version)
    return err
}
```

A start of `nava.interpreter` goes through `cascade.ClaimStart` and
`outbox.EnqueueStart` instead (ADR-001 A5-6). Every start's `target_seq` is 0.

**The start of a retried run** (ADR-024 D9, TICK-1884) is such a row with a
third payload key, `start_step`: one step id. `ValidateKindPayload` accepts it,
so the relay sends the row; it moves the step into `RunInput.Refs`
(`SplitRetryStart`). It has an entry point of its own, and every other `Enqueue`
function refuses the key. No such row may exist before every relay and worker runs this release
([why](workflow-interpreter.md#the-start-of-a-retried-run-adr-024-d9-tick-1884)).

### EnqueueRetryStart (TICK-1968)

`cascade.ClaimRetryStart(ctx, tx, failedRun)`, then
`outbox.EnqueueRetryStart(ctx, tx, claim)`, both in one tenant transaction. Only
`internal/server/workflowrunretry.go`, the route `POST /workflow-runs/{id}:retry`,
may use the claim (`TestClaimRetryStartOnlyInItsRoute`).

```mermaid
flowchart TD
  C["ClaimRetryStart: find the run's record"] -->|no such run in the tenant| X0[ErrRecordNotFound]
  C --> L["lock the record, FOR UPDATE"]
  L --> R["a new statement: read the run, its workflow, a run that retries it"]
  R -->|not failed, loop_limit, or step, definition or version unknown| X1[ErrNotRetryable]
  R -->|the start step has an agent run already| X1
  R -->|what an AI step did is not known| X4[ErrAppliedUnknown]
  R -->|another run retries it| X2[ErrAlreadyRetried]
  R -->|workflow switched off| X3[ErrWorkflowOff]
  R --> K["cascade_start under a new origin, depth 0"]
  K --> E["EnqueueRetryStart: outbox, workflow_ref, workflow_cause"]
  E -->|unique index workflow_ref_retry_of| X2
```

| Value of the new run | Where it comes from |
| --- | --- |
| definition, version, record, chain of starters | the failed run; a chain that is NULL ("not recorded") stays NULL |
| `start_step` and `start_step_id` | the failed step; or, if the failed walk had saved its position, the step it saved (ADR-024-E3 E3-5) |
| `retry_of` | the failed run |
| `write_key_run_id` | the failed run; or, if that was a retry that failed at the step it started at, the failed run's own `write_key_run_id` |
| `ai_applied` | step id to number of applied actions: the failed run's own `ai_applied`, and over it the `applied_count` of its own agent runs; NULL if there is nothing to copy (ADR-012-A3 P16) |
| origin, depth | a new UUIDv7, 0: a person asked for it, so a new loop count begins. The audit entry keeps the old origin |

The read comes after the lock and in a statement of its own, so the second of two
retries sees the first. The failed run's row is not locked: a closed run no longer
changes.

## Seal start rows: EnqueueSeal (PLAN-005 C5, ADR-001 A6.3)

The audit sealer's start row is not tied to a record, so it has its own entry
point, `outbox.EnqueueSeal(ctx, tx, headVersion)`. `EnqueueAtVersion` refuses
a start of `audit.seal`, as it refuses one of `nava.interpreter`.

```mermaid
flowchart TD
  C["caller: SELECT version FROM audit_chain_head FOR UPDATE"] --> S["EnqueueSeal(ctx, tx, version)"]
  S -->|version < 1| X0[ErrInvalidEntry]
  S --> T["tenancy.TenantOf(tx)"]
  T -->|no tenant| X1
  T --> L["SELECT tenant_id, version FROM audit_chain_head<br/>WHERE tenant_id = tx tenant FOR UPDATE"]
  L -->|0 rows: no head, or no tenant| X1[ErrHeadNotFound]
  L -->|other version| X2[ErrVersionMismatch]
  L --> I["INSERT outbox … ON CONFLICT (tenant_id, dedupe_key) DO NOTHING<br/>(RLS WITH CHECK: tenant_id = app.tenant_id)"]
  I -->|inserted| R[return id]
  I -->|conflict| R1[return existing id]
```

| Column | Value |
| --- | --- |
| `tenant_id` | the transaction's tenant (`app.tenant_id`), through the locked head row; never an argument |
| `kind`, `kind_version` | `audit.seal`, 1 |
| `dedupe_key` | `audit.seal:<headVersion>` (`outbox.SealDedupeKey`); every other producer refuses a key with the `audit.seal:` prefix, so only a seal row can hold one |
| `target_key` | `audit.seal:<own id>`; the relay starts it as `t:<tenant>:audit.seal:<id>`, `REJECT_DUPLICATE` |
| `target_seq` | `headVersion`, the head's `version` under the lock |
| `causation_id`, `causation_depth` | the row's own id, 0 |
| `payload` | `{}` |
| `workflow_ref` | none: `workflow_ref.record_id` references `records`, and a seal run is never signalled |

The caller holds the head `FOR UPDATE`; `EnqueueSeal` takes the same lock
again (a no-op when held) before it writes, so no seal row is written without
the head lock in its transaction (`TestEnqueueSealHoldsHeadLock`). The relay
needs no change: it tells a start by `target_key` and builds the workflow id
from `outbox.tenant_id` (`internal/relay` `TestSealStartRowStartsItsOwnRun`).

## What EnqueueAtVersion does, in the caller's transaction

```mermaid
flowchart TD
  A[validate entry, depth ≤ 8] -->|depth 9+| X1[ErrCascadeTooDeep, nothing sent]
  A -->|bad field or payload| X2[ErrInvalidEntry, nothing sent]
  A --> B{dedupe_key already in tenant?}
  B -->|yes| R1[return existing id]
  B -->|no| C["SELECT tenant_id, version FROM records … FOR UPDATE (row lock, no bump)"]
  C -->|0 rows| X3[ErrRecordNotFound]
  C -->|other version| X5[ErrVersionMismatch]
  C --> D{target}
  D -->|start| E["target_key = kind:own id, target_seq = 0"]
  D -->|signal| F["newest open workflow_ref (record, kind), locked"]
  F -->|none| X4[ErrNoOpenWorkflow]
  F --> S["UPDATE workflow_ref SET signal_seq = greatest(signal_seq + 1, version)"]
  S --> G["target_key = kind:start outbox id, target_seq = signal_seq"]
  E --> H["INSERT outbox … ON CONFLICT (tenant_id, dedupe_key) DO NOTHING"]
  G --> H
  H -->|conflict| R1
  H -->|start| I[INSERT workflow_ref]
  H -->|signal| R2[return id]
  I --> R2
```

| Column | Value |
| --- | --- |
| `tenant_id` | the locked `records` row's, which RLS shows only for the transaction's tenant; never an argument |
| `id` | UUIDv7 |
| `kind` | the Temporal name the relay dispatches to: workflow type (start) or signal name (signal) |
| `target_key` | `<workflow kind>:<start row id>`; a start row's ends in its own id |
| `target_seq` | a start: 0. A signal: the run's next `workflow_ref.signal_seq`, at least the record's `version` ([Signal numbers](#signal-numbers)) |
| `causation_id`, `causation_depth` | `Entry.Causation`; NULL origin only at depth 0 |
| `payload` | references only: an object whose keys match `^[a-z][a-z0-9_]{0,31}$` and whose values are canonical UUID strings or arrays of them (`outbox_payload_check`) |
| `trace_context` | the caller span's W3C `traceparent`, or NULL; never `tracestate` or baggage |

## Signal numbers

ADR-012 D11, which amends ADR-001 A.2 (TICK-1345). `workflow_ref.signal_seq`
is the number of the last signal booked for the run.

- **Taking a number:** one `UPDATE … RETURNING signal_seq` on the run's open
  row (`signalSeqSQL`). The row stays locked until the transaction ends, so
  numbers follow commit order. No open row is `ErrNoOpenWorkflow`.
- **Producer with a record** (every one today): `greatest(signal_seq + 1,
  records.version)`. The version part is for the deploy, when an old service
  still numbers signals with the version and leaves the counter alone. It stays
  until D-13-3's condition holds.
- **Producer without a record** (S38's AI producers): `signal_seq + 1`. It locks
  only the `workflow_ref`, so the record keeps its version and a user's save
  gets no 412.
- **Lock order:** the record's row first, then `workflow_ref` rows in ascending
  id. Never the other way round.
- **Gaps are fine:** the relay waits only for lower numbers that are pending.
- **No repeats:** for interpreter runs the unique index
  `outbox_interpreter_target_seq` refuses one
  ([platform-tables.md](../data/platform-tables.md#signal-numbers)).
- **Purge:** a signal to an interpreter run stays until the run took it or closed
  ([platform-tables.md](../data/platform-tables.md#the-saved-position)).
- **Not covered:** audit seal, date sweep, run check, field-index and schema-backfill rows
  have no `workflow_ref` and keep their own numbers.

## Notes

- **Dedupe:** a retry returns the first row's id and writes nothing, before
  it checks the version. A nil error does not mean a row was written.
- **No tenant:** a transaction without one sees no record, so it returns
  `ErrRecordNotFound` and writes nothing.
- **One writer of `records`:** `outbox.Enqueue`, which bumped the version
  itself, is gone (TICK-411). Tests that need a bump outside the pipeline do
  it in the test file and then call `EnqueueAtVersion`. See
  [record-write-pipeline.md](record-write-pipeline.md).
- **Deferred:** the cycle check (`ErrCascadeCycle`) and the audit row for a
  rejected cascade are TICK-88 (PLAN-002), against the record's own causation
  fields.
- **Tests:** `internal/outbox` unit tests, and `outbox_integration_test.go`
  against real PostgreSQL as `nava_app` and `nava_worker`;
  `TestEnqueueTenantIsolation` runs as each. The `TestCI10_` tests are the
  CI-10 cases T29 owns.
