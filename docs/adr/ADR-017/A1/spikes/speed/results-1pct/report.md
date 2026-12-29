# The 1% run, 29 December 2026

It shows that the harness works. 10,000 + 10,000 tickets, so the times are no evidence for the limits, except case 6 (README.md). Prototype `579dea43451`.

### setup

```json
{
  "seconds": {
    "copy to nava_base": 0.137494386,
    "data in nava": 8.499890786,
    "data in nava_base": 5.906887946,
    "roles and migrations": 5.122670779,
    "section 6 schema on nava": 0.068343273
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
| case1-200000 | page 1 | 3.83 / 4.92 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | page 20 | 3.71 / 4.67 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-200000 | count | 4.15 / 6.23 | 50 | capped 1000 | 640 | false | own 12 for 50; company 1000 for 1975 | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | page 1 | 4.65 / 11.53 (noisy) | 50 | 50 | 324 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case1-10000 | page 3 | 4.53 / 6.00 | 50 | 25 | 130 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-10000 | count | 2.41 / 3.89 | 50 | exact 125 | 108 | false | own 12 for 50; company 6 for 75 | records_list_requester, records_list_shared_customer_state | MISS: estimate of company |
| case1-100 | page 1 | 2.92 / 4.49 | 50 | 26 | 136 | false |  | records_list_requester, records_list_shared_customer | pass |
| case1-100 | count | 1.72 / 2.88 | 50 | exact 26 | 8 | false | own 6 for 25; company 1 for 1 | records_list_requester, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.18 / 0.40 (noisy) ms.

### case2

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case2-sort-state-desc | page 1 | 4.55 / 8.68 | 50 | 50 | 309 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-desc | count | 4.96 / 7.21 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-state-asc | page 1 | 8.27 / 15.65 | 50 | 50 | 302 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-sort-state-asc | count | 7.61 / 16.06 (noisy) | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | page 1 | 8.65 / 26.70 | 50 | 50 | 260 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-desc | count | 8.17 / 15.67 | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | page 1 | 7.82 / 14.73 | 50 | 50 | 261 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-sort-updated-asc | count | 5.23 / 7.58 (noisy) | 50 | capped 1000 | 640 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | page 1 | 8.78 / 14.37 | 50 | 50 | 334 | false |  | records_list_requester, records_list_shared_customer | pass |
| case2-state-50pct | count | 3.96 / 5.55 | 50 | exact 972 | 858 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | page 1 | 4.15 / 6.19 | 50 | 32 | 215 | true |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-1.6pct | count | 2.05 / 3.45 | 50 | exact 32 | 87 | false |  | records_list_requester, records_list_shared_customer_state | pass |
| case2-state-0.1pct | page 1 | 2.78 / 4.41 | 50 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case2-state-0.1pct | count | 1.95 / 2.76 | 50 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.15 / 0.24 ms.

### case3

| Cell | What | p50 / p95 ms | Limit | Rows or total | Buffers | Sort in a branch | Worst estimate | Indexes | Result |
|---|---|---|---|---|---|---|---|---|---|
| case3-rule-state | page 1 | 2.93 / 4.33 | 150 | 5 | 37 | true |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-state | count | 1.98 / 2.93 | 150 | exact 5 | 17 | false |  | records_list_state, records_list_shared_customer_state | pass |
| case3-rule-group | page 1 | 3.59 / 7.27 | 170 | 2 | 30 | true |  | records_list_group_state | recorded |
| case3-rule-group | count | 3.77 / 7.05 (noisy) | 170 | exact 2 | 22 | false |  | records_list_group_state | pass |

Round trip of `SELECT 1`, p50 / p95: 0.20 / 0.49 (noisy) ms.

### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 10.08 / 14.73 | 10.14 / 14.22 | 0.05 | 2269 (3005) | 2269 (3052) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped | 12.98 / 23.31 (noisy) | 16.01 / 32.07 (noisy) | 3.04 | 2269 (2927) | 2549 (3295) | 280 (12.3%) | 4640 | 4976 | MISS: p50 |
| move, stamped | 19.68 / 43.07 (noisy) | 19.68 / 45.88 (noisy) | -0.01 | 1264 (1790) | 1528 (2304) | 264 (20.9%) | 3528 | 3776 | pass |

Round trip of `SELECT 1`, p50 / p95: 0.20 / 0.38 ms.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case5

| Cell | What | Readers | Runs | p50 / p95 ms | Limit | Result |
|---|---|---|---|---|---|---|
| case5-200000 | page 1 | 20 | 1000 | 35.02 / 77.18 (noisy) | 150 | pass |
| case5-200000 | page 20 | 20 | 1000 | 33.58 / 58.67 | 150 | pass |
| case5-200000 | count | 20 | 1000 | 15.75 / 80.47 | 150 | pass |
| case5-10000 | page 1 | 20 | 1000 | 63.96 / 154.96 (noisy) | 150 | MISS |
| case5-10000 | page 3 | 20 | 1000 | 43.83 / 91.34 (noisy) | 150 | pass |
| case5-10000 | count | 20 | 1000 | 15.75 / 58.06 (noisy) | 150 | pass |
| case5-100 | page 1 | 20 | 1000 | 41.17 / 82.44 | 150 | pass |
| case5-100 | count | 20 | 1000 | 11.17 / 60.08 (noisy) | 150 | pass |

### case6

| States a right holds | When | Person | Check | p50 / p95 ms | More than today, planned alike | More than today's as it is | Pages | More pages | Page limit | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| 5 of 9 bytes | after a vacuum | company doesn't share | today | 5.55 / 8.33 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | RFC-059 | 6.42 / 9.58 | 0.87 / 1.25 | 0.87 / 1.25 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | B | 5.68 / 9.18 | 0.13 / 0.86 | 0.13 / 0.86 | 24 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | C | 6.38 / 9.45 | 0.83 / 1.12 | 0.83 / 1.12 | 24 | 0 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | company doesn't share | today, planned once | 1.28 / 2.00 |  | -4.27 / -6.33 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | company doesn't share | A | 1.27 / 2.10 | -0.01 / 0.10 | -4.28 / -6.23 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | company doesn't share | A+C | 1.19 / 2.05 | -0.09 / 0.05 | -4.36 / -6.28 | 29 | 0 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | today | 10.20 / 19.83 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | RFC-059 | 11.59 / 23.34 | 1.39 / 3.51 | 1.39 / 3.51 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | B | 12.37 / 21.53 (noisy) | 2.17 / 1.70 | 2.17 / 1.70 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | C | 11.15 / 21.71 | 0.95 / 1.89 | 0.95 / 1.89 | 27 | 3 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | no group | today, planned once | 2.06 / 4.43 |  | -8.14 / -15.40 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | no group | A | 2.17 / 4.83 | 0.11 / 0.40 | -8.03 / -14.99 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | no group | A+C | 2.12 / 4.51 | 0.07 / 0.08 | -8.08 / -15.32 | 34 | 5 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | today | 6.01 / 11.79 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | RFC-059 | 6.96 / 14.88 | 0.95 / 3.09 | 0.95 / 3.09 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | B | 7.75 / 17.47 | 1.74 / 5.68 | 1.74 / 5.68 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | C | 7.15 / 13.82 | 1.14 / 2.03 | 1.14 / 2.03 | 33 | 9 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 1 group | today, planned once | 1.38 / 2.83 |  | -4.63 / -8.96 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 1 group | A | 1.57 / 3.14 | 0.18 / 0.31 | -4.44 / -8.65 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 1 group | A+C | 1.44 / 3.08 | 0.05 / 0.24 | -4.58 / -8.72 | 40 | 11 | 50 | pass |
| 5 of 9 bytes | after a vacuum | 10 groups | today | 8.83 / 20.23 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | RFC-059 | 12.35 / 23.82 (noisy) | 3.52 / 3.58 | 3.52 / 3.58 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | B | 12.59 / 25.36 (noisy) | 3.76 / 5.13 | 3.76 / 5.13 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | C | 11.17 / 22.95 (noisy) | 2.35 / 2.71 | 2.35 / 2.71 | 63 | 39 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | today, planned once | 2.03 / 3.44 (noisy) |  | -6.79 / -16.79 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | 10 groups | A | 3.69 / 6.05 (noisy) | 1.66 / 2.61 | -5.13 / -14.18 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | 10 groups | A+C | 2.86 / 6.30 (noisy) | 0.83 / 2.86 | -5.97 / -13.94 | 70 | 41 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today | 9.36 / 20.22 |  | 0.00 / 0.00 | 24 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | RFC-059 | 11.55 / 28.74 (noisy) | 2.19 / 8.52 | 2.19 / 8.52 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | B | 12.19 / 24.74 | 2.83 / 4.52 | 2.83 / 4.52 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | C | 11.31 / 25.02 (noisy) | 1.95 / 4.80 | 1.95 / 4.80 | 32 | 8 | 50 | MISS: time |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | today, planned once | 2.28 / 3.67 |  | -7.08 / -16.55 | 29 |  |  |  |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A | 2.51 / 3.94 | 0.23 / 0.28 | -6.85 / -16.28 | 39 | 10 | 50 | pass |
| 5 of 9 bytes | after a vacuum | small tenant, 1 group | A+C | 2.43 / 5.19 (noisy) | 0.15 / 1.52 | -6.93 / -15.03 | 39 | 10 | 50 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today | 4.99 / 7.82 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | RFC-059 | 5.69 / 9.40 | 0.69 / 1.58 | 0.69 / 1.58 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | B | 5.02 / 7.39 | 0.03 / -0.43 | 0.03 / -0.43 | 24 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | C | 5.66 / 8.80 | 0.66 / 0.97 | 0.66 / 0.97 | 24 | 0 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | today, planned once | 1.19 / 1.97 |  | -3.80 / -5.85 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A | 1.12 / 1.90 | -0.07 / -0.07 | -3.87 / -5.92 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | company doesn't share | A+C | 1.10 / 1.85 | -0.10 / -0.12 | -3.90 / -5.97 | 29 | 0 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today | 4.81 / 7.17 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | RFC-059 | 5.42 / 8.44 | 0.60 / 1.26 | 0.60 / 1.26 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | B | 5.76 / 8.58 | 0.94 / 1.41 | 0.94 / 1.41 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | C | 5.40 / 7.96 | 0.58 / 0.79 | 0.58 / 0.79 | 27 | 3 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | no group | today, planned once | 1.09 / 1.85 |  | -3.72 / -5.33 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A | 1.13 / 1.88 | 0.03 / 0.03 | -3.68 / -5.30 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | no group | A+C | 1.03 / 1.81 | -0.06 / -0.03 | -3.78 / -5.36 | 34 | 5 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today | 5.92 / 19.97 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | RFC-059 | 7.51 / 18.32 (noisy) | 1.59 / -1.65 | 1.59 / -1.65 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | B | 7.84 / 20.80 (noisy) | 1.92 / 0.83 | 1.92 / 0.83 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | C | 6.97 / 16.94 (noisy) | 1.05 / -3.03 | 1.05 / -3.03 | 38 | 14 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | today, planned once | 1.34 / 3.26 (noisy) |  | -4.58 / -16.71 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A | 1.69 / 3.99 (noisy) | 0.36 / 0.73 | -4.23 / -15.98 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 1 group | A+C | 1.40 / 3.96 (noisy) | 0.06 / 0.70 | -4.52 / -16.01 | 45 | 16 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today | 5.67 / 11.10 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | RFC-059 | 14.29 / 30.60 (noisy) | 8.61 / 19.50 | 8.61 / 19.50 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | B | 13.85 / 30.17 (noisy) | 8.18 / 19.07 | 8.18 / 19.07 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | C | 7.02 / 15.45 (noisy) | 1.34 / 4.34 | 1.34 / 4.34 | 114 | 90 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | today, planned once | 1.36 / 2.71 (noisy) |  | -4.31 / -8.39 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A | 4.12 / 8.89 (noisy) | 2.76 / 6.18 | -1.55 / -2.21 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | 10 groups | A+C | 1.84 / 4.07 (noisy) | 0.48 / 1.36 | -3.83 / -7.03 | 121 | 92 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today | 4.68 / 8.40 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | RFC-059 | 5.34 / 8.92 | 0.66 / 0.52 | 0.66 / 0.52 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | B | 5.80 / 10.20 | 1.12 / 1.80 | 1.12 / 1.80 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | C | 5.30 / 8.98 | 0.62 / 0.58 | 0.62 / 0.58 | 33 | 9 | 130 | MISS: time |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | today, planned once | 1.18 / 2.26 |  | -3.50 / -6.15 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A | 1.27 / 2.23 | 0.10 / -0.03 | -3.41 / -6.18 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | after a vacuum | small tenant, 1 group | A+C | 1.21 / 2.23 | 0.04 / -0.03 | -3.46 / -6.17 | 40 | 11 | 130 | pass |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today | 8.38 / 19.65 (noisy) |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | RFC-059 | 11.00 / 21.46 (noisy) | 2.62 / 1.81 | 2.62 / 1.81 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | B | 11.26 / 22.37 (noisy) | 2.88 / 2.72 | 2.88 / 2.72 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | C | 9.68 / 18.78 (noisy) | 1.30 / -0.87 | 1.30 / -0.87 | 54 | 30 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | today, planned once | 1.80 / 3.94 (noisy) |  | -6.58 / -15.71 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A | 2.34 / 4.52 (noisy) | 0.54 / 0.58 | -6.04 / -15.13 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 1 group | A+C | 1.98 / 4.40 (noisy) | 0.18 / 0.45 | -6.40 / -15.25 | 61 | 32 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today | 5.90 / 9.78 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | RFC-059 | 14.49 / 24.95 | 8.60 / 15.17 | 8.60 / 15.17 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | B | 14.93 / 23.79 | 9.04 / 14.01 | 9.04 / 14.01 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | C | 7.70 / 12.82 | 1.80 / 3.04 | 1.80 / 3.04 | 280 | 256 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | today, planned once | 1.42 / 2.41 |  | -4.48 / -7.37 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A | 4.72 / 8.37 | 3.30 / 5.96 | -1.18 / -1.41 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | 10 groups | A+C | 2.13 / 4.11 | 0.71 / 1.70 | -3.77 / -5.67 | 287 | 258 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today | 6.81 / 11.58 |  | 0.00 / 0.00 | 24 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | RFC-059 | 7.88 / 14.36 | 1.07 / 2.78 | 1.07 / 2.78 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | B | 8.50 / 15.99 | 1.69 / 4.41 | 1.69 / 4.41 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | C | 8.37 / 17.62 | 1.56 / 6.04 | 1.56 / 6.04 | 34 | 10 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | today, planned once | 1.70 / 3.63 |  | -5.12 / -7.95 | 29 |  |  |  |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A | 1.85 / 3.76 | 0.16 / 0.14 | -4.96 / -7.82 | 41 | 12 | 130 | recorded |
| 20 of 50 bytes (the cap) | right after an edit | small tenant, 1 group | A+C | 1.72 / 3.46 | 0.02 / -0.17 | -5.09 / -8.12 | 41 | 12 | 130 | recorded |

Round trip of `SELECT 1`, p50 / p95: 0.43 / 1.16 (noisy) ms.

The limits, 0.5 ms at p50 and 1 ms at p95, are judged on "more than today", where today's check is planned as often as the row's. All checks of a cell run in turns.

A: planned once per connection, with a guard against plans made on small tables. B: the rights in a second statement, only if the company shares. C: the states are read by a move (case6-move).

### case6-move

| Move of a ticket | p50 / p95 ms |
|---|---|
| as today | 9.40 / 13.27 |
| with C's read of the states | 10.72 / 17.40 (noisy) |
| of that, the read alone | 1.26 / 2.05 (noisy) |

Recorded: RFC-059 has no limit for it. 10 groups, 20 states of 50 bytes each, all different.

### case6-stale

| Rights table | Check | p50 / p95 ms | Pages |
|---|---|---|---|
| grown from empty, not analyzed | RFC-059 | 16.40 / 39.34 (noisy) | 248 |
| grown from empty, not analyzed | B | 15.75 / 36.92 (noisy) | 248 |
| grown from empty, not analyzed | C | 7.90 / 20.91 (noisy) | 248 |
| grown from empty, not analyzed | A | 5.46 / 11.18 (noisy) | 255 |
| grown from empty, not analyzed | A+C | 2.84 / 5.59 (noisy) | 255 |
| grown from empty, not analyzed | A without the guard | 445.76 / 820.77 (noisy) | 170368 |
| then vacuumed and analyzed | RFC-059 | 31.67 / 67.07 | 114 |
| then vacuumed and analyzed | B | 31.26 / 66.20 | 114 |
| then vacuumed and analyzed | C | 15.79 / 25.85 | 114 |
| then vacuumed and analyzed | A | 9.98 / 17.69 | 121 |
| then vacuumed and analyzed | A+C | 4.24 / 13.37 | 121 |
| then vacuumed and analyzed | A without the guard | 9.17 / 34.59 (noisy) | 114 |

Recorded. A person in 10 groups at the cap. The connection first ran each check 10 times while the table was empty. Autovacuum is off here, so the first half lasts; with section 6's settings it ends at the next autovacuum.

### statistics

| Statistics target | Company with | Count, p50 / p95 ms | Buffers | Company arm, rows planned | Real rows | Off by | ANALYZE records, s | Limits of case 1 |
|---|---|---|---|---|---|---|---|---|
| 100 | 200000 | 7.10 / 9.76 | 640 | 1022 | 1975 | 1.9 | 0.7 | pass |
| 100 | 10000 | 3.97 / 5.88 | 108 | 7 | 75 | 10.7 | 0.7 | MISS: estimate of company |
| 100 | 100 | 7.07 / 15.24 | 8 | 1 | 1 | 1.0 | 0.7 | pass |
| 200 | 200000 | 4.48 / 6.55 | 640 | 1022 | 1975 | 1.9 | 0.4 | pass |
| 200 | 10000 | 2.87 / 6.25 | 108 | 51 | 75 | 1.5 | 0.4 | pass |
| 200 | 100 | 2.47 / 4.72 | 8 | 1 | 1 | 1.0 | 0.4 | pass |

The target of 100 is section 6 as written, the default. 200 is the candidate.
