# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T17:29:52Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 2m51s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 22s; ANALYZE: rfv_text 4ms, rfv_num 54ms, rfv_ts 1ms, rfv_bool 2ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 765 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551
- SMOKE, no verdict: 2 s blocks and controls, gates recorded and ignored

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## S-A2-cancel

- fixtures in 1m22s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)
- (3a) spike cells' count: budget 200ms, parallel workers in the count true (shipped: 170ms, workers off)

### Cell parallel-A: TICK-1095 pick A: run 6's parallel pick, fixed (a branch-1 Gather over a shared Parallel Hash that spills)

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-A calibration reading 1: floor p50 2.13 ms (pass, gate 3), control p95 86.3 ms (calibration reading); control n = 277, p50 52.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +3907; pg_stat_io (client backend): reads +17083 (read_time +78.1 ms), hits +350123, writes +0, evictions +17083
- cell parallel-A calibration reading 2: floor p50 1.46 ms (pass, gate 3), control p95 90.3 ms (calibration reading); control n = 334, p50 43.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +558 (read_time +7.6 ms), hits +243853, writes +0, evictions +558
- cell parallel-A calibration reading 3: floor p50 1.69 ms (pass, gate 3), control p95 102.3 ms (calibration reading); control n = 228, p50 66.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +29; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +201523, writes +0, evictions +0
- cell parallel-A calibration reading 4: floor p50 2.73 ms (pass, gate 3), control p95 70.5 ms (calibration reading); control n = 334, p50 43.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +259131, writes +0, evictions +0
- cell parallel-A calibration reading 5: floor p50 2.28 ms (pass, gate 3), control p95 90.0 ms (calibration reading); control n = 282, p50 52.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +209648, writes +0, evictions +0
- cell parallel-A calibration reading 6: floor p50 3.18 ms ([smoke], gate 3), control p95 78.7 ms (calibration reading); control n = 306, p50 48.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +197320, writes +0, evictions +0
- calibration of cell parallel-A: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 86.3, 90.3, 102.3, 70.5, 90.0, 78.7)
- smoke: the void calibration is recorded and ignored; gate 80.3 ms
- cell parallel-A host gate, before: floor p50 2.07 ms (pass, gate 3), control p95 101.5 ms ([smoke], gate 80.3); control n = 293, p50 50.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +227700, writes +0, evictions +0

Unbudgeted count time of the handler's count statement, as nava_app: 3 plain runs (the cell picks on these) and 3 EXPLAIN (ANALYZE, BUFFERS) runs:

| Candidate | settings | count statement? | plan shape | plain runs, ms | plain median ms | EXPLAIN runs, ms | EXPLAIN median ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| a50, pw = 1 | enable_nestloop = off | yes | qualifies | 477.3, 487.2, 545.1 | 487.2 | 579.0, 588.5, 821.5 | 588.5 |

Spike cell parallel-A: **a50, pw = 1** (enable_nestloop = off), unbudgeted plain median 487.2 ms against a 200ms budget.
- transport floor before the spike: p50 2.47 ms; other containers: []
- before: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 490, temp_bytes 832939056; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp files written during the spike (spill context only: proves a spill happened, never a leak): 7124 files, 8236580864 bytes
- (3a) leak reading cell parallel-A, after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7614, temp_bytes 9069519920; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading cell parallel-A, 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7614, temp_bytes 9069519920; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0

| Run | n | status 200 + unknown + total null + full page | further statement after ROLLBACK TO | count phase p50 / p95 / p99 / max ms | p99 overshoot over 200ms | client latency p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1-client | 100 | 100 | 100 | 232.1 / 240.6 / 249.9 / 312.7 | **+49.9 ms** (limit +15) | 971.1 / 1255.0 |
| 8-client | 200 | 200 | 200 | 232.6 / 256.4 / 270.9 / 276.5 | **+70.9 ms** (limit +15) | 1866.8 / 2390.7 |

Count statement alone (QueryRow to its error, client side) on the unknown answers, and the two round trips around it (SAVEPOINT + SET LOCAL Exec, ROLLBACK TO Exec):

| Run | unknown n | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- |
| 1-client | 100 | 227.7 / 246.0 / 308.9 | +46.0 ms | 4.1 / 8.1 |
| 8-client | 200 | 226.0 / 260.7 / 261.9 | +60.7 ms | 6.3 / 25.5 |

The harness's SET LOCAL (`SET LOCAL enable_nestloop = 'off'`), sent after SAVEPOINT and left out of the count phase above: 300 of 300 requests, p50 2.43 / p99 14.06 ms; failed 0 times.

Statements after ROLLBACK TO in one request: commit

