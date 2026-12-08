# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T16:07:46Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m24s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 22s; ANALYZE: rfv_text 4ms, rfv_num 51ms, rfv_ts 1ms, rfv_bool 2ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 765 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551
- SMOKE, no verdict: 2 s blocks and controls, gates recorded and ignored

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## (3e) serial-count check (ADR-006-E2 E2-4)

- arm A: shipped: CountBudget 170ms, workers off in the savepoint Exec; arm B: WithCountArm(140 ms, true): server settings. Both on e.pool (perfTracer only): no gateCountTracer, no forced GUC.
- 8 clients, blocks of 2s, order A, B, B, A per cell; each cell is its own ABBA (band (ii) before the S-A2-cancel fixture, a50 after it). The (2a) host gate runs before and after each block; adjacent blocks share the reading between them. A block with a failed gate is rerun, up to 2 reruns.
- control gate, (3e) only (Technical Architect's ruling of 2026-12-03 on TICK-1098, a deviation from A2-8 (2a)'s 1.1 x 73 ms): calibrated per cell before block 1, see each cell's calibration lines; the floor gate (p50 <= 3 ms) is unchanged and judges every reading. Band (ii) settles first (CHECKPOINT, no autovacuum worker, then a quiet wait). Every gate reading records autovacuum, checkpointer/bgwriter and pg_stat_io deltas.
- band (ii) is TestA2Gate's: `filter[kp]=3` (48% of the type) round robin over P3-36's 200 agents (about 6% of the type each). The kit's Alice sees about 5% through one group; this ACL is the harness's documented stand-in (docs/data/adr-006-a2-gate.md).
- band (ii) settle: CHECKPOINT took 39ms; waited 0s for autovacuum workers on this database (seen: none); then 5s

### (3e) cell band (ii) kp = 3, agents: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- band (ii) kp = 3, agents calibration reading 1: floor p50 1.83 ms (pass, gate 3), control p95 94.4 ms (calibration reading); control n = 243, p50 60.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +367184, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 2: floor p50 1.73 ms (pass, gate 3), control p95 94.0 ms (calibration reading); control n = 325, p50 43.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +614124, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 3: floor p50 2.32 ms (pass, gate 3), control p95 185.8 ms (calibration reading); control n = 204, p50 61.0 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +497747, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 4: floor p50 2.23 ms (pass, gate 3), control p95 220.9 ms (calibration reading); control n = 158, p50 81.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +413862, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 5: floor p50 2.56 ms (pass, gate 3), control p95 392.6 ms (calibration reading); control n = 113, p50 122.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +356706, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 6: floor p50 4.56 ms ([smoke], gate 3), control p95 303.2 ms (calibration reading); control n = 91, p50 167.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +254041, writes +0, evictions +0
- calibration of band (ii) kp = 3, agents: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 94.4, 94.0, 185.8, 220.9, 392.6, 303.2)
- smoke: the void calibration is recorded and ignored; gate 80.3 ms
- band (ii) kp = 3, agents block 1 (arm A), try 1: before: floor p50 7.83 ms ([smoke], gate 3), control p95 635.8 ms ([smoke], gate 80.3); control n = 63, p50 201.0 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +228269, writes +0, evictions +0
- band (ii) kp = 3, agents block 1 (arm A), try 1: after: floor p50 1.06 ms (pass, gate 3), control p95 114.3 ms ([smoke], gate 80.3); control n = 257, p50 58.5 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +412293, writes +0, evictions +0
- band (ii) kp = 3, agents block 1 (arm A), try 1: n 170, unknown 0, peak parallel workers 0 (41 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- band (ii) kp = 3, agents block 2 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.06 ms (pass, gate 3), control p95 114.3 ms ([smoke], gate 80.3))
- band (ii) kp = 3, agents block 2 (arm B), try 1: after: floor p50 9.52 ms ([smoke], gate 3), control p95 419.4 ms ([smoke], gate 80.3); control n = 83, p50 165.4 ms; other containers: [nava-iso-pgb-252320335 nava-iso-pg-252320335]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +215440, writes +0, evictions +0
- band (ii) kp = 3, agents block 2 (arm B), try 1: n 153, unknown 0, peak parallel workers 0 (41 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- band (ii) kp = 3, agents block 3 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 9.52 ms ([smoke], gate 3), control p95 419.4 ms ([smoke], gate 80.3))
- band (ii) kp = 3, agents block 3 (arm B), try 1: after: floor p50 4.28 ms ([smoke], gate 3), control p95 139.6 ms ([smoke], gate 80.3); control n = 164, p50 94.4 ms; other containers: [nava-iso-pgb-252320335 nava-iso-pg-252320335]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +270691, writes +0, evictions +0
- band (ii) kp = 3, agents block 3 (arm B), try 1: n 152, unknown 0, peak parallel workers 0 (41 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- band (ii) kp = 3, agents block 4 (arm A), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 4.28 ms ([smoke], gate 3), control p95 139.6 ms ([smoke], gate 80.3))
- band (ii) kp = 3, agents block 4 (arm A), try 1: after: floor p50 3.18 ms ([smoke], gate 3), control p95 144.3 ms ([smoke], gate 80.3); control n = 184, p50 79.8 ms; other containers: [nava-iso-pgb-252320335 nava-iso-pg-252320335]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +275130, writes +0, evictions +0
- band (ii) kp = 3, agents block 4 (arm A), try 1: n 119, unknown 0, peak parallel workers 0 (41 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- plan check, band (ii) kp = 3, agent-1 (reported only), arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, band (ii) kp = 3, agent-1 (reported only), arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather false, workers launched false (plans.md)

## S-A2-cancel

- fixtures in 1m58s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)

