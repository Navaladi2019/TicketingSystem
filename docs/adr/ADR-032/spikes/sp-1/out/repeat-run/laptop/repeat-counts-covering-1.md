| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 27470 | 2.7 | 4.5 | 6.0 | 2747 | 12:22:19 | 98 | 7.5 |
| half | count | 1 team | 2852 | 27.2 | 35.7 | 41.0 | 285 | 12:22:32 | 99 | 7.6 |
| half | count | 5 teams | 2736 | 28.3 | 37.4 | 45.2 | 274 | 12:22:45 | 99 | 7.5 |
| half | count | 20 teams | 2043 | 37.5 | 51.3 | 62.8 | 204 | 12:22:58 | 99 | 7.4 |
| half | count | 1 team, reads almost nothing | 3825 | 20.0 | 27.6 | 34.1 | 382 | 12:23:12 | 99 | 8.2 |
| half | count, at most 300 | 1 team | 3012 | 24.4 | 41.2 | 51.7 | 301 | 12:23:25 | 99 | 9.3 |
| half | count, at most 300 | 5 teams | 3648 | 21.2 | 28.5 | 33.6 | 365 | 12:23:38 | 99 | 7.9 |
| half | count, at most 300 | 20 teams | 2285 | 33.4 | 46.8 | 56.3 | 228 | 12:23:51 | 98 | 8.4 |
| half | count, at most 300 | 1 team, reads almost nothing | 4482 | 16.9 | 24.8 | 29.9 | 448 | 12:24:04 | 98 | 8.3 |
| worst | control: one ticket by id | - | 28860 | 2.6 | 4.3 | 6.5 | 2886 | 12:24:17 | 95 | 7.9 |
| worst | count | 1 team | 2836 | 27.2 | 37.1 | 44.5 | 284 | 12:24:30 | 99 | 8.2 |
| worst | count | 5 teams | 2268 | 32.3 | 55.4 | 65.8 | 227 | 12:24:43 | 98 | 9.2 |
| worst | count | 20 teams | 1684 | 43.8 | 78.5 | 102.5 | 168 | 12:24:56 | 97 | 9.2 |
| worst | count | 1 team, reads almost nothing | 3518 | 20.6 | 41.2 | 52.1 | 352 | 12:25:09 | 97 | 9.4 |
| worst | count, at most 300 | 1 team | 2231 | 35.6 | 54.3 | 62.7 | 223 | 12:25:22 | 98 | 9.7 |
| worst | count, at most 300 | 5 teams | 3151 | 25.1 | 34.2 | 40.3 | 315 | 12:25:35 | 96 | 7.8 |
| worst | count, at most 300 | 20 teams | 2207 | 35.1 | 47.5 | 59.1 | 221 | 12:25:48 | 99 | 8.4 |
| worst | count, at most 300 | 1 team, reads almost nothing | 5795 | 13.2 | 19.8 | 24.5 | 580 | 12:26:01 | 77 | 8.2 |
