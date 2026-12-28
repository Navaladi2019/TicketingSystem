---
title: "prometheus"
section: system
status: delivered
sources: [compose.yaml, deploy/compose/prometheus/prometheus.yml, deploy/compose/prometheus/rules/records.yml, deploy/compose/prometheus/tests/records_test.yml, deploy/compose/prometheus/rules/operator.yml, deploy/compose/prometheus/tests/operator_test.yml, deploy/compose/prometheus/rules/relay.yml, deploy/compose/prometheus/tests/relay_test.yml]
adrs: [ADR-027]
stories: [S103]
tests: [TestComposePublishesNoAdminPort, TestComposePublishesOnlyAllowedUIs, TestAlertRules, TestEveryPodHasARelayCheckDownRule]
---

Local metrics and alert rules. Local development only, in the `operator` profile. A firing alert shows on its Alerts page and goes to [alertmanager](alertmanager.md), which emails it.

| | |
|---|---|
| Image | `prom/prometheus:v3.7.3` |
| Networks | `internal`, `operator` |
| Listener | `:9091` |
| Host port | `127.0.0.1:9091` (`PROMETHEUS_PORT`) |
| Scrapes | `/metrics` on `:9090` of nava-core, nava-worker, nava-relay, nava-groupsync, nava-purge, nava-onboard and nava-portal, every 15 s; one-shot jobs are not scraped |
| Labels | every target has `environment` (`dev`) and `pod` (`pod1`); the relay's also has `service` |
| Sends alerts to | `alertmanager:9093` |
| DB role | none |
| Introduced by | commit `4a9f3788` (names no ticket) |
| Alert rules | every file in `deploy/compose/prometheus/rules/` (`audit.yml`, `authz.yml`, `datesweep.yml`, `groupsync.yml`, `numbering.yml`, `operator.yml`, `records.yml`, `relay.yml`); tests in `deploy/compose/prometheus/tests/`, run by `lineage.TestAlertRules` |

## Alert rules

The rules and what to do when one fires are in [traces, logs and metrics](../operations/observability.md#metrics-and-alerts).

`relay.yml` (S103, ADR-027 D7) has the eight [outage alerts](../operations/observability.md#outage-alerts-s103) and the monthly test email. **A new pod needs its own `RelayCheckDown` rule there:** a relay that is gone leaves no measurement to find it by. `TestEveryPodHasARelayCheckDownRule` fails when a pod in `prometheus.yml` has none.

On the S21 story branch, `records.yml` adds `RecordsListTotalUnknown` (ADR-006-A2 A2-7, TICK-1051): more than 5% of field-index lists in the last hour answered `total_state="unknown"`, read from the `total_state` label of `nava_records_list_indexed_duration_seconds`.

On the S21b story branch (`TICK-1006/d13-watch`), `records.yml` also adds `RecordsDataFilterListSlow` (ADR-006-A1 A1-4, TICK-1008): more than 1% of record lists with a data-field filter took over 350 ms in the last hour, for 5 minutes. It reads `1 - sum(rate(nava_records_list_data_filter_seconds_bucket{le="0.35"}[1h])) / sum(rate(nava_records_list_data_filter_seconds_count[1h]))`, summed over `row_acl` and every instance, guarded against zero traffic. The series has only the `row_acl` label, so the alert never names a tenant. **From the alert to the tenant:** search the nava-core logs (OpenObserve, Logs view) for `records list slow` over the alert's hour and group by `tenant_id` and `entity_definition_id`; the line never carries the field or the value. R-a triggers only when one tenant's own p95 in those lines is also over 350 ms for 1 h. The full runbook is on [traces, logs and metrics](../operations/observability.md#field-index-s21-story-branch). The tests (fires at 2%, silent at 0.5%) are in `records_test.yml`.

## Boundary it enforces

No ADR-001 section 1 invariant. It reads the admin listeners over `internal`, so they never need publishing: `TestComposePublishesNoAdminPort`.

[Back to the system map](index.md)
