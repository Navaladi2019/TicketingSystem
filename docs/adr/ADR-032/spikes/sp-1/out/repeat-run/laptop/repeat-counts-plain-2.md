| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 30041 | 2.6 | 3.9 | 5.0 | 3004 | 12:26:51 | 93 | 7.4 |
| half | count | 1 team | 2794 | 27.3 | 37.8 | 48.7 | 279 | 12:27:04 | 99 | 8.3 |
| half | count | 5 teams | 2820 | 27.5 | 35.5 | 42.2 | 282 | 12:27:17 | 98 | 8.0 |
| half | count | 20 teams | 1847 | 42.0 | 55.0 | 65.5 | 185 | 12:27:30 | 99 | 8.2 |
| half | count | 1 team, reads almost nothing | 3748 | 20.7 | 26.8 | 31.3 | 375 | 12:27:43 | 96 | 7.6 |
| half | count, at most 300 | 1 team | 3621 | 21.5 | 27.2 | 32.5 | 362 | 12:27:56 | 98 | 7.8 |
| half | count, at most 300 | 5 teams | 3625 | 21.2 | 29.0 | 35.5 | 362 | 12:28:09 | 98 | 8.1 |
| half | count, at most 300 | 20 teams | 2187 | 35.5 | 45.3 | 52.7 | 219 | 12:28:22 | 98 | 8.0 |
| half | count, at most 300 | 1 team, reads almost nothing | 4559 | 16.8 | 23.1 | 29.0 | 456 | 12:28:35 | 98 | 8.0 |
| worst | control: one ticket by id | - | 28554 | 2.7 | 4.0 | 5.3 | 2855 | 12:28:48 | 96 | 7.9 |
| worst | count | 1 team | 2526 | 31.0 | 39.7 | 48.0 | 253 | 12:29:01 | 90 | 6.6 |
| worst | count | 5 teams | 2082 | 36.9 | 51.6 | 62.3 | 208 | 12:29:14 | 99 | 8.0 |
| worst | count | 20 teams | 1752 | 44.6 | 55.2 | 62.5 | 175 | 12:29:27 | 95 | 7.6 |
| worst | count | 1 team, reads almost nothing | 3394 | 22.9 | 29.0 | 34.5 | 339 | 12:29:40 | 98 | 8.0 |
| worst | count, at most 300 | 1 team | 2218 | 34.4 | 50.0 | 60.3 | 222 | 12:29:53 | 99 | 8.1 |
| worst | count, at most 300 | 5 teams | 2016 | 37.6 | 54.8 | 71.4 | 202 | 12:30:06 | 99 | 8.6 |
| worst | count, at most 300 | 20 teams | 1580 | 48.4 | 66.8 | 89.7 | 158 | 12:30:19 | 100 | 8.2 |
| worst | count, at most 300 | 1 team, reads almost nothing | 3136 | 24.5 | 33.7 | 41.4 | 314 | 12:30:32 | 99 | 8.4 |
