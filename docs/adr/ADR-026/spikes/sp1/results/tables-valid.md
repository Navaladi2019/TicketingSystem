
**Not checked against the 5% rule:** the six pairs and the table for 1 and 10 handlers ("create, gaps, large tenant, in rounds"), all from 31 December. CPU taken by the host was not logged then. In the large tenant's "no row" pair, saves fell to 62% and 53% of normal for 40 s (20:21:30 to 20:22:10 UTC); InstaBox's own record shows a steady 91% in that time. The table for 3 and 5 handlers is checked: at most 1.6%.

### create, gaps, large tenant: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 96 of 5 s | 200022 / 188585 | 14.9 / 15.8 | **+0.89 (+6.0%)** | +0.67 to +1.12 | 0 | **not resolved** |
| today / 0 handlers, no row | 96 of 5 s | 182818 / 177422 | 16.8 / 17.3 | **+0.46 (+2.7%)** | -2.09 to +2.82 | 0 | **not resolved** |
| today / today | 96 of 5 s | 194165 / 195794 | 15.6 / 15.5 | **-0.04 (-0.3%)** | -0.44 to +0.30 | 0 | (the noise) |


### create, gaps, small tenants: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 96 of 5 s | 192096 / 176200 | 15.4 / 16.8 | **+1.46 (+9.5%)** | +1.07 to +1.90 | 0 | **miss** |
| today / 0 handlers, no row | 96 of 5 s | 174805 / 175347 | 17.6 / 17.4 | **-0.25 (-1.4%)** | -1.27 to +0.36 | 0 | pass |
| today / today | 96 of 5 s | 202078 / 202440 | 14.5 / 14.5 | **-0.02 (-0.2%)** | -0.19 to +0.15 | 0 | (the noise) |


### create, gaps, large tenant, 3 and 5 handlers, in rounds

Noise of this table: 1.19 ms.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 95576 | 9.5 | **15.6** (16.8, 15.2, 14.6, 15.9) |  | 19.8 | 0 |  |  |
| 3 each | 4 | 68863 | 13.6 | **20.1** (20.4, 19.0, 19.8, 20.9) | +4.54 (+29.2%) | 23.2 | 0 | pass | **more** |
| 3 one statement (a) | 4 | 86030 | 10.7 | **17.1** (18.3, 16.1, 16.7, 17.5) | +1.58 (+10.1%) | 20.3 | 0 | pass | less |
| 5 each | 4 | 61008 | 15.4 | **22.2** (23.2, 21.6, 21.6, 22.8) | +6.68 (+43.0%) | 25.7 | 0 | pass | **more** |
| 5 one statement (a) | 4 | 82637 | 11.2 | **17.8** (19.3, 16.4, 17.8, 17.8) | +2.23 (+14.3%) | 21.1 | 0 | pass | **not resolved against 2.8 ms** |


### create, gaps, large tenant, in rounds

Noise of this table: 2.27 ms.

| State | Rounds | Saves | p50 ms | p95 ms (each round) | Added p95, ms (%) | p99 ms | Failed | 50 ms line | Added, beside 2.8 ms |
|---|---|---|---|---|---|---|---|---|---|
| today | 4 | 97568 | 9.5 | **15.3** (14.7, 17.5, 15.8, 13.7) |  | 18.4 | 0 |  |  |
| 1 each | 4 | 80744 | 11.6 | **18.4** (19.4, 18.5, 18.3, 15.7) | +3.16 (+20.7%) | 21.8 | 0 | pass | **not resolved against 2.8 ms** |
| 1 one statement (a) | 4 | 87067 | 10.6 | **16.8** (16.4, 17.4, 17.3, 16.3) | +1.58 (+10.4%) | 19.9 | 0 | pass | **not resolved against 2.8 ms** |
| 1 outbox row (b) | 4 | 91362 | 10.2 | **16.3** (15.3, 17.5, 17.2, 15.3) | +1.02 (+6.7%) | 19.6 | 0 | pass | **not resolved against 2.8 ms** |
| 10 each | 4 | 45436 | 21.0 | **28.3** (27.8, 30.4, 28.8, 25.6) | +13.04 (+85.5%) | 31.5 | 0 | pass | **more** |
| 10 one statement (a) | 4 | 78241 | 11.7 | **18.0** (18.4, 21.6, 17.3, 17.7) | +2.75 (+18.1%) | 21.0 | 0 | pass | **not resolved against 2.8 ms** |


### Cost of one save, 1 client, not timed

