---
title: "Core: field masks on read and write"
section: system
status: delivered
normative: docs/architecture/record-field-masks.md
sources: [docs/architecture/record-field-masks.md, internal/authz/mask.go, internal/authz/aclstore.go, internal/records/pipeline/pipeline.go, internal/server/records.go, internal/server/records_list.go, internal/server/records_patch.go, internal/server/audit.go, internal/server/audit_export.go, internal/server/access.go, internal/entitytypes/numbering.go, internal/authz/category.go, internal/audit/read/mask.go, internal/workflow/visibility/visibility.go]
packages: [internal/authz, internal/records/pipeline, internal/server, internal/workflow/visibility]
adrs: [ADR-001, ADR-004, ADR-010, ADR-015, ADR-019, ADR-019-A3, ADR-024, ADR-024-E4, ADR-012-A3]
stories: [S10, S31, S19, S59, S80, S89, S88, S39]
invariants: [I5]
operations: [getRecord, createRecord, patchRecord, listRecords, getRecordHistory, listAuditEntries, exportAuditEntries, runRecordAction, listRecordDecisions, listRecordRuns, getWorkflowRun, getAIRun, listAIRuns]
tables: [acl_versions, entity_definition_versions]
tests: [TestReadableAndWritableFollowGroupsAndUsers, TestRowDependentMaskSubjectsNeverMatch, TestEveryMaskOnAFieldMustAdmit, TestShapeDropsMaskedFieldsAndNeverMutates, TestCheckQueryFields, TestWrittenFields, TestCheckWriteFields, TestUnreadablePatchKeyIsAlwaysAWrite, TestFieldCheckSeesOnlyTheCallersWrite, TestFieldNotWritableWritesNothing, TestFieldCheckRunsBeforeValidationAndTheStateModel, TestPatchingAMaskedFieldIsRefusedEvenWithItsStoredValue, TestRecordHistoryNeverShowsTheOrgUnit, TestAuditListMasksOrgUnitWithTheRequester, TestAuditListOrgUnitMaskIsPerTenant, TestAddOrgUnitMasks, TestExportAppliesTheCallersFieldMasks, TestExportMaskedEntriesCarryTheMarkerAndNoSalt, TestOverlappingExportsKeepTheirOwnMasks, TestExportFailsClosedWhenAMaskReadFails, TestMaskPublishOnAFormatFieldIsRefused, TestMaskPublishCoupledWithADefinitionThatDropsTheFieldWritesBoth, TestACLPublishGivingReadOnAMaskedFormatFieldIsRefused, TestNewRoleGainingReadOnAMaskedFormatFieldIsRefused, TestRoleMaskEditOnAFormatFieldIsRefused, TestCoupledPublishLeavesIssuedNumbersUnchanged, TestFieldNumberAttackMaskAndLinkRaceNeverLeaveAMaskedFieldInTheNumber, TestActionCriterionOnAHiddenFieldAlwaysRefuses, TestActionCriterionOnAFieldHiddenWithItsCategoryRefuses, TestActionAnswersDoNotDependOnAHiddenValue, TestDecisionsHideWhatTheReaderMayNotSee, TestDecisionsHideAFieldHiddenWithItsCategory, TestPutActionsWarnsOfAMaskedCriterion, TestActionNeedsEveryWriteRight, TestWorkflowRunAtAHiddenChoice, TestARunStartedAtAHiddenChoiceIsHidden, TestAHiddenTriggerHidesTheRun, TestAFailureInTheWalkOfAHiddenChoiceLooksLikeOneAfterIt, TestAFailureThatCanBeOfAHiddenStepHasNoCode, TestWhatCannotBeResolvedIsHidden, TestAMaskOutlivesItsField, TestWorkflowBoardAgreesWithTheRunPages, TestWorkflowBoardHiddenChoice, TestWorkflowBoardFailedRuns, TestARetriedRunShowsNothingToAReaderWithAHiddenChoice, TestWorkflowBoardRetriedRuns, TestWorkflowBoardLimitKeepsRetriedRunsHidden, TestARefusedRetryHidesItsReason, TestWorkflowBoardLimitTellsNothingOfUnseenRuns, TestDecisionsOfWorkflowsAndAI, TestAIRunWithItsOutcomeHidden]
---

