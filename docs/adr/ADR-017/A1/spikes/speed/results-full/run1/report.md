
### setup

```json
{
  "seconds": {
    "copy to nava_base": 0.083064117,
    "data in nava": 228.43989698,
    "data in nava_base": 245.187929376,
    "roles and migrations": 2.398722892,
    "section 6 schema on nava": 0.029157186
  },
  "tickets_large_tenant": 1000000,
  "tickets_other_tenants": 1000000
}
```

### sizes

| Object | MB after the load | MB built afresh |
|---|---|---|
| records_list_shared_customer | 62.3 | 45.5 |
| records_list_shared_customer_state | 71.7 | 51.0 |
| both | 134.0 | 96.4 |
| records, heap | 2604.2 |  |
| records, all indexes | 2421.8 |  |
| database | 5115.2 |  |

500000 stamped tickets of 2000000 in the table.

PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit. default_statistics_target=100, effective_cache_size=4GB, fsync=off, full_page_writes=off, jit=off, max_connections=250, random_page_cost=4, shared_buffers=128MB, synchronous_commit=off, work_mem=4MB.

### case1

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case1-200000 | page 1 | 3.21 / 4.55 | 50 | 50 | 262 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 3.11 / 3.86 | 50 | 50 | 263 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 2.24 / 3.41 | 50 | capped 1000 | 984 | false | own 36 for 50; company 102875 for 199975 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 2.97 / 3.88 | 50 | 50 | 263 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 20 | 3.33 / 6.28 | 50 | 50 | 264 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 2.45 / 4.00 | 50 | capped 1000 | 986 | false | own 36 for 50; company 5371 for 9975 | records_list_requester, records_list_shared_customer | pass |
| case1-100 | page 1 | 3.55 / 5.82 | 50 | 50 | 278 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | page 3 | 3.16 / 5.14 | 50 | 25 | 132 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 1.55 / 2.39 | 50 | exact 125 | 121 | false | own 36 for 50; company 8 for 75 | records_list_requester, records_list_shared_customer | pass |

Round trip of `SELECT 1`, p50 / p95: 0.07 / 0.09 ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 5.41 / 8.67 (noisy) | 50 | 50 | 313 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 3.35 / 6.50 | 50 | capped 1000 | 984 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 5.01 / 8.46 (noisy) | 50 | 50 | 300 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 4.65 / 6.68 (noisy) | 50 | capped 1000 | 984 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 4.69 / 7.12 | 50 | 50 | 262 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 4.23 / 7.16 (noisy) | 50 | capped 1000 | 984 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 3.84 / 7.30 (noisy) | 50 | 50 | 266 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 6.12 / 7.63 | 50 | capped 1000 | 984 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 4.61 / 8.07 | 50 | 50 | 316 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 5.95 / 7.39 | 50 | capped 1000 | 1049 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 14.63 / 21.23 | 50 | 50 | 3481 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 3.55 / 7.09 (noisy) | 50 | capped 1000 | 1080 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 5.36 / 9.30 | 50 | 50 | 472 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 4.40 / 5.58 (noisy) | 50 | exact 206 | 268 | false |  | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.11 / 0.30 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 4.92 / 8.99 | 150 | 50 | 472 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case3-rule-state | count | 1.79 / 2.53 | 150 | exact 206 | 268 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 5.82 / 9.43 (noisy) | 170 | 50 | 1250 | true |  | records_list_requester, records_list_group_state | recorded |
| case3-rule-group | count | 3.01 / 6.43 (noisy) | 170 | exact 192 | 1046 | false |  | records_list_requester, records_list_group_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.12 / 0.31 ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Extra statements, p50 / p95 ms | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 11.33 / 15.52 | 12.09 / 15.98 | 0.75 | 0.00 / 0.00 | 2269 (3086) | 2269 (3086) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped, section 6 as written | 9.91 / 15.58 (noisy) | 11.20 / 17.25 (noisy) | 1.29 | 0.96 / 1.68 (noisy) | 2269 (2928) | 2549 (3215) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| create, stamped, lock and company in one round trip | 9.91 / 15.58 (noisy) | 11.14 / 17.00 (noisy) | 1.23 | 0.69 / 1.15 (noisy) | 2269 (2928) | 2549 (3466) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| create, stamped, trigger keeps its plan | 9.24 / 14.33 | 10.32 / 16.22 | 1.08 | 0.87 / 1.57 | 2269 (2686) | 2549 (3383) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| create, stamped, both | 9.24 / 14.33 | 9.58 / 15.18 | 0.34 | 0.62 / 1.09 | 2269 (2686) | 2549 (3382) | 280 (12.3%) | 4640 | 4976 | pass |
| move, stamped | 11.16 / 19.65 | 11.67 / 19.47 | 0.51 | 0.00 / 0.00 | 1263 (1777) | 1527 (2219) | 264 (20.9%) | 3504 | 3776 | pass |
| move, stamped, C reads all states | 11.16 / 19.65 | 13.40 / 23.05 | 2.24 | 1.52 / 2.68 | 1263 (1777) | 1586 (2245) | 323 (25.6%) | 3504 | 3776 | MISS: p50 |
| move, stamped, C asks for one state | 11.16 / 19.65 | 12.36 / 20.08 | 1.19 | 0.83 / 1.46 | 1263 (1777) | 1586 (2163) | 323 (25.6%) | 3504 | 3776 | MISS: p50 |

