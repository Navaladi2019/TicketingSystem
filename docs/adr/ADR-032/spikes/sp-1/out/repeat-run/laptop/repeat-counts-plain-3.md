| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 23369 | 3.2 | 5.5 | 7.8 | 2337 | 12:35:08 | 97 | 6.5 |
| half | count | 1 team | 2751 | 28.0 | 38.2 | 45.6 | 275 | 12:35:21 | 99 | 7.8 |
| half | count | 5 teams | 2717 | 28.6 | 37.2 | 43.4 | 272 | 12:35:34 | 99 | 7.7 |
| half | count | 20 teams | 1929 | 39.6 | 55.1 | 67.3 | 193 | 12:35:47 | 99 | 8.3 |
| half | count | 1 team, reads almost nothing | 3827 | 20.2 | 26.4 | 31.3 | 383 | 12:36:00 | 99 | 8.0 |
| half | count, at most 300 | 1 team | 3447 | 22.4 | 29.6 | 35.1 | 345 | 12:36:13 | 99 | 7.8 |
| half | count, at most 300 | 5 teams | 3416 | 22.6 | 30.8 | 37.3 | 342 | 12:36:26 | 99 | 7.7 |
| half | count, at most 300 | 20 teams | 1977 | 39.3 | 51.5 | 60.5 | 198 | 12:36:39 | 99 | 7.4 |
| half | count, at most 300 | 1 team, reads almost nothing | 4433 | 17.3 | 24.0 | 29.2 | 443 | 12:36:52 | 99 | 7.7 |
| worst | control: one ticket by id | - | 20639 | 3.1 | 8.7 | 15.4 | 2064 | 12:37:05 | 99 | 9.2 |
| worst | count | 1 team | 2055 | 37.3 | 52.0 | 67.2 | 206 | 12:37:18 | 100 | 8.0 |
| worst | count | 5 teams | 2461 | 32.2 | 42.4 | 48.5 | 246 | 12:37:31 | 90 | 5.7 |
| worst | count | 20 teams | 1653 | 47.2 | 61.2 | 71.0 | 165 | 12:37:44 | 98 | 7.5 |
| worst | count | 1 team, reads almost nothing | 3706 | 21.2 | 27.9 | 32.5 | 371 | 12:37:57 | 96 | 7.2 |
| worst | count, at most 300 | 1 team | 3005 | 25.9 | 35.8 | 44.6 | 300 | 12:38:10 | 87 | 5.9 |
| worst | count, at most 300 | 5 teams | 2240 | 34.1 | 46.6 | 59.8 | 224 | 12:38:23 | 99 | 8.2 |
| worst | count, at most 300 | 20 teams | 1570 | 49.0 | 67.0 | 86.1 | 157 | 12:38:36 | 99 | 8.2 |
| worst | count, at most 300 | 1 team, reads almost nothing | 2857 | 25.8 | 41.9 | 56.4 | 286 | 12:38:49 | 99 | 9.5 |
