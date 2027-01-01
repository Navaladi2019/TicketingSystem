---
title: "Named actions"
section: workflows
status: in-progress
adrs: [ADR-019, ADR-019-A2, ADR-019-A3, ADR-019-E2, ADR-024, ADR-012, ADR-012-A3]
stories: [S80, S90, S39]
invariants: [I1, I4, I5, I6, I7, I9]
operations: [getEntityTypeActions, putEntityTypeActions, getEntityTypeActionsVersion, runRecordAction, listRecordDecisions]
tables: [entity_action_versions, workflow_definition_versions, audit_log, cascade_start, idempotency_keys]
packages: [internal/entityactions, internal/entityactions/actionstore, internal/condition, internal/records/actionrun, internal/onboard]
sources:
  - docs/adr/ADR-019-A3-actions-on-the-record-type.md
  - docs/adr/ADR-019-E2-limits-version-check-switched-off-null.md
  - docs/architecture/entity-actions.md
  - docs/data/entity-actions.md
  - docs/data/audit-log.md
  - docs/operator/onboarding.md
  - docs/acceptance/S80/README.md
  - docs/acceptance/S80/fresh-stack-run.txt
  - scripts/acceptance/s80.sh
  - api/paths/entity-types.yaml
  - api/paths/records.yaml
  - internal/entityactions/parse.go
  - internal/entityactions/check.go
  - internal/entityactions/actionstore/actionstore.go
  - internal/records/actionrun/actionrun.go
  - internal/records/actionrun/workflows.go
  - internal/records/actionrun/documents.go
  - internal/records/pipeline/actionrun.go
  - internal/server/entityactions.go
  - internal/server/records_actions.go
  - internal/server/records_decisions.go
  - internal/onboard/actions.go
tests:
  - TestPutActionsStoresTheBytesAndOneAuditEntry
  - TestPutActionsOrderOfAnswers
  - TestPutActionsChecksTheDocument
  - TestPutActionsLimits
  - TestPutActionsWarnsOfAMaskedCriterion
  - TestActionsTrialRunChangesNoRow
  - TestTwoPublishesOfActionsAtOnce
  - TestPublishOfActionsDoesNotBlockASave
  - TestPublishReportsTheWorkflowVersionsThatUseAChangedAction
  - TestActionsOfATypeThatIsNotYoursAre404
  - TestActionRunsInOneAuditedSave
  - TestActionRefusalsWriteNothing
  - TestActionNotFoundIsOneAnswer
  - TestActionNeedsEveryWriteRight
  - TestActionCriterionOnAHiddenFieldAlwaysRefuses
  - TestActionCriterionOnAFieldHiddenWithItsCategoryRefuses
  - TestActionAnswersDoNotDependOnAHiddenValue
  - TestActionAssignsOnlyAMemberOfTheTeam
  - TestActionReplaysItsAnswer
  - TestActionLosingARaceIsStale
  - TestActionStartsAWorkflow
  - TestActionSkipsAWorkflowThatIsSwitchedOff
  - TestActionAndWorkflowThatCallEachOtherStop
  - TestActionOutsideUser
  - TestActionDocumentCache
  - TestDocumentsKeepToTheirLimit
  - TestActionWithConditionsOnALongNumber
  - TestDecisionsHideWhatTheReaderMayNotSee
  - TestDecisionsNeverCrossTenants
  - TestDecisionsOfWorkflowsAndAI
  - TestNoOtherRouteShowsAnActionsInputs
  - TestDefaultActionsAreWrittenOnce
  - TestDefaultActionsUseTheTypesOwnFields
---

A named action is a change with a name, such as "Assign to person" or "Renew contract", that an administrator defines once for a kind of record. People then run it on one record in one step. Built by [S80](../stories/s80.md) ([ADR-019-A3](../adr/adr-019-a3.md)). There is no screen yet: everything on this page is an API request.

**An action gives nobody new rights.** To run one, a person must already be allowed to write the record and every field the action changes. An action saves typing and mistakes. It is not a way to let someone do more; that is what [access rules](../system/core-acl.md) are for.

## What an action is made of

| Part | What it says | In "Renew contract" |
|---|---|---|
| Inputs (`params`) | what the person fills in, each with a type | a new end date |
| Conditions (`criteria`, optional) | what must be true, or the action is refused | the contract's status is `active` |
| Edits (`edits`) | which fields change, to an input or to a fixed value | `end_date` becomes the new end date |
| Workflows to start (`side_effects`) | which [workflows](nava-interpreter.md) start on this record | `contract_renewed` |

