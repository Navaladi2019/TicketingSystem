| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other threads busy | |
|---|---|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 31795 | 3.4 | 6.5 | 10.3 | 2120 |07:07:49| 7.5 | NOISY |
| asis | 1 team, reads everything | list | 1 | 133 | 807.6 | 1358.7 | 1767.9 | 9 |07:08:10| 8.8 | NOISY |
| asis | 1 team, reads everything | count | 1 | 3732 | 24.6 | 76.9 | 99.4 | 249 |07:08:30| 10.2 | NOISY |
| asis | 1 team, reads everything, no email | list | 1 | 651 | 158.5 | 328.3 | 490.2 | 43 |07:08:50| 9.2 | NOISY |
| asis | 1 team, reads everything, no email | count | 1 | 755 | 145.0 | 234.9 | 343.8 | 50 |07:09:10| 8.3 | NOISY |
| keys-first | 1 team, reads everything | list | 1 | 2390 | 39.9 | 106.3 | 165.8 | 159 |07:09:30| 8.7 | NOISY |
| keys-first | 1 team, reads everything | count | 1 | 1860 | 56.4 | 125.2 | 169.5 | 124 |07:09:50| 8.4 | NOISY |
| keys-first | 1 team, reads everything, no email | list | 1 | 306 | 343.1 | 663.2 | 756.8 | 20 |07:10:11| 8.2 | NOISY |
| keys-first | 1 team, reads everything, no email | count | 1 | 331 | 308.8 | 649.1 | 744.9 | 22 |07:10:31| 7.3 | NOISY |
| capped-500 | 1 team, reads everything | list | 1 | 3195 | 31.0 | 80.9 | 109.1 | 213 |07:10:51| 8.6 | NOISY |
| capped-500 | 1 team, reads everything | count | 1 | 3550 | 28.4 | 65.2 | 89.3 | 237 |07:11:11| 9.2 | NOISY |
| capped-500 | 1 team, reads everything, no email | list | 1 | 3108 | 33.0 | 71.2 | 121.5 | 207 |07:11:31| 9.4 | NOISY |
| capped-500 | 1 team, reads everything, no email | count | 1 | 3596 | 28.7 | 63.8 | 84.9 | 240 |07:11:51| 8.6 | NOISY |
| capped-1000 | 1 team, reads everything | list | 1 | 3509 | 30.4 | 61.4 | 79.2 | 234 |07:12:11| 8.8 | NOISY |
| capped-1000 | 1 team, reads everything | count | 1 | 2992 | 33.2 | 84.1 | 108.2 | 199 |07:12:31| 8.4 | NOISY |
| capped-1000 | 1 team, reads everything, no email | list | 1 | 1230 | 82.1 | 182.6 | 221.3 | 82 |07:12:51| 8.6 | NOISY |
| capped-1000 | 1 team, reads everything, no email | count | 1 | 1463 | 64.1 | 177.9 | 200.4 | 98 |07:13:11| 12.2 | NOISY |
