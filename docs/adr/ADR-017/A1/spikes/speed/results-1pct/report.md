
### setup

```json
{
  "seconds": {
    "copy to nava_base": 0.163850442,
    "data in nava": 13.411257686,
    "data in nava_base": 9.763461386,
    "roles and migrations": 3.222395624,
    "section 6 schema on nava": 0.053398374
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
| database | 136.8 |  |

5000 stamped tickets of 20000 in the table.

PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit. default_statistics_target=100, effective_cache_size=4GB, fsync=off, full_page_writes=off, jit=off, max_connections=250, random_page_cost=4, shared_buffers=128MB, synchronous_commit=off, work_mem=4MB.

### case1

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case1-200000 | page 1 | 3.67 / 6.42 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 4.17 / 6.04 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 3.49 / 4.28 | 50 | capped 1000 | 640 | false | own 12 for 50; company 1000 for 1975 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 7.38 / 12.15 | 50 | 50 | 324 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case1-10000 | page 3 | 7.38 / 29.93 (noisy) | 50 | 25 | 130 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 5.72 / 13.77 | 50 | exact 125 | 108 | false | own 12 for 50; company 6 for 75 | records_list_requester, records_list_shared_customer_state | MISS: estimate of company |
| case1-100 | page 1 | 6.87 / 14.24 | 50 | 26 | 136 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 4.66 / 12.65 | 50 | exact 26 | 8 | false | own 6 for 25; company 1 for 1 | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.16 / 0.24 ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 9.93 / 20.60 | 50 | 50 | 309 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 7.40 / 20.35 (noisy) | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 7.10 / 10.38 | 50 | 50 | 302 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 4.32 / 6.91 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 4.43 / 6.27 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 3.23 / 4.75 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 4.71 / 7.77 (noisy) | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 5.30 / 8.13 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 5.72 / 10.16 (noisy) | 50 | 50 | 334 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 3.68 / 5.12 | 50 | exact 972 | 858 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 3.63 / 6.49 | 50 | 32 | 215 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 2.34 / 3.07 | 50 | exact 32 | 87 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 2.62 / 3.99 | 50 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 2.15 / 3.28 | 50 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.38 / 0.65 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 5.59 / 10.34 (noisy) | 150 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-state | count | 4.98 / 12.22 | 150 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 7.61 / 18.61 | 170 | 2 | 30 | true |  | records_list_group_state | recorded |
| case3-rule-group | count | 7.27 / 18.44 (noisy) | 170 | exact 2 | 22 | false |  | records_list_group_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.19 / 0.27 ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 9.87 / 18.32 (noisy) | 10.34 / 17.83 (noisy) | 0.47 | 2269 (3005) | 2269 (3089) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped | 10.47 / 20.30 | 12.45 / 21.70 | 1.98 | 2269 (2927) | 2549 (3214) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| move, stamped | 11.84 / 29.29 (noisy) | 12.28 / 31.27 (noisy) | 0.45 | 1263 (1790) | 1588 (2226) | 325 (25.7%) | 3528 | 3776 | pass |

Round trip of `SELECT 1`, p50 / p95: 0.37 / 0.61 ms.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 66.36 / 126.20 | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 53.63 / 103.70 | 150 | pass |
| case5-200000 | count | 20 | 1000 | 22.58 / 87.15 | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 46.34 / 100.24 (noisy) | 150 | pass |
| case5-10000 | page 3 | 20 | 1000 | 30.57 / 66.61 | 150 | pass |
| case5-10000 | count | 20 | 1000 | 6.96 / 60.92 | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 32.15 / 76.19 | 150 | pass |
| case5-100 | count | 20 | 1000 | 8.02 / 73.74 | 150 | pass |

### case6

| States a right holds | When | Person | Check | p50 / p95 ms | More than today, planned alike | More than today's as it is | Pages | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | company doesn't share | today | 8.88 / 20.06 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | RFC-059 | 9.94 / 17.98 | 1.07 / -2.08 | 1.07 / -2.08 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | today, planned once | 1.78 / 3.68 |  | -7.10 / -16.39 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | A | 1.86 / 4.01 | 0.09 / 0.33 | -7.02 / -16.05 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+C | 1.84 / 4.32 | 0.06 / 0.65 | -7.04 / -15.74 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+D | 1.82 / 4.46 | 0.05 / 0.79 | -7.05 / -15.60 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | today | 4.68 / 6.48 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | RFC-059 | 5.24 / 7.87 | 0.56 / 1.39 | 0.56 / 1.39 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | today, planned once | 0.98 / 1.52 |  | -3.70 / -4.96 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | A | 1.00 / 1.59 | 0.02 / 0.07 | -3.68 / -4.89 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+C | 0.93 / 1.53 | -0.05 / 0.02 | -3.75 / -4.94 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+D | 0.92 / 1.59 | -0.07 / 0.07 | -3.76 / -4.88 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | today | 6.34 / 8.50 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | RFC-059 | 7.29 / 10.60 | 0.94 / 2.10 | 0.94 / 2.10 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | today, planned once | 1.31 / 2.00 |  | -5.03 / -6.50 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | A | 1.49 / 2.28 | 0.18 / 0.28 | -4.85 / -6.22 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+C | 1.36 / 2.27 (noisy) | 0.04 / 0.27 | -4.98 / -6.23 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+D | 1.65 / 2.44 | 0.34 / 0.43 | -4.69 / -6.07 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | today | 5.40 / 8.95 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | RFC-059 | 7.10 / 12.59 (noisy) | 1.70 / 3.64 | 1.70 / 3.64 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | today, planned once | 1.17 / 1.99 |  | -4.23 / -6.96 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | A | 1.99 / 3.69 (noisy) | 0.82 / 1.70 | -3.41 / -5.26 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | A+C | 1.47 / 2.72 | 0.30 / 0.73 | -3.93 / -6.23 | 70 | 41 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | A+D | 3.56 / 5.86 (noisy) | 2.39 / 3.87 | -1.84 / -3.10 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today | 9.70 / 22.90 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | RFC-059 | 11.28 / 21.17 (noisy) | 1.58 / -1.73 | 1.58 / -1.73 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today, planned once | 2.12 / 3.48 (noisy) |  | -7.58 / -19.42 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A | 2.40 / 4.23 (noisy) | 0.28 / 0.75 | -7.30 / -18.67 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+C | 2.36 / 3.94 (noisy) | 0.24 / 0.45 | -7.34 / -18.96 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+D | 2.51 / 5.31 (noisy) | 0.39 / 1.82 | -7.19 / -17.59 | 39 | 10 | 50 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today | 6.65 / 11.73 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | RFC-059 | 7.31 / 13.36 (noisy) | 0.65 / 1.63 | 0.65 / 1.63 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today, planned once | 1.39 / 2.54 (noisy) |  | -5.27 / -9.19 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A | 1.37 / 2.50 (noisy) | -0.02 / -0.04 | -5.28 / -9.23 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+C | 1.36 / 2.51 (noisy) | -0.03 / -0.03 | -5.29 / -9.22 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+D | 1.37 / 2.55 (noisy) | -0.02 / 0.01 | -5.29 / -9.17 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today | 10.30 / 19.88 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | RFC-059 | 11.80 / 19.81 | 1.50 / -0.06 | 1.50 / -0.06 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today, planned once | 2.00 / 3.56 |  | -8.30 / -16.32 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A | 2.07 / 3.40 | 0.06 / -0.16 | -8.24 / -16.47 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+C | 2.09 / 3.51 | 0.08 / -0.05 | -8.22 / -16.36 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+D | 2.15 / 3.48 | 0.14 / -0.09 | -8.15 / -16.40 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today | 5.68 / 16.74 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | RFC-059 | 6.87 / 16.79 (noisy) | 1.18 / 0.05 | 1.18 / 0.05 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today, planned once | 1.20 / 3.01 (noisy) |  | -4.48 / -13.73 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A | 1.54 / 3.94 (noisy) | 0.34 / 0.93 | -4.15 / -12.80 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+C | 1.29 / 3.27 (noisy) | 0.09 / 0.26 | -4.39 / -13.47 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+D | 2.00 / 5.10 (noisy) | 0.80 / 2.08 | -3.69 / -11.64 | 45 | 16 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today | 5.51 / 8.62 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | RFC-059 | 12.85 / 19.62 | 7.34 / 11.00 | 7.34 / 11.00 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today, planned once | 1.25 / 1.94 |  | -4.27 / -6.67 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A | 4.12 / 6.05 | 2.87 / 4.11 | -1.39 / -2.57 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+C | 1.73 / 3.01 | 0.48 / 1.07 | -3.79 / -5.60 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+D | 10.42 / 16.67 | 9.18 / 14.73 | 4.91 / 8.05 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today | 9.49 / 21.93 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | RFC-059 | 11.48 / 25.69 | 2.00 / 3.76 | 2.00 / 3.76 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today, planned once | 2.12 / 4.84 |  | -7.37 / -17.09 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A | 2.34 / 4.06 | 0.22 / -0.79 | -7.15 / -17.88 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+C | 2.26 / 5.19 | 0.14 / 0.34 | -7.22 / -16.75 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+D | 2.45 / 5.22 | 0.33 / 0.38 | -7.04 / -16.71 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today | 7.22 / 12.67 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | RFC-059 | 9.33 / 18.06 (noisy) | 2.12 / 5.39 | 2.12 / 5.39 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today, planned once | 1.56 / 2.86 (noisy) |  | -5.65 / -9.81 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A | 2.00 / 3.70 (noisy) | 0.44 / 0.84 | -5.21 / -8.97 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+C | 1.76 / 2.99 (noisy) | 0.20 / 0.13 | -5.45 / -9.68 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+D | 2.77 / 5.45 (noisy) | 1.20 / 2.59 | -4.45 / -7.22 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today | 5.51 / 9.05 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | RFC-059 | 13.42 / 20.21 | 7.92 / 11.16 | 7.92 / 11.16 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today, planned once | 1.30 / 1.93 |  | -4.21 / -7.12 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A | 4.50 / 7.78 | 3.20 / 5.84 | -1.01 / -1.27 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+C | 1.95 / 3.09 | 0.65 / 1.16 | -3.56 / -5.96 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+D | 11.08 / 16.10 | 9.79 / 14.16 | 5.58 / 7.05 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today | 6.25 / 31.13 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | RFC-059 | 7.29 / 26.09 (noisy) | 1.03 / -5.04 | 1.03 / -5.04 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today, planned once | 1.46 / 3.20 (noisy) |  | -4.80 / -27.94 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A | 1.57 / 4.32 (noisy) | 0.11 / 1.13 | -4.69 / -26.81 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+C | 1.53 / 4.25 (noisy) | 0.07 / 1.05 | -4.72 / -26.88 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+D | 1.62 / 3.80 (noisy) | 0.16 / 0.60 | -4.64 / -27.34 | 41 | 12 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.30 / 0.42 ms.

The limits, 0.5 ms at p50 and 1 ms at p95, are judged on "more than today", where today's check is planned as often as the row's. All checks of a cell run in turns.

A: planned once per connection, with a guard against plans made on small tables. C: the states are read by a move (case6-move). D: the rights are added up by type in SQL. B, only with -every: the rights in a second statement.

### case6-move

| Move of a ticket | p50 / p95 ms | More at p50 (limit 1, case 4) | The read alone, p50 / p95 ms | Result |
|---|---|---|---|---|
| as today | 11.38 / 30.25 |  |  |  |
| with C's read, planned each time | 24.29 / 69.91 | 12.92 | 12.34 / 31.40 | MISS |
| with C's read, planned once | 12.40 / 36.28 | 1.02 | 1.49 / 3.45 | MISS |

10 groups, 20 states of 50 bytes each, all different. The limit is case 4's for a move, 1 ms at p50; what section 6 itself adds to a move is in case 4 and counts towards the same limit.

### case6-stale

| Rights table | Check | p50 / p95 ms | Pages |
|---|---|---|---|
| grown from empty, not analyzed | RFC-059 | 22.80 / 53.99 (noisy) | 248 |
| grown from empty, not analyzed | A | 7.01 / 14.75 (noisy) | 255 |
| grown from empty, not analyzed | A+C | 3.10 / 9.40 (noisy) | 255 |
| grown from empty, not analyzed | A+D | 18.60 / 39.27 (noisy) | 255 |
| grown from empty, not analyzed | A without the guard | 634.95 / 1186.89 (noisy) | 170368 |
| then vacuumed and analyzed | RFC-059 | 15.91 / 22.91 | 114 |
| then vacuumed and analyzed | A | 4.93 / 7.65 | 121 |
| then vacuumed and analyzed | A+C | 2.06 / 3.00 | 121 |
| then vacuumed and analyzed | A+D | 12.53 / 16.93 | 121 |
| then vacuumed and analyzed | A without the guard | 5.20 / 8.01 | 114 |

Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum.

### case6-pgbouncer

| Server process | Statement | Generic plans used | Custom plans |
|---|---|---|---|
| 228 | PGBOUNCER_1 | 75 | 0 |
| 228 | PGBOUNCER_4 | 62 | 0 |
| 228 | PGBOUNCER_5 | 142 | 0 |
| 228 | PGBOUNCER_7 | 66 | 0 |
| 228 | PGBOUNCER_9 | 73 | 0 |

8 clients at once, 25 rounds of 6 checks each, no error and the expected rights every time.

1 server connections seen.

### statistics

| Statistics target | Company with | Count, p50 / p95 ms | Buffers | Company arm, rows planned | Real rows | Off by | ANALYZE records, s | Limits of case 1 |
|---|---|---|---|---|---|---|---|---|
| 100 | 200000 | 5.51 / 16.65 (noisy) | 640 | 1033 | 1975 | 1.9 | 0.4 | pass |
| 100 | 10000 | 5.56 / 16.54 | 108 | 7 | 75 | 10.7 | 0.4 | MISS: estimate of company |
| 100 | 100 | 4.60 / 13.62 | 8 | 1 | 1 | 1.0 | 0.4 | pass |
| 200 | 200000 | 8.33 / 20.56 | 640 | 1033 | 1975 | 1.9 | 0.7 | pass |
| 200 | 10000 | 7.32 / 18.08 | 108 | 52 | 75 | 1.4 | 0.7 | pass |
| 200 | 100 | 7.44 / 19.80 (noisy) | 8 | 1 | 1 | 1.0 | 0.7 | pass |

The target of 100 is section 6 as written, the default. 200 is the candidate.
