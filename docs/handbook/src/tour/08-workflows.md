---
title: "8. Workflows"
section: tour
status: delivered
sources: [docs/acceptance/guide/s11b.html, docs/acceptance/s28-first-routed-record.md, docs/quality/x1a-first-routed-record.md, docs/acceptance/guide/bruno/S28/S28-13.bru, docs/acceptance/guide/bruno/S11b/S11b-18.bru, docs/acceptance/guide/bruno/S11b/S11b-24.bru, docs/acceptance/s11a-workflow-interpreter.md, docs/architecture/workflow-interpreter.md, cmd/nava-worker/interp_default.go, cmd/nava-worker/interp_ports.go, internal/workflow/def/schema.json, internal/configsurface/testdata/inventory.json, internal/configsurface/doc.go, internal/configsurface/cmd/compat/main.go, docs/acceptance/S32/README.md, internal/workflow/def/def.go, internal/workflowdefs/workflowdefs.go, internal/authz/policyref.go, docs/architecture/workflow-definition.md, docs/acceptance/S77/README.md, docs/acceptance/S78/README.md, docs/acceptance/S87/README.md, api/paths/workflow-definitions.yaml, api/paths/workflow-step-types.yaml, internal/workflowdefs/check.go, internal/workflowdefs/drafts.go, internal/workflowdefs/state.go, internal/workflow/steptype/registry/registry.go, docs/acceptance/S89/README.md]
adrs: [ADR-001, ADR-003, ADR-008, ADR-010, ADR-019, ADR-024, ADR-019-A3]
stories: [S11a, S11b, S27, S28, S31, S32, S77, S78, S90, S87, S80, S89, S88]
tables: [outbox, workflow_drafts, workflow_walk_log]
operations: [publishWorkflowDefinitionVersion, listWorkflowDefinitions, listWorkflowDefinitionVersions, getWorkflowDefinitionVersion, getWorkflowDefinitionDraft, putWorkflowDefinitionDraft, deleteWorkflowDefinitionDraft, checkWorkflowDefinitionDraft, publishWorkflowDefinitionDraft, putWorkflowDefinitionState, listWorkflowStepTypes, listRecordRuns, getWorkflowRun, stopWorkflowRun, getWorkflowBoard, retryWorkflowRun]
packages: [internal/workflow/interp, internal/workflow/steptype, cmd/nava-worker, internal/configsurface]
---

## In plain words

A workflow is a set of automatic steps attached to a record: wait two days, send it to a manager if the amount is high, wait for an approval, then mark it approved. An administrator publishes a workflow for a record type, and from then on every new record of that type (or every change, if the workflow says so) starts it. The steps run in the background and change the record the same way a person would, and the record's history shows that the workflow made the change. Workflows can wait, branch on a record's values and update the record. An administrator builds them on a screen in the console, or sends the definition to the API.

## What you do

