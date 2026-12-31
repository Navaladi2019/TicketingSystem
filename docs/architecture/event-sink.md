# The records EventSink (P3-42)

`internal/records/pipeline/eventsink` is the pipeline's `EventSink` from S11b on
(PLAN-003 D-3-14, S11b contract D-3-29). The API's pipeline uses it. The worker
has no pipeline until P3-43's `RecordWriter` adapter, which must use it too.
It runs in the write's transaction, so a failure rolls the write back.

## What one write does

```mermaid
sequenceDiagram
    participant P as pipeline.Write
    participant S as eventsink.Sink
    participant C as cascade
    participant O as outbox
    P->>S: RecordChanged(tx, Event)
    S->>S: current versions of workflows that are on, triggered by<br/>(entity, op) or date.due, with the stored trigger and tenants.time_zone (one query)
    loop each triggered definition, by id
        alt date.due
            S->>S: create, or this write changed the date, and it is due today
            S->>O: datesweep.Fire (see below)
        else when is false after the write
            S->>S: nothing, no audit
        end
        S->>C: ClaimStart(record, definition)
        alt claimed
            S->>O: EnqueueStart: nava.interpreter:<outbox id>,<br/>{definition_version_id, record_id}
            O->>O: outbox + workflow_ref + workflow_cause (ref = own id)
        else repeat in this cascade
            S->>P: AuditSuppressed (cascade_cycle)
        end
    end
    S->>S: open refs on the record with record_changed_signal_id set,<br/>except Event.WorkflowRef
    loop each waiting run
        S->>O: EnqueueSignal(ref): nava.interpreter.signal, {signal}
        O->>O: outbox + workflow_cause (ref = the run)
    end
```

- **Starts.** `target_key` is `nava.interpreter:<outbox id>` (D-3-13 as amended
  on 2026-11-01). The causation is the record's, read by `ClaimStart`.
- **Signals.** Only runs whose `NextStep` left them waiting on the
  `record_changed` signal get one (R9). The run whose own write this is
  (`Command.WorkflowRef`, which only a system writer may set) never does. A run
  that closes between the lookup and the enqueue is skipped. The signal
  carries the write's causation.
- **Creates.** A create has no run on its record yet. The sink's trigger check
  is a column of the prefetch's existing entity-type read
  (`pipeline.CreateTriggerQueuer`), so it costs no statement and no trip. If the create fires
  no definition, the sink is not called,
  and an `InsertAtCommit` create keeps its 4 round trips (TICK-692,
  TODO-S10-02).

## `when` and dates on a save (ADR-019 D10, D11, TICK-1576)

- **`when`.** A `record.created` or `record.updated` trigger with `when`
  starts only if it holds on the record's values after the write
  (`Event.Values`: the effective values, defaults applied, not masked). False
  claims nothing and audits nothing. It is not edge-triggered: every write
  that leaves it true starts again.
- **Already due when saved.** A `date.due` trigger fires on a create, or on a
  write that changed its date (the same date sent again is no change), when
  date + offset is on or before today in the tenant's time zone. It calls
  `datesweep.Fire` with `cascade.ClaimStart`, never a root claim, so the start
  keeps the write's cause and depth (I9). `Fire` writes one
  `date_trigger_fired` row per (record, definition, date): `skipped` when
  `when` is false, `refused` (plus the `cascade_cycle` entry) when the claim
  is a loop, `started` otherwise. A row already there means nothing happens.
  `sweep_from` limits sweeps only.
- **Cost.** `Event.Values` decodes on its first call, so a write that fires
  no `when` and no date trigger pays nothing for it.
- **Errors.** A stored trigger the code can't read, or an unknown time zone,
  rolls the write back.

## Causation (Security condition, TICK-88)

`outbox.EnqueueStart` and `outbox.EnqueueSignal` are the only ways to enqueue a
row an interpreter run acts on. Each one writes the row's `workflow_cause` row
in the same transaction, copied from the row itself, never from a `Command`
field. The relay never writes it.

The interpreter carries `StepRef.Cause`, the outbox id of the delivery that
last resumed the run. `workerguard.ResolveCause` reads that row under RLS. It
refuses the row unless `ref_outbox_id` is the run's own ref, taken from the
workflow id, and it returns origin and depth + 1. It takes no `RunInput`,
`Delivery` or `StepRef` value. P3-43's `RecordWriter` calls it.

## Waiting state

`NextStep` calls `WaitTracker.SavePosition` before it returns a
Directive. A `wait_signal` on `record_changed` sets the signal id, and any
other Directive clears it. `workerguard.WaitTracker` updates the calling run's
own `workflow_ref` row as `nava_worker`.

## Payload allow-list (AR-041)

`outbox.ValidateKindPayload` runs in every `Enqueue*` function and in the
relay. A row of a listed kind carries exactly its listed keys:

| Kind | Keys |
| --- | --- |
| `nava.interpreter` (start) | `definition_version_id`, `record_id` |
| `nava.interpreter.signal` (signal) | `signal` |
| `audit.seal` (start) | none |

The relay dead-letters any other row of these kinds as `invalid_payload`.

## Tests

- `internal/records/pipeline/eventsink_integration_test.go`: starts, the
  cascade-cycle suppression, signals only to waiting runs and never to the
  writer, a `workflow_cause` row for every interpreter-bound row, and CI-10
  (g) `TestCI10_G_SignalPingPongBetweenTwoRunsStopsAtDepth9`.
- `internal/workerguard/cause_integration_test.go`: the resolver and the wait
  tracker under RLS.
- `internal/outbox/outbox_test.go`, `internal/relay/dispatch_test.go`: the
  allow-list at enqueue and at the relay.
- `internal/workflow/interp/cause_test.go`: `NextStep` wait state and
  `StepRef.Cause`.