- cell parallel-A host gate, after: floor p50 1.05 ms (pass, gate 3), control p95 61.8 ms (pass, gate 80.3); control n = 532, p50 24.4 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +303599, writes +0, evictions +0

**(3a) cell parallel-A verdict: [smoke] ([smoke]: a host gate failed)**

### Cell parallel-B: TICK-1095 pick B: a6, three broad fields on server settings, no forced settings, no spill: worker shutdown without shared-fileset cleanup

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- cell parallel-B calibration reading 1: floor p50 1.13 ms (pass, gate 3), control p95 105.6 ms (calibration reading); control n = 271, p50 55.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +210231, writes +0, evictions +0
- cell parallel-B calibration reading 2: floor p50 2.99 ms (pass, gate 3), control p95 66.2 ms (calibration reading); control n = 431, p50 33.5 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +272031, writes +0, evictions +0
- cell parallel-B calibration reading 3: floor p50 1.67 ms (pass, gate 3), control p95 76.6 ms (calibration reading); control n = 329, p50 44.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +258847, writes +0, evictions +0
- cell parallel-B calibration reading 4: floor p50 1.71 ms (pass, gate 3), control p95 79.9 ms (calibration reading); control n = 342, p50 41.5 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +1, requested +0, buffers_checkpoint +1, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +245894, writes +0, evictions +0
- cell parallel-B calibration reading 5: floor p50 2.62 ms (pass, gate 3), control p95 123.5 ms (calibration reading); control n = 228, p50 63.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +13, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +210131, writes +0, evictions +0
- cell parallel-B calibration reading 6: floor p50 1.84 ms (pass, gate 3), control p95 79.6 ms (calibration reading); control n = 339, p50 41.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +207348, writes +0, evictions +0
- calibration of cell parallel-B: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 105.6, 66.2, 76.6, 79.9, 123.5, 79.6)
- smoke: the void calibration is recorded and ignored; gate 80.3 ms
- cell parallel-B host gate, before: floor p50 1.11 ms (pass, gate 3), control p95 71.4 ms (pass, gate 80.3); control n = 388, p50 38.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +310153, writes +0, evictions +0

Unbudgeted count time of the handler's count statement, as nava_app: 3 plain runs (the cell picks on these) and 3 EXPLAIN (ANALYZE, BUFFERS) runs:

| Candidate | settings | count statement? | plan shape | plain runs, ms | plain median ms | EXPLAIN runs, ms | EXPLAIN median ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| a6, three broad fields | server settings | yes | qualifies | 140.6, 147.2, 154.6 | 147.2 | 162.3, 178.3, 181.5 | 178.3 |

Spike cell parallel-B: **a6, three broad fields** (server settings), unbudgeted plain median 147.2 ms against a 200ms budget.
- transport floor before the spike: p50 1.37 ms; other containers: []
- before: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 7616, temp_bytes 9085223984; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp files written during the spike (spill context only: proves a spill happened, never a leak): 554 files, 4636311552 bytes
- (3a) leak reading cell parallel-B, after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 8170, temp_bytes 13721535536; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading cell parallel-B, 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 8174, temp_bytes 13764781104; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0

| Run | n | status 200 + unknown + total null + full page | further statement after ROLLBACK TO | count phase p50 / p95 / p99 / max ms | p99 overshoot over 200ms | client latency p50 / p95 ms |
| --- | --- | --- | --- | --- | --- | --- |
| 1-client | 100 | 2 | 100 | 116.6 / 167.4 / 234.4 / 238.0 | **+34.4 ms** (limit +15) | 270.0 / 367.0 |
| 8-client | 200 | 200 | 200 | 240.7 / 259.4 / 285.9 / 296.3 | **+85.9 ms** (limit +15) | 728.8 / 966.1 |

Count statement alone (QueryRow to its error, client side) on the unknown answers, and the two round trips around it (SAVEPOINT + SET LOCAL Exec, ROLLBACK TO Exec):

| Run | unknown n | count statement p50 / p99 / max ms | statement overshoot p99 | two round trips p50 / p99 ms |
| --- | --- | --- | --- | --- |
| 1-client | 2 | 222.2 / 227.9 / 227.9 | +27.9 ms | 10.1 / 12.2 |
| 8-client | 200 | 227.3 / 253.8 / 271.2 | +53.8 ms | 13.8 / 46.5 |

Statements after ROLLBACK TO in one request: commit

- cell parallel-B host gate, after: floor p50 1.11 ms (pass, gate 3), control p95 38.0 ms (pass, gate 80.3); control n = 666, p50 21.5 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +240137, writes +0, evictions +0

**(3a) cell parallel-B verdict: [smoke]**

**(3a) verdict: [smoke] or not scored** (parallel-A: [smoke] ([smoke]: a host gate failed); parallel-B: [smoke])
