| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 22130 | 3.3 | 15.7 | 37.2 | 1475 |06:43:44| 10.7 | NOISY |
| capped-500 | 1 team | list | 1 | 2408 | 36.9 | 109.2 | 129.9 | 161 |06:44:04| 10.6 | NOISY |
| capped-500 | 1 team | count | 1 | 2630 | 34.3 | 101.4 | 126.9 | 175 |06:44:24| 8.5 | NOISY |
| capped-500 | 5 teams | list | 1 | 1949 | 44.4 | 149.5 | 180.9 | 130 |06:44:44| 8.5 | NOISY |
| capped-500 | 5 teams | count | 1 | 2276 | 39.8 | 119.5 | 145.3 | 152 |06:45:04| 8.3 | NOISY |
| capped-500 | 20 teams | list | 1 | 2221 | 46.9 | 103.0 | 129.9 | 148 |06:45:24| 8.9 | NOISY |
| capped-500 | 20 teams | count | 1 | 1997 | 48.8 | 127.4 | 152.6 | 133 |06:45:44| 9.5 | NOISY |
| capped-500 | 1 team, reads almost nothing | list | 1 | 3233 | 28.6 | 84.3 | 102.2 | 216 |06:46:04| 8.9 | NOISY |
| capped-500 | 1 team, reads almost nothing | count | 1 | 2429 | 36.4 | 101.1 | 120.5 | 162 |06:46:25| 10.5 | NOISY |
| capped-1000 | 1 team | list | 1 | 1402 | 58.0 | 194.9 | 216.4 | 93 |06:46:45| 10.4 | NOISY |
| capped-1000 | 1 team | count | 1 | 1729 | 47.2 | 146.5 | 166.0 | 115 |06:47:05| 10.2 | NOISY |
| capped-1000 | 5 teams | list | 1 | 1601 | 58.8 | 176.7 | 211.4 | 107 |06:47:25| 10.1 | NOISY |
| capped-1000 | 5 teams | count | 1 | 1849 | 52.9 | 142.8 | 188.8 | 123 |06:47:45| 9.0 | NOISY |
| capped-1000 | 20 teams | list | 1 | 1910 | 51.0 | 130.0 | 171.3 | 127 |06:48:05| 9.6 | NOISY |
| capped-1000 | 20 teams | count | 1 | 2096 | 46.4 | 128.3 | 166.0 | 140 |06:48:25| 9.8 | NOISY |
| capped-1000 | 1 team, reads almost nothing | list | 1 | 1677 | 50.1 | 156.2 | 175.5 | 112 |06:48:45| 10.8 | NOISY |
| capped-1000 | 1 team, reads almost nothing | count | 1 | 2222 | 37.3 | 126.7 | 141.4 | 148 |06:49:05| 11.1 | NOISY |
