---
title: "Traces, logs and metrics"
section: operations
status: delivered
sources: [compose.yaml, deploy/compose/README.md, deploy/compose/otel-collector/config.yaml, internal/platform/telemetry/telemetry.go, deploy/compose/prometheus/prometheus.yml, deploy/compose/prometheus/rules/audit.yml, deploy/compose/prometheus/rules/runcheck.yml, deploy/compose/prometheus/rules/authz.yml, deploy/compose/prometheus/rules/groupsync.yml, deploy/compose/prometheus/rules/datesweep.yml, docs/operator/date-sweep.md, docs/architecture/observability-notes.md, docs/architecture/nava-core-skeleton.md, .env.example, deploy/compose/prometheus/rules/operator.yml, internal/server/operator_tenant_state.go, deploy/compose/prometheus/rules/relay.yml, deploy/compose/alertmanager/alertmanager.yml, docs/operator/temporal-outage.md, cmd/nava-core/secrets.go]
adrs: [ADR-027]
stories: [S103, S85]
---

Every nava service emits three signals. Locally, all of them land in two browser UIs that `task stack:up` starts (profile `operator`).

| Signal | Leaves the service as | Lands in | Open it at |
|---|---|---|---|
| Traces | OTLP/HTTP push to `otel-collector`, tail-sampled | OpenObserve, Traces view | `http://127.0.0.1:5080` |
| Logs | `slog` lines on stdout, and OTLP to `otel-collector` | OpenObserve, Logs view, stream `default`; also `docker compose logs` | same |
| Metrics | Prometheus text on the admin listener `:9090/metrics` | Prometheus, scraped over `internal` | `http://127.0.0.1:9091` |

Log in to OpenObserve with `OPENOBSERVE_USER` and `OPENOBSERVE_PASSWORD`. Both have dev-only defaults; see `.env.example`.

```mermaid
flowchart LR
  svc[nava services] -- OTLP traces and logs --> col[otel-collector]
  col -- tail-sampled --> oo[OpenObserve :5080]
  prom[Prometheus :9091] -- scrape :9090/metrics over internal --> svc
  prom -- firing alerts --> am[Alertmanager :9093]
  am -- email --> you
  you([You]) --> oo
  you --> prom
```

## Find one request

Every signal carries the same ids:

| From | To | Link |
|---|---|---|
| Client | Everything | The `X-Request-Id` response header is `request_id` in the logs and `nava.request_id` on the span. An error body's `instance` is `urn:nava:request:<id>` |
| Log line | Trace | `trace_id` and `span_id` on every request log line |
| Metric | Trace | Exemplars on duration buckets carry a `trace_id` (Prometheus runs with exemplar storage on) |

In OpenObserve's Logs view, in the SQL box:

```
request_id = '<request id>'          -- one request
trace_id = '<32-hex trace id>'       -- one trace
severity = 'ERROR'                   -- by level
```

Free text: type a word in the search box, or `match_all('timeout')`. Expand a log line and choose **View Trace** to open its trace. In the Traces view, pick service `nava-core` and the time range.

**Why is this request slow?** Open its trace. The spans show each database round trip and each call to Keycloak or Temporal with its duration. The P3-36 work on the [benchmarks page](../benchmarks/index.md) reads creates exactly this way.

## Sampling

The Collector keeps 10 % of ordinary traces (`OTEL_TAIL_SAMPLE_PERCENT`). Errors and requests slower than 500 ms are always kept. Set `OTEL_TAIL_SAMPLE_PERCENT=100` when you start the stack to keep everything.

If OpenObserve is not running (a stack without the `operator` profile), the Collector logs a failed export for each batch, drops it after 5 s of retries and stays healthy.

## Metrics and alerts

