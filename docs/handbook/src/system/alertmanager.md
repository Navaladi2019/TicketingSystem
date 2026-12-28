---
title: "alertmanager"
section: system
status: delivered
sources: [compose.yaml, deploy/compose/alertmanager/alertmanager.yml, deploy/compose/prometheus/prometheus.yml, deploy/compose/compose.portal.yaml, docs/operator/temporal-outage.md, docs/pins.md]
adrs: [ADR-027]
stories: [S103]
tests: [TestAlertmanagerConfig, TestAlertmanagerTellsTwoPeople, TestOutageAlertsNameTheirRunbook, TestComposePublishesOnlyAllowedUIs]
---

Emails Prometheus's alerts to two people. Local development only, in the `operator` profile; production will run its own copy with real addresses (TICK-1814).

| | |
|---|---|
| Image | `prom/alertmanager:v0.35.1`, pinned by digest in `docs/pins.md`; Quay is its only source |
| Networks | `internal`, `operator` |
| Listener | `:9093` (web page and API, no sign-in) |
| Host port | `127.0.0.1:9093` (`ALERTMANAGER_PORT`) |
| Gets alerts from | [prometheus](prometheus.md), every rule file |
| Sends through | `mail-catcher:1025`, without TLS; read the emails on `http://localhost:18084` |
| DB role | none |
| Introduced by | S103 (TICK-1804), ADR-027 D7 |

**The mail catcher is not in `compose.yaml`.** It comes with the overlay `deploy/compose/compose.portal.yaml` ([how to start it](../operations/local-stack.md#variants)). Without it Alertmanager runs, but its emails fail.

## Who gets what, and when

Both test addresses, `alerts-1@nava.test` and `alerts-2@nava.test`, get every alert. Each has its own entry, so a refused address doesn't hold up the other's email.

| Severity | Repeated while it lasts |
|---|---|
| `critical` | every 4 hours |
| `warning` | every 24 hours |
| `test` (the monthly `AlertEmailTest`) | sent once: it is true for one hour |

- Alerts are grouped by name, environment and pod. The first email leaves 30 seconds after the alert fires.
- When an alert ends, both get a `[RESOLVED]` email. It can take up to 5 minutes, because Alertmanager reports changes to a group every 5 minutes.
- What each alert means: [traces, logs and metrics](../operations/observability.md#metrics-and-alerts). What to do in an outage: [the runbook](../../../operator/temporal-outage.md).

## What production changes

In its own copy of `alertmanager.yml`: the two addresses, the mail server and sender, TLS on, and the user name with a password **file** (`smtp_auth_password_file`). No real address or password goes into this public repository.

## Known limits

- **Nothing watches Alertmanager itself.** If it stops, no email says so. ADR-027 D8 has staging watch it (S107, not built).
- **One instance,** so clustering is off.

## Boundary it enforces

No ADR-001 section 1 invariant. No alert carries a tenant's id or name; the relay's log line names the tenant.

[Back to the system map](index.md)
