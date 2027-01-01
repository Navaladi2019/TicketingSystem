| variant | reader | query | repeat | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) |
|---|---|---|---|---|---|---|---|---|---|
| - | - | control: one ticket by id | 1 | 141733 | 0.5 | 0.9 | 1.2 | 14173 | 13:28:27 |
| asked-500 | 1 team, reads everything | list | 1 | 8245 | 9.2 | 16.3 | 20.2 | 824 | 13:28:40 |
| asked-500 | 1 team, reads everything | count | 1 | 10776 | 7.0 | 12.8 | 15.7 | 1078 | 13:28:53 |
| asked-500 | 1 team, reads everything, no email | list | 1 | 6804 | 11.3 | 19.8 | 24.0 | 680 | 13:29:06 |
| asked-500 | 1 team, reads everything, no email | count | 1 | 7124 | 10.9 | 18.8 | 22.8 | 712 | 13:29:19 |
