# TICK-1048 / TICK-1083 A2-8 (2), (2a), (3a), raw (2026-12-03T17:35:40Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 2m18s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- CountBudget 170ms; other containers at start: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- parallel settings (server): max_parallel_workers = 8, max_parallel_workers_per_gather = 2, max_worker_processes = 8
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 22s; ANALYZE: rfv_text 1ms, rfv_num 54ms, rfv_ts 2ms, rfv_bool 1ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 400000 rows, 36 MB heap, 76 MB indexes; rfv_text 0 rows, 8192 bytes heap, 16 kB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1042 MB heap, 763 MB indexes
- kp on the large type: 1: 3976, 2: 4081, 3: 191830, 4: 200113
- kp = 3 visible to agent-1 (desk rule groups): 11551

**(2) verdict: not run (NAVA_PERF_GATE_ATTEMPTS=0)**

## (3e) serial-count check (ADR-006-E2 E2-4)

- arm A: shipped: CountBudget 170ms, workers off in the savepoint Exec; arm B: WithCountArm(140 ms, true): server settings. Both on e.pool (perfTracer only): no gateCountTracer, no forced GUC.
- 8 clients, blocks of 15s, order A, B, B, A per cell; each cell is its own ABBA (band (ii) before the S-A2-cancel fixture, a50 after it). The (2a) host gate runs before and after each block; adjacent blocks share the reading between them. A block with a failed gate is rerun, up to 2 reruns.
- band (ii) is TestA2Gate's: `filter[kp]=3` (48% of the type) round robin over P3-36's 200 agents (about 6% of the type each). The kit's Alice sees about 5% through one group; this ACL is the harness's documented stand-in (docs/data/adr-006-a2-gate.md).

### (3e) cell band (ii) kp = 3, agents: ABBA

- band (ii) kp = 3, agents block 1 (arm A), try 1: before: floor p50 2.17 ms (pass, gate 3), control p95 94.2 ms (FAIL, gate 80.3); control n = 2351, p50 43.2 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 1: after: floor p50 1.09 ms (pass, gate 3), control p95 143.5 ms (FAIL, gate 80.3); control n = 1441, p50 75.5 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 1: n 1333, unknown 0, peak parallel workers 0 (302 samples), temp_files +0 (0 bytes, spill context only); gates FAIL
- band (ii) kp = 3, agents block 1 (arm A), try 2: before: floor p50 3.14 ms (FAIL, gate 3), control p95 127.8 ms (FAIL, gate 80.3); control n = 1599, p50 66.6 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 2: after: floor p50 4.50 ms (FAIL, gate 3), control p95 181.5 ms (FAIL, gate 80.3); control n = 1008, p50 110.7 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 2: n 1528, unknown 0, peak parallel workers 0 (298 samples), temp_files +0 (0 bytes, spill context only); gates FAIL
- band (ii) kp = 3, agents block 1 (arm A), try 3: before: floor p50 1.92 ms (pass, gate 3), control p95 182.3 ms (FAIL, gate 80.3); control n = 1045, p50 104.5 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 3: after: floor p50 1.12 ms (pass, gate 3), control p95 116.7 ms (FAIL, gate 80.3); control n = 1725, p50 61.2 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- band (ii) kp = 3, agents block 1 (arm A), try 3: n 661, unknown 0, peak parallel workers 0 (297 samples), temp_files +0 (0 bytes, spill context only); gates FAIL
- **band (ii) kp = 3, agents: block 1 (arm A) failed its host gates on 3 tries; the cell is inconclusive for host reasons**
- plan check, band (ii) kp = 3, agent-1 (reported only), arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, band (ii) kp = 3, agent-1 (reported only), arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather false, workers launched false (plans.md)

## S-A2-cancel

- fixtures in 1m26s: pk values 3:155850 4:156021 10:26593 20:21487 30:19999 31:20000 77:50; visible a6 24055, a50 200379
- visibility map: rfv_bool 0% all-visible, rfv_num 27% all-visible, rfv_text 0% all-visible (the kp rows of rfv_num were vacuumed before the fixture; the pk rows were not)

### (3e) cell a50, pk = 3: ABBA

