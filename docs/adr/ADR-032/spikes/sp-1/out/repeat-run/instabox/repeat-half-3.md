| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| half | control: one ticket by id | - | 136325 | 0.6 | 1.0 | 1.3 | 13632 | 13:23:02 | 0.1 | 0.0 |
| half | count | 1 team | 6915 | 11.3 | 20.1 | 24.2 | 692 | 13:23:15 | 0.0 | 0.0 |
| half | count | 5 teams | 6099 | 13.0 | 21.8 | 26.5 | 610 | 13:23:28 | 0.0 | 0.0 |
| half | count | 20 teams | 4225 | 18.6 | 28.8 | 34.1 | 422 | 13:23:41 | 0.0 | 0.0 |
| half | count | 1 team, reads almost nothing | 7947 | 9.6 | 17.3 | 22.1 | 795 | 13:23:54 | 0.0 | 0.1 |
| half | list | 1 team | 5315 | 14.8 | 23.9 | 28.4 | 532 | 13:24:07 | 0.0 | 0.0 |
| half | list | 5 teams | 5027 | 15.7 | 24.9 | 28.5 | 503 | 13:24:20 | 0.0 | 0.0 |
| half | list | 20 teams | 4292 | 18.2 | 28.7 | 33.5 | 429 | 13:24:33 | 0.0 | 0.0 |
| half | list | 1 team, reads almost nothing | 7100 | 11.0 | 18.6 | 22.5 | 710 | 13:24:46 | 0.0 | 0.0 |
| half | my teams | 1 team | 7347 | 10.6 | 18.1 | 21.9 | 735 | 13:24:59 | 0.0 | 0.0 |
| half | my teams | 5 teams | 5651 | 13.8 | 22.8 | 27.7 | 565 | 13:25:12 | 0.0 | 0.0 |
| half | my teams | 20 teams | 5330 | 14.6 | 23.8 | 28.4 | 533 | 13:25:25 | 0.0 | 0.0 |
| half | my teams | 1 team, reads almost nothing | 8363 | 9.0 | 16.5 | 20.4 | 836 | 13:25:38 | 0.0 | 0.0 |
| half | least busy of 50 | - | 35651 | 2.1 | 4.0 | 5.3 | 3565 | 13:25:51 | 0.1 | 0.0 |
| half | least busy of 500 | - | 10905 | 6.9 | 12.9 | 15.9 | 1090 | 13:26:04 | 0.0 | 0.0 |