As the tenant administrator, publish a workflow definition with `publishWorkflowDefinitionVersion` (`POST /api/v1/workflow-definitions/{key}/versions`). Then create a record of the type it names (step 9) and watch the record change on its own. Or [build it on the screen](#build-one-on-the-screen-s87), without the API. To work on one in several sittings through the API, or with a colleague, [save it as a draft](#save-check-and-publish-a-draft-s90) first.

## Try it

This is the demo the S11b acceptance kit publishes on the `incident` type, which every new tenant has. It waits one minute after an incident is created, then sets its state to `in_progress`:

```sh
curl -s -X POST "$CORE/api/v1/workflow-definitions/s11b_demo/versions" \
  -H "Authorization: Bearer $ADMIN" \
  -H "Idempotency-Key: tour-s11b-demo-v1" \
  -H "Content-Type: application/json" \
  -d '{
    "format": "nava.workflow/v1",
    "trigger": {"on": "record.created", "entity": "incident"},
    "start": "wait",
    "steps": [
      {"key": "wait",   "type": "timer",         "duration": "PT1M", "next": "triage"},
      {"key": "triage", "type": "update_record", "set": {"state": "in_progress"}, "next": "done"},
      {"key": "done",   "type": "end"}
    ]
  }'
```

`$ADMIN` is the administrator's token from [the setup](index.md#before-you-start); on a tenant you onboarded yourself, use its first admin's token ([step 2](02-sign-in.md#a-newly-onboarded-tenants-first-admin)). On such a tenant `incident` is still version 1 unless you published a new version in step 6; either works.

The `timer` step is optional. Without it (`"start": "triage"`), the record routes within a second or so of the create; with it, about a minute later.

Then create an incident (step 9) as the admin or as an agent. A newly onboarded tenant has only its first admin, so create it as the admin. `short_description` is the one field you must send (`state` starts at `new`). This body works on `incident` version 1 and version 2; add `"affected_service"` only after you published version 2 from the example in step 6, because version 1 refuses fields it does not list:

```sh
curl -i -X POST $CORE/api/v1/records/incident -H "Authorization: Bearer $ADMIN" \
  -H "Idempotency-Key: tour-inc-1" -H 'Content-Type: application/json' \
  -d '{"data":{"short_description":"Printer is offline","priority":3}}'
```

Read it again after a minute with `getRecord` (`GET /api/v1/records/incident/{id}`), and its history with `getRecordHistory` (`.../{id}/history`).

## What you see

These are the checks the S11b kit makes (Bruno folder `S11b`, requests `S11b-18` and `S11b-24`). The S28 kit (Bruno `S28.10` to `S28.13`) publishes this same definition on a newly onboarded tenant and sees the same answers; it runs in CI as the stack case `s28_first_routed_record`.

- The publish answers `201` with `current: true`, `entity: "incident"` and a server-assigned id for each step (`step_ids` has `wait`, `triage` and `done`).
- About a minute after the create (the kit allows 60 to 180 s), the incident has `state: "in_progress"` and `version: 2`.
- The history entry for version 2 has `source: workflow`, `action: update`, `changed: ["/data/state"]` and no `actor_id`.

The history says that *a* workflow made the change, not *which* one: there is no definition key or version on the entry. If the type has more than one published workflow, the history alone does not tell you which wrote the change; look at the ticket's [**Workflows** card](#see-what-ran-and-stop-it-s89). The S28 timed run relies on a new tenant having one definition (finding F7).

## What happens behind it

Each record write also writes a row to a work queue (the "outbox") in the same database transaction. When a published definition's trigger matches the write, the write pipeline's event sink claims a cascade slot and queues a workflow start in that same transaction. The relay (`nava-relay`) hands the queued start to the workflow engine (Temporal), and the production worker (`nava-worker`) runs the interpreter. When the interpreter updates the record, it goes through the same write pipeline as a person, with the same checks, and the history records `source=workflow`.

- Definition versions never change once published. A run that is waiting when a new version is published finishes on the version it started with; new runs use the new one.
- A step that names a field the record type does not have is refused at publish time with `422`.
- One tenant's writes never start or signal another tenant's workflow.

Details: [workflow interpreter](../workflows/nava-interpreter.md), [outbox, relay and worker](../workflows/outbox-relay-worker.md), [S11b](../stories/s11b.md).

## Build one on the screen (S87)

Since [S87](../stories/s87.md) an administrator can do all of this in the console, in a window at least 1024 pixels wide.

1. Open **Admin**, then **Workflows** (`/admin/workflows`), and choose **New workflow**. Give it a name, say which record type starts it and when, and choose **Create draft**. With **A date is due** it starts on that day.
2. Add steps with **+** on a line, for example **Update record**, **Timer** and **End**. Select a step to fill in its form. **Outline** shows the same workflow as a list that works with the keyboard alone.
3. Wait for "Saved". The draft is the same one the API calls below use, so you can go on from another computer.
4. Choose **Check and publish**. Each problem names its step, and **Go to step** opens it. Without problems, choose **Publish version 1**. For a workflow that is switched off, the page says that the new version starts nothing until you switch it on.
5. Create a matching record. It starts the workflow.

**Switch off** and **Discard draft** are in the row's menu in the list. How it saves, and what it says when something is refused: [The admin console](../system/console-admin.md#workflows-s87).

**What the screen can't do yet**

- **In a step:** choose a field of a category, a person, a secret field, another id, a list or an object. A value set through the API is shown read-only and kept, except that a secret field's value is never shown, and a workflow that uses one can't be published. Also read-only and kept: a step with a [policy test](#the-named-policy-test).
- **The start:** change it after **Create draft**, or choose a number of days before or after a date. Set through the API, the days are shown ("30 days before Contract End date"). A `when` condition is kept, but no screen mentions it.
- **Dates:** the check page says nothing if records already due can't be counted, and the dialog for switching off doesn't say that records that came due while it was off [don't start later](../workflows/date-sweep.md#switch-one-off-and-on-again-s90), if it was switched off on an earlier day.

## Save, check and publish a draft (S90)

Since [S90](../stories/s90.md) (ADR-024 D1, D4) an administrator can save an unfinished workflow and publish it later. A workflow has **one** draft, shared by all the tenant's administrators. An auditor sees no drafts.

```mermaid
flowchart LR
  S["PUT .../draft<br/>save"] --> C["POST .../draft:check<br/>what is wrong?"]
  C -- "problems" --> S
  C -- "none" --> P["POST .../draft:publish"]
  P -- "201" --> V["new version, draft gone"]
  P -- "409: a colleague published first" --> S
```

**1. Save it.** This one has two mistakes: a timer of 0 seconds, and a step nothing leads to.

```sh
curl -i -X PUT "$CORE/api/v1/workflow-definitions/tour_draft/draft" \
  -H "Authorization: Bearer $ADMIN" -H "Content-Type: application/json" \
  -H "Idempotency-Key: tour-draft-1" -H 'If-None-Match: *' \
  -d '{
    "base_version": 0,
    "name": "Triage new incidents",
    "body": {
      "format": "nava.workflow/v1",
      "trigger": {"on": "record.created", "entity": "incident"},
      "start": "wait",
      "steps": [
        {"key": "wait", "type": "timer", "duration": "PT0S", "next": "done"},
        {"key": "lost", "type": "update_record", "set": {"state": "in_progress"}, "next": "done"},
        {"key": "done", "type": "end", "result": "triaged"}
      ]
    }
  }'
```

`If-None-Match: *` means "only if there is no draft yet". The answer has an `ETag`, which names this draft at this version. To save again, send it as `If-Match`. If a colleague saved meanwhile, the answer is 412 and says who and when. A save replaces the whole draft.

**2. Check it.** `POST .../tour_draft/draft:check` answers 200 and changes nothing:

```json
{ "problems": [
    { "step": "wait", "pointer": "/steps/wait/duration", "code": "duration_out_of_range" },
    { "step": "lost", "pointer": "/steps/lost", "code": "unreachable" } ],
  "warnings": [], "date_trigger": null, "base_version": 0, "current_version": 0,
  "open_runs": [], "open_runs_capped": false }
```

It finds what a publish would find, with the same codes ([list](../system/api-errors.md#workflow-draft-codes-s90)). For a published workflow it also counts the open runs of each version, up to 1,000.

A step or start condition that uses a field marked as secret is a problem too (`secret_field`): auditors can read a published version, and nobody should read a secret there. Only administrators can read a draft.

A condition that compares with `null` is a problem as well (`null_comparison`), in the start, a condition step or a branch case. An empty field equals nothing, not even `null`, so "is not `null`" would be true for every record.

Three things it doesn't find:

- **A value that doesn't fit its field** in an `update_record` step, such as a decimal for a whole number or "next week" for a date, or a number sent as text (`"5"`). The change is refused when the workflow runs. Only a [blank value](../system/api-errors.md#workflow-draft-codes-s90) is checked.
- **A condition whose value doesn't fit its operator.** A list under `eq` passes, and the condition is then never true; use `in` for a list. An empty list under `in` passes as well and matches no record. A number sent as text never matches a number field.
- **A field the record type doesn't have,** in a condition or a branch case.

A value that looks like a secret, such as an address with a password in it, isn't in the list of problems. If the draft has no other problem and is based on the current version, the check answers 422 `config_secret_in_content` instead of 200, as the publish would. It says where the value is, and never repeats it. Saving a draft doesn't look for secrets, so don't paste one in.

**3. Publish it.** Correct the draft, save it, then send `POST .../tour_draft/draft:publish` with the newest `ETag` as `If-Match`, an `Idempotency-Key` and the body `{}`. The answer is 201 with the new version, and the draft is gone.

- **A colleague published first:** 409 `version_changed`, with the version, the person and the time. The draft is kept. To publish yours all the same, save it with the current version as its `base_version`.
- **To discard a draft:** `DELETE .../draft` with `If-Match` and an `Idempotency-Key`.
- **Limits:** 500 drafts per tenant and about 1 MB per draft.
- **To look around:** `listWorkflowDefinitions` lists the workflows, `listWorkflowDefinitionVersions` and `getWorkflowDefinitionVersion` show old versions, and `listWorkflowStepTypes` describes each step type and its form.

## Name how it ended, and go on after a refusal (S90)

- **`result` on an `end` step** says how the workflow ended, such as `approved`. It changes nothing in the run. The ticket's [**Workflows** card](#see-what-ran-and-stop-it-s89) and the run's page show it.
- **`on_rejected` on an `update_record` step** is the step to go to when the record's own rules refuse the change, for example an illegal state change. Without it, the run fails.

```json
{ "key": "close", "type": "update_record", "set": {"state": "closed"},
  "next": "done", "on_rejected": "needs_review" }
```

Which refusals count: [Workflow interpreter](../workflows/nava-interpreter.md#a-refused-change-that-goes-on-s90).

## Switch a workflow off (S90)

```sh
curl -s -X PUT "$CORE/api/v1/workflow-definitions/s11b_demo/state" \
  -H "Authorization: Bearer $ADMIN" -H "Content-Type: application/json" \
  -H "Idempotency-Key: tour-off-1" -d '{"enabled": false}'
```

From then on it starts for no record and no date. Runs already open go on. You can still read it and publish new versions; it stays off until you send `{"enabled": true}`. Each switch is in the audit log. A workflow that starts on a date [doesn't catch up on days it was off](../workflows/date-sweep.md#switch-one-off-and-on-again-s90).

## See what ran, and stop it (S89)

**In the console:** open a ticket in the workspace. The **Workflows** card lists what ran on it. As a tenant admin or auditor, choose **View run** to see the steps. A tenant admin also gets **Stop run** while the run is open.

**Through the API:**

```sh
curl -s "$CORE/api/v1/records/incident/$ID/runs" -H "Authorization: Bearer $ADMIN"
curl -s "$CORE/api/v1/workflow-runs/$RUN" -H "Authorization: Bearer $ADMIN"
curl -s -X POST "$CORE/api/v1/workflow-runs/$RUN:stop" \
  -H "Authorization: Bearer $ADMIN" -H "Idempotency-Key: tour-stop-1"
```

- **A stopped run changes nothing more.** What it already changed stays, and you can't start it again from there.
- **Workflows that it started** go on. Stop them one by one.
- **If it had already ended,** you get 409 `run_closed`.
- **You may see less than a colleague.** If the workflow decides on a field that is hidden from you, the page stops at that step.

**When a workflow waits for a change of the ticket** (`record_changed`), only a save made after it began to wait wakes it. So check the value first, then wait ([why](../workflows/nava-interpreter.md#what-a-wait-for-a-change-sees)).

## Find failed runs, and retry one (S88)

**In the console:** open **Admin**, then **Workflows**. The list shows how many runs of each workflow failed. **See runs** opens the board: the failed runs first, then the runs at each step. Choose **View run**, correct the ticket if the page says that its change was refused, then press **Retry**. The new run starts at the step that failed.

**Through the API:** `$KEY` is the workflow's key. `$RUN` is the `id` of a failed run from the second answer.

```sh
curl -s "$CORE/api/v1/workflow-definitions/$KEY/board" -H "Authorization: Bearer $ADMIN"
curl -s "$CORE/api/v1/workflow-definitions/$KEY/board?runs=failed" -H "Authorization: Bearer $ADMIN"
curl -s -X POST "$CORE/api/v1/workflow-runs/$RUN:retry" \
  -H "Authorization: Bearer $ADMIN" -H "Idempotency-Key: tour-retry-1"
```

- **A change that was already saved** isn't made again.
- **Conditions before that step** aren't checked again, even if the ticket has changed.
- **Once per failed run.** A second try is 409 `already_retried`. If the retry fails too, retry that one.
- **Not every run can be retried.** The [other refusals](../system/api-errors.md#retry-and-board-codes-s88).

## The named-policy test

A `condition` step can test a field (`field`, `op` `eq`/`ne`/`in`, `value`) or, since [S32](../stories/s32.md), a named access policy (ADR-010 D9). The policy test asks whether the record's assignee or requester may read or change it under one policy of the entity type's access document:

```json
{ "key": "check", "type": "condition",
  "policy": { "entity_type": "incident", "name": "agents_write" },
  "who": "assignee", "op": "write",
  "then": "triaged", "else": "needs_owner" }
```

- `who` is `assignee` or `requester`; `op` is `read` or `write`. The step has either `policy`, `who` and `op`, or `field`, `op` and `value`, never both.
- `policy.entity_type` must be the trigger entity. Another type is refused at publish with `422 entity_type_mismatch` at `/steps/<key>/policy/entity_type`.
- The name is not looked up at publish. It is resolved each time the step runs, against the entity type's **current** access version, so a policy narrowed while a run waits applies from its next check. The definition version stays pinned; only the policy is live.
- A region condition (`under`, [S31](../stories/s31.md)) in the policy is answered as a record read answers it: from the person's org units and the record's org unit, read when the step runs.
- Only that one policy is asked, not the OR of every policy. The answer is "no" when the person column is empty, the person is not a live principal of the tenant, the policy is voided, or the policy does not grant `op`.
- A name the entity type does not have (including a policy only another tenant has) is "no" as well, and is also logged, counted in `authz_policy_ref_missing_total` and audited as `policy_ref_refused`. See [S32](../stories/s32.md#finding-the-missing-policy-entry) for how an admin finds the entry.

## Triggers: `when` and dates (S77)

Since [S78](../stories/s78.md) (ADR-019 D10, D11) you can publish a workflow that starts on a date, and give any trigger a condition. [S77](../stories/s77.md) built the engine one release earlier.

```json
"trigger": { "on": "date.due", "entity": "contract", "field": "end_date", "offset": "-P30D",
             "when": { "field": { "path": "/status", "op": "eq", "value": "active" } } }
```

- **`on: date.due`** starts the workflow when a date property plus the offset is today or earlier in the tenant's time zone: here, 30 days before the contract ends. The property must be filterable with `format: date`. An hourly background check, [the date sweep](../workflows/date-sweep.md), finds such records; a record saved with a date that is already due starts at once.
- **`when`** is an optional condition on any trigger (`all`, `any`, `not`, and field tests with `eq`, `ne`, `in`). A condition on linked records (`linked`) isn't built yet: 422, rule `not_available`.

Publish it in two calls to the same route:

1. With `?dry_run=true`: nothing is stored, and the answer says how many records are already due.
2. Without it, to publish. Records already due are left alone; add `?include_already_due=true` to start their workflow too.

Three things to expect:

- A date value fires **once** per record. Changing the offset never makes it fire again for the same date; a new date (a renewed contract) does.
- On a date trigger, `when` is decided **once per date, for good**. A contract that is a draft on its due day is skipped, and making it active later starts nothing for that end date. See [the example](../workflows/date-sweep.md#a-false-condition-is-final-for-that-date).
- `when` on `record.created` or `record.updated` is checked after **every** write, so each edit that leaves it true starts the workflow again. It does not mean "only when it becomes true".

While a published workflow uses a date field, the record type can't drop that field (`422 trigger_reference`). All the rules and refusals: [Date sweep](../workflows/date-sweep.md#publish-one).

If the hourly check stops for a tenant, operators get the alert `DateSweepChainDead`, and the tenant's admin restarts it with `POST /api/v1/workflows/date-sweep:restart`.

## Start one with a named action (S80)

A person can start a workflow on a record by running a [named action](../workflows/named-actions.md), such as "Renew contract", that changes fields and starts the workflow in one step. The workflow then starts whatever its own trigger and `when` say. If it is switched off, the action still works and the workflow doesn't start.

## Adding or removing a step type

The step catalog today is `condition`, `branch`, `timer`, `wait_signal`, `update_record` and `end`, with condition operators `eq`, `ne`, `in`, the condition's named-policy test (`policy`, `who`, `op` `read`/`write`, S32) and triggers `record.created`, `record.updated` and, since S78, `date.due`, each with an optional `when`. A tenant's published definition keeps working after an upgrade within a major version: the catalog is additive-only (ADR-008 D12), and the upgrade-compatibility suite (M-X2, S27) checks that on every PR.

- **Adding** a step type (since S90): its schema in `internal/workflow/def/schema.json`, its own package under `internal/workflow/steptype`, and one entry in `steptype/registry`. The registry's tests name whatever is missing. Its form then appears in `listWorkflowStepTypes` by itself.
- **Adding** a step field, operator or trigger: change `internal/workflow/def` (its `schema.json` and `Check`). A step field also needs its form control, and its way out if it names a step, in the step type's package under `internal/workflow/steptype`.
- **For both,** list the new item in `internal/configsurface/testdata/inventory.json` and add a fixture `internal/configsurface/testdata/fixtures/workflow/<name>.json` that uses it. Without them `task test` fails with `unlisted: …` or `no fixture: …`.
- **Deprecating** one: keep it in the code and in the inventory, and add `{"item": "workflow.step_types/<name>", "since": "<version>"}` to the inventory's `deprecated` list. It must stay listed and its fixture must keep parsing until the next major.
- **Removing** one: only with a new major. Raise `"major"` in the inventory and write `docs/upgrade/v<major>.md` naming the item (for example `workflow.step_types/timer`) with the migration. Otherwise `task test` fails with `removed: …` and `task lint` with `compat: removed: …`. No `docs/upgrade/` note exists yet: nothing has been removed.

What each failure line means: [Troubleshooting](../operations/troubleshooting.md#a-lint-or-test-check-fails).

## Not built yet

- The step types **Action** and **Rules** in the builder.
- Deleting a published workflow. You can [switch it off](#switch-a-workflow-off-s90).
- Retrying or stopping many runs at once, and one board over all workflows.
- An API to send a signal (such as `approve`) to a running workflow, so approvals are not a product feature yet.
- Conditions on state changes.
- The record history does not name the workflow or version that wrote a change. The **Workflows** card names the workflows that ran.
