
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
| records_list_shared_customer | 62.7 | 45.5 |
| records_list_shared_customer_state | 72.1 | 51.1 |
| both | 134.9 | 96.6 |
| records, heap | 2607.1 |  |
| records, all indexes | 2426.1 |  |
| database | 5460.1 |  |

500920 stamped tickets of 2001150 in the table.

PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit. default_statistics_target=100, effective_cache_size=4GB, fsync=off, full_page_writes=off, jit=off, max_connections=250, random_page_cost=4, shared_buffers=128MB, synchronous_commit=off, work_mem=4MB.

### case1

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case1-200000 | page 1 | 3.30 / 4.88 (noisy) | 50 | 50 | 102 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 3.40 / 4.98 | 50 | 50 | 264 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 2.48 / 4.04 (noisy) | 50 | capped 1000 | 702 | false | own 37 for 50; company 102791 for 200895 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 3.42 / 5.14 | 50 | 50 | 263 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 20 | 3.72 / 5.84 | 50 | 50 | 264 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 2.80 / 6.01 | 50 | capped 1000 | 986 | false | own 37 for 50; company 5097 for 9975 | records_list_requester, records_list_shared_customer | pass |
| case1-100 | page 1 | 3.11 / 4.63 | 50 | 50 | 278 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | page 3 | 2.56 / 5.90 (noisy) | 50 | 25 | 132 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 1.82 / 3.75 (noisy) | 50 | exact 125 | 121 | false | own 37 for 50; company 8 for 75 | records_list_requester, records_list_shared_customer | pass |

Round trip of `SELECT 1`, p50 / p95: 0.08 / 0.12 ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 3.70 / 5.33 | 50 | 50 | 313 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 1.98 / 4.60 | 50 | capped 1000 | 702 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 3.52 / 4.51 | 50 | 50 | 300 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 2.11 / 4.52 | 50 | capped 1000 | 702 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 4.58 / 6.76 (noisy) | 50 | 50 | 102 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 2.73 / 5.08 | 50 | capped 1000 | 702 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 3.37 / 4.18 | 50 | 50 | 266 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 2.15 / 5.56 (noisy) | 50 | capped 1000 | 702 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 4.17 / 7.25 | 50 | 50 | 968 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 2.37 / 3.23 | 50 | capped 1000 | 1052 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 10.63 / 18.83 | 50 | 50 | 3481 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 4.05 / 6.47 (noisy) | 50 | capped 1000 | 1080 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 3.88 / 6.91 | 50 | 50 | 472 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 1.77 / 2.01 | 50 | exact 206 | 268 | false |  | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.09 / 0.13 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 4.13 / 8.32 | 150 | 50 | 472 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case3-rule-state | count | 2.64 / 5.02 (noisy) | 150 | exact 206 | 268 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 4.19 / 6.14 | 170 | 50 | 1248 | true |  | records_list_requester, records_list_group | recorded |
| case3-rule-group | count | 2.90 / 6.15 | 170 | exact 192 | 1044 | false |  | records_list_requester, records_list_group | pass |

Round trip of `SELECT 1`, p50 / p95: 0.08 / 0.19 ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Extra statements, p50 / p95 ms | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 6.35 / 12.13 | 6.53 / 12.61 | 0.18 | 0.00 / 0.00 | 2271 (2853) | 2271 (2852) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped, section 6 as written | 5.78 / 11.98 (noisy) | 6.38 / 13.76 (noisy) | 0.59 | 0.49 / 1.28 (noisy) | 2271 (2853) | 2551 (3374) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, lock and company in one round trip | 5.78 / 11.98 (noisy) | 6.17 / 13.39 (noisy) | 0.38 | 0.35 / 0.86 (noisy) | 2271 (2853) | 2551 (3304) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, trigger keeps its plan | 6.10 / 10.64 | 6.80 / 11.96 | 0.70 | 0.54 / 1.13 | 2271 (2769) | 2551 (3449) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, both | 6.10 / 10.64 | 6.73 / 11.67 | 0.63 | 0.41 / 0.81 | 2271 (2769) | 2551 (3303) | 280 (12.3%) | 4640 | 4976 | pass |
| move, stamped | 7.64 / 16.47 | 8.18 / 17.08 | 0.54 | 0.00 / 0.00 | 1324 (1793) | 1586 (2242) | 262 (19.8%) | 3528 | 3776 | pass |
| move, stamped, C reads all states | 7.64 / 16.47 | 9.32 / 19.15 | 1.68 | 1.09 / 2.34 | 1324 (1793) | 1584 (2091) | 260 (19.6%) | 3528 | 3776 | MISS: p50 |
| move, stamped, C asks for one state | 7.64 / 16.47 | 8.47 / 18.02 | 0.83 | 0.61 / 1.26 | 1324 (1793) | 1584 (2262) | 260 (19.6%) | 3528 | 3776 | pass |

Round trip of `SELECT 1`, p50 / p95: 0.07 / 0.21 ms.

"Before" is the database without section 6, in turns with the versions of its cell. Extra statements: the lock and the company of a stamped create, or C's read in a move; they are part of "after". C's read is that of a person in 10 groups with 20 states of 50 bytes each, planned once.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case4-split

