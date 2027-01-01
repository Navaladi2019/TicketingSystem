**LIMITED: none of these tables is a result.** In each, the host took more than 5% of the CPU in at least one counted round or 20 s group. See ../README.md.

# Repeat of 1 January 2027, 00:56 to 01:24 UTC, first program
### create, gaps, small tenants, 3 and 5 handlers, in rounds

Noise of this table: 3.43 ms.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 94874 | 9.5 | **15.7** (19.2, 16.3, 14.8, 15.2) |  | 19.0 | 0 |  |  |
| 3 each | 4 | 67781 | 13.3 | **20.7** (20.0, 21.3, 21.7, 19.8) | +4.93 (+31.4%) | 24.3 | 0 | pass | **not resolved against 2.8 ms** |
| 3 one statement (a) | 4 | 85316 | 10.8 | **17.3** (18.3, 16.9, 16.6, 17.7) | +1.60 (+10.2%) | 20.5 | 0 | pass | **not resolved against 2.8 ms** |
| 5 each | 4 | 58282 | 15.8 | **23.0** (22.5, 21.7, 27.2, 23.5) | +7.31 (+46.5%) | 26.4 | 0 | pass | **more** |
| 5 one statement (a) | 4 | 78903 | 11.3 | **19.4** (18.3, 21.2, 20.4, 18.0) | +3.66 (+23.3%) | 23.9 | 0 | pass | **not resolved against 2.8 ms** |


### create, gaps, small tenants, in rounds

Noise of this table: 1.54 ms.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 91473 | 10.0 | **16.5** (15.0, 16.3, 16.8, 18.1) |  | 20.0 | 0 |  |  |
| 1 each | 4 | 74013 | 11.8 | **19.7** (20.4, 18.2, 18.9, 21.6) | +3.13 (+19.0%) | 34.3 | 0 | pass | **not resolved against 2.8 ms** |
| 1 one statement (a) | 4 | 79604 | 11.6 | **18.7** (18.6, 18.5, 18.9, 18.9) | +2.21 (+13.4%) | 22.3 | 0 | pass | **not resolved against 2.8 ms** |
| 10 each | 4 | 43604 | 21.3 | **29.4** (29.0, 29.3, 29.6, 31.7) | +12.91 (+78.1%) | 33.2 | 0 | pass | **more** |
| 10 one statement (a) | 4 | 73829 | 12.3 | **19.6** (19.6, 19.7, 18.7, 23.4) | +3.12 (+18.8%) | 23.4 | 0 | pass | **not resolved against 2.8 ms** |


# Last part, 1 January 2027, 04:49 to 05:44 UTC, program with the cheaper match

### create, gaps, large tenant: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 96 of 5 s | 170922 / 161994 | 17.6 / 18.4 | **+0.81 (+4.6%)** | +0.12 to +1.30 | 0 | **not resolved** |
| today / today | 96 of 5 s | 189941 / 185202 | 16.2 / 16.9 | **+0.71 (+4.4%)** | +0.20 to +1.44 | 0 | (the noise) |


### create, gaps, small tenants: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 96 of 5 s | 177839 / 170645 | 17.0 / 17.8 | **+0.79 (+4.6%)** | +0.02 to +1.44 | 0 | **not resolved** |
| today / today | 96 of 5 s | 183464 / 183834 | 16.2 / 16.2 | **+0.02 (+0.1%)** | -0.18 to +0.17 | 0 | (the noise) |


### create, gapless, large tenant, in rounds

**Flag: slow day.** "Today" is 175.3 ms, so handlers may add at most 2.8 ms. Closer to that than the noise is not resolved.

Noise of this table: 18.54 ms.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 16924 | 73.2 | **175.3** (177.8, 173.8, 176.8, 156.8) |  | 207.1 | 0 |  |  |
| 0 handlers, 10 false | 4 | 16709 | 52.6 | **176.6** (175.6, 120.7, 182.5, 177.7) | +1.36 (+0.8%) | 206.6 | 0 |  | **not resolved against 2.8 ms** |
| 0 handlers, no row | 4 | 16946 | 47.9 | **148.2** (180.4, 117.1, 119.4, 177.0) | -27.10 (-15.5%) | 206.5 | 0 |  | less |
| 1 each | 4 | 12901 | 78.8 | **204.0** (202.3, 200.3, 210.5, 205.7) | +28.72 (+16.4%) | 315.8 | 0 |  | **more** |
| 1 one statement (a) | 4 | 15096 | 76.3 | **186.6** (189.0, 184.2, 192.5, 184.1) | +11.32 (+6.5%) | 251.9 | 0 |  | **not resolved against 2.8 ms** |
| 1 outbox row (b) | 4 | 15967 | 75.2 | **182.6** (182.2, 176.1, 185.6, 182.9) | +7.28 (+4.2%) | 218.6 | 0 |  | **not resolved against 2.8 ms** |
| 10 each | 4 | 6412 | 97.5 | **486.5** (491.8, 488.6, 484.4, 474.4) | +311.25 (+177.6%) | 709.8 | 0 |  | **more** |
| 10 one statement (a) | 4 | 13542 | 76.5 | **198.5** (196.9, 200.2, 203.2, 194.4) | +23.24 (+13.3%) | 302.7 | 0 |  | **more** |

