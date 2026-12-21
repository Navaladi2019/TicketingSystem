---
title: "Workflow interpreter (nava.interpreter)"
section: workflows
status: delivered
build: production
workflows: [nava.interpreter]
activities: [nava.interpreter.NextStep, nava.interpreter.ApplyStep, await_tenant_active, nava.workflow_ref.Close]
adrs: [ADR-001, ADR-001-A5, ADR-003, ADR-010, ADR-013-A2, ADR-016, ADR-019]
invariants: [I2, I6, I7, I9]
stories: [S11b, S63, S77, S78, S67]
tables: [outbox, workflow_ref, workflow_cause, workflow_definitions, workflow_definition_versions, cascade_start, date_trigger_fired, records, acl_versions, audit_log]
packages: [internal/workflow/interp, internal/workflow/recordports, internal/workflowdefs, internal/workflow/testdata/histories, cmd/nava-worker]
sources:
  - docs/architecture/workflow-interpreter.md
  - docs/architecture/workflow-definition.md
  - docs/architecture/event-sink.md
  - docs/adr/ADR-003-retiring-recorded-histories.md
  - internal/outbox/outbox.go:105
  - internal/outbox/outbox.go:233
  - internal/workflow/interp/interp.go:38,42-45,51
  - internal/workflow/interp/workflow.go:20
  - internal/workflow/interp/workflow.go:27-42
  - internal/workflow/interp/workflow.go:45-47
  - internal/workflow/interp/workflow.go:52-55
  - internal/workflow/interp/workflow.go:108-173
  - internal/workflow/interp/workflow.go:197-245
  - internal/workflow/interp/workflow.go:258-280
  - internal/workflow/interp/hold.go
  - internal/workerguard/tenantstate.go
  - internal/workerguard/directive.go:41,49,76-77
  - internal/workerguard/dedupe.go:13,31
  - internal/workerguard/workflowref.go:105-110
  - internal/workflow/testdata/retired-histories.json
  - cmd/nava-worker/interp.go:14-20
  - cmd/nava-worker/interp_default.go:19-24
  - cmd/nava-worker/interp_ports.go:29-41
  - cmd/nava-worker/main.go:338-345
  - scripts/ci/workflowcheck.sh:13
  - internal/workflow/interp/activities.go
  - internal/workflow/recordports/policytest.go
  - internal/authz/policyref.go
tests:
  - TestPolicyTest_UnderResolvesAsARecordReadDoes
  - TestNamedPolicyAllows_Under
  - TestProductionBuildWiresTheDatabasePorts
  - TestProductionBuildInterpreterNeedsAPool
  - TestProductionBuildWithWorkflowsOffRegistersNoInterpreter
  - TestProductionBuildLinksNoFakes
  - TestInterptestBuildWiresTheFakes
  - TestInterptestBuildProductionPorts
  - TestInterpreterCrashRealPipelineAppliesOnce
  - TestRegisterInterpreter
  - TestStartInputRefused
  - TestRunRefsRefused
  - TestFixtureV1Branches
  - TestBranchFirstMatchingCaseWins
  - TestSignalAppliedOnce
  - TestSignalAbsentPassesGuard
  - TestSignalWithoutSignalIDDropped
  - TestSignalAppliedOnceAcrossContinueAsNew
  - TestCancelDuringWait
  - TestWaitBoundsMatchTheGuard
  - TestActivityRetryPolicyIsBounded
  - TestPersistentNextStepFaultFailsTheRun
  - TestPersistentApplyStepFaultFailsTheRun
  - TestApplyStepStartToCloseWithinContract
  - TestApplyStepDeliveredTwice
  - TestNextStepIsDeterministic
  - TestNextStepFailureWithheld
  - TestBusinessRejectionFailsTheRun
  - TestKindDefaultFailsWithoutPanic
  - TestCrossTenantIsNotFound
  - TestHistoryHoldsNoDefinitionLiteral
  - TestContinueAsNewResumesAtSameStep
  - TestContinueAsNewWaitsForTheWaitToEnd
  - TestInFlightRunKeepsItsVersion
  - TestPinnedAcrossContinueAsNew
  - TestCompletedWorkflowClosesItsWorkflowRef
  - TestReplayRecordedHistories
  - TestHistorySetRequired
  - TestReplayCatchesNonDeterminism
  - TestHistoriesAppendOnly
  - TestHistoriesHoldReferencesOnly
  - TestRetiredHistoriesManifest
  - TestScanGetVersionCalls
  - TestReplayGetVersionKeepsHistoriesGreen
  - TestNextStepPolicyTest
  - TestNextStepPolicyTestFailsClosed
  - TestNamedPolicyAllows
  - TestPolicyTest_SameNameInTwoTenantsSeesOnlyItsOwn
  - TestPolicyTest_MissingDeniesCountsAndAudits
  - TestPolicyTest_NarrowedPolicyAppliesAtTheNextTest
  - TestPolicyTest_NullPrincipalIsFalse
  - TestPolicyTest_ForeignRecordAndTenantAreRefused
  - TestHoldCompletesOnceAfterReactivation
  - TestHoldActsOnceOnWhatArrivedDuringAWait
  - TestHoldAtApplyStepAndTwice
  - TestAwaitTenantActiveOptions
  - TestCancelEndsTheHold
  - TestFailedStateReadIsRetried
  - TestHeldActivitiesCheckFirst
  - TestEveryActivityIsHeldOrExempt
  - TestTenantStatesStayInTheTenant
  - TestSuspendedTenantsWorkflowIsHeldAndCompletesOnce
