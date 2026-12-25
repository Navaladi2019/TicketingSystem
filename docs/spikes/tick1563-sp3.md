# SP-3: is workflow run storage fast enough at 800,000 records?

**Status: waiting for the CPU slot.** The test is written and passes a trial at 20,000 records. No limit is judged yet and no index is chosen: that needs the 800,000-record run.

Issue TICK-1654, for RFC-050 section 9 (now ADR-024, TICK-1563). Harness: `bench/tick1563-sp3/`.

**Question.** Which index on open runs does the board take, with or without `step_id`, and do the walk log and the counts stay within the limits?

## What is stored

```mermaid
erDiagram
    records ||--o{ workflow_ref : "has runs"
    workflow_definitions ||--o{ workflow_ref : "definition_id"
    workflow_ref ||--o{ workflow_walk_log : "one row per walk, ON DELETE CASCADE"
    workflow_ref {
        uuid tenant_id PK
        uuid outbox_id PK
        uuid definition_id
        uuid step_id "current step"
        uuid walk_step_id "fence: the step the walk began at"
        timestamptz walk_scheduled_at "fence"
        int walk_attempt "fence"
        text outcome
        timestamptz closed_at
    }
    workflow_walk_log {
        uuid tenant_id PK
        uuid run_id PK
        uuid walk_step_id PK
        timestamptz at
        uuid from_step_id
        uuid from_exit
        uuid_array steps
    }
```

| Index | Columns | Rows covered |
|---|---|---|
| Open runs, candidate "without step" | `tenant_id, definition_id, outbox_id` | `closed_at IS NULL` |
| Open runs, candidate "with step" | `tenant_id, definition_id, step_id, outbox_id` | `closed_at IS NULL` |
| Failed runs, in both | `tenant_id, definition_id, outbox_id` | `outcome = 'failed'` |

## Trial at 20,000 records

PostgreSQL 16.10 in Docker, 2 CPUs, 4 GB, on a busy shared host. The large tenant has 10,000 runs (3,097 open), the small one 1,111. Row security on; `nava_worker` writes, `nava_app` reads; the read rule is `authz.CompileRead`'s own SQL. **Pages, WAL and row counts are evidence. Times at this size are not.**

**Writes.** 2,000 walks, one client, full-page images off:

| Variant | WAL per walk | HOT updates (no index written) |
|---|---|---|
| Today | 379 bytes | 1,044 of 2,000 |
| Log, index without step | 867 bytes | 1,257 of 2,000 |
| Log, index with step | 1,162 bytes | 2 of 2,000 |

The index without step isn't 100% HOT, as the critique's check had it. In the harness one wait in four is `record_changed`, and setting or clearing that wait moves the run in or out of `workflow_ref_waiting`.

**Reads,** large tenant, pages read:

| Query | Without step | With step |
|---|---|---|
| Rare step, page of 50, admin | 844 | 152 |
| Counts per step, admin, exact | 870 | not run |
| Counts per step, admin, at most 1,000 read per step | - | 7,036 |
| The same exact count without the join to `records` | 721 | 32 |
| Failed runs, admin | 326 | same index |
| Failed runs, admin, without the join | 4 | same index |

- **No query scans a large table.** The sequential scans left are on tables of one or two pages here (`record_shares`, the definitions). Check `record_shares` again in the 800,000 plans.
- **For an admin the counts read all of the tenant's records** through a join that filters nothing, because an admin's rule is `true`. The code already knows this case (`authz.ListRead.AllRows`). The harness runs the counts without the join as three extra cells, reported and not scored.
- **The capped count misleads a limited reader.** At the busiest step it read 1,000 runs, of which they could see 18. The screen must say "not all counted".

**`ApplyStep`'s `FOR SHARE` read:** primary key lookup, 5 pages, 2 WAL records, 111 bytes.

**The fence** (ruling 2 of 2026-12-25), 8 of 8 cases. Refused: a late attempt of the same walk, an older walk with a later time, a stopped run. Accepted: a normal walk, a repeat, a new schedule after a suspension, a clock that goes backwards between walks, a continue-as-new.

**Tenant isolation.** With tenant 1 set, both roles read 0 of tenant 2's runs and log rows. Every write is refused or changes 0 rows. A log row with tenant 1's id and tenant 2's run is refused by the foreign key. With no tenant set, both tables return 0 rows.

**Purge.** 642 runs took their 2,568 log rows with them, no orphans, about 1.0 MB of WAL.

## The 800,000-record run

```sh
BENCH_KEEP=1 SP3_ID=slot sh bench/tick1563-sp3/run.sh setup seed check explain cells purge
sh bench/tick1563-sp3/table.sh bin/tick1563-sp3-output-800000.txt
```

| Part | Time | Based on |
|---|---|---|
| Seed | about 11 min | 17 s at 20,000, times 40 |
| Cells: 18 x 2 tenants x 3 repeats x 30 s | 54 min | fixed by the settings |
| 15 restores | about 15 min | 2.3 GB took 20, 24 and 45 s; the real copy is about 2.8 GB |
| Setup, checks, plans, purge | about 15 min | estimate |
| **One pass** | **about 1 h 35 min** | |
| Cells again after a fix, in the same slot | about 65 min | |
| **Slot** | **3 hours** | |

8 cores, 8 GB of memory, about 19 GB of disk at the peak (three databases to restore from, the one in use, and up to 8 GB of WAL).

**A cell passes** if the median of its three p95 values is within its limit, in both tenants. A write with the log must also have a median time within 5 ms of today's. Noisy repeats are flagged and kept.

**If a cell misses:** counts fall back to capped counts. Writes fall back to the index without step, then to the position without a log (RFC-050, option G).

**Not covered:** pgbench calls PostgreSQL directly, without PgBouncer or the Go code. Every variant leaves those out alike.
