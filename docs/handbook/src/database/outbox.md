---
title: "Outbox"
section: database
status: delivered
tables: [outbox]
adrs: [ADR-001, ADR-012, ADR-021]
stories: [S36]
tests: [TestTICK1345IndexStopsOnRepeatsAndReplacesInvalid, TestTICK1345RepeatedNumberIsRefused, TestCI13_PurgeKeepsASignalUntilItIsTaken, TestT146PurgeStatementsUseTheirIndexes]
sources: [docs/data/outbox-payload-check.md, docs/data/purge-indexes.md, docs/data/platform-tables.md, db/migrations/20261227110100_outbox_interpreter_target_seq.sql, db/migrations/20261227190100_outbox_purge_taken_signals.sql]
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

[S36](../stories/s36.md), story branch (ADR-012 D11, ADR-021; PRs #1518 and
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

## Diagram

<!-- gen:er area=outbox -->

## Tables

<!-- gen:tables area=outbox -->
