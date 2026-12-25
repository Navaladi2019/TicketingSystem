# SP-3: is workflow run storage fast enough at 800,000 records?

**Verdict: yes, with `step_id` in the open-run index.** Every cell of that design is within its limit at 800,000 records. Without `step_id`, four cells miss in the large tenant.

**Take:** `workflow_ref (tenant_id, definition_id, step_id, outbox_id) WHERE closed_at IS NULL`, the failed runs' own index, the walk log with one row per walk, and counts capped at 1,000 runs read per step.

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
| **Open runs, with step (taken)** | `tenant_id, definition_id, step_id, outbox_id` | `closed_at IS NULL` |
| Open runs, without step (rejected) | `tenant_id, definition_id, outbox_id` | `closed_at IS NULL` |
| **Failed runs (taken)** | `tenant_id, definition_id, outbox_id` | `outcome = 'failed'` |

## Result at 800,000 records

**Machine:** a 4 vCPU shared cloud box (InstaBox, AMD EPYC, 8 GB of memory), on 2026-12-25. PostgreSQL 16.10 in Docker with 4 CPUs, 6.5 GB, `shared_buffers` 2 GB, `max_wal_size` 4 GB, `fsync` on. The slot asked for 8 cores, so these times lean against the design. Another guest took 2.7% of the CPU time.

**Data:** 800,000 records and runs, 3.2 million log rows. The large tenant has 400,000 runs, 100,772 of them open in one definition; the small one 44,444. Row security on; `nava_worker` writes, `nava_app` reads; the read rule is `authz.CompileRead`'s own SQL. 8 clients, 10 s warm-up, 20 s a cell, 3 repeats, each from a fresh copy of the database.

A cell passes if the median of its three p95 values is within its limit. A write with the log must also have a median time within 5 ms of today's (the gap is in brackets). A noisy repeat is over 1.5 times its cell's median; it is flagged and kept.

| Cell | Tenant | p95 of each repeat (ms) | Median p95 (ms) | Median time (ms) | Limit p95 (ms) | Result |
|---|---|---|---|---|---|---|
| write: today | large | 3.37 / 2.94 / 1.90 | 2.94 | 1.24 | 50 | PASS |
| write: today | small | 2.46 / 6.84 (noisy) / 3.78 | 3.78 | 1.36 | 50 | PASS |
| runs on a ticket | large | 0.94 / 1.18 / 1.28 | 1.18 | 0.73 | 50 | PASS |
| one run's page | large | 0.98 / 1.46 / 1.42 | 1.42 | 0.90 | 50 | PASS |
| reported: counts exact, admin, no join, index without step | large | 106.98 / 147.46 / 163.90 | 147.46 | 105.46 | - | reported |
| reported: failed count, admin, no join | large | 1.10 / 1.41 / 1.16 | 1.16 | 1.07 | - | reported |
| counts exact, admin | large | 838.20 / 880.31 / 881.61 | 880.31 | 485.99 | 350 | **FAIL** |
| failed count, admin | large | 110.74 / 116.21 / 112.08 | 112.08 | 83.98 | 350 | PASS |
| rare page, no step, admin | large | 189.08 / 200.94 / 188.29 | 189.08 | 128.29 | 100 | **FAIL** |
| counts exact, limited | large | 870.04 / 965.35 / 870.35 | 870.35 | 800.01 | 350 | **FAIL** |
| failed count, limited | large | 80.54 / 104.05 / 103.95 | 103.95 | 75.73 | 350 | PASS |
| rare page, no step, limited | large | 129.07 / 152.25 / 200.20 | 152.25 | 107.98 | 100 | **FAIL** |
| runs on a ticket | small | 1.22 / 1.23 / 1.38 | 1.23 | 0.74 | 50 | PASS |
| one run's page | small | 1.44 / 1.41 / 1.53 | 1.44 | 0.90 | 50 | PASS |
| reported: counts exact, admin, no join, index without step | small | 29.66 / 37.94 / 36.53 | 36.53 | 25.35 | - | reported |
| reported: failed count, admin, no join | small | 0.31 / 0.34 / 0.29 | 0.31 | 0.21 | - | reported |
| counts exact, admin | small | 67.46 / 81.75 / 79.94 | 79.94 | 51.39 | 350 | PASS |
| failed count, admin | small | 23.37 / 29.37 / 25.59 | 25.59 | 18.58 | 350 | PASS |
| rare page, no step, admin | small | 32.11 / 35.77 / 41.37 | 35.77 | 24.81 | 100 | PASS |
| counts exact, limited | small | 112.60 / 115.84 / 108.98 | 112.60 | 80.86 | 350 | PASS |
| failed count, limited | small | 6.52 / 7.56 / 7.05 | 7.05 | 4.55 | 350 | PASS |
| rare page, no step, limited | small | 30.06 / 37.42 / 35.99 | 35.99 | 25.28 | 100 | PASS |
| write: log, index without step | large | 2.73 / 9.45 (noisy) / 4.76 | 4.76 | 1.85 (+0.61) | 50 | PASS |
| write: log, index without step | small | 2.67 / 6.42 (noisy) / 3.48 | 3.48 | 1.77 (+0.41) | 50 | PASS |
| reported: counts exact, admin, no join, index with step | large | 27.61 / 26.50 / 24.00 | 26.50 | 19.96 | - | reported |
| counts capped, admin | large | 215.83 / 252.91 / 267.82 | 252.91 | 205.47 | 350 | PASS |
| rare page, step, admin | large | 0.62 / 0.61 / 0.65 | 0.62 | 0.40 | 100 | PASS |
| counts capped, limited | large | 349.09 / 310.08 / 345.12 | 345.12 | 266.76 | 350 | PASS |
| rare page, step, limited | large | 18.45 / 16.36 / 18.61 | 18.45 | 11.84 | 100 | PASS |
| reported: counts exact, admin, no join, index with step | small | 2.92 / 2.76 / 3.29 | 2.92 | 2.20 | - | reported |
| counts capped, admin | small | 28.38 / 32.20 / 36.70 | 32.20 | 26.19 | 350 | PASS |
| rare page, step, admin | small | 0.48 / 0.62 / 0.66 | 0.62 | 0.41 | 100 | PASS |
| counts capped, limited | small | 33.97 / 33.55 / 37.22 | 33.97 | 26.91 | 350 | PASS |
| rare page, step, limited | small | 0.89 / 1.18 / 1.12 | 1.12 | 0.79 | 100 | PASS |
| write: log, index with step | large | 2.85 / 5.74 (noisy) / 3.71 | 3.71 | 1.90 (+0.66) | 50 | PASS |
| write: log, index with step | small | 3.67 / 6.09 (noisy) / 3.10 | 3.67 | 1.83 (+0.47) | 50 | PASS |