It needs at least one edit or one workflow. All actions of one record type are in **one document**. Publishing replaces the whole document with a new version, and old versions never change. A person always runs the newest one.

**Conditions** can be combined with `all`, `any` and `not`:

| Condition | True when |
|---|---|
| `field` | a field of the record equals, doesn't equal or is one of the given values |
| `param` | the same for an input |
| `member_of` | the person running the action is one of these people, or in one of these teams |
| `in_group_param` | the person chosen in one input is in the team chosen in another. A removed or disabled person counts as not in the team |

- **An empty field:** `ne` ("doesn't equal") is true for it; `eq` and `in` are false. So `eq null` wouldn't find an empty field, and `ne null` would be true for every record. Publishing refuses `null` in a comparison (`null_comparison`), also in the list of an `in` and for an input. For now a condition can't say "is empty" or "is filled in".
- **An input can't be compared with a field of the record.** Compare each with a fixed value instead.

The full format, with every reason a document can be refused, is in [`docs/architecture/entity-actions.md`](../../../architecture/entity-actions.md).

## Example: renew a contract

A company keeps its contracts as a record type `contract` with a `name`, a `status` (`active` or `ended`) and an `end_date`. Contracts must be renewed with a new end date, only while they are active, and each renewal starts the workflow `contract_renewed`.

The requests and answers below are from the [S80 acceptance run](../../../acceptance/S80/fresh-stack-run.txt) on a fresh stack. Only the made-up suffixes in the names of the type and the workflow are left out, and `$ID` stands for the contract's id.

### 1. Try the publish

The administrator sends the document with `?dry_run=true`. Every check runs and nothing is stored. `If-Match: W/"0"` means "this type has no actions yet".

```
PUT /api/v1/entity-types/contract/actions?dry_run=true
If-Match: W/"0"
Idempotency-Key: <any new key>
```

```json
{
  "format": "nava.actions/v1",
  "actions": {
    "renew_contract": {
      "title": "Renew contract",
      "params": {
        "type": "object",
        "additionalProperties": false,
        "required": ["new_end_date"],
        "properties": { "new_end_date": { "type": "string", "format": "date" } }
      },
      "criteria": { "field": { "path": "/status", "op": "eq", "value": "active" } },
      "edits": [ { "set": { "field": "end_date", "param": "new_end_date" } } ],
      "side_effects": [ { "start_workflow": { "workflow": "contract_renewed" } } ]
    }
  }
}
```

```json
{ "version": 1, "report": { "workflows": [], "total": 0 }, "warnings": [] }
```

`version` is the number the publish would get.

### 2. Publish it

The same request without `?dry_run=true`. The answer is the same, now with `ETag: W/"1"`: send that as `If-Match` the next time. The same `Idempotency-Key` may be used, because a trial run stores none.

### 3. Renew an active contract

```
POST /api/v1/records/contract/$ID/actions/renew_contract
If-Match: W/"1"
Idempotency-Key: <a new key>

{"inputs": {"new_end_date": "2028-01-31"}}
```

```
200  ETag: W/"2"
{"action": "renew_contract", "document_version": 1, "record_id": "$ID", "version": 2}
```

Here `If-Match` is the version of the **contract**. The end date is now 2028-01-31, and the workflow started once. The answer never holds the record, because the change may have taken it out of the person's sight.

### 4. Try to renew a contract that has ended

```
422
{"type": "urn:nava:problem:action_criteria_failed", "title": "Action not possible", "status": 422,
 "code": "action_criteria_failed", "detail": "This action's conditions aren't met.", "instance": "urn:nava:request:…"}
```

The contract keeps its version and its end date, and no workflow starts.

### 5. Why did the end date change?

```
GET /api/v1/records/contract/$ID/decisions
```

```json
{ "items": [ {
    "action": "renew_contract",
    "actor_id": "01a2c54a-330b-7c37-bafa-5ac1e9ad9494",
    "at": "2026-12-30T04:52:07.370513Z",
    "document_version": 1,
    "inputs": [ { "name": "new_end_date", "value": "2028-01-31" } ],
    "inputs_truncated": false,
    "outcome": "ran",
    "record_version": 2,
    "source": "user"
} ] }
```

