---
title: "5. Temporal: workflow id, worker guard, Authorizer"
section: security
status: delivered
sources: [docs/security/temporal-ci6.md, docs/security/ci6-report.md, docs/architecture/worker-guards.md, temporal-server/authz, internal/workerguard, docs/adr/ADR-001-A1-temporal-server-1-29-7-workload-allow-list.md, docs/adr/ADR-001-A2-f2-system-workflow-reach.md, docs/security/accepted-risks.md]
evidence: [docs/security/ci6-report.md]
adrs: [ADR-001, ADR-001-A1, ADR-001-A2, ADR-006, ADR-006-A3, ADR-009, ADR-019, ADR-024]
invariants: [I6]
stories: [S7, S11a, S22, S29, S21d, S77, S89]
packages: [temporal-server/authz, internal/workerguard, internal/temporalstack, internal/runcheck/temporalstatus]
tests: [TestCI6_RogueCACertificateRejectedAtHandshake, TestCI6_UnlistedCertificateDeniedByAuthorizer, TestCI6_PlatformNetworkCannotReachInternalPorts, TestCI6_PlatformCertificateRejectedAtInternodeHandshake, TestCI6_RelayCoreWorkerOutsideAllowListDenied, TestCI6_OperatorLimitedToPinnedList, TestCI6_WorkerCrossTenantChildDeniedWithAlert, TestCI6_WorkerCrossTenantSignalExternalDeniedWithAlert, TestCI6_WorkerCrossTenantCancelExternalDeniedWithAlert, TestCI6_WorkerContinueAsNewMissingTenantHeaderDenied, TestCI6_WorkerContinueAsNewMismatchedTenantHeaderDenied, TestCI6_WorkerContinueAsNewCronScheduleDenied, TestCI6_WorkerUnlistedCommandTypeDenied, TestCI6_WorkerUndecodableTaskTokenDenied, TestCI6_WorkerTaskWithoutTenantPrefixDenied, TestCI6_WorkerStartWithMissingOrMismatchedHeaderFailsWorkflow, TestCI6_WorkerWrongTenantSignalDroppedWithAlertWorkflowKeepsRunning, TestCI6_Allowed_SameTenantChildCompletes, TestCI7_RecordedHeadersCarryOnlyTenantAndTraceContext, TestCI7_ActivityResultWithRecordDataNotRecorded, TestCI7_WorkflowFailureWithRecordDataNotRecorded, TestAllowListGolden, TestAllowListMatchesADRRules, TestAdversarialF2CoreWorkflowIDTenantPrefix, TestAdversarialF2ActivityTaskTokenTenantPrefix, TestAdversarialF2WorkerHistoryTenantPrefix, TestAdversarialWorkerCrossNamespaceCommandsDenied, TestAdversarialUnverifiedCertificateDenied, TestAdversarialChildNavaTenantIdOtherKeyType, TestAdversarialUpsertNavaTenantIdOtherKeyType, TestSignalGuard, TestChildGuard, TestContinueAsNewGuardMissingHeader, TestWorkflowRefCloseIsTenantScoped, TestRelayStartsSchemaBackfill, TestSchemaBackfillOtherQueuesDenied, TestWorkerCommandsCannotUseTheSchemaBackfillQueue, TestSchemaBackfillIDAndTypeAgree, TestChildOnlyParentRule, TestTransitionsAreChildOnly, TestRelayStartsDateSweep, TestDateSweepStartedByRelayOnly, TestDateSweepOtherQueuesDenied, TestDateSweepNeedsTenantPrefix, TestDateSweepLookAlikeTypesDenied, TestWorkerCommandsCannotNameDateSweep, TestDateSweepRunKeepsOrdinaryCommandsAndTenantChecks, TestWorkerDescribesTenantRun, TestWorkerDescribeNeedsTenantPrefix, TestWorkerDescribeOpensNothingElse, TestRelayStartsRunCheck, TestRunCheckStartedByRelayOnly, TestRunCheckOtherQueuesDenied, TestRunCheckNeedsTenantPrefix, TestRunCheckLookAlikeTypesDenied, TestWorkerCommandsCannotNameRunCheck, TestCI6_WorkerDescribesTenantPrefixedIDsOnly, TestThePortAsksOnlyAboutTheVerifiedTenantsRuns]
---