- a50, pk = 3 block 1 (arm A), try 1: before: floor p50 0.67 ms (pass, gate 3), control p95 78.1 ms (pass, gate 80.3); control n = 3247, p50 31.0 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- a50, pk = 3 block 1 (arm A), try 1: after: floor p50 1.10 ms (pass, gate 3), control p95 80.5 ms (FAIL, gate 80.3); control n = 3105, p50 31.6 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- a50, pk = 3 block 1 (arm A), try 1: n 652, unknown 142, peak parallel workers 0 (304 samples), temp_files +1201 (2695169316 bytes, spill context only); gates FAIL
- a50, pk = 3 block 1 (arm A), try 2: before: floor p50 1.13 ms (pass, gate 3), control p95 85.6 ms (FAIL, gate 80.3); control n = 2603, p50 38.5 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- a50, pk = 3 block 1 (arm A), try 2: after: floor p50 1.06 ms (pass, gate 3), control p95 79.9 ms (pass, gate 80.3); control n = 3026, p50 33.9 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- a50, pk = 3 block 1 (arm A), try 2: n 633, unknown 135, peak parallel workers 0 (303 samples), temp_files +1162 (2609291988 bytes, spill context only); gates FAIL
- a50, pk = 3 block 1 (arm A), try 3: before-gate = the previous block's after-gate (floor p50 1.06 ms (pass, gate 3), control p95 79.9 ms (pass, gate 80.3))
- a50, pk = 3 block 1 (arm A), try 3: after: floor p50 0.55 ms (pass, gate 3), control p95 80.6 ms (FAIL, gate 80.3); control n = 3076, p50 31.4 ms; other containers: [nava-s19-accept-ui nava-s19-accept-admin-purge nava-s19-accept-admin-worker nava-s19-accept-admin-relay nava-s19-accept-admin-groupsync nava-s19-accept-admin-onboard nava-s19-accept-admin nava-s19-accept-onboard]
- a50, pk = 3 block 1 (arm A), try 3: n 597, unknown 168, peak parallel workers 0 (302 samples), temp_files +1067 (2443677064 bytes, spill context only); gates FAIL
- **a50, pk = 3: block 1 (arm A) failed its host gates on 3 tries; the cell is inconclusive for host reasons**
- plan check, a50, pk = 3, arm A: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '170'; SET LOCAL max_parallel_workers_per_gather = 0`; Gather false, workers launched false (plans.md)
- plan check, a50, pk = 3, arm B: savepoint Exec `SAVEPOINT list_count; SET LOCAL statement_timeout = '140'`; Gather true, workers launched true (plans.md)

## (3e) result

| Cell | Arm | n (200) | non-200 | unknown | unknown share | ran a count | count phase p95 / p99 ms | count statement p99 ms | whole request p50 / p95 ms | peak parallel workers |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| band (ii) kp = 3, agents | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| band (ii) kp = 3, agents | B (WithCountArm(140 ms, true): server settings) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| a50, pk = 3 | A (shipped: CountBudget 170ms, workers off in the savepoint Exec) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |
| a50, pk = 3 | B (WithCountArm(140 ms, true): server settings) | 0 | 0 | 0 | 0.00% | 0 | 0.0 / 0.0 | 0.0 | 0.0 / 0.0 | 0 |

- **(3e) cell band (ii) kp = 3, agents: INCONCLUSIVE**: pA 0.0000 (n 0), pB 0.0000 (n 0), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 0.0 ms (limit 350) (host: block 1 (arm A) failed its host gates on 3 tries)
- **(3e) cell a50, pk = 3: INCONCLUSIVE**: pA 0.0000 (n 0), pB 0.0000 (n 0), SE 0.0000, margin 0.0100, limit pB + margin 0.0100; arm A whole-request p95 0.0 ms; plan: Gather A false, Gather B true, B launched true; arm B peak workers 0 (host: block 1 (arm A) failed its host gates on 3 tries)

**(3e) INCONCLUSIVE**

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) leak check after (3e) (ADR-006-E2 E2-3: the verdict reads pg_ls_tmpdir() only):

- (3a) leak reading (3e), after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 3448, temp_bytes 7945718924; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- (3a) leak reading (3e), 60 s after the run: pg_ls_tmpdir() 0 files (0 bytes); spill context only (proves a spill happened, never a leak): temp_files 3450, temp_bytes 7949959016; reported, not gated: base/pgsql_tmp entries 0, parallel workers running 0
- temp_files rose by 3430 (7748138368 bytes) over the (3e) blocks alone (gates and fixture left out): above 0, so the leak reading covered blocks that spilled.

**(3a) leak verdict after (3e): PASS (no pgsql_tmp file after the run or 60 s later)**

(3e) INCONCLUSIVE

INCONCLUSIVE: another run is required; the merge gate stays closed

(3a) S-A2-cancel cells: none selected (NAVA_PERF_SPIKE_CELLS)