Round trip of `SELECT 1`, p50 / p95: 0.07 / 0.17 ms.

"Before" is the database without section 6, in turns with the versions of its cell. Extra statements: the lock and the company of a stamped create, or C's read in a move; they are part of "after". C's read is that of a person in 10 groups with 20 states of 50 bytes each, planned once.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case4-split

| The INSERT of a create | Planning it | Stamp's trigger | Stamp's foreign key | Other foreign keys | Rest: row and indexes |
|---|---|---|---|---|---|
| without section 6 | 0.09 / 0.17 | 0.00 / 0.00 | 0.00 / 0.00 | 0.22 / 0.45 | 0.69 / 1.39 |
| section 6 as written | 0.09 / 0.17 | 0.14 / 0.30 | 0.03 / 0.07 | 0.18 / 0.40 | 0.69 / 1.45 |
| section 6, every inner plan kept | 0.09 / 0.17 | 0.06 / 0.12 | 0.02 / 0.03 | 0.08 / 0.19 | 0.52 / 1.06 |
| without section 6, second round | 0.14 / 0.20 | 0.00 / 0.00 | 0.00 / 0.00 | 0.34 / 0.49 | 1.03 / 1.55 |
| section 6, trigger keeps its plan | 0.14 / 0.22 | 0.10 / 0.16 | 0.06 / 0.11 | 0.34 / 0.54 | 1.10 / 1.62 |

Inside PostgreSQL, p50 / p95 ms, from `EXPLAIN ANALYZE` of the pipeline's own statement, rolled back. Its timing costs something itself, so read the shares. The create's extra statements are in case4.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 27.73 / 42.98 | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 27.01 / 43.61 | 150 | pass |
| case5-200000 | count | 20 | 1000 | 7.03 / 69.36 | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 26.16 / 43.06 | 150 | pass |
| case5-10000 | page 20 | 20 | 1000 | 28.99 / 48.22 | 150 | pass |
| case5-10000 | count | 20 | 1000 | 10.27 / 74.79 (noisy) | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 28.43 / 47.01 | 150 | pass |
| case5-100 | page 3 | 20 | 1000 | 20.08 / 54.37 | 150 | pass |
| case5-100 | count | 20 | 1000 | 5.27 / 57.80 | 150 | pass |

### case6