---

Registered in the production build and running in the stack since S11b. `interpreterActivities` (`cmd/nava-worker/interp_default.go:19-24`) returns `productionActivities` (`cmd/nava-worker/interp_ports.go:29-41`):

- the definition store is `workflowdefs.Reader`, which reads published versions from `workflow_definition_versions` (P3-41);
- the record reader and writer are `recordports`. The writer writes through the records pipeline as `source=workflow`, with its `TxRunner` on a separate pipeline pool (P3-43);
- `workerguard.WaitTracker` and `workerguard.CauseTracker` keep `workflow_ref.record_changed_signal_id` and the run's newest `workflow_cause` row;
- the policy tester is `recordports.PolicyTester` over `authz.TestPolicyRef` (S32, ADR-010 D9). It answers a `condition` step's named-policy test; see [below](#named-policy-tests).

Every port reaches the database through `workerguard.InTenantTx`. With workflows off (the activity-only worker) it returns nil, and `registerInterpreter` (`cmd/nava-worker/interp.go:14-20`) registers nothing. The `interptest` build still wires file-backed fakes for the S11a demos. With `NAVA_INTERPTEST_PORTS=db` it runs the production ports instead, which the crash case uses. Proof: `TestProductionBuildWiresTheDatabasePorts`, `TestProductionBuildInterpreterNeedsAPool`, `TestProductionBuildWithWorkflowsOffRegistersNoInterpreter`, `TestProductionBuildLinksNoFakes`, `TestInterptestBuildWiresTheFakes`, `TestInterptestBuildProductionPorts`, `TestInterpreterCrashRealPipelineAppliesOnce`.

A tenant admin publishes a definition with `publishWorkflowDefinitionVersion`. A record write then starts it through the pipeline's `EventSink` (`internal/records/pipeline/eventsink`, P3-42): see [the durable path](outbox-relay-worker.md#producers). The worker pools are sized in [benchmarks](../benchmarks/index.md) ("Worker pipeline pool").

## Trigger

A start row of kind `nava.interpreter` (`internal/outbox/outbox.go:105`), written only by `outbox.EnqueueStart` under a claimed `cascade.Claim` (ADR-001 A5-6). In production there are two producers: the records pipeline's `EventSink` and, for dates that come due, the [date sweep](date-sweep.md). The sink enqueues a start on a write whose entity type and operation match the trigger (`record.created` or `record.updated`) of a published definition's current version. The claim is a `cascade_start` row keyed on the record, the definition and the causation origin, so a cascade cycle starts nothing (I9). The relay starts it as `t:<tenant>:nava.interpreter:<outbox id>`.

**Since [S77](../stories/s77.md) (ADR-019 D10, D11); publishable since [S78](../stories/s78.md).** Two more things decide whether a start is queued; the start row itself is unchanged:

