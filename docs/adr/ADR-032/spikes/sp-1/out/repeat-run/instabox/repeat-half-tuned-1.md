| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 141939 | 0.5 | 0.9 | 1.3 | 14194 | 13:16:24 | 0.0 | 0.0 |
| half | count | 1 team | 8277 | 9.1 | 16.8 | 21.0 | 828 | 13:16:37 | 0.0 | 0.0 |
| half | count | 5 teams | 7528 | 10.2 | 17.7 | 22.5 | 753 | 13:16:50 | 0.0 | 0.0 |
| half | count | 20 teams | 5304 | 14.7 | 24.1 | 28.2 | 530 | 13:17:03 | 0.0 | 0.0 |
| half | count | 1 team, reads almost nothing | 9685 | 7.8 | 14.3 | 17.8 | 968 | 13:17:16 | 0.0 | 0.0 |
| half | count, tuned | 1 team | 6924 | 11.2 | 19.3 | 23.8 | 692 | 13:17:29 | 0.0 | 0.0 |
| half | count, tuned | 5 teams | 7022 | 11.0 | 19.0 | 23.5 | 702 | 13:17:42 | 0.0 | 0.0 |
| half | count, tuned | 20 teams | 5287 | 14.8 | 23.8 | 28.2 | 529 | 13:17:55 | 0.0 | 0.0 |
| half | count, tuned | 1 team, reads almost nothing | 9478 | 8.0 | 14.5 | 18.0 | 948 | 13:18:08 | 0.0 | 0.0 |
| half | list, tuned | 1 team | 6512 | 11.9 | 19.9 | 23.8 | 651 | 13:18:21 | 0.0 | 0.0 |
| half | list, tuned | 5 teams | 5454 | 14.3 | 22.9 | 27.4 | 545 | 13:18:34 | 0.0 | 0.0 |
| half | list, tuned | 20 teams | 5090 | 15.4 | 24.5 | 29.0 | 509 | 13:18:47 | 0.0 | 0.0 |
| half | list, tuned | 1 team, reads almost nothing | 7017 | 11.1 | 18.6 | 22.3 | 702 | 13:19:00 | 0.0 | 0.0 |