- **Targets.** Prometheus, Status > Targets, job `nava`: the admin listeners of nava-core, nava-worker, nava-relay, nava-groupsync, nava-purge, nava-onboard and nava-portal. A target that is down means the service is down or its admin listener is unreachable.
- **Labels are bounded.** Metrics carry the HTTP method, status, route pattern (never the raw path), scheme, protocol and `error.type`. Tenant and user ids are never labels: to find the tenant, follow the log line.
- **Alert rules** live in `deploy/compose/prometheus/rules/`. A firing alert shows on Prometheus's Alerts page and goes to [Alertmanager](../system/alertmanager.md) (`http://127.0.0.1:9093`), which emails two test addresses. The emails arrive only when the stack runs with the mail catcher of `deploy/compose/compose.portal.yaml`.
- **Workflows can't run?** Those eight alerts have [their own table](#outage-alerts-s103) and a runbook.

| Alert | Fires when | Where to look |
|---|---|---|
| `OperatorTenantSuspended` (warning) | `operator_tenant_state_changes_total{to="suspended"}` grew in the last 15 minutes: an operator suspended a tenant ([S67](../stories/s67.md), ADR-016 D8). It is a notice, not a fault. It can miss a suspension made just before `nava-onboard` stops or just after it starts, or one whose commit reply was lost. Suspensions within 15 minutes of each other show as one alert | The nava-onboard WARN line `tenant state changed` gives `tenant_id`, `operator` and `reason_code`; then `nava-operator tenant history <id>`. Reactivations are counted (`to="active"`) but raise no alert |
| `AuditSealLag` (warning) | An audit entry has been unsealed for more than 600 s | `audit_seal_failures_total` and the nava-worker `audit seal failed` log line, which names the tenant |
| `AuditDeadLineage` (critical) | A seal lineage is more than 10 minutes overdue | The nava-purge `audit seal lineage dead` log line. Recovery is `POST /api/v1/audit/chain:reseed` |
| `AuditDeadLineageCheckDown` (warning) | The dead-lineage check has reported nothing for 5 minutes | The nava-purge `audit dead lineage check failed` log line: a lost grant, a dropped policy or a renamed column |
| `DateSweepChainDead` (critical) | `max(date_sweep_dead_chains) > 0`: a tenant's next date-sweep run is more than 10 minutes late, so no date workflow fires for it (S77, ADR-019 D11) | The nava-purge `date sweep chain dead` log line names the tenant. Fix the cause, then the tenant's admin calls `POST /api/v1/workflows/date-sweep:restart`. Runbook: `docs/operator/date-sweep.md`; see [Date sweep](../workflows/date-sweep.md#restart-alerts-and-metrics) |
| `DateSweepStuck` (critical) | `max(date_sweep_oldest_completed_seconds) > 10800`: a date trigger has had no completed sweep for 3 hours; a record keeps failing (or a first sweep of more than 60,000 due records is still catching up) | The nava-worker `date sweep: record not fired` line gives tenant, definition, record and reason. A restart does not help |
| `DateSweepCheckDown` (warning) | either date-sweep series is absent for 5 minutes, so the two alerts above are blind | The `date sweep dead chain check failed` line, `nava_purge`'s grant on `date_sweep_head`, and that nava-purge and nava-worker are up and scraped |
| `WorkflowRunNeedsAttention` (critical) | `max(run_check_need_attention) > 0`: Temporal has failed at least 5 times to continue a workflow run (ADR-024 D7) | The nava-worker `Temporal keeps failing to continue this workflow run` log line names the tenant and the run. See `docs/operator/run-check.md` |
| `RunCheckNoAnswer` (warning) | Temporal refused or did not answer a question of the hourly run check in the last 2 hours | The kind of error on the `run check: no answer from Temporal` log line |
| `RunCheckFailing` (warning) | more than 2 failed attempts of the hourly run check in 2 hours | The reason on the `run check failed` log line |
| `AuthzPolicyInvalid` (warning) | `authz_policy_invalid_total` grew in the last 10 minutes for an entity type: a stored access policy was voided and grants nothing (ADR-010 R7, S30) | The nava-core log line `authz: access policy voided, it grants nothing` names the entity type and ACL version; the explainer's `invalid` list gives the policy and pointer. Republish a valid document and file a bug on the check that let it through. Its sibling `authz_read_branches_fallback_total` has no alert; see [Core: record ACL](../system/core-acl.md#the-sp-2-branch-threshold-adr-010-d6) |
| `EntityRecordEstimatesStale` (warning) | `authz_under_estimate_age_seconds` above 10,800 s (3 hours) for 15 minutes: the nava-worker estimates job has not refreshed some tenant (S31, ADR-010-A2 A2-R3). Cost only, never rows | `entity_record_estimates_refresh_failures_total` and the nava-worker log, which names the failing tenant. With `NAVA_ESTIMATES_REFRESH_INTERVAL=0` it fires by design. See [nava-worker](../system/nava-worker.md#the-estimates-refresh-job-s31) |
| `GroupsyncOrgUnitsAboveCertified` (warning) | `groupsync_org_units_live_max` above 10,111 for 10 minutes: a tenant's live org-unit tree is larger than ADR-010-A2 is certified for (A2-7, A2-R6). Region-only lists may exceed 150 ms | Find the tenant in the nava-groupsync log line "largest live org-unit tree" (`tenant_id`, `live_org_units`), logged at INFO when the largest tenant or its count changes (TICK-1132). The line names only the largest tenant; to list all of them, as the database superuser: `SELECT tenant_id, count(*) FROM org_units WHERE deleted_at IS NULL GROUP BY 1 HAVING count(*) > 10111` (row-level security hides other tenants from the service roles). Re-decide A2-R6 with the Solution Architect. Never refuse the sync. See [nava-groupsync](../system/nava-groupsync.md#org-units-s31) |
| `GroupsyncOrgUnitsUnrooted` (warning) | `groupsync_org_closure_unrooted_units_total` grew in the last 15 minutes: some live org units have no closure self row, so no region rule sees their tickets (S31, TICK-1116). It can miss the first sample of a series that starts at 1; the WARN line repeats every cycle and covers that case | The nava-groupsync WARN line `live org units have no closure self row and are outside every region` names the tenant. Never refuse the sync. See [nava-groupsync](../system/nava-groupsync.md#org-units-s31) |
| `GroupsyncOrgClosureDriftRepaired` (warning) | `groupsync_org_closure_drift_repairs_total` grew in the last 15 minutes: group sync found the stored region tree different from the live one and repaired it (TICK-1124, trigger of AR-TICK-1118-01). It fires on a first repair after a restart. Accepted limits: a restart at 1 followed by another repair before any scrape sees 0 (a gap up to about 1 h) fires nothing, and a scrape gap longer than about 1 h can fire it with no repair; the WARN line, written once per repair, is the trace | The nava-groupsync WARN line `the stored org closure differed from the live org tree and was repaired` names the tenant. Re-look at AR-TICK-1118-01 |
| `GroupsyncTenantLagHigh` (warning) | `groupsync_lag_seconds` had an observation over 600 s in the last 5 minutes, for 15 minutes: some tenant's sync is failing or stuck (TICK-1166). While it fails the tenant's closure is not compared with the live tree, so the 1-hour limit of AR-TICK-1118-01 does not hold. The metric has no tenant label | The nava-groupsync WARN line `group sync lag over 10 minutes` names the tenant; the error line before it says why |

`authz_policy_ref_missing_total{entity_type}` (nava-worker, S32) counts workflow named-policy tests that named no policy, so denied. It has no alert and should stay at zero; a rise means a workflow names a removed or misspelt policy (ADR-010 R5). The nava-worker warning `authz: workflow policy reference names no policy, it denies` gives `entity_type`, `ref_entity_type` and `policy`, and each one has a `policy_ref_refused` audit entry ([S32](../stories/s32.md#finding-the-missing-policy-entry)).

**Secret store metrics (S85).** No tenant label, and no alert yet.

| Metric | Service | What it is |
|---|---|---|
| `nava.secrets.sealing_key` (Prometheus: `nava_secrets_sealing_key`), labels `pair` and `kek_id` | nava-core | 1 for the master key this process locks new secrets with. During a [rotation](../system/nava-secrets.md), wait until every `nava-core` shows the new id |
| `nava.secrets.no_wrap` (`nava_secrets_no_wrap_total`), by kind | none yet | A secret was asked for that nobody can open, because its wraps are gone. **Not exported yet:** the first service that opens secrets (S34, S86) must call `otel.SetMeterProvider`. Until then, `nava-secrets status` finds these |

**Region access metrics (S31).** None carries a tenant label.

| Metric | Service | What it is |
|---|---|---|
| `authz_under_list_shape_total{shape}` | nava-core | Region terms of list requests by page shape: `c3`, `walk` (the rare-type shortcut counts as `walk`) or `records`; a term whose count is driver F is also counted as `filter` (ADR-010-A5), so the sum over `shape` exceeds the number of terms. `records` is shape R of ADR-010-A3 (a concentrated type under a large subtree reads its own records). No tenant, user, unit, n or α label. A rising `records` share while the record-list p95 is above 100 ms is the trigger of A3-R5 and A3-R2 (a stale-low N̂_e, or the R count off its covering index) |
| `authz_under_filter_probe_total{outcome}` | nava-core | Region terms of lists with an eligible text filter, by the filter probe's outcome, checked in this order: `broad` (f > 2,500), `floor` (fewer than 5,000 tickets under the units), `cc` (5·f > m′), `filter` (driver F chosen). No tenant, user, field or value label. `floor` lists above 30 ms p95 reopen A5-R4; `broad` dominating for a selective field reopens A5-R6 |
| `authz_under_probe_seconds` | nava-core | Duration of each P3 probe, or of the folded probe (closure count plus P3, ADR-010-A3 A3-2) where shape R is possible. No alert. One list runs at most 16 probes of at most 20,001 records each, plus one lookup per live unit under U when the type has few records there (about 10 µs per unit, A2-7); a p95 above 25 ms for 15 minutes reopens that load ([decision](../../../delivery/decisions/2026-11-25-s31-probe-load-deferred.md), `AR-S31-05`) |
| `authz_under_estimate_age_seconds` | nava-worker | Age of the oldest per-tenant estimate refresh |
| `entity_record_estimates_refresh_failures_total` | nava-worker | Tenants whose estimate refresh failed |
| `groupsync_org_subtree_max` | nava-groupsync | Most live units under any one unit a user belongs to. No alert and no log line of its own |
| `groupsync_org_units_live_max` | nava-groupsync | Largest live-unit count of any tenant in the cycle |
| `groupsync_org_closure_unrooted_units` | nava-groupsync | Live units with no closure self row, so outside every region. Alert: `GroupsyncOrgUnitsUnrooted`, on the counter. The WARN line repeats every cycle |
| `groupsync_org_closure_drift_repairs` | nava-groupsync | Times the stored closure differed from the live tree and was repaired (not a first import, not a delta). No tenant label. Alert: `GroupsyncOrgClosureDriftRepaired` |

### Outage alerts (S103)

They say that workflows can't run ([S103](../stories/s103.md), ADR-027 D7). All eight are critical, and each email names the runbook, [`docs/operator/temporal-outage.md`](../../../operator/temporal-outage.md): **start there**. It has the steps for each alert and the time left before work is lost.

| Alert | Fires when | Look first at |
|---|---|---|
| `TemporalUnreachable` | No relay in the pod has reached Temporal for 5 minutes | Temporal, then PostgreSQL |
| `RelayLoopStalled` | The relay's last poll returned over 3 minutes ago, for 2 more minutes | Save the relay's log, then restart it |
| `RelayCheckDown` | For 5 minutes the pod has no relay, or the relay can't read the outbox. The other alerts may not see this pod meanwhile | nava-relay, then PostgreSQL |
| `RelayNotSending` | The oldest due row is over 30 minutes late and nothing was sent for 30 minutes, for 5 minutes | `outbox relay poll failed` in the relay's log; a lock on `outbox` |
| `OutboxRedeliveryLate` | A row that failed at least once is over 2 hours old, for 5 minutes | `outbox dispatch failed; row backed off` in the relay's log; Temporal's own database |
| `OutboxRedeliveryUrgent` | The same row is over 12 hours old | Decide whether the repair will be done before the row is 20 hours old |
| `OutboxOverdue` | The oldest due row is over 12 hours late, even if others go out | A very large import, or one tenant's stuck rows |
| `OutboxRowsDead` | A row was thrown away at 24 hours: the count of dead rows rose in the last 15 minutes, or a relay came back after more than 15 minutes with rows already dead | Count the dead rows; restart sealing and date sweeps |

- `AlertEmailTest` (severity `test`) is true on the 1st of each month from 08:00 to 08:59 UTC. Both people reply to its email.
- `OutboxRowsDead` can repeat an earlier loss once if Prometheus itself was down for over 15 minutes.
- The metrics behind them are on [nava-relay](../system/nava-relay.md#what-it-reports-s103). Rule tests: `deploy/compose/prometheus/tests/relay_test.yml`, run by `lineage.TestAlertRules`.

### Field index (S21, story branch)

S21 added `RecordsListTotalUnknown` (TICK-1051); S21b, on the story branch
`TICK-1006/d13-watch` and not yet on `main`, adds `RecordsDataFilterListSlow`
(TICK-1008). Both are in `deploy/compose/prometheus/rules/records.yml`; the
other signals have no rule yet and their log lines carry `alert=true`:

| Metric or log line | Meaning | Where to look |
|---|---|---|
| `nava_field_index_uncoerced_total{entity_definition}` | Values of a flagged field that did not coerce to its type, counted by the records trigger after commit and by the backfill. The label is the type's opaque id, never a tenant or value | The type's definition and the writers of that field. See [Field index](../database/field-index.md#the-uncoerced-counter) |
| `field_index_barrier_slow` and the `field index barrier slow` log line (`alert=true`) | A backfill barrier has waited 15 minutes for a transaction that was open at the flip; it keeps waiting | The long-running transaction in `pg_stat_activity`. See [Field-index backfill](../workflows/field-index-backfill.md) |
| Coordinator `Warn` line with `alert=true` and the field id | A backfill child failed; the field stays in its state and the queue moves on | nava-worker logs for that workflow id |
| `nava.records.list.indexed.duration` (Prometheus: `nava_records_list_indexed_duration_seconds`) | Duration of lists that filter on an indexed field, labelled `acl` (`open` or `narrowing`), `selectivity_band` and `total_state` (`exact`, `capped`, `unknown`; ADR-006-A2 A2-7). No tenant, field or value label. Legacy-scan lists are not in this series | Prometheus |
| `RecordsListTotalUnknown` (warning) | More than 5% of indexed lists over the last hour answered `total_state="unknown"`, for 5 minutes; no lists, no alert. The count ran past its budget (`CountBudget`, 170 ms) and `total` was `null`; the page was complete. This is the R-a signal, not an outage | See the runbook below |
| `nava.records.list.data_filter` (Prometheus: `nava_records_list_data_filter_seconds`), S21b, phases S21c | Duration of every list with an indexed data-field filter. Two labels: `row_acl` (`true` or `false`) and `phase`; no tenant, type, field or value label. `phase="request"` is the whole list, from entering `ListRecords` to the end of its transaction: **the R-a alert reads only this phase**. `page` and `count` are the store's two statements (ADR-006-A4 A4-5). `count_acquire` is the count leg's pool acquire and `BEGIN`, observed when the count ran beside the page; `count_serial` is a count that never got a leg connection and ran after the page, so its observation count is the number of serial fallbacks (ADR-006-A6, TICK-1099). The edge phases (TICK-1306) time what lies outside `request`: `serve` (the whole tenant handler chain to the response written), `auth`, `write` (encoding and writing the body) and `acquire` (every pool wait in the request). Observed only once the list query ran: a list that fails after it (timeout, store error, cursor encode error) is observed; one refused before it (`field_not_filterable`, `masked_field`, `field_not_ready`, invalid input) is not. 350 ms is a bucket edge; 25 ms steps from 50 to 200 ms resolve the 150 ms cells | Prometheus. See [Records](../database/records.md#watching-slow-filtered-lists-s21b-story-branch) and [Field index](../database/field-index.md#totals-on-a-filtered-list-adr-006-a2) |
| `nava.records.list.count_path` (Prometheus: `nava_records_list_count_path_total`), S21c | One per list that started a side count, by `path` only: `leg` (counted beside the page), `fallback` (no leg connection, counted after the page) or `cancelled` (a short first page stopped it). No tenant, field or value label (ADR-006-A6 A6-7, PR #1155) | Prometheus. Cancelled share over 50% is R-A6-2's trigger; `fallback` plus leg acquires over 25 ms above 1% of budgeted counts is ADR-006-E8 E8-3's |
| `nava.records.list.no_data_filter` (Prometheus: `nava_records_list_no_data_filter_seconds`), S21c | Lists with no filter at all, the kit's no-filter controls (TICK-1310). Same labels, phases and buckets as the data-filter histogram, in its own instrument so the R-a alert never reads it | Prometheus |
| `records list slow` (nava-core, WARN), S21b | A watched list took over 350 ms. Carries `tenant_id`, `entity_definition_id`, `op`, `row_acl`, `storage` (`side`, `slot` when every data filter is on a promoted slot, `mixed` otherwise; TICK-1226), `count` (absent when there is no total) and `duration_ms`; the context handler adds `trace_id`, `span_id`, `request_id`, `principal_id` and a second, equal `tenant_id`. Never the filter value, the field name or id, or the query | OpenObserve, Logs view. See the runbook below |
| `RecordsDataFilterListSlow` (warning), S21b | More than 1% of data-filter lists over the last hour, summed over `row_acl` and every instance, took over 350 ms (`1 -` the `le="0.35"` share of `phase="request"`), for 5 minutes; no lists, no alert. A ratio, not a p95, so fast traffic cannot hide one slow band. Half of the R-a revisit trigger (ADR-006-A1 A1-4), not an outage | See the runbook below |

**Runbook, `RecordsListTotalUnknown`** (the rule's annotation, A2-7). It is
expected after a field backfill or bulk edits that leave a poor visibility map
on the `rfv_*` tables, until autovacuum runs. Check `pg_stat_user_tables`
(`n_dead_tup`, `last_autovacuum`, `last_autoanalyze`) for the `rfv_*` tables.
If it persists more than 24 h after autovacuum has run, open the R-a / A1-6
follow-up (owner: Technical Lead, PLAN-007-A1 D-7A1-6). Until S21c, firing in production was
a trigger of `AR-S21-01`; S21c met that target and the row is closed. The
shipping budget is 170 ms
([Field index](../database/field-index.md#totals-on-a-filtered-list-adr-006-a2)).
To tell a slow count from a slow page, compare the `page` and `count` phases
of `nava_records_list_data_filter_seconds`; a rising `count_serial` rate means
counts are running after their page because the leg had no connection when
the page finished: a full count pool, a slow or failing connect, or a very
fast page. With `NAVA_COUNT_DATABASE_URL` unset, every count runs after its
page and neither `count_serial` nor `count_acquire` is recorded.

**Runbook, `RecordsDataFilterListSlow`** (the rule's annotation, A1-4). The
series has no tenant label, so go from the alert to the tenant through the
log:

1. In OpenObserve's Logs view, over the alert's hour:
   `match_all('records list slow')`, or `docker compose logs nava-core`
   locally. Group the lines by `tenant_id` and `entity_definition_id`.
2. For the tenant with the most lines, look at its `duration_ms` values. R-a
   triggers when the alert fires **and** one tenant's own p95 in those lines
   is over 350 ms for 1 h. A few slow lines spread over many tenants is
   load, not R-a.
3. `op`, `row_acl` and `count` show the shape: a broad filter under a
   narrowing ACL, or a range without one. To see the plan, expand a line and
   choose **View Trace** (`trace_id`); the field and value are not in the
   log and must not be added.
4. If R-a triggers, run the A1-6 follow-up (owner: Technical Lead, PLAN-007-A1
   D-7A1-6); the measured arms and the chosen shape are ADR-006-A3, Story S21d
   (TICK-1212).

Rule tests: `deploy/compose/prometheus/tests/records_test.yml`, run by
`lineage.TestAlertRules`. For `RecordsDataFilterListSlow` they fire at a
sustained 2% over 350 ms for 1 h and stay silent at 0.5%; the S21b kit runs
each case against a mutant of the rule as well.

## What is never in telemetry

Spans carry no client values or personal data. Logs carry no raw path, query, headers, client IP or tokens. The full list of controls and known gaps is in [observability-notes.md](../../../architecture/observability-notes.md).
