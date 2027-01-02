| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 21089 | 3.3 | 6.7 | 11.5 | 2109 | 12:45:14 | 97 | 8.1 |
| half | count | 1 team | 2481 | 30.4 | 46.6 | 59.3 | 248 | 12:45:27 | 100 | 8.4 |
| half | count | 5 teams | 2554 | 29.8 | 43.3 | 52.7 | 255 | 12:45:40 | 100 | 7.8 |
| half | count | 20 teams | 1333 | 51.6 | 120.6 | 157.2 | 133 | 12:45:53 | 99 | 9.0 |
| half | count | 1 team, reads almost nothing | 3072 | 24.2 | 38.6 | 53.0 | 307 | 12:46:06 | 99 | 8.1 |
| half | count, tuned | 1 team | 2275 | 33.4 | 49.4 | 64.3 | 228 | 12:46:19 | 100 | 8.7 |
| half | count, tuned | 5 teams | 2026 | 37.3 | 57.4 | 70.9 | 203 | 12:46:32 | 100 | 8.7 |
| half | count, tuned | 20 teams | 1631 | 47.1 | 68.0 | 85.7 | 163 | 12:46:45 | 99 | 9.2 |
| half | count, tuned | 1 team, reads almost nothing | 3135 | 24.4 | 35.8 | 44.4 | 314 | 12:46:58 | 99 | 8.0 |
| half | list, tuned | 1 team | 2063 | 37.5 | 52.8 | 65.2 | 206 | 12:47:11 | 98 | 7.6 |
| half | list, tuned | 5 teams | 1838 | 40.9 | 66.3 | 86.5 | 184 | 12:47:24 | 99 | 8.1 |
| half | list, tuned | 20 teams | 1733 | 44.4 | 62.3 | 76.2 | 173 | 12:47:37 | 99 | 8.1 |
| half | list, tuned | 1 team, reads almost nothing | 2338 | 32.1 | 52.4 | 70.4 | 234 | 12:47:50 | 99 | 8.6 |
| worst | control: one ticket by id | - | 26746 | 2.8 | 4.5 | 6.3 | 2675 | 12:48:03 | 97 | 8.1 |
| worst | count | 1 team | 2105 | 36.2 | 51.2 | 62.5 | 210 | 12:48:16 | 99 | 8.3 |
| worst | count | 5 teams | 2330 | 32.8 | 43.7 | 59.3 | 233 | 12:48:29 | 99 | 8.2 |
| worst | count | 20 teams | 1815 | 42.7 | 54.6 | 76.1 | 182 | 12:48:42 | 99 | 8.1 |
| worst | count | 1 team, reads almost nothing | 3689 | 20.6 | 28.9 | 37.8 | 369 | 12:48:55 | 98 | 7.9 |
| worst | count, tuned | 1 team | 2435 | 31.6 | 42.0 | 52.4 | 244 | 12:49:08 | 98 | 8.1 |
| worst | count, tuned | 5 teams | 2044 | 35.5 | 61.0 | 84.1 | 204 | 12:49:21 | 99 | 8.0 |
| worst | count, tuned | 20 teams | 1375 | 51.1 | 96.1 | 131.6 | 138 | 12:49:34 | 100 | 7.3 |
| worst | count, tuned | 1 team, reads almost nothing | 2509 | 27.2 | 60.8 | 80.5 | 251 | 12:49:47 | 100 | 7.2 |
| worst | list, tuned | 1 team | 1295 | 50.3 | 123.3 | 182.6 | 130 | 12:50:00 | 99 | 7.1 |
| worst | list, tuned | 5 teams | 1180 | 58.0 | 124.7 | 179.5 | 118 | 12:50:13 | 99 | 7.2 |
| worst | list, tuned | 20 teams | 1143 | 62.3 | 120.7 | 165.3 | 114 | 12:50:26 | 100 | 7.4 |
| worst | list, tuned | 1 team, reads almost nothing | 1874 | 36.6 | 77.4 | 97.2 | 187 | 12:50:40 | 100 | 7.1 |
