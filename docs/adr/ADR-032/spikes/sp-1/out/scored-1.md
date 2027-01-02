| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 29392 | 3.1 | 9.5 | 21.3 | 1959 | 06:13:49 | 7.2 | NOISY |
| asis | 1 team | list | 1 | 103 | 893.0 | 2424.0 | 2667.0 | 7 | 06:14:10 | 9.3 | NOISY |
| asis | 1 team | count | 1 | 141 | 745.9 | 1316.6 | 1574.9 | 9 | 06:14:30 | 7.8 | NOISY |
| asis | 5 teams | list | 1 | 159 | 690.1 | 1198.6 | 1390.8 | 11 | 06:14:51 | 7.3 | NOISY |
| asis | 5 teams | count | 1 | 610 | 181.5 | 296.7 | 395.4 | 41 | 06:15:11 | 6.0 | NOISY |
| asis | 20 teams | list | 1 | 107 | 1045.9 | 1471.4 | 1689.8 | 7 | 06:15:32 | 8.3 | NOISY |
| asis | 20 teams | count | 1 | 1717 | 57.3 | 145.2 | 182.2 | 114 | 06:15:52 | 8.4 | NOISY |
| asis | 1 team, reads almost nothing | list | 1 | 200 | 588.2 | 803.5 | 971.5 | 13 | 06:16:13 | 5.7 | NOISY |
| asis | 1 team, reads almost nothing | count | 1 | 205 | 519.9 | 1173.5 | 1516.5 | 14 | 06:16:34 | 10.2 | NOISY |
| keys-first | 1 team | list | 1 | 1655 | 70.6 | 92.7 | 113.0 | 110 | 06:16:54 | 6.1 | NOISY |
| keys-first | 1 team | count | 1 | 1103 | 106.5 | 141.1 | 159.4 | 74 | 06:17:14 | 5.0 | NOISY |
| keys-first | 5 teams | list | 1 | 3286 | 34.8 | 54.2 | 69.9 | 219 | 06:17:34 | 4.2 | NOISY |
| keys-first | 5 teams | count | 1 | 2436 | 44.4 | 84.8 | 139.9 | 162 | 06:17:54 | 6.1 | NOISY |
| keys-first | 20 teams | list | 1 | 3085 | 32.3 | 71.5 | 150.5 | 206 | 06:18:14 | 7.8 | NOISY |
| keys-first | 20 teams | count | 1 | 2443 | 33.3 | 167.7 | 208.6 | 163 | 06:18:34 | 11.8 | NOISY |
| keys-first | 1 team, reads almost nothing | list | 1 | 384 | 225.7 | 673.6 | 708.8 | 26 | 06:18:55 | 12.1 | NOISY |
| keys-first | 1 team, reads almost nothing | count | 1 | 777 | 133.8 | 254.2 | 513.9 | 52 | 06:19:15 | 10.0 | NOISY |
| capped-1000 | 1 team | list | 1 | 1670 | 55.9 | 163.7 | 199.1 | 111 | 06:19:35 | 9.9 | NOISY |
| capped-1000 | 1 team | count | 1 | 3257 | 34.1 | 55.0 | 80.2 | 217 | 06:19:55 | 8.0 | NOISY |
| capped-1000 | 5 teams | list | 1 | 1909 | 51.1 | 127.3 | 151.4 | 127 | 06:20:15 | 11.5 | NOISY |
| capped-1000 | 5 teams | count | 1 | 3073 | 36.6 | 59.7 | 97.5 | 205 | 06:20:35 | 6.2 | NOISY |
| capped-1000 | 20 teams | list | 1 | 3933 | 28.2 | 46.0 | 72.7 | 262 | 06:20:55 | 5.9 | NOISY |
| capped-1000 | 20 teams | count | 1 | 4049 | 26.8 | 48.7 | 87.6 | 270 | 06:21:15 | 6.2 | NOISY |
| capped-1000 | 1 team, reads almost nothing | list | 1 | 5284 | 22.1 | 29.2 | 45.6 | 352 | 06:21:35 | 4.6 | NOISY |
| capped-1000 | 1 team, reads almost nothing | count | 1 | 5304 | 20.8 | 37.5 | 66.6 | 354 | 06:21:55 | 7.4 | NOISY |
