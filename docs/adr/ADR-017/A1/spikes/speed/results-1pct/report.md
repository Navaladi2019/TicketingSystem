
### setup

```json
{
  "seconds": {
    "copy to nava_base": 0.054662035,
    "data in nava": 6.129537577,
    "data in nava_base": 4.297908832,
    "roles and migrations": 1.747064985,
    "section 6 schema on nava": 0.018910434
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
| case1-200000 | page 1 | 3.55 / 6.03 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 3.66 / 5.56 (noisy) | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 2.29 / 4.63 | 50 | capped 1000 | 640 | false | own 12 for 50; company 1000 for 1975 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 3.26 / 4.50 | 50 | 50 | 324 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case1-10000 | page 3 | 2.73 / 3.89 | 50 | 25 | 130 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 1.90 / 2.69 (noisy) | 50 | exact 125 | 108 | false | own 12 for 50; company 6 for 75 | records_list_requester, records_list_shared_customer_state | MISS: estimate of company |
| case1-100 | page 1 | 3.02 / 4.39 | 50 | 26 | 136 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 1.91 / 2.39 | 50 | exact 26 | 8 | false | own 6 for 25; company 1 for 1 | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.08 / 0.13 ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 3.86 / 5.64 | 50 | 50 | 309 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 3.72 / 6.59 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 3.87 / 5.86 | 50 | 50 | 302 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 2.62 / 3.95 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 3.28 / 4.94 (noisy) | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 3.29 / 4.69 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 3.45 / 5.02 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 2.56 / 3.62 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 3.60 / 4.52 | 50 | 50 | 334 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 4.22 / 6.75 (noisy) | 50 | exact 972 | 858 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 3.66 / 5.49 | 50 | 32 | 215 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 2.14 / 3.51 | 50 | exact 32 | 87 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 3.17 / 5.18 | 50 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 1.16 / 3.17 | 50 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.15 / 0.20 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 3.04 / 5.99 | 150 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-state | count | 1.32 / 2.00 | 150 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 2.53 / 5.15 (noisy) | 170 | 2 | 30 | true |  | records_list_group_state | recorded |
| case3-rule-group | count | 1.76 / 4.22 (noisy) | 170 | exact 2 | 22 | false |  | records_list_group_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.10 / 0.15 ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Extra statements, p50 / p95 ms | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 8.64 / 11.81 | 8.99 / 11.75 | 0.35 | 0.00 / 0.00 | 2269 (3005) | 2269 (3005) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped, section 6 as written | 8.83 / 11.66 | 9.69 / 13.48 | 0.86 | 0.81 / 1.49 | 2269 (2927) | 2549 (3300) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, lock and company in one round trip | 8.83 / 11.66 | 9.59 / 13.88 | 0.76 | 0.60 / 1.27 | 2269 (2927) | 2549 (3379) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, trigger keeps its plan | 7.83 / 10.18 | 8.64 / 11.96 | 0.81 | 0.73 / 1.16 | 2269 (2770) | 2549 (3297) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, both | 7.83 / 10.18 | 8.31 / 11.12 | 0.48 | 0.52 / 0.77 | 2269 (2770) | 2549 (3299) | 280 (12.3%) | 4640 | 4976 | pass |
| move, stamped | 10.34 / 16.71 (noisy) | 10.91 / 16.74 | 0.57 | 0.00 / 0.00 | 1263 (1780) | 1527 (2135) | 264 (20.9%) | 3528 | 3776 | pass |
| move, stamped, C reads all states | 10.34 / 16.71 (noisy) | 12.84 / 19.90 | 2.50 | 1.48 / 2.47 | 1263 (1780) | 1586 (2326) | 323 (25.6%) | 3528 | 3776 | MISS: p50 |
| move, stamped, C asks for one state | 10.34 / 16.71 (noisy) | 11.64 / 18.96 | 1.30 | 0.79 / 1.53 | 1263 (1780) | 1586 (2245) | 323 (25.6%) | 3528 | 3776 | MISS: p50 |

Round trip of `SELECT 1`, p50 / p95: 0.15 / 0.28 ms.

"Before" is the database without section 6, in turns with the versions of its cell. Extra statements: the lock and the company of a stamped create, or C's read in a move; they are part of "after". C's read is that of a person in 10 groups with 20 states of 50 bytes each, planned once.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case4-split

| The INSERT of a create | Planning it | Stamp's trigger | Stamp's foreign key | Other foreign keys | Rest: row and indexes |
|---|---|---|---|---|---|
| without section 6 | 0.11 / 0.19 | 0.00 / 0.00 | 0.00 / 0.00 | 0.25 / 0.52 | 0.82 / 1.56 |
| section 6 as written | 0.11 / 0.20 | 0.18 / 0.38 | 0.04 / 0.10 | 0.23 / 0.54 | 0.84 / 1.61 |
| section 6, every inner plan kept | 0.11 / 0.21 | 0.07 / 0.19 | 0.02 / 0.04 | 0.10 / 0.27 | 0.60 / 1.31 |
| without section 6, second round | 0.10 / 0.16 | 0.00 / 0.00 | 0.00 / 0.00 | 0.20 / 0.44 | 0.67 / 1.18 |
| section 6, trigger keeps its plan | 0.10 / 0.17 | 0.07 / 0.15 | 0.04 / 0.07 | 0.20 / 0.40 | 0.74 / 1.39 |

Inside PostgreSQL, p50 / p95 ms, from `EXPLAIN ANALYZE` of the pipeline's own statement, rolled back. Its timing costs something itself, so read the shares. The create's extra statements are in case4.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 28.38 / 47.82 | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 28.51 / 49.73 | 150 | pass |
| case5-200000 | count | 20 | 1000 | 7.97 / 77.29 (noisy) | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 34.63 / 73.50 | 150 | pass |
| case5-10000 | page 3 | 20 | 1000 | 22.54 / 62.27 (noisy) | 150 | pass |
| case5-10000 | count | 20 | 1000 | 5.31 / 56.14 | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 24.35 / 49.69 | 150 | pass |
| case5-100 | count | 20 | 1000 | 7.22 / 61.67 (noisy) | 150 | pass |

### case6

| States a right holds | When | Person | Check | p50 / p95 ms | More than today, planned alike | More than today's as it is | Pages | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | company doesn't share | today | 5.96 / 9.57 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | RFC-059 | 6.83 / 11.07 | 0.87 / 1.50 | 0.87 / 1.50 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | today, planned once | 1.30 / 2.25 |  | -4.67 / -7.31 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | A | 1.31 / 2.31 | 0.01 / 0.05 | -4.65 / -7.26 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+C | 1.21 / 2.24 | -0.08 / -0.01 | -4.75 / -7.32 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | today | 7.89 / 9.62 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | RFC-059 | 9.28 / 10.84 | 1.39 / 1.21 | 1.39 / 1.21 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | today, planned once | 1.80 / 2.29 |  | -6.09 / -7.34 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | A | 1.87 / 2.50 | 0.07 / 0.21 | -6.02 / -7.13 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+C | 1.76 / 2.30 (noisy) | -0.04 / 0.01 | -6.14 / -7.33 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | today | 5.88 / 9.96 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | RFC-059 | 6.60 / 10.90 | 0.72 / 0.94 | 0.72 / 0.94 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | today, planned once | 1.21 / 2.33 |  | -4.66 / -7.63 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | A | 1.40 / 2.64 | 0.19 / 0.31 | -4.48 / -7.32 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+C | 1.30 / 2.49 | 0.08 / 0.16 | -4.58 / -7.47 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | today | 5.89 / 9.02 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | RFC-059 | 8.17 / 12.33 | 2.28 / 3.30 | 2.28 / 3.30 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | today, planned once | 1.28 / 2.13 |  | -4.62 / -6.89 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | A | 2.18 / 3.69 | 0.91 / 1.56 | -3.71 / -5.33 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | A+C | 1.72 / 2.86 | 0.45 / 0.73 | -4.17 / -6.16 | 70 | 41 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today | 6.03 / 11.39 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | RFC-059 | 7.39 / 14.18 | 1.36 / 2.79 | 1.36 / 2.79 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today, planned once | 1.49 / 3.13 |  | -4.54 / -8.26 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A | 1.55 / 3.47 | 0.06 / 0.34 | -4.48 / -7.93 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+C | 1.46 / 3.44 | -0.02 / 0.31 | -4.57 / -7.96 | 39 | 10 | 50 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today | 5.42 / 7.90 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | RFC-059 | 6.10 / 9.16 | 0.68 / 1.26 | 0.68 / 1.26 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today, planned once | 1.19 / 2.14 |  | -4.23 / -5.76 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A | 1.21 / 2.01 | 0.02 / -0.13 | -4.21 / -5.89 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+C | 1.13 / 1.96 | -0.05 / -0.18 | -4.29 / -5.94 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today | 5.56 / 7.85 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | RFC-059 | 6.27 / 8.94 | 0.72 / 1.09 | 0.72 / 1.09 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today, planned once | 1.26 / 1.74 |  | -4.30 / -6.11 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A | 1.25 / 1.80 | -0.01 / 0.07 | -4.31 / -6.04 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+C | 1.19 / 1.73 | -0.07 / -0.00 | -4.36 / -6.11 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today | 5.38 / 8.25 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | RFC-059 | 6.83 / 10.44 (noisy) | 1.45 / 2.19 | 1.45 / 2.19 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today, planned once | 1.21 / 1.83 (noisy) |  | -4.18 / -6.42 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A | 1.48 / 2.28 (noisy) | 0.27 / 0.45 | -3.90 / -5.97 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+C | 1.22 / 2.02 (noisy) | 0.01 / 0.19 | -4.17 / -6.23 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today | 6.12 / 12.81 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | RFC-059 | 14.77 / 30.58 (noisy) | 8.64 / 17.77 | 8.64 / 17.77 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today, planned once | 1.51 / 2.89 (noisy) |  | -4.61 / -9.92 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A | 4.83 / 9.93 (noisy) | 3.32 / 7.04 | -1.29 / -2.88 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+C | 2.02 / 4.10 (noisy) | 0.51 / 1.21 | -4.10 / -8.71 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today | 6.01 / 9.16 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | RFC-059 | 7.01 / 11.27 (noisy) | 1.00 / 2.12 | 1.00 / 2.12 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today, planned once | 1.46 / 2.34 (noisy) |  | -4.55 / -6.81 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A | 1.56 / 2.77 (noisy) | 0.10 / 0.43 | -4.44 / -6.39 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+C | 1.48 / 2.66 (noisy) | 0.02 / 0.32 | -4.53 / -6.50 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today | 6.29 / 10.60 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | RFC-059 | 7.71 / 12.49 | 1.42 / 1.89 | 1.42 / 1.89 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today, planned once | 1.49 / 2.53 |  | -4.81 / -8.06 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A | 1.82 / 3.30 | 0.34 / 0.76 | -4.47 / -7.30 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+C | 1.48 / 3.29 | -0.00 / 0.75 | -4.81 / -7.31 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today | 6.99 / 10.20 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | RFC-059 | 16.72 / 22.76 | 9.74 / 12.56 | 9.74 / 12.56 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today, planned once | 1.73 / 2.92 |  | -5.26 / -7.28 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A | 5.69 / 8.72 | 3.97 / 5.80 | -1.30 / -1.48 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+C | 2.76 / 4.51 | 1.03 / 1.59 | -4.23 / -5.69 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today | 6.35 / 8.96 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | RFC-059 | 7.23 / 10.81 | 0.89 / 1.86 | 0.89 / 1.86 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today, planned once | 1.73 / 2.54 |  | -4.62 / -6.42 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A | 1.78 / 2.85 | 0.05 / 0.31 | -4.57 / -6.10 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+C | 1.73 / 2.81 | 0.00 / 0.27 | -4.62 / -6.15 | 41 | 12 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.30 / 0.48 ms.

The limits, 0.5 ms at p50 and 1 ms at p95, are judged on "more than today", where today's check is planned as often as the row's. All checks of a cell run in turns.

A: planned once per connection, with a guard against plans made on small tables. C: the states are read by a move (case 4). Only with -every: B, the rights in a second statement, and D, the rights added up by type in SQL.

### case6-stale

| Rights table | Check | p50 / p95 ms | Pages |
|---|---|---|---|
| grown from empty, not analyzed | RFC-059 | 19.28 / 27.30 | 248 |
| grown from empty, not analyzed | A | 6.63 / 9.26 | 255 |
| grown from empty, not analyzed | A+C | 3.00 / 4.89 | 255 |
| grown from empty, not analyzed | A without the guard | 597.51 / 769.70 | 170368 |
| then vacuumed and analyzed | RFC-059 | 21.03 / 30.57 (noisy) | 114 |
| then vacuumed and analyzed | A | 6.62 / 10.06 (noisy) | 121 |
| then vacuumed and analyzed | A+C | 3.16 / 5.14 (noisy) | 121 |
| then vacuumed and analyzed | A without the guard | 7.08 / 9.95 | 114 |

Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum.

### case6-pgbouncer

| Server process | Statement | Generic plans used | Custom plans |
|---|---|---|---|
| 216 | PGBOUNCER_1 | 76 | 0 |
| 216 | PGBOUNCER_10 | 68 | 0 |
| 216 | PGBOUNCER_5 | 67 | 0 |
| 216 | PGBOUNCER_6 | 150 | 0 |
| 216 | PGBOUNCER_8 | 70 | 0 |

8 clients at once, 25 rounds of 6 checks each, no error and the expected rights every time.

1 server connections seen.

### statistics

| Statistics target | Company with | Count, p50 / p95 ms | Buffers | Company arm, rows planned | Real rows | Off by | ANALYZE records, s | Limits of case 1 |
|---|---|---|---|---|---|---|---|---|
| 100 | 200000 | 3.46 / 5.27 | 640 | 1000 | 1975 | 2.0 | 0.3 | pass |
| 100 | 10000 | 2.04 / 3.39 | 108 | 6 | 75 | 12.5 | 0.3 | MISS: estimate of company |
| 100 | 100 | 1.88 / 3.06 | 8 | 1 | 1 | 1.0 | 0.3 | pass |
| 200 | 200000 | 3.64 / 4.79 | 640 | 1000 | 1975 | 2.0 | 0.2 | pass |
| 200 | 10000 | 4.16 / 6.25 | 108 | 50 | 75 | 1.5 | 0.2 | pass |
| 200 | 100 | 3.05 / 4.74 | 8 | 1 | 1 | 1.0 | 0.2 | pass |

The target of 100 is section 6 as written, the default. 200 is the candidate.
