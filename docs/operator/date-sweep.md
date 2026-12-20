# Date sweep: alerts and restart

The date sweep (ADR-019 D11) is the hourly check that starts workflows whose date has come, such as "30 days before the contract's end date". It is one chain of `date.sweep` runs per tenant: each run books the next one, so the chain is only as strong as its next row. This page says what each alert means and what to do.

Nothing needs to be replayed by hand after downtime. A restarted or late sweep fires every record that came due meanwhile, once.

## Alerts

Rules: `deploy/compose/prometheus/rules/datesweep.yml`; tests: `deploy/compose/prometheus/tests/datesweep_test.yml`. None of the series carries a tenant label; the tenant is on a log line.

| Alert | Fires when | Severity | Meaning |
|---|---|---|---|
| `DateSweepChainDead` | `max(date_sweep_dead_chains) > 0` | critical | A tenant's next run is more than 10 minutes late. The chain stopped and no date workflow fires for that tenant. |
| `DateSweepStuck` | `max(date_sweep_oldest_completed_seconds) > 10800` | critical | The chain runs, but a date trigger has had no completed sweep for over 3 hours: a record keeps failing. |
| `DateSweepCheckDown` | `absent()` of either series for 5 minutes | warning | A check cannot read, so the two alerts above are blind. |

### `DateSweepChainDead`

1. Find the tenant: the `nava-purge` log line `date sweep chain dead` has `tenant_id` and `next_at`.
2. Look for why the chain stopped (the worker's `date sweep: booking the next run failed` line, a dead `date.sweep` outbox row, a Temporal outage). Fix the cause first if it is still there.
3. Restart it as that tenant's admin: `POST /api/v1/workflows/date-sweep:restart` with an `Idempotency-Key`. 200 answers `{restart_id, sweep_outbox_id}` and an audit entry `config/restart` on subject type `date_sweep` (subject id is the tenant's id) is written. The old run, if it ever starts, books nothing.
4. 409 `date_sweep_alive` means the chain is not dead (yet, or any more): nothing to do. 409 `date_sweep_absent` means the tenant has no date trigger, or its chain ended on purpose: nothing to restart.

The alert clears within about a minute of the restart.

### `DateSweepStuck`

A restart does not help: the chain is alive. A record fails every sweep, and the definition's `swept_through` stays put.

1. Search the `nava-worker` logs for `date sweep: record not fired`. Each line has `tenant_id`, `definition_id` and `record_id` and a `reason`. It never carries the date.
2. Fix what the reason names (a deleted state, a removed group, a workflow the record cannot start), or the record itself. The next hourly run picks it up.
3. A first sweep of more than 60,000 already-due records also raises this alert, because it takes several runs. It clears by itself once the sweep has caught up; there is no failing record to find.

### `DateSweepCheckDown`

`nava-purge` withdraws `date_sweep_dead_chains` and `nava-worker` withdraws `date_sweep_oldest_completed_seconds` when their read fails. Check the `date sweep dead chain check failed` line, the grants of `nava_purge` on `date_sweep_head`, and that both services are up and scraped. Until it is fixed, treat the sweep as unmonitored.

## Settings

`NAVA_DATE_SWEEP_INTERVAL` (worker): time between two runs, `1m` to `1h`, default `1h`. A value outside the range stops the worker at start.

## Rollout order

S78 (publish a workflow that starts on a date) adds no migration, no Temporal server change and no change to the stored definition format, so S77 can read what S78 stores (ADR-019 D14). The order depends on what is installed:

| Case | Rule |
|---|---|
| New, empty installation | May start directly on S78 or later. Running S77 first adds nothing. |
| Installation older than S77 | Deploy S77 (`082fd2608`) to every service first, then S78. |
| Both | The Temporal server image from `8aebd3b9a` or later goes first; an older one refuses `date.sweep`. |
| Rollback once a date trigger or `when` is published | Never below S77. On S77 the sweep keeps running, but these workflows cannot be republished, and a record type can again drop a date field that a workflow uses. |

This also covers S81 to S82, and ends when the first installation exists; from then on D-19-1 applies as written.
