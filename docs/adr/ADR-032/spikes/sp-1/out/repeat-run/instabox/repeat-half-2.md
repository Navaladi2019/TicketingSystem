| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 142996 | 0.5 | 0.9 | 1.3 | 14300 | 13:19:40 | 0.0 | 0.1 |
| half | count | 1 team | 6972 | 11.2 | 19.9 | 24.1 | 697 | 13:19:53 | 0.0 | 0.0 |
| half | count | 5 teams | 6896 | 11.3 | 19.7 | 24.0 | 690 | 13:20:06 | 0.0 | 0.0 |
| half | count | 20 teams | 4745 | 16.4 | 26.2 | 31.4 | 474 | 13:20:19 | 0.0 | 0.0 |
| half | count | 1 team, reads almost nothing | 9079 | 8.3 | 15.3 | 19.1 | 908 | 13:20:32 | 0.0 | 0.0 |
| half | list | 1 team | 6533 | 11.9 | 19.9 | 24.1 | 653 | 13:20:45 | 0.0 | 0.0 |
| half | list | 5 teams | 5678 | 13.7 | 22.4 | 26.5 | 568 | 13:20:58 | 0.0 | 0.0 |
| half | list | 20 teams | 5331 | 14.7 | 23.6 | 27.9 | 533 | 13:21:11 | 0.0 | 0.0 |
| half | list | 1 team, reads almost nothing | 8204 | 9.2 | 16.4 | 20.1 | 820 | 13:21:24 | 0.0 | 0.0 |
| half | my teams | 1 team | 7736 | 9.9 | 17.2 | 21.1 | 774 | 13:21:37 | 0.0 | 0.0 |
| half | my teams | 5 teams | 5900 | 13.3 | 21.8 | 26.3 | 590 | 13:21:50 | 0.0 | 0.0 |
| half | my teams | 20 teams | 6381 | 12.0 | 20.4 | 25.0 | 638 | 13:22:03 | 0.0 | 0.0 |
| half | my teams | 1 team, reads almost nothing | 8570 | 8.8 | 16.0 | 20.3 | 857 | 13:22:16 | 0.0 | 0.0 |
| half | least busy of 50 | - | 36260 | 2.1 | 3.8 | 4.9 | 3626 | 13:22:29 | 0.0 | 0.0 |
| half | least busy of 500 | - | 10987 | 6.9 | 12.5 | 15.5 | 1099 | 13:22:42 | 0.0 | 0.0 |
