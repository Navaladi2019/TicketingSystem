# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T17:41:49Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 2m42s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 22s; ANALYZE: rfv_text 2ms, rfv_num 65ms, rfv_ts 4ms, rfv_bool 3ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 764 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## S-A2-cancel

- fixtures in 1m22s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)
- (3a) spike cells' count: budget 200ms, parallel workers in the count true (shipped: 170ms, workers off)

### Cell parallel-A: TICK-1095 pick A: run 6's parallel pick, fixed (a branch-1 Gather over a shared Parallel Hash that spills)

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-A calibration reading 1: floor p50 0.55 ms (pass, gate 3), control p95 93.3 ms (calibration reading); control n = 2102, p50 51.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +6156; pg_stat_io (client backend): reads +20513 (read_time +69.7 ms), hits +1500703, writes +0, evictions +20513
- cell parallel-A calibration reading 2: floor p50 1.99 ms (pass, gate 3), control p95 83.4 ms (calibration reading); control n = 2338, p50 45.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1484587, writes +0, evictions +0
- cell parallel-A calibration reading 3: floor p50 1.67 ms (pass, gate 3), control p95 85.9 ms (calibration reading); control n = 2125, p50 51.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +33; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1345757, writes +0, evictions +0
- calibration of cell parallel-A: readings 1-3 stable (93.3, 83.4, 85.9 ms; max/min 1.118), median 85.9 ms, **cell control gate 94.5 ms** (1.1 x median); all readings, ms: 93.3, 83.4, 85.9

Unbudgeted count time of the handler's count statement, as nava_app: 3 plain runs (the cell picks on these) and 3 EXPLAIN (ANALYZE, BUFFERS) runs:

| Candidate | settings | count statement? | plan shape | plain runs, ms | plain median ms | EXPLAIN runs, ms | EXPLAIN median ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| a50, pw = 1 | enable_nestloop = off | yes | qualifies | 489.1, 542.9, 639.3 | 542.9 | 666.6, 871.7, 1089.2 | 871.7 |

Spike cell parallel-A: **a50, pw = 1** (enable_nestloop = off), unbudgeted plain median 542.9 ms against a 200ms budget.
- transport floor before the spike: p50 1.70 ms; other containers: []
- before: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 574, temp_bytes 954868784; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp files written during the spike (spill context only: proves a spill happened, never a leak): 7261 files, 8123170816 bytes
- (3a) leak reading cell parallel-A, after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7835, temp_bytes 9078039600; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading cell parallel-A, 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7835, temp_bytes 9078039600; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0

| Run | n | status 200 + unknown + total null + full page | further statement after ROLLBACK TO | count phase p50 / p95 / p99 / max ms | p99 overshoot over 200ms | client latency p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1-client | 100 | 100 | 100 | 231.2 / 238.8 / 244.0 / 244.8 | **+44.0 ms** (limit +15) | 919.3 / 1213.4 |
| 8-client | 200 | 200 | 200 | 237.0 / 264.0 / 284.5 / 286.3 | **+84.5 ms** (limit +15) | 2127.3 / 2724.7 |

Count statement alone (QueryRow to its error, client side) on the unknown answers, and the two round trips around it (SAVEPOINT + SET LOCAL Exec, ROLLBACK TO Exec):

| Run | unknown n | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- |
| 1-client | 100 | 227.1 / 238.1 / 238.9 | +38.1 ms | 3.9 / 7.4 |
| 8-client | 200 | 228.5 / 264.6 / 275.3 | +64.6 ms | 7.9 / 29.9 |

The harness's SET LOCAL (`SET LOCAL enable_nestloop = 'off'`), sent after SAVEPOINT and left out of the count phase above: 300 of 300 requests, p50 2.82 / p99 16.17 ms; failed 0 times.

Statements after ROLLBACK TO in one request: commit

- cell parallel-A host gate, after: floor p50 1.17 ms (pass, gate 3), control p95 100.7 ms (FAIL, gate 94.5); control n = 1985, p50 53.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +1, requested +0, buffers_checkpoint +11, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1212895, writes +0, evictions +0

**(3a) cell parallel-A verdict: FAIL (INCONCLUSIVE: a host gate failed)**

### Cell parallel-B: TICK-1095 pick B: a6, three broad fields on server settings, no forced settings, no spill: worker shutdown without shared-fileset cleanup

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-B calibration reading 1: floor p50 1.72 ms (pass, gate 3), control p95 100.0 ms (calibration reading); control n = 1973, p50 56.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1262939, writes +0, evictions +0
- cell parallel-B calibration reading 2: floor p50 2.24 ms (pass, gate 3), control p95 99.8 ms (calibration reading); control n = 1904, p50 57.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1227082, writes +0, evictions +0
- cell parallel-B calibration reading 3: floor p50 3.19 ms (FAIL, gate 3), control p95 112.6 ms (calibration reading); control n = 1898, p50 54.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1211445, writes +0, evictions +0
- cell parallel-B calibration reading 4: floor p50 1.85 ms (pass, gate 3), control p95 351.9 ms (calibration reading); control n = 714, p50 137.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +509960, writes +0, evictions +0
- cell parallel-B calibration reading 5: floor p50 24.13 ms (FAIL, gate 3), control p95 283.6 ms (calibration reading); control n = 1076, p50 72.4 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +673325, writes +0, evictions +0
- cell parallel-B calibration reading 6: floor p50 9.63 ms (FAIL, gate 3), control p95 123.7 ms (calibration reading); control n = 1647, p50 59.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1050687, writes +0, evictions +0
- calibration of cell parallel-B: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 100.0, 99.8, 112.6, 351.9, 283.6, 123.7)

**(3a) cell parallel-B: INCONCLUSIVE (host: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6), not scored**

**(3a) verdict: FAIL or not scored** (parallel-A: FAIL (INCONCLUSIVE: a host gate failed); parallel-B: INCONCLUSIVE (host, calibration))
