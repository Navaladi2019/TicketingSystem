---
title: "nava-purge"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-purge/main.go, db/grants.yaml, internal/purge/purge.go, db/migrations/20261113210800_record_counters_purge.sql, db/migrations/20261224100000_portal_tables.sql, db/migrations/20261225100000_external_connection.sql]
adrs: [ADR-001, ADR-004, ADR-005, ADR-017-E2]
stories: [S18, S70, S71]
tables: [idempotency_keys, outbox, workflow_ref, record_counters, external_challenge, external_bot_proof, external_session, external_login_state]
packages: [cmd/nava-purge, internal/purge]
invariants: [I3]
tests: [TestT13PurgeRoleCannotWidenItsReach, TestT13PurgeDeletesExpiredRowsOfTwoTenants, TestP610PurgeDeletesExpiredPeriodCountersOnly, TestP610PurgeBatchesCounterRows, TestP610PurgeRoleReachOnCounters, TestTICK1534Purge, TestT13PurgeRoleHasOnlyEighteenPolicies]
---

The retention purge: on a ticker, deletes expired `idempotency_keys`, `outbox` and `workflow_ref` rows and expired period counters in `record_counters` (S18), deletes outside users' expired sign-in rows (S70, S71), and counts dead audit seal lineages. It does not use Temporal and holds no certificate.

| | |
|---|---|
| Network | `internal` |
| Listeners | `:9090` admin only |
| Host port | none (tunnel 19095) |
| DB role | `nava_purge` through PgBouncer |
| Talks to | pgbouncer; otel-collector |
| Introduced by | PLAN-001 T13 (TICK-143) |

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

The windows are fixed, like their policies. The role reads only the keys and the expiry column, and it now has eighteen policies (`TestT13PurgeRoleHasOnlyEighteenPolicies`). If the purge stops, nothing expired starts working again: the sign-in service and the session check test the time themselves.

## Boundary it enforces

**I3.** `nava_purge` may delete only expired rows and read only the columns that decide expiry: `TestT13PurgeRoleCannotWidenItsReach`; on counters, `TestP610PurgeRoleReachOnCounters` and `TestP610PurgeDeletesExpiredPeriodCountersOnly`.

[Back to the system map](index.md)
