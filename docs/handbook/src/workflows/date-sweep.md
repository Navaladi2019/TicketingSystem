---
title: "Date sweep (date.sweep)"
section: workflows
status: in-progress
build: production
workflows: [date.sweep]
activities: [date.sweep.Book, date.sweep.Sweep]
adrs: [ADR-019, ADR-001, ADR-001-A5, ADR-006]
stories: [S77]
invariants: [I1, I2, I6, I7, I9]
operations: [restartDateSweep]
tables: [date_sweep_head, date_sweep_state, date_trigger_fired, outbox, cascade_start, workflow_definitions, workflow_definition_versions, rfv_ts, records]
packages: [internal/datesweep, internal/outbox, internal/records/cascade, internal/records/pipeline/eventsink, internal/workflow/recordports, cmd/nava-worker, cmd/nava-purge]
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
---

Status: **built in [S77](../stories/s77.md), not switched on.** The code runs in the stack, but publishing a workflow with `on: date.due` or with `when` is still refused (`422 workflow_definition_invalid`, rule `not_available`). S78 removes the refusal one release later ([ADR-019](../adr/adr-019.md) D14), so the release before it already understands what an administrator publishes. Until then only the S77 kit, which loads a definition straight into the database, makes the sweep do anything.

## In plain words

A workflow can start on a date: "30 days before the contract's end date". Once an hour, one background job per tenant looks for records whose date has come and starts the workflow for each of them, once. A record saved with a date that is already due does not wait for the hour: the save starts it at once.

Two rules are easy to get wrong, so here they are plainly (PLAN-019 rulings C3 and C4):

- **A date value fires once per record, and changing the offset never makes it fire again.** The key is the record, the workflow and the date value (`date_trigger_fired`). Change the trigger from 30 days before to 60 days before and a contract that already fired for its end date does not fire again for the same end date. A record fires again only for a **new** date, such as a renewed contract with a later end date. Moving the date away and back to the old value does not fire twice either (`TestOffsetChangeDoesNotRefire`, `TestP1903_DateChangedAwayAndBackStartsOnce`).
- **`when` on `record.created` or `record.updated` is checked after every write, so each edit that leaves it true starts the workflow again.** It is not "only when it becomes true". If the condition is "status is active", every save of an active record starts one more run (`TestP1903_WhenOnRecordTriggers`). Changing that would need an ADR amendment. On a `date.due` trigger, `when` is checked once per date: a false `when` records the date as `skipped`, and it never fires for that date later (`TestCI19WhenFalseIsSkippedOnce`).

## The trigger

```json
"trigger": { "on": "date.due", "entity": "contract", "field": "end_date", "offset": "-P30D",
             "when": { "field": { "path": "/status", "op": "eq", "value": "active" } } }
```

- `field` is a top-level date property; `offset` is whole days, such as `-P30D` (30 days before), within ±3650 days. "Due" means date + offset is today or earlier, in the **tenant's** time zone (`tenants.time_zone`).
- `when` is optional on every trigger. It uses the condition tree of `internal/condition` (`all`, `any`, `not`, leaf `field` with `eq`, `ne`, `in`).
- Details of the parse and the limits: `docs/architecture/workflow-definition.md`.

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
- Both write one `date_trigger_fired` row per (record, workflow, date) with the outcome `started`, `skipped` or `refused`. A row already there means nothing happens, so the save and the sweep never both start it.

## One chain per tenant

Each tenant has at most one live `date.sweep` run. `date_sweep_head` names the only run allowed to book the next one.

```mermaid
sequenceDiagram
    participant P as Publish (S78) or restart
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
    else no date.due workflow left
        W->>H: next = NULL, the chain ends
    end
    W->>W: Sweep
```

| Activity | Timeouts and retries | Does |
|---|---|---|
| `date.sweep.Book` | 10 s, unlimited retries, backoff capped at 1 min | Books the next run first, so a failed sweep never breaks the chain |
| `date.sweep.Sweep` | 50 min, heartbeat 1 min, 3 attempts | Reads due records and fires them |

