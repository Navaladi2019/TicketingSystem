| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | host CPU % | threads busy outside Docker |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 23206 | 2.8 | 7.5 | 17.5 | 2321 | 12:39:15 | 98 | 9.2 |
| half | count | 1 team | 2498 | 26.7 | 63.0 | 94.5 | 250 | 12:39:28 | 98 | 9.5 |
| half | count | 5 teams | 3112 | 23.4 | 38.1 | 58.3 | 311 | 12:39:41 | 97 | 8.2 |
| half | count | 20 teams | 2016 | 37.1 | 60.1 | 74.1 | 202 | 12:39:54 | 98 | 9.1 |
| half | count | 1 team, reads almost nothing | 4520 | 17.0 | 22.6 | 30.2 | 452 | 12:40:07 | 98 | 7.7 |
| half | count, at most 300 | 1 team | 4356 | 18.0 | 22.3 | 26.6 | 436 | 12:40:20 | 98 | 7.9 |
| half | count, at most 300 | 5 teams | 4557 | 17.2 | 21.3 | 25.1 | 456 | 12:40:33 | 97 | 7.5 |
| half | count, at most 300 | 20 teams | 2691 | 28.5 | 39.2 | 45.3 | 269 | 12:40:46 | 98 | 7.8 |
| half | count, at most 300 | 1 team, reads almost nothing | 4973 | 14.9 | 22.9 | 36.8 | 497 | 12:40:59 | 98 | 7.7 |
| worst | control: one ticket by id | - | 24282 | 2.8 | 6.0 | 12.4 | 2428 | 12:41:12 | 98 | 7.9 |
| worst | count | 1 team | 2611 | 28.4 | 46.3 | 71.0 | 261 | 12:41:25 | 99 | 8.0 |
| worst | count | 5 teams | 3033 | 25.5 | 35.2 | 42.3 | 303 | 12:41:38 | 95 | 6.2 |
| worst | count | 20 teams | 1865 | 40.4 | 62.1 | 84.1 | 186 | 12:41:51 | 99 | 8.3 |
| worst | count | 1 team, reads almost nothing | 3795 | 19.5 | 32.7 | 47.7 | 380 | 12:42:04 | 100 | 8.8 |
| worst | count, at most 300 | 1 team | 3057 | 25.3 | 35.4 | 45.1 | 306 | 12:42:17 | 98 | 7.0 |
| worst | count, at most 300 | 5 teams | 2806 | 27.2 | 40.7 | 49.9 | 281 | 12:42:30 | 99 | 8.5 |
| worst | count, at most 300 | 20 teams | 2102 | 36.3 | 50.2 | 69.8 | 210 | 12:42:43 | 99 | 8.7 |
| worst | count, at most 300 | 1 team, reads almost nothing | 3543 | 21.5 | 31.8 | 38.1 | 354 | 12:42:56 | 99 | 8.5 |
