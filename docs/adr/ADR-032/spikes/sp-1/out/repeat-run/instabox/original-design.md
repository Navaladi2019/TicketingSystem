| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) |
|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 150679 | 0.5 | 0.9 | 1.2 | 15068 | 13:26:29 |
| asis | 1 team | list | 1 | 344 | 228.8 | 266.8 | 277.2 | 34 | 13:26:42 |
| asis | 1 team | count | 1 | 338 | 236.1 | 254.8 | 279.4 | 34 | 13:26:55 |
| asis | 5 teams | list | 1 | 299 | 267.6 | 302.2 | 319.6 | 30 | 13:27:08 |
| asis | 5 teams | count | 1 | 1308 | 61.8 | 88.1 | 96.5 | 131 | 13:27:21 |
| asis | 20 teams | list | 1 | 226 | 352.5 | 384.4 | 405.3 | 23 | 13:27:34 |
| asis | 20 teams | count | 1 | 5022 | 15.7 | 24.0 | 29.2 | 502 | 13:27:47 |
| asis | 1 team, reads almost nothing | list | 1 | 313 | 258.0 | 272.1 | 293.2 | 31 | 13:28:00 |
| asis | 1 team, reads almost nothing | count | 1 | 324 | 247.7 | 279.0 | 303.4 | 32 | 13:28:14 |
