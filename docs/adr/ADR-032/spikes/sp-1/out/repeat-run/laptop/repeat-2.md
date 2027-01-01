| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 28715 | 2.6 | 4.0 | 5.5 | 2872 | 11:59:52 | 96 | 6.7 |
| half | count | 1 team | 3051 | 25.0 | 34.6 | 44.8 | 305 | 12:00:05 | 99 | 7.3 |
| half | count | 5 teams | 2968 | 25.9 | 35.3 | 41.9 | 297 | 12:00:18 | 99 | 7.5 |
| half | count | 20 teams | 2024 | 37.3 | 54.9 | 71.4 | 202 | 12:00:31 | 99 | 7.5 |
| half | count | 1 team, reads almost nothing | 4018 | 19.0 | 26.6 | 34.6 | 402 | 12:00:44 | 99 | 7.1 |
| half | list | 1 team | 2580 | 29.8 | 40.0 | 51.1 | 258 | 12:00:57 | 99 | 7.1 |
| half | list | 5 teams | 2094 | 36.4 | 52.2 | 68.8 | 209 | 12:01:11 | 99 | 7.6 |
| half | list | 20 teams | 1914 | 40.2 | 55.6 | 67.5 | 191 | 12:01:24 | 99 | 7.5 |
| half | list | 1 team, reads almost nothing | 3529 | 21.7 | 30.2 | 37.7 | 353 | 12:01:37 | 99 | 7.5 |
| half | my teams | 1 team | 3075 | 25.0 | 34.2 | 41.0 | 308 | 12:01:50 | 99 | 7.3 |
| half | my teams | 5 teams | 2511 | 30.7 | 40.8 | 48.1 | 251 | 12:02:03 | 99 | 7.4 |
| half | my teams | 20 teams | 2239 | 34.2 | 48.1 | 58.7 | 224 | 12:02:16 | 99 | 7.4 |
| half | my teams | 1 team, reads almost nothing | 3584 | 21.5 | 28.8 | 35.7 | 358 | 12:02:29 | 99 | 7.0 |
| half | least busy of 50 | - | 13379 | 5.7 | 8.6 | 11.0 | 1338 | 12:02:42 | 98 | 7.2 |
| half | least busy of 500 | - | 4409 | 17.1 | 25.2 | 32.9 | 441 | 12:02:55 | 99 | 7.1 |
| worst | control: one ticket by id | - | 29457 | 2.6 | 4.0 | 5.3 | 2946 | 12:03:08 | 97 | 7.5 |
| worst | count | 1 team | 2245 | 34.3 | 46.6 | 55.4 | 224 | 12:03:21 | 99 | 7.4 |
| worst | count | 5 teams | 2082 | 37.0 | 50.2 | 60.6 | 208 | 12:03:34 | 99 | 7.2 |
| worst | count | 20 teams | 1684 | 45.2 | 64.9 | 76.5 | 168 | 12:03:47 | 98 | 7.1 |
| worst | count | 1 team, reads almost nothing | 3351 | 22.8 | 32.1 | 40.1 | 335 | 12:04:00 | 99 | 7.2 |
| worst | list | 1 team | 1950 | 39.2 | 54.3 | 66.3 | 195 | 12:04:13 | 99 | 7.6 |
| worst | list | 5 teams | 1720 | 45.1 | 59.6 | 69.5 | 172 | 12:04:26 | 99 | 7.5 |
| worst | list | 20 teams | 1492 | 51.5 | 70.5 | 81.8 | 149 | 12:04:39 | 99 | 7.5 |
| worst | list | 1 team, reads almost nothing | 2893 | 26.1 | 37.7 | 50.9 | 289 | 12:04:52 | 99 | 7.1 |
| worst | least busy of 50 | - | 9531 | 7.9 | 12.0 | 16.0 | 953 | 12:05:05 | 98 | 7.2 |
| worst | least busy of 500 | - | 3620 | 20.9 | 31.5 | 38.0 | 362 | 12:05:18 | 99 | 8.5 |
