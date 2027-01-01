---
title: "Workflow interpreter (nava.interpreter)"
section: workflows
status: delivered
build: production
workflows: [nava.interpreter]
activities: [nava.interpreter.NextStep, nava.interpreter.ApplyStep, nava.interpreter.StartAgent, nava.interpreter.AgentOutcome, nava.interpreter.EndAgent, await_tenant_active, nava.workflow_ref.Close]
adrs: [ADR-001, ADR-001-A5, ADR-003, ADR-010, ADR-012, ADR-013-A2, ADR-016, ADR-019, ADR-021, ADR-021-E1, ADR-024, ADR-024-E2]
invariants: [I2, I6, I7, I9]
stories: [S11b, S36, S63, S77, S78, S67, S90, S89, S88]
tables: [outbox, workflow_ref, workflow_cause, workflow_definitions, workflow_definition_versions, cascade_start, date_trigger_fired, records, record_write_keys, acl_versions, audit_log, workflow_walk_log]
packages: [internal/workflow/interp, internal/workflow/steptype, internal/workflow/steptype/registry, internal/workflow/recordports, internal/workflowdefs, internal/workflow/testdata/histories, cmd/nava-worker]
sources:
  - docs/architecture/workflow-interpreter.md
  - docs/architecture/workflow-definition.md
  - docs/architecture/event-sink.md
  - docs/adr/ADR-003-retiring-recorded-histories.md
  - internal/outbox/outbox.go:106
  - internal/outbox/outbox.go:288
  - internal/workflow/interp/interp.go:43,47-50,56
  - internal/workflow/interp/workflow.go:20
  - internal/workflow/interp/workflow.go:27-42
  - internal/workflow/interp/workflow.go:45-47
  - internal/workflow/interp/workflow.go:52-55
  - internal/workflow/interp/workflow.go:113-159
  - internal/workflow/interp/workflow.go:163-243
  - internal/workflow/interp/workflow.go:270-322
  - internal/workflow/interp/workflow.go:342-364
  - internal/workflow/interp/hold.go
  - internal/workerguard/tenantstate.go
  - internal/workerguard/directive.go:43,51,81-82
  - internal/workerguard/dedupe.go:13,31
  - internal/workerguard/workflowref.go:179-184
  - internal/workerguard/cause.go
  - internal/workerguard/runclose.go
  - internal/workerguard/position.go
  - internal/workflow/testdata/retired-histories.json
  - cmd/nava-worker/interp.go:14-20
  - cmd/nava-worker/interp_default.go:20-25
  - cmd/nava-worker/interp_ports.go:35-52
  - cmd/nava-worker/main.go:336-343
  - scripts/ci/workflowcheck.sh:13
  - internal/workflow/interp/activities.go
  - internal/workflow/steptype/steptype.go
  - internal/workflow/steptype/registry/registry.go
  - internal/workflow/recordports/recordports.go
  - internal/records/pipeline/wayout.go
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
  - TestRefusedApplyStepClosesTheRun
  - TestFailedNextStepClosesTheRun
  - TestBadInputClosesTheRun
  - TestTimedOutStepClosesTheRunAsTimeout
  - TestCancelledHoldCloses
  - TestContinueAsNewDoesNotClose
  - TestRunFailsWithItsOwnErrorWhenTheCloseFailsToo
  - TestFailedCloseAtTheEndIsNotAFailedRun
  - TestCloseWritesTheOutcome
  - TestFirstCloseWins
  - TestCloseCodesAreFixed
  - TestApplyStepWritesNothingOnceItsRunIsClosed
  - TestCloseWaitsForAWriteThatCameFirst
  - TestSavedStepRepeatsAfterItsRunClosed
  - TestPosition_AfterEachStep
  - TestPosition_WaitEnd
  - TestPosition_SignalTaken
  - TestPosition_CountsEverySignalTaken
  - TestPosition_ClosedRun
  - TestPosition_IsTenantScoped
  - TestPosition_DefinitionOfARunFromBefore
  - TestPosition_ClearedAfterARollback
  - TestCI12_ContinueAsNewKeepsThePosition
  - TestCI11_FenceCases
  - TestCI11_LateAttemptCannotMoveThePositionBack
  - TestCI11_ARunWhoseSavesAreRefusedFailsWithItsOwnCode
  - TestFailedHistoriesNeedTheirGetVersion
  - TestReplayAcceptanceHistories
  - TestEveryStepTypeIsComplete
  - TestAnUnlistedReadFindsNothing
  - TestStepTypesAreDeterministic
  - TestStepTypesAndInterpReachRecordsThroughPortsOnly
  - TestStepTypesReachNoDatabaseThroughAnotherPackage
  - TestApplyGoesWhereTheWriteWent
  - TestApplyStoresTheWayOutWithTheKey
  - TestApplyDoesNotGoOnAfterOtherFailures
  - TestTwoAttemptsTakeOneWayOut
  - TestRefusalOfAnOldVersionIsNotStored
  - TestRefusedStepStoresNothingOnceItsRunIsClosed
  - TestNoWriteRowsAreTheirTenantsOwn
  - TestAPublishedVersionWithOnRejectedRuns
  - TestRetryStartRequest
  - TestRetryStartWithABadStepIsDead
  - TestNormalStartInputIsUnchanged
  - TestEnqueueStartRefusesARetryStart
  - TestRetryAfterASavedWriteWritesNothing
  - TestRetryAfterAnUnsavedWrite
  - TestRetryOfARetryWritesOnce
  - TestRetryStartsAtEachStepType
  - TestRetryAtAnUnknownStepFails
  - TestLateAttemptOfTheFailedRun
  - TestLateAttemptAndRetryAtOnce
  - TestRetryAfterALongSuspension
  - TestRetryCannotBorrowAnotherTenantsKey
  - TestStepOfARunWithoutARowIsRefused
  - TestWorkflowSwitchedOffStillLoadsForAnOpenRun
  - TestWalkLog_WhenARowIsWritten
  - TestWalkLog_ARefusedSaveLogsNothing
  - TestTICK1946_StartersOfAChainOfRuns
  - TestTICK1946_StartersThatAreNotKnown
  - TestCancelDuringTheLastCloseCompletes
  - TestARetryFromBookingToEnd
