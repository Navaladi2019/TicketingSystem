| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | before the cell |
|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 2 | 19499 | 4.6 | 15.0 | 24.9 | 1300 | 07:24:22 | 82% CPU, quiet: False |
| capped-500 | 1 team | count | 2 | 3160 | 33.4 | 71.2 | 103.4 | 211 | 07:25:47 | 91% CPU, quiet: False |
| capped-500 | 5 teams | count | 2 | 3221 | 34.2 | 58.4 | 81.7 | 215 | 07:27:11 | 69% CPU, quiet: False |
| capped-500 | 20 teams | count | 2 | 1948 | 54.7 | 111.4 | 141.4 | 130 | 07:28:35 | 69% CPU, quiet: False |
| capped-500 | 1 team, reads almost nothing | count | 2 | 1668 | 54.9 | 138.3 | 161.4 | 111 | 07:30:04 | 100% CPU, quiet: False |
| capped-1000 | 1 team | list | 2 | 1281 | 71.8 | 173.0 | 190.6 | 85 | 07:31:29 | 100% CPU, quiet: False |
out of time before capped-1000 3
