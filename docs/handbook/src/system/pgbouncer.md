---
title: "pgbouncer"
section: system
status: delivered
sources: [compose.yaml, deploy/compose/pgbouncer/pgbouncer.ini, db/grants.yaml]
adrs: [ADR-001]
invariants: [I3]
tests: [TestGetAuthReachableOnlyByPgBouncerAuth, TestTenantNotVisibleThroughPgBouncer, TestConcurrentCreatesNumberWithoutGapsThroughPgBouncer, TestPortalPoolSizing, TestRekeyPoolSizing]
stories: [S85]
---

The connection pooler between every `nava-*` service and PostgreSQL, in transaction pooling mode.

| | |
|---|---|
| Image | `edoburu/pgbouncer:v1.24.1-p1` |
| Network | `internal` |
| Listener | `:5432` |
| Host port | none |
| Pools | `nava`, `nava_alloc` (the record-number allocator, `pool_size=4`) and `nava_count` (the list count pool, `pool_size=8`, ADR-006-A6, TICK-1099), transaction mode, and `nava_slots` (the schema backfill's job slots, `pool_mode=session`, `max_db_connections=8`, TICK-1208), all on database `nava`. The login `nava_portal` has its own `pool_size` of 5 (S70), and `nava_rekey` of 2 (S85). A session advisory lock needs a session-pooled connection: through `nava` it would stay on a pooled server connection after `Close` |
| DB role | `pgbouncer_auth`, which may only call `pgbouncer.get_auth(text)` (the `auth_query`) |
| Introduced by | PLAN-001 T02 (TICK-51) |

## What talks to it

`nava-core`, `nava-onboard`, `nava-groupsync`, `nava-relay`, `nava-worker`, `nava-purge` and `nava-portal` (S70), and the operators' command `nava-secrets` (S85). It talks to `postgres:5432`. It starts only after `migrate` completes.

**The count pool.** nava-core opens a second `nava_app` pool, `NAVA_COUNT_DATABASE_URL` (width `countMaxConns` = 8, `cmd/nava-core/countpool.go`), through `nava_count`. A data-filter list runs its budgeted count there, beside its page. It needs its own entry: the page's transaction holds a `nava` connection while the count waits, so on the same server pool a full pool would wait on itself. A count with no connection by the time its page is read runs after the page on the page's transaction. The pool is built with `tenancy.AllocPoolConfig`, so every connection is checked for `SUPERUSER` and `BYPASSRLS` (ADR-006-A6 S7). `TestCountPoolSizing` keeps `nava_count`'s `pool_size` at `countMaxConns × replicas`, and the connection budget in `docs/budgets.md` counts it: 247 of 247 at one replica. `nava_tenant_list`, the operator's tenant list (S63), has 2 of those, and `nava_portal` (S70) has 5 (`TestPortalPoolSizing`). `nava_rekey`, the key rotation (S85), took the last 2 (`TestRekeyPoolSizing`). It uses them only while an operator runs [`nava-secrets`](nava-secrets.md). **None is left:** the next story that adds a pool, S34 being the first in line, must raise `max_connections` or shrink another pool first. [ADR-016-A1](../adr/adr-016-a1.md) already decides 300. Whichever story comes first makes that change; PostgreSQL must restart for it.

## Boundary it enforces

**I3, least-privilege roles.** PgBouncer logs in only roles marked `pgbouncer_login: true` in `db/grants.yaml`: `get_auth` returns nothing for a superuser, a `BYPASSRLS` role, a replication role or `nava_migrator`. `TestGetAuthReachableOnlyByPgBouncerAuth` proves only `pgbouncer_auth` can call the lookup, and `TestTenantNotVisibleThroughPgBouncer` proves a pooled server connection never carries one transaction's tenant into the next.

[Back to the system map](index.md)
