| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| worst | control: one ticket by id | - | 125777 | 0.6 | 1.2 | 2.2 | 12578 | 13:35:21 | 0.0 | 0.3 |
| worst | count | 1 team | 4801 | 16.4 | 28.2 | 34.1 | 480 | 13:35:34 | 0.0 | 0.1 |
| worst | count | 5 teams | 4239 | 18.6 | 31.0 | 36.9 | 424 | 13:35:47 | 0.0 | 0.1 |
| worst | count | 20 teams | 3675 | 21.6 | 33.5 | 39.9 | 368 | 13:36:00 | 0.0 | 0.1 |
| worst | count | 1 team, reads almost nothing | 6931 | 11.3 | 19.7 | 23.8 | 693 | 13:36:13 | 0.0 | 0.1 |
| worst | list | 1 team | 3837 | 20.6 | 31.6 | 36.8 | 384 | 13:36:26 | 0.0 | 0.0 |
| worst | list | 5 teams | 3496 | 22.6 | 33.6 | 40.5 | 350 | 13:36:39 | 0.0 | 0.1 |
| worst | list | 20 teams | 3336 | 23.8 | 35.5 | 41.5 | 334 | 13:36:52 | 0.0 | 0.1 |
| worst | list | 1 team, reads almost nothing | 6304 | 12.4 | 20.8 | 25.2 | 630 | 13:37:05 | 0.0 | 0.1 |
| worst | least busy of 50 | - | 41239 | 1.8 | 3.5 | 4.8 | 4124 | 13:37:18 | 0.0 | 0.1 |
| worst | least busy of 500 | - | 11145 | 6.7 | 12.4 | 15.4 | 1114 | 13:37:31 | 0.0 | 0.0 |