### Why the index with step

| Large tenant | Without step | With step |
|---|---|---|
| Page of 50 cards from a rare step, admin | 28,956 pages, p95 189 ms | 253 pages, p95 0.6 ms |
| Exact count per step, admin, no join | 28,742 pages, p95 147 ms | 1,056 pages, p95 27 ms |
| Median write, above today | +0.61 ms | +0.66 ms |
| WAL per walk (today 521 bytes) | 801 bytes | 1,081 bytes |
| Updates that wrote no index | 1,244 of 2,000 | 7 of 2,000 |
| Index size | 16.4 MB | 20.9 MB |

The extra index writes are real, 280 bytes of WAL a walk, but cost less than 0.1 ms. The reads without step visit every open run of the definition to find one step.

**Are the misses only a lack of cores?** Partly. With one client, the four cells that miss are at 157 ms (exact count, admin), 333 ms (exact, limited reader), 61 ms (rare page, admin); the rare page for a limited reader was not repeated with one client. So 8 full cores might bring some of them within the limit. The choice doesn't rest on that: the index with step passes on 4 cores and reads about 110 times fewer pages for the rare page.

### What to watch

- **The capped count for a limited reader passes with little room:** 345 ms against 350 ms, on half the cores asked for. With one client it is 128 ms.
- **A capped count misleads that reader.** Per step it reads 1,000 runs, of which they can see about 23. The screen must say "not all counted".
- **An admin needs neither the cap nor the join.** Their rule admits every record (`authz.ListRead.AllRows`). Without the join, the exact count takes 27 ms instead of 253 ms capped, and the failed count 1.2 ms instead of 112 ms. Recommended for the story that builds the board.
- **Disk flushes were quick here,** 0.04 to 0.1 ms. On a slower disk each commit costs more, in all three write variants alike.

### Other checks

- **Plans:** no sequential scan on a large table. `record_shares` is read by its primary key at this size.
- **`ApplyStep`'s `FOR SHARE` read:** primary key lookup, 5 pages, 2 WAL records, 111 bytes.
- **Purge of one day:** 26,605 runs took their 106,420 log rows with them in 0.4 s, in batches of 1,000 (p95 16 ms), with 42 MB of WAL and no orphans.
- **The fence** (ruling 2 of 2026-12-25): 8 of 8 cases. Refused: a late attempt of the same walk, an older walk with a later time, a stopped run. Accepted: a normal walk, a repeat, a new schedule after a suspension, a clock that goes backwards between walks, a continue-as-new.
- **Tenant isolation:** with tenant 1 set, both roles read 0 of tenant 2's runs and log rows. Every write is refused or changes 0 rows, and a log row with tenant 1's id and tenant 2's run is refused by the foreign key. With no tenant set, both tables return 0 rows.
- **HOT updates without step are 62%, not the 100% of the first critique.** In the harness one wait in four is `record_changed`, and setting or clearing it moves the run in or out of `workflow_ref_waiting`.

## Reproduce

```sh
BENCH_KEEP=1 SP3_ID=slot sh bench/tick1563-sp3/run.sh setup seed check explain cells purge
sh bench/tick1563-sp3/table.sh bin/tick1563-sp3-output-800000.txt
```

This run added `SP3_CPUS=4 SP3_MEM=6500m SP3_MAX_WAL=4GB` and put the data and the WAL on two disks (`SP3_DATA`, `SP3_WAL`). It took 58 minutes after the build and peaked at about 12 GB of disk. Without a CPU slot: `SP3_N=20000 SP3_CPUS=2`.

**What would change the verdict:** a definition with far more than 60 steps, since the capped count reads up to 1,000 runs for each; or walks at a rate where 280 more bytes of WAL each matters.

**Not covered:** pgbench calls PostgreSQL directly, without PgBouncer or the Go code. Every variant leaves those out alike.
