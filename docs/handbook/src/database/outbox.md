---
title: "Outbox"
section: database
status: delivered
tables: [outbox]
adrs: [ADR-001, ADR-012, ADR-021, ADR-024, ADR-027]
stories: [S36, S103, S90, S88]
tests: [TestTICK1345IndexStopsOnRepeatsAndReplacesInvalid, TestTICK1345RepeatedNumberIsRefused, TestCI13_PurgeKeepsASignalUntilItIsTaken, TestT146PurgeStatementsUseTheirIndexes, TestMonitorPlans, TestValidateKindPayload, TestOnlyARetryNamesAStartStep, TestRetryStartWithABadStepIsDead]
sources: [docs/data/outbox-payload-check.md, docs/data/purge-indexes.md, docs/data/platform-tables.md, db/migrations/20261227110100_outbox_interpreter_target_seq.sql, db/migrations/20261227190100_outbox_purge_taken_signals.sql, db/migrations/20261226203312_outbox_retrying_index.sql, internal/relay/monitor.go, internal/outbox/outbox.go]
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
predicate. A signal to a workflow run is kept longer if the run hasn't taken
it: see below.

## Signals to workflow runs (S36)

[S36](../stories/s36.md) (ADR-012 D11, ADR-021; PRs #1518 and
#1540):

- **Numbers.** A signal's `target_seq` comes from the run's own counter,
  `workflow_ref.signal_seq`, and a start's is 0
  ([how](../workflows/outbox-relay-worker.md#signal-numbers-s36)). The unique
  index `outbox_interpreter_target_seq` on `(tenant_id, target_key,
  target_seq)` refuses a repeated number. It covers only rows aimed at a
  `nava.interpreter` run. Negative numbers are allowed: a later move of a
  customer uses them.
- **The index migration stops** if the table already holds repeated numbers,
  and gives their count. It renumbers nothing: reset that development database.
- **Purge.** A dispatched signal goes after 7 days only if its run took it
  (`target_seq <= signal_taken_seq`) or is closed
  (`TestCI13_PurgeKeepsASignalUntilItIsTaken`). A signal whose run isn't found,
  or whose key is malformed, is kept. Dead rows go after 30 days, as before.
- **Cost.** The index adds about 210 bytes of WAL to each signal's insert
  (+30%). Nothing was timed at volume.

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

## The start of a retried workflow run (S90)

[S90](../stories/s90.md) (ADR-024 D9, TICK-1884, PR #1570). A start of
`nava.interpreter` has the payload `{definition_version_id, record_id}`. The
start of a [retried run](../workflows/nava-interpreter.md#the-start-of-a-retried-run-s90)
may have a third key, `start_step`: the id of the step to begin at.

- The relay accepts it and passes the step on. A value that isn't one
  non-nil UUID makes the row dead, with no Temporal call
  (`TestRetryStartWithABadStepIsDead`). A UUID that isn't a step of the version
  fails the run with `not_found`.
- Only `EnqueueRetryStart`, which the [retry route](../system/core-cascades.md#a-start-by-retry-s88) calls ([S88](../stories/s88.md)), writes such a
  row; every other `Enqueue` function refuses the key
  (`TestOnlyARetryNamesAStartStep`).
- An older relay marks such a row dead, so every relay and worker must run S90
  before S88's API does.

## Diagram

<!-- gen:er area=outbox -->

## Tables

<!-- gen:tables area=outbox -->
