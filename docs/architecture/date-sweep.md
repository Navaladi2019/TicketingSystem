# The hourly date sweep (ADR-019 D11, TICK-1577)

Code: `internal/datesweep` (`chain.go`, `sweep.go`, `workflow.go`,
`activities.go`, `metrics.go`), `internal/outbox/datesweep.go`,
`cascade.ClaimRootStart`. Tables, grants and the first plans:
[`docs/data/date-triggers.md`](../data/date-triggers.md).

## One chain per tenant

Each tenant has at most one live `date.sweep` run. `date_sweep_head` names
it: `next_outbox_id` is the only run allowed to book the next one.

```mermaid
sequenceDiagram
    participant P as Publish / Restart
    participant H as date_sweep_head
    participant O as outbox (date.sweep)
    participant W as date.sweep workflow
    P->>H: EnsureChain / Restart (lock head)
    P->>O: EnqueueDateSweep(version), available now
    O->>W: relay starts run (workflow id = outbox id)
    W->>H: Book: lock head, next == self?
    alt self is next and a date.due definition exists
        W->>O: EnqueueDateSweep(version+1), available now + interval
        W->>H: next = new row
    else not next (a stale or duplicate run)
        W-->>W: books nothing
    else no date.due definition
        W->>H: next = NULL (chain ends)
    end
    W->>W: Sweep (50 min, heartbeat 1 min, 3 attempts)
```

- `Book` runs first (10 s, unlimited retries, backoff capped at 1 min), so a
  failed sweep never breaks the chain. The workflow starts no child, never
  continues as new and returns nothing.
- `EnsureChain(tx, tenant)` creates the head if missing and books a run only
  when the chain has ended. `Restart(tx, tenant)` returns `ErrNoChain` when
  there is no head and `ErrAlive` when the head is not dead
  (`datesweep.DeadPredicate`); otherwise it books a run now.
- The dedupe key is `date.sweep:<version>`, so two bookers of one version
  write one row. `EnqueueAtVersion` and plain `Enqueue` refuse the kind.
- `NAVA_DATE_SWEEP_INTERVAL` sets the interval: 1 min to 1 h, default 1 h.
  Any other value stops the worker at start.

## One sweep

```mermaid
flowchart TD
    A[read zone, today, current date.due definitions that are on] --> B[window per definition]
    B --> C{records left in the run limit, 20,000?}
    C -- no --> F
    C -- yes --> D[each active definition: one page, an even share, at most 500]
    D --> E[per record: READ COMMITTED tx, lock, re-check version and due, Fire with ClaimRootStart]
    E --> C
    F[definitions read to the end with no failure and no stop] --> G[conditional finish: swept_through = today if state unchanged]
```

- **Window.** Due dates in `(max(sweep_from, swept_through - 2 days), today]`,
  shifted by the trigger's offset, on the field's index (side `rfv_ts` or a
  slot column). Today is taken once, in the tenant's zone.
- **Pages.** Each page is one `REPEATABLE READ, READ ONLY` transaction
  (`tenancy.ReadOnlySnapshot`), keyset-ordered on `(value, id)`, and skips
  records already in `date_trigger_fired` with `NOT EXISTS`. The subquery ends
  in `OFFSET 0` and the query runs under `SET LOCAL enable_sort = off`, so it
  reads the date index in order and stops at its limit (`TestSweepPagePlans`),
  except within one date on slot storage, which is read whole and sorted.
  `CountDue` (`count.go`) counts the same query for the publish answer.
- **Per record.** A READ COMMITTED transaction locks the record, checks the
  definition is still current and switched on, recomputes the due date under the current
  schema and fires through `cascade.ClaimRootStart` (a new UUIDv7 origin at
  depth 0). An architecture test allows only `sweep.go` to call it.
- **Ports.** `datesweep` does not import the records pipeline (D-3-6). It
  reads a record and audits a suppressed start through its `Records` port;
  the worker passes `recordports.DateSweepRecords`. The ADR-006 D7 exception
  is one function, not the file (ADR-019 erratum E1, TICK-1615): inside
  `pageSQL` only the literals `rfv_ts v` and `r.px_ts_1` may name the date
  index (`internal/fieldindex/d7_test.go`, `sweepPageException`). Any other
  `rfv_*`/`px_*` literal in `sweep.go` fails. The page selects only
  `(date, record id)` (`TestPageSQLSelectsOnlyDateAndRecordID`).
- **Stops.** A definition stops for the run when its field index is not
  `ready`, `promoting` or `demoting`, the index storage changed since the
  run began, the version changed, the workflow was switched off, or 1,000 records
  failed. A failed record
  is logged (step and SQLSTATE only) and counted; it does not fail the run.
- **Finish.** `swept_through` moves only for a definition read to the end
  with no failure and no stop, and only if `sweep_from`, `swept_through` and
  `last_completed_at` are still what the run read. A publish or a switch-on
  during the sweep therefore keeps its reset.
- **Off and on.** A workflow that is off is not swept, and the chain ends when
  no `date.due` workflow is on. Switching one on again starts the chain and may
  reset the state: see
  [workflow-definition.md](workflow-definition.md#on-and-off-adr-024-d5).

## The due-date bound is an index condition (P19-02 note)

The page query passes the window's due dates as parameters, so the probe of
`date_trigger_fired_pkey` carries `due_value > $lo AND due_value <= $hi` in
its Index Cond under RLS. The non-leakproof `timezone()` comparison stays a
Filter on the rows the bound already narrowed. `TestSweepPagePlans` asserts
both, as `nava_worker`, for side and slot storage.

## Metrics and logs

No metric has a tenant label.

| Metric | Meaning |
| --- | --- |
| `date_sweep_oldest_completed_seconds` | Age of the oldest `last_completed_at` among the swept definitions that are on. Withdrawn when a sample fails. |
| `date_sweep_fired_total{outcome}` | Records settled: `started`, `skipped`, `refused`. |
| `date_sweep_record_failures_total` | Records that failed. |

The per-record failure line is `date sweep: record not fired` with
`tenant_id`, `definition_id`, `record_id` and `reason`. It never carries a
field value or a date.
