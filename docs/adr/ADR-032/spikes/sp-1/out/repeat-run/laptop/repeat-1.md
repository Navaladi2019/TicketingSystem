| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 27362 | 2.7 | 4.5 | 8.3 | 2736 | 11:46:56 | 96 | 6.8 |
| half | count | 1 team | 2701 | 28.3 | 40.1 | 47.7 | 270 | 11:47:09 | 100 | 7.2 |
| half | count | 5 teams | 2872 | 26.9 | 36.1 | 42.2 | 287 | 11:47:22 | 99 | 7.2 |
| half | count | 20 teams | 1893 | 40.6 | 54.9 | 67.9 | 189 | 11:47:35 | 99 | 7.2 |
| half | count | 1 team, reads almost nothing | 3580 | 19.3 | 39.1 | 56.5 | 358 | 11:47:48 | 98 | 7.3 |
| half | list | 1 team | 2521 | 29.8 | 45.4 | 57.4 | 252 | 11:48:01 | 98 | 7.6 |
| half | list | 5 teams | 2059 | 34.8 | 63.1 | 88.1 | 206 | 11:48:14 | 98 | 7.6 |
| half | list | 20 teams | 1742 | 41.6 | 69.9 | 101.9 | 174 | 11:48:27 | 98 | 7.7 |
| half | list | 1 team, reads almost nothing | 2596 | 27.8 | 49.4 | 68.3 | 260 | 11:48:41 | 100 | 8.0 |
| half | my teams | 1 team | 2660 | 27.1 | 48.6 | 64.3 | 266 | 11:48:54 | 99 | 7.7 |
| half | my teams | 5 teams | 2279 | 33.1 | 50.3 | 64.6 | 228 | 11:49:07 | 99 | 7.0 |
| half | my teams | 20 teams | 2210 | 34.0 | 51.9 | 64.9 | 221 | 11:49:20 | 99 | 7.8 |
| half | my teams | 1 team, reads almost nothing | 3160 | 23.7 | 36.6 | 45.8 | 316 | 11:49:33 | 100 | 6.8 |
| half | least busy of 50 | - | 12532 | 5.8 | 9.7 | 14.0 | 1253 | 11:49:46 | 98 | 6.9 |
| half | least busy of 500 | - | 4175 | 17.7 | 28.8 | 38.7 | 418 | 11:49:59 | 98 | 7.0 |
| worst | control: one ticket by id | - | 24267 | 2.6 | 8.2 | 13.6 | 2427 | 11:50:12 | 95 | 7.7 |
| worst | count | 1 team | 2244 | 33.2 | 52.6 | 66.6 | 224 | 11:50:25 | 98 | 7.6 |
| worst | count | 5 teams | 2047 | 37.1 | 53.0 | 67.1 | 205 | 11:50:38 | 99 | 7.1 |
| worst | count | 20 teams | 1651 | 46.1 | 65.1 | 83.7 | 165 | 11:50:51 | 99 | 7.2 |
| worst | count | 1 team, reads almost nothing | 3237 | 22.2 | 38.6 | 50.9 | 324 | 11:51:04 | 99 | 7.6 |
| worst | list | 1 team | 1709 | 43.1 | 71.7 | 95.6 | 171 | 11:51:17 | 100 | 7.4 |
| worst | list | 5 teams | 1637 | 47.0 | 63.1 | 78.6 | 164 | 11:51:30 | 100 | 7.3 |
| worst | list | 20 teams | 1578 | 48.7 | 66.0 | 79.2 | 158 | 11:51:43 | 99 | 7.3 |
| worst | list | 1 team, reads almost nothing | 2798 | 27.1 | 38.9 | 46.5 | 280 | 11:51:56 | 100 | 7.1 |
| worst | least busy of 50 | - | 9192 | 8.1 | 13.3 | 18.1 | 919 | 11:52:09 | 98 | 7.5 |
| worst | least busy of 500 | - | 3588 | 21.2 | 30.7 | 37.9 | 359 | 11:52:22 | 99 | 7.9 |
