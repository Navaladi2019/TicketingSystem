# TICK-747 field-index measurements, raw (2026-11-29T18:02:46Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m9s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: [nava-fiperf-pg-34553]
- transport floor (SELECT 1, 8 clients): p50 0.58 ms, p95 1.30 ms
- 8 fields flagged on all 400 ticket types; side rows copied in 5m17s; ANALYZE: rfv_text 179ms, rfv_num 93ms, rfv_ts 78ms, rfv_bool 8.193s
- side tables: rfv_bool 3200000 rows, 258 MB heap, 617 MB indexes; rfv_num 800000 rows, 71 MB heap, 152 MB indexes; rfv_text 1600000 rows, 129 MB heap, 307 MB indexes; rfv_ts 800000 rows, 71 MB heap, 152 MB indexes
- records: 1250 MB heap, 763 MB indexes

- breadth agents (agent-1's principal), records of the large type each sees through any ACL branch:
  - agent-1: 3 groups, 24666 records (6.2%)
  - a25-1: 13 groups, 104490 records (26.1%)
  - a50-1: 25 groups, 200402 records (50.1%)

## TICK-1213 SP-4: slot order key (P-1), plain index (P-2), shape rule (P-3), §7 lines 1a and 3; 8 clients, lists 20s per cell, writes 30s per cell, 5 reps, work_mem 4MB

**NAVA_PERF_SP4_DIAG=1: ADR-006-E3 E3-2 diagnostic window (delete and 2a only). Recorded, never scored.**

- autovacuum: autovacuum=on, autovacuum_naptime=60, autovacuum_vacuum_scale_factor=0.2, checkpoint_timeout=300, full_page_writes=on, max_wal_size=8192, wal_compression=off
- pk fixture (value: records, visible to a6 / a50): 3: 200000, 15819 / 133409; 4: 123921, 7869 / 62488; 10: 26593, 0 / 0; 20: 21487, 494 / 494; 30: 19999, 0 / 0; 40: 8000, 484 / 4011
- foreign keys to records.id outside the side tables: [workflow_ref.record_id cascade_start.record_id record_write_keys.record_id record_shares.record_id]; large-type records referenced by one: 7869
- fixture (pk and age into data, VACUUM FULL, targets) in 2m9s; records: 1250 MB heap, 579 MB indexes, 10 indexes; 10303 unreferenced pk-4 records left over
- transport floor before (SELECT 1, 8 clients): p50 1.07 ms, p95 2.18 ms: host gate (p50 <= 3 ms) passes; other containers: [nava-fiperf-pg-34553]
- no-filter control before: a6 p95 63.3 ms, admin p95 51.5 ms (P3-36 gate: <= 1.1 x 73 = 80.3 ms)

### (a) DDL: five slots and px_list_at, the BEFORE trigger, group and plain index per slot (alone, no live mix)

| Statement | Wall | Locks on records held (sampled every 2 ms) | DDL waiting on a lock | Writers waiting on a lock: max / time | Live ops overlapping | their p95 ms | their max ms |
| --- | --- | --- | --- | --- | --- | --- | --- |
| ALTER TABLE records ADD COLUMN x 6 (five slots and px_list_at, one statement) | 6ms | AccessExclusiveLock (seen over 4ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_num_1 | 6ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_num_2 | 7ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_text_1 | 7ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_text_2 | 7ms | ShareUpdateExclusiveLock (seen over 0s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE STATISTICS (mcv) px_ts_1 | 7ms | ShareUpdateExclusiveLock (seen over 5ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE TRIGGER sp4_slot_sync (BEFORE INSERT OR UPDATE OF data, updated_at) | 7ms | ShareRowExclusiveLock (seen over 5ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_1_grp (all NULL) | 1.108s | ShareUpdateExclusiveLock (seen over 1.098s) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_1_plain (all NULL) | 719ms | ShareUpdateExclusiveLock (seen over 708ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_2_grp (all NULL) | 694ms | ShareUpdateExclusiveLock (seen over 686ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_num_2_plain (all NULL) | 671ms | ShareUpdateExclusiveLock (seen over 659ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_1_grp (all NULL) | 787ms | ShareUpdateExclusiveLock (seen over 780ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_1_plain (all NULL) | 794ms | ShareUpdateExclusiveLock (seen over 786ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_2_grp (all NULL) | 716ms | ShareUpdateExclusiveLock (seen over 710ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_text_2_plain (all NULL) | 761ms | ShareUpdateExclusiveLock (seen over 750ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_ts_1_grp (all NULL) | 625ms | ShareUpdateExclusiveLock (seen over 617ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |
| CREATE INDEX CONCURRENTLY sp4_px_ts_1_plain (all NULL) | 706ms | ShareUpdateExclusiveLock (seen over 698ms) | 0s | 0 / 0s | 0 | 0.0 | 0.0 |

| Promotion sweep (alone, no pause) | Duration | Batches | Batch p50 / p95 ms | WAL | n_dead_tup after |
| --- | --- | --- | --- | --- | --- |
| score -> px_num_1 | 2m45s | 400 | 393 / 612 | 1.78 GB | 195721 |
| pk -> px_num_2 | 2m59s | 400 | 431 / 679 | 2.13 GB | 185070 |
| tier -> px_text_1 | 2m57s | 400 | 452 / 632 | 1.24 GB | 174602 |
| zone -> px_text_2 | 3m3s | 400 | 434 / 624 | 2.30 GB | 179707 |
| opened -> px_ts_1 | 3m15s | 400 | 469 / 751 | 2.50 GB | 181180 |

- VACUUM (ANALYZE) after the sweeps (what autovacuum would do; no VACUUM FULL): 2s
- sizes: records 1583 MB heap, 1336 MB indexes; slot indexes: sp4_px_num_1_grp 85 MB, sp4_px_num_1_plain 70 MB, sp4_px_num_2_grp 84 MB, sp4_px_num_2_plain 69 MB, sp4_px_text_1_grp 58 MB, sp4_px_text_1_plain 49 MB, sp4_px_text_2_grp 58 MB, sp4_px_text_2_plain 48 MB, sp4_px_ts_1_grp 51 MB, sp4_px_ts_1_plain 43 MB
- px_list_at check after the sweeps (CI-4 style, want 0): 0

### (d) ABAB write run: D7 vs slot (group only) vs slot (group + plain), 5 reps, 30s per cell, 8 clients

D7 n: n of (score, tier, opened, zone, b2) flagged with side rows, no slot, slot trigger disabled. Slot n: the same n flagged and mapped, trigger on, px_list_at maintained. Updates and the delete run with n = 1 (score), the same as line 1a. Update and delete targets of a slot arm carry exactly their n slot values and px_list_at; D7 targets carry none. The delete is as nava_app, one record per tenant transaction (scratch grant and policy), on 800 targets per client per cell (the cell ends when they run out).

- E3-2 server logging: deadlock_timeout=1000, log_autovacuum_min_duration=0, log_checkpoints=on, log_lock_waits=on
| Arm | Write | n | ops/s | p50 ms | p95 ms | WAL B/op | WAL records/op | FPI/op | records HOT / updates | errors |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D7 (rep 1) | delete | 6400 | 213.3 | 25.1 | **41.7** | 18148 | 19.5 | 2.60 | - | 0 | | real length 19.68s
| D7 (rep 1) | update promoted field (score) | 2762 | 92.1 | 87.2 | **111.7** | 11670 | 37.2 | 0.66 | 0 / 2762 (0%) | 0 | | real length 30.07s
| group (rep 1) | delete | 6400 | 213.3 | 16.9 | **22.7** | 7573 | 20.5 | 1.11 | - | 0 | | real length 13.26s
| group (rep 1) | update promoted field (score) | 2942 | 98.1 | 82.3 | **103.7** | 10081 | 38.5 | 0.37 | 0 / 2942 (0%) | 0 | | real length 30.1s
| group + plain (rep 1) | delete | 6400 | 213.3 | 19.3 | **24.6** | 4244 | 20.9 | 0.57 | - | 0 | | real length 15.09s
| group + plain (rep 1) | update promoted field (score) | 2944 | 98.1 | 83.6 | **103.3** | 28919 | 37.6 | 3.76 | 0 / 2944 (0%) | 0 | | real length 30.08s
| group + plain (rep 2) | delete | 6400 | 213.3 | 21.4 | **61.0** | 23447 | 21.6 | 3.54 | - | 0 | | real length 23.47s
| group + plain (rep 2) | update promoted field (score) | 2716 | 90.5 | 88.0 | **106.2** | 8941 | 37.8 | 0.14 | 0 / 2716 (0%) | 0 | | real length 30.08s
| group (rep 2) | delete | 6400 | 213.3 | 21.0 | **27.3** | 11934 | 20.8 | 1.87 | - | 0 | | real length 16.97s
| group (rep 2) | update promoted field (score) | 2205 | 73.5 | 106.8 | **143.9** | 8694 | 37.4 | 0.11 | 0 / 2205 (0%) | 0 | | real length 30.07s
| D7 (rep 2) | delete | 6400 | 213.3 | 20.4 | **25.9** | 9426 | 20.5 | 1.51 | - | 0 | | real length 15.81s
| D7 (rep 2) | update promoted field (score) | 2704 | 90.1 | 91.0 | **112.8** | 22155 | 35.2 | 2.72 | 0 / 2704 (0%) | 0 | | real length 30.06s
| D7 (rep 3) | delete | 6400 | 213.3 | 19.7 | **25.9** | 21801 | 20.5 | 3.47 | - | 0 | | real length 15.2s
| D7 (rep 3) | update promoted field (score) | 2576 | 85.9 | 98.2 | **123.3** | 29683 | 35.4 | 4.06 | 0 / 2576 (0%) | 0 | | real length 30.09s
| group (rep 3) | delete | 6400 | 213.3 | 16.8 | **22.5** | 13585 | 19.5 | 2.15 | - | 0 | | real length 13.28s
| group (rep 3) | update promoted field (score) | 2990 | 99.7 | 82.0 | **101.9** | 22657 | 35.2 | 2.64 | 0 / 2990 (0%) | 0 | | real length 30.08s
| group + plain (rep 3) | delete | 6400 | 213.3 | 18.0 | **23.1** | 8562 | 19.8 | 1.33 | - | 0 | | real length 15.04s
| group + plain (rep 3) | update promoted field (score) | 2419 | 80.6 | 98.5 | **141.3** | 8849 | 37.8 | 0.08 | 0 / 2419 (0%) | 0 | | real length 30.04s
| group + plain (rep 4) | delete | 6400 | 213.3 | 16.2 | **22.3** | 6424 | 18.9 | 0.96 | - | 0 | | real length 12.54s
| group + plain (rep 4) | update promoted field (score) | 3016 | 100.5 | 82.0 | **101.9** | 8253 | 36.6 | 0.05 | 0 / 3016 (0%) | 0 | | real length 30.06s
| group (rep 4) | delete | 6400 | 213.3 | 15.6 | **22.4** | 23083 | 18.5 | 3.67 | - | 0 | | real length 12.43s
| group (rep 4) | update promoted field (score) | 2686 | 89.5 | 86.4 | **121.3** | 33790 | 39.5 | 4.61 | 0 / 2686 (0%) | 0 | | real length 30.09s
| D7 (rep 4) | delete | 6400 | 213.3 | 17.1 | **23.8** | 12332 | 18.4 | 2.07 | - | 0 | | real length 13.73s
| D7 (rep 4) | update promoted field (score) | 2652 | 88.4 | 92.5 | **114.2** | 22253 | 34.9 | 2.75 | 0 / 2652 (0%) | 0 | | real length 30.06s
| D7 (rep 5) | delete | 6400 | 213.3 | 25.9 | **75.4** | 8837 | 18.4 | 1.44 | - | 0 | | real length 25.21s
| D7 (rep 5) | update promoted field (score) | 2625 | 87.5 | 91.8 | **110.9** | 9315 | 35.0 | 0.20 | 0 / 2625 (0%) | 0 | | real length 30.09s
| group (rep 5) | delete | 6400 | 213.3 | 20.3 | **26.4** | 7060 | 18.2 | 1.04 | - | 0 | | real length 16.26s
| group (rep 5) | update promoted field (score) | 2650 | 88.3 | 90.9 | **112.8** | 24947 | 35.9 | 3.05 | 0 / 2650 (0%) | 0 | | real length 30.1s
| group + plain (rep 5) | delete | 6400 | 213.3 | 19.0 | **25.6** | 22704 | 19.6 | 3.93 | - | 0 | | real length 14.97s
| group + plain (rep 5) | update promoted field (score) | 2808 | 93.6 | 86.9 | **107.7** | 15176 | 36.9 | 1.39 | 0 / 2808 (0%) | 0 | | real length 30.09s

### E3-2 diagnostic: per-cell summary (recorded, not scored)

Line references: 3 is delete p95 <= 1.15 x D7's mean; 2a is the promoted-field update. A cell is **high** when its p95 is above 1.15 x D7's mean for that op in this window.

#### delete (D7 mean p95 38.5 ms; high above 44.3 ms)

| Arm | rep | n | real length | p50 ms | p95 ms | max ms | ops > 40 ms | WAL B/op | FPI/op | high | server during the cell |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D7 | 1 | 6400 | 19.68s | 25.1 | 41.7 | 89.7 | 428 | 18148 | 2.60 | - | ckpt +0 timed +0 req, buf ckpt +6698 clean +0 backend +561, ckptr busy 79/79 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:DataFileRead IO:WALSync LWLock:BufferContent LWLock:LockManager LWLock:WALWrite |
| group | 1 | 6400 | 13.26s | 16.9 | 22.7 | 38.6 | 0 | 7573 | 1.11 | - | ckpt +0 timed +0 req, buf ckpt +4897 clean +3848 backend +1433, ckptr busy 53/53 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| group + plain | 1 | 6400 | 15.09s | 19.3 | 24.6 | 38.3 | 0 | 4244 | 0.57 | - | ckpt +0 timed +0 req, buf ckpt +0 clean +3789 backend +0, ckptr busy 0/61 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| group + plain | 2 | 6400 | 23.47s | 21.4 | 61.0 | 1833.6 | 855 | 23447 | 3.54 | **high** | ckpt +0 timed +0 req, buf ckpt +13109 clean +11500 backend +612, ckptr busy 94/94 samples, vacuum: idempotency_keys:scanning heap, max waiting 8, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:BufferContent LWLock:WALWrite |
| group | 2 | 6400 | 16.97s | 21.0 | 27.3 | 43.6 | 3 | 11934 | 1.87 | - | ckpt +0 timed +0 req, buf ckpt +2215 clean +8000 backend +589, ckptr busy 68/68 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| D7 | 2 | 6400 | 15.81s | 20.4 | 25.9 | 51.7 | 2 | 9426 | 1.51 | - | ckpt +0 timed +0 req, buf ckpt +2574 clean +1 backend +572, ckptr busy 63/63 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:BufferContent LWLock:WALWrite |
| D7 | 3 | 6400 | 15.2s | 19.7 | 25.9 | 41.6 | 2 | 21801 | 3.47 | - | ckpt +1 timed +0 req, buf ckpt +3304 clean +69 backend +911, ckptr busy 56/61 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:DataFileRead IO:WALSync IO:WALWrite LWLock:LockManager LWLock:WALWrite |
| group | 3 | 6400 | 13.28s | 16.8 | 22.5 | 30.6 | 0 | 13585 | 2.15 | - | ckpt +0 timed +0 req, buf ckpt +2954 clean +0 backend +582, ckptr busy 53/53 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:DataFileExtend IO:WALSync IO:WALWrite LWLock:WALWrite |
| group + plain | 3 | 6400 | 15.04s | 18.0 | 23.1 | 175.1 | 30 | 8562 | 1.33 | - | ckpt +0 timed +0 req, buf ckpt +3418 clean +0 backend +610, ckptr busy 61/61 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:BufferContent LWLock:WALWrite |
| group + plain | 4 | 6400 | 12.54s | 16.2 | 22.3 | 31.3 | 0 | 6424 | 0.96 | - | ckpt +0 timed +0 req, buf ckpt +2724 clean +1 backend +584, ckptr busy 50/50 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| group | 4 | 6400 | 12.43s | 15.6 | 22.4 | 29.3 | 0 | 23083 | 3.67 | - | ckpt +0 timed +0 req, buf ckpt +3175 clean +3 backend +549, ckptr busy 50/50 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:DataFileRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| D7 | 4 | 6400 | 13.73s | 17.1 | 23.8 | 40.5 | 1 | 12332 | 2.07 | - | ckpt +0 timed +0 req, buf ckpt +3516 clean +0 backend +571, ckptr busy 55/55 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:LockManager LWLock:WALWrite |
| D7 | 5 | 6400 | 25.21s | 25.9 | 75.4 | 818.9 | 1090 | 8837 | 1.44 | **high** | ckpt +0 timed +0 req, buf ckpt +6505 clean +0 backend +598, ckptr busy 101/101 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:BufferContent LWLock:LockManager LWLock:WALWrite |
| group | 5 | 6400 | 16.26s | 20.3 | 26.4 | 129.3 | 9 | 7060 | 1.04 | - | ckpt +0 timed +0 req, buf ckpt +4073 clean +0 backend +590, ckptr busy 65/65 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| group + plain | 5 | 6400 | 14.97s | 19.0 | 25.6 | 34.7 | 0 | 22704 | 3.93 | - | ckpt +0 timed +0 req, buf ckpt +4020 clean +0 backend +574, ckptr busy 59/59 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |

| Arm | cells | high cells | mean p95 ms | ratio to D7 | median p95 ms | mean WAL B/op |
| --- | --- | --- | --- | --- | --- | --- |
| D7 | 5 | 1 | 38.5 | 1.000 | 25.9 | 14109 |
| group | 5 | 0 | 24.3 | 0.630 | 22.7 | 12647 |
| group + plain | 5 | 1 | 31.3 | 0.813 | 24.6 | 13076 |

#### update promoted field (score) (D7 mean p95 114.6 ms; high above 131.8 ms)

| Arm | rep | n | real length | p50 ms | p95 ms | max ms | ops > 40 ms | WAL B/op | FPI/op | high | server during the cell |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D7 | 1 | 2762 | 30.07s | 87.2 | 111.7 | 155.7 | 2717 | 11670 | 0.66 | - | ckpt +0 timed +0 req, buf ckpt +3538 clean +2 backend +1380, ckptr busy 120/120 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:DataFileExtend IO:WALSync IO:WALWrite LWLock:WALWrite |
| group | 1 | 2942 | 30.1s | 82.3 | 103.7 | 130.8 | 2862 | 10081 | 0.37 | - | ckpt +0 timed +0 req, buf ckpt +11463 clean +2 backend +1529, ckptr busy 121/121 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| group + plain | 1 | 2944 | 30.08s | 83.6 | 103.3 | 140.5 | 2870 | 28919 | 3.76 | - | ckpt +0 timed +0 req, buf ckpt +18395 clean +13674 backend +1659, ckptr busy 120/120 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| group + plain | 2 | 2716 | 30.08s | 88.0 | 106.2 | 226.0 | 2716 | 8941 | 0.14 | - | ckpt +0 timed +0 req, buf ckpt +11124 clean +14700 backend +1601, ckptr busy 120/120 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| group | 2 | 2205 | 30.07s | 106.8 | 143.9 | 201.8 | 2205 | 8694 | 0.11 | **high** | ckpt +0 timed +0 req, buf ckpt +2478 clean +2256 backend +1276, ckptr busy 121/121 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:DataFileExtend IO:WALSync IO:WALWrite LWLock:WALWrite |
| D7 | 2 | 2704 | 30.06s | 91.0 | 112.8 | 177.6 | 2633 | 22155 | 2.72 | - | ckpt +0 timed +0 req, buf ckpt +2984 clean +64 backend +1135, ckptr busy 109/120 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| D7 | 3 | 2576 | 30.09s | 98.2 | 123.3 | 193.6 | 2380 | 29683 | 4.06 | - | ckpt +0 timed +0 req, buf ckpt +6777 clean +18 backend +1427, ckptr busy 120/120 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| group | 3 | 2990 | 30.08s | 82.0 | 101.9 | 131.6 | 2924 | 22657 | 2.64 | - | ckpt +0 timed +0 req, buf ckpt +6759 clean +0 backend +1894, ckptr busy 120/120 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:DataFileExtend IO:WALSync IO:WALWrite LWLock:WALWrite |
| group + plain | 3 | 2419 | 30.04s | 98.5 | 141.3 | 179.9 | 2395 | 8849 | 0.08 | **high** | ckpt +0 timed +0 req, buf ckpt +6757 clean +1 backend +1543, ckptr busy 120/120 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| group + plain | 4 | 3016 | 30.06s | 82.0 | 101.9 | 142.8 | 2892 | 8253 | 0.05 | - | ckpt +0 timed +0 req, buf ckpt +2138 clean +0 backend +548, ckptr busy 43/120 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| group | 4 | 2686 | 30.09s | 86.4 | 121.3 | 164.1 | 2678 | 33790 | 4.61 | - | ckpt +0 timed +0 req, buf ckpt +7763 clean +0 backend +1362, ckptr busy 120/120 samples, vacuum: idempotency_keys:scanning heap, max waiting 8, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| D7 | 4 | 2652 | 30.06s | 92.5 | 114.2 | 168.1 | 2612 | 22253 | 2.75 | - | ckpt +0 timed +0 req, buf ckpt +7810 clean +0 backend +1339, ckptr busy 121/121 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| D7 | 5 | 2625 | 30.09s | 91.8 | 110.9 | 142.6 | 2624 | 9315 | 0.20 | - | ckpt +0 timed +0 req, buf ckpt +7769 clean +0 backend +1817, ckptr busy 120/120 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:DataFileExtend IO:WALSync IO:WALWrite LWLock:WALWrite |
| group | 5 | 2650 | 30.1s | 90.9 | 112.8 | 146.0 | 2605 | 24947 | 3.05 | - | ckpt +1 timed +0 req, buf ckpt +3077 clean +0 backend +1363, ckptr busy 43/121 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| group + plain | 5 | 2808 | 30.09s | 86.9 | 107.7 | 140.1 | 2726 | 15176 | 1.39 | - | ckpt +0 timed +0 req, buf ckpt +8326 clean +0 backend +1561, ckptr busy 121/121 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |

| Arm | cells | high cells | mean p95 ms | ratio to D7 | median p95 ms | mean WAL B/op |
| --- | --- | --- | --- | --- | --- | --- |
| D7 | 5 | 0 | 114.6 | 1.000 | 112.8 | 19015 |
| group | 5 | 1 | 116.7 | 1.019 | 112.8 | 20034 |
| group + plain | 5 | 1 | 112.1 | 0.978 | 106.2 | 14028 |

### E3-2 diagnostic: per-second client latency (wall clock UTC; second = op start)

#### D7, delete, rep 1 (18:30:36.297 to 18:30:55.982)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:30:36 | 560 | 9.7 | 13.1 | 27.7 | ckpt +0 timed +0 req, buf ckpt +625 clean +0 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:DataFileRead IO:WALSync LWLock:WALWrite |
| 18:30:37 | 657 | 11.0 | 17.2 | 20.3 | ckpt +0 timed +0 req, buf ckpt +670 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:DataFileRead IO:WALSync LWLock:BufferContent LWLock:LockManager LWLock:WALWrite |
| 18:30:38 | 622 | 11.8 | 17.1 | 23.0 | ckpt +0 timed +0 req, buf ckpt +621 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:30:39 | 334 | 22.6 | 38.5 | 42.2 | ckpt +0 timed +0 req, buf ckpt +300 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:30:40 | 279 | 28.2 | 35.4 | 37.5 | ckpt +0 timed +0 req, buf ckpt +238 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:41 | 261 | 25.7 | 55.7 | 64.8 | ckpt +0 timed +0 req, buf ckpt +202 clean +0 backend +17, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:42 | 285 | 25.0 | 41.8 | 52.7 | ckpt +0 timed +0 req, buf ckpt +213 clean +0 backend +12, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:43 | 284 | 26.1 | 43.3 | 53.1 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:44 | 257 | 27.9 | 44.9 | 48.7 | ckpt +0 timed +0 req, buf ckpt +208 clean +0 backend +17, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:45 | 232 | 28.1 | 78.9 | 89.7 | ckpt +0 timed +0 req, buf ckpt +176 clean +0 backend +17, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:46 | 276 | 27.3 | 44.8 | 57.9 | ckpt +0 timed +0 req, buf ckpt +214 clean +0 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:30:47 | 259 | 28.6 | 53.4 | 70.1 | ckpt +0 timed +0 req, buf ckpt +170 clean +0 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:48 | 280 | 27.6 | 40.3 | 45.2 | ckpt +0 timed +0 req, buf ckpt +201 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:49 | 245 | 27.6 | 58.1 | 66.6 | ckpt +0 timed +0 req, buf ckpt +167 clean +0 backend +12, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:50 | 267 | 26.8 | 45.6 | 77.3 | ckpt +0 timed +0 req, buf ckpt +152 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:51 | 280 | 27.2 | 39.6 | 50.3 | ckpt +0 timed +0 req, buf ckpt +158 clean +0 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:30:52 | 294 | 26.8 | 31.4 | 41.0 | ckpt +0 timed +0 req, buf ckpt +141 clean +0 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:53 | 256 | 28.6 | 53.4 | 57.3 | ckpt +0 timed +0 req, buf ckpt +130 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:54 | 264 | 28.3 | 41.8 | 57.9 | ckpt +0 timed +0 req, buf ckpt +127 clean +0 backend +11, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:30:55 | 208 | 28.1 | 40.0 | 73.0 | ckpt +0 timed +0 req, buf ckpt +118 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |

#### D7, update promoted field (score), rep 1 (18:31:06.989 to 18:31:37.054)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:31:06 | 8 | 53.6 | 56.3 | 56.3 | ckpt +0 timed +0 req, buf ckpt +8 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |
| 18:31:07 | 170 | 45.3 | 59.1 | 65.5 | ckpt +0 timed +0 req, buf ckpt +28 clean +0 backend +73, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:08 | 119 | 74.0 | 86.8 | 90.3 | ckpt +0 timed +0 req, buf ckpt +84 clean +0 backend +47, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:31:09 | 79 | 103.5 | 116.4 | 126.1 | ckpt +0 timed +0 req, buf ckpt +55 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:31:10 | 78 | 101.6 | 114.4 | 119.9 | ckpt +0 timed +0 req, buf ckpt +60 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:31:11 | 82 | 97.2 | 109.4 | 113.4 | ckpt +0 timed +0 req, buf ckpt +61 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:31:12 | 86 | 90.8 | 109.4 | 115.7 | ckpt +0 timed +0 req, buf ckpt +68 clean +0 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:13 | 88 | 92.4 | 119.6 | 130.6 | ckpt +0 timed +0 req, buf ckpt +60 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:31:14 | 85 | 91.0 | 101.6 | 103.3 | ckpt +0 timed +0 req, buf ckpt +51 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:31:15 | 85 | 96.7 | 112.2 | 117.5 | ckpt +0 timed +0 req, buf ckpt +50 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:31:16 | 78 | 101.5 | 112.0 | 117.1 | ckpt +0 timed +0 req, buf ckpt +46 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:17 | 88 | 88.7 | 108.9 | 112.6 | ckpt +0 timed +0 req, buf ckpt +49 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:31:18 | 84 | 95.4 | 104.2 | 111.1 | ckpt +0 timed +0 req, buf ckpt +49 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:19 | 81 | 93.7 | 119.0 | 127.4 | ckpt +0 timed +0 req, buf ckpt +50 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:20 | 82 | 96.3 | 113.4 | 123.7 | ckpt +0 timed +0 req, buf ckpt +48 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:21 | 87 | 87.6 | 121.2 | 129.6 | ckpt +0 timed +0 req, buf ckpt +46 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:22 | 79 | 99.5 | 112.1 | 117.6 | ckpt +0 timed +0 req, buf ckpt +44 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:23 | 105 | 76.9 | 99.7 | 112.5 | ckpt +0 timed +0 req, buf ckpt +64 clean +1 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:31:24 | 85 | 91.2 | 100.5 | 107.6 | ckpt +0 timed +0 req, buf ckpt +44 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:31:25 | 101 | 80.5 | 92.7 | 95.1 | ckpt +0 timed +0 req, buf ckpt +37 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:26 | 94 | 82.3 | 94.7 | 98.4 | ckpt +0 timed +0 req, buf ckpt +33 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:31:27 | 106 | 73.6 | 88.7 | 91.1 | ckpt +0 timed +0 req, buf ckpt +39 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:28 | 93 | 87.9 | 96.7 | 99.7 | ckpt +0 timed +0 req, buf ckpt +32 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:29 | 97 | 80.7 | 88.6 | 94.0 | ckpt +0 timed +0 req, buf ckpt +38 clean +0 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:31:30 | 94 | 84.7 | 99.4 | 105.5 | ckpt +0 timed +0 req, buf ckpt +34 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:31 | 84 | 89.8 | 125.3 | 138.0 | ckpt +0 timed +0 req, buf ckpt +30 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:32 | 84 | 93.3 | 110.3 | 121.3 | ckpt +0 timed +0 req, buf ckpt +31 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:33 | 95 | 83.8 | 93.1 | 97.6 | ckpt +0 timed +0 req, buf ckpt +30 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:34 | 91 | 88.5 | 95.5 | 101.7 | ckpt +0 timed +0 req, buf ckpt +77 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:35 | 102 | 78.0 | 83.9 | 93.4 | ckpt +0 timed +0 req, buf ckpt +631 clean +1 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:31:36 | 72 | 104.1 | 142.3 | 155.7 | ckpt +0 timed +0 req, buf ckpt +630 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group, delete, rep 1 (18:31:59.091 to 18:32:12.350)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:31:59 | 701 | 9.8 | 14.6 | 21.3 | ckpt +0 timed +0 req, buf ckpt +621 clean +10 backend +58, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:32:00 | 667 | 11.0 | 17.4 | 26.6 | ckpt +0 timed +0 req, buf ckpt +622 clean +211 backend +143, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:32:01 | 678 | 10.7 | 16.7 | 19.9 | ckpt +0 timed +0 req, buf ckpt +622 clean +300 backend +396, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:32:02 | 434 | 19.7 | 25.1 | 28.8 | ckpt +0 timed +0 req, buf ckpt +626 clean +300 backend +116, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:32:03 | 426 | 19.1 | 22.5 | 24.7 | ckpt +0 timed +0 req, buf ckpt +714 clean +400 backend +98, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:04 | 403 | 19.5 | 25.4 | 30.8 | ckpt +0 timed +0 req, buf ckpt +529 clean +97 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:05 | 416 | 19.8 | 22.7 | 25.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +119 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:32:06 | 405 | 19.7 | 24.4 | 31.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +67 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:07 | 429 | 18.9 | 22.0 | 28.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +64 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:08 | 423 | 18.8 | 22.6 | 25.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +64 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:32:09 | 450 | 17.0 | 22.8 | 29.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:10 | 431 | 17.5 | 23.7 | 32.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:11 | 415 | 18.7 | 23.3 | 38.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:32:12 | 122 | 17.1 | 22.0 | 23.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group, update promoted field (score), rep 1 (18:32:23.361 to 18:32:53.461)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:32:23 | 122 | 40.8 | 55.7 | 59.0 | ckpt +0 timed +0 req, buf ckpt +624 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:24 | 158 | 49.6 | 78.1 | 81.2 | ckpt +0 timed +0 req, buf ckpt +624 clean +1 backend +62, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:32:25 | 98 | 83.0 | 92.8 | 97.5 | ckpt +0 timed +0 req, buf ckpt +625 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:26 | 84 | 91.8 | 115.0 | 124.6 | ckpt +0 timed +0 req, buf ckpt +590 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:32:27 | 85 | 94.1 | 105.0 | 106.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:28 | 83 | 98.8 | 108.8 | 114.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:29 | 86 | 88.8 | 107.3 | 111.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:30 | 93 | 86.1 | 103.3 | 106.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:31 | 95 | 84.6 | 99.0 | 106.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:32 | 100 | 77.9 | 93.4 | 100.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:33 | 90 | 87.9 | 98.7 | 106.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:34 | 105 | 77.5 | 91.0 | 98.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +43, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:35 | 97 | 79.1 | 96.6 | 99.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:32:36 | 100 | 80.8 | 87.3 | 89.1 | ckpt +0 timed +0 req, buf ckpt +119 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:32:37 | 88 | 88.0 | 103.7 | 106.9 | ckpt +0 timed +0 req, buf ckpt +716 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:38 | 98 | 81.8 | 95.9 | 98.2 | ckpt +0 timed +0 req, buf ckpt +716 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:39 | 89 | 88.3 | 103.9 | 109.1 | ckpt +0 timed +0 req, buf ckpt +626 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:40 | 94 | 84.1 | 94.7 | 98.4 | ckpt +0 timed +0 req, buf ckpt +626 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:32:41 | 85 | 93.1 | 120.6 | 130.8 | ckpt +0 timed +0 req, buf ckpt +625 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:42 | 96 | 81.5 | 98.9 | 102.5 | ckpt +0 timed +0 req, buf ckpt +627 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:32:43 | 89 | 89.9 | 104.9 | 113.6 | ckpt +0 timed +0 req, buf ckpt +626 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:44 | 106 | 75.7 | 87.8 | 92.5 | ckpt +0 timed +0 req, buf ckpt +717 clean +0 backend +47, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:32:45 | 88 | 90.0 | 108.9 | 111.2 | ckpt +0 timed +0 req, buf ckpt +12 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:46 | 107 | 72.6 | 83.2 | 84.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:47 | 96 | 83.4 | 98.6 | 106.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:48 | 92 | 86.8 | 101.2 | 104.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:49 | 93 | 83.9 | 99.0 | 102.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:50 | 107 | 75.1 | 83.1 | 85.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:51 | 98 | 79.6 | 94.0 | 102.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:32:52 | 90 | 85.6 | 108.7 | 120.3 | ckpt +0 timed +0 req, buf ckpt +624 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:32:53 | 30 | 108.9 | 121.1 | 121.1 | ckpt +0 timed +0 req, buf ckpt +638 clean +0 backend +13, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |

#### group + plain, delete, rep 1 (18:33:20.355 to 18:33:35.444)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:33:20 | 477 | 10.3 | 15.3 | 18.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:21 | 475 | 16.2 | 25.3 | 32.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:22 | 395 | 20.0 | 23.7 | 26.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:33:23 | 384 | 20.5 | 26.0 | 32.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:24 | 410 | 19.6 | 23.6 | 29.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:25 | 379 | 21.1 | 25.7 | 29.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:26 | 432 | 18.4 | 22.3 | 26.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +224 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:27 | 423 | 18.8 | 24.8 | 29.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +254 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:33:28 | 395 | 20.2 | 24.5 | 38.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +301 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:33:29 | 384 | 20.6 | 25.4 | 34.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +141 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:30 | 421 | 18.6 | 23.1 | 28.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:33:31 | 421 | 18.1 | 25.1 | 28.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:32 | 412 | 18.6 | 24.7 | 32.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:33 | 411 | 19.3 | 26.1 | 32.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +400 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:34 | 400 | 19.9 | 23.7 | 27.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +300 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:35 | 181 | 16.6 | 20.8 | 21.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +300 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |

#### group + plain, update promoted field (score), rep 1 (18:33:46.455 to 18:34:16.537)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:33:46 | 98 | 44.9 | 61.6 | 63.8 | ckpt +0 timed +0 req, buf ckpt +446 clean +400 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:33:47 | 180 | 42.2 | 57.2 | 62.4 | ckpt +0 timed +0 req, buf ckpt +453 clean +400 backend +72, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:48 | 121 | 69.1 | 83.2 | 89.3 | ckpt +0 timed +0 req, buf ckpt +510 clean +400 backend +59, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:49 | 88 | 93.1 | 111.4 | 118.1 | ckpt +0 timed +0 req, buf ckpt +503 clean +400 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:33:50 | 80 | 98.5 | 108.6 | 113.4 | ckpt +0 timed +0 req, buf ckpt +512 clean +400 backend +56, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:51 | 90 | 86.6 | 105.2 | 114.7 | ckpt +0 timed +0 req, buf ckpt +434 clean +400 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:52 | 85 | 89.9 | 127.1 | 140.5 | ckpt +0 timed +0 req, buf ckpt +441 clean +400 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:33:53 | 96 | 83.5 | 94.4 | 99.0 | ckpt +0 timed +0 req, buf ckpt +439 clean +400 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:54 | 89 | 90.9 | 101.7 | 109.4 | ckpt +0 timed +0 req, buf ckpt +431 clean +400 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:55 | 98 | 80.3 | 95.0 | 96.1 | ckpt +0 timed +0 req, buf ckpt +491 clean +400 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:56 | 95 | 82.9 | 94.4 | 102.8 | ckpt +0 timed +0 req, buf ckpt +479 clean +400 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:33:57 | 92 | 84.0 | 99.3 | 105.2 | ckpt +0 timed +0 req, buf ckpt +485 clean +400 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:58 | 82 | 97.7 | 115.6 | 123.4 | ckpt +0 timed +0 req, buf ckpt +482 clean +300 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:33:59 | 88 | 89.0 | 106.2 | 110.4 | ckpt +0 timed +0 req, buf ckpt +419 clean +300 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:00 | 95 | 84.8 | 98.0 | 106.4 | ckpt +0 timed +0 req, buf ckpt +441 clean +300 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:01 | 106 | 71.4 | 93.4 | 97.6 | ckpt +0 timed +0 req, buf ckpt +443 clean +300 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:02 | 90 | 88.9 | 105.8 | 110.4 | ckpt +0 timed +0 req, buf ckpt +442 clean +300 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:03 | 99 | 79.7 | 93.0 | 98.7 | ckpt +0 timed +0 req, buf ckpt +441 clean +300 backend +52, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:04 | 95 | 82.9 | 94.6 | 101.2 | ckpt +0 timed +0 req, buf ckpt +504 clean +300 backend +48, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:05 | 107 | 74.6 | 82.2 | 98.1 | ckpt +0 timed +0 req, buf ckpt +507 clean +400 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:06 | 89 | 93.1 | 102.2 | 109.8 | ckpt +0 timed +0 req, buf ckpt +496 clean +400 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:07 | 90 | 87.6 | 100.7 | 103.3 | ckpt +0 timed +0 req, buf ckpt +511 clean +400 backend +48, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:08 | 81 | 93.9 | 121.8 | 124.7 | ckpt +0 timed +0 req, buf ckpt +447 clean +400 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:09 | 89 | 86.1 | 100.6 | 105.7 | ckpt +0 timed +0 req, buf ckpt +444 clean +400 backend +54, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:34:10 | 95 | 85.5 | 97.5 | 108.2 | ckpt +0 timed +0 req, buf ckpt +439 clean +400 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:11 | 101 | 76.3 | 93.9 | 105.7 | ckpt +0 timed +0 req, buf ckpt +434 clean +400 backend +52, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:34:12 | 90 | 88.9 | 98.4 | 102.5 | ckpt +0 timed +0 req, buf ckpt +441 clean +339 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:13 | 98 | 79.9 | 89.5 | 90.4 | ckpt +0 timed +0 req, buf ckpt +499 clean +84 backend +59, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:14 | 90 | 89.1 | 95.4 | 101.0 | ckpt +0 timed +0 req, buf ckpt +499 clean +118 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:34:15 | 105 | 77.0 | 89.5 | 94.4 | ckpt +0 timed +0 req, buf ckpt +500 clean +252 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:16 | 42 | 83.9 | 89.2 | 93.0 | ckpt +0 timed +0 req, buf ckpt +500 clean +400 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |

#### group + plain, delete, rep 2 (18:34:38.558 to 18:35:02.028)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:34:38 | 281 | 11.8 | 18.2 | 21.8 | ckpt +0 timed +0 req, buf ckpt +429 clean +400 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: IO:WALSync |
| 18:34:39 | 501 | 15.9 | 21.1 | 25.5 | ckpt +0 timed +0 req, buf ckpt +432 clean +400 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:BufferContent LWLock:WALWrite |
| 18:34:40 | 362 | 21.8 | 28.2 | 33.5 | ckpt +0 timed +0 req, buf ckpt +433 clean +400 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:41 | 355 | 21.5 | 29.3 | 37.0 | ckpt +0 timed +0 req, buf ckpt +436 clean +400 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:34:42 | 373 | 21.1 | 26.3 | 30.3 | ckpt +0 timed +0 req, buf ckpt +426 clean +400 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:34:43 | 412 | 19.7 | 22.8 | 27.1 | ckpt +0 timed +0 req, buf ckpt +467 clean +400 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:44 | 397 | 20.3 | 25.8 | 28.9 | ckpt +0 timed +0 req, buf ckpt +479 clean +400 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:45 | 405 | 19.7 | 25.2 | 32.1 | ckpt +0 timed +0 req, buf ckpt +408 clean +400 backend +28, ckptr busy 4/4 samples, vacuum: idempotency_keys:scanning heap, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:34:46 | 433 | 18.4 | 23.6 | 27.8 | ckpt +0 timed +0 req, buf ckpt +414 clean +400 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:34:47 | 410 | 19.4 | 23.9 | 27.0 | ckpt +0 timed +0 req, buf ckpt +396 clean +300 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:48 | 396 | 20.0 | 28.8 | 42.7 | ckpt +0 timed +0 req, buf ckpt +404 clean +300 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:34:49 | 192 | 38.8 | 63.2 | 79.7 | ckpt +0 timed +0 req, buf ckpt +396 clean +300 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:50 | 231 | 32.3 | 55.8 | 65.5 | ckpt +0 timed +0 req, buf ckpt +458 clean +300 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:34:51 | 202 | 34.1 | 82.7 | 93.6 | ckpt +0 timed +0 req, buf ckpt +462 clean +300 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:52 | 191 | 34.0 | 101.7 | 106.2 | ckpt +0 timed +0 req, buf ckpt +443 clean +300 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:53 | 201 | 34.0 | 87.0 | 118.9 | ckpt +0 timed +0 req, buf ckpt +443 clean +300 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:34:54 | 221 | 33.0 | 55.9 | 73.4 | ckpt +0 timed +0 req, buf ckpt +404 clean +400 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:55 | 96 | 78.2 | 132.1 | 149.0 | ckpt +0 timed +0 req, buf ckpt +401 clean +400 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:56 | 118 | 67.1 | 118.7 | 126.6 | ckpt +0 timed +0 req, buf ckpt +391 clean +400 backend +6, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:57 | 208 | 37.6 | 63.5 | 92.5 | ckpt +0 timed +0 req, buf ckpt +389 clean +400 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:58 | 215 | 31.6 | 64.3 | 79.3 | ckpt +0 timed +0 req, buf ckpt +373 clean +400 backend +17, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:34:59 | 41 | 30.8 | 1833.6 | 1833.6 | ckpt +0 timed +0 req, buf ckpt +363 clean +400 backend +1, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:35:00 | 7 | 195.1 | 195.1 | 195.1 | ckpt +0 timed +0 req, buf ckpt +405 clean +400 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:35:01 | 151 | 32.3 | 91.3 | 105.2 | ckpt +0 timed +0 req, buf ckpt +415 clean +400 backend +11, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:02 | 1 | 27.6 | 27.6 | 27.6 | ckpt +0 timed +0 req, buf ckpt +386 clean +400 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |

#### group + plain, update promoted field (score), rep 2 (18:35:13.037 to 18:35:43.115)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:35:13 | 120 | 66.0 | 84.3 | 94.3 | ckpt +0 timed +0 req, buf ckpt +371 clean +400 backend +57, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: LWLock:WALWrite |
| 18:35:14 | 93 | 84.6 | 100.6 | 108.4 | ckpt +0 timed +0 req, buf ckpt +357 clean +300 backend +50, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:35:15 | 84 | 92.5 | 112.5 | 119.3 | ckpt +0 timed +0 req, buf ckpt +319 clean +300 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync |
| 18:35:16 | 97 | 82.0 | 95.7 | 106.7 | ckpt +0 timed +0 req, buf ckpt +307 clean +300 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:17 | 89 | 90.6 | 106.8 | 115.2 | ckpt +0 timed +0 req, buf ckpt +299 clean +300 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:35:18 | 88 | 89.9 | 103.9 | 107.6 | ckpt +0 timed +0 req, buf ckpt +294 clean +300 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:19 | 84 | 89.9 | 113.3 | 121.1 | ckpt +0 timed +0 req, buf ckpt +322 clean +400 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:20 | 87 | 93.1 | 107.0 | 111.7 | ckpt +0 timed +0 req, buf ckpt +350 clean +400 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:21 | 86 | 90.7 | 101.3 | 114.2 | ckpt +0 timed +0 req, buf ckpt +334 clean +400 backend +47, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:35:22 | 90 | 86.7 | 101.2 | 103.7 | ckpt +0 timed +0 req, buf ckpt +324 clean +400 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: Client:ClientRead IO:WALSync |
| 18:35:23 | 84 | 95.9 | 110.6 | 122.8 | ckpt +0 timed +0 req, buf ckpt +339 clean +400 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:24 | 89 | 89.8 | 99.9 | 103.7 | ckpt +0 timed +0 req, buf ckpt +283 clean +400 backend +43, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:35:25 | 90 | 89.0 | 99.7 | 108.4 | ckpt +0 timed +0 req, buf ckpt +281 clean +400 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:26 | 100 | 75.7 | 91.6 | 101.2 | ckpt +0 timed +0 req, buf ckpt +280 clean +400 backend +52, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:27 | 97 | 80.8 | 106.7 | 113.4 | ckpt +0 timed +0 req, buf ckpt +272 clean +400 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:28 | 99 | 78.3 | 93.4 | 102.2 | ckpt +0 timed +0 req, buf ckpt +265 clean +400 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:35:29 | 81 | 86.8 | 177.9 | 226.0 | ckpt +0 timed +0 req, buf ckpt +268 clean +400 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:30 | 96 | 83.9 | 94.1 | 98.5 | ckpt +0 timed +0 req, buf ckpt +292 clean +400 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:31 | 84 | 94.2 | 110.5 | 120.3 | ckpt +0 timed +0 req, buf ckpt +297 clean +400 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:35:32 | 94 | 86.7 | 95.8 | 100.9 | ckpt +0 timed +0 req, buf ckpt +294 clean +400 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: IO:WALSync |
| 18:35:33 | 86 | 89.5 | 100.1 | 105.0 | ckpt +0 timed +0 req, buf ckpt +286 clean +300 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:34 | 93 | 83.5 | 100.6 | 114.1 | ckpt +0 timed +0 req, buf ckpt +240 clean +300 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:35 | 93 | 85.0 | 114.9 | 125.8 | ckpt +0 timed +0 req, buf ckpt +242 clean +300 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:36 | 92 | 82.1 | 96.6 | 99.4 | ckpt +0 timed +0 req, buf ckpt +229 clean +300 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:37 | 89 | 88.4 | 101.9 | 107.0 | ckpt +0 timed +0 req, buf ckpt +215 clean +300 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:38 | 96 | 82.8 | 100.7 | 104.6 | ckpt +0 timed +0 req, buf ckpt +227 clean +300 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:39 | 84 | 96.0 | 114.8 | 127.8 | ckpt +0 timed +0 req, buf ckpt +230 clean +400 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:35:40 | 82 | 93.5 | 104.4 | 110.1 | ckpt +0 timed +0 req, buf ckpt +231 clean +400 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:35:41 | 80 | 100.1 | 115.5 | 127.7 | ckpt +0 timed +0 req, buf ckpt +243 clean +400 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead |
| 18:35:42 | 86 | 91.8 | 105.4 | 107.8 | ckpt +0 timed +0 req, buf ckpt +234 clean +400 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:35:43 | 3 | 80.7 | 87.8 | 87.8 | ckpt +0 timed +0 req, buf ckpt +251 clean +386 backend +2, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |

#### group, delete, rep 2 (18:36:05.583 to 18:36:22.552)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:36:05 | 261 | 12.6 | 19.6 | 25.4 | ckpt +0 timed +0 req, buf ckpt +114 clean +400 backend +10, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:36:06 | 399 | 20.3 | 24.7 | 27.1 | ckpt +0 timed +0 req, buf ckpt +96 clean +400 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:36:07 | 356 | 22.5 | 26.8 | 29.8 | ckpt +0 timed +0 req, buf ckpt +100 clean +400 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:08 | 348 | 23.1 | 29.1 | 35.6 | ckpt +0 timed +0 req, buf ckpt +100 clean +400 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:09 | 370 | 21.0 | 28.4 | 41.8 | ckpt +0 timed +0 req, buf ckpt +96 clean +123 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:10 | 344 | 22.6 | 28.5 | 35.5 | ckpt +0 timed +0 req, buf ckpt +112 clean +400 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:11 | 378 | 20.8 | 26.2 | 30.5 | ckpt +0 timed +0 req, buf ckpt +108 clean +400 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:12 | 312 | 24.7 | 32.1 | 40.2 | ckpt +0 timed +0 req, buf ckpt +107 clean +400 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:36:13 | 395 | 20.0 | 23.8 | 32.0 | ckpt +0 timed +0 req, buf ckpt +103 clean +400 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:14 | 359 | 21.5 | 26.3 | 31.8 | ckpt +0 timed +0 req, buf ckpt +97 clean +300 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:36:15 | 426 | 19.1 | 22.1 | 25.6 | ckpt +0 timed +0 req, buf ckpt +105 clean +300 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:36:16 | 350 | 22.3 | 29.2 | 35.3 | ckpt +0 timed +0 req, buf ckpt +117 clean +300 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:36:17 | 419 | 19.2 | 22.4 | 25.0 | ckpt +0 timed +0 req, buf ckpt +95 clean +277 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:36:18 | 372 | 21.1 | 26.1 | 33.8 | ckpt +0 timed +0 req, buf ckpt +88 clean +300 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:19 | 435 | 17.8 | 22.1 | 23.8 | ckpt +0 timed +0 req, buf ckpt +88 clean +400 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:20 | 327 | 24.1 | 31.5 | 43.6 | ckpt +0 timed +0 req, buf ckpt +86 clean +400 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:21 | 374 | 21.0 | 25.4 | 30.0 | ckpt +0 timed +0 req, buf ckpt +96 clean +400 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:36:22 | 175 | 21.4 | 26.5 | 29.5 | ckpt +0 timed +0 req, buf ckpt +77 clean +373 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |

#### group, update promoted field (score), rep 2 (18:36:33.565 to 18:37:03.633)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:36:33 | 60 | 62.6 | 68.3 | 70.9 | ckpt +0 timed +0 req, buf ckpt +72 clean +300 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:36:34 | 82 | 101.0 | 118.4 | 125.0 | ckpt +0 timed +0 req, buf ckpt +81 clean +300 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:35 | 80 | 98.1 | 111.1 | 115.8 | ckpt +0 timed +0 req, buf ckpt +80 clean +300 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:36 | 80 | 103.2 | 119.6 | 130.4 | ckpt +0 timed +0 req, buf ckpt +67 clean +300 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:37 | 78 | 96.9 | 110.4 | 120.6 | ckpt +0 timed +0 req, buf ckpt +130 clean +300 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:36:38 | 76 | 105.3 | 122.4 | 132.5 | ckpt +0 timed +0 req, buf ckpt +366 clean +83 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:36:39 | 85 | 91.8 | 111.5 | 117.2 | ckpt +0 timed +0 req, buf ckpt +375 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:40 | 81 | 101.9 | 118.6 | 122.7 | ckpt +0 timed +0 req, buf ckpt +387 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:41 | 91 | 86.9 | 106.3 | 110.8 | ckpt +0 timed +0 req, buf ckpt +208 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:36:42 | 79 | 100.5 | 116.3 | 122.0 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:43 | 85 | 93.0 | 103.7 | 113.2 | ckpt +0 timed +0 req, buf ckpt +7 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:44 | 83 | 93.0 | 133.2 | 137.9 | ckpt +0 timed +0 req, buf ckpt +4 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:45 | 79 | 102.6 | 125.8 | 128.4 | ckpt +0 timed +0 req, buf ckpt +6 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:36:46 | 68 | 113.9 | 179.7 | 194.9 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:47 | 67 | 108.4 | 131.3 | 174.6 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:48 | 64 | 123.7 | 174.9 | 201.8 | ckpt +0 timed +0 req, buf ckpt +3 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:49 | 68 | 112.1 | 142.1 | 145.0 | ckpt +0 timed +0 req, buf ckpt +4 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:36:50 | 73 | 106.5 | 149.9 | 162.0 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:51 | 66 | 117.9 | 134.5 | 137.0 | ckpt +0 timed +0 req, buf ckpt +4 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:52 | 60 | 126.4 | 167.6 | 167.6 | ckpt +0 timed +0 req, buf ckpt +4 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:53 | 66 | 118.6 | 146.5 | 155.8 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:54 | 73 | 108.0 | 140.4 | 150.3 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:55 | 69 | 109.8 | 144.3 | 144.3 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:56 | 72 | 113.4 | 164.9 | 180.9 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:57 | 65 | 116.9 | 144.9 | 148.2 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:58 | 61 | 123.5 | 162.5 | 163.6 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:36:59 | 67 | 120.1 | 144.4 | 151.0 | ckpt +0 timed +0 req, buf ckpt +3 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync |
| 18:37:00 | 61 | 130.6 | 182.7 | 183.8 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:01 | 60 | 123.4 | 148.6 | 187.2 | ckpt +0 timed +0 req, buf ckpt +3 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:37:02 | 66 | 116.5 | 141.6 | 144.0 | ckpt +0 timed +0 req, buf ckpt +1 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:03 | 40 | 115.9 | 143.9 | 146.1 | ckpt +0 timed +0 req, buf ckpt +2 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### D7, delete, rep 2 (18:37:25.660 to 18:37:41.468)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:37:25 | 271 | 9.5 | 14.5 | 22.5 | ckpt +0 timed +0 req, buf ckpt +482 clean +0 backend +13, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:37:26 | 631 | 13.6 | 15.7 | 20.3 | ckpt +0 timed +0 req, buf ckpt +406 clean +0 backend +51, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:27 | 370 | 21.8 | 27.9 | 33.1 | ckpt +0 timed +0 req, buf ckpt +102 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:28 | 382 | 21.2 | 25.4 | 28.3 | ckpt +0 timed +0 req, buf ckpt +104 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:37:29 | 364 | 21.7 | 26.3 | 29.9 | ckpt +0 timed +0 req, buf ckpt +110 clean +1 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:30 | 376 | 21.1 | 26.0 | 30.4 | ckpt +0 timed +0 req, buf ckpt +121 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync IO:WALWrite LWLock:BufferContent LWLock:WALWrite |
| 18:37:31 | 350 | 22.4 | 28.1 | 35.4 | ckpt +0 timed +0 req, buf ckpt +92 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:37:32 | 391 | 20.4 | 24.2 | 27.4 | ckpt +0 timed +0 req, buf ckpt +88 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:33 | 338 | 22.9 | 32.1 | 51.7 | ckpt +0 timed +0 req, buf ckpt +81 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:37:34 | 417 | 19.9 | 22.1 | 25.2 | ckpt +0 timed +0 req, buf ckpt +99 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:35 | 391 | 20.6 | 24.9 | 31.6 | ckpt +0 timed +0 req, buf ckpt +96 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:36 | 428 | 18.7 | 22.4 | 25.7 | ckpt +0 timed +0 req, buf ckpt +94 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:37:37 | 379 | 21.1 | 25.9 | 31.6 | ckpt +0 timed +0 req, buf ckpt +95 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:37:38 | 404 | 19.9 | 24.1 | 31.4 | ckpt +0 timed +0 req, buf ckpt +110 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:37:39 | 377 | 21.4 | 26.8 | 31.3 | ckpt +0 timed +0 req, buf ckpt +117 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:40 | 387 | 20.9 | 24.4 | 29.3 | ckpt +0 timed +0 req, buf ckpt +120 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:41 | 144 | 21.0 | 26.4 | 30.8 | ckpt +0 timed +0 req, buf ckpt +133 clean +0 backend +10, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead LWLock:WALWrite |

#### D7, update promoted field (score), rep 2 (18:37:52.479 to 18:38:22.537)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:37:52 | 101 | 39.0 | 64.1 | 67.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:37:53 | 157 | 50.3 | 64.2 | 68.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +66, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:54 | 96 | 87.5 | 106.0 | 111.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:55 | 83 | 98.5 | 113.3 | 127.6 | ckpt +0 timed +0 req, buf ckpt +6 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: Client:ClientRead IO:WALSync |
| 18:37:56 | 85 | 92.9 | 105.7 | 109.8 | ckpt +0 timed +0 req, buf ckpt +9 clean +2 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:57 | 85 | 93.9 | 108.8 | 119.7 | ckpt +0 timed +0 req, buf ckpt +8 clean +1 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:37:58 | 80 | 100.4 | 111.8 | 120.5 | ckpt +0 timed +0 req, buf ckpt +8 clean +2 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:37:59 | 86 | 91.6 | 108.8 | 118.4 | ckpt +0 timed +0 req, buf ckpt +8 clean +1 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:38:00 | 80 | 99.0 | 107.7 | 111.2 | ckpt +0 timed +0 req, buf ckpt +7 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:01 | 80 | 99.8 | 119.9 | 128.1 | ckpt +0 timed +0 req, buf ckpt +7 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:02 | 81 | 96.9 | 114.0 | 129.8 | ckpt +0 timed +0 req, buf ckpt +10 clean +3 backend +43, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:03 | 76 | 103.1 | 126.7 | 137.5 | ckpt +0 timed +0 req, buf ckpt +8 clean +3 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:38:04 | 89 | 86.3 | 110.3 | 113.7 | ckpt +0 timed +0 req, buf ckpt +166 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:38:05 | 93 | 83.1 | 112.5 | 120.1 | ckpt +0 timed +0 req, buf ckpt +331 clean +3 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:06 | 85 | 94.1 | 105.8 | 108.7 | ckpt +0 timed +0 req, buf ckpt +312 clean +4 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:38:07 | 96 | 84.0 | 94.0 | 107.2 | ckpt +0 timed +0 req, buf ckpt +272 clean +5 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:38:08 | 82 | 93.5 | 115.0 | 121.5 | ckpt +0 timed +0 req, buf ckpt +284 clean +1 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:38:09 | 95 | 84.8 | 100.1 | 114.8 | ckpt +0 timed +0 req, buf ckpt +282 clean +5 backend +47, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:10 | 82 | 95.6 | 107.5 | 121.3 | ckpt +0 timed +0 req, buf ckpt +438 clean +1 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:38:11 | 91 | 88.0 | 97.1 | 100.3 | ckpt +0 timed +0 req, buf ckpt +76 clean +3 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:12 | 83 | 96.9 | 105.8 | 111.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +2 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:13 | 86 | 93.5 | 105.9 | 110.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +2 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:14 | 85 | 91.3 | 105.1 | 107.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:15 | 84 | 92.8 | 128.4 | 138.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:16 | 66 | 117.3 | 152.2 | 177.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: IO:WALSync |
| 18:38:17 | 87 | 90.1 | 106.7 | 111.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:18 | 78 | 105.0 | 127.9 | 138.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:38:19 | 93 | 83.9 | 100.2 | 104.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +22, ckptr busy 3/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:20 | 90 | 89.8 | 100.9 | 103.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:21 | 105 | 76.5 | 86.1 | 90.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:38:22 | 44 | 84.4 | 95.4 | 96.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +1 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync |

#### D7, delete, rep 3 (18:38:44.572 to 18:38:59.773)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:38:44 | 312 | 10.1 | 17.1 | 25.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:38:45 | 645 | 11.3 | 17.0 | 18.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +9 backend +0, ckptr busy 1/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:38:46 | 577 | 13.7 | 21.1 | 25.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +6 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:38:47 | 399 | 20.6 | 25.0 | 27.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +2 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:48 | 334 | 23.3 | 33.1 | 41.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +3 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:38:49 | 381 | 21.0 | 25.3 | 29.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +1 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:38:50 | 352 | 21.8 | 29.3 | 41.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +3 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:51 | 378 | 21.3 | 24.4 | 28.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +3 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:38:52 | 350 | 22.4 | 29.1 | 34.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +5 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:DataFileRead IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:38:53 | 371 | 21.3 | 25.3 | 30.9 | ckpt +0 timed +0 req, buf ckpt +160 clean +4 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:54 | 352 | 22.6 | 29.7 | 39.4 | ckpt +0 timed +0 req, buf ckpt +160 clean +1 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:38:55 | 362 | 22.4 | 27.2 | 31.9 | ckpt +0 timed +0 req, buf ckpt +160 clean +2 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:38:56 | 424 | 18.7 | 22.9 | 25.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +3 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileRead IO:WALSync LWLock:WALWrite |
| 18:38:57 | 457 | 17.1 | 20.8 | 25.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +2 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:38:58 | 420 | 19.2 | 22.8 | 28.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +5 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:38:59 | 286 | 19.4 | 23.3 | 26.0 | ckpt +0 timed +0 req, buf ckpt +161 clean +3 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### D7, update promoted field (score), rep 3 (18:39:10.781 to 18:39:40.867)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:39:10 | 48 | 39.9 | 47.4 | 47.4 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:39:11 | 210 | 37.6 | 44.3 | 48.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +4 backend +72, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:12 | 138 | 52.2 | 91.0 | 93.1 | ckpt +0 timed +0 req, buf ckpt +161 clean +2 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:13 | 78 | 101.4 | 113.6 | 117.5 | ckpt +0 timed +0 req, buf ckpt +161 clean +2 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:14 | 80 | 100.1 | 113.6 | 123.4 | ckpt +0 timed +0 req, buf ckpt +183 clean +1 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:15 | 76 | 104.4 | 121.8 | 133.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +1 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:39:16 | 81 | 98.4 | 107.2 | 122.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +2 backend +51, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:39:17 | 79 | 99.5 | 109.8 | 115.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:18 | 80 | 98.0 | 130.1 | 139.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:19 | 83 | 94.7 | 116.7 | 127.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:39:20 | 89 | 88.4 | 105.2 | 111.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +1 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:39:21 | 83 | 95.3 | 131.0 | 131.2 | ckpt +0 timed +0 req, buf ckpt +162 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:22 | 91 | 84.7 | 104.8 | 124.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:39:23 | 77 | 101.2 | 143.7 | 143.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +1 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync |
| 18:39:24 | 90 | 88.3 | 116.7 | 117.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:25 | 74 | 106.6 | 127.8 | 129.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:26 | 80 | 97.6 | 121.3 | 136.2 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:27 | 74 | 104.6 | 118.2 | 131.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:28 | 74 | 106.7 | 124.7 | 130.6 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:29 | 72 | 108.7 | 117.7 | 125.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:39:30 | 80 | 103.4 | 111.0 | 122.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:31 | 67 | 115.7 | 141.6 | 150.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:32 | 77 | 103.0 | 125.2 | 127.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:39:33 | 76 | 105.7 | 119.8 | 132.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:34 | 83 | 95.0 | 132.1 | 141.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:39:35 | 70 | 107.4 | 121.6 | 122.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:39:36 | 84 | 96.0 | 118.0 | 121.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:37 | 77 | 102.8 | 116.4 | 117.9 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:39:38 | 75 | 102.2 | 125.4 | 128.7 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:39:39 | 70 | 107.9 | 159.9 | 193.6 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:39:40 | 60 | 104.4 | 130.0 | 130.8 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group, delete, rep 3 (18:40:02.896 to 18:40:16.180)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:40:02 | 60 | 14.8 | 21.3 | 21.9 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |
| 18:40:03 | 704 | 10.6 | 15.0 | 18.8 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:04 | 755 | 10.3 | 13.9 | 18.2 | ckpt +0 timed +0 req, buf ckpt +162 clean +0 backend +53, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:05 | 526 | 16.1 | 21.9 | 28.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:06 | 424 | 19.1 | 23.0 | 29.4 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:07 | 407 | 19.9 | 23.1 | 30.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:40:08 | 417 | 19.2 | 23.7 | 26.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:09 | 411 | 19.7 | 22.7 | 26.9 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:10 | 458 | 17.0 | 21.9 | 27.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:40:11 | 442 | 18.2 | 22.6 | 26.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:12 | 439 | 17.5 | 23.8 | 27.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:13 | 445 | 17.5 | 22.2 | 23.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:14 | 433 | 19.1 | 22.7 | 24.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:15 | 435 | 17.5 | 24.5 | 30.6 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:40:16 | 44 | 21.0 | 25.7 | 25.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +1, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |

#### group, update promoted field (score), rep 3 (18:40:27.190 to 18:40:57.270)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:40:27 | 140 | 44.4 | 65.0 | 68.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +59, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:40:28 | 185 | 43.4 | 53.1 | 61.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +77, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:29 | 100 | 77.3 | 107.8 | 118.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:30 | 88 | 83.3 | 112.5 | 119.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:40:31 | 95 | 84.0 | 98.4 | 110.9 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:40:32 | 92 | 81.0 | 110.7 | 119.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:40:33 | 101 | 77.4 | 94.4 | 99.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:34 | 89 | 90.1 | 106.0 | 110.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:35 | 110 | 70.1 | 96.3 | 103.9 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:40:36 | 93 | 83.8 | 101.5 | 107.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:37 | 104 | 78.4 | 87.9 | 92.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:DataFileExtend IO:WALSync LWLock:WALWrite |
| 18:40:38 | 86 | 89.9 | 106.6 | 112.3 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:39 | 97 | 84.6 | 96.9 | 102.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:40:40 | 88 | 88.0 | 106.2 | 110.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:41 | 96 | 82.3 | 95.1 | 104.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:40:42 | 90 | 83.9 | 111.9 | 118.4 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +54, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:40:43 | 104 | 77.1 | 87.7 | 95.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +101, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:40:44 | 87 | 90.5 | 100.4 | 109.4 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +70, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:45 | 94 | 86.0 | 93.2 | 97.4 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +83, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:46 | 91 | 85.6 | 101.8 | 116.6 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +64, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:47 | 104 | 78.4 | 90.5 | 94.6 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +87, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:48 | 84 | 92.9 | 111.9 | 115.7 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +68, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:40:49 | 87 | 92.3 | 103.2 | 107.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:40:50 | 97 | 82.7 | 97.1 | 101.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:51 | 103 | 75.0 | 85.5 | 87.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:40:52 | 85 | 93.3 | 123.2 | 131.6 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:40:53 | 93 | 83.6 | 97.5 | 102.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:40:54 | 94 | 87.7 | 98.2 | 106.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:40:55 | 103 | 75.9 | 84.3 | 87.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:40:56 | 94 | 85.5 | 97.9 | 104.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:40:57 | 16 | 92.8 | 108.7 | 108.7 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |

#### group + plain, delete, rep 3 (18:41:23.853 to 18:41:38.889)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:41:23 | 115 | 9.6 | 19.5 | 19.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:41:24 | 511 | 15.3 | 23.8 | 31.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:25 | 433 | 18.2 | 22.4 | 26.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:26 | 413 | 18.8 | 23.5 | 29.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:27 | 425 | 17.8 | 22.8 | 27.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:28 | 317 | 18.5 | 109.1 | 175.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:41:29 | 431 | 18.5 | 21.5 | 26.4 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:41:30 | 400 | 19.5 | 25.4 | 31.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:41:31 | 441 | 18.2 | 21.6 | 27.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:BufferContent LWLock:WALWrite |
| 18:41:32 | 438 | 17.9 | 23.4 | 28.6 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:41:33 | 396 | 19.4 | 23.9 | 148.8 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:34 | 413 | 16.4 | 24.9 | 73.8 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:35 | 448 | 17.6 | 21.4 | 23.2 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:36 | 445 | 17.1 | 22.6 | 28.1 | ckpt +0 timed +0 req, buf ckpt +162 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:37 | 428 | 17.8 | 23.4 | 28.7 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:38 | 346 | 17.9 | 23.1 | 27.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |

#### group + plain, update promoted field (score), rep 3 (18:41:49.900 to 18:42:19.942)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:41:49 | 16 | 57.9 | 62.0 | 62.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |
| 18:41:50 | 124 | 49.0 | 120.9 | 165.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +51, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:51 | 65 | 118.5 | 140.6 | 140.6 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:52 | 69 | 120.0 | 156.4 | 160.6 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:41:53 | 64 | 124.1 | 141.2 | 152.9 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:54 | 70 | 117.1 | 158.8 | 174.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:41:55 | 76 | 99.8 | 116.3 | 116.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:56 | 82 | 100.3 | 119.9 | 124.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:41:57 | 76 | 102.8 | 124.7 | 130.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:41:58 | 75 | 110.0 | 124.9 | 127.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +63, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:41:59 | 66 | 114.8 | 154.4 | 155.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +74, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:00 | 75 | 104.8 | 126.1 | 127.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +54, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:42:01 | 74 | 105.3 | 121.9 | 125.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +64, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:42:02 | 70 | 116.7 | 151.1 | 169.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +58, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:03 | 59 | 144.2 | 166.7 | 179.9 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:04 | 59 | 124.0 | 163.5 | 178.4 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:42:05 | 65 | 120.8 | 168.5 | 169.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:42:06 | 68 | 109.0 | 145.9 | 145.9 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:07 | 92 | 85.1 | 131.6 | 144.2 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:08 | 78 | 101.0 | 123.8 | 126.5 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:09 | 70 | 104.2 | 163.4 | 175.7 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:10 | 82 | 95.0 | 114.7 | 122.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:42:11 | 77 | 107.9 | 140.8 | 146.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:12 | 104 | 74.7 | 84.1 | 91.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:13 | 92 | 85.4 | 98.0 | 102.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:42:14 | 103 | 78.4 | 93.4 | 103.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +51, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:15 | 90 | 88.1 | 108.6 | 120.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:16 | 101 | 76.5 | 85.4 | 89.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:17 | 95 | 86.8 | 97.7 | 101.4 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:18 | 99 | 77.1 | 90.4 | 96.9 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:DataFileExtend IO:WALSync |
| 18:42:19 | 83 | 83.2 | 105.5 | 108.0 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group + plain, delete, rep 4 (18:42:41.971 to 18:42:54.515)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:42:41 | 16 | 16.9 | 23.3 | 23.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |
| 18:42:42 | 839 | 9.2 | 12.4 | 14.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +62, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:42:43 | 745 | 9.7 | 14.7 | 22.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +51, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:42:44 | 759 | 9.8 | 14.3 | 18.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +54, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:45 | 434 | 19.1 | 23.2 | 30.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:42:46 | 431 | 18.1 | 21.9 | 24.3 | ckpt +0 timed +0 req, buf ckpt +159 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:47 | 451 | 17.5 | 22.3 | 28.4 | ckpt +0 timed +0 req, buf ckpt +172 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:48 | 439 | 17.4 | 23.0 | 24.8 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:49 | 421 | 18.4 | 23.1 | 26.2 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:50 | 444 | 17.3 | 21.6 | 26.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +1 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:42:51 | 426 | 19.3 | 24.7 | 29.0 | ckpt +0 timed +0 req, buf ckpt +146 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:52 | 405 | 19.9 | 24.2 | 31.3 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:42:53 | 416 | 19.4 | 23.2 | 28.0 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:42:54 | 174 | 18.4 | 22.9 | 26.3 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group + plain, update promoted field (score), rep 4 (18:43:05.527 to 18:43:35.591)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:43:05 | 83 | 46.5 | 53.9 | 57.9 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:43:06 | 197 | 40.3 | 47.5 | 52.1 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +68, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:43:07 | 142 | 56.9 | 88.1 | 99.6 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +55, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:08 | 95 | 83.7 | 91.6 | 93.7 | ckpt +0 timed +0 req, buf ckpt +160 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:43:09 | 84 | 94.0 | 107.5 | 116.8 | ckpt +0 timed +0 req, buf ckpt +162 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:10 | 77 | 100.9 | 119.1 | 125.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:43:11 | 95 | 85.7 | 96.0 | 104.6 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:12 | 83 | 93.6 | 106.9 | 113.7 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:13 | 96 | 83.1 | 93.9 | 100.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync |
| 18:43:14 | 84 | 90.2 | 111.3 | 117.4 | ckpt +0 timed +0 req, buf ckpt +161 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:15 | 95 | 86.2 | 100.4 | 103.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:16 | 90 | 87.7 | 106.5 | 110.9 | ckpt +0 timed +0 req, buf ckpt +4 clean +0 backend +24, ckptr busy 1/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:43:17 | 108 | 72.6 | 79.4 | 82.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:43:18 | 97 | 84.0 | 93.6 | 96.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:19 | 101 | 76.3 | 89.5 | 95.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:20 | 91 | 87.1 | 106.2 | 117.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:43:21 | 107 | 74.8 | 82.8 | 87.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:22 | 96 | 83.0 | 92.9 | 96.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:43:23 | 102 | 77.3 | 86.8 | 89.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:43:24 | 91 | 87.0 | 97.8 | 103.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:25 | 103 | 78.2 | 91.2 | 97.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:43:26 | 92 | 85.0 | 103.0 | 105.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync |
| 18:43:27 | 103 | 76.9 | 87.7 | 92.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:43:28 | 86 | 90.5 | 106.2 | 108.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:29 | 98 | 80.9 | 97.8 | 105.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:30 | 89 | 88.8 | 98.0 | 103.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:31 | 103 | 80.0 | 90.5 | 99.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:32 | 84 | 91.4 | 123.0 | 142.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:43:33 | 98 | 81.2 | 91.7 | 96.9 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:43:34 | 98 | 81.2 | 93.0 | 96.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync |
| 18:43:35 | 48 | 89.3 | 102.1 | 103.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 1, waits: Client:ClientRead |

#### group, delete, rep 4 (18:43:58.047 to 18:44:10.481)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:43:58 | 720 | 10.1 | 14.1 | 21.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:43:59 | 766 | 10.3 | 11.4 | 15.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +52, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:44:00 | 706 | 10.5 | 15.6 | 22.9 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +49, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:01 | 525 | 14.7 | 19.0 | 23.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:02 | 413 | 19.6 | 23.4 | 28.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:44:03 | 398 | 19.9 | 24.9 | 26.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:DataFileRead IO:WALSync LWLock:WALWrite |
| 18:44:04 | 431 | 19.0 | 23.3 | 26.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:05 | 434 | 18.2 | 23.0 | 25.1 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:44:06 | 457 | 16.9 | 21.5 | 25.0 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:07 | 462 | 16.2 | 23.0 | 25.8 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:08 | 467 | 16.0 | 22.7 | 29.3 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:44:09 | 418 | 18.0 | 26.3 | 28.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:44:10 | 203 | 16.2 | 20.7 | 22.3 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group, update promoted field (score), rep 4 (18:44:21.492 to 18:44:51.580)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:44:21 | 66 | 60.7 | 94.3 | 94.3 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:44:22 | 100 | 82.5 | 110.2 | 117.6 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +46, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:23 | 75 | 105.9 | 120.6 | 128.9 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:44:24 | 76 | 105.6 | 131.5 | 133.0 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:25 | 64 | 123.5 | 152.8 | 164.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:26 | 70 | 110.9 | 143.1 | 143.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:27 | 70 | 111.5 | 143.2 | 144.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:28 | 78 | 103.5 | 124.9 | 153.7 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:44:29 | 68 | 114.9 | 153.2 | 155.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:44:30 | 68 | 115.1 | 136.3 | 137.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:31 | 94 | 76.7 | 125.8 | 125.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:32 | 110 | 72.0 | 78.8 | 86.5 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:33 | 93 | 84.2 | 104.9 | 111.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync |
| 18:44:34 | 93 | 84.3 | 96.5 | 103.0 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:35 | 89 | 89.6 | 101.7 | 107.7 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:36 | 98 | 80.9 | 90.1 | 97.2 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +44, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:37 | 88 | 91.2 | 109.8 | 118.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +63, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:44:38 | 97 | 82.5 | 90.9 | 95.9 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:39 | 90 | 89.6 | 98.4 | 104.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:44:40 | 99 | 79.6 | 89.5 | 92.0 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:41 | 89 | 91.1 | 105.2 | 111.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:44:42 | 110 | 71.0 | 83.4 | 90.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +43, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:43 | 92 | 87.7 | 114.1 | 124.9 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:44:44 | 102 | 77.0 | 88.7 | 90.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:44:45 | 89 | 92.7 | 107.7 | 113.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: idempotency_keys:scanning heap, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:46 | 97 | 79.6 | 93.2 | 96.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:44:47 | 88 | 89.0 | 108.2 | 113.0 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:48 | 97 | 81.1 | 89.6 | 93.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:44:49 | 86 | 91.2 | 112.7 | 120.0 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:44:50 | 100 | 79.5 | 87.3 | 90.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:44:51 | 50 | 79.2 | 92.5 | 99.3 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 0, waits: none |

#### D7, delete, rep 4 (18:45:13.608 to 18:45:27.336)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:45:13 | 281 | 9.7 | 16.6 | 22.4 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +16, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:45:14 | 721 | 10.4 | 15.2 | 17.7 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +50, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:45:15 | 658 | 10.6 | 17.3 | 20.5 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:16 | 499 | 15.6 | 21.2 | 26.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:17 | 442 | 16.1 | 26.2 | 31.9 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:45:18 | 420 | 18.9 | 22.8 | 25.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:45:19 | 433 | 18.4 | 23.4 | 27.5 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:45:20 | 426 | 19.0 | 22.3 | 25.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:21 | 433 | 17.6 | 26.6 | 34.4 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:22 | 409 | 20.1 | 23.2 | 26.3 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:45:23 | 395 | 19.9 | 27.6 | 40.5 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:24 | 393 | 20.8 | 24.6 | 29.8 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:25 | 392 | 20.4 | 24.9 | 30.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:26 | 391 | 19.9 | 24.3 | 29.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:27 | 107 | 21.0 | 25.6 | 27.5 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |

#### D7, update promoted field (score), rep 4 (18:45:38.344 to 18:46:08.408)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:45:38 | 119 | 45.4 | 62.9 | 67.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +53, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:39 | 146 | 49.2 | 85.7 | 90.9 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +67, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:45:40 | 82 | 97.6 | 112.8 | 123.5 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead LWLock:WALWrite |
| 18:45:41 | 88 | 91.3 | 102.9 | 106.9 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:42 | 80 | 100.5 | 116.7 | 123.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:43 | 72 | 107.9 | 127.3 | 132.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:44 | 74 | 105.7 | 123.5 | 145.4 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:45:45 | 91 | 89.0 | 107.8 | 112.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:46 | 84 | 94.3 | 106.0 | 108.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:47 | 85 | 95.2 | 112.3 | 116.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:45:48 | 76 | 103.5 | 125.9 | 136.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:45:49 | 84 | 93.8 | 102.9 | 108.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +28, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:50 | 86 | 91.7 | 104.3 | 108.5 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:45:51 | 95 | 82.0 | 101.9 | 105.8 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:52 | 84 | 94.7 | 110.5 | 115.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:53 | 96 | 81.9 | 99.1 | 104.9 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:54 | 91 | 86.9 | 99.7 | 104.4 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:55 | 96 | 83.1 | 96.8 | 99.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +40, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:56 | 86 | 89.4 | 106.8 | 112.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:57 | 89 | 88.3 | 105.1 | 107.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:45:58 | 69 | 111.4 | 152.7 | 168.1 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:45:59 | 83 | 96.8 | 114.1 | 123.3 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:00 | 83 | 96.3 | 106.1 | 111.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:46:01 | 83 | 90.9 | 117.5 | 126.5 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:46:02 | 71 | 106.3 | 137.8 | 146.5 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:03 | 83 | 98.1 | 111.7 | 116.6 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:04 | 81 | 98.7 | 108.7 | 120.9 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:46:05 | 88 | 88.8 | 109.0 | 115.7 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:06 | 83 | 98.6 | 110.9 | 116.1 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:07 | 89 | 87.3 | 102.3 | 108.4 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:08 | 35 | 80.1 | 89.5 | 90.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +15, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |

#### D7, delete, rep 5 (18:46:30.427 to 18:46:55.639)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:46:30 | 393 | 10.0 | 16.3 | 20.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:46:31 | 458 | 17.1 | 22.1 | 23.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:46:32 | 408 | 19.6 | 24.4 | 28.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:33 | 364 | 22.0 | 28.6 | 39.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:34 | 428 | 17.8 | 23.3 | 27.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:46:35 | 301 | 25.0 | 40.3 | 45.5 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:BufferContent LWLock:WALWrite |
| 18:46:36 | 232 | 29.0 | 55.1 | 429.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:46:37 | 190 | 28.6 | 51.4 | 63.1 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +14, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:46:38 | 256 | 28.8 | 52.8 | 61.5 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:39 | 237 | 30.3 | 52.1 | 60.3 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:46:40 | 249 | 28.8 | 49.6 | 72.4 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:41 | 270 | 27.8 | 43.1 | 46.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +20, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:42 | 141 | 27.5 | 451.7 | 818.9 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +11, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:43 | 169 | 31.4 | 56.0 | 69.5 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +17, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:44 | 249 | 28.2 | 56.9 | 74.9 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +18, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:46:45 | 269 | 28.5 | 41.6 | 49.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:46 | 112 | 72.0 | 109.2 | 123.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +9, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:47 | 107 | 80.4 | 115.8 | 124.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +11, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:48 | 121 | 72.6 | 112.7 | 132.8 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +5, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:49 | 113 | 67.2 | 93.9 | 99.3 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +9, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:50 | 128 | 61.1 | 88.3 | 97.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:51 | 120 | 57.7 | 137.7 | 138.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +8, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:52 | 205 | 29.2 | 79.3 | 95.0 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:WALWrite |
| 18:46:53 | 276 | 28.8 | 34.8 | 51.7 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: IO:WALSync LWLock:LockManager LWLock:WALWrite |
| 18:46:54 | 397 | 19.2 | 28.5 | 45.8 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:46:55 | 207 | 20.9 | 27.4 | 33.7 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |

#### D7, update promoted field (score), rep 5 (18:47:06.646 to 18:47:36.738)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:47:06 | 58 | 52.7 | 62.7 | 64.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +13, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: none |
| 18:47:07 | 101 | 82.7 | 96.5 | 99.2 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:08 | 94 | 84.4 | 110.2 | 119.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:09 | 69 | 109.0 | 133.4 | 142.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:10 | 84 | 93.0 | 110.2 | 112.9 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:11 | 78 | 103.1 | 116.9 | 121.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:47:12 | 92 | 83.8 | 103.0 | 108.5 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:13 | 77 | 104.5 | 117.2 | 126.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:14 | 86 | 90.2 | 106.9 | 111.2 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:15 | 80 | 99.9 | 110.9 | 115.1 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:16 | 82 | 95.0 | 110.2 | 112.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:17 | 86 | 92.1 | 108.9 | 120.9 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:18 | 96 | 79.9 | 104.7 | 112.1 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:DataFileExtend IO:WALSync |
| 18:47:19 | 84 | 97.7 | 106.9 | 117.6 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:20 | 91 | 83.2 | 99.7 | 106.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:DataFileExtend IO:WALSync |
| 18:47:21 | 90 | 92.2 | 103.0 | 109.0 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:22 | 94 | 80.2 | 107.0 | 109.0 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:23 | 93 | 84.0 | 109.6 | 117.0 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:24 | 91 | 87.7 | 104.5 | 109.3 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:25 | 88 | 90.0 | 101.8 | 112.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +85, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:26 | 86 | 93.8 | 100.9 | 108.9 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +73, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:27 | 87 | 92.5 | 121.0 | 132.1 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +80, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:28 | 84 | 93.3 | 110.0 | 118.5 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +71, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:47:29 | 79 | 98.8 | 113.6 | 116.3 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +75, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:30 | 88 | 90.0 | 107.2 | 112.4 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +81, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:31 | 84 | 93.7 | 110.4 | 117.7 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +60, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:47:32 | 90 | 86.6 | 106.1 | 109.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +64, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:47:33 | 89 | 89.8 | 126.1 | 136.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +68, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:47:34 | 82 | 93.8 | 111.6 | 123.9 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +62, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync |
| 18:47:35 | 92 | 87.5 | 104.5 | 113.8 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +67, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:47:36 | 50 | 103.9 | 113.8 | 119.3 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

#### group, delete, rep 5 (18:47:58.765 to 18:48:15.027)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:47:58 | 178 | 10.0 | 16.7 | 20.0 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +9, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:47:59 | 515 | 15.9 | 20.7 | 26.4 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:48:00 | 343 | 23.0 | 29.4 | 36.1 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +21, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:01 | 384 | 20.7 | 24.8 | 27.4 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:02 | 338 | 23.1 | 30.1 | 39.0 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +22, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:03 | 368 | 19.4 | 24.0 | 129.3 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +25, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: IO:WALSync LWLock:WALWrite |
| 18:48:04 | 379 | 20.5 | 26.1 | 32.2 | ckpt +0 timed +0 req, buf ckpt +183 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:48:05 | 394 | 19.9 | 25.6 | 32.0 | ckpt +0 timed +0 req, buf ckpt +185 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:06 | 348 | 22.5 | 27.7 | 33.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:07 | 395 | 20.3 | 24.1 | 30.1 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:48:08 | 383 | 20.6 | 25.8 | 30.4 | ckpt +0 timed +0 req, buf ckpt +209 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:09 | 411 | 19.8 | 23.3 | 27.2 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:48:10 | 364 | 22.0 | 28.3 | 35.8 | ckpt +0 timed +0 req, buf ckpt +211 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:48:11 | 426 | 17.9 | 23.2 | 33.6 | ckpt +0 timed +0 req, buf ckpt +210 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:12 | 369 | 21.7 | 27.5 | 35.6 | ckpt +0 timed +0 req, buf ckpt +184 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:13 | 394 | 20.3 | 24.6 | 27.6 | ckpt +0 timed +0 req, buf ckpt +180 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:48:14 | 407 | 19.8 | 23.0 | 27.3 | ckpt +0 timed +0 req, buf ckpt +108 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:48:15 | 4 | 12.1 | 16.2 | 16.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 2/4 samples, vacuum: none, max waiting 0, waits: none |

#### group, update promoted field (score), rep 5 (18:48:26.037 to 18:48:56.139)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:48:26 | 158 | 52.0 | 63.3 | 76.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:27 | 95 | 86.1 | 102.4 | 105.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:28 | 76 | 106.2 | 122.5 | 130.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:29 | 75 | 100.4 | 125.0 | 146.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:48:30 | 76 | 105.4 | 129.5 | 135.8 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:31 | 78 | 100.8 | 113.8 | 119.7 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:32 | 81 | 100.5 | 118.3 | 124.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:48:33 | 84 | 92.3 | 110.1 | 114.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:34 | 85 | 94.2 | 108.7 | 119.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:35 | 89 | 88.8 | 101.2 | 104.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:36 | 86 | 88.4 | 118.7 | 122.2 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:48:37 | 89 | 91.0 | 108.5 | 116.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:38 | 88 | 90.7 | 106.5 | 109.3 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:39 | 83 | 89.4 | 117.5 | 128.6 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:40 | 95 | 83.4 | 99.8 | 107.5 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:41 | 89 | 89.3 | 104.6 | 107.1 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:48:42 | 91 | 84.0 | 104.9 | 113.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:48:43 | 90 | 88.0 | 100.8 | 104.4 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:44 | 82 | 95.3 | 113.3 | 119.0 | ckpt +0 timed +0 req, buf ckpt +0 clean +0 backend +0, ckptr busy 0/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:48:45 | 79 | 102.8 | 117.3 | 125.6 | ckpt +1 timed +0 req, buf ckpt +219 clean +0 backend +898, ckptr busy 2/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:48:46 | 84 | 91.9 | 117.4 | 122.1 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:48:47 | 86 | 91.3 | 108.1 | 112.2 | ckpt +0 timed +0 req, buf ckpt +197 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:48 | 89 | 90.9 | 101.6 | 108.7 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync |
| 18:48:49 | 79 | 98.1 | 129.4 | 135.4 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:50 | 92 | 86.3 | 94.9 | 104.1 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:51 | 84 | 92.1 | 107.3 | 113.8 | ckpt +0 timed +0 req, buf ckpt +225 clean +0 backend +35, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:52 | 95 | 83.0 | 94.5 | 96.5 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:53 | 88 | 90.3 | 106.9 | 114.8 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead |
| 18:48:54 | 94 | 83.0 | 94.6 | 100.4 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:48:55 | 83 | 95.4 | 112.7 | 112.9 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +39, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:48:56 | 7 | 119.3 | 120.1 | 120.1 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +3, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |

#### group + plain, delete, rep 5 (18:49:28.388 to 18:49:43.356)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:49:28 | 491 | 9.5 | 14.4 | 22.2 | ckpt +0 timed +0 req, buf ckpt +197 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:49:29 | 624 | 12.7 | 17.3 | 22.9 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +48, ckptr busy 4/4 samples, vacuum: none, max waiting 8, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:30 | 404 | 18.7 | 24.9 | 33.6 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite LWLock:WALWrite |
| 18:49:31 | 354 | 22.5 | 28.2 | 34.2 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:32 | 360 | 21.5 | 28.2 | 33.7 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:33 | 374 | 20.9 | 28.7 | 34.7 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: IO:WALSync LWLock:WALWrite |
| 18:49:34 | 402 | 19.4 | 26.5 | 30.5 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:49:35 | 405 | 19.7 | 24.5 | 27.3 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: IO:WALSync LWLock:WALWrite |
| 18:49:36 | 411 | 19.3 | 23.5 | 27.1 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +23, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:49:37 | 399 | 20.1 | 25.1 | 32.7 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:38 | 415 | 18.5 | 26.9 | 33.2 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:39 | 380 | 20.7 | 26.8 | 31.4 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: IO:WALSync LWLock:WALWrite |
| 18:49:40 | 431 | 18.1 | 22.6 | 30.3 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:41 | 421 | 17.9 | 24.0 | 30.3 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:42 | 402 | 19.2 | 24.7 | 29.0 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: IO:WALSync LWLock:WALWrite |
| 18:49:43 | 127 | 18.6 | 23.2 | 24.0 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +9, ckptr busy 4/4 samples, vacuum: none, max waiting 1, waits: IO:WALSync |

#### group + plain, update promoted field (score), rep 5 (18:49:54.368 to 18:50:24.453)

| second | ops | p50 ms | p95 ms | max ms | server in that second |
| --- | --- | --- | --- | --- | --- |
| 18:49:54 | 126 | 38.6 | 52.6 | 56.6 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:55 | 159 | 45.2 | 90.8 | 97.1 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +65, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:56 | 79 | 98.4 | 126.4 | 132.5 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:57 | 81 | 99.0 | 118.7 | 123.8 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 7, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:58 | 80 | 101.0 | 113.3 | 117.5 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +24, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:49:59 | 84 | 95.2 | 116.6 | 121.6 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +29, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:00 | 85 | 90.6 | 116.2 | 119.5 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +27, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:01 | 94 | 84.1 | 94.8 | 104.0 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:50:02 | 80 | 100.1 | 111.7 | 117.8 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +30, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:03 | 96 | 82.1 | 91.6 | 96.2 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead |
| 18:50:04 | 85 | 94.0 | 106.3 | 109.2 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +32, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:50:05 | 103 | 77.7 | 87.5 | 96.4 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:06 | 86 | 92.5 | 104.3 | 109.0 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync IO:WALWrite |
| 18:50:07 | 96 | 82.2 | 93.9 | 98.0 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:08 | 83 | 97.0 | 112.8 | 116.1 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:09 | 88 | 90.7 | 100.6 | 102.3 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +75, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:10 | 90 | 90.3 | 105.9 | 112.6 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +68, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync |
| 18:50:11 | 94 | 83.0 | 90.5 | 96.5 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync |
| 18:50:12 | 81 | 99.0 | 128.7 | 140.1 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 6, waits: Client:ClientRead IO:WALSync |
| 18:50:13 | 95 | 84.0 | 92.4 | 97.1 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +42, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:14 | 88 | 91.4 | 101.8 | 104.4 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +34, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:15 | 103 | 77.5 | 87.5 | 91.5 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +38, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: IO:WALSync LWLock:WALWrite |
| 18:50:16 | 81 | 97.1 | 111.8 | 120.4 | ckpt +0 timed +0 req, buf ckpt +195 clean +0 backend +26, ckptr busy 4/4 samples, vacuum: none, max waiting 5, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:17 | 92 | 85.6 | 96.4 | 103.1 | ckpt +0 timed +0 req, buf ckpt +196 clean +0 backend +33, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:50:18 | 90 | 90.0 | 100.2 | 105.3 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +36, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync |
| 18:50:19 | 97 | 83.3 | 91.2 | 94.8 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +45, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:20 | 83 | 93.7 | 110.8 | 120.0 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +31, ckptr busy 4/4 samples, vacuum: none, max waiting 4, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:21 | 98 | 81.5 | 95.4 | 107.7 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +43, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:22 | 85 | 94.8 | 114.7 | 130.0 | ckpt +0 timed +0 req, buf ckpt +224 clean +0 backend +37, ckptr busy 4/4 samples, vacuum: none, max waiting 2, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:23 | 92 | 85.6 | 98.4 | 106.1 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +41, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |
| 18:50:24 | 34 | 86.5 | 95.9 | 104.9 | ckpt +0 timed +0 req, buf ckpt +223 clean +0 backend +19, ckptr busy 4/4 samples, vacuum: none, max waiting 3, waits: Client:ClientRead IO:WALSync LWLock:WALWrite |

### E3-2 diagnostic: every delete over 40 ms (wait events of active nava_app backends in the sample nearest the op's midpoint)

| Arm | rep | start (UTC) | ms | sample at | nava_app waiting | waits | checkpointer | vacuum |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| D7 | 1 | 18:30:39.689 | 42.2 | 18:30:39.618 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:39.689 | 42.2 | 18:30:39.618 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:39.689 | 42.2 | 18:30:39.618 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:39.784 | 40.0 | 18:30:39.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.086 | 41.3 | 18:30:41.118 | 4 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.232 | 45.9 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.232 | 45.9 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.243 | 55.7 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.253 | 46.0 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.253 | 46.0 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.253 | 46.5 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.253 | 46.5 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.254 | 45.4 | 18:30:41.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.586 | 50.3 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.586 | 50.3 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.586 | 50.3 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.586 | 50.3 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 62.8 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 49.0 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 62.8 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 62.8 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 62.8 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.706 | 62.8 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.707 | 62.2 | 18:30:41.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.718 | 51.0 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.769 | 64.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.795 | 54.8 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.834 | 53.0 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.834 | 53.0 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:41.834 | 53.0 | 18:30:41.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.001 | 41.5 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.001 | 41.5 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.001 | 41.5 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.001 | 41.5 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.013 | 40.3 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.013 | 40.3 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.013 | 40.3 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.013 | 40.3 | 18:30:42.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.595 | 50.5 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.595 | 50.0 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.595 | 50.5 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.603 | 41.8 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.603 | 41.8 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.603 | 41.8 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.603 | 41.8 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.620 | 52.7 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 48.1 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 48.1 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 48.1 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 48.6 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 48.6 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 47.6 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.645 | 47.6 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.673 | 44.8 | 18:30:42.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.962 | 40.2 | 18:30:42.868 | 0 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.962 | 40.2 | 18:30:42.868 | 0 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:42.962 | 40.2 | 18:30:42.868 | 0 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.003 | 53.1 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.003 | 53.1 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.056 | 40.4 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.056 | 40.4 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.096 | 47.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.113 | 42.8 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.143 | 43.3 | 18:30:43.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.615 | 41.9 | 18:30:43.618 | 1 | IO:WALSync=1 | IO:DataFileFlush | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:43.733 | 41.2 | 18:30:43.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.7 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.2 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.2 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.2 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.2 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.355 | 48.2 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 44.9 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 44.9 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 44.9 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 45.4 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 44.4 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.441 | 44.4 | 18:30:44.368 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.549 | 43.0 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.549 | 43.0 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.550 | 42.5 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.550 | 42.5 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.550 | 42.5 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.550 | 42.5 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 45.1 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 43.6 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 45.1 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 45.1 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 45.1 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 45.1 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.719 | 43.0 | 18:30:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.735 | 43.5 | 18:30:44.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.930 | 43.5 | 18:30:44.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.930 | 43.5 | 18:30:44.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:44.930 | 43.5 | 18:30:44.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.106 | 41.3 | 18:30:45.118 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.246 | 49.7 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.260 | 78.9 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.296 | 58.5 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 56.0 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 56.0 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 55.2 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 55.2 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 55.2 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.413 | 55.2 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.425 | 43.5 | 18:30:45.368 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 52.1 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.469 | 89.7 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.479 | 79.0 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.521 | 51.4 | 18:30:45.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.770 | 46.4 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.778 | 48.7 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.778 | 48.7 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.778 | 48.7 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.779 | 48.1 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.779 | 48.1 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.779 | 48.1 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.779 | 48.1 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.915 | 49.8 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:45.965 | 42.6 | 18:30:45.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.127 | 40.2 | 18:30:46.118 | 4 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 42.4 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 42.4 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 41.9 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 41.9 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 41.9 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 41.9 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.427 | 41.9 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.443 | 40.6 | 18:30:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.1 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.6 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.6 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.6 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.6 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.732 | 52.6 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.924 | 44.8 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.924 | 44.8 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.924 | 44.8 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.924 | 44.8 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.924 | 44.8 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.936 | 57.9 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.936 | 57.9 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.936 | 57.9 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.969 | 41.0 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.969 | 41.0 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.969 | 41.0 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.969 | 41.0 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:46.970 | 40.3 | 18:30:46.868 | 3 | LWLock:LockManager=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.123 | 41.2 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.137 | 68.5 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.164 | 53.4 | 18:30:47.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.299 | 56.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.299 | 56.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.299 | 56.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.315 | 69.1 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.315 | 70.1 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.315 | 70.1 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.315 | 70.1 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.315 | 70.1 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.356 | 41.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.356 | 41.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.356 | 41.7 | 18:30:47.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.708 | 43.7 | 18:30:47.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.708 | 43.7 | 18:30:47.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.802 | 42.7 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.803 | 42.0 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:47.903 | 43.8 | 18:30:47.867 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.424 | 40.3 | 18:30:48.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.424 | 40.3 | 18:30:48.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.424 | 40.8 | 18:30:48.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.525 | 40.5 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.565 | 42.0 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.565 | 42.0 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.565 | 43.0 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.565 | 43.0 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.565 | 42.5 | 18:30:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.842 | 40.4 | 18:30:48.869 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.842 | 40.4 | 18:30:48.869 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.975 | 45.2 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.975 | 45.2 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.975 | 45.2 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.975 | 45.2 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:48.975 | 45.2 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.134 | 40.4 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.134 | 40.4 | 18:30:49.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.235 | 40.9 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.366 | 62.3 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.380 | 58.1 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.2 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.2 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.2 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.2 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.2 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.8 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.438 | 61.8 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.456 | 60.9 | 18:30:49.367 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 54.4 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 54.4 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 53.8 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 53.8 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 53.8 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 53.8 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.621 | 53.8 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.637 | 66.6 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.675 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 41.0 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:49.716 | 40.5 | 18:30:49.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.173 | 61.9 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.173 | 61.9 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.185 | 77.3 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.185 | 77.3 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.185 | 77.3 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.185 | 77.3 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.197 | 64.9 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.197 | 64.9 | 18:30:50.118 | 5 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.235 | 40.5 | 18:30:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.235 | 41.1 | 18:30:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.484 | 54.2 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.484 | 54.2 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.484 | 54.2 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.484 | 54.2 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.484 | 54.2 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.495 | 43.0 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.495 | 43.0 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.507 | 44.4 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.636 | 41.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.636 | 41.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.636 | 41.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.637 | 40.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.637 | 40.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.637 | 40.1 | 18:30:50.618 | 2 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.786 | 45.6 | 18:30:50.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.786 | 45.6 | 18:30:50.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:50.786 | 45.6 | 18:30:50.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.208 | 49.8 | 18:30:51.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.208 | 49.8 | 18:30:51.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.208 | 49.8 | 18:30:51.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.233 | 50.3 | 18:30:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.233 | 50.3 | 18:30:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.233 | 50.3 | 18:30:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.233 | 49.6 | 18:30:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.233 | 49.6 | 18:30:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.687 | 42.4 | 18:30:51.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.687 | 42.4 | 18:30:51.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.687 | 42.4 | 18:30:51.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:51.952 | 42.3 | 18:30:51.868 | 6 | LWLock:WALWrite=4,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:52.215 | 41.0 | 18:30:52.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:52.215 | 41.0 | 18:30:52.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:52.550 | 40.3 | 18:30:52.617 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:52.550 | 40.8 | 18:30:52.617 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.170 | 44.4 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.170 | 44.4 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.170 | 44.4 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.170 | 44.4 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.185 | 42.2 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.185 | 42.2 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.185 | 42.2 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.185 | 42.2 | 18:30:53.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.334 | 53.4 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.334 | 53.4 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.334 | 53.4 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.334 | 53.4 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.345 | 55.1 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.345 | 55.1 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.345 | 55.1 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.345 | 55.1 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.387 | 45.3 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.387 | 45.3 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.387 | 45.3 | 18:30:53.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.869 | 57.3 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.882 | 56.5 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.882 | 56.5 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:53.964 | 49.4 | 18:30:53.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.014 | 40.5 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.030 | 42.2 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.110 | 40.9 | 18:30:54.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.235 | 54.3 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.246 | 57.9 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.352 | 41.8 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.394 | 41.0 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.394 | 41.0 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.394 | 41.0 | 18:30:54.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.578 | 42.0 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.578 | 42.0 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.578 | 42.0 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.578 | 42.0 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.594 | 40.8 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.594 | 40.8 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.594 | 40.8 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.594 | 40.8 | 18:30:54.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.879 | 40.7 | 18:30:54.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.879 | 40.7 | 18:30:54.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.880 | 40.2 | 18:30:54.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:54.880 | 40.2 | 18:30:54.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.236 | 73.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.236 | 73.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.236 | 73.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.248 | 61.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.248 | 61.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.248 | 61.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.248 | 61.0 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.265 | 55.9 | 18:30:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.502 | 45.1 | 18:30:55.618 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 1 | 18:30:55.502 | 45.1 | 18:30:55.618 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:48.990 | 42.7 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 41.2 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 41.7 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 58.0 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 58.0 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 58.6 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 58.6 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.063 | 58.6 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.075 | 45.9 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 43.7 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 43.7 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 42.4 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 43.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 43.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.121 | 57.1 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.164 | 50.2 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.164 | 49.4 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.164 | 49.4 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.164 | 49.4 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.178 | 49.9 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.178 | 49.9 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.178 | 49.9 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.214 | 49.8 | 18:34:49.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.278 | 42.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 61.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 60.4 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 60.4 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 61.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 61.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 61.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.289 | 61.0 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.320 | 40.8 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.350 | 43.2 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.350 | 43.2 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.350 | 43.2 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.361 | 44.9 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.445 | 41.1 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.445 | 41.1 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.445 | 41.7 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.445 | 41.7 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.446 | 41.1 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.446 | 41.1 | 18:34:49.369 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 45.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.515 | 46.0 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.533 | 41.9 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 42.4 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 42.4 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 42.4 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 42.4 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 42.4 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.561 | 41.9 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.575 | 42.5 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.617 | 41.3 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.679 | 52.3 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 63.2 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 62.6 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 62.6 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 62.6 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 62.6 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 63.2 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.690 | 63.2 | 18:34:49.618 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.7 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.7 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.7 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 63.7 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.2 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.2 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.753 | 79.2 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.765 | 67.2 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.864 | 57.6 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.864 | 57.6 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.864 | 57.6 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.864 | 57.6 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.865 | 57.1 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.865 | 57.1 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.876 | 46.2 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.888 | 44.9 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.922 | 51.4 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:49.933 | 40.1 | 18:34:49.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.128 | 47.8 | 18:34:50.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.128 | 47.8 | 18:34:50.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.203 | 52.0 | 18:34:50.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.203 | 52.0 | 18:34:50.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.203 | 52.0 | 18:34:50.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.277 | 52.7 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.277 | 52.7 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.277 | 52.7 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.277 | 52.7 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.277 | 52.7 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.291 | 65.5 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.291 | 65.5 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.291 | 65.5 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.356 | 41.9 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.356 | 41.9 | 18:34:50.369 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.483 | 48.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.483 | 48.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.483 | 48.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.483 | 48.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.483 | 48.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.484 | 47.9 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.484 | 47.9 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.496 | 63.9 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.630 | 45.5 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.3 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.3 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.3 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.3 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.3 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.8 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.646 | 40.8 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.686 | 56.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.686 | 56.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.686 | 56.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.686 | 56.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.686 | 56.4 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.687 | 55.8 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.687 | 55.8 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.701 | 59.1 | 18:34:50.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.1 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.773 | 41.6 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:50.788 | 41.2 | 18:34:50.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.027 | 51.5 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.027 | 51.5 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.027 | 65.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.027 | 65.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.027 | 65.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.037 | 55.7 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.037 | 55.7 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.037 | 55.7 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.092 | 93.6 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.106 | 93.2 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.106 | 93.2 | 18:34:51.117 | 8 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.223 | 67.6 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.236 | 82.7 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.290 | 57.4 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.319 | 51.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 44.5 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 45.1 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 45.1 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 45.1 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 45.1 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.398 | 45.1 | 18:34:51.368 | 7 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.487 | 41.3 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.529 | 50.7 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.540 | 40.4 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.540 | 40.4 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.540 | 40.4 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.540 | 40.4 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.633 | 44.5 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.646 | 40.9 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.687 | 55.6 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.703 | 54.0 | 18:34:51.618 | 5 | LWLock:WALWrite=6 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.743 | 41.2 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.757 | 42.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.6 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.6 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.899 | 50.1 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:51.915 | 54.7 | 18:34:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.039 | 55.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.054 | 57.5 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.095 | 60.3 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.111 | 62.0 | 18:34:52.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.292 | 41.7 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.438 | 40.2 | 18:34:52.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 105.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 105.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 105.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 105.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 105.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 106.2 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.478 | 106.2 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.492 | 103.5 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 41.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 42.3 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 42.3 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 42.3 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 41.8 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.584 | 41.8 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.690 | 69.4 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.690 | 68.7 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.690 | 69.4 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.702 | 57.3 | 18:34:52.617 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.714 | 84.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.714 | 84.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.714 | 84.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.714 | 84.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.759 | 68.1 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.759 | 67.3 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.759 | 67.3 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.759 | 67.3 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.850 | 64.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.850 | 64.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.850 | 64.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.850 | 64.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.870 | 101.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.870 | 101.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.870 | 101.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.870 | 101.7 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.914 | 72.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.914 | 72.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.914 | 72.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:52.914 | 72.0 | 18:34:52.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.019 | 59.7 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.019 | 59.7 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.033 | 87.0 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.079 | 74.3 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.079 | 74.3 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.120 | 45.1 | 18:34:53.118 | 4 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 42.4 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.297 | 54.3 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.311 | 40.3 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.452 | 55.6 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.452 | 55.6 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.452 | 55.6 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.452 | 55.6 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.452 | 55.6 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.467 | 40.9 | 18:34:53.367 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.508 | 62.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.525 | 72.9 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.525 | 72.9 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 42.5 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 42.5 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 42.5 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 42.5 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 43.3 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 43.3 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.646 | 44.0 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.711 | 43.1 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.711 | 43.1 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.711 | 43.1 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.711 | 43.1 | 18:34:53.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.857 | 118.9 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.857 | 75.6 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.857 | 118.9 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.857 | 75.6 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.867 | 109.5 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.867 | 109.5 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.867 | 109.5 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.867 | 109.5 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.933 | 72.3 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.933 | 72.3 | 18:34:53.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:53.976 | 40.8 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.017 | 40.3 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.017 | 40.3 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.017 | 40.3 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.110 | 57.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.110 | 57.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.110 | 57.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.110 | 57.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.110 | 58.2 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.129 | 67.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.129 | 67.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.129 | 67.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.168 | 41.2 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.168 | 41.9 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.168 | 41.9 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.168 | 41.9 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.168 | 40.7 | 18:34:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.259 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.259 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.259 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.259 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.259 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.272 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.272 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.272 | 43.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.315 | 45.7 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.315 | 45.7 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.315 | 45.7 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.327 | 46.2 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.327 | 46.2 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.327 | 46.2 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.327 | 46.2 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.327 | 46.2 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.361 | 43.5 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.361 | 43.5 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.361 | 43.5 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.373 | 47.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.373 | 47.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.373 | 47.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.373 | 47.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.373 | 47.3 | 18:34:54.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | IO:DataFileWrite | - |
| group + plain | 2 | 18:34:54.514 | 48.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.514 | 49.5 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.514 | 48.2 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.527 | 45.7 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.527 | 45.7 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.527 | 45.7 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.527 | 45.7 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.527 | 45.7 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.562 | 47.0 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.562 | 46.4 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 47.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 47.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 47.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 47.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 47.8 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.696 | 48.3 | 18:34:54.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.756 | 62.0 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.778 | 54.8 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.866 | 50.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.916 | 55.4 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.929 | 57.5 | 18:34:54.868 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.972 | 55.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:54.986 | 73.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.028 | 59.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.060 | 95.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 99.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 99.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 100.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 100.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 100.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 100.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.088 | 100.4 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.155 | 65.9 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 82.0 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 83.1 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 81.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 81.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 81.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 81.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.188 | 81.5 | 18:34:55.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.221 | 89.4 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 64.6 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 64.1 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 64.1 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 64.1 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 65.0 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.270 | 65.0 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.271 | 63.9 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.310 | 92.8 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 100.5 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 100.5 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 100.5 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 99.9 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 99.6 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 99.6 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.334 | 99.6 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.403 | 70.8 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.434 | 66.3 | 18:34:55.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.474 | 63.5 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.500 | 80.8 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.538 | 91.3 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.581 | 73.6 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.629 | 50.9 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.655 | 132.1 | 18:34:55.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.680 | 149.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.787 | 67.0 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.829 | 55.9 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.854 | 72.4 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.885 | 78.2 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.926 | 90.7 | 18:34:55.869 | 5 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:55.963 | 94.7 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.017 | 68.5 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.058 | 59.4 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.085 | 105.6 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.117 | 117.3 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.191 | 67.1 | 18:34:56.118 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.234 | 53.7 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 72.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 72.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 72.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 72.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 73.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 73.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.258 | 72.8 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.288 | 57.2 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.331 | 79.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.331 | 79.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.331 | 79.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.331 | 79.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.331 | 79.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.332 | 78.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.332 | 78.6 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.345 | 101.5 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 62.5 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.411 | 61.4 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.447 | 48.2 | 18:34:56.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.472 | 61.1 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.473 | 60.0 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.495 | 50.6 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 40.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.533 | 118.7 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.545 | 106.4 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.574 | 126.6 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.652 | 67.5 | 18:34:56.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.719 | 54.1 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.732 | 68.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.773 | 73.3 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.801 | 58.2 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.847 | 44.2 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.847 | 44.2 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.878 | 53.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.878 | 53.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.878 | 53.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.878 | 53.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.878 | 53.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.891 | 51.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.891 | 51.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.891 | 51.6 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.943 | 58.8 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.943 | 58.8 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.943 | 58.8 | 18:34:56.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.969 | 57.6 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.969 | 57.6 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.969 | 57.6 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.969 | 57.6 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:56.969 | 57.6 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.001 | 41.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.001 | 41.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.001 | 41.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.027 | 55.8 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.027 | 55.8 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.027 | 55.8 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.027 | 55.8 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.027 | 55.8 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.043 | 60.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.043 | 60.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.043 | 60.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.133 | 62.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.133 | 62.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.133 | 62.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.149 | 74.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.149 | 74.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.149 | 74.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.149 | 74.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.149 | 74.7 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.195 | 40.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.195 | 40.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.195 | 40.9 | 18:34:57.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.9 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.290 | 40.9 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.302 | 42.2 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.330 | 44.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.330 | 44.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.330 | 44.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.330 | 44.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.330 | 44.3 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.331 | 43.6 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.331 | 43.6 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.344 | 40.9 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.374 | 42.9 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.374 | 43.4 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.374 | 43.4 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.374 | 43.4 | 18:34:57.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.7 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.7 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.7 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.7 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.7 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.481 | 51.2 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.532 | 56.8 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.533 | 56.3 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.533 | 56.3 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.533 | 56.3 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.533 | 56.3 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.533 | 56.3 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.544 | 60.0 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.544 | 60.6 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.1 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.1 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.1 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.1 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.1 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.589 | 41.6 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.604 | 40.0 | 18:34:57.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.732 | 45.7 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.732 | 46.2 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 43.4 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.744 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.841 | 45.1 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.841 | 45.1 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.886 | 41.6 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.900 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.900 | 44.0 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.928 | 63.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.944 | 92.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.944 | 92.5 | 18:34:57.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:57.991 | 60.6 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.085 | 48.1 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.085 | 48.1 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.101 | 43.9 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.101 | 43.9 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.101 | 43.3 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.101 | 43.3 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.101 | 43.3 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.103 | 41.2 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.145 | 61.8 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.161 | 64.3 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.161 | 64.3 | 18:34:58.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.344 | 41.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.344 | 41.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.344 | 41.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.344 | 41.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.344 | 41.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.358 | 73.4 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.358 | 73.9 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.358 | 73.9 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.386 | 58.1 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.386 | 58.1 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.386 | 58.1 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.386 | 58.1 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.386 | 58.1 | 18:34:58.368 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.491 | 41.6 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.492 | 41.0 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.492 | 41.0 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.492 | 41.0 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.492 | 41.0 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.507 | 40.1 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.507 | 40.1 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.507 | 40.1 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.533 | 56.4 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.533 | 56.4 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.533 | 56.4 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.533 | 56.4 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.533 | 56.4 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.547 | 55.8 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.547 | 55.8 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.547 | 55.8 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.689 | 43.7 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.689 | 43.7 | 18:34:58.617 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.778 | 40.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 53.9 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.794 | 54.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.818 | 45.3 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.896 | 54.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 78.5 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.914 | 79.3 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:58.950 | 57.3 | 18:34:58.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.088 | 46.2 | 18:34:59.118 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.104 | 41.3 | 18:34:59.118 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.134 | 856.1 | 18:34:59.620 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.145 | 1833.6 | 18:35:00.119 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:34:59.990 | 1120.6 | 18:35:00.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:00.979 | 195.1 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.111 | 105.2 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.174 | 91.3 | 18:35:01.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.216 | 60.9 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.361 | 59.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.377 | 57.0 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 41.3 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 41.3 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 54.0 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 54.0 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 54.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 54.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.421 | 54.6 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.434 | 42.1 | 18:35:01.367 | 5 | Client:ClientRead=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.475 | 49.0 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.475 | 49.0 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.476 | 48.4 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.476 | 48.4 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.683 | 41.5 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.683 | 41.5 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.683 | 41.5 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.683 | 41.5 | 18:35:01.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.763 | 45.8 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.763 | 45.8 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.763 | 45.8 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.763 | 45.8 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.778 | 44.2 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.778 | 44.2 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.809 | 40.9 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.809 | 40.9 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.809 | 40.9 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.809 | 40.9 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.822 | 42.9 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 2 | 18:35:01.822 | 43.5 | 18:35:01.868 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 2 | 18:36:09.840 | 41.8 | 18:36:09.869 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 2 | 18:36:12.660 | 40.2 | 18:36:12.619 | 3 | LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group | 2 | 18:36:20.052 | 43.6 | 18:36:20.118 | 4 | LWLock:WALWrite=5,Client:ClientRead=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 2 | 18:37:33.223 | 51.7 | 18:37:33.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 2 | 18:37:33.224 | 40.3 | 18:37:33.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 3 | 18:38:48.548 | 41.6 | 18:38:48.618 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 3 | 18:38:50.308 | 41.2 | 18:38:50.369 | 6 | LWLock:WALWrite=4,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.324 | 57.9 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.328 | 122.5 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.328 | 54.3 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.328 | 122.5 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.328 | 122.5 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.333 | 117.8 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.337 | 113.7 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.342 | 109.1 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.382 | 143.2 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.383 | 142.7 | 18:41:28.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.451 | 175.1 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.525 | 112.5 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:28.525 | 111.9 | 18:41:28.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.933 | 86.4 | 18:41:33.868 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.937 | 82.7 | 18:41:33.868 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.937 | 82.7 | 18:41:33.868 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.937 | 82.7 | 18:41:33.868 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.941 | 148.8 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.946 | 143.6 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.946 | 143.6 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:33.956 | 133.6 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:34.020 | 73.8 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:34.020 | 73.8 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:34.020 | 73.8 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group + plain | 3 | 18:41:34.020 | 73.8 | 18:41:34.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 4 | 18:45:23.635 | 40.5 | 18:45:23.618 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.596 | 45.5 | 18:46:35.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.596 | 45.5 | 18:46:35.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.786 | 44.9 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.786 | 44.9 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.786 | 44.9 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.787 | 43.5 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.787 | 43.5 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.787 | 44.1 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.830 | 40.9 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.831 | 40.3 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.831 | 40.3 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.831 | 40.3 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.831 | 40.3 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.831 | 40.3 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.909 | 42.4 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.909 | 42.4 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.909 | 42.4 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.909 | 42.4 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:35.909 | 42.4 | 18:46:35.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.273 | 54.2 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 44.5 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 45.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 45.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 45.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 45.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 45.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.298 | 44.6 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.427 | 42.9 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.428 | 42.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.428 | 42.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.428 | 42.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.428 | 42.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.428 | 42.1 | 18:46:36.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 41.7 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.758 | 53.9 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.771 | 40.9 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.7 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.7 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.826 | 55.1 | 18:46:36.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.844 | 429.8 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.844 | 429.8 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 410.2 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 411.3 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 411.3 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 411.3 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 411.3 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:36.881 | 411.3 | 18:46:37.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.542 | 41.4 | 18:46:37.617 | 1 | IO:WALSync=1,LWLock:LockManager=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.542 | 41.4 | 18:46:37.617 | 1 | IO:WALSync=1,LWLock:LockManager=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.542 | 41.4 | 18:46:37.617 | 1 | IO:WALSync=1,LWLock:LockManager=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.542 | 41.4 | 18:46:37.617 | 1 | IO:WALSync=1,LWLock:LockManager=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.542 | 41.4 | 18:46:37.617 | 1 | IO:WALSync=1,LWLock:LockManager=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.782 | 51.4 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.782 | 51.4 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.782 | 51.4 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.782 | 51.4 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.782 | 51.4 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.796 | 63.1 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.796 | 63.1 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.796 | 63.1 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.834 | 53.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.834 | 53.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.834 | 53.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.834 | 53.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.834 | 53.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.859 | 44.1 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.859 | 44.1 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:37.859 | 44.7 | 18:46:37.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.084 | 42.7 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.084 | 42.7 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.084 | 42.7 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.084 | 42.7 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.084 | 42.7 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.100 | 43.2 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.100 | 43.2 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.100 | 43.2 | 18:46:38.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.336 | 55.0 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.352 | 61.5 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.414 | 45.3 | 18:46:38.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.481 | 42.8 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.481 | 42.8 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.481 | 42.8 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.481 | 42.8 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.481 | 42.8 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.610 | 44.1 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.622 | 44.2 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.622 | 44.2 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.654 | 41.2 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.654 | 41.2 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.654 | 41.2 | 18:46:38.618 | 3 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.845 | 41.5 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.845 | 41.5 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.845 | 41.5 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.860 | 52.8 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.860 | 52.8 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.860 | 52.8 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.860 | 52.8 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.860 | 52.8 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.968 | 40.0 | 18:46:38.868 | 4 | LWLock:WALWrite=2,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.995 | 42.8 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.995 | 42.8 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:38.995 | 42.8 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.008 | 46.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.008 | 46.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.055 | 42.4 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.055 | 42.4 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.055 | 42.4 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.055 | 42.4 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.097 | 42.5 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.112 | 53.7 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.140 | 52.1 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.166 | 55.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.192 | 60.3 | 18:46:39.117 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.221 | 55.8 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.291 | 46.5 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.291 | 46.5 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.291 | 46.5 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.291 | 46.5 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.291 | 46.5 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.354 | 48.6 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.403 | 45.4 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.403 | 45.4 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.403 | 44.8 | 18:46:39.368 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.614 | 42.1 | 18:46:39.618 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.614 | 42.1 | 18:46:39.618 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.771 | 41.6 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.771 | 41.6 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.812 | 43.0 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.855 | 40.5 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.855 | 40.5 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.884 | 40.8 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.925 | 44.8 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.925 | 44.8 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.925 | 44.8 | 18:46:39.868 | 0 | - | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.994 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.994 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.994 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:39.995 | 43.1 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.209 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.209 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.209 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.209 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.209 | 43.7 | 18:46:40.117 | 7 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.281 | 52.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.7 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.282 | 52.7 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.294 | 72.4 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.8 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.3 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.334 | 47.3 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.382 | 43.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.382 | 43.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.382 | 43.2 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.382 | 43.7 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.382 | 43.7 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.425 | 47.5 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.425 | 47.5 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.425 | 47.5 | 18:46:40.368 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.840 | 43.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.840 | 43.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.840 | 43.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.840 | 43.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.840 | 43.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.854 | 42.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.854 | 42.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.854 | 42.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.883 | 49.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.883 | 49.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.883 | 49.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.883 | 49.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.883 | 49.6 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.896 | 51.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.896 | 51.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:40.896 | 51.1 | 18:46:40.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.388 | 40.6 | 18:46:41.367 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.388 | 40.6 | 18:46:41.367 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.388 | 40.6 | 18:46:41.367 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.388 | 40.6 | 18:46:41.367 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.388 | 40.6 | 18:46:41.367 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.572 | 44.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.647 | 43.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.647 | 43.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.648 | 43.1 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.690 | 42.8 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.690 | 42.8 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.691 | 42.2 | 18:46:41.618 | 7 | Client:ClientRead=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.767 | 46.6 | 18:46:41.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.767 | 46.6 | 18:46:41.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.767 | 46.6 | 18:46:41.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.767 | 46.6 | 18:46:41.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:41.767 | 46.6 | 18:46:41.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.110 | 41.5 | 18:46:42.119 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.110 | 41.5 | 18:46:42.119 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.110 | 41.5 | 18:46:42.119 | 2 | IO:WALSync=1,LWLock:WALWrite=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.234 | 43.8 | 18:46:42.368 | 4 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.234 | 43.8 | 18:46:42.368 | 4 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.235 | 43.2 | 18:46:42.368 | 4 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.235 | 43.2 | 18:46:42.368 | 4 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.4 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 392.7 | 18:46:42.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.4 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.4 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.4 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.9 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.470 | 818.9 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.482 | 806.5 | 18:46:42.868 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:42.862 | 451.7 | 18:46:43.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 56.0 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 56.0 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 55.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 55.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 55.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 55.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.438 | 55.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.453 | 69.5 | 18:46:43.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.494 | 43.1 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.712 | 52.3 | 18:46:43.618 | 7 | LWLock:WALWrite=6,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.723 | 66.0 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.724 | 65.2 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.764 | 40.5 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:43.882 | 44.4 | 18:46:43.868 | 8 | LWLock:WALWrite=6,Client:ClientRead=1,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.038 | 42.5 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.038 | 41.9 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.038 | 41.9 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.039 | 41.6 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.039 | 41.6 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.039 | 41.6 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.064 | 40.7 | 18:46:44.118 | 8 | Client:ClientRead=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.521 | 55.3 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.539 | 71.2 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.576 | 74.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.610 | 70.6 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.651 | 56.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:44.681 | 50.9 | 18:46:44.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.092 | 40.6 | 18:46:45.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.092 | 40.6 | 18:46:45.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.092 | 40.6 | 18:46:45.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.160 | 49.0 | 18:46:45.118 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.232 | 45.1 | 18:46:45.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.232 | 45.7 | 18:46:45.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.493 | 41.6 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.493 | 41.6 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.493 | 41.6 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.493 | 41.6 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.493 | 42.1 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.506 | 45.5 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.506 | 45.5 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.506 | 45.5 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.698 | 41.1 | 18:46:45.618 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.795 | 40.9 | 18:46:45.868 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.795 | 41.5 | 18:46:45.868 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.795 | 40.9 | 18:46:45.868 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.994 | 42.1 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.994 | 42.1 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.994 | 42.1 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.994 | 42.1 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:45.995 | 41.6 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.036 | 56.3 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.051 | 79.9 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.093 | 76.8 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.131 | 51.4 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 72.0 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 72.0 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 108.6 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 109.6 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 109.6 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.169 | 109.6 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.170 | 109.0 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.183 | 95.4 | 18:46:46.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.241 | 49.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.241 | 49.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.291 | 52.2 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.291 | 52.2 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.302 | 109.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.343 | 109.2 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.343 | 109.2 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.411 | 99.3 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.452 | 73.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.452 | 73.0 | 18:46:46.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.511 | 62.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.511 | 62.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.511 | 62.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.511 | 62.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.525 | 48.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.525 | 48.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.538 | 48.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.538 | 48.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.573 | 60.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.586 | 73.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.586 | 73.3 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.634 | 58.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.659 | 46.7 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.659 | 46.7 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 61.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 61.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 61.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 61.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 61.4 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.692 | 49.2 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.706 | 47.5 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.706 | 47.5 | 18:46:46.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.741 | 59.8 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 96.7 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.753 | 97.2 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.801 | 123.6 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.850 | 86.4 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.851 | 85.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.937 | 75.1 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:46.953 | 72.9 | 18:46:46.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.012 | 51.8 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.026 | 121.9 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.063 | 112.6 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.148 | 74.5 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.176 | 82.4 | 18:46:47.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.223 | 49.1 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 60.4 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.258 | 95.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.272 | 82.6 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.319 | 124.1 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.354 | 115.8 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.443 | 88.9 | 18:46:47.367 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.470 | 96.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.532 | 47.0 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 59.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.566 | 60.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.579 | 82.2 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 51.3 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.626 | 50.8 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.661 | 61.6 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.677 | 80.4 | 18:46:47.619 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.723 | 49.2 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.758 | 41.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.758 | 41.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.758 | 41.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.758 | 41.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.758 | 41.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.786 | 47.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.786 | 47.7 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.799 | 48.0 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.847 | 60.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.862 | 78.9 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.862 | 78.9 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.907 | 100.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.907 | 100.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.907 | 100.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.907 | 100.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.907 | 100.8 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.908 | 100.1 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.941 | 85.3 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:47.941 | 85.3 | 18:46:47.867 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 52.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 52.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 52.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 52.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 53.3 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.008 | 53.3 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.026 | 51.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.026 | 51.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.0 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.061 | 62.0 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.077 | 60.6 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.077 | 60.6 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 50.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 50.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 50.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 50.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 101.4 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.123 | 101.4 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.138 | 86.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.138 | 86.8 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.174 | 59.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.174 | 59.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.174 | 59.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.174 | 59.5 | 18:46:48.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.245 | 50.4 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.257 | 52.5 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 86.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 86.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 86.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 86.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 132.8 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 132.8 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.309 | 132.8 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.320 | 122.0 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.396 | 78.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.396 | 78.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.396 | 78.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.396 | 78.9 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.442 | 46.0 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.442 | 46.0 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.442 | 46.0 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.442 | 46.0 | 18:46:48.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.475 | 58.8 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.475 | 58.8 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.475 | 58.8 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.475 | 58.8 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.488 | 112.4 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.488 | 112.4 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.488 | 112.4 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.488 | 112.4 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.534 | 112.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.534 | 112.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.534 | 112.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.534 | 112.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.601 | 76.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.601 | 76.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.601 | 76.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.601 | 76.7 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.647 | 77.2 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.647 | 77.2 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.647 | 77.2 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.647 | 77.2 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.677 | 84.1 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.677 | 84.1 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.677 | 84.1 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.677 | 84.1 | 18:46:48.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.724 | 72.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.724 | 72.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.724 | 72.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.724 | 72.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.761 | 80.1 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.761 | 80.1 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.761 | 80.1 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.761 | 80.1 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.797 | 77.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.797 | 77.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.797 | 77.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.797 | 77.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.841 | 45.2 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.841 | 45.2 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.841 | 45.2 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.841 | 45.2 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.874 | 44.7 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.874 | 44.7 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.874 | 44.7 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.874 | 44.7 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.887 | 73.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.887 | 73.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.887 | 73.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.887 | 73.4 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.919 | 75.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.919 | 75.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.919 | 75.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.919 | 75.6 | 18:46:48.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.960 | 78.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.960 | 78.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.960 | 78.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.960 | 79.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.994 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.994 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.994 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:48.994 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.038 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.038 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.038 | 77.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.039 | 76.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.071 | 75.4 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.071 | 75.4 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.071 | 75.4 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.071 | 75.4 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.115 | 67.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.115 | 67.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.115 | 67.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.115 | 67.2 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.147 | 79.8 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.147 | 79.8 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.147 | 80.3 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.147 | 80.3 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.182 | 75.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.182 | 75.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.182 | 75.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.182 | 75.1 | 18:46:49.117 | 4 | LWLock:WALWrite=3,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.226 | 99.3 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.226 | 99.3 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.227 | 98.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.227 | 98.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.258 | 81.9 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.258 | 81.9 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.258 | 81.9 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.258 | 81.9 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.326 | 46.8 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.326 | 46.8 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.326 | 46.8 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.326 | 46.8 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.339 | 46.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.339 | 47.3 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.339 | 47.3 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.339 | 47.3 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.373 | 59.5 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.373 | 59.5 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.373 | 59.5 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.373 | 59.5 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.386 | 87.2 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.387 | 86.6 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.387 | 86.6 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.387 | 86.6 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.432 | 72.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.432 | 72.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.432 | 72.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.432 | 72.7 | 18:46:49.369 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.473 | 65.4 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.473 | 65.4 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.473 | 65.4 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.473 | 65.4 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.505 | 74.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.505 | 74.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.505 | 74.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.505 | 74.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.539 | 55.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.539 | 55.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.539 | 55.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.539 | 55.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.579 | 61.9 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.579 | 61.9 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.579 | 61.9 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.579 | 61.9 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.594 | 77.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.594 | 77.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.594 | 77.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.594 | 77.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.641 | 46.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.641 | 46.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.641 | 46.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.641 | 46.5 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.672 | 61.2 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.672 | 61.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.672 | 61.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.672 | 61.7 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.688 | 60.8 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.688 | 60.8 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.688 | 60.8 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.688 | 60.8 | 18:46:49.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.733 | 93.9 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.733 | 48.4 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.733 | 93.4 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.733 | 93.9 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.749 | 78.2 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.749 | 78.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.749 | 78.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.749 | 78.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.782 | 89.3 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.827 | 59.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.871 | 60.5 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.887 | 77.7 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.932 | 43.0 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 43.8 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 43.8 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 43.8 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 56.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 56.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 56.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.964 | 56.1 | 18:46:49.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:49.975 | 45.7 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.008 | 44.4 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.008 | 44.4 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.008 | 44.4 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.020 | 43.6 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.020 | 43.6 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.020 | 43.6 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.020 | 43.6 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.020 | 43.6 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.052 | 42.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.052 | 42.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.052 | 42.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.064 | 77.5 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.064 | 77.5 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.064 | 77.5 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.064 | 77.5 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.064 | 77.5 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.095 | 83.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.095 | 83.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.095 | 83.9 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.142 | 81.2 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.142 | 81.2 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.142 | 81.2 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.142 | 81.2 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.142 | 81.2 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.179 | 88.3 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.179 | 88.3 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.179 | 88.3 | 18:46:50.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.223 | 81.9 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.223 | 81.9 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.223 | 82.4 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.223 | 82.4 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.223 | 82.4 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.268 | 80.7 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.268 | 80.7 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.268 | 80.7 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.305 | 76.6 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.305 | 76.6 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.305 | 76.1 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.305 | 76.1 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.305 | 76.1 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.348 | 46.3 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.348 | 46.3 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.348 | 46.3 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.381 | 74.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.381 | 74.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.381 | 74.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.381 | 74.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.381 | 74.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.395 | 97.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.395 | 97.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.395 | 97.2 | 18:46:50.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.455 | 78.4 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.455 | 78.4 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.455 | 78.4 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.455 | 78.4 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.455 | 78.4 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.492 | 90.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.492 | 90.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.492 | 90.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.534 | 84.8 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.534 | 84.8 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.534 | 84.8 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.534 | 84.8 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.534 | 84.8 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.582 | 47.5 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.582 | 47.5 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.582 | 47.5 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.630 | 48.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.630 | 48.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.630 | 48.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.643 | 47.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.643 | 47.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.643 | 47.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.643 | 47.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.643 | 47.6 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.678 | 60.9 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.678 | 73.2 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.678 | 73.2 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.691 | 60.7 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.691 | 60.7 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.691 | 60.7 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.691 | 60.7 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.691 | 60.7 | 18:46:50.619 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.739 | 45.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.752 | 45.0 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.785 | 49.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.797 | 61.1 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.835 | 59.2 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.858 | 81.8 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.894 | 77.5 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.940 | 42.9 | 18:46:50.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.972 | 46.0 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:50.982 | 48.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.031 | 46.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.044 | 64.8 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.078 | 45.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.109 | 47.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.124 | 73.4 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.157 | 82.3 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.3 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.3 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.197 | 56.9 | 18:46:51.117 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.253 | 45.3 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.253 | 45.3 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.254 | 44.7 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.254 | 44.7 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.254 | 44.7 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.254 | 44.7 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.254 | 44.7 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.265 | 47.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.299 | 55.8 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.312 | 74.2 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 75.4 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 75.4 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 75.4 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 75.4 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 76.1 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 76.1 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.354 | 76.1 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.387 | 75.2 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 96.6 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 96.6 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 96.6 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 96.6 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 95.9 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 95.9 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.430 | 95.9 | 18:46:51.368 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.462 | 78.6 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.526 | 48.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.540 | 45.8 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.575 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.586 | 81.3 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.632 | 67.2 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.633 | 66.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.668 | 46.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.699 | 57.7 | 18:46:51.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.714 | 76.4 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.757 | 76.1 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.791 | 110.2 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 137.7 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.833 | 138.2 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.901 | 101.2 | 18:46:51.868 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 76.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:51.971 | 75.7 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.002 | 78.2 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.047 | 67.5 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.080 | 78.2 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.115 | 79.3 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.158 | 95.0 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.1 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.1 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.1 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.6 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.6 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.6 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.194 | 72.6 | 18:46:52.118 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.497 | 54.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.523 | 40.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.626 | 43.6 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 52.8 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.669 | 80.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.681 | 68.3 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.722 | 40.7 | 18:46:52.618 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.916 | 42.1 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.928 | 42.3 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.928 | 42.3 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.928 | 42.3 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.929 | 41.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.929 | 41.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.929 | 41.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.929 | 41.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:52.970 | 42.7 | 18:46:52.869 | 1 | IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.013 | 51.7 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.037 | 43.6 | 18:46:53.118 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.622 | 43.5 | 18:46:53.617 | 8 | LWLock:WALWrite=7,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:53.762 | 43.2 | 18:46:53.868 | 5 | LWLock:WALWrite=4,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:54.040 | 45.7 | 18:46:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:54.218 | 45.8 | 18:46:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:54.218 | 45.8 | 18:46:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:54.218 | 45.8 | 18:46:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| D7 | 5 | 18:46:54.218 | 45.8 | 18:46:54.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.199 | 80.7 | 18:48:03.118 | 3 | LWLock:WALWrite=2,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.202 | 129.3 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.203 | 128.7 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.203 | 128.7 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.203 | 128.7 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.203 | 128.7 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.206 | 125.9 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.210 | 121.1 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |
| group | 5 | 18:48:03.279 | 55.9 | 18:48:03.368 | 6 | LWLock:WALWrite=5,IO:WALSync=1 | Timeout:CheckpointWriteDelay | - |

- deletes over 40 ms: 2420; server samples: 4843 (250 ms apart)
- transport floor after (SELECT 1, 8 clients): p50 1.08 ms, p95 1.78 ms: host gate (p50 <= 3 ms) passes; other containers: [nava-fiperf-pg-34553]
