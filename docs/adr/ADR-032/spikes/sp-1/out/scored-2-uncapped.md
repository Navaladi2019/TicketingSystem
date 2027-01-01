| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 19543 | 4.0 | 16.1 | 31.5 | 1303 |06:52:39| 9.7 | NOISY |
| asis | 1 team | list | 1 | 74 | 1132.2 | 3075.0 | 3203.3 | 5 |06:53:00| 10.2 | NOISY |
| asis | 1 team | count | 1 | 100 | 876.8 | 2635.2 | 2756.0 | 7 |06:53:22| 11.1 | NOISY |
| asis | 5 teams | list | 1 | 91 | 1067.4 | 2356.4 | 3245.7 | 6 |06:53:43| 11.3 | NOISY |
| asis | 5 teams | count | 1 | 348 | 241.4 | 691.7 | 749.9 | 23 |06:54:03| 10.4 | NOISY |
| asis | 20 teams | list | 1 | 64 | 1328.1 | 3845.1 | 4270.8 | 4 |06:54:27| 11.3 | NOISY |
| asis | 20 teams | count | 1 | 1504 | 57.8 | 171.2 | 187.9 | 100 |06:54:47| 10.1 | NOISY |
| asis | 1 team, reads almost nothing | list | 1 | 127 | 760.4 | 1707.0 | 1866.3 | 8 |06:55:08| 9.1 | NOISY |
| asis | 1 team, reads almost nothing | count | 1 | 122 | 749.9 | 1989.3 | 2402.0 | 8 |06:55:29| 9.1 | NOISY |
| keys-first | 1 team | list | 1 | 753 | 125.5 | 367.3 | 417.9 | 50 |06:55:49| 9.5 | NOISY |
| keys-first | 1 team | count | 1 | 455 | 192.1 | 580.8 | 629.1 | 30 |06:56:10| 9.6 | NOISY |
| keys-first | 5 teams | list | 1 | 1088 | 76.6 | 234.8 | 272.7 | 73 |06:56:30| 9.7 | NOISY |
| keys-first | 5 teams | count | 1 | 1045 | 81.9 | 276.4 | 306.8 | 70 |06:56:50| 10.1 | NOISY |
| keys-first | 20 teams | list | 1 | 1527 | 60.0 | 166.7 | 187.6 | 102 |06:57:10| 9.9 | NOISY |
| keys-first | 20 teams | count | 1 | 1280 | 70.7 | 190.0 | 214.4 | 85 |06:57:30| 11.1 | NOISY |
| keys-first | 1 team, reads almost nothing | list | 1 | 467 | 182.9 | 563.4 | 595.8 | 31 |06:57:50| 10.4 | NOISY |
| keys-first | 1 team, reads almost nothing | count | 1 | 461 | 184.5 | 573.1 | 655.2 | 31 |06:58:11| 12.2 | NOISY |
