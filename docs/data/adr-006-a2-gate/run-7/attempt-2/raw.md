# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T17:54:31Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 4m3s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: [nava-it-pgb-noprep-29739217 nava-it-pgb-pooled-29739217 nava-it-pg-29739217]
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 30s; ANALYZE: rfv_text 2ms, rfv_num 65ms, rfv_ts 4ms, rfv_bool 1ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 763 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## S-A2-cancel

- fixtures in 2m27s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)
- (3a) spike cells' count: budget 200ms, parallel workers in the count true (shipped: 170ms, workers off)

### Cell parallel-A: TICK-1095 pick A: run 6's parallel pick, fixed (a branch-1 Gather over a shared Parallel Hash that spills)

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-A calibration reading 1: floor p50 3.75 ms (FAIL, gate 3), control p95 102.5 ms (calibration reading); control n = 1835, p50 59.6 ms; other containers: [nava-it-pgb-noprep-108410199 nava-it-pgb-pooled-108410199 nava-it-pg-108410199]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +6780; pg_stat_io (client backend): reads +20672 (read_time +138.7 ms), hits +1344377, writes +0, evictions +20672
- cell parallel-A calibration reading 2: floor p50 2.84 ms (pass, gate 3), control p95 99.3 ms (calibration reading); control n = 1904, p50 56.6 ms; other containers: [nava-it-pgb-noprep-108410199 nava-it-pgb-pooled-108410199 nava-it-pg-108410199]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +14; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1209426, writes +0, evictions +0
- cell parallel-A calibration reading 3: floor p50 2.21 ms (pass, gate 3), control p95 94.4 ms (calibration reading); control n = 2000, p50 53.1 ms; other containers: [nava-it-pgb-noprep-108410199 nava-it-pgb-pooled-108410199 nava-it-pg-108410199]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1286974, writes +0, evictions +0
- cell parallel-A calibration reading 4: floor p50 2.28 ms (pass, gate 3), control p95 91.2 ms (calibration reading); control n = 2050, p50 52.4 ms; other containers: [nava-it-pgb-noprep-108410199 nava-it-pgb-pooled-108410199 nava-it-pg-108410199]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1293963, writes +0, evictions +0
- calibration of cell parallel-A: readings 2-4 stable (99.3, 94.4, 91.2 ms; max/min 1.088), median 94.4 ms, **cell control gate 103.8 ms** (1.1 x median); all readings, ms: 102.5, 99.3, 94.4, 91.2

Unbudgeted count time of the handler's count statement, as nava_app: 3 plain runs (the cell picks on these) and 3 EXPLAIN (ANALYZE, BUFFERS) runs:

| Candidate | settings | count statement? | plan shape | plain runs, ms | plain median ms | EXPLAIN runs, ms | EXPLAIN median ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| a50, pw = 1 | enable_nestloop = off | yes | qualifies | 648.2, 704.8, 718.0 | 704.8 | 798.1, 915.1, 1170.8 | 915.1 |

Spike cell parallel-A: **a50, pw = 1** (enable_nestloop = off), unbudgeted plain median 704.8 ms against a 200ms budget.
- transport floor before the spike: p50 2.63 ms; other containers: [nava-it-pgb-noprep-239450559 nava-it-pgb-pooled-239450559 nava-it-pg-239450559]
- before: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 490, temp_bytes 828580912; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp files written during the spike (spill context only: proves a spill happened, never a leak): 6388 files, 6988939264 bytes
- (3a) leak reading cell parallel-A, after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 6878, temp_bytes 7817520176; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading cell parallel-A, 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 6878, temp_bytes 7817520176; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0

| Run | n | status 200 + unknown + total null + full page | further statement after ROLLBACK TO | count phase p50 / p95 / p99 / max ms | p99 overshoot over 200ms | client latency p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1-client | 100 | 100 | 100 | 234.8 / 252.6 / 292.4 / 331.2 | **+92.4 ms** (limit +15) | 1104.5 / 1832.5 |
| 8-client | 200 | 200 | 200 | 238.4 / 277.0 / 498.7 / 584.6 | **+298.7 ms** (limit +15) | 2171.5 / 2705.3 |

Count statement alone (QueryRow to its error, client side) on the unknown answers, and the two round trips around it (SAVEPOINT + SET LOCAL Exec, ROLLBACK TO Exec):

| Run | unknown n | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- |
| 1-client | 100 | 230.0 / 287.9 / 325.7 | +87.9 ms | 4.5 / 17.2 |
| 8-client | 200 | 229.9 / 492.8 / 575.1 | +292.8 ms | 7.4 / 40.6 |

The harness's SET LOCAL (`SET LOCAL enable_nestloop = 'off'`), sent after SAVEPOINT and left out of the count phase above: 300 of 300 requests, p50 2.93 / p99 20.58 ms; failed 0 times.

