---
title: "Outbox"
section: database
status: delivered
tables: [outbox]
adrs: [ADR-001, ADR-027]
stories: [S103]
sources: [docs/data/outbox-payload-check.md, docs/data/purge-indexes.md, docs/data/platform-tables.md, db/migrations/20261226203312_outbox_retrying_index.sql, internal/relay/monitor.go]
tests: [TestMonitorPlans]
---

A write that must start or signal a workflow inserts an `outbox` row in its
own transaction (ADR-001 D22). The relay (`nava_relay`) is the only process
that starts workflows. It reads pending rows of every tenant through
`outbox_relay_select`, an allow-listed policy with no tenant test, and takes
the tenant only from the row. Payloads carry references, never record
content; a `CHECK` enforces the payload keys. `dedupe_key` stops a duplicate
start, and `target_seq` orders signals per target.

`nava_purge` deletes dispatched rows after 7 days and dead rows after 30,
through paired `SELECT` and `DELETE` policies with the same expiry
predicate.

**Index `outbox_retrying_created` (S103, TICK-1803).** Every 60 seconds the
relay looks for the oldest unsent row that has failed at least once
([why](../system/nava-relay.md#what-it-reports-s103)). The index is on
`created_at` and holds only pending rows with `attempts >= 2`, so it is almost
empty in normal running and a first attempt never writes to it. It doesn't
start with `tenant_id`, because the relay reads every tenant. During an
outage, with 150,000 failing and 200,000 sent rows, the Postgres specialist
measured 0.03 ms with it and about 200 ms without (PostgreSQL 16.10, 1 CPU;
`docs/adr/ADR-027/spikes/postgres/round-1/`). With almost nothing pending,
both take about 0.03 ms. `attempts >= 2` must stay a
literal in the query: with a parameter PostgreSQL can't use the index
(`TestMonitorPlans`).

## Diagram

<!-- gen:er area=outbox -->

## Tables

<!-- gen:tables area=outbox -->