| States a right holds | When | Person | Check | p50 / p95 ms | More than today, planned alike | More than today's as it is | Pages | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | company doesn't share | today | 8.92 / 10.54 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | RFC-059 | 9.89 / 11.44 | 0.97 / 0.90 | 0.97 / 0.90 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | today, planned once | 2.01 / 2.56 |  | -6.91 / -7.97 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | A | 2.09 / 2.51 | 0.08 / -0.06 | -6.83 / -8.03 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+C | 2.05 / 2.53 | 0.04 / -0.03 | -6.87 / -8.01 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | today | 6.36 / 9.95 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | RFC-059 | 7.15 / 11.68 (noisy) | 0.79 / 1.73 | 0.79 / 1.73 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | today, planned once | 1.34 / 2.35 (noisy) |  | -5.02 / -7.61 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | A | 1.45 / 2.50 (noisy) | 0.11 / 0.15 | -4.92 / -7.45 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+C | 1.45 / 2.48 (noisy) | 0.11 / 0.13 | -4.91 / -7.48 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | today | 8.97 / 10.26 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | RFC-059 | 10.45 / 12.15 | 1.48 / 1.89 | 1.48 / 1.89 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | today, planned once | 1.96 / 2.47 |  | -7.01 / -7.79 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | A | 2.31 / 2.88 | 0.35 / 0.42 | -6.66 / -7.37 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+C | 2.08 / 2.72 | 0.12 / 0.25 | -6.88 / -7.54 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | today | 7.37 / 10.14 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | RFC-059 | 10.42 / 14.19 | 3.05 / 4.04 | 3.05 / 4.04 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | today, planned once | 1.71 / 2.43 |  | -5.66 / -7.72 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | A | 2.99 / 4.37 | 1.27 / 1.95 | -4.39 / -5.77 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | A+C | 2.23 / 3.42 | 0.52 / 0.99 | -5.14 / -6.73 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today | 6.84 / 8.69 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | RFC-059 | 8.41 / 10.94 (noisy) | 1.57 / 2.24 | 1.57 / 2.24 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today, planned once | 1.88 / 2.34 |  | -4.96 / -6.35 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A | 1.99 / 2.65 | 0.11 / 0.31 | -4.85 / -6.04 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+C | 1.89 / 2.56 | 0.01 / 0.22 | -4.95 / -6.14 | 39 | 10 | 50 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today | 7.86 / 9.97 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | RFC-059 | 8.62 / 11.29 | 0.76 / 1.33 | 0.76 / 1.33 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today, planned once | 1.80 / 2.40 |  | -6.06 / -7.56 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A | 1.83 / 2.42 | 0.03 / 0.02 | -6.03 / -7.54 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+C | 1.74 / 2.47 | -0.06 / 0.07 | -6.12 / -7.50 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today | 7.76 / 10.39 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | RFC-059 | 8.99 / 11.62 | 1.23 / 1.23 | 1.23 / 1.23 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today, planned once | 1.72 / 2.62 |  | -6.03 / -7.77 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A | 1.76 / 2.65 (noisy) | 0.03 / 0.03 | -6.00 / -7.74 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+C | 1.79 / 2.60 | 0.06 / -0.02 | -5.97 / -7.78 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today | 7.01 / 9.77 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | RFC-059 | 9.07 / 12.60 | 2.06 / 2.83 | 2.06 / 2.83 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today, planned once | 1.73 / 2.43 |  | -5.27 / -7.34 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A | 2.09 / 3.14 (noisy) | 0.36 / 0.72 | -4.91 / -6.62 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+C | 1.62 / 2.78 | -0.12 / 0.36 | -5.39 / -6.98 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today | 7.12 / 9.86 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | RFC-059 | 17.58 / 22.79 | 10.46 / 12.93 | 10.46 / 12.93 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today, planned once | 1.67 / 2.42 |  | -5.45 / -7.44 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A | 5.25 / 8.16 | 3.57 / 5.74 | -1.88 / -1.70 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+C | 2.41 / 3.48 | 0.73 / 1.05 | -4.72 / -6.38 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today | 6.34 / 9.38 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | RFC-059 | 7.48 / 10.73 | 1.15 / 1.35 | 1.15 / 1.35 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today, planned once | 1.66 / 2.59 (noisy) |  | -4.68 / -6.79 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A | 1.80 / 2.79 | 0.14 / 0.20 | -4.54 / -6.60 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+C | 1.62 / 2.62 (noisy) | -0.05 / 0.03 | -4.72 / -6.76 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today | 7.00 / 10.13 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | RFC-059 | 8.91 / 12.93 | 1.91 / 2.80 | 1.91 / 2.80 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today, planned once | 1.55 / 2.40 |  | -5.45 / -7.73 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A | 1.99 / 3.17 | 0.44 / 0.77 | -5.01 / -6.95 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+C | 1.62 / 2.72 | 0.07 / 0.32 | -5.38 / -7.41 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today | 7.24 / 9.79 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | RFC-059 | 17.16 / 23.62 | 9.92 / 13.83 | 9.92 / 13.83 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today, planned once | 1.56 / 2.55 |  | -5.67 / -7.24 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A | 5.41 / 8.20 | 3.85 / 5.66 | -1.83 / -1.58 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+C | 2.58 / 3.75 | 1.02 / 1.20 | -4.66 / -6.04 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today | 6.39 / 9.15 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | RFC-059 | 7.82 / 11.05 | 1.43 / 1.90 | 1.43 / 1.90 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today, planned once | 1.66 / 2.41 (noisy) |  | -4.72 / -6.74 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A | 1.78 / 2.67 (noisy) | 0.12 / 0.26 | -4.61 / -6.48 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+C | 1.85 / 2.64 (noisy) | 0.19 / 0.23 | -4.53 / -6.52 | 41 | 12 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.18 / 0.33 ms.

