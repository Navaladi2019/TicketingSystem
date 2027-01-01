| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 25729 | 2.9 | 4.9 | 7.2 | 2573 | 12:11:41 | 97 | 7.3 |
| half | count | 1 team | 2650 | 28.5 | 42.1 | 54.6 | 265 | 12:11:54 | 100 | 7.6 |
| half | count | 5 teams | 2417 | 31.5 | 46.9 | 57.6 | 242 | 12:12:07 | 100 | 7.7 |
| half | count | 20 teams | 1649 | 46.0 | 68.1 | 88.9 | 165 | 12:12:20 | 100 | 7.3 |
| half | count | 1 team, reads almost nothing | 3320 | 22.6 | 35.2 | 47.3 | 332 | 12:12:33 | 99 | 7.6 |
| half | list | 1 team | 2181 | 35.1 | 50.1 | 64.2 | 218 | 12:12:46 | 99 | 7.5 |
| half | list | 5 teams | 1865 | 40.6 | 60.2 | 75.3 | 186 | 12:12:59 | 99 | 7.4 |
| half | list | 20 teams | 1744 | 43.9 | 61.4 | 76.7 | 174 | 12:13:12 | 99 | 7.7 |
| half | list | 1 team, reads almost nothing | 3096 | 24.7 | 34.4 | 41.1 | 310 | 12:13:25 | 99 | 7.8 |
| half | my teams | 1 team | 2538 | 29.7 | 44.7 | 53.0 | 254 | 12:13:38 | 100 | 7.8 |
| half | my teams | 5 teams | 2035 | 36.8 | 56.8 | 74.0 | 204 | 12:13:51 | 100 | 7.6 |
| half | my teams | 20 teams | 2005 | 38.4 | 53.6 | 64.5 | 200 | 12:14:04 | 99 | 7.6 |
| half | my teams | 1 team, reads almost nothing | 3061 | 24.8 | 35.3 | 45.5 | 306 | 12:14:17 | 99 | 7.5 |
| half | least busy of 50 | - | 11458 | 6.5 | 10.7 | 14.0 | 1146 | 12:14:30 | 98 | 7.1 |
| half | least busy of 500 | - | 3845 | 19.6 | 29.8 | 37.3 | 384 | 12:14:43 | 99 | 6.8 |
| worst | control: one ticket by id | - | 26939 | 2.8 | 4.4 | 5.9 | 2694 | 12:14:56 | 98 | 7.3 |
| worst | count | 1 team | 2000 | 38.1 | 55.0 | 68.5 | 200 | 12:15:09 | 99 | 7.8 |
| worst | count | 5 teams | 1905 | 39.9 | 56.8 | 72.7 | 190 | 12:15:22 | 100 | 7.5 |
| worst | count | 20 teams | 1471 | 52.1 | 70.9 | 88.3 | 147 | 12:15:35 | 99 | 7.3 |
| worst | count | 1 team, reads almost nothing | 3029 | 25.3 | 35.6 | 43.4 | 303 | 12:15:48 | 99 | 7.3 |
| worst | list | 1 team | 1735 | 44.7 | 60.2 | 72.6 | 174 | 12:16:01 | 99 | 7.7 |
| worst | list | 5 teams | 1616 | 47.7 | 65.6 | 82.3 | 162 | 12:16:14 | 99 | 7.5 |
| worst | list | 20 teams | 1423 | 54.0 | 74.8 | 91.4 | 142 | 12:16:27 | 99 | 7.5 |
| worst | list | 1 team, reads almost nothing | 2824 | 27.2 | 36.6 | 46.3 | 282 | 12:16:40 | 99 | 7.8 |
| worst | least busy of 50 | - | 8980 | 8.4 | 12.6 | 19.5 | 898 | 12:16:53 | 97 | 7.2 |
| worst | least busy of 500 | - | 3292 | 23.4 | 33.0 | 39.1 | 329 | 12:17:06 | 99 | 7.5 |