### (3e) cell a50, pk = 3: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- a50, pk = 3 calibration reading 1: floor p50 2.80 ms (pass, gate 3), control p95 86.5 ms (calibration reading); control n = 332, p50 42.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +6231; pg_stat_io (client backend): reads +19962 (read_time +210.1 ms), hits +364549, writes +0, evictions +19962
- a50, pk = 3 calibration reading 2: floor p50 1.75 ms (pass, gate 3), control p95 108.0 ms (calibration reading); control n = 230, p50 66.0 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +295 (read_time +7.3 ms), hits +227697, writes +0, evictions +295
- a50, pk = 3 calibration reading 3: floor p50 3.48 ms ([smoke], gate 3), control p95 135.8 ms (calibration reading); control n = 162, p50 91.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +139087, writes +0, evictions +0
- a50, pk = 3 calibration reading 4: floor p50 2.87 ms (pass, gate 3), control p95 84.1 ms (calibration reading); control n = 318, p50 44.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +188769, writes +0, evictions +0
- a50, pk = 3 calibration reading 5: floor p50 1.58 ms (pass, gate 3), control p95 204.3 ms (calibration reading); control n = 138, p50 105.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +187441, writes +0, evictions +0
- a50, pk = 3 calibration reading 6: floor p50 3.33 ms ([smoke], gate 3), control p95 120.5 ms (calibration reading); control n = 203, p50 70.2 ms; other containers: [nava-iso-pgb-297633692 nava-iso-pg-297633692]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +130956, writes +0, evictions +0
- calibration of a50, pk = 3: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 86.5, 108.0, 135.8, 84.1, 204.3, 120.5)
- smoke: the void calibration is recorded and ignored; gate 80.3 ms
- a50, pk = 3 block 1 (arm A), try 1: before: floor p50 4.75 ms ([smoke], gate 3), control p95 115.5 ms ([smoke], gate 80.3); control n = 208, p50 72.3 ms; other containers: [nava-iso-pgb-297633692 nava-iso-pg-297633692]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +165664, writes +0, evictions +0
- a50, pk = 3 block 1 (arm A), try 1: after: floor p50 3.02 ms ([smoke], gate 3), control p95 108.5 ms ([smoke], gate 80.3); control n = 231, p50 65.3 ms; other containers: [nava-it-pgb-pooled-311865294 nava-it-pg-311865294]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +120951, writes +0, evictions +0
- a50, pk = 3 block 1 (arm A), try 1: n 68, unknown 66, peak parallel workers 0 (44 samples), temp_files +45 (76404884 bytes, spill context only); gates [smoke]
- a50, pk = 3 block 2 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 3.02 ms ([smoke], gate 3), control p95 108.5 ms ([smoke], gate 80.3))
- a50, pk = 3 block 2 (arm B), try 1: after: floor p50 38.12 ms ([smoke], gate 3), control p95 495.5 ms ([smoke], gate 80.3); control n = 50, p50 345.5 ms; other containers: [nava-it-pgb-noprep-311865294 nava-it-pgb-pooled-311865294 nava-it-pg-311865294]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +58316, writes +0, evictions +0
- a50, pk = 3 block 2 (arm B), try 1: n 64, unknown 63, peak parallel workers 7 (43 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- a50, pk = 3 block 3 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 38.12 ms ([smoke], gate 3), control p95 495.5 ms ([smoke], gate 80.3))
- a50, pk = 3 block 3 (arm B), try 1: after: floor p50 2.20 ms (pass, gate 3), control p95 114.9 ms ([smoke], gate 80.3); control n = 216, p50 70.0 ms; other containers: [nava-it-pgb-noprep-311865294 nava-it-pgb-pooled-311865294 nava-it-pg-311865294]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +109267, writes +0, evictions +0
- a50, pk = 3 block 3 (arm B), try 1: n 46, unknown 46, peak parallel workers 7 (47 samples), temp_files +0 (0 bytes, spill context only); gates [smoke]
- a50, pk = 3 block 4 (arm A), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 2.20 ms (pass, gate 3), control p95 114.9 ms ([smoke], gate 80.3))
- a50, pk = 3 block 4 (arm A), try 1: after: floor p50 2.95 ms (pass, gate 3), control p95 176.5 ms ([smoke], gate 80.3); control n = 193, p50 72.0 ms; other containers: [nava-it-pgb-noprep-311865294 nava-it-pgb-pooled-311865294 nava-it-pg-311865294]
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +106750, writes +0, evictions +0
- a50, pk = 3 block 4 (arm A), try 1: n 62, unknown 62, peak parallel workers 0 (46 samples), temp_files +28 (45396700 bytes, spill context only); gates [smoke]
- plan check, a50, pk = 3, arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, a50, pk = 3, arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather true, workers launched true (plans.md)

