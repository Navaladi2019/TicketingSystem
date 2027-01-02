| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 39694 | 2.7 | 5.0 | 9.5 | 2646 |06:25:41| 8.3 | NOISY |
| capped-500 | 1 team | list | 1 | 4379 | 22.4 | 55.7 | 71.0 | 292 |06:26:01| 8.6 | NOISY |
| capped-500 | 1 team | count | 1 | 5373 | 21.0 | 33.2 | 44.5 | 358 |06:26:21| 7.5 | NOISY |
| capped-500 | 5 teams | list | 1 | 3711 | 30.2 | 49.7 | 65.5 | 247 |06:26:41| 7.5 | NOISY |
| capped-500 | 5 teams | count | 1 | 6754 | 17.5 | 23.1 | 26.4 | 450 |06:27:01| 5.0 | NOISY |
| capped-500 | 20 teams | list | 1 | 3590 | 29.2 | 58.8 | 81.6 | 239 |06:27:21| 7.9 | NOISY |
| capped-500 | 20 teams | count | 1 | 4306 | 27.0 | 37.3 | 49.9 | 287 |06:27:41| 4.2 | NOISY |
| capped-500 | 1 team, reads almost nothing | list | 1 | 4857 | 22.0 | 40.9 | 65.3 | 324 |06:28:01| 8.9 | NOISY |
| capped-500 | 1 team, reads almost nothing | count | 1 | 7439 | 15.5 | 23.4 | 31.1 | 496 |06:28:21| 5.5 | NOISY |
| capped-1000 | 1 team | list | 1 | 2960 | 37.5 | 64.9 | 109.3 | 197 |06:28:41| 7.9 | NOISY |
| capped-1000 | 1 team | count | 1 | 2591 | 37.6 | 98.6 | 127.6 | 173 |06:29:01| 9.3 | NOISY |
| capped-1000 | 5 teams | list | 1 | 2358 | 46.6 | 78.1 | 122.2 | 157 |06:29:22| 8.4 | NOISY |
| capped-1000 | 5 teams | count | 1 | 2314 | 45.6 | 91.7 | 140.4 | 154 |06:29:42| 8.9 | NOISY |
| capped-1000 | 20 teams | list | 1 | 2110 | 48.9 | 111.0 | 145.0 | 141 |06:30:02| 10.3 | NOISY |
| capped-1000 | 20 teams | count | 1 | 2076 | 42.9 | 142.6 | 173.7 | 138 |06:30:22| 10.4 | NOISY |
| capped-1000 | 1 team, reads almost nothing | list | 1 | 2296 | 40.4 | 118.3 | 142.3 | 153 |06:30:42| 10.2 | NOISY |
| capped-1000 | 1 team, reads almost nothing | count | 1 | 2307 | 39.4 | 125.6 | 143.7 | 154 |06:31:02| 11.3 | NOISY |
