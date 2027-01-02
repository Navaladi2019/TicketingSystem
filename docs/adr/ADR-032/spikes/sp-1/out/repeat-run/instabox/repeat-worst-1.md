| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| worst | control: one ticket by id | - | 135598 | 0.5 | 1.0 | 1.6 | 13560 | 13:30:10 | 0.0 | 0.2 |
| worst | count | 1 team | 4842 | 16.4 | 27.3 | 32.7 | 484 | 13:30:23 | 0.0 | 0.0 |
| worst | count | 5 teams | 4485 | 17.6 | 28.9 | 34.7 | 448 | 13:30:36 | 0.0 | 0.1 |
| worst | count | 20 teams | 3749 | 21.2 | 33.4 | 39.9 | 375 | 13:30:49 | 0.0 | 0.0 |
| worst | count | 1 team, reads almost nothing | 6240 | 12.3 | 21.4 | 27.5 | 624 | 13:31:02 | 0.0 | 0.2 |
| worst | list | 1 team | 3677 | 21.4 | 32.2 | 39.8 | 368 | 13:31:15 | 0.0 | 0.3 |
| worst | list | 5 teams | 3207 | 24.2 | 38.4 | 48.1 | 321 | 13:31:28 | 0.0 | 0.3 |
| worst | list | 20 teams | 3053 | 25.6 | 39.4 | 46.8 | 305 | 13:31:41 | 0.0 | 0.3 |
| worst | list | 1 team, reads almost nothing | 5926 | 13.1 | 22.6 | 28.0 | 593 | 13:31:54 | 0.0 | 0.2 |
| worst | least busy of 50 | - | 33812 | 2.1 | 4.8 | 7.0 | 3381 | 13:32:07 | 0.0 | 0.5 |
| worst | least busy of 500 | - | 9192 | 8.1 | 16.1 | 20.6 | 919 | 13:32:20 | 0.0 | 0.5 |
