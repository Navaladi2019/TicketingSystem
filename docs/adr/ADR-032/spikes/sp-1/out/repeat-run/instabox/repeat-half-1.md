| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 137421 | 0.6 | 1.0 | 1.3 | 13742 | 13:13:02 | 0.1 | 0.0 |
| half | count | 1 team | 7657 | 9.8 | 18.6 | 23.8 | 766 | 13:13:15 | 0.0 | 0.0 |
| half | count | 5 teams | 7444 | 10.3 | 18.0 | 22.6 | 744 | 13:13:28 | 0.0 | 0.0 |
| half | count | 20 teams | 5197 | 15.1 | 24.2 | 29.3 | 520 | 13:13:41 | 0.0 | 0.0 |
| half | count | 1 team, reads almost nothing | 8808 | 8.4 | 15.9 | 20.0 | 881 | 13:13:54 | 0.5 | 0.0 |
| half | list | 1 team | 5618 | 14.0 | 22.2 | 27.1 | 562 | 13:14:07 | 0.0 | 0.0 |
| half | list | 5 teams | 5685 | 13.8 | 21.9 | 26.0 | 568 | 13:14:20 | 0.0 | 0.0 |
| half | list | 20 teams | 5129 | 15.3 | 24.5 | 29.6 | 513 | 13:14:33 | 0.0 | 0.0 |
| half | list | 1 team, reads almost nothing | 8708 | 8.6 | 15.9 | 19.8 | 871 | 13:14:46 | 0.0 | 0.0 |
| half | my teams | 1 team | 8525 | 8.7 | 16.1 | 19.7 | 852 | 13:14:59 | 0.0 | 0.0 |
| half | my teams | 5 teams | 6839 | 11.3 | 19.2 | 23.4 | 684 | 13:15:12 | 0.0 | 0.0 |
| half | my teams | 20 teams | 6131 | 12.5 | 21.1 | 25.2 | 613 | 13:15:25 | 0.0 | 0.0 |
| half | my teams | 1 team, reads almost nothing | 8932 | 8.4 | 15.7 | 18.7 | 893 | 13:15:38 | 0.0 | 0.0 |
| half | least busy of 50 | - | 36170 | 2.1 | 3.8 | 4.8 | 3617 | 13:15:51 | 0.1 | 0.0 |
| half | least busy of 500 | - | 11130 | 6.8 | 12.3 | 15.3 | 1113 | 13:16:04 | 0.0 | 0.0 |
