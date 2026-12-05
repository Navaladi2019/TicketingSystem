# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T17:06:36Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m1s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 19s; ANALYZE: rfv_text 2ms, rfv_num 48ms, rfv_ts 1ms, rfv_bool 3ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 765 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## (3e) serial-count check (ADR-006-E2 E2-4)

- arm A: shipped: CountBudget 170ms, workers off in the savepoint Exec; arm B: WithCountArm(140 ms, true): server settings. Both on e.pool (perfTracer only): no gateCountTracer, no forced GUC.
- 8 clients, blocks of 15s, order A, B, B, A per cell; each cell is its own ABBA (band (ii) before the S-A2-cancel fixture, a50 after it). The (2a) host gate runs before and after each block; adjacent blocks share the reading between them. A block with a failed gate is rerun, up to 2 reruns.
- control gate, (3e) only (Technical Architect's ruling of 2026-12-03 on TICK-1098, a deviation from A2-8 (2a)'s 1.1 x 73 ms): calibrated per cell before block 1, see each cell's calibration lines; the floor gate (p50 <= 3 ms) is unchanged and judges every reading. Band (ii) settles first (CHECKPOINT, no autovacuum worker, then a quiet wait). Every gate reading records autovacuum, checkpointer/bgwriter and pg_stat_io deltas.
- band (ii) is TestA2Gate's: `filter[kp]=3` (48% of the type) round robin over P3-36's 200 agents (about 6% of the type each). The kit's Alice sees about 5% through one group; this ACL is the harness's documented stand-in (docs/data/adr-006-a2-gate.md).
- band (ii) settle: CHECKPOINT took 56ms; waited 0s for autovacuum workers on this database (seen: none); then 1m0s

### (3e) cell band (ii) kp = 3, agents: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- band (ii) kp = 3, agents calibration reading 1: floor p50 0.68 ms (pass, gate 3), control p95 86.2 ms (calibration reading); control n = 2937, p50 30.0 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +5128251, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 2: floor p50 1.74 ms (pass, gate 3), control p95 99.8 ms (calibration reading); control n = 2175, p50 50.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +4003086, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 3: floor p50 3.26 ms (FAIL, gate 3), control p95 96.3 ms (calibration reading); control n = 2025, p50 53.4 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3689012, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 4: floor p50 1.19 ms (pass, gate 3), control p95 82.7 ms (calibration reading); control n = 2361, p50 46.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +4247396, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 5: floor p50 2.38 ms (pass, gate 3), control p95 95.4 ms (calibration reading); control n = 1973, p50 55.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3570739, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 6: floor p50 1.66 ms (pass, gate 3), control p95 98.8 ms (calibration reading); control n = 1956, p50 55.0 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3566163, writes +0, evictions +0
- calibration of band (ii) kp = 3, agents: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 86.2, 99.8, 96.3, 82.7, 95.4, 98.8)
- **band (ii) kp = 3, agents: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6; the cell is inconclusive for host reasons**
- plan check, band (ii) kp = 3, agent-1 (reported only), arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, band (ii) kp = 3, agent-1 (reported only), arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather false, workers launched false (plans.md)

## S-A2-cancel

- fixtures in 1m18s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)

