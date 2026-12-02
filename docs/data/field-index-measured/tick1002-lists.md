# TICK-747 field-index measurements, raw (2026-12-02T08:30:12Z)

- seed: 800k records + VACUUM (ANALYZE) + CHECKPOINT in 3m13s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, fsync=on, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, synchronous_commit=on, work_mem=4096kB
- nava_app plan_cache_mode: plan_cache_mode=force_custom_plan
- other containers at start: [nava-fiperf-pg-1234]
- transport floor (SELECT 1, 8 clients): p50 1.09 ms, p95 2.12 ms
- 8 fields flagged on all 400 ticket types; side rows copied in 5m17s; ANALYZE: rfv_text 132ms, rfv_num 70ms, rfv_ts 82ms, rfv_bool 6.414s
- side tables: rfv_bool 3200000 rows, 258 MB heap, 617 MB indexes; rfv_num 800000 rows, 71 MB heap, 152 MB indexes; rfv_text 1600000 rows, 129 MB heap, 309 MB indexes; rfv_ts 800000 rows, 71 MB heap, 152 MB indexes
- records: 1250 MB heap, 764 MB indexes

## Lists: p95 ms, 8 clients, 20s per cell, ACL (agent, narrowing) / no ACL (admin)

Control before, no data filter: ACL p95 100.5 (p50 35.2, n 3436) / no ACL p95 114.7 (p50 51.1, n 2778)

| Operator | 40% | 2% | 0.25% | 0.01% |
| --- | --- | --- | --- | --- |
| text eq | - | 182.6 / 223.8 | - | - |
| text in (2 values) | 193.1 / 129.3 | - | 132.2 / 156.9 | - |
| bool eq | - | - | 136.9 / 139.9 | - |

Control after: ACL p95 121.5 / no ACL p95 105.7

Transport floor p50 (SELECT 1, 8 clients) before each cell, ms: text eq 2% 1.1; text in (2 values) 40% 1.1; text in (2 values) 0.25% 1.1; bool eq 0.25% 1.3

Targets (ADR-006-A1 A1-8): p95 <= 350 ms for 2% with or without ACL and for 40% with ACL; <= 150 ms in every other cell.
**Lists: 1 miss(es):** text in (2 values) 0.25% no ACL p95 156.9 > 150

### Single-run EXPLAIN (ANALYZE) of the captured list statement

| Operator | Band | ACL | No ACL |
| --- | --- | --- | --- |
| text eq | 2% | planning 3.590 ms, execution 26.227 ms | planning 0.372 ms, execution 17.015 ms |
| text in (2 values) | 40% | planning 2.401 ms, execution 91.668 ms | planning 0.475 ms, execution 12.010 ms |
| text in (2 values) | 0.25% | planning 2.078 ms, execution 8.793 ms | planning 0.891 ms, execution 9.656 ms |
| bool eq | 0.25% | planning 4.089 ms, execution 10.254 ms | planning 0.623 ms, execution 4.753 ms |
