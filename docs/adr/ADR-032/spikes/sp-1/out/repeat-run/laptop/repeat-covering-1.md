| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 29775 | 2.6 | 3.7 | 5.4 | 2978 | 11:53:56 | ? | ? |
| half | count | 1 team | 3374 | 22.9 | 31.0 | 36.2 | 337 | 11:54:09 | 98 | 7.6 |
| half | count | 5 teams | 3133 | 24.3 | 34.2 | 41.8 | 313 | 11:54:22 | 98 | 7.6 |
| half | count | 20 teams | 2262 | 33.5 | 48.7 | 63.7 | 226 | 11:54:35 | 98 | 7.7 |
| half | count | 1 team, reads almost nothing | 3895 | 18.9 | 33.3 | 41.3 | 390 | 11:54:48 | 98 | 7.8 |
| half | list | 1 team | 2251 | 32.2 | 56.8 | 80.7 | 225 | 11:55:01 | 97 | 7.9 |
| half | list | 5 teams | 2198 | 34.6 | 52.2 | 66.7 | 220 | 11:55:14 | 98 | 7.7 |
| half | list | 20 teams | 2042 | 37.7 | 52.0 | 62.2 | 204 | 11:55:27 | 99 | 7.4 |
| half | list | 1 team, reads almost nothing | 3328 | 22.8 | 33.0 | 39.3 | 333 | 11:55:40 | 99 | 7.4 |
| half | my teams | 1 team | 3043 | 25.2 | 35.3 | 41.1 | 304 | 11:55:53 | 99 | 7.4 |
| half | my teams | 5 teams | 2601 | 29.2 | 42.1 | 51.2 | 260 | 11:56:06 | 98 | 7.2 |
| half | my teams | 20 teams | 2630 | 28.7 | 41.7 | 52.7 | 263 | 11:56:19 | 98 | 7.2 |
| half | my teams | 1 team, reads almost nothing | 3798 | 20.1 | 28.6 | 36.7 | 380 | 11:56:32 | 99 | 7.4 |
| half | least busy of 50 | - | 13662 | 5.5 | 8.2 | 10.8 | 1366 | 11:56:45 | 97 | 7.1 |
| half | least busy of 500 | - | 4511 | 16.8 | 24.6 | 31.4 | 451 | 11:56:58 | 99 | 7.3 |
| worst | control: one ticket by id | - | 30212 | 2.5 | 3.8 | 5.5 | 3021 | 11:57:11 | 96 | 7.2 |
| worst | count | 1 team | 2987 | 25.9 | 34.6 | 40.8 | 299 | 11:57:24 | 99 | 7.4 |
| worst | count | 5 teams | 3226 | 24.0 | 31.5 | 38.3 | 323 | 11:57:37 | 99 | 7.4 |
| worst | count | 20 teams | 2092 | 36.7 | 51.0 | 62.3 | 209 | 11:57:50 | 99 | 7.2 |
| worst | count | 1 team, reads almost nothing | 5016 | 15.1 | 21.8 | 28.1 | 502 | 11:58:03 | 99 | 6.9 |
| worst | list | 1 team | 2410 | 31.9 | 43.9 | 54.2 | 241 | 11:58:16 | 99 | 7.4 |
| worst | list | 5 teams | 2242 | 34.4 | 46.1 | 55.5 | 224 | 11:58:29 | 99 | 7.2 |
| worst | list | 20 teams | 2130 | 36.1 | 48.9 | 56.7 | 213 | 11:58:42 | 99 | 7.1 |
| worst | list | 1 team, reads almost nothing | 4343 | 17.6 | 24.8 | 30.6 | 434 | 11:58:55 | 98 | 7.2 |
| worst | least busy of 50 | - | 9556 | 8.0 | 11.6 | 14.9 | 956 | 11:59:08 | 99 | 7.1 |
| worst | least busy of 500 | - | 3571 | 21.4 | 30.2 | 37.5 | 357 | 11:59:21 | 99 | 8.1 |