## The order of the checks

Everything runs in one transaction. **The first check that fails answers, and nothing is saved:** no change, no workflow, no audit entry, and the `Idempotency-Key` stays free (`TestActionRefusalsWriteNothing`).

```mermaid
flowchart TB
  K["Key already used?<br/>same answer again, or 409"] --> N["Does the record exist, can the person read it,<br/>and does the action exist? 404"]
  N --> V["Is the version given and current?<br/>428, 412"]
  V --> A["May the person write the record<br/>and every field the action changes? 403"]
  A --> I["Are the inputs valid?<br/>422 action_inputs_invalid"]
  I --> C["Do the conditions hold?<br/>422 action_criteria_failed"]
  C --> S["Save, with the same rules as any edit"]
  S --> W["Start the workflows, write the audit entries"]
```

- **404 comes first,** so nobody learns that a record exists which they can't read. An unknown action and another tenant's record get the same answer (`TestActionNotFoundIsOneAnswer`).
- **403 comes before the inputs and the conditions.** Otherwise someone who can only read a record could use "Assign to person" to find out who is in a team. It counts every field the action can change, also when its input isn't given (`TestActionNeedsEveryWriteRight`).
- **The save is an ordinary save.** The record type's own rules still apply: required fields, allowed state changes, unique values. Its refusals are those of `PATCH`, except that a person who may not write the record *as it would become* gets 403.
- **An action that only starts workflows saves the record too:** its version goes up by one.
- **An outside user can't run actions** or read decisions: 403 `external_not_allowed` (`TestActionOutsideUser`).

## Why a refusal doesn't say which condition failed

`action_criteria_failed` always has the same text. Naming the condition could tell a person something they aren't allowed to see. With "legal hold is not true", the answer would give away that the record is on legal hold.

