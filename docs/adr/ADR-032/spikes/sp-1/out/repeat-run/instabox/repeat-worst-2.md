| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |
|---|---|---|---|---|---|---|---|---|---|---|
| worst | control: one ticket by id | - | 150102 | 0.5 | 0.9 | 1.2 | 15010 | 13:32:51 | 0.1 | 0.0 |
| worst | count | 1 team | 4915 | 16.0 | 27.5 | 32.8 | 492 | 13:33:04 | 0.0 | 0.0 |
| worst | count | 5 teams | 4592 | 17.3 | 28.1 | 33.9 | 459 | 13:33:17 | 0.0 | 0.0 |
| worst | count | 20 teams | 3842 | 20.5 | 32.2 | 38.0 | 384 | 13:33:30 | 0.0 | 0.0 |
| worst | count | 1 team, reads almost nothing | 7631 | 10.0 | 18.3 | 23.0 | 763 | 13:33:43 | 0.0 | 0.0 |
| worst | list | 1 team | 4230 | 18.9 | 28.4 | 32.8 | 423 | 13:33:56 | 0.0 | 0.0 |
| worst | list | 5 teams | 3758 | 21.0 | 31.4 | 37.8 | 376 | 13:34:09 | 0.0 | 0.0 |
| worst | list | 20 teams | 3568 | 22.3 | 32.1 | 39.0 | 357 | 13:34:22 | 0.0 | 0.0 |
| worst | list | 1 team, reads almost nothing | 6601 | 11.9 | 20.0 | 24.7 | 660 | 13:34:35 | 0.0 | 0.0 |
| worst | least busy of 50 | - | 39882 | 1.9 | 3.6 | 5.0 | 3988 | 13:34:48 | 0.0 | 0.1 |
| worst | least busy of 500 | - | 10657 | 7.0 | 13.2 | 16.3 | 1066 | 13:35:01 | 0.0 | 0.1 |
