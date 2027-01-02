**In one process: FAIL, with flagged rounds: large tenant: fewer than 28 transfers moving bytes in the median (rounds 1, 3, 4); small tenants: fewer than 28 transfers moving bytes in the median (rounds 2, 3, 4); large tenant: other containers: tick1354-pg tick1354-temporal tick1354-tpg (rounds 1, 2, 3, 4); large tenant: slow storage probe (round 4); small tenants: slow storage probe (round 1); small tenants: other containers: tick1354-pg tick1354-temporal tick1354-tpg (rounds 1, 2, 3, 4) [large tenant: p95 343.1 ms, 293.1 ms over the line, noise 1517.5 ms; small tenants: p95 997.8 ms, 947.8 ms over the line, noise 658.0 ms]. In two processes: FAIL, with flagged rounds: large tenant: fewer than 28 transfers moving bytes in the median (rounds 1, 2, 3, 4); small tenants: fewer than 28 transfers moving bytes in the median (rounds 1, 2, 3, 4); large tenant: other containers: tick1354-pg tick1354-temporal tick1354-tpg (rounds 1, 2, 3, 4); large tenant: slow storage probe (round 3); small tenants: other containers: tick1354-pg tick1354-temporal tick1354-tpg (rounds 1, 2, 3, 4) [large tenant: p95 742.9 ms, 692.9 ms over the line, noise 185.8 ms; small tenants: p95 933.1 ms, 883.1 ms over the line, noise 718.1 ms]; MB/s compared with one process: large tenant 63%, small tenants 60%.**

### Noise: today against itself

| Table | Blocks | Saves, A / B | p95 ms, A / B | Difference, ms (%) | 95% interval, ms | Failed |
|---|---|---|---|---|---|---|
| create, gaps, large tenant | 96 of 5 s | 95029 / 94260 | 26.0 / 26.8 | +0.84 (+3.2%) | -1.59 to +4.11 | 0 |
| create, gaps, small tenants | 96 of 5 s | 72952 / 75390 | 41.9 / 41.2 | -0.71 (-1.7%) | -5.36 to +4.20 | 22 |

- Flagged: create, gaps, large tenant: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: create, gaps, small tenants: other containers: tick1354-pg tick1354-temporal tick1354-tpg; failed saves

### create, gaps, large tenant

Noise of this table: 7.38 ms. In the first line, a deployment's own rounds can make it larger.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | Line: 50 ms | MB/s compared with one process |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 88988 | 21.0 | **29.8** (24.8, 28.9, 37.2, 30.7) |  | 42.3 | 0 |  |  |
| 32 transfers, one process | 4 | 7310 | 153.4 | **343.1** (373.8, 1860.6, 265.9, 312.5) | +313.33 (+1051.0%) | 4930.6 | 0 | FAIL |  |
| 32 transfers, two processes | 4 | 11140 | 71.4 | **742.9** (734.1, 650.6, 751.6, 928.6) | +713.04 (+2391.7%) | 2514.1 | 0 | FAIL | 63% |

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 243 | 10 / 26 | 1401 / 3593 | 34753 / 89812 | 48 | 154 / 386 |
| 32 transfers, two processes | 32 / 32 | 0 of 240 | 9 / 16 | 1272 / 1935 | 31430 / 48427 | 49 | 133 / 210 |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Had to wait for a connection | Requests waiting for one, on average |
|---|---|---|---|---|---|---|---|---|---|---|---|
| today | 1.98 | 0.00 | 0.00 | 0.00 | 3.21 | 0.22 | 35% | core 176 | 4.85 | core 0, core, allocator 1725 | core 0.0, core, allocator 0.0 |
| 32 transfers, one process | 3.91 | 0.00 | 0.00 | 3.17 | 1.12 | 0.63 | 57% | core 200 | 40.82 | core 3260, core, allocator 73 | core 3.1, core, allocator 0.0 |
| 32 transfers, two processes | 0.00 | 0.35 | 1.84 | 1.62 | 0.95 | 0.35 | 33% | core16 82, files 180 | 35.81 | core16 0, core16, allocator 541, files 6415, files, allocator 0 | core16 0.0, core16, allocator 0.0, files 19.2, files, allocator 0.0 |

- Flagged: 32 transfers, two processes, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 1: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 2: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, two processes, round 2: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 2: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, two processes, round 3: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 3: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 3: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 4: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 4: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, two processes, round 4: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median

### create, gaps, small tenants

Noise of this table: 6.95 ms. In the first line, a deployment's own rounds can make it larger.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | Line: 50 ms | MB/s compared with one process |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 80353 | 21.2 | **36.4** (43.1, 29.5, 40.8, 32.0) |  | 57.8 | 0 |  |  |
| 32 transfers, one process | 4 | 6381 | 153.4 | **997.8** (1043.6, 952.0, 339.8, 1170.6) | +961.36 (+2640.6%) | 4008.7 | 0 | FAIL |  |
| 32 transfers, two processes | 4 | 9098 | 80.2 | **933.1** (1127.7, 215.0, 738.6, 1600.6) | +896.73 (+2463.1%) | 3010.1 | 0 | FAIL | 60% |

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 241 | 11 / 27 | 1178 / 3288 | 29116 / 82085 | 39 | 123 / 360 |
| 32 transfers, two processes | 32 / 32 | 0 of 248 | 10 / 17 | 998 / 1633 | 24601 / 40604 | 51 | 112 / 184 |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Had to wait for a connection | Requests waiting for one, on average |
|---|---|---|---|---|---|---|---|---|---|---|---|
| today | 1.92 | 0.00 | 0.00 | 0.00 | 3.07 | 0.21 | 34% | core 159 | 5.35 | core 0, core, allocator 1655 | core 0.0, core, allocator 0.0 |
| 32 transfers, one process | 3.24 | 0.00 | 0.00 | 2.54 | 0.93 | 0.52 | 47% | core 187 | 39.98 | core 3508, core, allocator 87 | core 3.8, core, allocator 0.0 |
| 32 transfers, two processes | 0.00 | 0.36 | 1.76 | 1.60 | 0.92 | 0.33 | 32% | core16 79, files 155 | 39.57 | core16 0, core16, allocator 326, files 5219, files, allocator 0 | core16 0.0, core16, allocator 0.0, files 17.6, files, allocator 0.0 |

- Flagged: 32 transfers, two processes, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 1: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: today, round 1: slow storage probe; other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 2: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, two processes, round 2: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 2: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, two processes, round 3: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 3: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 3: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 4: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 4: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, two processes, round 4: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median

### The two sums behind a reservation, as `nava_app` with row-level security

| Sum | Group | Files in the tenant | Files in the group | Runs | p50 ms | p95 ms |
|---|---|---|---|---|---|---|
| storage | staff | 20000 | 16000 | 200 | 3.5 | 4.4 |
| storage | outside users | 20000 | 4000 | 200 | 2.6 | 2.8 |
| the day's amount | staff | 20000 | 16200 | 200 | 5.9 | 9.4 |
| the day's amount | outside users | 20000 | 4000 | 200 | 5.5 | 6.4 |
| storage | staff | 50000 | 40000 | 200 | 8.6 | 9.3 |
| storage | outside users | 50000 | 10000 | 200 | 6.4 | 6.8 |
| the day's amount | staff | 50000 | 40500 | 200 | 22.5 | 24.6 |
| the day's amount | outside users | 50000 | 10000 | 200 | 21.0 | 23.6 |
