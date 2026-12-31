---
title: "Date sweep (date.sweep)"
section: workflows
status: in-progress
build: production
workflows: [date.sweep]
activities: [date.sweep.Book, date.sweep.Sweep]
adrs: [ADR-019, ADR-001, ADR-001-A5, ADR-006, ADR-024]
stories: [S77, S78, S90, S80, S89]
invariants: [I1, I2, I6, I7, I9]
operations: [restartDateSweep, publishWorkflowDefinitionVersion, checkWorkflowDefinitionDraft, publishWorkflowDefinitionDraft, putWorkflowDefinitionState]
tables: [date_sweep_head, date_sweep_state, date_trigger_fired, outbox, cascade_start, workflow_definitions, workflow_definition_versions, rfv_ts, records]
packages: [internal/datesweep, internal/workflowdefs, internal/entitytypes, internal/outbox, internal/records/cascade, internal/records/pipeline/eventsink, internal/workflow/recordports, cmd/nava-worker, cmd/nava-purge]
sources:
  - docs/architecture/date-sweep.md
  - docs/architecture/event-sink.md
  - docs/architecture/workflow-definition.md
  - docs/data/date-triggers.md
  - docs/operator/date-sweep.md
  - docs/delivery/plan-adr-019.md
  - docs/adr/ADR-019-tenant-ontology.md
  - docs/adr/ADR-019/annex-tables-and-migrations.md
  - internal/datesweep/chain.go
  - internal/datesweep/sweep.go
  - internal/datesweep/count.go
  - internal/workflowdefs/workflowdefs.go
  - internal/workflowdefs/state.go
  - internal/entitytypes/entitytypes.go
  - internal/server/workflowdefs.go
  - docs/acceptance/S78/README.md
  - internal/datesweep/fire.go
  - internal/datesweep/workflow.go
  - internal/datesweep/activities.go
  - internal/datesweep/restart.go
  - internal/datesweep/metrics.go
  - internal/datesweep/predicate.go
  - internal/outbox/datesweep.go
  - internal/records/pipeline/eventsink/eventsink.go
  - internal/server/date_sweep_restart.go
  - deploy/compose/prometheus/rules/datesweep.yml
tests:
  - TestEnsureChainBooksTheFirstRun
  - TestCI13OneChain
  - TestBookIsFenced
  - TestCI14Restart
  - TestCI10FiresOnceAndNeverSeesAnotherTenant
  - TestCI11RenewalEditOfTheSameDateDoesNotRestart
  - TestOffsetChangeDoesNotRefire
  - TestCI15OneFailingRecordHoldsSweptThrough
  - TestCI17SweepFromIsAFloor
  - TestCI19WhenFalseIsSkippedOnce
  - TestPublishDuringSweepKeepsTheReset
  - TestRecordRecheckedUnderItsLock
  - TestSweepPageNeverReadsAnotherTenant
  - TestWorkflowBooksThenSweepsAndStartsNothing
  - TestWorkflowActivityOptions
  - TestP1903_WhenOnRecordTriggers
  - TestP1903_DateChangedAwayAndBackStartsOnce
  - TestP1903_SaveStartKeepsTheWritersCause
  - TestP1903_TodayIsTheTenantsDate
  - TestRestartDateSweepDeadChainAndReplay
  - TestRestartDateSweepAliveRefusedThenDead
  - TestRestartDateSweepAbsent
  - TestRestartDateSweepAuthAndTenantBoundary
  - TestCI14DeadChainGauge
  - TestCI14StuckGauge
  - TestP1903_CI19_FalseWhenIsDecidedOnce
  - TestP1903_CI17_EditThatKeepsTheDateStartsNothing
  - TestWorkflowPublishDryRun
  - TestWorkflowPublishDateDue
  - TestWorkflowPublishDateRefusals
  - TestWorkflowPublishDateState
  - TestWorkflowPublishDateCount
  - TestWorkflowPublishDateCountCapped
  - TestWorkflowPublishIncludeSetsTheFirstSweepWindow
  - TestWorkflowPublishOneChain
  - TestEntityTypeProtectsTheDateTriggerField
  - TestDateTriggerPublishRacesAnUnflag
  - TestCI10SaveHoldsTheRecordLockWhileASweepReachesIt
  - TestCountSQLIsThePageQuery
  - TestReadPageSetsPageOrder
  - TestSweepPagePlans
  - TestSwitchedOffIsNotSwept
  - TestSwitchedOffDuringASweepStopsTheDefinition
  - TestChainEndsWhenEveryDateWorkflowIsOff
  - TestOldestCompletedLeavesOutSwitchedOffWorkflows
  - TestSwitchedOnAgainStartsOnlyWhatItShould
  - TestWorkflowDateSwitchedOnAgain
  - TestWorkflowDraftWithADateTrigger
  - TestWorkflowDraftDoesNotRevealAMaskedDate