---

Registered in the production build and running in the stack since S11b. `interpreterActivities` (`cmd/nava-worker/interp_default.go:20-25`) returns `productionActivities` (`cmd/nava-worker/interp_ports.go:35-52`):

- the definition store is `workflowdefs.Reader`, which reads published versions from `workflow_definition_versions` (P3-41);
- the record reader and writer are `recordports`. The writer writes through the records pipeline as `source=workflow`, with its `TxRunner` on a separate pipeline pool (P3-43);
- `workerguard.WaitTracker` saves the run's [position](#the-saved-position-s36), with `workflow_ref.record_changed_signal_id`, and `workerguard.CauseTracker` reads the run's newest `workflow_cause` row;
- the policy tester is `recordports.PolicyTester` over `authz.TestPolicyRef` (S32, ADR-010 D9). It answers a `condition` step's named-policy test; see [below](#named-policy-tests).

Every port reaches the database through `workerguard.InTenantTx`. With workflows off (the activity-only worker) it returns nil, and `registerInterpreter` (`cmd/nava-worker/interp.go:14-20`) registers nothing. The `interptest` build still wires file-backed fakes for the S11a demos. With `NAVA_INTERPTEST_PORTS=db` it runs the production ports instead, which the crash case uses. Proof: `TestProductionBuildWiresTheDatabasePorts`, `TestProductionBuildInterpreterNeedsAPool`, `TestProductionBuildWithWorkflowsOffRegistersNoInterpreter`, `TestProductionBuildLinksNoFakes`, `TestInterptestBuildWiresTheFakes`, `TestInterptestBuildProductionPorts`, `TestInterpreterCrashRealPipelineAppliesOnce`.