| The INSERT of a create | Planning it | Stamp's trigger | Stamp's foreign key | Other foreign keys | Rest: row and indexes |
|---|---|---|---|---|---|
| without section 6 | 0.07 / 0.11 | 0.00 / 0.00 | 0.00 / 0.00 | 0.15 / 0.24 | 0.50 / 0.75 |
| section 6 as written | 0.07 / 0.11 | 0.11 / 0.18 | 0.03 / 0.05 | 0.14 / 0.23 | 0.51 / 0.76 |
| section 6, every inner plan kept | 0.07 / 0.11 | 0.04 / 0.07 | 0.01 / 0.02 | 0.06 / 0.09 | 0.37 / 0.57 |
| without section 6, second round | 0.07 / 0.16 | 0.00 / 0.00 | 0.00 / 0.00 | 0.15 / 0.40 | 0.49 / 1.12 |
| section 6, trigger keeps its plan | 0.07 / 0.16 | 0.05 / 0.11 | 0.03 / 0.06 | 0.15 / 0.40 | 0.52 / 1.24 |

Inside PostgreSQL, p50 / p95 ms, from `EXPLAIN ANALYZE` of the pipeline's own statement, rolled back. Its timing costs something itself, so read the shares. The create's extra statements are in case4.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 27.58 / 46.84 | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 30.52 / 49.81 | 150 | pass |
| case5-200000 | count | 20 | 1000 | 6.77 / 67.16 | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 30.18 / 46.99 | 150 | pass |
| case5-10000 | page 20 | 20 | 1000 | 30.23 / 53.40 | 150 | pass |
| case5-10000 | count | 20 | 1000 | 7.59 / 70.75 | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 28.03 / 46.71 | 150 | pass |
| case5-100 | page 3 | 20 | 1000 | 19.95 / 53.90 | 150 | pass |
| case5-100 | count | 20 | 1000 | 5.81 / 58.45 | 150 | pass |

### case6

| States a right holds | When | Person | Check | p50 / p95 ms | More than today, planned alike | More than today's as it is | Pages | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | company doesn't share | today | 4.58 / 9.26 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | RFC-059 | 5.13 / 10.45 | 0.55 / 1.19 | 0.55 / 1.19 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | today, planned once | 0.99 / 2.18 |  | -3.59 / -7.08 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | A | 1.01 / 2.28 | 0.02 / 0.09 | -3.57 / -6.98 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+C | 0.93 / 2.24 | -0.06 / 0.05 | -3.65 / -7.02 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | today | 4.83 / 9.34 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | RFC-059 | 5.63 / 10.59 | 0.80 / 1.25 | 0.80 / 1.25 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | today, planned once | 1.10 / 2.22 |  | -3.73 / -7.12 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | A | 1.12 / 2.36 | 0.02 / 0.14 | -3.71 / -6.98 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+C | 1.04 / 2.30 (noisy) | -0.06 / 0.08 | -3.78 / -7.04 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | today | 4.31 / 9.27 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | RFC-059 | 5.06 / 10.77 | 0.75 / 1.50 | 0.75 / 1.50 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | today, planned once | 0.97 / 2.18 |  | -3.34 / -7.09 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | A | 1.07 / 2.50 | 0.10 / 0.32 | -3.24 / -6.77 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+C | 0.97 / 2.38 | -0.01 / 0.21 | -3.35 / -6.89 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | today | 5.32 / 9.45 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | RFC-059 | 7.37 / 12.81 | 2.05 / 3.35 | 2.05 / 3.35 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | today, planned once | 1.17 / 2.26 |  | -4.15 / -7.20 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | A | 2.00 / 3.92 | 0.83 / 1.66 | -3.32 / -5.53 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | A+C | 1.51 / 3.11 | 0.34 / 0.85 | -3.81 / -6.34 | 70 | 41 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today | 4.06 / 8.31 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | RFC-059 | 4.77 / 9.54 | 0.71 / 1.23 | 0.71 / 1.23 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today, planned once | 1.04 / 2.20 |  | -3.02 / -6.11 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A | 1.05 / 2.37 | 0.01 / 0.18 | -3.01 / -5.93 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+C | 1.00 / 2.31 | -0.04 / 0.11 | -3.05 / -6.00 | 39 | 10 | 50 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today | 5.38 / 9.27 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | RFC-059 | 6.06 / 10.38 (noisy) | 0.68 / 1.10 | 0.68 / 1.10 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today, planned once | 1.17 / 2.14 |  | -4.21 / -7.13 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A | 1.16 / 2.21 | -0.00 / 0.06 | -4.22 / -7.07 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+C | 1.09 / 2.18 (noisy) | -0.07 / 0.04 | -4.28 / -7.09 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today | 4.42 / 9.10 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | RFC-059 | 5.16 / 10.29 | 0.75 / 1.19 | 0.75 / 1.19 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today, planned once | 1.00 / 2.10 |  | -3.42 / -6.99 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A | 1.00 / 2.16 | -0.00 / 0.06 | -3.42 / -6.94 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+C | 0.94 / 2.14 | -0.06 / 0.03 | -3.48 / -6.96 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today | 4.79 / 9.37 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | RFC-059 | 5.97 / 11.61 | 1.18 / 2.24 | 1.18 / 2.24 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today, planned once | 1.07 / 2.22 |  | -3.72 / -7.15 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A | 1.34 / 2.82 | 0.27 / 0.60 | -3.45 / -6.55 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+C | 1.10 / 2.40 | 0.03 / 0.18 | -3.69 / -6.97 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today | 4.72 / 9.10 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | RFC-059 | 11.22 / 20.81 | 6.50 / 11.71 | 6.50 / 11.71 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today, planned once | 1.09 / 2.13 |  | -3.63 / -6.97 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A | 3.65 / 7.03 | 2.56 / 4.90 | -1.07 / -2.07 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+C | 1.52 / 3.03 | 0.43 / 0.90 | -3.20 / -6.07 | 121 | 92 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today | 3.64 / 8.20 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | RFC-059 | 4.25 / 9.52 | 0.61 / 1.32 | 0.61 / 1.32 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today, planned once | 0.93 / 2.11 |  | -2.71 / -6.09 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A | 0.99 / 2.35 | 0.06 / 0.24 | -2.65 / -5.85 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+C | 0.88 / 2.28 | -0.06 / 0.17 | -2.76 / -5.92 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today | 6.86 / 9.76 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | RFC-059 | 8.52 / 12.31 (noisy) | 1.66 / 2.55 | 1.66 / 2.55 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today, planned once | 1.53 / 2.35 (noisy) |  | -5.33 / -7.41 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A | 1.97 / 3.06 (noisy) | 0.44 / 0.71 | -4.89 / -6.70 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+C | 1.63 / 2.63 (noisy) | 0.10 / 0.28 | -5.23 / -7.13 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today | 6.65 / 9.75 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | RFC-059 | 15.96 / 23.08 (noisy) | 9.30 / 13.34 | 9.30 / 13.34 | 149 | 125 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today, planned once | 1.47 / 2.36 (noisy) |  | -5.18 / -7.39 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A | 5.05 / 8.27 (noisy) | 3.58 / 5.91 | -1.60 / -1.48 | 156 | 127 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+C | 2.21 / 3.68 (noisy) | 0.74 / 1.32 | -4.44 / -6.07 | 156 | 127 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today | 4.40 / 8.08 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | RFC-059 | 5.19 / 9.40 | 0.79 / 1.33 | 0.79 / 1.33 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today, planned once | 1.09 / 2.08 |  | -3.30 / -5.99 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A | 1.17 / 2.27 | 0.08 / 0.18 | -3.22 / -5.81 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+C | 1.09 / 2.19 | -0.00 / 0.11 | -3.31 / -5.89 | 41 | 12 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.08 / 0.15 ms.

