# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-04T16:21:45Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 5m19s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 53s; ANALYZE: rfv_text 9ms, rfv_num 176ms, rfv_ts 7ms, rfv_bool 5ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 764 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## (3e) serial-count check (ADR-006-E2 E2-4)

- arm A: shipped: CountBudget 170ms, workers off in the savepoint Exec; arm B: WithCountArm(140 ms, true): server settings. Both on e.pool (perfTracer only): no gateCountTracer, no forced GUC.
- 8 clients, blocks of 15s, order A, B, B, A per cell; each cell is its own ABBA (band (ii) before the S-A2-cancel fixture, a50 after it). The (2a) host gate runs before and after each block; adjacent blocks share the reading between them. A block with a failed gate is rerun, up to 2 reruns.
- control gate, (3e) only (Technical Architect's ruling of 2026-12-03 on TICK-1098, a deviation from A2-8 (2a)'s 1.1 x 73 ms): calibrated per cell before block 1, see each cell's calibration lines; the floor gate (p50 <= 3 ms) is unchanged and judges every reading. Band (ii) settles first (CHECKPOINT, no autovacuum worker, then a quiet wait). Every gate reading records autovacuum, checkpointer/bgwriter and pg_stat_io deltas.
- band (ii) is TestA2Gate's: `filter[kp]=3` (48% of the type) round robin over P3-36's 200 agents (about 6% of the type each). The kit's Alice sees about 5% through one group; this ACL is the harness's documented stand-in (docs/data/adr-006-a2-gate.md).
- band (ii) settle: CHECKPOINT took 55ms; waited 0s for autovacuum workers on this database (seen: none); then 1m0s

### (3e) cell band (ii) kp = 3, agents: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- band (ii) kp = 3, agents calibration reading 1: floor p50 17.19 ms (FAIL, gate 3), control p95 965.2 ms (calibration reading); control n = 274, p50 364.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +589259, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 2: floor p50 8.44 ms (FAIL, gate 3), control p95 230.1 ms (calibration reading); control n = 901, p50 117.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1651916, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 3: floor p50 4.79 ms (FAIL, gate 3), control p95 126.2 ms (calibration reading); control n = 1442, p50 76.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +2616662, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 4: floor p50 7.07 ms (FAIL, gate 3), control p95 235.9 ms (calibration reading); control n = 1064, p50 81.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +1924690, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 5: floor p50 4.92 ms (FAIL, gate 3), control p95 117.7 ms (calibration reading); control n = 1625, p50 65.4 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3004082, writes +0, evictions +0
- band (ii) kp = 3, agents calibration reading 6: floor p50 4.09 ms (FAIL, gate 3), control p95 181.2 ms (calibration reading); control n = 1260, p50 80.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +2364429, writes +0, evictions +0
- calibration of band (ii) kp = 3, agents: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 965.2, 230.1, 126.2, 235.9, 117.7, 181.2)
- **band (ii) kp = 3, agents: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6; the cell is inconclusive for host reasons**
- plan check, band (ii) kp = 3, agent-1 (reported only), arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, band (ii) kp = 3, agent-1 (reported only), arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather false, workers launched false (plans.md)

## S-A2-cancel

- fixtures in 3m10s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)

### (3e) cell a50, pk = 3: ABBA

- calibration (Technical Architect's ruling, 2026-12-03): control-only readings until three in a row have max/min <= 1.15 with the floor passing, at most 6; the cell's control gate is 1.1 x their median; the cell is void with no stable three or a median over 150 ms.
- a50, pk = 3 calibration reading 1: floor p50 6.41 ms (FAIL, gate 3), control p95 177.6 ms (calibration reading); control n = 1331, p50 73.6 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +3828; pg_stat_io (client backend): reads +6997 (read_time +110.2 ms), hits +937524, writes +0, evictions +6997
- a50, pk = 3 calibration reading 2: floor p50 4.47 ms (FAIL, gate 3), control p95 180.5 ms (calibration reading); control n = 1373, p50 66.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +14; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +928955, writes +0, evictions +0
- a50, pk = 3 calibration reading 3: floor p50 3.07 ms (FAIL, gate 3), control p95 141.8 ms (calibration reading); control n = 1577, p50 63.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +20; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +998685, writes +0, evictions +0
- a50, pk = 3 calibration reading 4: floor p50 1.66 ms (pass, gate 3), control p95 144.5 ms (calibration reading); control n = 1410, p50 72.3 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +4; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +913784, writes +0, evictions +0
- a50, pk = 3 calibration reading 5: floor p50 3.23 ms (FAIL, gate 3), control p95 174.2 ms (calibration reading); control n = 1265, p50 83.2 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +4 (read_time +0.3 ms), hits +815693, writes +0, evictions +4
- a50, pk = 3 calibration reading 6: floor p50 3.61 ms (FAIL, gate 3), control p95 224.2 ms (calibration reading); control n = 1076, p50 92.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +722596, writes +0, evictions +0
- calibration of a50, pk = 3: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6 (control p95 of the readings, ms: 177.6, 180.5, 141.8, 144.5, 174.2, 224.2)
- **a50, pk = 3: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6; the cell is inconclusive for host reasons**
- plan check, a50, pk = 3, arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, a50, pk = 3, arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather true, workers launched true (plans.md)

## (3e) result

| Cell | Arm | n (200) | non-200 | unknown | unknown share | ran a count | count phase p95 / p99 ms | count statement p99 ms | whole request p50 / p95 ms | peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) kp = 3, agents | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| band (ii) kp = 3, agents | B (WithCountArm(140 ms, true): server settings) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| a50, pk = 3 | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| a50, pk = 3 | B (WithCountArm(140 ms, true): server settings) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |

- **(3e) cell band (ii) kp = 3, agents: INCONCLUSIVE**: pA 0.0000 (n 0), pB 0.0000 (n 0), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 0.0 ms (limit 350) (host: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6)
- **(3e) cell a50, pk = 3: INCONCLUSIVE**: pA 0.0000 (n 0), pB 0.0000 (n 0), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 0.0 ms; plan: Gather A false, Gather B true, B launched true; arm B peak workers 0 (host: calibration: control not stationary: no three readings in a row within 1.15x with the floor passing, in 6)

**(3e) INCONCLUSIVE**

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) leak check after (3e) (ADR-006-E2 E2-3: the verdict reads pg_ls_tmpdir() only):

- (3a) leak reading (3e), after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 18, temp_bytes 197580556; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading (3e), 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 20, temp_bytes 201820648; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp_files was 0 over the (3e) blocks: the (3a) leak reading did not see a spill; D-7E2-7 relies on runs 5 and 6 for the spill reading.

**(3a) leak verdict after (3e): PASS (no pgsql_tmp file after the run or 60 s later)**

(3e) INCONCLUSIVE

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) S-A2-cancel cells: none selected (NAVA_PERF_SPIKE_CELLS)