The workflow starts no child, never continues as new and returns nothing. The interval is `NAVA_DATE_SWEEP_INTERVAL` on `nava-worker`: `1m` to `1h`, default `1h`; any other value stops the worker at start. In S77 nothing creates a head except the kit: `datesweep.EnsureChain` exists but is not called until S78 wires it into the publish.

## One sweep

- **Window.** Due dates in `(max(sweep_from, swept_through - 2 days), today]`, shifted by the offset. The two-day overlap catches a record saved late in a day.
- **Pages.** Each page is one read-only `REPEATABLE READ` transaction, ordered on `(date, record id)`, at most 500 rows, and skips records already in `date_trigger_fired`. One run reads at most 20,000 records, shared evenly among the tenant's date workflows. The page reads the date index (`rfv_ts` or a promoted slot column) directly; this is the one exception to ADR-006 D7, recorded in ADR-019 erratum E1.
- **Per record.** A short `READ COMMITTED` transaction locks the record, checks the workflow version is still current, recomputes the due date and fires.
- **Stops.** A workflow stops for the run when its date field's index is not readable, the workflow version changed, or 1,000 records failed. A failed record is logged and counted; it does not fail the run.
- **Progress.** `date_sweep_state.swept_through` moves to today only for a workflow read to the end with no failure and no stop. A record that keeps failing therefore holds it back, and `DateSweepStuck` fires.

## Restart, alerts and metrics

If a chain stops, the tenant's date workflows stop firing. Nothing is lost: the next run fires every record that came due meanwhile, once.

| Alert | Fires when | Do |
|---|---|---|
| `DateSweepChainDead` (critical) | a tenant's next run is more than 10 minutes late (`date_sweep_dead_chains`, read by `nava-purge`) | Fix the cause, then the tenant's admin calls `POST /api/v1/workflows/date-sweep:restart` |
| `DateSweepStuck` (critical) | a date workflow has had no completed sweep for 3 hours (`date_sweep_oldest_completed_seconds`) | Find the record in the `date sweep: record not fired` log line; a restart does not help |
| `DateSweepCheckDown` (warning) | either series is absent for 5 minutes | The two alerts above are blind; check the services and `nava_purge`'s grant |

**Restart** (`restartDateSweep`, tenant admin, `Idempotency-Key` required, no body): 200 `{restart_id, sweep_outbox_id}` books a run for now and writes an audit entry `config` / `restart` on subject type `date_sweep` (subject id the tenant's id). 409 `date_sweep_alive` means the chain is not dead; 409 `date_sweep_absent` means the tenant has no chain or it ended on purpose. A refused call writes nothing. The dead test is one text, `datesweep.DeadPredicate` (`next_at < now() - interval '10 minutes'`), shared by the route and the `nava_purge` policy that feeds the alert.

No metric has a tenant label; the tenant is on the log line. Runbook: `docs/operator/date-sweep.md`.

## Tenant wall

- The relay starts the run as `t:<tenant>:date.sweep:<outbox id>`, with the tenant from the outbox row. The Temporal Authorizer lets only `nava-relay` start `date.sweep`, only on `nava-tq`, and no worker command may start it as a child or continue as it ([Temporal security](../security/05-temporal.md)).
- Every page and every record transaction runs under the tenant's RLS; `TestSweepPageNeverReadsAnotherTenant` and `TestCI10FiresOnceAndNeverSeesAnotherTenant` prove one tenant's sweep never sees another's records.
- The only cross-tenant read is `nava_purge`'s select of dead heads (`tenant_id`, `next_at`), for the alert.

## Tables

`date_sweep_head`, `date_sweep_state` and `date_trigger_fired`: see [Workflow state](../database/workflow-state.md#date-triggers-s77).