The limits, 0.5 ms at p50 and 1 ms at p95, are judged on "more than today", where today's check is planned as often as the row's. All checks of a cell run in turns.

A: planned once per connection, with a guard against plans made on small tables. C: the states are read by a move (case 4). Only with -every: B, the rights in a second statement, and D, the rights added up by type in SQL.

### case6-stale

| Rights table | Check | p50 / p95 ms | Pages |
|---|---|---|---|
| grown from empty, not analyzed | RFC-059 | 9.74 / 12.41 | 248 |
| grown from empty, not analyzed | A | 3.02 / 4.74 | 255 |
| grown from empty, not analyzed | A+C | 1.35 / 1.94 | 255 |
| grown from empty, not analyzed | A without the guard | 270.09 / 292.02 | 170368 |
| then vacuumed and analyzed | RFC-059 | 10.48 / 21.22 (noisy) | 114 |
| then vacuumed and analyzed | A | 3.87 / 7.18 (noisy) | 121 |
| then vacuumed and analyzed | A+C | 1.60 / 3.15 (noisy) | 121 |
| then vacuumed and analyzed | A without the guard | 3.76 / 7.12 (noisy) | 114 |

Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum.

### case6-pgbouncer

Not run.

### statistics

| Statistics target | Company with | Count, p50 / p95 ms | Buffers | Company arm, rows planned | Real rows | Off by | ANALYZE records, s | Limits of case 1 |
|---|---|---|---|---|---|---|---|---|
| 100 | 200000 | 2.29 / 4.70 | 702 | 96968 | 200895 | 2.1 | 0.5 | pass |
| 100 | 10000 | 2.62 / 5.73 (noisy) | 986 | 5254 | 9975 | 1.9 | 0.5 | pass |
| 100 | 100 | 1.73 / 3.77 | 121 | 8 | 75 | 9.4 | 0.5 | pass |
| 200 | 200000 | 2.38 / 4.84 (noisy) | 702 | 100488 | 200895 | 2.0 | 1.1 | pass |
| 200 | 10000 | 3.61 / 5.76 | 986 | 5175 | 9975 | 1.9 | 1.1 | pass |
| 200 | 100 | 1.85 / 2.52 | 121 | 7 | 75 | 10.7 | 1.1 | MISS: estimate of company |

The target of 100 is section 6 as written, the default. 200 is the candidate.
