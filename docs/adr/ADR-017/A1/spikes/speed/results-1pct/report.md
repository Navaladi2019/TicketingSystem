# The 1% run, 29 December 2026

It shows that the harness works. 10,000 + 10,000 tickets, so the times are no evidence for the limits, except case 6 (README.md).

### setup

```json
{
  "seconds": {
    "copy to nava_base": 0.069469081,
    "data in nava": 7.462183496,
    "data in nava_base": 11.144187014,
    "roles and migrations": 1.783135691,
    "section 6 schema on nava": 0.029494645
  },
  "tickets_large_tenant": 10000,
  "tickets_other_tenants": 10000
}
```

### sizes

| Object | MB after the load | MB built afresh |
|---|---|---|
| records_list_shared_customer | 0.7 | 0.5 |
| records_list_shared_customer_state | 0.8 | 0.5 |
| both | 1.4 | 1.0 |
| records, heap | 26.0 |  |
| records, all indexes | 22.3 |  |
| database | 120.7 |  |

5000 stamped tickets of 20000 in the table.

PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit. default_statistics_target=100, effective_cache_size=4GB, fsync=off, full_page_writes=off, jit=off, max_connections=250, random_page_cost=4, shared_buffers=128MB, synchronous_commit=off, work_mem=4MB.

### case1

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case1-200000 | page 1 | 8.83 / 16.98 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 9.43 / 14.79 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 6.98 / 12.47 | 50 | capped 1000 | 640 | false | own 12 for 50; company 1000 for 1975 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 8.25 / 23.71 (noisy) | 50 | 50 | 324 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case1-10000 | page 3 | 2.96 / 3.99 | 50 | 25 | 130 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 1.76 / 2.07 | 50 | exact 125 | 108 | false | own 12 for 50; company 6 for 75 | records_list_requester, records_list_shared_customer_state | MISS: estimate of company |
| case1-100 | page 1 | 2.87 / 3.96 | 50 | 26 | 136 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 1.65 / 2.72 (noisy) | 50 | exact 26 | 8 | false | own 6 for 25; company 1 for 1 | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.63 / 1.61 ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 3.85 / 5.09 | 50 | 50 | 309 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 2.99 / 4.52 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 4.17 / 5.94 | 50 | 50 | 302 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 4.35 / 6.05 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 5.26 / 11.71 (noisy) | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 3.45 / 5.37 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 3.53 / 4.98 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 2.90 / 4.44 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 4.06 / 5.80 | 50 | 50 | 334 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 4.11 / 7.32 | 50 | exact 972 | 858 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 5.71 / 7.72 | 50 | 32 | 215 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 6.29 / 18.19 (noisy) | 50 | exact 32 | 87 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 6.40 / 16.47 | 50 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 4.48 / 7.86 | 50 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.14 / 0.20 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 6.31 / 13.99 | 150 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-state | count | 4.10 / 9.89 (noisy) | 150 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 3.88 / 7.12 | 170 | 2 | 30 | true |  | records_list_group_state | recorded |
| case3-rule-group | count | 5.40 / 14.26 | 170 | exact 2 | 22 | false |  | records_list_group_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.31 / 0.68 ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 14.91 / 27.92 | 15.57 / 29.16 | 0.66 | 2269 (3005) | 2269 (3005) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped | 8.50 / 19.12 (noisy) | 9.57 / 22.51 (noisy) | 1.07 | 2269 (2927) | 2549 (3374) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| move, stamped | 11.11 / 17.69 (noisy) | 11.45 / 18.98 (noisy) | 0.33 | 1263 (1790) | 1527 (2221) | 264 (20.9%) | 3528 | 3776 | pass |

Round trip of `SELECT 1`, p50 / p95: 0.24 / 0.49 ms.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 36.82 / 67.90 | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 36.01 / 70.66 (noisy) | 150 | pass |
| case5-200000 | count | 20 | 1000 | 16.65 / 74.42 | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 37.03 / 70.45 (noisy) | 150 | pass |
| case5-10000 | page 3 | 20 | 1000 | 22.24 / 52.82 | 150 | pass |
| case5-10000 | count | 20 | 1000 | 6.14 / 59.73 (noisy) | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 26.00 / 57.67 | 150 | pass |
| case5-100 | count | 20 | 1000 | 8.77 / 58.71 | 150 | pass |

### case6

| States a right holds | When | Groups | Today, p50 / p95 ms | With rights, p50 / p95 ms | More, p50 / p95 ms | Pages today | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | 0 | 4.02 / 5.51 | 4.56 / 6.09 | 0.54 / 0.58 | 21 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 | 4.02 / 6.39 | 4.63 / 7.39 | 0.61 / 1.00 | 21 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 | 5.61 / 8.33 | 7.62 / 10.62 | 2.01 / 2.29 | 21 | 39 | 50 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 0 | 6.17 / 12.47 (noisy) | 7.10 / 14.92 (noisy) | 0.93 / 2.45 | 21 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 | 11.08 / 22.56 | 14.27 / 24.54 | 3.19 / 1.98 | 21 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 | 6.84 / 19.66 (noisy) | 16.10 / 33.83 (noisy) | 9.27 / 14.17 | 21 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | right after an edit | 0 | 4.84 / 7.54 | 5.59 / 8.11 | 0.75 / 0.57 | 21 | 3 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 | 6.25 / 11.01 (noisy) | 7.71 / 11.75 (noisy) | 1.45 / 0.74 | 21 | 29 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 | 5.05 / 6.93 | 12.16 / 16.12 | 7.11 / 9.18 | 21 | 254 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.27 / 0.44 ms.

"More" is the check with the rights less today's check, run in turns. Limits: 0.5 ms at p50, 1 ms at p95.

### statistics

| Statistics target | Company with | Company arm, rows planned | Real rows | Off by | ANALYZE records, s |
|---|---|---|---|---|---|
| -1 | 200000 | 1000 | 1975 | 2.0 | 0.3 |
| -1 | 10000 | 6 | 75 | 12.5 | 0.3 |
| -1 | 100 | 1 | 1 | 1.0 | 0.3 |
| 200 | 200000 | 1000 | 1975 | 2.0 | 0.3 |
| 200 | 10000 | 50 | 75 | 1.5 | 0.3 |
| 200 | 100 | 1 | 1 | 1.0 | 0.3 |
| 1000 | 200000 | 1000 | 1975 | 2.0 | 0.5 |
| 1000 | 10000 | 50 | 75 | 1.5 | 0.5 |
| 1000 | 100 | 1 | 1 | 1.0 | 0.5 |

Recorded, not judged. -1 is section 6 as written: the default target, 100.
