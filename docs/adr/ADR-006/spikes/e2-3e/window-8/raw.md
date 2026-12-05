# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-05T02:57:10Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m4s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: []
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 23s; ANALYZE: rfv_text 2ms, rfv_num 64ms, rfv_ts 4ms, rfv_bool 3ms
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
- band (ii) settle: CHECKPOINT took 49ms; waited 0s for autovacuum workers on this database (seen: none); then 1m0s

### (3e) cell band (ii) kp = 3, agents: ABBA

- band (ii) kp = 3, agents: no control gate (Technical Architect's ruling (c) on TICK-1098, 2026-12-04): every block is gated on the floor only (p50 <= 3 ms before and after); the control readings are printed, not gated.
- band (ii) kp = 3, agents block 1 (arm A), try 1: before: floor p50 3.19 ms (FAIL, gate 3), control p95 110.5 ms (not gated); control n = 1791, p50 58.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3167149, writes +0, evictions +0
- band (ii) kp = 3, agents block 1 (arm A), try 1: after: floor p50 1.08 ms (pass, gate 3), control p95 98.7 ms (not gated); control n = 1900, p50 56.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3358576, writes +0, evictions +0
- band (ii) kp = 3, agents block 1 (arm A), try 1: n 1298, unknown 0, peak parallel workers 0 (301 samples), temp_files +0 (0 bytes, spill context only); gates FAIL
- band (ii) kp = 3, agents block 1 (arm A), try 2: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.08 ms (pass, gate 3), control p95 98.7 ms (not gated))
- band (ii) kp = 3, agents block 1 (arm A), try 2: after: floor p50 1.61 ms (pass, gate 3), control p95 100.0 ms (not gated); control n = 1955, p50 55.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3427484, writes +0, evictions +0
- band (ii) kp = 3, agents block 1 (arm A), try 2: n 1314, unknown 0, peak parallel workers 0 (301 samples), temp_files +0 (0 bytes, spill context only); gates pass
- band (ii) kp = 3, agents block 2 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.61 ms (pass, gate 3), control p95 100.0 ms (not gated))
- band (ii) kp = 3, agents block 2 (arm B), try 1: after: floor p50 1.59 ms (pass, gate 3), control p95 91.5 ms (not gated); control n = 2053, p50 52.9 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3544165, writes +0, evictions +0
- band (ii) kp = 3, agents block 2 (arm B), try 1: n 1207, unknown 0, peak parallel workers 0 (301 samples), temp_files +0 (0 bytes, spill context only); gates pass
- band (ii) kp = 3, agents block 3 (arm B), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.59 ms (pass, gate 3), control p95 91.5 ms (not gated))
- band (ii) kp = 3, agents block 3 (arm B), try 1: after: floor p50 1.63 ms (pass, gate 3), control p95 92.4 ms (not gated); control n = 2035, p50 53.8 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3563747, writes +0, evictions +0
- band (ii) kp = 3, agents block 3 (arm B), try 1: n 1104, unknown 0, peak parallel workers 0 (302 samples), temp_files +0 (0 bytes, spill context only); gates pass
- band (ii) kp = 3, agents block 4 (arm A), try 1: before-gate = the last gate reading, the previous block's after-gate or the last calibration reading (floor p50 1.63 ms (pass, gate 3), control p95 92.4 ms (not gated))
- band (ii) kp = 3, agents block 4 (arm A), try 1: after: floor p50 0.59 ms (pass, gate 3), control p95 95.6 ms (not gated); control n = 2056, p50 53.1 ms; other containers: []
  - PostgreSQL during this reading (counters flush up to ~10 s late): autovacuum at start: none; at end: none; pg_stat_bgwriter (PostgreSQL 16 keeps the checkpointer's counters there): checkpoints timed +0, requested +0, buffers_checkpoint +0, buffers_clean +0, buffers_backend +0, buffers_alloc +0; pg_stat_io (client backend): reads +0 (read_time +0.0 ms), hits +3605236, writes +0, evictions +0
- band (ii) kp = 3, agents block 4 (arm A), try 1: n 1226, unknown 0, peak parallel workers 0 (301 samples), temp_files +0 (0 bytes, spill context only); gates pass
- plan check, band (ii) kp = 3, agent-1 (reported only), arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, band (ii) kp = 3, agent-1 (reported only), arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather false, workers launched false (plans.md)

## S-A2-cancel

- fixtures in 1m32s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)

### (3e) cell a50, pk = 3: carried over from window 7 (NAVA_E3_CELLS=band2), not run

## (3e) result

| Cell | Arm | n (200) | non-200 | unknown | unknown share | ran a count | count phase p95 / p99 ms | count statement p99 ms | whole request p50 / p95 ms | peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) kp = 3, agents | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 2540 | 0 | 0 | 0.00% | 2540 | 49.0 / 61.5 | 47.9 | 89.2 / 132.3 | 0 |
| band (ii) kp = 3, agents | B (WithCountArm(140 ms, true): server settings) | 2311 | 0 | 0 | 0.00% | 2311 | 50.7 / 69.9 | 50.8 | 95.6 / 149.0 | 0 |

- carried over, not measured in this run: a50, pk = 3 (carried over from window 7, 2026-12-04, harness b7bd6ad8): pA 0.8322 (n 989), pB 0.9356 (n 1009), arm A whole-request p95 285.2 ms; plan: Gather A false, Gather B true, B launched true, arm B peak workers 7
- **(3e) cell band (ii) kp = 3, agents: PASS**: pA 0.0000 (n 2540), pB 0.0000 (n 2311), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 132.3 ms (limit 350)
- **(3e) cell a50, pk = 3 (carried over from window 7, 2026-12-04, harness b7bd6ad8): PASS**: pA 0.8322 (n 989), pB 0.9356 (n 1009), SE 0.0142, margin 0.0284, limit pB + margin 0.9639; arm A whole-request p95 285.2 ms; plan: Gather A false, Gather B true, B launched true; arm B peak workers 7

**(3e) PASS**

(3a) leak check after (3e) (ADR-006-E2 E2-3: the verdict reads pg_ls_tmpdir() only):

- (3a) leak reading (3e), after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 16, temp_bytes 193340464; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading (3e), 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 16, temp_bytes 193340464; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp_files was 0 over the (3e) blocks: the (3a) leak reading did not see a spill; D-7E2-7 relies on runs 5 and 6 for the spill reading.

**(3a) leak verdict after (3e): PASS (no pgsql_tmp file after the run or 60 s later)**

(3e) PASS

(3a) S-A2-cancel cells: none selected (NAVA_PERF_SPIKE_CELLS)
