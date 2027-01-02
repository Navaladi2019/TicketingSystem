| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 26615 | 2.9 | 4.4 | 5.6 | 2662 | 12:18:09 | 96 | 7.5 |
| half | count | 1 team | 2742 | 28.4 | 36.6 | 44.6 | 274 | 12:18:22 | 99 | 7.6 |
| half | count | 5 teams | 2805 | 27.8 | 35.7 | 41.3 | 280 | 12:18:35 | 99 | 7.8 |
| half | count | 20 teams | 1906 | 40.0 | 55.3 | 69.4 | 191 | 12:18:48 | 98 | 7.8 |
| half | count | 1 team, reads almost nothing | 3795 | 20.3 | 27.5 | 33.1 | 380 | 12:19:01 | 98 | 7.9 |
| half | count, at most 300 | 1 team | 3630 | 20.9 | 30.4 | 39.1 | 363 | 12:19:14 | 99 | 8.0 |
| half | count, at most 300 | 5 teams | 3543 | 21.3 | 31.8 | 41.7 | 354 | 12:19:27 | 98 | 8.0 |
| half | count, at most 300 | 20 teams | 2146 | 36.0 | 47.6 | 55.8 | 215 | 12:19:40 | 99 | 8.0 |
| half | count, at most 300 | 1 team, reads almost nothing | 4474 | 17.2 | 23.9 | 28.6 | 447 | 12:19:53 | 99 | 7.7 |
| worst | control: one ticket by id | - | 27920 | 2.6 | 4.5 | 9.0 | 2792 | 12:20:06 | 98 | 8.1 |
| worst | count | 1 team | 2285 | 34.0 | 43.9 | 51.9 | 228 | 12:20:19 | 99 | 8.2 |
| worst | count | 5 teams | 2318 | 33.6 | 42.2 | 49.4 | 232 | 12:20:32 | 99 | 8.2 |
| worst | count | 20 teams | 1773 | 44.0 | 55.3 | 63.3 | 177 | 12:20:45 | 99 | 8.1 |
| worst | count | 1 team, reads almost nothing | 3388 | 22.8 | 30.3 | 35.9 | 339 | 12:20:58 | 99 | 8.4 |
| worst | count, at most 300 | 1 team | 2537 | 30.5 | 39.7 | 47.5 | 254 | 12:21:11 | 99 | 8.4 |
| worst | count, at most 300 | 5 teams | 2594 | 30.1 | 38.5 | 45.3 | 259 | 12:21:24 | 99 | 8.2 |
| worst | count, at most 300 | 20 teams | 1802 | 43.2 | 55.3 | 66.6 | 180 | 12:21:37 | 99 | 8.3 |
| worst | count, at most 300 | 1 team, reads almost nothing | 3454 | 22.3 | 29.6 | 37.0 | 345 | 12:21:50 | 99 | 8.1 |