## Boundary

All tenants share one Temporal namespace, one worker fleet and one task
queue. A workflow running for tenant A must not start, signal, cancel or
continue into a workflow of tenant B, and a platform process holding one
Temporal certificate must not call an API outside its row of the allow-list
or reach the server's internal ports. Record data must not be written into
Temporal history.

## Enforcement point

Three layers, lowest first:

1. **Certificate and network.** mTLS with the installation CA; the gateway
   forwards only the frontend port; internode traffic uses its own CA, so a
   platform certificate cannot join the cluster.
2. **Authorizer** (`temporal-server/authz`, a custom server build pinned by
   ADR-001-A1). Each certificate CN is an identity with a fixed row of allowed
   API methods and workload types (the D9 allow-list, golden-tested). For a
   worker's task completion it decodes the task token, takes the tenant from
   the workflow id prefix `t:<tenant>:`, and refuses any command that targets
   another tenant's workflow id, continues-as-new without the matching
   `nava-tenant` header, or is not on the command list. Each deny is logged
   with `alert=true` and counted in `nava_authz_denied`.
3. **Worker guard** (`internal/workerguard`, in the worker process). The SDK
   interceptors check the `nava-tenant` header on start, signal, child,
   continue-as-new and memo calls, and withhold any result, failure or payload
   that carries record data before it reaches history (CI-7).

Since S21 (on `main` since 2026-11-28) the
allow-list also holds `field_index.coordinator` and `field_index.backfill.run`
(ADR-006 D10, TICK-745). `field_index.backfill.run` is in
`childOnlyWorkflowTypes`, with `field_index.remove.run`, `field_index.promote.run`,
`field_index.demote.run` and `nava.agent`: a relay `StartWorkflowExecution` or
`SignalWithStartWorkflowExecution` of it is denied with
`workflow_type_not_allowed`, so only the tenant's coordinator starts a backfill
(`temporal-server/authz/workload_field_index_test.go`). The relay binds the
backfill's tenant from the outbox row, never from its payload (S21 attack row
3b). See [Field-index backfill](../workflows/field-index-backfill.md).

With S22 and S29 (on `main` since 2026-11-30) two more types are listed, and
S21d (on `main` since 2026-12-03) adds two:

| Type | Lists | Who may start it | Proof |
|---|---|---|---|
| `field_index.remove.run` (ADR-006 D11, TICK-750) | `platformWorkflowTypes`, `childOnlyWorkflowTypes` | only the tenant's `field_index.coordinator`, as a child. Neither the relay nor an interpreter can start it | `TestChildOnlyParentRule`; S22 adversarial cases in `adversarial_s22_s29_test.go` |
| `field_index.promote.run`, `field_index.demote.run` (ADR-006-A3 A3-5, TICK-1220; S21d) | `platformWorkflowTypes`, `childOnlyWorkflowTypes` | only the tenant's `field_index.coordinator`, as a child, after the operator route's outbox row. Neither the relay nor an interpreter can start them | `TestTransitionsAreChildOnly` (`workload_field_index_test.go`); allow-list golden regenerated |
| `schema.backfill` (ADR-009 D2, TICK-920) | `platformWorkflowTypes`, `startOnlyWorkflowTypes`; queue `schema-backfill` in `platformTaskQueues` | only nava-relay, with `StartWorkflowExecution`. No worker command, child or continue-as-new can name it, and the `schema-backfill` queue carries no other type | `TestRelayStartsSchemaBackfill`, `TestSchemaBackfillOtherQueuesDenied`, `TestWorkerCommandsCannotUseTheSchemaBackfillQueue`, `TestSchemaBackfillIDAndTypeAgree` |