### (3e) cell a50, pk = 3: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- a50, pk = 3 calibration reading 1: floor p50 2.26 ms (pass, gate 3), control p95 89.2 ms (calibration reading); control n = 2108, p50 53.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +5940; pg_stat_io (client backend): reads +21000 (read_time +231.4 ms), hits +1497942, writes +0, evictions +21000
- a50, pk = 3 calibration reading 2: floor p50 2.36 ms (pass, gate 3), control p95 91.6 ms (calibration reading); control n = 2097, p50 52.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +33; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1329283, writes +0, evictions +0
- a50, pk = 3 calibration reading 3: floor p50 1.73 ms (pass, gate 3), control p95 89.9 ms (calibration reading); control n = 2189, p50 50.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1387817, writes +0, evictions +0
- calibration of a50, pk = 3: readings 1-3 stable (89.2, 91.6, 89.9 ms; max/min 1.027), median 89.9 ms, **cell control gate 98.9 ms** (1.1 x median); all readings, ms: 89.2, 91.6, 89.9
- a50, pk = 3 block 1 (arm A), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.73 ms (pass, gate 3), control p95 89.9 ms (pass, gate 98.9))
- a50, pk = 3 block 1 (arm A), try 1: after: floor p50 0.59 ms (pass, gate 3), control p95 93.1 ms (pass, gate 98.9); control n = 2060, p50 52.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1252535, writes +0, evictions +0
- a50, pk = 3 block 1 (arm A), try 1: n 474, unknown 433, peak parallel workers 0 (304 samples), temp_files +223 (515086360 bytes, spill context only); gates pass
- a50, pk = 3 block 2 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 0.59 ms (pass, gate 3), control p95 93.1 ms (pass, gate 98.9))
- a50, pk = 3 block 2 (arm B), try 1: after: floor p50 2.50 ms (pass, gate 3), control p95 91.8 ms (pass, gate 98.9); control n = 1962, p50 55.4 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1207089, writes +0, evictions +0
- a50, pk = 3 block 2 (arm B), try 1: n 464, unknown 436, peak parallel workers 7 (303 samples), temp_files +0 (0 bytes, spill context only); gates pass
- a50, pk = 3 block 3 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 2.50 ms (pass, gate 3), control p95 91.8 ms (pass, gate 98.9))
- a50, pk = 3 block 3 (arm B), try 1: after: floor p50 1.42 ms (pass, gate 3), control p95 89.8 ms (pass, gate 98.9); control n = 2215, p50 48.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1365108, writes +0, evictions +0
- a50, pk = 3 block 3 (arm B), try 1: n 545, unknown 508, peak parallel workers 7 (303 samples), temp_files +0 (0 bytes, spill context only); gates pass
- a50, pk = 3 block 4 (arm A), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.42 ms (pass, gate 3), control p95 89.8 ms (pass, gate 98.9))
- a50, pk = 3 block 4 (arm A), try 1: after: floor p50 1.06 ms (pass, gate 3), control p95 107.8 ms (FAIL, gate 98.9); control n = 1981, p50 57.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1221357, writes +0, evictions +0
- a50, pk = 3 block 4 (arm A), try 1: n 508, unknown 391, peak parallel workers 0 (302 samples), temp_files +647 (1738461544 bytes, spill context only); gates FAIL
- a50, pk = 3 block 4 (arm A), try 2: before: floor p50 2.10 ms (pass, gate 3), control p95 91.6 ms (pass, gate 98.9); control n = 2003, p50 55.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +1, requested +0, buffers_checkpoint +12, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1274715, writes +0, evictions +0
- a50, pk = 3 block 4 (arm A), try 2: after: floor p50 1.75 ms (pass, gate 3), control p95 86.3 ms (pass, gate 98.9); control n = 2152, p50 50.7 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1308819, writes +0, evictions +0
- a50, pk = 3 block 4 (arm A), try 2: n 515, unknown 390, peak parallel workers 0 (303 samples), temp_files +660 (1704085576 bytes, spill context only); gates pass
- plan check, a50, pk = 3, arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, a50, pk = 3, arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather true, workers launched true (plans.md)

## (3e) result

| Cell | Arm | n (200) | non-200 | unknown | unknown share | ran a count | count phase p95 / p99 ms | count statement p99 ms | whole request p50 / p95 ms | peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) kp = 3, agents | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| band (ii) kp = 3, agents | B (WithCountArm(140 ms, true): server settings) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| a50, pk = 3 | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 989 | 0 | 823 | 83.22% | 989 | 194.5 / 211.7 | 191.2 | 242.6 / 285.2 | 0 |
| a50, pk = 3 | B (WithCountArm(140 ms, true): server settings) | 1009 | 0 | 944 | 93.56% | 1009 | 197.0 / 218.6 | 195.0 | 230.5 / 310.4 | 7 |

- **(3e) cell band (ii) kp = 3, agents: INCONCLUSIVE**: pA 0.0000 (n 0), pB 0.0000 (n 0), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 0.0 ms (limit 350) (host: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6)
- **(3e) cell a50, pk = 3: PASS**: pA 0.8322 (n 989), pB 0.9356 (n 1009), SE 0.0142, margin 0.0284, limit pB + margin 0.9639; arm A whole-request p95 285.2 ms; plan: Gather A false, Gather B true, B launched true; arm B peak workers 7

**(3e) INCONCLUSIVE**

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) leak check after (3e) (ADR-006-E2 E2-3: the verdict reads pg_ls_tmpdir() only):

- (3a) leak reading (3e), after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 1548, temp_bytes 4155214036; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading (3e), 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 1550, temp_bytes 4159454128; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp_files rose by 1530 (3957633480 bytes) over the (3e) blocks alone (gates and fixture left out): above 0, so the leak reading covered blocks that spilled.

**(3a) leak verdict after (3e): PASS (no pgsql_tmp file after the run or 60 s later)**

(3e) INCONCLUSIVE

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) S-A2-cancel cells: none selected (NAVA_PERF_SPIKE_CELLS)
