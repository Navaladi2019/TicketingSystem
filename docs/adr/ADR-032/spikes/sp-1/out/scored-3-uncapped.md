| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 24485 | 3.5 | 12.6 | 27.4 | 1632 |07:01:46| 9.8 | NOISY |
| asis | 1 team | list | 1 | 119 | 801.9 | 1730.0 | 2128.5 | 8 |07:02:06| 10.2 | NOISY |
| asis | 1 team | count | 1 | 132 | 797.3 | 1351.9 | 1391.4 | 9 |07:02:27| 9.2 | NOISY |
| asis | 5 teams | list | 1 | 110 | 907.0 | 1469.5 | 2886.2 | 7 |07:02:48| 9.9 | NOISY |
| asis | 5 teams | count | 1 | 470 | 214.4 | 457.6 | 749.9 | 31 |07:03:08| 9.8 | NOISY |
| asis | 20 teams | list | 1 | 81 | 1149.6 | 2528.0 | 2970.3 | 5 |07:03:29| 10.4 | NOISY |
| asis | 20 teams | count | 1 | 2184 | 43.4 | 128.4 | 159.6 | 146 |07:03:49| 11.1 | NOISY |
| asis | 1 team, reads almost nothing | list | 1 | 153 | 673.6 | 1398.1 | 1637.1 | 10 |07:04:10| 9.7 | NOISY |
| asis | 1 team, reads almost nothing | count | 1 | 145 | 736.7 | 1221.8 | 1448.9 | 10 |07:04:31| 9.1 | NOISY |
| keys-first | 1 team | list | 1 | 1040 | 104.4 | 179.2 | 236.5 | 69 |07:04:51| 8.6 | NOISY |
| keys-first | 1 team | count | 1 | 628 | 168.8 | 292.6 | 396.1 | 42 |07:05:11| 8.4 | NOISY |
| keys-first | 5 teams | list | 1 | 1766 | 60.8 | 111.0 | 143.8 | 118 |07:05:31| 8.7 | NOISY |
| keys-first | 5 teams | count | 1 | 1700 | 63.8 | 112.0 | 163.6 | 113 |07:05:51| 8.7 | NOISY |
| keys-first | 20 teams | list | 1 | 2378 | 46.1 | 78.1 | 114.0 | 159 |07:06:12| 8.2 | NOISY |
| keys-first | 20 teams | count | 1 | 2042 | 51.8 | 102.5 | 145.6 | 136 |07:06:32| 8.7 | NOISY |
| keys-first | 1 team, reads almost nothing | list | 1 | 856 | 135.0 | 178.6 | 220.6 | 57 |07:06:52| 6.9 | NOISY |
| keys-first | 1 team, reads almost nothing | count | 1 | 907 | 125.7 | 174.8 | 239.1 | 60 |07:07:12| 6.9 | NOISY |
