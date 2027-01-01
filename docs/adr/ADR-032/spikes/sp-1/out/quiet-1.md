| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | before the cell |
|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 28137 | 3.5 | 8.7 | 14.7 | 1876 | 07:15:49 | 77% CPU, quiet: False |
| capped-500 | 1 team | count | 1 | 2518 | 39.8 | 95.0 | 115.2 | 168 | 07:17:13 | 80% CPU, quiet: False |
| capped-500 | 5 teams | count | 1 | 3569 | 31.1 | 52.2 | 66.6 | 238 | 07:18:37 | 81% CPU, quiet: False |
| capped-500 | 20 teams | count | 1 | 1230 | 71.9 | 213.3 | 242.1 | 82 | 07:20:02 | 97% CPU, quiet: False |
| capped-500 | 1 team, reads almost nothing | count | 1 | 3102 | 31.5 | 80.6 | 113.3 | 207 | 07:21:29 | 80% CPU, quiet: False |
| capped-1000 | 1 team | list | 1 | 1710 | 61.7 | 126.3 | 161.5 | 114 | 07:22:55 | 84% CPU, quiet: False |
out of time before capped-1000 3
