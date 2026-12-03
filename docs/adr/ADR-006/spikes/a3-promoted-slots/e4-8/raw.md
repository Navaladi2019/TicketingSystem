# TICK-747 field-index measurements, raw (2026-12-03T12:45:21Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 4m6s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: [nava-fiperf-pg-1885]
- transport floor (SELECT 1, 8 clients): p50 1.16 ms, p95 2.58 ms
- 1 fields flagged on the large tenant's ticket type only; side rows copied in 23s; ANALYZE: rfv_text 105ms, rfv_num 2ms, rfv_ts 2ms, rfv_bool 2ms
- side tables: rfv_bool 0 rows, 0 bytes heap, 16 kB indexes; rfv_num 0 rows, 0 bytes heap, 16 kB indexes; rfv_text 400000 rows, 32 MB heap, 76 MB indexes; rfv_ts 0 rows, 0 bytes heap, 16 kB indexes
- records: 1250 MB heap, 764 MB indexes

## TICK-1236: E4-8 equality cells and the post-ready window, on the shipped slot indexes, 8 clients, 20s per cell

- slot indexes: records_px_num_1_grp, records_px_num_1_plain, records_px_num_2_grp, records_px_num_2_plain, records_px_text_1_grp, records_px_text_1_plain, records_px_text_2_grp, records_px_text_2_plain, records_px_ts_1_grp, records_px_ts_1_plain
- autovacuum: autovacuum=on, autovacuum_analyze_scale_factor=0.1, autovacuum_naptime=60, autovacuum_vacuum_scale_factor=0.2
- tier on the large type: v10 39642, v20 79871, v5 20087
- priority on the large type: 1 19923, 2 59856, 3 200015, 4 80366, 5 39840
- breadth agents (agent-1's principal), records of the large type each sees:
  - agent-1: 3 groups, 24666 records (6.2%)
  - a25-1: 13 groups, 104490 records (26.1%)
  - a50-1: 25 groups, 200402 records (50.1%)
- pk fixture (value: records, visible to a6 / a50): 3: 200000, 15819 / 133409; 4: 123921, 7869 / 62488; 10: 26593, 0 / 0; 20: 21487, 494 / 494; 30: 19999, 0 / 0; 40: 8000, 484 / 4011
- records before the sweeps: n_live_tup 800000, n_dead_tup 0, autovacuum_count 0, autoanalyze_count 0, last_autoanalyze -, last_analyze 2026-12-03 12:49:07.188349+00

### Before the sweeps (priority on its side table)

| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| side: no filter, admin | **107.8** | 61.0 | 2412 | unscored | 1.2 | - | groups_pkey 51, records_list_updated 51, entity_definitions_number_prefix_key 1, buffers 211 | 0 / 0 |
| side: priority=3, admin | **112.4** | 73.4 | 2033 | unscored | 2.8 | - | records_list_updated 114, groups_pkey 51, entity_definitions_number_prefix_key 1, buffers 618 | 0 / 0 |

### Promote sweeps

- promoted pk -> slot 2 (px_num_2): 400 batches of 1000 in 2m5s; px_num_2 set: 400000
- promoted tier -> slot 3 (px_text_1): 400 batches of 1000 in 2m26s; px_text_1 set: 400000
- promoted priority -> slot 4 (px_text_2): 400 batches of 1000 in 2m32s; px_text_2 set: 400000

### Item 3: right after priority's sweep reaches ready (no VACUUM, no ANALYZE)

- records at ready: n_live_tup 800864, n_dead_tup 74453, autovacuum_count 5, autoanalyze_count 7, last_autoanalyze 2026-12-03 12:58:00.930272+00, last_analyze 2026-12-03 12:49:07.188349+00

| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| at ready: no filter, admin | **93.3** | 42.3 | 3174 | unscored | 1.0 | - | groups_pkey 51, records_list_updated 51, entity_definitions_number_prefix_key 1, buffers 211 | 0 / 0 |
| at ready: priority=3, admin | **102.9** | 52.5 | 2688 | unscored | 1.1 | records_px_text_2_plain 51 | groups_pkey 51, records_px_text_2_plain 51, entity_definitions_number_prefix_key 1, buffers 210 | 0 / 0 |

- records after the at-ready cells: n_live_tup 800864, n_dead_tup 74453, autovacuum_count 5, autoanalyze_count 7, last_autoanalyze 2026-12-03 12:58:00.930272+00, last_analyze 2026-12-03 12:49:07.188349+00
- VACUUM (ANALYZE) records in 1s: n_live_tup 800810, n_dead_tup 0, autovacuum_count 5, autoanalyze_count 7, last_autoanalyze 2026-12-03 12:58:00.930272+00, last_analyze 2026-12-03 12:58:49.812672+00

| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| settled: no filter, admin | **104.5** | 59.7 | 2526 | unscored | 1.7 | - | groups_pkey 51, records_list_updated 51, entity_definitions_number_prefix_key 1, buffers 211 | 0 / 0 |
| settled: priority=3, admin | **149.9** | 77.8 | 1869 | unscored | 1.1 | records_px_text_2_plain 51 | groups_pkey 51, records_px_text_2_plain 51, entity_definitions_number_prefix_key 1, buffers 210 | 0 / 0 |

### Host gate (no-filter control p95 <= 80.3 ms, TICK-1205), settled table

- other containers: [nava-fiperf-pg-1885]

| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| gate: no filter, a6 | **125.7** | 76.9 | 1923 | unscored | 3.7 | - | entity_definitions_pkey 51, groups_live_key 51, records_list_updated 50, buffers 1148 | 0 / 0 |
| gate: no filter, a26 | **131.4** | 78.3 | 1877 | unscored | 2.8 | - | entity_definitions_pkey 51, groups_live_key 51, records_list_updated 51, buffers 606 | 0 / 0 |
| gate: no filter, no ACL | **109.7** | 53.9 | 2666 | unscored | 1.5 | - | groups_pkey 51, records_list_updated 51, entity_definitions_number_prefix_key 1, buffers 211 | 0 / 0 |

- **host gate fails: the cells below are recorded, not scored. Retry on a quieter host.**

### E4-8 cells (A3-7 line 150 ms for a promoted field)

| Cell | p95 ms | p50 ms | n | Score | Page server ms | Slot index rows | Page plan (rows x loops) | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| text eq 10% (tier v10), a26 | **122.3** | 62.8 | 2196 | unscored | 4.3 | records_px_text_1_plain 51 | entity_definitions_pkey 51, groups_live_key 51, records_px_text_1_plain 51, buffers 1148 | 0 / 0 |
| pk anti-correlated 2% (pk 40, 8,000 oldest), no ACL | **131.2** | 61.8 | 2237 | unscored | 2.2 | records_px_num_2_plain 51 | groups 53, groups_live_key 53, records_px_num_2_plain 51, buffers 112 | 0 / 0 |

- other containers after: [nava-fiperf-pg-1885]; records: n_live_tup 800810, n_dead_tup 0, autovacuum_count 5, autoanalyze_count 7, last_autoanalyze 2026-12-03 12:58:00.930272+00, last_analyze 2026-12-03 12:58:49.812672+00
- records: 1574 MB heap, 1202 MB indexes
- slot index sizes: records_px_num_2_grp 88 MB, records_px_num_2_plain 73 MB, records_px_text_1_grp 58 MB, records_px_text_1_plain 48 MB, records_px_text_2_grp 52 MB, records_px_text_2_plain 43 MB