## (3e) result

| Cell | Arm | n (200) | non-200 | unknown | unknown share | ran a count | count phase p95 / p99 ms | count statement p99 ms | whole request p50 / p95 ms | peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) kp = 3, agents | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 289 | 0 | 0 | 0.00% | 289 | 47.7 / 55.3 | 40.1 | 100.6 / 162.3 | 0 |
| band (ii) kp = 3, agents | B (WithCountArm(140 ms, true): server settings) | 305 | 0 | 0 | 0.00% | 305 | 54.1 / 68.7 | 47.6 | 102.1 / 169.3 | 0 |
| a50, pk = 3 | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 130 | 0 | 128 | 98.46% | 130 | 201.3 / 218.0 | 200.8 | 250.2 / 331.6 | 0 |
| a50, pk = 3 | B (WithCountArm(140 ms, true): server settings) | 110 | 0 | 109 | 99.09% | 110 | 251.0 / 272.8 | 247.1 | 264.5 / 458.6 | 7 |

SMOKE, no verdict

(3a) leak check after (3e) (ADR-006-E2 E2-3: the verdict reads pg_ls_tmpdir() only):

- (3a) leak reading (3e), after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 92, temp_bytes 319611516; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading (3e), 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 92, temp_bytes 319611516; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp_files rose by 73 (121801584 bytes) over the (3e) blocks alone (gates and fixture left out): above 0, so the leak reading covered blocks that spilled.

**(3a) leak verdict after (3e): [smoke] (no pgsql_tmp file after the run or 60 s later)**

(3e) SMOKE, no verdict

(3a) S-A2-cancel cells: none selected (NAVA_PERF_SPIKE_CELLS)
