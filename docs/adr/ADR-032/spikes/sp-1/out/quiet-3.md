| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | before the cell |
|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 3 | 30464 | 3.4 | 7.0 | 12.2 | 2031 | 07:33:05 | 77% CPU, quiet: False |
| capped-500 | 1 team | count | 3 | 4043 | 27.7 | 46.7 | 59.4 | 270 | 07:34:30 | 72% CPU, quiet: False |
| capped-500 | 5 teams | count | 3 | 3308 | 32.7 | 60.4 | 91.2 | 221 | 07:35:54 | 84% CPU, quiet: False |
| capped-500 | 20 teams | count | 3 | 2115 | 49.4 | 109.7 | 137.2 | 141 | 07:37:18 | 62% CPU, quiet: False |
| capped-500 | 1 team, reads almost nothing | count | 3 | 3932 | 25.7 | 61.0 | 94.2 | 262 | 07:38:43 | 76% CPU, quiet: False |
| capped-1000 | 1 team | list | 3 | 1939 | 53.2 | 120.2 | 155.9 | 129 | 07:40:09 | 72% CPU, quiet: False |
out of time before capped-1000 3