The limits, 0.5 ms at p50 and 1 ms at p95, are judged on "more than today", where today's check is planned as often as the row's. All checks of a cell run in turns.

A: planned once per connection, with a guard against plans made on small tables. C: the states are read by a move (case 4). Only with -every: B, the rights in a second statement, and D, the rights added up by type in SQL.

### case6-stale

| Rights table | Check | p50 / p95 ms | Pages |
|---|---|---|---|
| grown from empty, not analyzed | RFC-059 | 10.43 / 16.62 | 248 |
| grown from empty, not analyzed | A | 3.53 / 6.60 | 255 |
| grown from empty, not analyzed | A+C | 1.58 / 2.80 | 255 |
| grown from empty, not analyzed | A without the guard | 311.78 / 366.80 | 170368 |
| then vacuumed and analyzed | RFC-059 | 12.87 / 21.99 | 114 |
| then vacuumed and analyzed | A | 4.35 / 7.03 | 121 |
| then vacuumed and analyzed | A+C | 1.74 / 3.07 | 121 |
| then vacuumed and analyzed | A without the guard | 4.30 / 9.24 | 114 |

Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum.

### case6-pgbouncer

Not run.

### statistics

| Statistics target | Company with | Count, p50 / p95 ms | Buffers | Company arm, rows planned | Real rows | Off by | ANALYZE records, s | Limits of case 1 |
|---|---|---|---|---|---|---|---|---|
| 100 | 200000 | 3.21 / 7.01 (noisy) | 984 | 98127 | 199975 | 2.0 | 0.7 | pass |
| 100 | 10000 | 2.81 / 3.86 | 986 | 4926 | 9975 | 2.0 | 0.7 | pass |
| 100 | 100 | 1.71 / 2.14 | 121 | 8 | 75 | 9.4 | 0.7 | pass |
| 200 | 200000 | 4.20 / 6.16 (noisy) | 984 | 98730 | 199975 | 2.0 | 1.2 | pass |
| 200 | 10000 | 3.99 / 7.16 (noisy) | 986 | 4681 | 9975 | 2.1 | 1.2 | pass |
| 200 | 100 | 1.89 / 4.11 (noisy) | 121 | 6 | 75 | 12.5 | 1.2 | MISS: estimate of company |

The target of 100 is section 6 as written, the default. 200 is the candidate.
