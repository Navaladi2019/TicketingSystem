---
title: "nava-relay"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-relay/main.go, db/grants.yaml, docs/architecture/outbox-relay.md, internal/relay/monitor.go, internal/relay/dispatch.go]
adrs: [ADR-001, ADR-024, ADR-027]
stories: [S103, S90]
packages: [cmd/nava-relay, internal/relay]
invariants: [I6]
tests: [TestCI6_RelayCoreWorkerOutsideAllowListDenied, TestComposeRelayService, TestRunServesTheOutageGauges, TestServeStopsEveryLoop, TestClaimEndsAfterTenSeconds, TestClaimTimeoutBehindALock, TestClaimCountsKilledRows, TestMonitorReadsAndWithdraws, TestMonitorNamesTheOldestRow, TestRetryStartRequest, TestNormalStartInputIsUnchanged, TestRetryStartWithABadStepIsDead]
---

The outbox relay: claims pending `outbox` rows of every tenant and starts or signals their workflows.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:9090` admin only |
| Host port | none (tunnel 19093) |
| DB role | `nava_relay` through PgBouncer; dispatch columns of `outbox` only |
| Talks to | temporal (start, signal, with the `nava-relay` certificate); pgbouncer; otel-collector |
| Introduced by | PLAN-001 T30b (TICK-85) |

`/readyz` follows both PostgreSQL and Temporal.

## What it reports (S103)

ADR-027 D5 and D6. The [outage alerts](../operations/observability.md#outage-alerts-s103) read these from `/metrics`. None names a tenant.

| Metric | Value |
|---|---|
| `outbox_relay_last_poll_timestamp_seconds` | When the last poll returned, with or without an error; the start time before the first one |
| `outbox_relay_oldest_due_seconds` | How late the oldest due, unsent row is; 0 with none |
| `outbox_relay_oldest_retrying_seconds` | Age of the oldest unsent row with 2 or more attempts; 0 with none |
| `outbox_relay_dispatches_total{op, outcome}` | Rows sent or settled. `outcome="dead"` now also counts a row that a claim kills for its age; before, that was only logged |

- **Two loops, started and stopped together.** The monitor reads the two row gauges at the start and then every 60 seconds, with 5 seconds for each query. It goes on when the poll loop hangs.
- **Withdrawn, not stale.** If either query fails, both row gauges disappear from `/metrics` until a read works. `RelayCheckDown` sees that.
- **Which tenant?** The log line `outbox relay backlog: oldest row` gives `tenant_id` and `outbox_id`, at most once in 10 minutes for each gauge.
- **A claim ends after 10 seconds** with `outbox relay poll failed` in the log. Before, a lock on `outbox` could hang it without a limit. If the limit hits just after the database committed, the rows come back when their 30-second lease ends.

## The start of a retried run (S90)

Since [S90](../stories/s90.md) (TICK-1884) a start of the workflow interpreter may name the step to begin at, `start_step` ([outbox](../database/outbox.md#the-start-of-a-retried-workflow-run-s90)). The relay moves it from the payload into the run's input (`TestRetryStartRequest`). A normal start is sent byte for byte as before (`TestNormalStartInputIsUnchanged`). [S88](../stories/s88.md)'s retry route writes such rows; **every relay must run S90 before that API does,** because an older one marks the row dead.

## Boundary it enforces

**I6.** Nothing starts or signals a workflow except the relay, from an outbox row. `TestCI6_RelayCoreWorkerOutsideAllowListDenied` proves each certificate is held to its own calls.

[Back to the system map](index.md)
