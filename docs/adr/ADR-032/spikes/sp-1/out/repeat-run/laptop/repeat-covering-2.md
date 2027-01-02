| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 25474 | 2.9 | 5.1 | 7.9 | 2547 | 12:05:47 | ? | ? |
| half | count | 1 team | 3183 | 24.4 | 33.3 | 39.1 | 318 | 12:06:00 | 98 | 7.2 |
| half | count | 5 teams | 3312 | 23.2 | 32.7 | 40.5 | 331 | 12:06:13 | 93 | 6.1 |
| half | count | 20 teams | 2458 | 31.4 | 43.6 | 52.5 | 246 | 12:06:27 | 92 | 5.8 |
| half | count | 1 team, reads almost nothing | 3602 | 21.2 | 31.2 | 39.0 | 360 | 12:06:40 | 99 | 7.9 |
| half | list | 1 team | 2221 | 34.6 | 49.3 | 62.6 | 222 | 12:06:53 | 99 | 7.8 |
| half | list | 5 teams | 2064 | 36.9 | 53.7 | 70.9 | 206 | 12:07:06 | 98 | 7.9 |
| half | list | 20 teams | 1884 | 39.8 | 62.0 | 88.7 | 188 | 12:07:19 | 99 | 8.0 |
| half | list | 1 team, reads almost nothing | 2607 | 26.2 | 55.9 | 77.0 | 261 | 12:07:32 | 99 | 8.3 |
| half | my teams | 1 team | 2512 | 29.9 | 47.3 | 63.4 | 251 | 12:07:45 | 99 | 8.1 |
| half | my teams | 5 teams | 2248 | 32.0 | 58.1 | 84.8 | 225 | 12:07:58 | 99 | 8.3 |
| half | my teams | 20 teams | 1942 | 36.0 | 77.5 | 107.2 | 194 | 12:08:11 | 99 | 9.0 |
| half | my teams | 1 team, reads almost nothing | 3359 | 20.7 | 40.9 | 54.6 | 336 | 12:08:24 | 98 | 8.2 |
| half | least busy of 50 | - | 10606 | 5.8 | 16.5 | 26.0 | 1061 | 12:08:37 | 95 | 8.7 |
| half | least busy of 500 | - | 4154 | 17.7 | 29.8 | 40.9 | 415 | 12:08:50 | 98 | 8.0 |
| worst | control: one ticket by id | - | 29006 | 2.4 | 4.6 | 9.7 | 2901 | 12:09:03 | 95 | 7.5 |
| worst | count | 1 team | 1982 | 32.1 | 86.4 | 114.0 | 198 | 12:09:16 | 99 | 8.6 |
| worst | count | 5 teams | 2470 | 28.7 | 54.1 | 79.3 | 247 | 12:09:29 | 99 | 7.9 |
| worst | count | 20 teams | 2085 | 35.3 | 56.5 | 77.6 | 208 | 12:09:42 | 100 | 7.8 |
| worst | count | 1 team, reads almost nothing | 4991 | 14.8 | 23.6 | 34.6 | 499 | 12:09:55 | 99 | 7.2 |
| worst | list | 1 team | 2242 | 31.4 | 61.7 | 103.0 | 224 | 12:10:08 | 99 | 8.4 |
| worst | list | 5 teams | 2285 | 32.6 | 49.8 | 77.3 | 228 | 12:10:21 | 99 | 7.8 |
| worst | list | 20 teams | 2152 | 35.6 | 49.4 | 61.0 | 215 | 12:10:34 | 99 | 7.3 |
| worst | list | 1 team, reads almost nothing | 4600 | 16.6 | 23.0 | 28.2 | 460 | 12:10:47 | 99 | 7.2 |
| worst | least busy of 50 | - | 8152 | 8.9 | 15.9 | 23.5 | 815 | 12:11:00 | 99 | 7.5 |
| worst | least busy of 500 | - | 3156 | 24.1 | 35.5 | 43.2 | 316 | 12:11:13 | 100 | 8.2 |
