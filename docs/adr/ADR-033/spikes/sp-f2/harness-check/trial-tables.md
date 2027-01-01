**TRIAL on small data: it shows that the harness works. None of its times is a result.**

### Noise: today against itself

| Table | Blocks | Saves, A / B | p95 ms, A / B | Difference, ms (%) | 95% interval, ms | Failed |
|---|---|---|---|---|---|---|
| create, gaps, large tenant | 8 of 0.2 s | 59 / 63 | (trial) | | | 0 |
| create, gaps, small tenants | 8 of 0.2 s | 91 / 101 | (trial) | | | 0 |

- Flagged: create, gaps, large tenant: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: create, gaps, small tenants: other containers: nava-iso-pg-1616050206 nava-iso-pgb-1616050206 secrev-s39-ai-16155 secrev-s39-db-16158 secrev-s39-dec-16156 tick1354-pg tick1354-temporal tick1354-tpg

### create, gaps, large tenant

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 4 | 9 / 16 | 83 / 146 | 235 / 436 | 0 | (trial) |
| 32 transfers, two processes | 32 / 32 | 0 of 4 | 11 / 12 | 64 / 84 | 189 / 258 | 0 | (trial) |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Had to wait for a connection | Requests waiting for one, on average |
|---|---|---|---|---|---|---|---|---|---|---|---|
| today | 0.76 | 0.00 | 0.00 | 0.00 | 1.33 | 0.09 | 14% | core 103 | 0.00 | core 0, core, allocator 0 | core 0.0, core, allocator 0.0 |
| 32 transfers, one process | 2.19 | 0.00 | 0.00 | 2.01 | 1.76 | 0.54 | 41% | core 126 | 0.00 | core 198, core, allocator 0 | core 1.8, core, allocator 0.0 |
| 32 transfers, two processes | 0.00 | 0.49 | 2.07 | 1.88 | 2.07 | 0.49 | 42% | core16 67, files 123 | 0.00 | core16 0, core16, allocator 0, files 300, files, allocator 0 | core16 0.0, core16, allocator 0.0, files 25.0, files, allocator 0.0 |

- Flagged: 32 transfers, two processes, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg

### create, gaps, small tenants

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 4 | 11 / 12.5 | 76 / 130 | 212 / 394 | 0 | (trial) |
| 32 transfers, two processes | 32 / 32 | 0 of 4 | 9 / 10 | 80 / 99 | 218 / 293 | 0 | (trial) |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Had to wait for a connection | Requests waiting for one, on average |
|---|---|---|---|---|---|---|---|---|---|---|---|
| today | 0.62 | 0.00 | 0.00 | 0.00 | 1.59 | 0.08 | 29% | core 113 | 0.00 | core 0, core, allocator 0 | core 0.0, core, allocator 0.0 |
| 32 transfers, one process | 2.20 | 0.00 | 0.00 | 1.65 | 1.52 | 0.54 | 55% | core 140 | 0.00 | core 233, core, allocator 0 | core 2.1, core, allocator 0.0 |
| 32 transfers, two processes | 0.00 | 0.50 | 1.62 | 1.36 | 2.06 | 0.44 | 59% | core16 68, files 138 | 0.00 | core16 0, core16, allocator 0, files 347, files, allocator 0 | core16 0.0, core16, allocator 0.0, files 24.4, files, allocator 0.0 |

- Flagged: 32 transfers, two processes, round 1: other containers: nava-iso-pg-1616050206 nava-iso-pgb-1616050206 secrev-s39-ai-16155 secrev-s39-db-16158 secrev-s39-dec-16156 tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: 32 transfers, one process, round 1: other containers: nava-iso-pg-1616050206 nava-iso-pgb-1616050206 secrev-s39-ai-16155 secrev-s39-db-16158 secrev-s39-dec-16156 tick1354-pg tick1354-temporal tick1354-tpg; fewer than 28 transfers moving bytes in the median
- Flagged: today, round 1: other containers: nava-iso-pg-1616050206 nava-iso-pgb-1616050206 secrev-s39-ai-16155 secrev-s39-db-16158 secrev-s39-dec-16156 tick1354-pg tick1354-temporal tick1354-tpg

### The two sums behind a reservation, as `nava_app` with row-level security

| Sum | Group | Files in the tenant | Files in the group | Runs | p50 ms | p95 ms |
|---|---|---|---|---|---|---|
| storage | staff | 200 | 160 | 5 | (trial) |  |
| storage | outside users | 200 | 40 | 5 | (trial) |  |
| the day's amount | staff | 200 | 162 | 5 | (trial) |  |
| the day's amount | outside users | 200 | 40 | 5 | (trial) |  |
| storage | staff | 500 | 400 | 5 | (trial) |  |
| storage | outside users | 500 | 100 | 5 | (trial) |  |
| the day's amount | staff | 500 | 405 | 5 | (trial) |  |
| the day's amount | outside users | 500 | 100 | 5 | (trial) |  |
