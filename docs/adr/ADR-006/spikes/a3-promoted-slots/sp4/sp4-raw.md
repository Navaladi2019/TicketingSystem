# TICK-747 field-index measurements, raw (2026-11-29T07:39:24Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m6s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: [nava-fiperf-pg-53955] (this harness's own PostgreSQL, started by `run.sh` as `nava-fiperf-pg-$$`; no foreign `nava-*` container)
- transport floor (SELECT 1, 8 clients): p50 0.54 ms, p95 1.08 ms
- 8 fields flagged on all 400 ticket types; side rows copied in 4m40s; ANALYZE: rfv_text 216ms, rfv_num 127ms, rfv_ts 90ms, rfv_bool 7.173s
- side tables: rfv_bool 3200000 rows, 258 MB heap, 619 MB indexes; rfv_num 800000 rows, 71 MB heap, 152 MB indexes; rfv_text 1600000 rows, 129 MB heap, 308 MB indexes; rfv_ts 800000 rows, 71 MB heap, 152 MB indexes
- records: 1250 MB heap, 764 MB indexes

- breadth agents (agent-1's principal), records of the large type each sees through any ACL branch:
  - agent-1: 3 groups, 24666 records (6.2%)
  - a25-1: 13 groups, 104490 records (26.1%)
  - a50-1: 25 groups, 200402 records (50.1%)

## TICK-1213 SP-4: slot order key (P-1), plain index (P-2), shape rule (P-3), §7 lines 1a and 3; 8 clients, lists 20s per cell, writes 30s per cell, 3 reps, work_mem 4MB

- autovacuum: autovacuum=on, autovacuum_naptime=60, autovacuum_vacuum_scale_factor=0.2, checkpoint_timeout=300, full_page_writes=on, max_wal_size=8192, wal_compression=off
- pk fixture (value: records, visible to a6 / a50): 3: 200000, 15819 / 133409; 4: 123921, 7869 / 62488; 10: 26593, 0 / 0; 20: 21487, 494 / 494; 30: 19999, 0 / 0; 40: 8000, 484 / 4011
- foreign keys to records.id outside the side tables: [workflow_ref.record_id cascade_start.record_id record_write_keys.record_id record_shares.record_id]; large-type records referenced by one: 7869
- fixture (pk and age into data, VACUUM FULL, targets) in 1m55s; records: 1250 MB heap, 579 MB indexes, 10 indexes; 48703 unreferenced pk-4 records left over
- transport floor before (SELECT 1, 8 clients): p50 0.55 ms, p95 1.13 ms: host gate (p50 <= 3 ms) passes; other containers: [nava-fiperf-pg-53955] (the harness's own PostgreSQL)
- no-filter control before: a6 p95 92.5 ms, admin p95 72.1 ms (P3-36 gate: <= 1.1 x 73 = 80.3 ms)

### (a) DDL: five slots and px_list_at, the BEFORE trigger, group and plain index per slot (alone, no live mix)

| Statement | Wall | Locks on records held (sampled every 2 ms) | DDL waiting on a lock | Writers waiting on a lock: max / time | Live ops overlapping | their p95 ms | their max ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| ALTER TABLE records ADD COLUMN x 6 (five slots and px_list_at, one statement) | 7ms | AccessExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_num_1 | 8ms | ShareUpdateExclusiveLock (seen over 4ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_num_2 | 8ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_text_1 | 8ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_text_2 | 7ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_ts_1 | 7ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE TRIGGER sp4_slot_sync (BEFORE INSERT OR UPDATE OF data, updated_at) | 6ms | ShareRowExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_1_grp (all NULL) | 549ms | ShareUpdateExclusiveLock (seen over 541ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_1_plain (all NULL) | 530ms | ShareUpdateExclusiveLock (seen over 518ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_2_grp (all NULL) | 535ms | ShareUpdateExclusiveLock (seen over 526ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_2_plain (all NULL) | 647ms | ShareUpdateExclusiveLock (seen over 636ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_1_grp (all NULL) | 615ms | ShareUpdateExclusiveLock (seen over 608ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_1_plain (all NULL) | 602ms | ShareUpdateExclusiveLock (seen over 588ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_2_grp (all NULL) | 618ms | ShareUpdateExclusiveLock (seen over 608ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_2_plain (all NULL) | 624ms | ShareUpdateExclusiveLock (seen over 606ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_ts_1_grp (all NULL) | 599ms | ShareUpdateExclusiveLock (seen over 583ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_ts_1_plain (all NULL) | 609ms | ShareUpdateExclusiveLock (seen over 600ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |

| Promotion sweep (alone, no pause) | Duration | Batches | Batch p50 / p95 ms | WAL | n_dead_tup after |
| --- | --- | --- | --- | --- | --- |
| score -> px_num_1 | 2m27s | 400 | 325 / 546 | 1.77 GB | 196527 |
| pk -> px_num_2 | 2m40s | 400 | 422 / 567 | 2.09 GB | 136476 |
| tier -> px_text_1 | 2m39s | 400 | 388 / 581 | 1.29 GB | 61351 |
| zone -> px_text_2 | 2m40s | 400 | 408 / 580 | 2.39 GB | 190058 |
| opened -> px_ts_1 | 2m53s | 400 | 437 / 618 | 1.46 GB | 144973 |

- VACUUM (ANALYZE) after the sweeps (what autovacuum would do; no VACUUM FULL): 2s
- sizes: records 1580 MB heap, 1388 MB indexes; slot indexes: sp4_px_num_1_grp 93 MB, sp4_px_num_1_plain 77 MB, sp4_px_num_2_grp 95 MB, sp4_px_num_2_plain 78 MB, sp4_px_text_1_grp 59 MB, sp4_px_text_1_plain 49 MB, sp4_px_text_2_grp 58 MB, sp4_px_text_2_plain 49 MB, sp4_px_ts_1_grp 51 MB, sp4_px_ts_1_plain 43 MB
- px_list_at check after the sweeps (CI-4 style, want 0): 0

### (d) ABAB write run: D7 vs slot (group only) vs slot (group + plain), 3 reps, 30s per cell, 8 clients

D7 n: n of (score, tier, opened, zone, b2) flagged with side rows, no slot, slot trigger disabled. Slot n: the same n flagged and mapped, trigger on, px_list_at maintained. Updates and the delete run with n = 1 (score), the same as line 1a. Update and delete targets of a slot arm carry exactly their n slot values and px_list_at; D7 targets carry none. The delete is as nava_app, one record per tenant transaction (scratch grant and policy), on 800 targets per client per cell (the cell ends when they run out).

| Arm | Write | n | ops/s | p50 ms | p95 ms | WAL B/op | WAL records/op | FPI/op | records HOT / updates | errors |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D7 (rep 1) | insert, 1 promoted | 8437 | 281.2 | 27.8 | **42.0** | 12102 | 36.8 | 0.55 | - | 0 |
| D7 (rep 1) | update promoted field (score) | 3100 | 103.3 | 69.2 | **151.9** | 33200 | 39.5 | 4.36 | 0 / 3100 (0%) | 0 |
| D7 (rep 1) | update unrelated field (b001) | 3780 | 126.0 | 64.2 | **85.8** | 8305 | 31.9 | 0.20 | 0 / 3780 (0%) | 0 |
| D7 (rep 1) | delete | 6400 | 213.3 | 16.6 | **21.3** | 22133 | 19.4 | 3.30 | - | 0 |
| D7 (rep 1) | insert, 3 promoted | 6062 | 202.1 | 34.9 | **65.4** | 13994 | 46.0 | 0.70 | - | 0 |
| group (rep 1) | insert, 1 promoted | 7554 | 251.8 | 31.1 | **46.8** | 13130 | 38.9 | 0.71 | - | 0 |
| group (rep 1) | update promoted field (score) | 3098 | 103.3 | 69.2 | **158.3** | 22089 | 37.8 | 2.69 | 0 / 3098 (0%) | 0 |
| group (rep 1) | update unrelated field (b001) | 3754 | 125.1 | 66.0 | **85.4** | 10266 | 31.6 | 0.52 | 0 / 3754 (0%) | 0 |
| group (rep 1) | delete | 6400 | 213.3 | 12.3 | **18.9** | 24575 | 20.5 | 3.62 | - | 0 |
| group (rep 1) | insert, 3 promoted | 5939 | 198.0 | 38.6 | **58.3** | 18849 | 50.1 | 1.44 | - | 0 |
| group + plain (rep 1) | insert, 1 promoted | 7342 | 244.7 | 30.8 | **47.3** | 14022 | 38.7 | 0.79 | - | 0 |
| group + plain (rep 1) | update promoted field (score) | 3473 | 115.8 | 68.8 | **102.2** | 23346 | 42.5 | 2.76 | 0 / 3473 (0%) | 0 |
| group + plain (rep 1) | update unrelated field (b001) | 3828 | 127.6 | 63.7 | **92.8** | 8245 | 32.5 | 0.10 | 0 / 3828 (0%) | 0 |
| group + plain (rep 1) | delete | 6400 | 213.3 | 13.9 | **49.1** | 12427 | 21.0 | 1.83 | - | 0 |
| group + plain (rep 1) | insert, 3 promoted | 6466 | 215.5 | 36.1 | **56.0** | 14944 | 51.6 | 0.65 | - | 0 |
| group + plain (rep 2) | insert, 1 promoted | 8243 | 274.8 | 29.0 | **43.9** | 15101 | 41.0 | 1.50 | - | 0 |
| group + plain (rep 2) | update promoted field (score) | 3033 | 101.1 | 72.4 | **136.6** | 32679 | 38.2 | 4.25 | 0 / 3033 (0%) | 0 |
| group + plain (rep 2) | update unrelated field (b001) | 3159 | 105.3 | 70.5 | **138.6** | 7661 | 32.4 | 0.04 | 0 / 3159 (0%) | 0 |
| group + plain (rep 2) | delete | 6400 | 213.3 | 13.4 | **18.9** | 23935 | 21.0 | 3.52 | - | 0 |
| group + plain (rep 2) | insert, 3 promoted | 6079 | 202.6 | 36.7 | **70.0** | 17269 | 51.8 | 1.06 | - | 0 |
| group (rep 2) | insert, 1 promoted | 8110 | 270.3 | 29.8 | **43.9** | 13593 | 39.5 | 0.75 | - | 0 |
| group (rep 2) | update promoted field (score) | 3520 | 117.3 | 67.1 | **114.3** | 7754 | 36.7 | 0.02 | 0 / 3520 (0%) | 0 |
| group (rep 2) | update unrelated field (b001) | 3867 | 128.9 | 64.4 | **88.1** | 15282 | 31.3 | 1.46 | 0 / 3867 (0%) | 0 |
| group (rep 2) | delete | 6400 | 213.3 | 13.4 | **18.7** | 24380 | 20.9 | 3.60 | - | 0 |
| group (rep 2) | insert, 3 promoted | 5813 | 193.8 | 39.4 | **58.6** | 18232 | 48.1 | 1.33 | - | 0 |
| D7 (rep 2) | insert, 1 promoted | 7619 | 254.0 | 29.4 | **50.9** | 12736 | 37.2 | 0.65 | - | 0 |
| D7 (rep 2) | update promoted field (score) | 3163 | 105.4 | 74.9 | **106.4** | 29400 | 43.4 | 3.67 | 0 / 3163 (0%) | 0 |
| D7 (rep 2) | update unrelated field (b001) | 3482 | 116.1 | 65.1 | **128.0** | 7288 | 30.3 | 0.04 | 0 / 3482 (0%) | 0 |
| D7 (rep 2) | delete | 6400 | 213.3 | 14.3 | **19.3** | 13817 | 20.5 | 2.01 | - | 0 |
| D7 (rep 2) | insert, 3 promoted | 6858 | 228.6 | 33.6 | **51.6** | 10136 | 45.2 | 0.02 | - | 0 |
| D7 (rep 3) | insert, 1 promoted | 7335 | 244.5 | 28.9 | **62.5** | 11599 | 36.7 | 0.45 | - | 0 |
| D7 (rep 3) | update promoted field (score) | 3631 | 121.0 | 67.1 | **85.7** | 30495 | 37.6 | 3.84 | 0 / 3631 (0%) | 0 |
| D7 (rep 3) | update unrelated field (b001) | 3358 | 111.9 | 66.1 | **139.3** | 7280 | 30.3 | 0.05 | 0 / 3358 (0%) | 0 |
| D7 (rep 3) | delete | 6400 | 213.3 | 13.3 | **19.2** | 24114 | 20.0 | 3.60 | - | 0 |
| D7 (rep 3) | insert, 3 promoted | 6348 | 211.6 | 35.6 | **56.5** | 19150 | 49.5 | 1.43 | - | 0 |
| group (rep 3) | insert, 1 promoted | 6660 | 222.0 | 34.1 | **57.1** | 13566 | 37.6 | 0.79 | - | 0 |
| group (rep 3) | update promoted field (score) | 3249 | 108.3 | 75.6 | **97.7** | 21086 | 37.0 | 2.43 | 0 / 3249 (0%) | 0 |
| group (rep 3) | update unrelated field (b001) | 3296 | 109.9 | 72.9 | **101.2** | 12576 | 31.3 | 0.94 | 0 / 3296 (0%) | 0 |
| group (rep 3) | delete | 6400 | 213.3 | 16.2 | **48.5** | 24611 | 20.6 | 3.71 | - | 0 |
| group (rep 3) | insert, 3 promoted | 5568 | 185.6 | 39.9 | **60.5** | 15308 | 48.1 | 0.78 | - | 0 |
| group + plain (rep 3) | insert, 1 promoted | 6300 | 210.0 | 34.7 | **58.5** | 9685 | 38.6 | 0.05 | - | 0 |
| group + plain (rep 3) | update promoted field (score) | 2729 | 91.0 | 75.7 | **176.3** | 26726 | 38.1 | 3.24 | 0 / 2729 (0%) | 0 |
| group + plain (rep 3) | update unrelated field (b001) | 3317 | 110.6 | 70.0 | **101.4** | 7562 | 32.3 | 0.04 | 0 / 3317 (0%) | 0 |
| group + plain (rep 3) | delete | 6400 | 213.3 | 15.7 | **20.3** | 13809 | 19.2 | 2.05 | - | 0 |
| group + plain (rep 3) | insert, 3 promoted | 4873 | 162.4 | 41.8 | **81.5** | 18008 | 58.4 | 0.86 | - | 0 |

#### (d) lines against D7 (mean of 3 reps; range in brackets)

| Line | Op | Metric | D7 | group only | ratio | score | group + plain | ratio | score |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1a | insert, 1 promoted | ops/s | 259.9 [244.5-281.2] | 248.0 [222.0-270.3] | 0.954 | pass (provisional) | 243.2 [210.0-274.8] | 0.936 | pass (provisional) |
| 1b | insert, 3 promoted | ops/s | 214.1 [202.1-228.6] | 192.4 [185.6-198.0] | 0.899 | **fail** (provisional) | 193.5 [162.4-215.5] | 0.904 | pass (provisional) |
| 2a | update promoted field (score) | p95 ms | 114.7 [85.7-151.9] | 123.4 [97.7-158.3] | 1.076 | pass (provisional) | 138.4 [102.2-176.3] | 1.207 | **fail** (provisional) |
| 2b | update unrelated field (b001) | p95 ms | 117.7 [85.8-139.3] | 91.6 [85.4-101.2] | 0.778 | pass | 110.9 [92.8-138.6] | 0.943 | pass |
| 3 | delete | p95 ms | 19.9 [19.2-21.3] | 28.7 [18.7-48.5] | 1.441 | **fail** | 29.4 [18.9-49.1] | 1.475 | **fail** |
- WAL B/op (mean): insert, 1 promoted: D7 12146, group 13430, group + plain 12936; insert, 3 promoted: D7 14427, group 17463, group + plain 16740; update promoted field (score): D7 31031, group 16976, group + plain 27584; update unrelated field (b001): D7 7624, group 12708, group + plain 7823; delete: D7 20021, group 24522, group + plain 16724
- px_list_at check after (d) (CI-4 style, `count(*) WHERE px_list_at IS DISTINCT FROM CASE WHEN <any px_* non-null> THEN updated_at END`, want 0): **0** of 864924 records

- read fixture: age -> px_num_3 swept and indexed; churn before the read cells: n_dead_tup 0, n_live_tup 865182, updates since the fixture 3024637 (HOT 223940), autovacuums 9, relallvisible 212299 of 212299 pages
- age < 3000: 103564 records of the type; median updated_at rank of those rows 1500 (0 = oldest); score < 3000: 181737 records

### (b) read cells on the P-1/P-2 shapes (order key px_list_at, group + plain index per slot), line 150 ms

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S-b1 broad 50% (pk 3), a6, compiled | **105.1** | 70.5 | 2140 | pass | 1.1 | 0.0 / 10.4 / 4.2 | nested loop: records_list_requester 298, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2063 | nested loop: sp4_px_num_2_grp 1001, buffers 742 | 0 / 0 |
| S-b1 broad 50% (pk 3), a6, per-group merge | **118.3** | 70.3 | 2058 | pass | 1.2 | 0.0 / 9.1 / 4.6 | nested loop: records_list_requester 298, sp4_px_num_2_grp 153, entity_definitions_pkey 51, 105 inner loops, buffers 1658 | nested loop: sp4_px_num_2_grp 1001, buffers 758 | 0 / 0 |
| S-b1 broad 50% (pk 3), a25, compiled | **95.6** | 59.0 | 2495 | pass | 1.1 | 0.0 / 10.5 / 4.4 | nested loop: records_list_requester 232, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1664 | nested loop: sp4_px_num_2_grp 1001, buffers 758 | 0 / 0 |
| S-b1 broad 50% (pk 3), a25, per-group merge | **124.6** | 99.7 | 1536 | pass | 1.1 | 0.0 / 18.0 / 14.0 | nested loop: sp4_px_num_2_grp 663, records_list_requester 232, entity_definitions_pkey 51, 105 inner loops, buffers 2238 | nested loop: sp4_px_num_2_grp 1001, buffers 758 | 0 / 0 |
| S-b1 broad 50% (pk 3), a50, compiled | **108.9** | 62.7 | 2314 | pass | 1.6 | 0.0 / 6.5 / 5.3 | nested loop: records_list_requester 154, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1604 | nested loop: sp4_px_num_2_grp 1001, buffers 758 | 0 / 0 |
| S-b1 broad 50% (pk 3), a50, per-group merge | **141.6** | 109.3 | 1361 | pass (provisional) | 1.4 | 0.0 / 22.5 / 15.1 | nested loop: sp4_px_num_2_grp 1275, records_list_requester 154, entity_definitions_pkey 51, 105 inner loops, buffers 2936 | nested loop: sp4_px_num_2_grp 1001, buffers 758 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a6, compiled | **94.0** | 60.2 | 2450 | pass | 1.7 | 0.0 / 6.8 / 5.3 | nested loop: sp4_px_num_2_grp 475, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1989 | nested loop: sp4_px_num_2_grp 475, records_list_requester 9, record_shares 3, 3 inner loops, buffers 1549 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a6, per-group merge | **108.2** | 67.1 | 2179 | pass | 1.1 | 0.0 / 7.4 / 6.1 | nested loop: sp4_px_num_2_grp 153, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 1659 | nested loop: sp4_px_num_2_grp 475, records_list_requester 9, record_shares 3, 3 inner loops, buffers 1549 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a25, compiled | **94.0** | 57.6 | 2557 | pass | 1.1 | 0.0 / 7.2 / 4.4 | nested loop: entity_definitions_pkey 51, groups_live_key 51, sp4_px_num_2_plain 51, 105 inner loops, buffers 1739 | nested loop: sp4_px_num_2_grp 1001, buffers 775 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a25, per-group merge | **123.0** | 92.0 | 1634 | pass | 1.2 | 0.0 / 19.7 / 10.7 | nested loop: sp4_px_num_2_grp 663, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2241 | nested loop: sp4_px_num_2_grp 1001, buffers 792 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a50, compiled | **90.2** | 55.5 | 2636 | pass | 1.1 | 0.0 / 6.7 / 4.3 | nested loop: entity_definitions_pkey 51, groups_live_key 51, sp4_px_num_2_plain 51, 105 inner loops, buffers 1639 | nested loop: sp4_px_num_2_grp 1001, buffers 771 | 0 / 0 |
| S-b1 anti-correlated 2% (pk 40), a50, per-group merge | **148.0** | 111.8 | 1326 | pass (provisional) | 1.2 | 0.0 / 21.9 / 13.2 | nested loop: sp4_px_num_2_grp 1275, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2942 | nested loop: sp4_px_num_2_grp 1001, buffers 781 | 0 / 0 |
| S-b2 broad 50% (pk 3), no ACL, plain index | **72.6** | 42.8 | 3451 | pass | 1.1 | 0.0 / 1.3 / 1.1 | nested loop: groups_pkey 51, sp4_px_num_2_plain 51, entity_definitions_number_prefix_key 1, 51 inner loops, buffers 211 | join: sp4_px_num_2_plain 1001, buffers 725 | 0 / 0 |
| S-b2 in 17% (pk 10, 20, 30), no ACL, plain index | **710.8** | 445.8 | 345 | **miss** | 1.1 | 0.0 / 248.0 / 1.1 | nested loop: records 68079, sp4_px_num_2_plain 68079, groups 53, buffers 53047 | join: sp4_px_num_2_plain 1001, buffers 733 | 0 / 0 |
| S-c2 num lt 2% (score < 200), a50, compiled | **326.0** | 292.3 | 551 | **miss** | 1.1 | 0.0 / 115.8 / 3.2 | nested loop: sp4_px_num_1_plain 86488, records 55213, entity_definitions_pkey 51, 105 inner loops, buffers 34992 | nested loop: sp4_px_num_1_grp 1001, buffers 448 | 0 / 0 |
| S-c2 num lt 2% (score < 200), a50, per-group merge | **627.9** | 571.6 | 282 | **miss** | 1.1 | 0.0 / 226.0 / 13.3 | nested loop: sp4_px_num_1_grp 55213, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 113543 | nested loop: sp4_px_num_1_grp 1001, records_list_group_state 0, buffers 1135 | 0 / 0 |
| S-c2 num gte 2% (score >= 9800), a50, compiled | **112.5** | 81.5 | 1865 | pass | 1.1 | 0.0 / 21.3 / 4.3 | nested loop: sp4_px_num_1_plain 6687, records 3348, entity_definitions_pkey 51, 105 inner loops, buffers 8165 | nested loop: sp4_px_num_1_grp 1001, buffers 1595 | 0 / 0 |
| S-c2 num gte 2% (score >= 9800), a50, per-group merge | **196.1** | 153.1 | 992 | **miss** | 1.1 | 0.0 / 38.7 / 14.0 | nested loop: sp4_px_num_1_grp 3348, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 10707 | nested loop: sp4_px_num_1_grp 1001, records_list_group_state 0, buffers 2434 | 0 / 0 |
| S-c2 num range 2% (2000 <= score < 2200), a50, compiled | **119.4** | 81.3 | 1853 | pass | 1.1 | 0.0 / 22.1 / 4.6 | nested loop: sp4_px_num_1_plain 6836, records 3380, entity_definitions_pkey 51, 105 inner loops, buffers 8329 | nested loop: sp4_px_num_1_grp 1001, buffers 1454 | 0 / 0 |
| S-c2 num range 2% (2000 <= score < 2200), a50, per-group merge | **190.4** | 154.4 | 989 | **miss** | 1.1 | 0.0 / 46.0 / 17.2 | nested loop: sp4_px_num_1_grp 3380, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 10863 | nested loop: sp4_px_num_1_grp 1001, records_list_group_state 0, buffers 2477 | 0 / 0 |
| S-c2 text eq 2% (tier v2), a50, compiled | **89.9** | 57.8 | 2573 | pass | 1.1 | 0.0 / 6.7 / 4.7 | nested loop: entity_definitions_pkey 51, groups_live_key 51, sp4_px_text_1_plain 51, 105 inner loops, buffers 1628 | nested loop: sp4_px_text_1_grp 1001, buffers 783 | 0 / 0 |
| S-c2 text eq 2% (tier v2), a50, per-group merge | **154.9** | 122.8 | 1225 | **miss** (provisional) | 2.0 | 0.0 / 24.8 / 16.4 | nested loop: sp4_px_text_1_grp 1275, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2902 | nested loop: sp4_px_text_1_grp 1001, buffers 770 | 0 / 0 |
| S-c2 text in 3 values 2.26% (tier v2, v025, v001), a50, compiled | **107.5** | 76.5 | 1971 | pass | 1.1 | 0.0 / 21.1 / 5.2 | nested loop: records 3771, sp4_px_text_1_grp 3771, entity_definitions_pkey 51, 105 inner loops, buffers 5538 | nested loop: sp4_px_text_1_grp 1001, buffers 924 | 0 / 0 |
| S-c2 text in 3 values 2.26% (tier v2, v025, v001), a50, per-group merge | **172.8** | 137.7 | 1095 | **miss** | 1.2 | 0.0 / 36.5 / 17.1 | nested loop: sp4_px_text_1_grp 3771, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 5596 | nested loop: sp4_px_text_1_grp 1001, buffers 808 | 0 / 0 |
| S-c2 num in 3 values 17% (pk 10, 20, 30), a50, compiled | **100.3** | 63.7 | 2317 | pass | 1.1 | 0.0 / 7.3 / 5.4 | nested loop: records 487, sp4_px_num_2_grp 487, entity_definitions_pkey 51, 105 inner loops, buffers 2340 | nested loop: sp4_px_num_2_grp 487, records_list_requester 7, record_shares 3, 3 inner loops, buffers 1890 | 0 / 0 |
| S-c2 num in 3 values 17% (pk 10, 20, 30), a50, per-group merge | **151.7** | 117.1 | 1279 | **miss** (provisional) | 1.2 | 0.0 / 26.0 / 17.8 | nested loop: sp4_px_num_2_grp 487, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2340 | nested loop: sp4_px_num_2_grp 487, records_list_requester 7, record_shares 3, 3 inner loops, buffers 1892 | 0 / 0 |
| S-c3 num lt 10% (score < 1000), a50, compiled | **469.9** | 421.8 | 384 | **miss** | 1.1 | 0.0 / 166.9 / 3.1 | nested loop: sp4_px_num_1_plain 113696, records 68842, entity_definitions_pkey 51, 105 inner loops, buffers 56186 | nested loop: sp4_px_num_1_grp 1001, buffers 448 | 0 / 0 |
| S-c3 num lt 10% (score < 1000), a50, per-group merge | **821.8** | 754.7 | 216 | **miss** | 1.1 | 0.0 / 298.5 / 11.4 | nested loop: sp4_px_num_1_grp 68842, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 150872 | nested loop: sp4_px_num_1_grp 1001, records_list_group_state 0, buffers 1135 | 0 / 0 |
| S-c3 num lt 20% (score < 2000), a50, compiled | **605.1** | 544.8 | 296 | **miss** | 1.1 | 0.0 / 212.5 / 2.9 | nested loop: sp4_px_num_1_plain 147758, records 85874, entity_definitions_pkey 51, 105 inner loops, buffers 76131 | nested loop: sp4_px_num_1_grp 1001, buffers 448 | 0 / 0 |
| S-c3 num lt 20% (score < 2000), a50, per-group merge | **1202.8** | 1017.8 | 159 | **miss** | 1.1 | 0.0 / 477.7 / 10.7 | nested loop: records_list_group 200070, records 85874, records_list_group_state 50706, 105 inner loops, buffers 251990 | nested loop: sp4_px_num_1_grp 1001, records_list_group_state 0, buffers 1135 | 0 / 0 |
| S-c3 text eq 10% (tier v10), a50, compiled | **97.3** | 59.6 | 2444 | pass | 0.6 | 0.0 / 7.0 / 4.3 | nested loop: entity_definitions_pkey 51, groups_live_key 51, sp4_px_text_1_plain 51, 105 inner loops, buffers 1614 | nested loop: sp4_px_text_1_grp 1001, buffers 722 | 0 / 0 |
| S-c3 text eq 10% (tier v10), a50, per-group merge | **152.5** | 125.4 | 1210 | **miss** (provisional) | 1.2 | 0.0 / 24.0 / 15.3 | nested loop: sp4_px_text_1_grp 1275, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2899 | nested loop: sp4_px_text_1_grp 1001, buffers 732 | 0 / 0 |
| S-c3 text eq 20% (tier v20), a50, compiled | **88.2** | 59.8 | 2493 | pass | 1.1 | 0.0 / 8.7 / 4.9 | nested loop: entity_definitions_pkey 51, groups_live_key 51, sp4_px_text_1_plain 51, 105 inner loops, buffers 1660 | nested loop: sp4_px_text_1_grp 1001, buffers 754 | 0 / 0 |
| S-c3 text eq 20% (tier v20), a50, per-group merge | **162.5** | 125.2 | 1196 | **miss** (provisional) | 1.7 | 0.0 / 26.5 / 17.3 | nested loop: sp4_px_text_1_grp 1275, entity_definitions_pkey 51, groups_live_key 51, 105 inner loops, buffers 2901 | nested loop: sp4_px_text_1_grp 1001, buffers 772 | 0 / 0 |
| range num lt 30%, spread evenly (score < 3000), no ACL, plain index | **1107.9** | 993.5 | 163 | **miss** | 1.7 | 0.0 / 412.7 / 0.7 | nested loop: records 181737, sp4_px_num_1_plain 181737, groups 53, buffers 89312 | join: sp4_px_num_1_plain 1001, buffers 298 | 0 / 0 |
| range num lt 30%, spread evenly (score < 3000), a6, compiled | **219.0** | 176.6 | 897 | **miss** | 1.1 | 0.0 / 72.4 / 9.1 | nested loop: records_list_group_state 27903, records 10950, records_list_requester 117, 105 inner loops, buffers 28069 | nested loop: sp4_px_num_1_grp 1001, buffers 6793 | 0 / 0 |
| range num lt 30%, spread evenly (score < 3000), a6, per-group merge | **220.1** | 184.7 | 852 | **miss** | 1.6 | 0.0 / 63.2 / 11.2 | nested loop: records_list_group 27903, records 10950, records_list_requester 117, 105 inner loops, buffers 29333 | nested loop: records_list_group 9898, records 1001, records_list_group_state 0, buffers 3330 | 0 / 0 |
| range num lt 30%, anti-correlated (age < 3000), no ACL, plain index | **751.7** | 655.2 | 248 | **miss** | 1.1 | 0.0 / 267.5 / 0.7 | nested loop: records 103564, sp4_px_num_3_plain 103564, groups 53, buffers 69141 | join: sp4_px_num_3_plain 1001, buffers 739 | 0 / 0 |
| range num lt 30%, anti-correlated (age < 3000), a6, compiled | **158.0** | 132.2 | 1203 | **miss** (provisional) | 0.7 | 0.0 / 51.0 / 9.9 | nested loop: sp4_px_num_3_grp 6233, records_list_requester 123, entity_definitions_pkey 51, 105 inner loops, buffers 12971 | nested loop: sp4_px_num_3_grp 1001, buffers 12130 | 0 / 0 |
| range num lt 30%, anti-correlated (age < 3000), a6, per-group merge | **201.0** | 143.4 | 1057 | **miss** | 1.7 | 0.0 / 43.0 / 8.3 | nested loop: sp4_px_num_3_grp 6233, records_list_requester 123, entity_definitions_pkey 51, 105 inner loops, buffers 11662 | nested loop: sp4_px_num_3_grp 1001, records_list_group_state 0, buffers 1382 | 0 / 0 |
| R-e num lt 30%, anti-correlated (age < 3000), sort -created_at (not steered), no ACL, plain index | **844.2** | 745.3 | 216 | **miss** | 1.6 | 0.0 / 342.5 / 0.9 | nested loop: groups_pkey 51, records_list_created 51, entity_definitions_number_prefix_key 1, 51 inner loops, buffers 289201 | join: sp4_px_num_3_plain 1001, buffers 739 | 0 / 0 |

### (e) demote and promote sweeps of zone -> px_text_2 (1,000-record batches, 500 ms pause) and REINDEX CONCURRENTLY, under the live mix (D10: live p95 within +25%, lock <= ROW EXCLUSIVE)

| Step | Duration | Batches | Batch p50 / p95 / max ms | Strongest relation lock on records (sampled every 2 ms) | Writers waiting: max / time | WAL | FPI | n_dead_tup after | live p95 during | D10 delta |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| demote sweep (px_text_2 := NULL, state removing) | 10m10s | 480 | 761 / 1216 / 3559 | RowExclusiveLock | 2 / 973ms | 5.59 GB | 703828 | 132869 | 128.2 | +2.5% (pass) |
| promote sweep (px_text_2 := coerce(zone), state backfilling) | 13m49s | 522 | 1008 / 1715 / 5234 | RowExclusiveLock | 2 / 2.236s | 6.82 GB | 917422 | 68943 | 132.4 | +5.9% (pass) |
| REINDEX INDEX CONCURRENTLY sp4_px_text_2_grp | 6.759s | - | - | ShareUpdateExclusiveLock (seen over 6.754s) | 1 / 6ms | - | - | - | 964.9 | +671.5% |

| Live mix window | Length | ops/s | p50 ms | **p95 ms** | p99 ms | create p95 | patch p95 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| before the sweeps | 60 s | 116.1 | 71.7 | **125.1** | 175.5 | 70.8 | 145.3 |
| during the demote sweep (px_text_2 := NULL, state removing) | 610 s | 101.0 | 80.4 | **128.2** | 213.5 | 75.4 | 154.6 |
| during the promote sweep (px_text_2 := coerce(zone), state backfilling) | 829 s | 102.0 | 79.8 | **132.4** | 216.0 | 77.7 | 160.1 |
| during the REINDEX CONCURRENTLY | 7 s | 28.1 | 128.7 | **964.9** | 1302.6 | 809.4 | 1175.0 |
- live errors: map[]
- autovacuum catch-up: first autovacuum of records to finish after the promote sweep: 2m19s after the sweep ended; now n_dead_tup 76593, n_live_tup 955983, updates since the fixture 4119151 (HOT 242370), autovacuums 14, relallvisible 157471 of 228487 pages
- px_list_at check after (e) (want 0): 0

### S-b3: the large type with 4 copies of its 400k (same values, ACL, groups, slots and px_list_at), line 150 ms

- 2779790 records of the type after the copies (17m37s); records 4970 MB heap, 6457 MB indexes

| Cell | p95 ms | p50 ms | n | Score | Floor p50 ms | Server ms pre / page / count | Page plan | Count plan | errors / timeouts |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S-b3 2M+, broad 50% (pk 3), no ACL, plain index | **116.1** | 65.1 | 2295 | pass | 1.7 | 0.0 / 1.4 / 1.2 | nested loop: groups_pkey 51, sp4_px_num_2_plain 51, entity_definitions_number_prefix_key 1, 51 inner loops, buffers 211 | join: sp4_px_num_2_plain 1001, buffers 995 | 0 / 0 |
| S-b3 2M+, broad 50% (pk 3), a6, compiled | **129.1** | 88.8 | 1708 | pass | 1.2 | 0.0 / 19.7 / 5.8 | nested loop: records_list_requester 1490, records_list_assignee 180, entity_definitions_pkey 51, 105 inner loops, buffers 8882 | nested loop: sp4_px_num_2_grp 1001, buffers 996 | 0 / 0 |
| S-b3 2M+, broad 50% (pk 3), a6, per-group merge | **152.3** | 107.5 | 1422 | **miss** (provisional) | 1.7 | 0.0 / 22.0 / 7.6 | nested loop: records_list_requester 1490, records_list_assignee 180, sp4_px_num_2_grp 153, 105 inner loops, buffers 8571 | nested loop: sp4_px_num_2_grp 1001, buffers 998 | 0 / 0 |

### (b) pass conditions per cell (equality cells: every slot arm reads <= 51 + epsilon rows, taken as 102, and p95 <= 150 ms; range and in cells recorded)

| Set | Cell | Agent (groups) | Shape | p95 ms | slot-index scans | max rows per slot scan | max rows other records scan | max full-Sort input | (b) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S-b1 | broad 50% (pk 3) | a6 (3) | compiled | 105.1 | 1 | 51 | 298 | 298 | pass |
| S-b1 | broad 50% (pk 3) | a6 (3) | per-group merge | 118.3 | 3 | 51 | 298 | 298 | pass |
| S-b1 | broad 50% (pk 3) | a25 (13) | compiled | 95.6 | 1 | 51 | 232 | 232 | pass |
| S-b1 | broad 50% (pk 3) | a25 (13) | per-group merge | 124.6 | 13 | 51 | 232 | 746 | pass |
| S-b1 | broad 50% (pk 3) | a50 (25) | compiled | 108.9 | 1 | 51 | 154 | 154 | pass |
| S-b1 | broad 50% (pk 3) | a50 (25) | per-group merge | 141.6 | 25 | 51 | 154 | 1346 | pass |
| S-b1 | anti-correlated 2% (pk 40) | a6 (3) | compiled | 94.0 | 1 | 475 | 9 | 475 | **fail** |
| S-b1 | anti-correlated 2% (pk 40) | a6 (3) | per-group merge | 108.2 | 4 | 51 | 9 | 162 | pass |
| S-b1 | anti-correlated 2% (pk 40) | a25 (13) | compiled | 94.0 | 1 | 51 | 8 | 59 | pass |
| S-b1 | anti-correlated 2% (pk 40) | a25 (13) | per-group merge | 123.0 | 14 | 51 | 8 | 671 | pass |
| S-b1 | anti-correlated 2% (pk 40) | a50 (25) | compiled | 90.2 | 1 | 51 | 7 | 58 | pass |
| S-b1 | anti-correlated 2% (pk 40) | a50 (25) | per-group merge | 148.0 | 26 | 51 | 7 | 1282 | pass |
| S-b2 | broad 50% (pk 3) | none | single scan (no ACL) | 72.6 | 1 | 51 | 0 | 0 | pass |
| S-b2 | in 17% (pk 10, 20, 30) | none | single scan (no ACL) | 710.8 | 0 | 0 | 0 | 68079 | recorded: **miss** |
| S-c2 | num lt 2% (score < 200) | a50 (25) | compiled | 326.0 | 0 | 0 | 2 | 55213 | recorded: **miss** |
| S-c2 | num lt 2% (score < 200) | a50 (25) | per-group merge | 627.9 | 25 | 2546 | 2 | 2546 | recorded: **miss** |
| S-c2 | num gte 2% (score >= 9800) | a50 (25) | compiled | 112.5 | 0 | 0 | 4 | 3348 | recorded (range/in) |
| S-c2 | num gte 2% (score >= 9800) | a50 (25) | per-group merge | 196.1 | 25 | 163 | 4 | 1280 | recorded: **miss** |
| S-c2 | num range 2% (2000 <= score < 2200) | a50 (25) | compiled | 119.4 | 0 | 0 | 6 | 3380 | recorded (range/in) |
| S-c2 | num range 2% (2000 <= score < 2200) | a50 (25) | per-group merge | 190.4 | 25 | 168 | 6 | 1281 | recorded: **miss** |
| S-c2 | text eq 2% (tier v2) | a50 (25) | compiled | 89.9 | 1 | 51 | 3 | 54 | pass |
| S-c2 | text eq 2% (tier v2) | a50 (25) | per-group merge | 154.9 | 26 | 51 | 3 | 1278 | **fail** |
| S-c2 | text in 3 values 2.26% (tier v2, v025, v001) | a50 (25) | compiled | 107.5 | 0 | 0 | 3 | 3771 | recorded (range/in) |
| S-c2 | text in 3 values 2.26% (tier v2, v025, v001) | a50 (25) | per-group merge | 172.8 | 26 | 174 | 3 | 1278 | recorded: **miss** |
| S-c2 | num in 3 values 17% (pk 10, 20, 30) | a50 (25) | compiled | 100.3 | 0 | 0 | 7 | 487 | recorded (range/in) |
| S-c2 | num in 3 values 17% (pk 10, 20, 30) | a50 (25) | per-group merge | 151.7 | 19 | 169 | 7 | 169 | recorded: **miss** |
| S-c3 | num lt 10% (score < 1000) | a50 (25) | compiled | 469.9 | 0 | 0 | 19 | 68842 | recorded: **miss** |
| S-c3 | num lt 10% (score < 1000) | a50 (25) | per-group merge | 821.8 | 25 | 3120 | 19 | 3120 | recorded: **miss** |
| S-c3 | num lt 20% (score < 2000) | a50 (25) | compiled | 605.1 | 0 | 0 | 41 | 85874 | recorded: **miss** |
| S-c3 | num lt 20% (score < 2000) | a50 (25) | per-group merge | 1202.8 | 0 | 0 | 41 | 3831 | recorded: **miss** |
| S-c3 | text eq 10% (tier v10) | a50 (25) | compiled | 97.3 | 1 | 51 | 25 | 77 | pass |
| S-c3 | text eq 10% (tier v10) | a50 (25) | per-group merge | 152.5 | 26 | 51 | 25 | 1301 | **fail** |
| S-c3 | text eq 20% (tier v20) | a50 (25) | compiled | 88.2 | 1 | 51 | 48 | 105 | pass |
| S-c3 | text eq 20% (tier v20) | a50 (25) | per-group merge | 162.5 | 26 | 51 | 48 | 1329 | **fail** |
| range | num lt 30%, spread evenly (score < 3000) | none | single scan (no ACL) | 1107.9 | 0 | 0 | 0 | 181737 | recorded: **miss** |
| range | num lt 30%, spread evenly (score < 3000) | a6 (3) | compiled | 219.0 | 0 | 0 | 117 | 10950 | recorded: **miss** |
| range | num lt 30%, spread evenly (score < 3000) | a6 (3) | per-group merge | 220.1 | 0 | 0 | 117 | 4055 | recorded: **miss** |
| range | num lt 30%, anti-correlated (age < 3000) | none | single scan (no ACL) | 751.7 | 0 | 0 | 0 | 103564 | recorded: **miss** |
| range | num lt 30%, anti-correlated (age < 3000) | a6 (3) | compiled | 158.0 | 1 | 6233 | 123 | 6233 | recorded: **miss** |
| range | num lt 30%, anti-correlated (age < 3000) | a6 (3) | per-group merge | 201.0 | 3 | 2108 | 123 | 2108 | recorded: **miss** |
| R-e | num lt 30%, anti-correlated (age < 3000), sort -created_at (not steered) | none | single scan (no ACL) | 844.2 | 0 | 0 | 51 | 0 | recorded: **miss** |
| S-b3 | 2M+, broad 50% (pk 3) | none | single scan (no ACL) | 116.1 | 1 | 51 | 0 | 0 | pass |
| S-b3 | 2M+, broad 50% (pk 3) | a6 (3) | compiled | 129.1 | 1 | 51 | 1490 | 1490 | pass |
| S-b3 | 2M+, broad 50% (pk 3) | a6 (3) | per-group merge | 152.3 | 4 | 51 | 1490 | 1490 | **fail** |

### (c) P-3 shape rule: no ACL -> one scan; ACL -> per-group merge iff the group branch has <= G = 8 groups (rule A); rule B adds the slot MCV: merge iff groups x 51 < estimated matches in the visible groups (and groups <= 16). Pass: the chosen shape p95 <= 150 ms or within 10% of the faster shape

| Set | Cell | Agent (groups) | est. matches in visible groups | compiled p95 | merge p95 | rule A picks | A | rule B picks | B |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| S-b1 | broad 50% (pk 3) | a6 (3) | 6387 | 105.1 | 118.3 | merge | pass | merge | pass |
| S-b1 | broad 50% (pk 3) | a25 (13) | 29303 | 95.6 | 124.6 | compiled | pass | merge | pass |
| S-b1 | broad 50% (pk 3) | a50 (25) | 57762 | 108.9 | 141.6 | compiled | pass | compiled | pass |
| S-b1 | anti-correlated 2% (pk 40) | a6 (3) | 243 | 94.0 | 108.2 | merge | pass | merge | pass |
| S-b1 | anti-correlated 2% (pk 40) | a25 (13) | 1116 | 94.0 | 123.0 | compiled | pass | merge | pass |
| S-b1 | anti-correlated 2% (pk 40) | a50 (25) | 2201 | 90.2 | 148.0 | compiled | pass | compiled | pass |
| S-c2 | num lt 2% (score < 200) | a50 (25) | 7011 | 326.0 | 627.9 | compiled | pass | compiled | pass |
| S-c2 | num gte 2% (score >= 9800) | a50 (25) | 555 | 112.5 | 196.1 | compiled | pass | compiled | pass |
| S-c2 | num range 2% (2000 <= score < 2200) | a50 (25) | 574 | 119.4 | 190.4 | compiled | pass | compiled | pass |
| S-c2 | text eq 2% (tier v2) | a50 (25) | 2001 | 89.9 | 154.9 | compiled | pass | compiled | pass |
| S-c2 | text in 3 values 2.26% (tier v2, v025, v001) | a50 (25) | 2190 | 107.5 | 172.8 | compiled | pass | compiled | pass |
| S-c2 | num in 3 values 17% (pk 10, 20, 30) | a50 (25) | 20145 | 100.3 | 151.7 | compiled | pass | compiled | pass |
| S-c3 | num lt 10% (score < 1000) | a50 (25) | 9456 | 469.9 | 821.8 | compiled | pass | compiled | pass |
| S-c3 | num lt 20% (score < 2000) | a50 (25) | 12229 | 605.1 | 1202.8 | compiled | pass | compiled | pass |
| S-c3 | text eq 10% (tier v10) | a50 (25) | 9392 | 97.3 | 152.5 | compiled | pass | compiled | pass |
| S-c3 | text eq 20% (tier v20) | a50 (25) | 19738 | 88.2 | 162.5 | compiled | pass | compiled | pass |
| S-b3 | 2M+, broad 50% (pk 3) | a6 (3) | 52306 | 129.1 | 152.3 | merge | **fail** | merge | **fail** |

- no-filter control after (2M+ type, churned): a6 p95 125.6 ms, admin p95 109.0 ms
- transport floor after (SELECT 1, 8 clients): p50 1.11 ms, p95 1.82 ms: host gate (p50 <= 3 ms) passes; other containers: [docker: exit status 0xc0000142]