- **`when`.** A `record.created` or `record.updated` trigger may carry a condition. The sink tests it on the record's values **after** the write (defaults applied, not masked). False starts nothing and audits nothing. It is not edge-triggered: every write that leaves it true starts one more run (ruling C4, `TestP1903_WhenOnRecordTriggers`).
- **`date.due`.** A save that creates the record, or changes the trigger's date, starts the run at once when date + offset is already today or earlier in the tenant's zone. It goes through `datesweep.Fire`, which writes one `date_trigger_fired` row per (record, definition, date) and then claims with `cascade.ClaimStart`, so the start keeps the write's cause (`TestP1903_SaveStartKeepsTheWritersCause`). A date that already fired never fires again, even after the offset changes (ruling C3). Dates that come due later are started by the hourly [date sweep](date-sweep.md), with `cascade.ClaimRootStart` (a new origin).
- On `date.due`, a false `when` is final for that date ([example](date-sweep.md#a-false-condition-is-final-for-that-date)). How to publish, the trial run and the refusals: [Date sweep](date-sweep.md#publish-one). A stored trigger the code can't read, or an unknown tenant time zone, rolls the write back (`TestP1903_UnreadableStoredTriggerFailsTheWrite`).

The input is `workerguard.RunInput`: the relay's `outbox.Delivery` with payload `{definition_version_id, record_id}` and nothing else (`workflow.go:52-55`). The definition version is pinned at start; the workflow never reads "latest". Any other payload is a non-retryable `RejectInput` (`TestStartInputRefused`).

## Sequence

```mermaid
sequenceDiagram
    autonumber
    participant R as nava-relay
    participant T as Temporal (nava-tq)
    participant W as nava.interpreter
    participant N as NextStep activity
    participant A as ApplyStep activity
    participant C as nava.workflow_ref.Close
    R->>T: start t:{tenant}:nava.interpreter:{outbox id}
    T->>W: run, guard checks nava-tenant header
    loop each step
        W->>N: StepRef (version id, record id, step, signal?)
        N-->>W: Directive (timer, wait_signal, update_record or end)
        opt server suggests continue-as-new
            W->>T: continue-as-new with step, applied signals, pending deliveries
        end
        alt timer
            W->>W: timer of WaitSeconds, 1 s to 30 days
        else wait_signal
            R->>T: signal nava.interpreter.signal, arg Delivery with outbox id
            T->>W: delivery, dropped if from another tenant
            W->>W: apply once per outbox id, else OnTimeout when the timer fires
        else update_record
            W->>A: StepRef
            A-->>W: ok or non-retryable rejection
        else end
            W->>C: close workflow_ref, start-to-close 30 s
            W-->>T: complete
        end
    end
```

## Activities, timeouts and retries (quoted by hand; checked against the footer sha)

| Activity | Registered name | Start-to-close | Retry policy | Source |
|---|---|---|---|---|
| `NextStep` | `nava.interpreter.NextStep` | 10 s | `ActivityRetryPolicy()`: initial 1 s, coefficient 2, max interval 1 min, 10 attempts | `workflow.go:20`, `workflow.go:27-42` |
| `ApplyStep` | `nava.interpreter.ApplyStep` | 10 s | same | same |
| `AwaitTenantActive` | `await_tenant_active` | 10 s | initial 1 s, coefficient 2, max interval 5 min, 2^30 attempts: no practical end | `hold.go` |
| `CloseWorkflowRef` | `nava.workflow_ref.Close` | 30 s | SDK default | `internal/workerguard/workflowref.go:105-110` |

- The 10 s cap is the P3-24 contract: an attempt on a dead worker is retried only when it expires, so it sets how fast a crash recovers. Proof: `TestApplyStepStartToCloseWithinContract`.
- The SDK default retries forever; the explicit policy fails the run after about four minutes of backoff. Proof: `TestActivityRetryPolicyIsBounded`, `TestPersistentNextStepFaultFailsTheRun`, `TestPersistentApplyStepFaultFailsTheRun`.
- Wait bounds of a timer or `wait_signal`: 1 s to 30 days (`internal/workerguard/directive.go:76-77`). Proof: `TestWaitBoundsMatchTheGuard`.

`NextStep` is the one activity whose result the guard lets carry a `workerguard.Directive`, and `nava.interpreter` the one workflow that may receive one (`directive.go:41,49`).

## Named-policy tests

A `condition` step with `policy`, `who` and `op` (S32) is evaluated inside `NextStep`, never in workflow code (I6). `NextStep` calls the `PolicyTester` port; with none wired the test is false, so it fails closed (`TestNextStepPolicyTestFailsClosed`).

`recordports.PolicyTester.Test` opens one tenant transaction, first reads the calling run's `workflow_ref` row and refuses the call as forbidden unless its stored `tenant_id` is the verified tenant, then calls `authz.TestPolicyRef` in that transaction. Everything is read there: the record, the entity type's **current** `acl_versions` row, the principal and its groups, the shares, and, when needed, the `under` inputs (`authz.ResolveUnder`, as a record read does; S31, TICK-1114): the record's unit and its ancestors, and the principal's org units for a `caller` condition. They are read when **any** policy of the type, read or write, has an `under` condition that survives folding for this principal, so a failed read caused by another policy also fails the test. The definition version stays pinned, but the policy does not: a policy narrowed after the run started applies at the next test (`TestPolicyTest_NarrowedPolicyAppliesAtTheNextTest`).

| Case | Result | Proof |
|---|---|---|
| Policy grants `op` to the record's `who` (judged by that policy alone) | `then` | `TestNextStepPolicyTest`, `TestNamedPolicyAllows` |
| Policy does not grant it, or is voided (counted by `authz_policy_invalid_total`) | `else` | `TestNamedPolicyAllows` |
| The policy has an `under` condition | answered as a record read answers it, `not under` included; a failed read is an error that Temporal retries for about four minutes (from code: `internal/authz/policyref.go`) | `TestPolicyTest_UnderResolvesAsARecordReadDoes`, `TestNamedPolicyAllows_Under` (the answers) |
| `who` column NULL, or not a live principal of the tenant | `else` | `TestPolicyTest_NullPrincipalIsFalse` |
| The record's type is not `policy.entity_type`, or the type has no policy of that name | `else`; warning log, `authz_policy_ref_missing_total{entity_type}` + 1, audit `policy_ref_refused` in the same transaction | `TestPolicyTest_MissingDeniesCountsAndAudits` |
| Same type key and name in another tenant | never seen; only the run's tenant's rows | `TestPolicyTest_SameNameInTwoTenantsSeesOnlyItsOwn` |
| Another tenant's record, or no `workflow_ref` of the tenant | not found / forbidden, non-retryable | `TestPolicyTest_ForeignRecordAndTenantAreRefused` |

If the audit write fails, the attempt fails and is retried. The test commits its own transaction, so if a later part of the same `NextStep` fails and Temporal retries it, a missing reference is audited and counted again (accepted). The publish-time check that `policy.entity_type` is the trigger entity is in `workflowdefs` (`422 entity_type_mismatch`).

## Signals and idempotency

- **Start**: the workflow ID with `REJECT_DUPLICATE`; the start row's ID is the claim's outbox ID, so one claim is one start.
- **Signals**: one signal name, `nava.interpreter.signal` (`interp.go:51`). Its argument is the relay's `Delivery`, payload `{"signal": <signal id>}`. A delivery is applied only if it is the signal the current step awaits and its **outbox ID** is new (`AppliedSignals.TryApply`, `workflow.go:206,240`, I7); others are dropped. The applied set covers 48 h, longer than the relay's 24 h redelivery age. Proof: `TestSignalAppliedOnce`, `TestSignalWithoutSignalIDDropped`, `TestSignalAppliedOnceAcrossContinueAsNew`.
- **`ApplyStep`**: delivered twice, it writes once. Proof: `TestApplyStepDeliveredTwice`.
- **`workflow_ref` close**: keeps the first `closed_at`, so a retry is a no-op. Proof: `TestCompletedWorkflowClosesItsWorkflowRef`.

## Failure handling

| Failure | Result | Proof |
|---|---|---|
| Start input or carried refs malformed | non-retryable `RejectInput`, run fails | `TestStartInputRefused`, `TestRunRefsRefused` |
| Business rejection (validation, illegal transition, forbidden) or missing version, record or step | non-retryable `workerguard.Rejected` with fixed text, run fails | `TestBusinessRejectionFailsTheRun` |
| A `set` of an assignment group that was removed, or that belongs to another tenant (`pipeline.ErrAssignmentGroupRemoved`) | a validation rejection (`recordports.mapError`, ADR-013-A2 A2-5, S76): one attempt, run fails, record unchanged. Before S76 it was retried for about four minutes | `TestMapError`, `TestWorkflowWriter_RemovedOrForeignGroupIsValidation` |
| The tenant is suspended (S63) | not a failure: the run is [held](#a-suspended-tenants-run-is-held-s63) | `TestHoldCompletesOnceAfterReactivation` |
| The tenant's state can't be read | retried like any other error; the step never runs unchecked | `TestFailedStateReadIsRetried` |
| Directive of an unknown kind or with a missing edge | non-retryable `RejectDirective`, never a panic (AR-042) | `TestKindDefaultFailsWithoutPanic` |
| Any other activity error | retried by the policy above; the guard withholds its text as `nava.Opaque` | `TestNextStepFailureWithheld` |
| Cancelled during a wait | the wait ends with the cancellation | `TestCancelDuringWait` |

## A suspended tenant's run is held (S63)

[S63](../stories/s63.md), [ADR-016](../adr/adr-016.md) D6
(TICK-1490, `internal/workflow/interp/hold.go`). An operator suspends a tenant
with [S67](../stories/s67.md)'s route.
`TestHeldWorkflowResumesAfterReactivationThroughTheRoute` runs a workflow
through a suspension and a reactivation made that way.

```mermaid
sequenceDiagram
    participant W as nava.interpreter
    participant S as NextStep or ApplyStep
    participant T as await_tenant_active
    W->>S: step, input X
    S-->>W: tenant_suspended, nothing written
    W->>T: wait
    Note over T: checks at once, then after 1 s, 2 s, 4 s and so on, up to every 5 minutes
    T-->>W: tenant is active again
    W->>S: the same step, input X
```

In short: a held run pauses before its next step, and goes on at most about
5 minutes after the tenant is active again.

- **The check comes first.** `NextStep` and `ApplyStep` read their own tenant's
  state before anything else. A step that had already passed the check finishes.
- **Each step still writes once.** A refused step wrote nothing, and the same
  step is run again with the same input.
- **Timers keep running.** A signal that arrives during the hold is acted on
  once, afterwards. A wait whose time ran out meanwhile counts as timed out.
- **No limit.** A run can be held for as long as the suspension lasts, and
  again after a second one. Cancelling the workflow ends the wait.
- **What else runs.** Every activity the worker registers is declared held or
  exempt in `interp.ActivityHolds`; a missing one fails
  `TestEveryActivityIsHeldOrExempt`. Only the two step activities are held.
  Audit sealing, the date sweep, and the field-index and schema-backfill jobs
  go on. A run that reaches its end still closes its `workflow_ref`, and a run
  the date sweep starts is held at its first step.
- **In the metrics and logs.** A hold is marked as expected ("benign" in
  Temporal's SDK), so it is not counted as a failed activity and is logged at
  debug level only.
- **Upgrade every worker before anyone can suspend.** An older worker runs a
  suspended tenant's steps. If it picks up a run whose step a new worker has
  just refused, it fails that run for good, and reactivating the tenant does not
  bring it back. It can't replay a run that is already waiting. That is why the
  suspend route (S67) ships [one release later](../operations/finish-stuck-setups.md).

## Tenant scoping

The tenant is never in the input. Activities read it from the guard-verified header and load the version and record in that tenant's transaction, so another tenant's version or record is "not found". The history holds IDs only, never a definition or record value. Proof: `TestCrossTenantIsNotFound`, `TestHistoryHoldsNoDefinitionLiteral`, `TestSignalAbsentPassesGuard`.

## Determinism, continue-as-new and versioning

- **Continue-as-new**: when `GetContinueAsNewSuggested()` is true, only between steps, after `NextStep` returns and before the wait starts (`workflow.go:141`). The new run carries the step, its cause, the applied-signal set and every delivery not yet acted on (`workflow.go:258-280`); the guard checks that input twice (see [the durable path](outbox-relay-worker.md#the-workerguard-interceptor)). Proof: `TestContinueAsNewResumesAtSameStep`, `TestContinueAsNewWaitsForTheWaitToEnd`, `TestPinnedAcrossContinueAsNew`.
- **Version pinning**: a run keeps the definition version it started with, across continue-as-new. Proof: `TestInFlightRunKeepsItsVersion`.
- **Replay**: `TestReplayRecordedHistories` replays every committed history in `internal/workflow/testdata/histories/` (`continue-as-new.run1.json` to `run5.json`, `else-default.json`, `held.json`, `signal.json`, `timeout.json`). `TestHistorySetRequired` requires the set, `TestHistoriesAppendOnly` forbids editing or deleting one on `main`, `TestHistoriesHoldReferencesOnly` checks they carry no record data, and `TestReplayCatchesNonDeterminism` proves the gate fails on a changed command sequence. `NextStep` itself is deterministic for the same input (`TestNextStepIsDeterministic`).
- **`workflowcheck`** runs on `./internal/workflow/...` (`scripts/ci/workflowcheck.sh:13`).
- **The hold needs no `GetVersion`.** No history recorded before it can contain the `tenant_suspended` failure that leads to the new branch, so older runs replay unchanged.
- **No `GetVersion` today.** No non-test file calls `workflow.GetVersion`, and the retired-histories manifest is empty (`internal/workflow/testdata/retired-histories.json`). Start rows carry `kind_version` 1 in the `Delivery`, and the workflow does not branch on it. When a code change needs `GetVersion`, ADR-003 governs it: an old arm is retired only by raising `minSupported`, and the call is never deleted. The tooling is ready: `TestScanGetVersionCalls`, `TestRetiredHistoriesManifest`, `TestReplayGetVersionKeepsHistoriesGreen`.