**People from whom a condition's field is hidden are always refused.** It doesn't matter what the field holds, or whether another branch of an `any` would hold (`TestActionCriterionOnAHiddenFieldAlwaysRefuses`, `TestActionAnswersDoNotDependOnAHiddenValue`). The same goes for a field that is hidden because its [category](../system/core-masks.md#hidden-category-s59) is hidden.

So use only fields in conditions that everyone who runs the action can see. Publishing helps: the warning `criterion_field_masked` points to each action whose conditions read a field that the current access rules hide from someone. The publish still succeeds.

If a colleague is refused and you don't know why, compare the action's conditions with the record, then check whether [a mask](../system/core-masks.md) hides one of those fields from them.

## Who sees the inputs

Someone may type a value into an input that other readers of the record can't see. So only `GET …/decisions` shows inputs, and it decides for each reader:

| Where | What it shows |
|---|---|
| `GET …/{id}/decisions` | Who ran which action, when, and each input the reader may see. Needs read access to the record |
| Audit list and [export](../security/08-exports-erasure.md) | That an action ran, with `diff` `{"redacted":"diff"}`, for everyone, administrators included |
| The record's history | The changed fields, as for any edit. The action itself isn't listed |

An input is hidden, as `{"name": "…", "hidden": true}`, when one of these is true (`TestDecisionsHideWhatTheReaderMayNotSee`):

- The reader can't read one of the fields it fills.
- It fills no field, for example an input that only a condition reads.
- The record type no longer has the field, or now marks it as a secret.

**What a workflow or an AI did is left out** of `decisions` for a reader from whom any field of the record type is hidden, and so are erased entries (`TestDecisionsOfWorkflowsAndAI`). Nothing says so, and an empty list doesn't prove that no action ran ([all cases](../system/ai-run-view.md#where-else-an-ai-run-shows)). Neither can run an action yet: S81 and S40. Built by [S39](../stories/s39.md) (PR #1689).

**Today's access rules decide,** not those of the day the action ran. Administrators are no exception.

## Starting workflows

An action starts the **current version** of the workflow, on the same record, whatever the workflow's own trigger and `when` say. Publishing accepts only a workflow of the same record type.

| Case | What happens |
|---|---|
| The workflow is switched on | It starts once |
| The action's save already started it, because the workflow's own trigger and `when` fit the change | It doesn't start a second time. The audit log gets a `cascade_cycle` entry; that is expected here, not a loop |
| It already ran on this record in the same chain of automatic steps (from S81, when a workflow step runs an action) | It doesn't start again, and the audit log gets a `cascade_cycle` entry. This is what ends a loop ([cascade bounds](../system/core-cascades.md)) |
| It is [switched off](../tour/08-workflows.md#switch-a-workflow-off-s90) | It doesn't start, and there is no `cascade_cycle` entry (`TestActionSkipsAWorkflowThatIsSwitchedOff`) |

**In every case the action itself succeeds with 200, and the answer doesn't say whether a workflow started.** The key of a workflow that didn't start is kept in the action's audit entry, under `refused`, but no API route shows it. So if a workflow you expected didn't run, first check whether it is switched off.

## Publishing

Only a tenant administrator can read or publish actions: `GET` and `PUT /api/v1/entity-types/{key}/actions`, and `GET …/actions/versions/{n}` for an old version. People who may read the audit log see what each publish changed.

- **Always send the whole document.** An action that you leave out is gone from the new version.
- **Two administrators at once:** the second gets 412 and must start from the new version (`TestTwoPublishesOfActionsAtOnce`). Publishing never makes someone's save wait (`TestPublishOfActionsDoesNotBlockASave`).
- **A refused document** is 422 `invalid_actions`. It lists each problem with its place in the document and a rule, at most 100, never a value. A field, state, team, person or workflow that isn't yours is one of them; another tenant's id looks the same as an unknown one. A value that looks like a secret is `config_secret_in_content` instead, and a change that is too large `change_too_large`.
- **The report** lists the workflows that use a changed or removed action. It is always empty for now, because workflows can't use actions before S82.
- **To remove all actions,** publish `"actions": {}`.
- **Every publish is in the audit log,** as `publish` on `entity_actions`.

**A trial run** (`?dry_run=true`) makes the same checks and gives the same answer, without an `ETag`. It stores nothing: no version, no audit entry, no key (`TestActionsTrialRunChangesNoRow`).

## The two ready-made actions

Incident, request and change come with two actions. New tenants get them at onboarding; for older ones the operator runs [`nava-onboard reconcile-default-actions`](../system/nava-onboard.md#ready-made-actions-and-reconcile-default-actions-s80) once.

| Action | Inputs | Does |
|---|---|---|
| Assign to team (`assign_to_team`) | `team` | Sets the team and clears the person, who may not be in the new team |
| Assign to person (`assign_to_person`) | `team`, `person` | Sets both, only if the person is in that team |

An administrator may change or remove them like any other action. A type that has a document is never given them again.

## Limits

| What | At most |
|---|---|
| The document | 262,144 bytes, 50 actions |
| One action | 20 inputs, 20 edits, 5 workflows |
| Conditions of one action | 64 single conditions, nested 8 deep, 16 in one `all` or `any` |
| Values in one `in` list, or people and teams in one `member_of` list | 100 |
| The path of a field in a condition | 512 bytes |
| Allowed values (`enum`) of one input | 25: text, numbers, true/false or `null` |
| A number in an input, or in an input's `enum`, `minimum` or `maximum` | 32 characters, exponent from -32 to 32 |
| Paths of the values in one action's `params`, together | 65,536 bytes. An ordinary action has 4,000 to 6,000 |
| Paths of the values given in one run, together | 65,536 bytes, room for a list of about 4,700 values |

ADR-019-A3 lists the first two rows, and its erratum [ADR-019-E2](../adr/adr-019-e2.md) the others. The last three were added while building it, because without them one request could keep a server busy for a minute or more ([reasons and figures](../../../architecture/entity-actions.md#format)).

**Memory.** Each API process keeps parsed documents in a cache of 64 MiB that all tenants share (`TestDocumentsKeepToTheirLimit`). A document counts as 128 times its stored size, so two of the largest fill it. Which version is newest is read on every run, so a publish counts at once. See the risk below.

## Not built yet

- A screen for running or editing actions.
- Workflow steps that run an action, and rules that choose one (S81, S82). Until then a document with `rule_sets`, `finished_states` or `paused_states` that aren't empty is refused with `not_available`.
- Actions on linked records, and side effects other than starting a workflow: also `not_available`.
- An AI step that proposes an action (S40).

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-1595-04,AR-TICK-1595-05,AR-TICK-1646-01,AR-TICK-1646-02 -->

## Operations

<!-- gen:operations ids=getEntityTypeActions,putEntityTypeActions,getEntityTypeActionsVersion,runRecordAction,listRecordDecisions -->