Statements after ROLLBACK TO in one request: commit

- cell parallel-A host gate, after: floor p50 2.33 ms (pass, gate 3), control p95 102.2 ms (pass, gate 103.8); control n = 1847, p50 58.2 ms; other containers: [nava-it-pgb-noprep-239450559 nava-it-pgb-pooled-239450559 nava-it-pg-239450559]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1146334, writes +0, evictions +0

**(3a) cell parallel-A verdict: FAIL**

### Cell parallel-B: TICK-1095 pick B: a6, three broad fields on server settings, no forced settings, no spill: worker shutdown without shared-fileset cleanup

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-B calibration reading 1: floor p50 2.24 ms (pass, gate 3), control p95 90.8 ms (calibration reading); control n = 2115, p50 51.0 ms; other containers: [nava-it-pgb-noprep-239450559 nava-it-pgb-pooled-239450559 nava-it-pg-239450559]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1343896, writes +0, evictions +0
- cell parallel-B calibration reading 2: floor p50 2.89 ms (pass, gate 3), control p95 94.1 ms (calibration reading); control n = 1951, p50 55.8 ms; other containers: [nava-it-pgb-noprep-239450559 nava-it-pgb-pooled-239450559 nava-it-pg-239450559]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1246799, writes +0, evictions +0
- cell parallel-B calibration reading 3: floor p50 2.54 ms (pass, gate 3), control p95 99.0 ms (calibration reading); control n = 1904, p50 57.5 ms; other containers: [nava-it-pgb-noprep-239450559 nava-it-pgb-pooled-239450559 nava-it-pg-239450559]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1206376, writes +0, evictions +0
- calibration of cell parallel-B: readings 1-3 stable (90.8, 94.1, 99.0 ms; max/min 1.091), median 94.1 ms, **cell control gate 103.5 ms** (1.1 x median); all readings, ms: 90.8, 94.1, 99.0

Unbudgeted count time of the handler's count statement, as nava_app: 3 plain runs (the cell picks on these) and 3 EXPLAIN (ANALYZE, BUFFERS) runs:

| Candidate | settings | count statement? | plan shape | plain runs, ms | plain median ms | EXPLAIN runs, ms | EXPLAIN median ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| a6, three broad fields | server settings | yes | qualifies | 158.3, 164.3, 189.5 | 164.3 | 202.0, 211.4, 227.3 | 211.4 |

Spike cell parallel-B: **a6, three broad fields** (server settings), unbudgeted plain median 164.3 ms against a 200ms budget.
- transport floor before the spike: p50 3.01 ms; other containers: [nava-it-pgb-noprep-317507647 nava-it-pgb-pooled-317507647 nava-it-pg-317507647]
- before: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 6880, temp_bytes 7833216048; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp files written during the spike (spill context only: proves a spill happened, never a leak): 551 files, 4607893504 bytes
- (3a) leak reading cell parallel-B, after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7431, temp_bytes 12441109552; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading cell parallel-B, 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7438, temp_bytes 12512412720; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0

| Run | n | status 200 + unknown + total null + full page | further statement after ROLLBACK TO | count phase p50 / p95 / p99 / max ms | p99 overshoot over 200ms | client latency p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1-client | 100 | 9 | 100 | 167.0 / 227.5 / 241.6 / 247.9 | **+41.6 ms** (limit +15) | 377.1 / 529.9 |
| 8-client | 200 | 199 | 200 | 247.5 / 281.1 / 302.7 / 360.1 | **+102.7 ms** (limit +15) | 784.9 / 1046.5 |

Count statement alone (QueryRow to its error, client side) on the unknown answers, and the two round trips around it (SAVEPOINT + SET LOCAL Exec, ROLLBACK TO Exec):

| Run | unknown n | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- |
| 1-client | 9 | 224.0 / 238.1 / 238.1 | +38.1 ms | 8.5 / 14.3 |
| 8-client | 199 | 230.0 / 270.1 / 293.5 | +70.1 ms | 16.9 / 61.5 |

Statements after ROLLBACK TO in one request: commit

- cell parallel-B host gate, after: floor p50 3.98 ms (FAIL, gate 3), control p95 113.4 ms (FAIL, gate 103.5); control n = 1702, p50 63.1 ms; other containers: [nava-it-pgb-noprep-317507647 nava-it-pgb-pooled-317507647 nava-it-pg-317507647]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1063297, writes +0, evictions +0

**(3a) cell parallel-B verdict: FAIL (INCONCLUSIVE: a host gate failed)**

**(3a) verdict: FAIL or not scored** (parallel-A: FAIL; parallel-B: FAIL (INCONCLUSIVE: a host gate failed))