## Purpose

A field mask hides one top-level property from every principal its `read`
subject does not name, and makes it unwritable for every principal its
`write` subject does not name. Masks live in the `acl_versions` document of
the entity type, in its `masks` array beside `rules`, and are published,
versioned and audited with the rules ([core-acl](core-acl.md)). The rules are
in the normative
[record-field-masks.md](../../../architecture/record-field-masks.md).

## Entry point

- Write: `write.canWriteFields` in `internal/records/pipeline/pipeline.go`
  calls `ACL.CanWriteFields` (`internal/authz/aclstore.go`), which calls
  `authz.CheckWriteFields` (`internal/authz/mask.go`).
- Read: the record handlers call `authz.Shape` through `shapeRecord`
  (`internal/server/records.go`); lists call `authz.CheckQueryFields`
  (`internal/server/records_list.go`); the audit list and the audit export get
  the caller's masks from `ACL.ReadMasks` and `addOrgUnitMasks`
  (`internal/server/audit.go`).

```mermaid
flowchart TB
    subgraph Write
      M["create: caller's data<br/>update: stored payload + patch"] --> FW["CanWriteFields -> CheckWriteFields<br/>WrittenFields + unreadable patch keys"]
      FW -- refused --> X["*ErrFieldNotWritable<br/>422 field_not_writable, nothing written"]
      FW -- ok --> R[defaults, validate, state, CanWrite, ...]
    end
    subgraph Read
      G[GET / 201 / PATCH 200 / history] --> SH["authz.Shape(policy, p, data)<br/>new map without masked fields"]
      L[list filter / sort] --> CQ["authz.CheckQueryFields<br/>400 masked_field before SQL"]
      AT["audit list and export"] --> RM["ACL.ReadMasks + addOrgUnitMasks<br/>-> diff redacted"]
    end
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Decide per field and principal: `Readable` / `Writable`; only `Groups` and `Users` in a mask subject match; every mask on a field must admit | `authz.Readable`, `authz.Writable` (`mask.go`) | A2: one answer per caller and field, row-independent | `TestReadableAndWritableFollowGroupsAndUsers`, `TestRowDependentMaskSubjectsNeverMatch`, `TestEveryMaskOnAFieldMustAdmit` |
| 2 | Write check, first on the caller's data (before defaults, validation, state, `CanWrite`, unique); system sources skip it | `write.canWriteFields`, `ACL.CanWriteFields`, `authz.CheckWriteFields`, `authz.WrittenFields` | I5: masks apply on write; no other error depends on a masked field | `TestFieldCheckRunsBeforeValidationAndTheStateModel`, `TestFieldCheckSeesOnlyTheCallersWrite`, `TestFieldNotWritableWritesNothing` |
| 2a | A patch key the caller cannot read counts as a write whatever its value | `authz.CheckWriteFields` | A patch is no oracle for a masked value | `TestUnreadablePatchKeyIsAlwaysAWrite`, `TestPatchingAMaskedFieldIsRefusedEvenWithItsStoredValue` |
| 3 | Shape every record body and every history `before` / `after` | `authz.Shape`, `authz.MaskedFields` | I5: masks apply on read; input never mutated | `TestShapeDropsMaskedFieldsAndNeverMutates` |
| 3a | Drop `org_unit_id` from history `before` and `after`, after shaping and before `changed` is computed, for every reader (TICK-1119) | `GetRecordHistory` (`records_patch.go`) | The org unit is no schema property, so no mask can name it | `TestRecordHistoryNeverShowsTheOrgUnit` |
| 4 | Refuse a list filter or sort on a field the caller cannot read, before any SQL | `authz.CheckQueryFields` | A hidden field cannot be filtered, sorted or counted | `TestCheckQueryFields` |
| 5 | Redact masked fields in the diffs of the audit list and of the audit export (TICK-1127) | `ACL.ReadMasks` -> `read.FieldMasks` | The reader role needs no new grant | `TestExportAppliesTheCallersFieldMasks`; the list in `internal/audit/read` |
| 5a | Where the caller may not read the property mapped to the requester, redact `org_unit_id` too: the unit derives from the requester (TICK-1119) | `addOrgUnitMasks` (`audit.go`), as `nava_app`, tenant-filtered | Fails closed: a query or decode error, or a type with no version row, is a 500 | `TestAuditListMasksOrgUnitWithTheRequester`, `TestAuditListOrgUnitMaskIsPerTenant`, `TestAddOrgUnitMasks`, `TestExportFailsClosedWhenAMaskReadFails` (the decode error) |
| 5b | Give each export request its own copy of the exporter with its masks, read before the lease | `ExportAuditEntries` (`audit_export.go`) | Two overlapping exports never share masks; a failed mask read leaves no file bytes, lease or `audit/export` entry | `TestOverlappingExportsKeepTheirOwnMasks`, `TestExportFailsClosedWhenAMaskReadFails` |
| 6 | S19: an access publish (a new mask, a rule that grants `read`, a mask edit for a new role) is re-checked against the type's current number format: a field mask on a property a `{field:<key>}` token uses, while any policy grants `read`, is refused unless the same request publishes a definition whose format drops the field | `Store.CheckMaskCoupling` (`internal/entitytypes/numbering.go`), called in the publish transaction by `PUT .../access` (`access.go`) | I5: a number never shows a masked value (ADR-005 §3.4, Sec C5) | `TestMaskPublishOnAFormatFieldIsRefused`, `TestMaskPublishCoupledWithADefinitionThatDropsTheFieldWritesBoth`, `TestACLPublishGivingReadOnAMaskedFormatFieldIsRefused`, `TestNewRoleGainingReadOnAMaskedFormatFieldIsRefused`, `TestRoleMaskEditOnAFormatFieldIsRefused` |
| 6a | The reverse order: a type publish that links a format whose token names a masked property is refused (rule `masked`); a mask publish and a link that race both lock the `entity_definitions` row first, so exactly one wins | `entitytypes.checkFieldTokens` | Same | `TestFieldTokenPublishRules`, `TestFieldNumberAttackMaskAndLinkRaceNeverLeaveAMaskedFieldInTheNumber` |

Step 6 is conservative: any mask on the field refuses it, and a read grant
whose condition matches no record still counts. Numbers issued before a
coupled publish keep their code (accepted risk AR-TICK-653-01,
`TestCoupledPublishLeavesIssuedNumbersUnchanged`). See [S19](../stories/s19.md)
and the [access API](access-api.md).

A caller who may read the requester still sees `org_unit_id` in the diffs of the
audit list (permission `audit.read`) and the audit export (`audit.export`).

## Hidden category (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D7; TICK-1463). A user who may not read a type's category selector may not read or write any category field, nor write the selector. Otherwise a field such as "Device model" would tell them the category.

No stored mask says so. The masks are **computed on read** from the type's current definition and added to a copy of the published policy (`internal/authz/category.go`): for each mask on the selector, one mask per category field and one on the selector, each with `read` and `write` both set to the selector mask's `read` subject. Masks on one field AND, so a real mask on a category field still counts.

```mermaid
flowchart LR
  P[PolicyStore.Current<br/>published masks] --> C{reads every field?}
  C -- yes --> U[policy as published]
  C -- no --> D[entitytypes.Store.Current<br/>selector + category fields]
  D -- read fails --> E[500, no data]
  D --> M[copy + computed masks]
  M --> R[reads, filters, CanWriteFields,<br/>UnreadableFields]
  P2[ReadMasks] --> A[audit list and export:<br/>whole diff redacted]
  P3[ExplainAccess] --> CM[authz.CategoryMasks]