A tenant admin publishes a definition with `publishWorkflowDefinitionVersion` or, since [S90](../stories/s90.md), from a saved draft with `publishWorkflowDefinitionDraft`. A record write then starts it through the pipeline's `EventSink` (`internal/records/pipeline/eventsink`, P3-42): see [the durable path](outbox-relay-worker.md#producers). The worker pools are sized in [benchmarks](../benchmarks/index.md) ("Worker pipeline pool").

## Trigger

A start row of kind `nava.interpreter` (`internal/outbox/outbox.go:106`), written only by `outbox.EnqueueStart` under a claimed `cascade.Claim` (ADR-001 A5-6). In production there are two producers: the records pipeline's `EventSink` and, for dates that come due, the [date sweep](date-sweep.md). The sink enqueues a start on a write whose entity type and operation match the trigger (`record.created` or `record.updated`) of a published definition's current version, if the workflow is on (S90). Switching a workflow off changes nothing for its open runs (`TestWorkflowSwitchedOffStillLoadsForAnOpenRun`). The claim is a `cascade_start` row keyed on the record, the definition and the causation origin, so a cascade cycle starts nothing (I9). The relay starts it as `t:<tenant>:nava.interpreter:<outbox id>`.

**Since [S77](../stories/s77.md) (ADR-019 D10, D11); publishable since [S78](../stories/s78.md).** Two more things decide whether a start is queued; the start row itself is unchanged:

- **`when`.** A `record.created` or `record.updated` trigger may carry a condition. The sink tests it on the record's values **after** the write (defaults applied, not masked). False starts nothing and audits nothing. It is not edge-triggered: every write that leaves it true starts one more run (ruling C4, `TestP1903_WhenOnRecordTriggers`).
- **`date.due`.** A save that creates the record, or changes the trigger's date, starts the run at once when date + offset is already today or earlier in the tenant's zone. It goes through `datesweep.Fire`, which writes one `date_trigger_fired` row per (record, definition, date) and then claims with `cascade.ClaimStart`, so the start keeps the write's cause (`TestP1903_SaveStartKeepsTheWritersCause`). A date that already fired never fires again, even after the offset changes (ruling C3). Dates that come due later are started by the hourly [date sweep](date-sweep.md), with `cascade.ClaimRootStart` (a new origin).
- On `date.due`, a false `when` is final for that date ([example](date-sweep.md#a-false-condition-is-final-for-that-date)). How to publish, the trial run and the refusals: [Date sweep](date-sweep.md#publish-one). A stored trigger the code can't read, or an unknown tenant time zone, rolls the write back (`TestP1903_UnreadableStoredTriggerFailsTheWrite`).

The input is `workerguard.RunInput`: the relay's `outbox.Delivery` with payload `{definition_version_id, record_id}` and nothing else (`workflow.go:52-55`). The definition version is pinned at start; the workflow never reads "latest". Any other payload is a non-retryable `RejectInput` (`TestStartInputRefused`). The start of a [retried run](#the-start-of-a-retried-run-s90) also carries the step to begin at, in `RunInput.Refs`.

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
    participant D as workflow_ref row
    R->>T: start t:{tenant}:nava.interpreter:{outbox id}
    T->>W: run, guard checks nava-tenant header
    loop each step
        W->>N: StepRef (version id, record id, step, signal?)
        N->>D: save the position, unless a later attempt did (S36)
        N-->>W: Directive (timer, wait_signal, update_record, apply or end)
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
            A->>D: is this run still open? (S36)
            A-->>W: ok or non-retryable rejection
        else apply, an update_record with on_rejected (S90)
            W->>A: StepRef
            A->>D: is this run still open?
            A-->>W: the next step and the way out taken
        else end
            W->>C: close as completed, start-to-close 30 s
            W-->>T: complete
        end
    end
    opt the run fails or is cancelled (S36)
        W->>C: close with step, code and version
        W-->>T: fail with its own error
    end
```

## Activities, timeouts and retries (quoted by hand; checked against the footer sha)

| Activity | Registered name | Start-to-close | Retry policy | Source |
|---|---|---|---|---|
| `NextStep` | `nava.interpreter.NextStep` | 10 s | `ActivityRetryPolicy()`: initial 1 s, coefficient 2, max interval 1 min, 10 attempts | `workflow.go:20`, `workflow.go:27-42` |
| `ApplyStep` | `nava.interpreter.ApplyStep` | 10 s | same | same |
| `StartAgent`, `AgentOutcome`, `EndAgent`, for an AI step | `nava.interpreter.StartAgent` and so on | 10 s | same | `agentstep.go` |
| `AwaitTenantActive` | `await_tenant_active` | 10 s | initial 1 s, coefficient 2, max interval 5 min, 2^30 attempts: no practical end | `hold.go` |
| `CloseWorkflowRef`, at the end step | `nava.workflow_ref.Close` | 30 s | SDK default | `internal/workerguard/workflowref.go:179-184` |
| `CloseWorkflowRef`, for a failed or cancelled run (S36) | same | 10 s | `ActivityRetryPolicy()`, on a disconnected context | `workflow.go:144-159` |

- The 10 s cap is the P3-24 contract: an attempt on a dead worker is retried only when it expires, so it sets how fast a crash recovers. Proof: `TestApplyStepStartToCloseWithinContract`.
- The SDK default retries forever; the explicit policy fails the run after about four minutes of backoff. Proof: `TestActivityRetryPolicyIsBounded`, `TestPersistentNextStepFaultFailsTheRun`, `TestPersistentApplyStepFaultFailsTheRun`.
- Wait bounds of a timer or `wait_signal`: 1 s to 30 days (`internal/workerguard/directive.go:81-82`). Proof: `TestWaitBoundsMatchTheGuard`.

`NextStep` is the one activity whose result the guard lets carry a `workerguard.Directive`, and `nava.interpreter` the one workflow that may receive one (`directive.go:43,51`).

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
- **Signals**: one signal name, `nava.interpreter.signal` (`interp.go:56`). Its argument is the relay's `Delivery`, payload `{"signal": <signal id>}`. A delivery is applied only if it is the signal the current step awaits and its **outbox ID** is new (`AppliedSignals.TryApply`, `workflow.go:280,317`, I7); others are dropped. The applied set covers 48 h, longer than the relay's 24 h redelivery age. Proof: `TestSignalAppliedOnce`, `TestSignalWithoutSignalIDDropped`, `TestSignalAppliedOnceAcrossContinueAsNew`.
- **`ApplyStep`**: delivered twice, it writes once. Proof: `TestApplyStepDeliveredTwice`. For a step with `on_rejected`, both deliveries also [take the same way out](#a-refused-change-that-goes-on-s90).
- **Order**: signals of one run arrive in the order of `target_seq`, taken from the run's own counter ([Signal numbers](outbox-relay-worker.md#signal-numbers-s36)).
- **`workflow_ref` close**: keeps the first close, so a retry is a no-op. Proof: `TestCompletedWorkflowClosesItsWorkflowRef`, `TestFirstCloseWins`.

## Failure handling

Since S36 every failure below also closes the run's row, with a code: see [How a run ends](#how-a-run-ends-s36).

| Failure | Result | Proof |
|---|---|---|
| Start input or carried refs malformed | non-retryable `RejectInput`, run fails | `TestStartInputRefused`, `TestRunRefsRefused` |
| Business rejection (validation, illegal transition, forbidden) or missing version, record or step. A step with `on_rejected` [goes on instead](#a-refused-change-that-goes-on-s90) for the refusals listed there | non-retryable `workerguard.Rejected` with fixed text, run fails | `TestBusinessRejectionFailsTheRun` |
| A `set` of an assignment group that was removed, or that belongs to another tenant (`pipeline.ErrAssignmentGroupRemoved`) | a validation rejection (`recordports.mapError`, ADR-013-A2 A2-5, S76): one attempt, run fails, record unchanged. Before S76 it was retried for about four minutes | `TestMapError`, `TestWorkflowWriter_RemovedOrForeignGroupIsValidation` |
| The tenant is suspended (S63) | not a failure: the run is [held](#a-suspended-tenants-run-is-held-s63) | `TestHoldCompletesOnceAfterReactivation` |
| The tenant's state can't be read | retried like any other error; the step never runs unchecked | `TestFailedStateReadIsRetried` |
| The write is one step too deep in a cascade (I9) | non-retryable, code `loop_limit` since S36 (before: `forbidden`) | `TestMapError` |
| The run was closed or purged before the step wrote (S36) | non-retryable `run_closed`, nothing written | `TestApplyStepWritesNothingOnceItsRunIsClosed` |
| A later attempt already saved the position (S36) | this attempt changes nothing and is retried; if every attempt is refused, the run fails with `position_refused` | `TestCI11_ARunWhoseSavesAreRefusedFailsWithItsOwnCode` |
| Directive of an unknown kind or with a missing edge | non-retryable `RejectDirective`, never a panic (AR-042) | `TestKindDefaultFailsWithoutPanic` |
| Any other activity error | retried by the policy above; the guard withholds its text as `nava.Opaque` | `TestNextStepFailureWithheld` |
| Cancelled during a wait | the wait ends with the cancellation | `TestCancelDuringWait` |

## How a run ends (S36)

[S36](../stories/s36.md) ([ADR-024](../adr/adr-024.md) D7, [ADR-021-E1](../adr/adr-021-e1.md) E1-4; TICK-1676, PR #1529). Before S36 a failed run left its `workflow_ref` row open and looked as if it were still running.

| The run | `outcome` | `failed_step_id`, `failure_code` |
|---|---|---|
| reached its end step | `completed` | empty |
| failed | `failed` | the step, and a word from the list below. Either may be empty |
| was cancelled in Temporal | `stopped` | empty |
| closed before S36, or was closed by the [hourly check](run-check.md) because Temporal called it completed or didn't know it | empty, which means "result not recorded" | empty |

The words are one fixed list, `closeCodes` in `internal/workerguard/runclose.go`. No error text is ever stored.

| Code | When |
|---|---|
| `not_found` | the version, record or step is missing |
| `bad_input`, `step_invalid`, `directive_invalid` | the start input, a step or a directive is malformed |
| `validation`, `illegal_transition`, `forbidden` | the write was refused |
| `loop_limit` | the cascade is too deep (I9) |
| `run_closed` | the run was already closed when a step wanted to write or save |
| `position_refused` | every attempt to save the position was refused as late |
| `timeout` | an activity timed out |
| `canceled` | the run was cancelled. It closes as `stopped`, so this word is not stored |
| `other` | anything else |

- **The first close wins**, for all columns. The run then fails with its own error, whatever the close did (`TestRunFailsWithItsOwnErrorWhenTheCloseFailsToo`).
- **If the end step's own close fails**, the run is not marked `failed`: every step succeeded (`TestFailedCloseAtTheEndIsNotAFailedRun`). Its row stays open.
- **A closed run writes nothing.** `ApplyStep` locks its run's open row `FOR SHARE`, after the record and before it writes. If the row is closed or gone, the step is refused. A close that arrives during the write waits for it (`TestCloseWaitsForAWriteThatCameFirst`). A step that was already saved still answers success when it is repeated (`TestSavedStepRepeatsAfterItsRunClosed`), unless the run's row is gone: since S90 that is `run_closed` too (`TestStepOfARunWithoutARowIsRefused`).
- **Still open rows:** a run terminated in Temporal, and a run whose close failed, stay open until the [hourly run check](run-check.md) closes them (S89).
- **A cancel during the end step's close** doesn't undo it: since S89 that close runs on a disconnected context, so the run ends as `completed` (`TestCancelDuringTheLastCloseCompletes`).
- **A person's stop** (S89) closes the row through the API. The run finds that out at its next step, writes nothing and ends. A run that is waiting finds out when its wait ends; until then it is still in Temporal, but the run check leaves it alone because its row is closed.

## The saved position (S36)

[S36](../stories/s36.md) ([ADR-021](../adr/adr-021.md) "Saving workflow positions", ADR-024 D6; TICK-1589, PR #1540). Every `NextStep` saves where the run is, on the run's own `workflow_ref` row, before it returns. It is one `UPDATE` (`internal/workerguard/position.go`). The columns are on [Workflow state](../database/workflow-state.md#where-a-run-is-and-how-it-ended-s36).

- **`step_id` and `wait_until`** say which step the run is at and when its wait ends, by the database's clock. A retry or a continue-as-new does not move the end of a running wait (`TestPosition_WaitEnd`, `TestCI12_ContinueAsNewKeepsThePosition`).
- **`signal_taken_seq`** is the number of the last signal the run used or dropped. It never goes down (`TestPosition_CountsEverySignalTaken`). Purge reads it: [a signal stays until its run took it](../system/nava-purge.md#signals-stay-until-taken-s36).

**A late attempt can't move the position back.** An attempt can stall, be given up by Temporal and still commit after a newer one. The `UPDATE` saves only if the run is open and one of these holds:

1. No position is saved yet.
2. The run stands where this call came from, and no later attempt of the same call has saved.
3. This call is the one that saved last, and this attempt is not older.

```mermaid
sequenceDiagram
    participant A1 as NextStep, attempt 1
    participant A2 as NextStep, attempt 2
    participant D as workflow_ref row
    A1->>A1: stalls
    A2->>D: saves the next step
    A1->>D: tries to save
    D-->>A1: 0 rows changed: refused as late
```

**Known exception ([ADR-024-E2](../adr/adr-024-e2.md), E2-2).** Some late attempts are accepted while the run is still at the same step. They change only `walk_scheduled_at` and `walk_attempt`, so nothing may show those two columns or use them to find the newest attempt. Proof of the rule and its exceptions: `TestCI11_FenceCases`, `TestCI11_LateAttemptCannotMoveThePositionBack`.

**Upgrade:** run the migrations, stop **all** old workers, then start the new services. An old worker saves no position, and closes no failed run. After a rollback, clear the stale positions before you upgrade again. The steps and the SQL are in [workflow-interpreter.md](../../../architecture/workflow-interpreter.md#upgrade-and-rollback-of-the-position) (`TestPosition_ClearedAfterARollback` runs that SQL).

## The step log and the starters (S89)

[S89](../stories/s89.md) (TICK-1946, PR #1601). Columns: [Workflow state](../database/workflow-state.md#step-log-starters-and-the-right-to-stop-s89).

- **Step log.** Every `NextStep` adds one row in the transaction that saves the position. It holds the steps the walk passed, the step it left and the way out. A refused save logs nothing (`TestWalkLog_ARefusedSaveLogsNothing`). A repeated walk corrects the steps and keeps the time. A continue-as-new adds nothing (`TestWalkLog_WhenARowIsWritten`).
- **Starters.** A start stores which runs led to it, with the step each was at. The API uses that to hide a run that a hidden choice started.

| The start comes from | Starters |
|---|---|
| a run's own save | that run's starters, then its version and step (`TestTICK1946_StartersOfAChainOfRuns`) |
| a person, a named action or the date sweep | none |
| a run whose own starters aren't known | not known, so the API hides it (`TestTICK1946_StartersThatAreNotKnown`) |

## What a wait for a change sees

A `wait_signal` step on `record_changed` is woken only by a save made **after** the run began to wait.

An earlier save isn't lost. To start waiting, the run locks the ticket and compares its version with the one it read. If the ticket changed in between, the run reads it again and repeats its checks (`ErrRecordMoved`, `internal/workerguard/position.go`).

**So a workflow that waits for a value checks the value first, then waits.** One that waits without checking stands still until the next save or its timeout, even if the value is already there.

## Step types (S90)

[S90](../stories/s90.md) (ADR-024 D13, D15; TICK-1881, PR #1565). Each step type is one package under `internal/workflow/steptype`, and one value there says everything the platform knows about it: its texts and form, its ways out, what it reads, and what it decides or tells the engine to do. `steptype/registry` lists the six types in a fixed order. `NextStep` looks a type up there and has no switch over types. The API describes the same list to the builder (`listWorkflowStepTypes`).

- **A decision finds only the fields it lists.** `condition` and `branch` get the part of the record their `Reads` names. A field that is read but not listed is never found (`TestAnUnlistedReadFindsNothing`).
- **No step type touches the database.** Step types and the interpreter reach records only through three ports: `RecordReader`, `RecordWriter` and `DefinitionStore` (`TestStepTypesAndInterpReachRecordsThroughPortsOnly`, `TestStepTypesReachNoDatabaseThroughAnotherPackage`).
- **Deterministic.** The tests refuse the clock and a range over a map (`TestStepTypesAreDeterministic`).
- **To add one:** see [Adding or removing a step type](../tour/08-workflows.md#adding-or-removing-a-step-type). `TestEveryStepTypeIsComplete` names a missing part.

`end` may have a `result`, such as `approved`. The interpreter ignores it: the run closes as `completed`, and its last saved step says which `end` it reached.

## A refused change that goes on (S90)

ADR-024 D14 (TICK-1881, PR #1565). An `update_record` step may name a step in `on_rejected`. If the record's own rules refuse the change, the run goes there instead of failing (`TestAPublishedVersionWithOnRejectedRuns`).

| What happened | With `on_rejected` | Without it |
|---|---|---|
| The change breaks validation, changes a field that can't change, repeats a unique value, names a removed assignment group or makes an illegal state change | goes on at `on_rejected` | the run fails |
| Loop limit, a refused right, run closed, record not found, an invalid command, a write key that belongs to another step | the run fails | the run fails |
| Anything else, such as a version conflict or a database error | retried | retried |

`refusedChange` (`internal/workflow/recordports/recordports.go`) names each refusal of the first row, so an error added later doesn't go on by accident (`TestApplyDoesNotGoOnAfterOtherFailures`).

**Every attempt of a step leaves by the same way.** The way out is stored with the step's write key, in the same transaction ([columns](../database/records.md#the-way-out-of-a-workflow-step-s90)):

```mermaid
sequenceDiagram
    participant A as ApplyStep
    participant K as record_write_keys
    participant P as records pipeline
    participant D as workflow_ref row
    A->>K: is there a row for this key?
    alt yes
        K-->>A: its way out, nothing is evaluated
    else no
        A->>P: write, inside a savepoint
        alt saved
            P->>K: update, way out next
        else refused by the record's rules
            A->>A: roll back to the savepoint
            A->>D: is this run still open?
            A->>K: no_write, way out on_rejected
        end
    end
```

- **Two attempts at once:** the unique key lets one in, and the other answers what that one stored (`TestTwoAttemptsTakeOneWayOut`).
- **The record moved meanwhile:** a refusal is stored only while the record is still at the version that was refused. Otherwise nothing is stored, and the next attempt judges the new version (`TestRefusalOfAnOldVersionIsNotStored`).
- **No audit entry** for a refused change: nothing was written.
- **Upgrade every worker and API process before anyone publishes `on_rejected`.** An older worker refuses the step, and an older process can't read a `no_write` row. The constant `workflowdefs.PublishResultAndOnRejected` holds publishing back for a release if a customer installation exists.

## The start of a retried run (S90)

ADR-024 D9 (TICK-1884, PR #1570). The [retry route](../system/core-cascades.md#a-start-by-retry-s88) of [S88](../stories/s88.md) creates such a start (PR #1636).

A retry is a new run on the same record and version. It begins at the failed step. If the walk that failed there had already saved the step it chose, the retry begins at that saved step instead ([ADR-024-E3](../adr/adr-024-e3.md) E3-5). That step uses the write key of the **first** run that tried it, so a change that run did save isn't saved twice.

```mermaid
sequenceDiagram
    participant O as outbox row
    participant R as nava-relay
    participant W as nava.interpreter
    participant A as ApplyStep
    participant D as workflow_ref row
    O->>R: payload with a third key, start_step
    R->>W: normal payload, and Refs with the step
    W->>W: begins at that step
    W->>A: the step, if it is an update_record
    A->>D: whose write key does this step use?
    D-->>A: the first run's key at the start step, the run's own key later
```

- **If the first run saved the change** or stored a refusal, the retry writes nothing and follows the stored way out (`TestRetryAfterASavedWriteWritesNothing`). If it saved nothing, the retry writes (`TestRetryAfterAnUnsavedWrite`).
- **A retry of a retry** still uses the key of the first run that tried the step (`TestRetryOfARetryWritesOnce`).
- **A late attempt of the failed run** and the retry together write once (`TestLateAttemptOfTheFailedRun`, `TestLateAttemptAndRetryAtOnce`).
- **The tenant in a borrowed key** is the one the guard verified, never a stored one. A row that names another tenant's run finds nothing of that tenant (`TestRetryCannotBorrowAnotherTenantsKey`).
- **A step that isn't in the version** fails the run with `not_found` (`TestRetryAtAnUnknownStepFails`).
- **The whole way,** from the booking through the relay to the end of the run: `TestARetryFromBookingToEnd`.

**Upgrade:** no such start may exist until every relay and worker runs S90. An old relay marks the row dead. An old worker writes under the new run's own key, so a saved change could be saved twice. So S90 must run everywhere before S88's API does. While no customer installation exists, it is enough that S90 is in `main`. Before a rollback, no retried run may be open and no such row may wait. Details: [workflow-interpreter.md](../../../architecture/workflow-interpreter.md#the-start-of-a-retried-run-adr-024-d9-tick-1884).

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

- **Continue-as-new**: when `GetContinueAsNewSuggested()` is true, only between steps, after `NextStep` returns and before the wait starts (`workflow.go:199`). The new run carries the step, its cause, the applied-signal set and every delivery not yet acted on (`workflow.go:342-364`); the guard checks that input twice (see [the durable path](outbox-relay-worker.md#the-workerguard-interceptor)). Proof: `TestContinueAsNewResumesAtSameStep`, `TestContinueAsNewWaitsForTheWaitToEnd`, `TestPinnedAcrossContinueAsNew`.
- **Version pinning**: a run keeps the definition version it started with, across continue-as-new. Proof: `TestInFlightRunKeepsItsVersion`.
- **Replay**: `TestReplayRecordedHistories` replays every committed history in `internal/workflow/testdata/histories/` (`agent-child.json` and `agent-polled.run1.json` and `run2.json` for an AI step, `continue-as-new.run1.json` to `run5.json`, `else-default.json`, `failed-apply.json`, `failed-closed.json`, `failed-next.json`, `held.json`, `refused-goes-on.json`, `signal.json`, `timeout.json`). Since S36 `TestReplayAcceptanceHistories` also replays the histories that acceptance kits exported to `docs/acceptance/*/history-*.json`. `TestHistorySetRequired` requires the set, `TestHistoriesAppendOnly` forbids editing or deleting one on `main`, `TestHistoriesHoldReferencesOnly` checks they carry no record data, and `TestReplayCatchesNonDeterminism` proves the gate fails on a changed command sequence. `NextStep` itself is deterministic for the same input (`TestNextStepIsDeterministic`).
- **`workflowcheck`** runs on `./internal/workflow/...` (`scripts/ci/workflowcheck.sh:13`).
- **The hold needs no `GetVersion`.** No history recorded before it can contain the `tenant_suspended` failure that leads to the new branch, so older runs replay unchanged.
- **One `GetVersion` (S36).** `closeFailed` calls `workflow.GetVersion(ctx, "interp-close-on-failure", DefaultVersion, 1)` before it closes a failed run, because runs that failed earlier have no such close in their history (`failed-apply.json`, `failed-next.json`). `TestFailedHistoriesNeedTheirGetVersion` proves that they no longer replay without it. A run that does not fail never reaches the call. The saved position needed no `GetVersion`. Neither did `on_rejected` (S90): only a step that has it gets the new instruction `apply`, and no older run has one. The retired-histories manifest is empty (`internal/workflow/testdata/retired-histories.json`). Start rows carry `kind_version` 1 in the `Delivery`, and the workflow does not branch on it. ADR-003 governs every `GetVersion`: an old arm is retired only by raising `minSupported`, and the call is never deleted. The tooling is ready: `TestScanGetVersionCalls`, `TestRetiredHistoriesManifest`, `TestReplayGetVersionKeepsHistoriesGreen`.
