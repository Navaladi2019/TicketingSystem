---
title: "nava-purge"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-purge/main.go, db/grants.yaml, internal/purge/purge.go, db/migrations/20261113210800_record_counters_purge.sql, db/migrations/20261224100000_portal_tables.sql, db/migrations/20261225100000_external_connection.sql, db/migrations/20261227190100_outbox_purge_taken_signals.sql, docs/data/purge-indexes.md, internal/purge/agent.go, docs/data/ai-tables.md]
adrs: [ADR-001, ADR-004, ADR-005, ADR-012, ADR-017-E2, ADR-021, ADR-012-E6]
stories: [S18, S36, S70, S71, S37]
tables: [idempotency_keys, outbox, workflow_ref, record_counters, external_challenge, external_bot_proof, external_session, external_login_state, tenant_ai_settings, agent_run, agent_turn, agent_action, ai_suggestion, agent_run_key, agent_payload]
packages: [cmd/nava-purge, internal/purge]
invariants: [I3]
tests: [TestT13PurgeRoleCannotWidenItsReach, TestT13PurgeDeletesExpiredRowsOfTwoTenants, TestP610PurgeDeletesExpiredPeriodCountersOnly, TestP610PurgeBatchesCounterRows, TestP610PurgeRoleReachOnCounters, TestTICK1534Purge, TestT13PurgeRoleHasOnlyThirtyPolicies, TestCI13_PurgeKeepsASignalUntilItIsTaken, TestTICK1589PurgeNeverLeavesASignalWithoutItsRun, TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes, TestT146PurgeStatementsUseTheirIndexes, TestTICK1348PurgeOnlyEndedRunsPastRetention, TestTICK1348PurgeKeepsTheRows, TestTICK1348PurgeFinishesAnInterruptedPass, TestTICK1348PurgeLateTextDuringTheKeys, TestTICK1348PurgeRoleLimits]
---

The retention purge: on a ticker, deletes expired `idempotency_keys`, `outbox` and `workflow_ref` rows and expired period counters in `record_counters` (S18), deletes outside users' expired sign-in rows (S70, S71), deletes the AI's texts and keys (S37), and counts dead audit seal lineages. It does not use Temporal and holds no certificate.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:9090` admin only |
| Host port | none (tunnel 19095) |
| DB role | `nava_purge` through PgBouncer |
| Talks to | pgbouncer; otel-collector |
| Introduced by | PLAN-001 T13 (TICK-143) |

## Signals stay until taken (S36)

[S36](../stories/s36.md) (ADR-021, TICK-1589, PR #1540). A run can wait up to 30 days at one step, so a signal can be sent and still not be taken after 7 days. Deleting it would lose it if the customer is moved to another copy of the platform.

| Row | Deleted when |
|---|---|
| A signal to an interpreter run | dispatched more than 7 days ago, **and** its run took it (`target_seq <= signal_taken_seq`) or is closed |
| Any other dispatched `outbox` row | dispatched more than 7 days ago |
| A dead `outbox` row | dead for more than 30 days |
| A `workflow_ref` row | closed more than 30 days ago, **and** none of its signals is due for purge |

- **Order:** a run waits for its signals that are due, because a dispatched signal is deleted only while its run can be found (`TestTICK1589PurgeNeverLeavesASignalWithoutItsRun`). A signal that went dead less than 30 days ago is not due, so its run can go first. That is harmless: a dead signal is deleted by its age alone. A signal with no run or a malformed key is kept for good.
- **What the role sees:** every run of every tenant, open ones too, but only its key, `closed_at` and `signal_taken_seq`. It still deletes only closed ones (`TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes`).
- **Plans:** no new index; each extra check is one index lookup per row (`TestT146PurgeStatementsUseTheirIndexes`). Every batch looks at the kept signals again, so many of them slow the purge for all tenants (AR-TICK-1589-01, Low). Nothing was timed at volume.

## Period counters (S18)

Since S18 a dated number format (`{yyyy}{MM}`) starts a new `record_counters` row each period, with `period_end` set. ADR-005 §4.3 makes their purge mandatory, so the table does not grow without bound.

- The batch `DELETE` takes up to one batch of rows whose `period_end` is more than 2 days past, through the partial index `record_counters_period_end`. The grace is fixed, not a window: it exceeds the widest UTC-offset span (26 h), so a tenant time-zone change cannot reopen a purged period.
- Rows with `period_end` NULL (the default scope, date-free formats, and recurring keys such as `{MM}` with no year) never match, so they are never purged: a restarted counter would hand out numbers already issued.
- The role sees exactly the rows it may delete: paired `SELECT` and `DELETE` policies on one predicate, pinned in the ADR-001 A.3 allow-list. Its grant is `SELECT` on the key columns and `period_end`, and `DELETE`; never `next`.

## Sign-in rows (S70)

[S70](../stories/s70.md) (TICK-1534, [ADR-017-E2](../adr/adr-017-e2.md) E2-1). On the same ticker (`NAVA_PURGE_INTERVAL`, one hour by default):

| Table | Deleted when |
|---|---|
| `external_challenge` | 24 hours after it was created, **not** when its code expires: until then it counts toward the ten codes a day |
| `external_bot_proof` | expired |
| `external_login_state` | expired: a company sign-in under way lives 10 minutes ([S71](../stories/s71.md)) |
| `external_session` | expired. A session that is only idle stays until then, and is refused meanwhile |

The windows are fixed, like their policies. On these tables the role reads only the keys and the expiry column. If the purge stops, nothing expired starts working again: the sign-in service and the session check test the time themselves.

## The AI's texts and keys (S37)

[S37](../stories/s37.md) (TICK-1348, PR #1634, [ADR-012-E6](../adr/adr-012-e6.md) E6-5). No agent runs before S38, so there is nothing to delete yet.

**Which runs are due:** those that have ended, once the customer's retention has passed: `turn_text_retention_days`, 30 without a setting, 0 for the next pass. One database policy decides that, so even a `DELETE` without a condition can't touch an open run (`TestTICK1348PurgeOnlyEndedRunsPastRetention`).

| Order | What | How |
|---|---|---|
| 1 | Texts | Rows of `agent_payload` are deleted. The text in `agent_turn.content`, `agent_action.target` and `ai_suggestion.payload` is set to empty |
| 2 | Keys | Rows of `agent_run_key` are deleted, up to 50 in one transaction |

- **The rows stay** (`TestTICK1348PurgeKeepsTheRows`): who ran, what it cost, what was decided, and the hashes. A run is never deleted, or a retry could start its agent a second time.
- **A text stored while the keys go** saves its key for now. The next pass deletes both (`TestTICK1348PurgeLateTextDuringTheKeys`).
- **An interrupted pass** is finished by the next one (`TestTICK1348PurgeFinishesAnInterruptedPass`).
- **The role never reads a text or a key** (`TestTICK1348PurgeRoleLimits`).
- **Not timed at volume.** For each batch it can read all of `agent_run`, which only grows ([known limits](../../../data/ai-tables.md#indexes)).

## Boundary it enforces

**I3.** `nava_purge` may delete only expired rows and read only the columns that decide that: `TestT13PurgeRoleCannotWidenItsReach`. It has thirty policies (`TestT13PurgeRoleHasOnlyThirtyPolicies`). On counters, `TestP610PurgeRoleReachOnCounters` and `TestP610PurgeDeletesExpiredPeriodCountersOnly`.

[Back to the system map](index.md)
