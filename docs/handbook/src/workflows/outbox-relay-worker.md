---
title: "Outbox, relay and worker: the durable path"
section: workflows
status: delivered
build: production
workflows: [audit.seal, nava.interpreter, date.sweep, run.check]
activities: [nava.workflow_ref.Close]
adrs: [ADR-001, ADR-001-A2, ADR-001-A5, ADR-001-A6, ADR-004, ADR-012, ADR-019, ADR-021, ADR-024, ADR-027]
invariants: [I2, I6, I7, I9]
stories: [S36, S77, S78, S103, S89, S88]
tables: [outbox, workflow_ref, cascade_start, audit_chain_head, date_sweep_head, date_trigger_fired]
packages: [internal/outbox, internal/relay, internal/workerguard, internal/datesweep, cmd/nava-relay, cmd/nava-worker, internal/runcheck]
sources:
  - docs/architecture/outbox-producer.md
  - docs/architecture/outbox-relay.md
  - docs/architecture/worker-guards.md
  - docs/architecture/date-sweep.md
  - internal/outbox/datesweep.go
  - internal/outbox/outbox.go:106,111,288,338
  - internal/outbox/outbox.go:192-196,592-609
  - internal/records/pipeline/eventsink/eventsink.go:128-183
  - internal/records/pipeline/eventsink/eventsink.go:256-293
  - internal/server/api.go:113
  - internal/workflow/recordports/recordports.go:121
  - internal/outbox/outbox.go:175,197-201
  - internal/outbox/outbox.go:205,686
  - internal/outbox/outbox.go:436,456
  - cmd/demo-interpreter/main.go:203,232
  - cmd/demo-outbox/main.go:305,308
  - internal/records/cascade/cascade.go:117
  - internal/audit/seal/seal.go:140
  - internal/onboard/store.go:358-404
  - internal/relay/relay.go:33,35,39
  - internal/relay/relay.go:118,121,124
  - internal/relay/dispatch.go:35
  - internal/relay/dispatch.go:112,159,162,237
  - internal/relay/dispatch.go:282-304
  - internal/relay/dispatch.go:290,306
  - internal/relay/dispatch.go:311-325
  - internal/relay/dispatch.go:395-404
  - internal/relay/dispatch.go:484-496
  - internal/relay/dispatch.go:503-518
  - internal/relay/monitor.go
  - cmd/nava-relay/main.go:52
  - cmd/nava-worker/main.go:56,338-345
  - internal/workerguard/tenant.go:29,34
  - internal/workerguard/guard.go:154-180,191-198,352-366,604
  - internal/workerguard/dedupe.go:13,31
  - internal/workerguard/workflowref.go:35,65-67,172-177
  - internal/workerguard/runclose.go
  - internal/outbox/runcheck.go
tests:
  - TestStartRequest
  - TestSignalRequest
  - TestWorkflowID
  - TestStartAlreadyStartedIsDispatched
  - TestSignalTargetMissingIsDeadWithAlert
  - TestEveryDispatchErrorBacksOffWithACleanCause
  - TestInvalidTargetKeyIsDead
  - TestRecordDataPayloadIsRefusedBeforeDispatch
  - TestDeadlineBacksOff
  - TestBackoffDeadIsCounted
  - TestClaimCountsKilledRows
  - TestClaimTimeoutBehindALock
  - TestRedeliveredStartAfterSettleIsLeaseLost
  - TestCI10_DuplicateDedupeKeyWritesOneRow
  - TestEnqueueStartPathsRefuseBeforeAnyWrite
  - TestSealPathsRefuseBeforeAnyWrite
  - TestPayloadCheckRefusesDirectInsert
  - TestSealInsertMatchesOutbox
  - TestStartGuard
  - TestSignalGuard
  - TestActivityGuard
  - TestContinueAsNewArgsGuard
  - TestAdversarialContinueAsNewInputRewrittenAfterGuard
  - TestAdversarialContinueAsNewHeaderRewrittenAfterGuard
  - TestSignalAppliedOnceAcrossContinueAsNew
  - TestAppliedSignalsWindow
  - TestCompletedWorkflowClosesItsWorkflowRef
  - TestWorkflowRefCloseIsTenantScoped
  - TestWorkflowRefCloseWithWrongHeaderTouchesNothing
  - TestCI17_StartIsZeroAndSignalsFollowTheCounter
  - TestCI17_SaveAndDirectSignalsAreFIFO
  - TestCI17_SignalRightAfterStartIsNotDead
  - TestCI17_SeededRunKeepsItsPendingSignalFirst
  - TestCI17_OldServiceBetweenTwoNewSaves
  - TestCI17_RefOnlyProducerLeavesTheRecordAlone
  - TestCI17_ConcurrentProducersNeverShareANumber
  - TestCI17_LockOrderDoesNotDeadlock
  - TestCI17_RunClosedWhileWaitingIsNotSignalled
  - TestCI17_SignalNumbersAreTheTenantsOwn
  - TestCI16_TwoSignalsFromOneSaveGetDifferentNumbers
  - TestTICK1345RepeatedNumberIsRefused
  - TestCloseWritesTheOutcome
  - TestFirstCloseWins
  - TestEnqueueRunCheck
