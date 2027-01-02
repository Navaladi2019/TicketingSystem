| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 24862 | 3.8 | 10.7 | 18.6 | 1657 |06:34:41| 8.6 | NOISY |
| capped-500 | 1 team | list | 1 | 2624 | 39.1 | 88.2 | 110.4 | 175 |06:35:01| 9.8 | NOISY |
| capped-500 | 1 team | count | 1 | 2656 | 36.3 | 93.8 | 109.5 | 177 |06:35:21| 10.1 | NOISY |
| capped-500 | 5 teams | list | 1 | 1630 | 57.7 | 141.8 | 156.8 | 109 |06:35:41| 10.6 | NOISY |
| capped-500 | 5 teams | count | 1 | 2379 | 41.5 | 103.3 | 123.9 | 159 |06:36:01| 10.0 | NOISY |
| capped-500 | 20 teams | list | 1 | 1425 | 60.3 | 166.9 | 192.0 | 95 |06:36:21| 11.3 | NOISY |
| capped-500 | 20 teams | count | 1 | 1342 | 67.0 | 170.2 | 191.0 | 89 |06:36:41| 11.5 | NOISY |
| capped-500 | 1 team, reads almost nothing | list | 1 | 2184 | 40.6 | 107.7 | 128.2 | 146 |06:37:01| 11.5 | NOISY |
| capped-500 | 1 team, reads almost nothing | count | 1 | 2622 | 35.4 | 94.0 | 109.4 | 175 |06:37:21| 11.3 | NOISY |
| capped-1000 | 1 team | list | 1 | 1599 | 53.3 | 165.3 | 189.0 | 107 |06:37:41| 10.9 | NOISY |
| capped-1000 | 1 team | count | 1 | 1796 | 46.8 | 142.4 | 159.6 | 120 |06:38:01| 10.8 | NOISY |
| capped-1000 | 5 teams | list | 1 | 1372 | 59.9 | 206.1 | 232.7 | 91 |06:38:22| 10.7 | NOISY |
| capped-1000 | 5 teams | count | 1 | 1922 | 48.5 | 159.2 | 193.9 | 128 |06:38:42| 11.0 | NOISY |
| capped-1000 | 20 teams | list | 1 | 2192 | 45.2 | 113.6 | 142.7 | 146 |06:39:02| 9.3 | NOISY |
| capped-1000 | 20 teams | count | 1 | 1816 | 51.3 | 149.0 | 178.4 | 121 |06:39:22| 11.0 | NOISY |
| capped-1000 | 1 team, reads almost nothing | list | 1 | 1660 | 51.2 | 153.9 | 175.3 | 111 |06:39:42| 11.4 | NOISY |
| capped-1000 | 1 team, reads almost nothing | count | 1 | 2114 | 41.7 | 120.6 | 141.8 | 141 |06:40:02| 14.0 | NOISY |