```

| Where | What the user gets |
|---|---|
| Ticket body, 201, PATCH 200, list items, history | no selector, no category field |
| `filter[<category field>]` or on the selector | `400 masked_field` |
| A create or PATCH that sends the selector or a category field | `422 field_not_writable`, nothing written |
| Audit list and export | an entry whose diff touches the selector or any category field has its **whole diff** redacted: `{"redacted":"diff"}`, `diff_redacted` true. This amends ADR-004 R7, see [Audit log](../database/audit.md#a-category-change-in-a-record-entry-s59) |
| `explainAccess` | lists the computed masks (`authz.CategoryMasks`) |
| `capabilities` | no category field |

- **Fails closed.** If the definition cannot be read, the request fails with 500 and returns no data (`TestHiddenCategoryFailsClosedWithoutTheDefinition`).
- **Never stored.** `PolicyStore.Current` and `PolicyStore.Newest` leave the computed masks out, so an admin who reads the access rules and PUTs them back stores none (`TestHiddenCategoryInExplainAndAccessRoundTrip`).
- **Sort.** A list sorts on fixed columns only, and neither the selector nor a category field can be one.
- **The type's shape is not hidden.** `getEntityType` still returns `categories` and `form_schema` to this user: field names and definitions, never values ([core-metadata](core-metadata.md#categories-s59)). An outside user is the exception: they get [only the fields they may read or write](core-acl.md#types-and-fields) (S69).

Proving tests: `TestUnreadableFieldsHidesTheCategoryOfAHiddenSelector`, `TestComputedMasksAddToRealOnes`, `TestCanWriteFieldsRefusesTheHiddenCategory`, `TestMaskRedactsAWholeDiffTouchingAHiddenCategory`, `TestHiddenCategoryIsNeverRead`, `TestHiddenCategoryIsNeverWritten`, `TestHiddenCategoryRedactsWholeAuditDiffs`, `TestHiddenCategoryIsOnNoRecordRead`.

## Named actions (S80)

Masks count in three places of a [named action](../workflows/named-actions.md). Fields hidden with their category count too.

| Where | Rule | Proving test |
|---|---|---|
| Rights | A field the action changes must be writable for the caller, whether its input is given or not. A masked field isn't. Otherwise 403 | `TestActionNeedsEveryWriteRight` |
| Conditions | If any condition reads a field the caller can't read, the action is refused, whatever the field holds. The answer is the same as for an unmet condition | `TestActionCriterionOnAHiddenFieldAlwaysRefuses`, `TestActionCriterionOnAFieldHiddenWithItsCategoryRefuses`, `TestActionAnswersDoNotDependOnAHiddenValue` |
| `GET …/decisions` | An input that fills a field the reader can't read today is `hidden` | `TestDecisionsHideWhatTheReaderMayNotSee`, `TestDecisionsHideAFieldHiddenWithItsCategory` |
| The same list, since [S39](../stories/s39.md) | If any field of the type is hidden from the reader, everything a workflow or an AI did is left out ([all cases](ai-run-view.md#where-else-an-ai-run-shows)) | `TestDecisionsOfWorkflowsAndAI` |

Publishing an action whose condition reads a masked field works, with the warning `criterion_field_masked` (`TestPutActionsWarnsOfAMaskedCriterion`).

## Workflow runs (S89)

Which way a [workflow run](console-admin.md#one-workflow-run-s89) went can tell what a field holds. A step is a **hidden choice** for a reader if it reads a field that the reader can't. Only `internal/workflow/visibility` decides this, for every route.

| Case | What the reader gets | Proving test |
|---|---|---|
| The run reaches a hidden choice | The page stops there: no way out, time or code after it, and `further_steps_hidden` | `TestWorkflowRunAtAHiddenChoice` |
| The run failed at or after one | The same page either way. `failure` is empty if the failure could be at a hidden step | `TestAFailureInTheWalkOfAHiddenChoiceLooksLikeOneAfterIt`, `TestAFailureThatCanBeOfAHiddenStepHasNoCode` |
| A hidden choice in another workflow started the run | The run doesn't exist for them | `TestARunStartedAtAHiddenChoiceIsHidden` |
| The start tests a hidden field | The same | `TestAHiddenTriggerHidesTheRun` |
| Anything that can't be resolved, such as an unknown step type or unknown starters | Hidden | `TestWhatCannotBeResolvedIsHidden` |

- **A run with any hidden choice** never shows that it is waiting: it says "running". Its end time is left out too.
- **A mask on a field that was removed** still counts (`TestAMaskOutlivesItsField`).
- **The policy of today decides,** also for a run that went another way under an older one (AR-TICK-1958-01).

## The board and retried runs (S88)

[ADR-024-E4](../adr/adr-024-e4.md), E4-6 to E4-8. The [board](console-admin.md#the-board-of-a-workflow-s88) asks the same function as the run page, so the two agree (`TestWorkflowBoardAgreesWithTheRunPages`).

| Case | What a reader with a hidden choice gets | Proving test |
|---|---|---|
| An open run at a hidden choice, or past it | Counted under **Hidden step**, and it stays there | `TestWorkflowBoardHiddenChoice` |
| A failed run | Counted once, under **Failed**. The row names a step or reason only if the run's page does | `TestWorkflowBoardFailedRuns` |
| A retried run, on its page | No steps, reason or result, in every state. Where it starts would tell which way the first run went | `TestARetriedRunShowsNothingToAReaderWithAHiddenChoice` |
| An open retried run, on the board | Only under **Hidden step**, wherever it is | `TestWorkflowBoardRetriedRuns` |
| Any step has too many runs to count | **Hidden step** says "Not all counted" too. Otherwise a retried run that wasn't counted would show that it is at a busy step | `TestWorkflowBoardLimitKeepsRetriedRunsHidden` |
| A run that can't be retried because of how it failed | If the page may not say why the run failed, it gives no reason here either, only that it can't be retried. This can hint at the way it went (AR-TICK-1563-01). "Already retried" and "switched off" are still named | `TestARefusedRetryHidesItsReason` |

- **While a run is open,** the board and the run's page can show whether it got past a hidden choice or is stuck deciding it. A run that is stuck still counts at the step before (AR-TICK-1963-01).
- **On the ticket,** staff from whom a choice is hidden see no result for a retried run either.
- **Tickets you can't read** are never counted or hinted at, also when a limit is reached (`TestWorkflowBoardLimitTellsNothingOfUnseenRuns`).

## AI runs (S39)

If any field of the ticket's type is hidden from an administrator, they see of an [AI run](ai-run-view.md) at most that its step was reached, by which AI and when (`TestAIRunWithItsOutcomeHidden`). It doesn't matter whether the AI read that field. Behind a hidden choice, or for a retried run, they get a 404.

## Errors

| Error | HTTP |
|---|---|
| `*authz.ErrFieldNotWritable{Fields}` | `422 field_not_writable`, one pointer per field, rule `mask` |
| `*authz.ErrMaskedField{Field}` | `400 masked_field` |
| a mask naming `requester`, `assignee` or `shared`, or an unknown property | `422 invalid_access_policy` at publish |
| `*entitytypes.MaskConflictError{Format, Field}` (S19) | `422 mask_conflicts_number_format`, pointer `/masks`, rule `field:<key>`; nothing written |

## Links

- Storage (`acl_versions.masks`): [database section](../database/index.md).
- Masking guarantees: [security section](../security/index.md).
