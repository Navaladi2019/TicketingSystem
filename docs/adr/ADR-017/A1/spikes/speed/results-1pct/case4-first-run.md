### case4

| What | Before, p50 / p95 ms | After, p50 / p95 ms | p50 more, ms (limit 1) | Extra statements, p50 / p95 ms | Statement WAL before, bytes | after | more | Whole call WAL before | after | Result |
|---|---|---|---|---|---|---|---|---|---|---|
| create, not stamped | 7.08 / 14.17 (noisy) | 7.26 / 13.23 (noisy) | 0.18 | 0.00 / 0.00 (noisy) | 2269 (3005) | 2269 (3005) | 0 (0.0%) | 4640 | 4640 | pass |
| create, stamped, section 6 as written | 6.45 / 9.81 | 7.19 / 10.45 | 0.75 | 0.56 / 0.98 | 2269 (2927) | 2549 (3300) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, lock and company in one round trip | 6.45 / 9.81 | 6.87 / 10.52 | 0.42 | 0.41 / 0.67 | 2269 (2927) | 2549 (3379) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, trigger keeps its plan | 9.02 / 14.44 | 9.91 / 15.68 | 0.89 | 0.75 / 1.59 | 2269 (2770) | 2549 (3297) | 280 (12.3%) | 4640 | 4976 | pass |
| create, stamped, both | 9.02 / 14.44 | 9.43 / 15.41 | 0.40 | 0.57 / 1.11 | 2269 (2770) | 2549 (3299) | 280 (12.3%) | 4640 | 4976 | pass |
| move, stamped | 9.33 / 17.31 (noisy) | 9.58 / 16.27 (noisy) | 0.25 | 0.00 / 0.00 | 1263 (1780) | 1527 (2135) | 264 (20.9%) | 3528 | 3776 | pass |
| move, stamped, C reads all states | 9.33 / 17.31 (noisy) | 10.68 / 19.38 (noisy) | 1.35 | 1.26 / 2.29 (noisy) | 1263 (1780) | 1586 (2326) | 323 (25.6%) | 3528 | 3776 | MISS: p50 |
| move, stamped, C asks for one state | 9.33 / 17.31 (noisy) | 10.14 / 18.82 (noisy) | 0.81 | 0.71 / 1.28 | 1263 (1780) | 1586 (2245) | 323 (25.6%) | 3528 | 3776 | pass |

Round trip of `SELECT 1`, p50 / p95: 0.07 / 0.16 ms.

"Before" is the database without section 6, in turns with the versions of its cell. Extra statements: the lock and the company of a stamped create, or C's read in a move; they are part of "after". C's read is that of a person in 10 groups with 20 states of 50 bytes each, planned once.

Statement WAL: median of 50 `EXPLAIN (ANALYZE, WAL)` runs of the pipeline's own statement, mean in brackets. `full_page_writes` is off, so it holds no page images. Whole call: how far the server's WAL position moved, with the audit entry, the number and the key locks. Only the statement is judged.

### case4-split

| The INSERT of a create | Planning it | Stamp's trigger | Stamp's foreign key | Other foreign keys | Rest: row and indexes |
|---|---|---|---|---|---|
| without section 6 | 0.07 / 0.12 | 0.00 / 0.00 | 0.00 / 0.00 | 0.18 / 0.34 | 0.54 / 0.90 |
| section 6 as written | 0.07 / 0.12 | 0.12 / 0.21 | 0.03 / 0.06 | 0.15 / 0.27 | 0.53 / 0.93 |
| section 6, every inner plan kept | 0.08 / 0.13 | 0.05 / 0.09 | 0.01 / 0.02 | 0.06 / 0.10 | 0.39 / 0.72 |
| without section 6, second round | 0.13 / 0.21 (noisy) | 0.00 / 0.00 | 0.00 / 0.00 | 0.33 / 0.53 (noisy) | 0.94 / 1.39 (noisy) |
| section 6, trigger keeps its plan | 0.13 / 0.19 (noisy) | 0.09 / 0.16 (noisy) | 0.05 / 0.11 (noisy) | 0.30 / 0.47 (noisy) | 0.97 / 1.39 |

Inside PostgreSQL, p50 / p95 ms, from `EXPLAIN ANALYZE` of the pipeline's own statement, rolled back. Its timing costs something itself, so read the shares. The create's extra statements are in case4.