---

Status: **built in [S77](../stories/s77.md); [S78](../stories/s78.md) lets administrators use it**. A tenant administrator publishes a workflow with `on: date.due`, or with `when` on any trigger, through the API. Since [S87](../stories/s87.md) the console builds a workflow that starts on the day itself; an offset or a `when` condition still needs the API. S77 shipped the engine one release earlier and refused the publish, so that the release before S78 already understands every workflow stored since ([ADR-019](../adr/adr-019.md) D14).

## In plain words

A workflow can start on a date: "30 days before the contract's end date". Once an hour, one background job per tenant looks for records whose date has come and starts the workflow for each of them, once. A record saved with a date that is already due does not wait for the hour: the save starts it at once.

Two rules are easy to get wrong, so here they are plainly (PLAN-019 rulings C3 and C4):

- **A date value fires once per record, and changing the offset never makes it fire again.** The key is the record, the workflow and the date value (`date_trigger_fired`). Change the trigger from 30 days before to 60 days before and a contract that already fired for its end date does not fire again for the same end date. A record fires again only for a **new** date, such as a renewed contract with a later end date. Moving the date away and back to the old value does not fire twice either (`TestOffsetChangeDoesNotRefire`, `TestP1903_DateChangedAwayAndBackStartsOnce`).
- **`when` on `record.created` or `record.updated` is checked after every write, so each edit that leaves it true starts the workflow again.** It is not "only when it becomes true". If the condition is "status is active", every save of an active record starts one more run (`TestP1903_WhenOnRecordTriggers`). Changing that would need an ADR amendment. On a `date.due` trigger it is different: `when` is checked **once per date**, and a "no" is final ([below](#a-false-condition-is-final-for-that-date)).

## The trigger

```json
"trigger": { "on": "date.due", "entity": "contract", "field": "end_date", "offset": "-P30D",
             "when": { "field": { "path": "/status", "op": "eq", "value": "active" } } }
```

- `field` is a top-level date property; `offset` is whole days, such as `-P30D` (30 days before), within ±3650 days. "Due" means date + offset is today or earlier, in the **tenant's** time zone (`tenants.time_zone`).
- `field` must be flagged `x-nava-filterable` and have `format: date`, because the sweep finds records through that field's index.
- `when` is optional on every trigger. It uses the condition tree of `internal/condition` (`all`, `any`, `not`, leaf `field` with `eq`, `ne`, `in`).
- Details of the parse and the limits: `docs/architecture/workflow-definition.md`.

## A false condition is final for that date

**On a `date.due` trigger, `when` is decided once for each date. If it is false when the date is checked, the workflow never starts for that date, even if the condition becomes true later.**

Example, with the trigger above ("30 days before `end_date`, when `status` is `active`"):

| Day | What happens | Result |
|---|---|---|
| 1 March | A contract ending on 31 March comes due. Its `status` is `draft` | Recorded as `skipped`. Nothing starts |
| 5 March | Someone sets `status` to `active`; `end_date` stays 31 March | **Nothing starts, now or later** |
| 10 March | Someone sets `end_date` to 31 March of the next year | A new date. The workflow is checked again 30 days before it, and starts if the contract is `active` that day |

The `skipped` row in `date_trigger_fired` is permanent; no API removes it. The rule exists so that a later edit never starts an old renewal (`TestP1903_CI19_FalseWhenIsDecidedOnce` on a save, `TestCI19WhenFalseIsSkippedOnce` in the sweep).

**When you write a `when`:** test only what must be true on the due day itself. If records are often still drafts on that day, leave `when` out and test the status in a `condition` step of the workflow, for example after a `timer`.

## Publish one

`POST /api/v1/workflow-definitions/{key}/versions` (`publishWorkflowDefinitionVersion`), tenant admin only, `Idempotency-Key` required. Since [S90](../stories/s90.md) you can also publish from a saved draft: `draft:check` answers the same `date_trigger` as the trial run below, and `draft:publish` takes `include_already_due` in its body instead of the query (`TestWorkflowDraftWithADateTrigger`).

**1. Ask first (trial run).** Add `?dry_run=true`. Every check runs, nothing is stored, and the answer is **200**:

```json
{ "date_trigger": { "already_due": { "count": 1, "capped": false }, "included": false } }
```

- `count` is the records whose due day is today or earlier and that have not fired for this workflow, **whether or not `when` holds**. It is therefore the most that can start, not a forecast. It stops at 10,000 with `capped: true`.
- `already_due` is `null` for one of two reasons. The date field's index is still being built or removed: ask again when it is ready. Or the field is **masked from you**: a count on it would let you find its dates by moving the offset, so it is not given. The publish still succeeds, and the answer does not say which reason it is.
- A save that is still open when the publish commits does not see the new trigger, and the count may not see its record. If its date is already due, the default (`include_already_due` off) leaves it alone, so nothing starts for it and the count may be low by one.
- A trial run stores no idempotency key. Send it as often as you like, then use the same key for the real publish (`TestWorkflowPublishDryRun`).

**2. Choose what happens to records already due, and publish.** The answer is **201**: the new version plus the same `date_trigger`.

| Query | Records due today or earlier | Records due after today |
|---|---|---|
| nothing (the default) | left alone by the sweep | start when due |
| `include_already_due=true` | start at the next sweep, if `when` holds | start when due |

- **Left alone is not forever.** A record left alone still starts if someone saves a **different** date on it. Saving the same date again starts nothing (`TestP1903_CI17_EditThatKeepsTheDateStartsNothing`).
- **`included` in the answer** is true only if this publish really set the workflow to include them.
- **The audit entry** of the publish holds the choice (`/include_already_due` in its `diff`), so "why did old dates fire?" has an answer.
- **Reusing a key.** The query string is part of the request. Leaving `include_already_due` out and sending `include_already_due=false` mean the same thing but count as **different requests**, so the same key with the other form is 409.

**3. Publish a new version of the same workflow.**

| The new version has | What the sweep does |
|---|---|
| the same `field` and `offset` | carries on where it was; `include_already_due` has **no effect** (`included: false`) |
| another `field` or `offset` | starts over from today, or with no lower limit if you include. Dates that already fired still never fire again |
| no date trigger | stops for this workflow. The tenant's chain ends if it was the last one |

**Starting earlier can skip records.** Example: on 1 March you change `-P30D` to `-P60D`. A contract ending on 20 April was going to start on 21 March. Under the new offset it was due on 19 February, so it counts as already due and is left alone: it never starts for that date. Do a trial run first, and publish with `include_already_due=true` if the count is not 0.

To include old records after all, publish again with another `offset` and `include_already_due=true`. To keep the offset you have, publish twice in a row: first with another offset, then with the original one and `include_already_due=true`. Dates that already fired do not fire again. **Don't publish a copy under a new key:** it is a separate workflow with no history, so it starts again for records the old one already handled, and both then run for every new date.

**Refusals.** Nothing is stored:

| Answer | Rule and pointer | Why |
|---|---|---|
| 422 `workflow_definition_invalid` | `date_field_required` at `/trigger/field` | the field is missing, is not filterable, or is not `format: date` |
| same | `unknown_field` inside `/trigger/when` | a condition names a property the record type lacks |
| same | `null_comparison` at a `value`, or an element of its list, inside `/trigger/when` | a condition compares with `null`. An empty field equals nothing, not even `null` |
| same | `invalid` at `/trigger/on` | `include_already_due=true` with another trigger |
| same | `invalid` at `/trigger/offset` or inside `/trigger/when` | a malformed offset, one beyond ±3650 days, or a malformed condition |
| same | `not_available` at `linked` inside `/trigger/when` | conditions on linked records are planned but not built (S80) |
| same | `required` at `/trigger/field` or `/trigger/offset` | the property is missing |
| 403 `forbidden` | | the caller is not a tenant admin |

A malformed body reports at most 100 places, the same ones each time.

## Switch one off and on again (S90)

`PUT /api/v1/workflow-definitions/{key}/state` (`putWorkflowDefinitionState`, tenant admin). While a date workflow is off, neither a save nor the sweep starts it (`TestSwitchedOffIsNotSwept`), and a sweep that is running stops for it (`TestSwitchedOffDuringASweepStopsTheDefinition`). When the tenant's last date workflow is off, the chain ends (`TestChainEndsWhenEveryDateWorkflowIsOff`). While it is off, its date field still can't be removed or made unfilterable (`trigger_reference`), so that it still works when it is switched on again.

Switching it on again starts the chain if needed. What happens to dates that came due meanwhile depends on when it was switched off (`TestSwitchedOnAgainStartsOnlyWhatItShould`, `TestWorkflowDateSwitchedOnAgain`):

| Switched off | Records that came due while it was off |
|---|---|
| earlier the same day, in the tenant's time zone | start at the next sweep |
| on an earlier day | **don't start** |
| before the first sweep after a publish with `include_already_due` | start, as that publish asked |

To start the ones that were left out, use the two publishes described [above](#publish-one).

Since [S89](../stories/s89.md) every publish and switch-on also books the tenant's [hourly run check](run-check.md). For a date workflow, both lock `date_sweep_head` before they book the check, so the two can't deadlock.

## What happens on a renewal

A renewed contract gets a later `end_date`. That is a new date, so the workflow starts **once more** for it, if `when` holds: at once if the new date is already due, otherwise on its due day. If the date changes before its due day, only the new date counts. Nothing has to be reset.

## The date field is protected

While the **current** version of a workflow uses a date field, a new version of the record type can't remove the field, drop its `x-nava-filterable` flag or change its `format: date`. The answer is `422 trigger_reference`, with one entry per field and workflow: pointer `/definition/schema/properties/<field>` and the workflow's key in `detail`. Publish the workflow without that field first, then the record type (`TestEntityTypeProtectsTheDateTriggerField`).

The two publishes lock the same `entity_definitions` row (`FOR SHARE` for the workflow, `FOR UPDATE` for the record type), so when they race, one of them is refused (`TestDateTriggerPublishRacesAnUnflag`). A property used only in a `when` is not protected: once removed, it counts as missing.

## Two ways a date fires

```mermaid
flowchart TD
    S[record saved] --> D{date.due trigger and<br/>create, or the date changed?}
    D -- no --> X[nothing]
    D -- yes --> T{due today or earlier<br/>in the tenant's zone?}
    T -- no --> X
    T -- yes --> F[datesweep.Fire<br/>cascade.ClaimStart: keeps the write's cause]
    H[hourly date.sweep run] --> P[pages of due records<br/>not in date_trigger_fired]
    P --> R[per record: lock, re-check,<br/>datesweep.Fire with cascade.ClaimRootStart]
    F --> K[(date_trigger_fired<br/>record, workflow, date)]
    R --> K
    K --> O[started: nava.interpreter start row<br/>skipped: when false<br/>refused: a loop, audited cascade_cycle]
```

- **On a save** (`eventsink.Sink`, P19-03). A create, or a write that changed the date, whose date is already due fires in the same transaction. It claims with `cascade.ClaimStart`, so the start keeps the writer's cause and depth (I9). Sending the same date again is not a change.
- **By the sweep** (P19-04). It fires with `cascade.ClaimRootStart`, a new origin at depth 0. Only `internal/datesweep/sweep.go` may call it (an architecture test).
- Both write one `date_trigger_fired` row per (record, workflow, date) with the outcome `started`, `skipped` or `refused`. A row already there means nothing happens, so the save and the sweep never both start it, even when the sweep reaches a record while its save is still open: it waits for the record's lock (`TestCI10SaveHoldsTheRecordLockWhileASweepReachesIt`).

## One chain per tenant

Each tenant has at most one live `date.sweep` run. `date_sweep_head` names the only run allowed to book the next one.

```mermaid
sequenceDiagram
    participant P as Publish or restart
    participant H as date_sweep_head
    participant O as outbox
    participant W as date.sweep run
    P->>H: lock the head
    P->>O: EnqueueDateSweep(version), dedupe date.sweep:<version>
    O->>W: nava-relay starts t:<tenant>:date.sweep:<outbox id>
    W->>H: Book: lock, am I next?
    alt next, and a date.due workflow exists
        W->>O: next run, available in one interval
    else not next (a stale or duplicate run)
        W-->>W: books nothing
    else no date.due workflow is on
        W->>H: next = NULL, the chain ends
    end
    W->>W: Sweep
```

| Activity | Timeouts and retries | Does |
|---|---|---|
| `date.sweep.Book` | 10 s, unlimited retries, backoff capped at 1 min | Books the next run first, so a failed sweep never breaks the chain |
| `date.sweep.Sweep` | 50 min, heartbeat 1 min, 3 attempts | Reads due records and fires them |

The workflow starts no child, never continues as new and returns nothing. The interval is `NAVA_DATE_SWEEP_INTERVAL` on `nava-worker`: `1m` to `1h`, default `1h`; any other value stops the worker at start. Publishing a `date.due` version calls `datesweep.EnsureChain` in the same transaction: it creates the tenant's head if there is none and books a run only if the chain has ended, so two publishes at once still make one chain (`TestWorkflowPublishOneChain`).

## One sweep

- **Window.** Due dates in `(max(sweep_from, swept_through - 2 days), today]`, shifted by the offset. `sweep_from` is the tenant's date on the publish day, and the window excludes that day; with `include_already_due=true` it is NULL and there is no lower limit until the first complete sweep. The two-day overlap catches a record saved late in a day.
- **Pages.** Each page is one read-only `REPEATABLE READ` transaction, ordered on `(date, record id)`, at most 500 rows, and skips records already in `date_trigger_fired`. One run reads at most 20,000 records, shared evenly among the tenant's date workflows. The page reads the date index (`rfv_ts` or a promoted slot column) directly; this is the one exception to ADR-006 D7, recorded in ADR-019 erratum E1.
- **Why the query has `OFFSET 0` and `enable_sort = off`.** Together they let a page stop close to its limit instead of reading every due record. `OFFSET 0` inside the `NOT EXISTS` keeps the "already fired" test a primary-key probe per record; without it PostgreSQL may read the whole fired table. `SET LOCAL enable_sort = off` makes PostgreSQL read the date index in order and stop at the limit; without it, it may read every due record and then sort. With 20,000 records due, a 500-row page probed 500 or 501 of them in CI; the test allows up to 750 (`TestSweepPagePlans`). The trial run's count is the same query (`TestCountSQLIsThePageQuery`), and turns the setting back on at once because it runs inside the publish.
- **Known cost.** Records that have already fired are still walked past one by one, in the count and in a first sweep with "include". Nobody has measured that at 800,000 records yet (TICK-1583). On a promoted field, a page also reads every record of the date it stops in, because that index does not order records within one date. 10,000 contracts ending on the same day are therefore read again by each page that day needs.
- **Per record.** A short `READ COMMITTED` transaction locks the record, checks the workflow version is still current and the workflow on, recomputes the due date and fires.
- **Stops.** A workflow stops for the run when its date field's index is not readable, the workflow version changed, the workflow was switched off, or 1,000 records failed. A failed record is logged and counted; it does not fail the run.
- **Progress.** `date_sweep_state.swept_through` moves to today only for a workflow read to the end with no failure and no stop. A record that keeps failing therefore holds it back, and `DateSweepStuck` fires.

## Restart, alerts and metrics

If a chain stops, the tenant's date workflows stop firing. Nothing is lost: the next run fires every record that came due meanwhile, once.

| Alert | Fires when | Do |
|---|---|---|
| `DateSweepChainDead` (critical) | a tenant's next run is more than 10 minutes late (`date_sweep_dead_chains`, read by `nava-purge`) | Fix the cause, then the tenant's admin calls `POST /api/v1/workflows/date-sweep:restart` |
| `DateSweepStuck` (critical) | a date workflow has had no completed sweep for 3 hours (`date_sweep_oldest_completed_seconds`; workflows that are off are left out) | Find the record in the `date sweep: record not fired` log line; a restart does not help |
| `DateSweepCheckDown` (warning) | either series is absent for 5 minutes | The two alerts above are blind; check the services and `nava_purge`'s grant |

**Restart** (`restartDateSweep`, tenant admin, `Idempotency-Key` required, no body): 200 `{restart_id, sweep_outbox_id}` books a run for now and writes an audit entry `config` / `restart` on subject type `date_sweep` (subject id the tenant's id). 409 `date_sweep_alive` means the chain is not dead; 409 `date_sweep_absent` means the tenant has no chain or it ended on purpose. A refused call writes nothing. The dead test is one text, `datesweep.DeadPredicate` (`next_at < now() - interval '10 minutes'`), shared by the route and the `nava_purge` policy that feeds the alert.

No metric has a tenant label; the tenant is on the log line. Runbook: `docs/operator/date-sweep.md`.

## Tenant wall

- The relay starts the run as `t:<tenant>:date.sweep:<outbox id>`, with the tenant from the outbox row. The Temporal Authorizer lets only `nava-relay` start `date.sweep`, only on `nava-tq`, and no worker command may start it as a child or continue as it ([Temporal security](../security/05-temporal.md)).
- Every page and every record transaction runs under the tenant's RLS; `TestSweepPageNeverReadsAnotherTenant` and `TestCI10FiresOnceAndNeverSeesAnotherTenant` prove one tenant's sweep never sees another's records.
- The only cross-tenant read is `nava_purge`'s select of dead heads (`tenant_id`, `next_at`), for the alert.

## Tables

`date_sweep_head`, `date_sweep_state` and `date_trigger_fired`: see [Workflow state](../database/workflow-state.md#date-triggers-s77).
