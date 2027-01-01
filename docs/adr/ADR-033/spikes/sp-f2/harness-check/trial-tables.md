**TRIAL on small data: it shows that the harness works. None of its times is a result.**

### Noise: today against itself

| Table | Blocks | Saves, A / B | p95 ms, A / B | Difference, ms (%) | 95% interval, ms | Failed |
|---|---|---|---|---|---|---|
| create, gaps, large tenant | 8 of 0.2 s | 154 / 174 | (trial) | | | 0 |
| create, gaps, small tenants | 8 of 0.2 s | 200 / 214 | (trial) | | | 0 |

- Flagged: create, gaps, large tenant: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: create, gaps, small tenants: other containers: tick1354-pg tick1354-temporal tick1354-tpg

### create, gaps, large tenant

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 4 | 13 / 15.5 | 182 / 324 | 524 / 975 | 0 | (trial) |
| 32 transfers, two processes | 32 / 32 | 0 of 4 | 5 / 11 | 136 / 162 | 396 / 495 | 0 | (trial) |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Waits for a connection |
|---|---|---|---|---|---|---|---|---|---|---|
| today | 0.70 | 0.00 | 0.00 | 0.00 | 1.31 | 0.09 | 14% | core 117 | 0.00 | core 0, core, allocator 0 |
| 32 transfers, one process | 2.04 | 0.00 | 0.00 | 1.67 | 1.93 | 0.58 | 41% | core 118 | 0.00 | core 565, core, allocator 0 |
| 32 transfers, two processes | 0.00 | 0.54 | 1.65 | 1.29 | 2.05 | 0.48 | 39% | core16 67, files 134 | 0.00 | core16 0, core16, allocator 0, files 602, files, allocator 0 |

- Flagged: 32 transfers, two processes, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: today, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg

### create, gaps, small tenants

Load, over all counted rounds:

| State | Transfers running at a second, least / median | Seconds with fewer than 30 | Moving bytes in the server, least / median | Files up / down | Blocks hashed / checked | Seconds without a block | MB/s up / down |
|---|---|---|---|---|---|---|---|
| 32 transfers, one process | 32 / 32 | 0 of 4 | 16 / 23.5 | 45 / 353 | 141 / 1067 | 0 | (trial) |
| 32 transfers, two processes | 32 / 32 | 0 of 4 | 15 / 21.5 | 52 / 314 | 168 / 952 | 0 | (trial) |

Machine, median of the counted rounds. CPU in cores; memory is the highest of any round:

| State | CPU core | CPU core16 | CPU files | CPU store | CPU pg | CPU driver | Whole machine busy | Peak memory, MiB | WAL flush, ms | Waits for a connection |
|---|---|---|---|---|---|---|---|---|---|---|
| today | 0.74 | 0.00 | 0.00 | 0.00 | 1.29 | 0.10 | 21% | core 132 | 0.00 | core 0, core, allocator 0 |
| 32 transfers, one process | 2.03 | 0.00 | 0.00 | 1.35 | 1.55 | 0.40 | 34% | core 148 | 0.00 | core 161, core, allocator 0 |
| 32 transfers, two processes | 0.00 | 0.58 | 1.74 | 1.16 | 1.98 | 0.40 | 36% | core16 67, files 134 | 0.00 | core16 0, core16, allocator 0, files 744, files, allocator 0 |

- Flagged: 32 transfers, two processes, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: 32 transfers, one process, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg
- Flagged: today, round 1: other containers: tick1354-pg tick1354-temporal tick1354-tpg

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