---

Every Temporal workflow on `main` is started or signalled from one place: an `outbox` row written in the same tenant transaction as the change that caused it (I6). `nava-relay` is the only process that turns a row into a Temporal call, and `nava-worker` runs the workflow behind the `workerguard` interceptor. `nava-core` never starts a workflow; it talks to Temporal only for its readiness probe.

These workflow start kinds are listed in `internal/outbox/outbox.go`. Each has its own entry points, and nothing else may enqueue its start:

| Kind | Start goes through | Registered in | Page |
|---|---|---|---|
| `audit.seal` | `outbox.EnqueueSeal` | production build, runs in the stack | [Audit sealer](audit-seal.md) |
| `nava.interpreter` | `outbox.EnqueueStart`, under a `cascade.Claim`; for a [retry](../system/core-cascades.md#a-start-by-retry-s88) (S88) `outbox.EnqueueRetryStart`, under a `cascade.RetryClaim` | production build, runs in the stack since S11b | [Workflow interpreter](nava-interpreter.md) |
| `date.sweep` | `outbox.EnqueueDateSweep`, under the tenant's locked `date_sweep_head` | production build, runs in the stack since S77; a tenant's first `date.due` publish (S78) books its first run | [Date sweep](date-sweep.md) |
| `run.check` | `outbox.EnqueueRunCheck`, one row per tenant and time slot | production build, runs in the stack since [S89](../stories/s89.md); booked by the first publish or switch-on | [Hourly run check](run-check.md) |

**`date.sweep` rows (S77, ADR-019 D11).** The dedupe key is `date.sweep:<head version>`, so two bookers of one version write one row; `EnqueueAtVersion` and plain `Enqueue` refuse the kind and that key prefix. A row may be available later (`DateSweepDelay`, the sweep interval). Like `audit.seal`, it has no `workflow_ref` row. The relay starts it as `t:<tenant>:date.sweep:<outbox id>`; a run that finds it is not the head's `next_outbox_id` books nothing, so a redelivered or stale start is harmless.

The story branches add three outbox kinds (S21, S22 and S29; not yet on `main`):

| Kind | Written by | What the relay does | Page |
|---|---|---|---|
| `field_index.backfill` | `outbox.EnqueueFieldIndexBackfill`, in the publish that flags a field | SignalWithStart of the tenant's `field_index.coordinator` | [Field-index backfill](field-index-backfill.md) |
| `field_index.remove` | `outbox.EnqueueFieldIndexRemove`, in the publish that unflags a field | the same SignalWithStart, with an `op: remove` item | [Field-index removal](field-index-backfill.md#removal) |
| `schema.backfill` | the publish that adds a default (`outbox.EnqueueSchemaBackfill`), or the rollout migration | StartWorkflow `t:<tenant>:schema.backfill:<def>:<version>` on queue `schema-backfill` | [Schema backfill](schema-backfill.md) |

All three carry UUID values only in the payload (`outbox_payload_check`), so a
version goes in `target_seq` and the dedupe key. The relay takes the tenant
from the outbox row. A field-index payload's `tenant_id` must equal the row's,
and a `schema.backfill` payload may not name a tenant at all; any other row is
marked dead before a Temporal call.

## The path

```mermaid
sequenceDiagram
    autonumber
    participant P as Producer (tenant tx)
    participant DB as PostgreSQL outbox
    participant R as nava-relay
    participant T as Temporal (nava-tq)
    participant W as nava-worker + workerguard
    P->>DB: INSERT outbox row, ON CONFLICT (tenant_id, dedupe_key) DO NOTHING
    Note over P,DB: same transaction as the change, tenant from the locked row
    loop every 500 ms when idle, at once after a claim
        R->>DB: Claim heads, at most 2 rows per tenant, scan cap 200, lease 30 s
        DB-->>R: claimed rows
        alt target_key not kind:uuid, or payload not references only
            R->>DB: MarkDead, no Temporal call
        else dispatch deadline (lease / 2) passed
            R->>DB: Backoff, no Temporal call
        else start row
            R->>T: ExecuteWorkflow id t:{tenant}:{kind}:{outbox id}, REJECT_DUPLICATE, header nava-tenant
        else signal row
            R->>T: SignalWorkflow id from target_key, signal name = kind, arg Delivery
        end
        T-->>R: ok, AlreadyStarted, NotFound or other error
        R->>DB: classify, then MarkDispatched, MarkDead or Backoff (settle timeout 5 s)
    end
    T->>W: workflow task on nava-tq
    W->>W: guard checks nava-tenant header against the workflow id tenant
    W->>T: activities, each with the tenant header, run in InTenantTx
```

## Producers

| Producer | Writes | Through | Source |
|---|---|---|---|
| Record write pipeline `EventSink` (`eventsink.Sink`) | `nava.interpreter` start, one per published definition whose current version's trigger matches the write | `cascade.ClaimStart` claims the start key, then `outbox.EnqueueStart`; a repeat claim enqueues nothing and writes `AuditSuppressed` (A5-4) | `internal/records/pipeline/eventsink/eventsink.go:128-183`, `internal/records/cascade/cascade.go:117`, `internal/outbox/outbox.go:288` |
| Interpreter signals from a record write (`eventsink.Sink`) | `nava.interpreter.signal` to each open run on the record that waits on `record_changed`, never the writing run | `outbox.EnqueueSignal`, numbered by the run's own counter ([Signal numbers](#signal-numbers-s36)) | `internal/records/pipeline/eventsink/eventsink.go:256-293`, `internal/outbox/outbox.go:338` |
| Record write pipeline `EventSink`, date already due (S77) | `nava.interpreter` start for a `date.due` definition whose date the write set and which is already due | `datesweep.Fire`: one `date_trigger_fired` row, then `cascade.ClaimStart` and `outbox.EnqueueStart` | `internal/records/pipeline/eventsink/eventsink.go`, `internal/datesweep/fire.go` |
| Date sweep (`date.sweep.Sweep`, S77) | `nava.interpreter` start for each due record | `datesweep.Fire` with `cascade.ClaimRootStart` (a new origin) | `internal/datesweep/sweep.go` |
| Date sweep (`date.sweep.Book`), the restart route (S77) and the publish of a `date.due` version (S78, `datesweep.EnsureChain`) | the tenant's next `date.sweep` start | `outbox.EnqueueDateSweep`, under the locked head | `internal/datesweep/chain.go`, `internal/datesweep/restart.go` |
| Run check (`run.check.Book`), and a publish or switch-on of any workflow (S89, `runcheck.EnsureChain`) | the tenant's next `run.check` start | `outbox.EnqueueRunCheck`. The dedupe key names the time slot the check is due in (the due time rounded down to the interval), so two bookers with the same interval write one row. A publish books with the default hour; with a worker interval that doesn't divide an hour, it can add one extra check, and that chain ends at its next booking | `internal/runcheck/chain.go`, `internal/outbox/runcheck.go` |
| Sealer A1 (`audit.seal.Reschedule`) | next `audit.seal` start | `outbox.EnqueueSeal` with `WithDelay` (10 s with pending work, else the stored interval, up to 300 s) | `internal/audit/seal/seal.go:140`, `internal/outbox/outbox.go:456` |
| `chain:reseed` | a new `audit.seal` lineage | `outbox.EnqueueReseed`, its own dedupe key | `internal/audit/reseed/reseed.go:72` |
| Onboarding (`nava-onboard`) | the tenant's first `audit.seal` start | a plain `INSERT` with the same column list as `EnqueueSeal` | `internal/onboard/store.go:358-404` |

**Onboarding writes the row directly.** `nava_onboard` has INSERT only, so `outbox.EnqueueSeal`, which locks the head and reads back, is not usable. The row is the same row, written with a plain `INSERT`, no `RETURNING` and no conflict clause. The head insert is the idempotency record: if the head already exists, nothing else is written. `TestSealInsertMatchesOutbox` keeps the column lists equal.

**The production sink is `eventsink.Sink`.** Both pipelines that write records use it: `nava-core`'s (`internal/server/api.go:113`) and the interpreter's `RecordWriter` (`internal/workflow/recordports/recordports.go:121`). So a workflow's own write can start or signal other runs, bounded by I9. `EnqueueStart` and `EnqueueSignal` each write the row's `workflow_cause` row in the same transaction (D-3-29). The interpreter takes a write's causation only from that row, never from its input. Outside production, `cmd/demo-interpreter` and `cmd/demo-outbox` also call `EnqueueStart` (`cmd/demo-interpreter/main.go:232`, `cmd/demo-outbox/main.go:305`). `cmd/demo-interpreter` calls `EnqueueSignal` (`main.go:203`), and `cmd/demo-outbox` calls `EnqueueAtVersion` (`main.go:308`).

## Signal numbers (S36)

[S36](../stories/s36.md) (ADR-012 D11, which amends ADR-001 A.2; TICK-1345, PR #1518). `target_seq` orders the rows of one run. It used to be the record's version. Now each run has its own counter, `workflow_ref.signal_seq`, so a producer that saves no record (the AI steps, S38) can signal a run without touching the ticket.

| Row | `target_seq` |
|---|---|
| A start | 0 |
| A signal from a save | `greatest(signal_seq + 1, record version)`, also written back to `signal_seq` |
| A signal without a save (the ADR-012 D11 rule; no producer or function yet, S38) | `signal_seq + 1` |
| Audit seal, date sweep, run check, field index, schema backfill | their own numbers, unchanged: they have no `workflow_ref` row |

```mermaid
sequenceDiagram
    participant S as Save (tenant tx)
    participant W as workflow_ref row
    participant O as outbox
    participant R as nava-relay
    S->>S: record row locked by the save
    S->>W: UPDATE signal_seq ... WHERE closed_at IS NULL RETURNING
    Note over S,W: the row stays locked until commit, so numbers follow commit order
    S->>O: INSERT signal, target_seq = the number
    R->>O: claims the lowest pending number of the run first
```

- **Lock order:** the record's row, then `workflow_ref` rows in ascending id. Proof: `TestCI17_LockOrderDoesNotDeadlock`.
- **No repeats.** Two signals from one save get different numbers (`TestCI16_TwoSignalsFromOneSaveGetDifferentNumbers`), and the unique index `outbox_interpreter_target_seq` refuses a repeated number for an interpreter run (`TestTICK1345RepeatedNumberIsRefused`).
- **Gaps don't matter.** The relay waits only for lower numbers that are still pending. Its claim rule did not change.
- **A closed run gets no signal.** No open row means `ErrNoOpenWorkflow`; the save goes ahead without one (`TestCI17_RunClosedWhileWaitingIsNotSignalled`).
- **Why the record's version is still in the formula:** during the deploy an old service still numbers signals with the version and leaves the counter alone. `greatest` keeps new numbers above those (`TestCI17_OldServiceBetweenTwoNewSaves`).
- **Runs open at the upgrade** start their counter at the record's version, so a pending old signal still goes first (`TestCI17_SeededRunKeepsItsPendingSignalFirst`).

## Workflow ID and start options

- **Workflow ID** `t:<tenant_id>:<target_key>`, where a start row's `target_key` is `<kind>:<its own outbox id>` (`dispatch.go:484-496`). The relay accepts only a `target_key` of `<kind>:<canonical uuid>` with a kind matching `^[a-z][a-z0-9._-]{0,99}$`, so the ID carries no free text and no PII. Proof: `TestWorkflowID`, `TestInvalidTargetKeyIsDead`.
- **Start options** (`dispatch.go:395-404`): `WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE` and `WorkflowExecutionErrorWhenAlreadyStarted: true`, task queue `relay.TaskQueue`. Proof: `TestStartRequest`.
- **Search attribute** `NavaTenantId` is set from the outbox row's tenant, never from the payload. It is for visibility queries only. The tenant is bound by the workflow ID and the `nava-tenant` header, which the client propagator sets from `workerguard.ContextWithTenant` (`dispatch.go:306`).
- **One queue, `nava-tq`.** `relay.TaskQueue = "nava-tq"` (`internal/relay/dispatch.go:35`) and the worker polls the same queue (`cmd/nava-worker/main.go:56`). It is the only queue on the Temporal Authorizer's allow-list.

## Outcomes (`classify`, `dispatch.go:503-518`)

| Situation | Outcome | Row becomes | Proof |
|---|---|---|---|
| Call succeeded | `dispatched` | dispatched | `TestStartRequest`, `TestSignalRequest` |
| Start returned `WorkflowExecutionAlreadyStarted` | `already_started`, counted as dispatched: a redelivered start starts nothing | dispatched | `TestStartAlreadyStartedIsDispatched` |
| Signal returned `NotFound` (also what Temporal returns for a completed workflow) | `target_missing`, terminal at once, alert metric `outbox_relay_signal_target_missing` | dead | `TestSignalTargetMissingIsDeadWithAlert` |
| Any other error | `backoff`, cause is fixed text plus the gRPC code, never the error message | pending, retried | `TestEveryDispatchErrorBacksOffWithACleanCause` |
| Backoff on a row older than `MaxRedeliveryAge` | `dead` | dead | `TestBackoffDeadIsCounted` |
| A claim takes over a row that was tried before and is older than `MaxRedeliveryAge` | `dead`, without a send (counted since S103) | dead | `TestClaimCountsKilledRows` |

Two cases are settled **without a send** (`dispatch.go:282-293`):

- **Invalid target**: `target_key` or `kind` not in the one form above → `MarkDead` with `relay: target_key is not <kind>:<uuid>`. Proof: `TestInvalidTargetKeyIsDead`.
- **Invalid payload**: the payload is not references only (`outbox.ValidateKindPayload`, CI-7: the pattern rule plus the per-kind key allow-list, AR-041; `dispatch.go:290`), for example a row written around `Enqueue*` → `MarkDead`, alert metric `outbox_relay_payload_refused`. It never reaches Temporal. Proof: `TestRecordDataPayloadIsRefusedBeforeDispatch`; the database check refusing such an insert: `TestPayloadCheckRefusesDirectInsert`.

A row reached after its dispatch deadline is backed off without a call, so a late call can never overtake the successor that took over its lease (`TestDeadlineBacksOff`). A settle that finds its lease taken is `lease_lost` and writes nothing (`TestRedeliveredStartAfterSettleIsLeaseLost`).

## Timing (quoted by hand; checked against the footer sha)

| Value | Code | Source |
|---|---|---|
| Poll interval when a poll claimed nothing | 500 ms | `cmd/nava-relay/main.go:52` |
| Rows claimed per tenant per poll | 2 (`PerTenant`) | `internal/relay/relay.go:33` |
| Pending rows scanned per tenant per poll | 200 (`ScanCap`) | `internal/relay/relay.go:35` |
| Claim limit; a claim that hits it is a poll error (S103) | 10 s | `internal/relay/dispatch.go:162` |
| Lease | 30 s | `internal/relay/relay.go:118` |
| Dispatch deadline | lease / 2 from the start of the poll | `internal/relay/dispatch.go:237` |
| Rows dispatched at once per poll | 8 | `internal/relay/dispatch.go:159` |
| Settle timeout (runs even during shutdown) | 5 s | `internal/relay/dispatch.go:112` |
| Backoff | 1 s, doubled per attempt, capped at 5 min | `internal/relay/relay.go:121,124` |
| Max redelivery age, then dead | 24 h | `internal/relay/relay.go:39` |
| Applied-signal dedupe window in the workflow (must exceed the redelivery age) | 48 h | `internal/workerguard/dedupe.go:13` |

**When Temporal is down,** rows wait and are tried again for up to 24 hours from when they were written; then they are dropped. Since [S103](../stories/s103.md) two people are emailed long before that ([alerts](../operations/observability.md#outage-alerts-s103), [runbook](../../../operator/temporal-outage.md)).

## Idempotency keys

| Step | Key | Where it is enforced | Proof |
|---|---|---|---|
| Producer write | `dedupe_key`, `UNIQUE (tenant_id, dedupe_key)`, insert `ON CONFLICT DO NOTHING` | `internal/outbox/outbox.go:175,197-201` | `TestCI10_DuplicateDedupeKeyWritesOneRow` |
| Start | the workflow ID, with `REJECT_DUPLICATE` | `dispatch.go:395-404` | `TestStartAlreadyStartedIsDispatched` |
| Signal | the outbox ID, carried in `Delivery.OutboxID` and applied once by `AppliedSignals.TryApply` in the workflow (I7) | `internal/workerguard/dedupe.go:31` | `TestSignalAppliedOnceAcrossContinueAsNew`, `TestAppliedSignalsWindow` |
| Activities | each activity is idempotent on its own key; see the workflow pages | | |

## The `workerguard` interceptor

`cmd/nava-worker` installs the guard on the worker, and `relay` builds its client with `workerguard.ConfigureClient`, so the `nava-tenant` header travels with every start, signal and activity.

- **Start**: a missing `nava-tenant` header, or one that differs from the workflow ID's tenant, fails the workflow non-retryably (`guard.go:154-160`). Proof: `TestStartGuard`.
- **Signal**: from another tenant, or with no header, it is dropped and the workflow keeps running (`guard.go:191-198`). Proof: `TestSignalGuard`.
- **Activity**: a missing or different header fails it non-retryably; otherwise the tenant is put on the context for `InTenantTx` (`guard.go:604`). Proof: `TestActivityGuard`.
- **Arguments and results**: every activity, child and continue-as-new argument must be references only (CI-7), and a result that is not fails. Proof: `TestContinueAsNewArgsGuard`.
- **Continue-as-new, checked twice.** `NewContinueAsNewError` checks the header and input when the command is built (`guard.go:352-366`). `ContinueAsNewError` is plain data, so workflow code could change it afterwards; `ExecuteWorkflow` checks it again on the way out, and the input must be one the first check saw (`guard.go:161-178`). Proof: `TestAdversarialContinueAsNewInputRewrittenAfterGuard`, `TestAdversarialContinueAsNewHeaderRewrittenAfterGuard`.
- **`nava.workflow_ref.Close`** (`workflowref.go:35`, registered at `workflowref.go:65-67`): a workflow whose start row has a `workflow_ref` row calls it last. On `main` that is `nava.interpreter`, whose start row's `workflow_ref` is written by `EnqueueStart` (`outbox.go:205`, `insertRefSQL`, executed at `outbox.go:686`). `audit.seal` has no `workflow_ref` row (`outbox.go:436`) and never calls it. It finds its `workflow_ref` row from the workflow ID, never from an argument, runs in `InTenantTx` with the header tenant and keeps the first close, so a retry is a no-op. Since S36 it also writes how the run ended, and the interpreter calls it for a failed or cancelled run too ([how a run ends](nava-interpreter.md#how-a-run-ends-s36), `TestCloseWritesTheOutcome`, `TestFirstCloseWins`). As a workflow's normal last step: start-to-close 30 s, SDK default retries (`workflowref.go:172-177`). Proof: `TestCompletedWorkflowClosesItsWorkflowRef`, `TestWorkflowRefCloseIsTenantScoped`, `TestWorkflowRefCloseWithWrongHeaderTouchesNothing`.

## Versioning

`audit.seal` does not call `workflow.GetVersion`. `nava.interpreter` calls it in one place since S36, only when a run fails ([details](nava-interpreter.md#determinism-continue-as-new-and-versioning)). Every row a producer on `main` writes carries `kind_version` 1 (the seal producers fix it; the demo producers pass 1), and the relay passes `kind_version` to the workflow in `outbox.Delivery`; no workflow branches on it yet. A later code change to the interpreter follows ADR-003. Details and proofs are on each workflow page.