Both changes were reviewed by the Security & Multi-Tenancy Reviewer, and the
allow-list golden file was regenerated.

**`date.sweep` (ADR-019 D11, TICK-1574; on `main` since 2026-12-16, used from
[S77](../stories/s77.md)).** The hourly [date sweep](../workflows/date-sweep.md)
is in `platformWorkflowTypes` and `startOnlyWorkflowTypes`, on `nava-tq`, with
the start rules of `audit.seal`: only `nava-relay` may start it, with
`StartWorkflowExecution` under a `t:<tenant>:` id. No worker command may start
it as a child or continue as it, so each run books the next one only through
the outbox, under the tenant's `date_sweep_head` lock. Proof:
`TestRelayStartsDateSweep`, `TestDateSweepStartedByRelayOnly`,
`TestDateSweepOtherQueuesDenied`, `TestDateSweepNeedsTenantPrefix`,
`TestDateSweepLookAlikeTypesDenied`, `TestWorkerCommandsCannotNameDateSweep`,
`TestDateSweepRunKeepsOrdinaryCommandsAndTenantChecks`
(`temporal-server/authz/workload_date_sweep_test.go`). **Release order
(D14):** the Temporal server image goes out first, since an older image
refuses `date.sweep`. See [Schema
backfill](../workflows/schema-backfill.md).

