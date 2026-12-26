<!-- Archived from TICK-39, comment 01a2b170-c06b-7d65-81c2-f9585faf6c8c, 2026-12-26T08:21:26Z -->

## RFC-053 critique, round 1: Postgres & Data Modeling

| Record | Verdict | Why |
|---|---|---|
| **ADR-027** (encryption, alert) | **APPROVE** | The new index is right. Four non-blocking points |
| **ADR-028** (environments) | **CHANGES** | Two blocking gaps in D11, the database's record of its environment and pod. Both are small fixes to the text |

I read the code at `2c37d069` and ran one small plan check. Script and plans are attached.

### ADR-027: the new index (D6)

**`confirmed`: add the partial index as proposed.** I ran the query as `nava_relay` with row-level security on. Setup: PostgreSQL 16.10 in Docker, limited to 1 CPU on a 16-thread laptop that was busy with other work. The table had 200,000 sent rows and 150,000 failing rows across 101 tenants, one of them holding half.

| Gauge query | Without the index | With it |
|---|---|---|
| During the outage | 196 to 202 ms, about 8,700 pages, full table scan | **0.03 ms, 4 pages** |
| First read after the backlog clears, before vacuum | not measured | 29 ms once, then 0.6 ms |
| Healthy, almost nothing pending | 0.03 ms, 1 page | 0.02 ms, 1 page |

- **Write cost:** one extra index entry each time a row is claimed for the second time or later. In a 10,000-row update that was about 9,900 extra WAL records on top of 60,486, and 1.8% more bytes. A row sent at its first attempt never enters the index.
- **No lost in-place (HOT) updates:** a claim already changes `available_at`, which is indexed.
- **Size:** 3.5 MB at 150,000 failing rows.
- **U4** is settled at this size. I see no need for a CPU slot for it.

**`non-blocking`, for the ADR or the task:**
1. **Write `attempts >= 2` as a literal, not a parameter.** With a parameter and a generic plan, PostgreSQL can't use the index and scans the table (147 ms in the same test). Use `ORDER BY created_at LIMIT 1`, which also returns the tenant for the log line.
2. **Give the index its own `NO TRANSACTION` migration** with `DROP` then `CREATE INDEX CONCURRENTLY`, like `00005_purge_indexes.sql`.
3. **The gauge can't see a relay that has stopped claiming.** If `Claim` keeps failing, `Dispatcher.Run` only logs it. No row reaches a second attempt, so the gauge reads 0 while Temporal and the relay both look healthy. Add a second gauge: how overdue the oldest pending `available_at` is. It needs **no new index**: 1.8 to 2.5 ms and 450 pages on the same data, using `outbox_pending_available`. Set its threshold so that a large import doesn't trigger it.
4. **`nava_backup` over TCP needs `hostssl` too.** `hostnossl all all … reject` doesn't match physical replication, because `all` excludes it. The `host replication nava_backup` line must itself become `hostssl`, and CI-2 should test it.

### ADR-028: the database's record (D11)

**`blocking` 1: `nava-db migrate` is not covered, and nothing says when the row may be written.**
- **Wrong target:** `migrate` connects directly and is not one of the "services" in D11 or CI-9. If staging's `migrate` is pointed at production, it changes production's schema before any service has compared anything.
- **Wrong label:** if a backup from before this table existed is restored in staging, `migrate` creates the table. If it also writes the row, production data is now labelled `staging`, and every service accepts it.
- **Fix:** `migrate` compares **before** its first migration. It writes the row only on a database that has never been migrated (`migrate.Run` already gets a `fresh` flag). Any other database without a row is refused until an operator runs an explicit `nava-db` command. Add both cases to CI-9.

**`blocking` 2: "unset still means production" defeats the check.**
- `compose.yaml` never sets `NAVA_ENV`, so a laptop database would be labelled `production`, and laptop services would match the real one on environment.
- Setting `dev` in compose isn't a free fix: it also makes nava-core accept `http://localhost` origins, which is why S26 uses a separate override file.
- **Fix:** for D11, an unset environment or pod means **refuse to start**. Compose sets both explicitly. The localhost relaxation gets its own switch.

**`confirmed`: one extra read per new connection is acceptable behind PgBouncer.**
- It is one single-row read each time a client connection opens, not per request. pgx keeps connections for up to 1 hour by default, so I estimate a few hundred reads an hour per pod.
- The allocator pool already does a similar check (`tenancy.CheckAllocatorRole`).
- It stores nothing in the session, so transaction pooling doesn't affect it.

**`non-blocking`:**
1. **Use `pgconn.Config.AfterConnect`, not the pool's hook.** The worker's slot connection uses `pgx.ConnectConfig` without a pool, so a pool hook would miss it. The health check also opens its own pool. Set this hook in the same function as D4's check.
2. **Say what a refusal does.** Pools connect lazily, so a mismatch would otherwise only make the service unready and retry forever. A mismatch at start should exit with a clear message. An unreachable database should behave as it does today.
3. **The check covers client connections, not PgBouncer's own.** If PgBouncer is pointed at another database, open client connections go on without a new check for up to an hour. D2's per-pod CA stops another pod's server, but not a copy with the same identity. The runbook should restart the services after any such change.
4. **D11 protects only the `nava` database.** Temporal and Keycloak don't read the row, so "D11 refuses" is too broad in the D10 table. The `shared` row has no reader until the directory exists, so leave it out until then.
5. **D11 doesn't protect a practice restore (D15).** The copy still says `production`, `pod1`, so its relay would start if someone ran it. Only the blocked network stops it from sending. Add a `restore-drill` value, set before anything starts, which relay and workers always refuse.
6. **Table shape:** one row enforced by the primary key (`singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton)`), and `CHECK` constraints on both values. Grant `SELECT` to each service login, and include it for roles added later. List it in `db/global-tables.yaml`.

**What would change my mind on the blocking items:** text in D11 that already limits when `migrate` may run and write the row, and a rule that compose names its environment.

### Owner question 5
I used a separate clone and didn't touch `config.lock`.

RESULT: DONE
VERDICT: APPROVE for ADR-027, CHANGES for ADR-028