| Table | State | Round trips | Statements | Buffers | WAL, bytes | Executions | Outbox rows |
|---|---|---|---|---|---|---|---|
| create, gapless, large tenant | today | 4.0 | 15.0 | 301 | 9247 | 0.0 | 0.0 |
| create, gapless, large tenant | 1 each | 6.0 | 18.0 | 185 | 10736 | 1.0 | 1.0 |
| create, gapless, large tenant | 10 each | 24.0 | 36.0 | 431 | 28276 | 10.0 | 10.0 |
| create, gapless, large tenant | 1 one statement (a) | 4.0 | 17.0 | 185 | 10238 | 1.0 | 1.0 |
| create, gapless, large tenant | 10 one statement (a) | 4.0 | 17.0 | 431 | 27314 | 10.0 | 10.0 |
| create, gapless, large tenant | 1 outbox row (b) | 4.0 | 17.0 | 161 | 9021 | 0.0 | 1.0 |
| create, gapless, large tenant | 0 handlers, no row | 4.0 | 16.0 | 156 | 8237 | 0.0 | 0.0 |
| create, gapless, large tenant | 0 handlers, 10 false | 4.0 | 16.0 | 157 | 8498 | 0.0 | 0.0 |
| create, gaps, large tenant, 3 and 5 handlers | today | 4.0 | 19.0 | 149 | 8367 | 0.0 | 0.0 |
| create, gaps, large tenant, 3 and 5 handlers | 3 each | 11.0 | 26.0 | 221 | 13537 | 3.0 | 3.0 |
| create, gaps, large tenant, 3 and 5 handlers | 5 each | 15.0 | 30.0 | 266 | 17108 | 5.0 | 5.0 |
| create, gaps, large tenant, 3 and 5 handlers | 3 one statement (a) | 4.0 | 21.0 | 221 | 13468 | 3.0 | 3.0 |
| create, gaps, large tenant, 3 and 5 handlers | 5 one statement (a) | 4.0 | 21.0 | 266 | 16731 | 5.0 | 5.0 |
| create, gaps, large tenant | today | 4.0 | 19.0 | 165 | 8426 | 0.0 | 0.0 |
| create, gaps, large tenant | 1 each | 7.0 | 22.0 | 201 | 10312 | 1.0 | 1.0 |
| create, gaps, large tenant | 10 each | 25.0 | 40.0 | 476 | 27936 | 10.0 | 10.0 |
| create, gaps, large tenant | 1 one statement (a) | 4.0 | 21.0 | 201 | 10345 | 1.0 | 1.0 |
| create, gaps, large tenant | 10 one statement (a) | 4.0 | 21.0 | 476 | 26847 | 10.0 | 10.0 |
| create, gaps, large tenant | 1 outbox row (b) | 4.0 | 21.0 | 175 | 9185 | 0.0 | 1.0 |
| create, gaps, large tenant | 0 handlers, no row | 4.0 | 20.0 | 322 | 8798 | 0.0 | 0.0 |
| create, gaps, large tenant | 0 handlers, 10 false | 4.0 | 20.0 | 170 | 8408 | 0.0 | 0.0 |
| create, gaps, small tenants, 3 and 5 handlers | today | 4.0 | 19.0 | 155 | 8630 | 0.0 | 0.0 |
| create, gaps, small tenants, 3 and 5 handlers | 3 each | 11.0 | 26.0 | 261 | 14486 | 3.0 | 3.0 |
| create, gaps, small tenants, 3 and 5 handlers | 5 each | 15.0 | 30.0 | 328 | 19940 | 5.0 | 5.0 |
| create, gaps, small tenants, 3 and 5 handlers | 3 one statement (a) | 4.0 | 21.0 | 260 | 14247 | 3.0 | 3.0 |
| create, gaps, small tenants, 3 and 5 handlers | 5 one statement (a) | 4.0 | 21.0 | 327 | 18099 | 5.0 | 5.0 |
| create, gaps, small tenants | today | 4.0 | 19.0 | 155 | 8586 | 0.0 | 0.0 |
| create, gaps, small tenants | 1 each | 7.0 | 22.0 | 195 | 10018 | 1.0 | 1.0 |
| create, gaps, small tenants | 10 each | 25.0 | 40.0 | 490 | 37101 | 10.0 | 10.0 |
| create, gaps, small tenants | 1 one statement (a) | 4.0 | 21.0 | 195 | 10316 | 1.0 | 1.0 |
| create, gaps, small tenants | 10 one statement (a) | 4.0 | 21.0 | 490 | 33791 | 10.0 | 10.0 |
| create, gaps, small tenants | 0 handlers, no row | 4.0 | 20.0 | 161 | 8305 | 0.0 | 0.0 |
| create, gaps, small tenants | 0 handlers, 10 false | 4.0 | 20.0 | 161 | 8716 | 0.0 | 0.0 |

### Relay, one tenant

| Run | Rows | Started | Dead | Retried | Seconds | Rows a second |
|---|---|---|---|---|---|---|
| 1 | 10000 | 10000 | 0 | 0 | 56.107 | **178.2** |
| 2 | 10000 | 10000 | 0 | 0 | 56.724 | **176.3** |
| 3 | 10000 | 10000 | 0 | 0 | 52.769 | **189.5** |