**`run.check` ([S89](../stories/s89.md), ADR-024 D7, TICK-1946, PR #1579).** The
[hourly run check](../workflows/run-check.md) changes the policy in two places:

- **The type `run.check`** has the rules of `date.sweep`: on `nava-tq`, started
  only by `nava-relay` under a `t:<tenant>:` id, never by a worker's command.
  Proof: `TestRelayStartsRunCheck`, `TestRunCheckStartedByRelayOnly`,
  `TestRunCheckOtherQueuesDenied`, `TestRunCheckNeedsTenantPrefix`,
  `TestRunCheckLookAlikeTypesDenied`, `TestWorkerCommandsCannotNameRunCheck`.
- **`nava-worker` may call `DescribeWorkflowExecution`,** for an id under
  `t:<tenant>:` only (rule D9e). Proof: `TestWorkerDescribesTenantRun`,
  `TestWorkerDescribeNeedsTenantPrefix`, `TestWorkerDescribeOpensNothingElse`
  and, on a real Temporal, `TestCI6_WorkerDescribesTenantPrefixedIDsOnly`.

**What the rule can't check:** the worker's certificate names no tenant, so the
server allows a question about any tenant's run. The worker's own code keeps
them apart: `internal/runcheck/temporalstatus` takes only a run's id, reads that
row as the verified tenant and builds the workflow id from it
(`TestThePortAsksOnlyAboutTheVerifiedTenantsRuns`). Only a status comes back.

**Release order:** the Temporal server image, then the migrations, then the
workers. An older image refuses both.

The workflow id is built from the tenant of the JWT on the platform side, never
from a client value (R-CORE); that rule is enforced in `nava-core` code and
tests, not by the Authorizer (AR-004).

```mermaid
sequenceDiagram
    autonumber
    participant W as nava-worker (tenant A task)
    participant F as frontend + Authorizer
    participant H as history
    W->>F: PollWorkflowTaskQueue
    F-->>W: task token for t:A:attack
    W->>F: RespondWorkflowTaskCompleted [StartChild t:B:x / SignalExternal t:B:x / RequestCancelExternal t:B:x / ContinueAsNew without header]
    F->>F: decode token: tenant A, inspect each command
    F--xW: PermissionDenied (alert=true, nava_authz_denied)
    Note over F,H: nothing reaches history
```

## Proving tests

| Attack | Test |
|---|---|
| Certificate from another CA, or none; a CN that is not an identity | `TestCI6_RogueCACertificateRejectedAtHandshake`, `TestCI6_UnlistedCertificateDeniedByAuthorizer`, `TestAdversarialUnverifiedCertificateDenied` |
| Internal ports and internode handshake | `TestCI6_PlatformNetworkCannotReachInternalPorts`, `TestCI6_PlatformCertificateRejectedAtInternodeHandshake` |
| Any method outside an identity's row | `TestCI6_RelayCoreWorkerOutsideAllowListDenied`, `TestCI6_OperatorLimitedToPinnedList`; allow-list pinned by `TestAllowListGolden`, `TestAllowListMatchesADRRules` |
| Cross-tenant child, signal, cancel | `TestCI6_WorkerCrossTenantChildDeniedWithAlert`, `TestCI6_WorkerCrossTenantSignalExternalDeniedWithAlert`, `TestCI6_WorkerCrossTenantCancelExternalDeniedWithAlert` |
| Continue-as-new with no, a mismatched, or a cron header | `TestCI6_WorkerContinueAsNewMissingTenantHeaderDenied`, `TestCI6_WorkerContinueAsNewMismatchedTenantHeaderDenied`, `TestCI6_WorkerContinueAsNewCronScheduleDenied` |
| Unlisted command, undecodable token, unprefixed workflow id | `TestCI6_WorkerUnlistedCommandTypeDenied`, `TestCI6_WorkerUndecodableTaskTokenDenied`, `TestCI6_WorkerTaskWithoutTenantPrefixDenied` |
| Tenant prefix on workflow ids, task tokens and history reads | `TestAdversarialF2CoreWorkflowIDTenantPrefix`, `TestAdversarialF2ActivityTaskTokenTenantPrefix`, `TestAdversarialF2WorkerHistoryTenantPrefix`, `TestAdversarialWorkerCrossNamespaceCommandsDenied` |
| Worker-side header checks | `TestSignalGuard`, `TestChildGuard`, `TestContinueAsNewGuardMissingHeader`, `TestAdversarialChildNavaTenantIdOtherKeyType`, `TestAdversarialUpsertNavaTenantIdOtherKeyType`, `TestCI6_WorkerStartWithMissingOrMismatchedHeaderFailsWorkflow`, `TestCI6_WorkerWrongTenantSignalDroppedWithAlertWorkflowKeepsRunning`, `TestWorkflowRefCloseIsTenantScoped` |
| No record data in history | `TestCI7_RecordedHeadersCarryOnlyTenantAndTraceContext`, `TestCI7_ActivityResultWithRecordDataNotRecorded`, `TestCI7_WorkflowFailureWithRecordDataNotRecorded` and the other `TestCI7_` cases listed in [temporal-ci6.md](../../../security/temporal-ci6.md) |
| Allowed path still works | `TestCI6_Allowed_SameTenantChildCompletes` (control) |

The last local CI-6 report is [ci6-report.md](../../../security/ci6-report.md).

## Fixture that turns it red

A mutation was run by hand while writing CI-6: with the child target switched
to the attacker's own tenant, the cross-tenant child test fails (the call is
allowed and no alert is logged), so the deny depends on the tenant, not only
on the command type. Each worker-command test also requires that no
`WorkflowTaskCompleted` appears in the attacker's history, so a deny that
still wrote history fails.

## Accepted risks

AR-001 (a stolen `nava-worker` certificate reaches every tenant) and AR-002
(histories are not encrypted in M1) are the accepted residuals of sharing one
Temporal cluster across tenants.

<!-- gen:accepted-risks ids=AR-001,AR-002,AR-004,AR-013,AR-016,AR-019,AR-025,AR-040,AR-042,AR-043,AR-S11a-01,AR-TICK-386-01 -->

## Related

- [Database](04-database.md), the other side of AR-001.
- [Temporal server](../system/temporal-server.md), [nava-worker](../system/nava-worker.md).
