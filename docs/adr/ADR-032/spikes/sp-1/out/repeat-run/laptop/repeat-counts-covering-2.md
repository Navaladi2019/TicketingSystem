| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 22187 | 3.1 | 6.6 | 12.3 | 2219 | 12:30:58 | 97 | 7.9 |
| half | count | 1 team | 2448 | 31.5 | 44.0 | 54.2 | 245 | 12:31:11 | 99 | 8.2 |
| half | count | 5 teams | 2395 | 32.2 | 45.7 | 56.2 | 240 | 12:31:24 | 99 | 8.5 |
| half | count | 20 teams | 1819 | 42.5 | 57.4 | 66.5 | 182 | 12:31:37 | 99 | 8.2 |
| half | count | 1 team, reads almost nothing | 3696 | 20.8 | 28.7 | 34.0 | 370 | 12:31:50 | 99 | 8.0 |
| half | count, at most 300 | 1 team | 3669 | 20.5 | 31.4 | 41.9 | 367 | 12:32:03 | 98 | 8.0 |
| half | count, at most 300 | 5 teams | 3781 | 20.4 | 28.0 | 34.0 | 378 | 12:32:16 | 98 | 7.6 |
| half | count, at most 300 | 20 teams | 2027 | 37.4 | 55.6 | 69.7 | 203 | 12:32:29 | 100 | 7.6 |
| half | count, at most 300 | 1 team, reads almost nothing | 3791 | 20.0 | 30.6 | 36.8 | 379 | 12:32:42 | 99 | 7.1 |
| worst | control: one ticket by id | - | 22444 | 3.1 | 6.1 | 10.9 | 2244 | 12:32:55 | 97 | 7.5 |
| worst | count | 1 team | 2382 | 31.6 | 48.0 | 60.4 | 238 | 12:33:08 | 100 | 7.8 |
| worst | count | 5 teams | 2331 | 32.7 | 48.0 | 59.3 | 233 | 12:33:21 | 100 | 7.5 |
| worst | count | 20 teams | 1764 | 42.8 | 64.6 | 81.2 | 176 | 12:33:34 | 100 | 7.7 |
| worst | count | 1 team, reads almost nothing | 4036 | 18.6 | 29.2 | 35.9 | 404 | 12:33:47 | 100 | 7.4 |
| worst | count, at most 300 | 1 team | 2515 | 29.8 | 48.5 | 60.7 | 252 | 12:34:00 | 100 | 8.6 |
| worst | count, at most 300 | 5 teams | 2004 | 37.4 | 61.5 | 75.4 | 200 | 12:34:13 | 100 | 9.0 |
| worst | count, at most 300 | 20 teams | 1611 | 46.0 | 75.2 | 92.9 | 161 | 12:34:26 | 100 | 8.5 |
| worst | count, at most 300 | 1 team, reads almost nothing | 4035 | 18.7 | 28.6 | 34.3 | 404 | 12:34:39 | 100 | 8.2 |
