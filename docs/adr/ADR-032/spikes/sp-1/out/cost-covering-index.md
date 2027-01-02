| variant | reader | query | fastest planning | fastest execution | median planning + execution | buffers |
|---|---|---|---|---|---|---|
| capped-1000 | 1 team | list | 2.0 | 8.1 | 16.1 | shared hit=6535 read=15 |
| capped-1000 | 1 team | count | 2.0 | 9.7 | 17.2 | shared hit=6356 |
| capped-1000 | 5 teams | list | 2.7 | 13.9 | 27.4 | shared hit=6340 read=8 |
| capped-1000 | 5 teams | count | 2.2 | 13.1 | 30.7 | shared hit=7201 |
| capped-1000 | 20 teams | list | 3.7 | 11.7 | 24.1 | shared hit=2419 read=29 |
| capped-1000 | 20 teams | count | 2.7 | 11.5 | 22.4 | shared hit=3879 |
| capped-1000 | 1 team, reads almost nothing | list | 3.3 | 11.3 | 28.0 | shared hit=6017 |
| capped-1000 | 1 team, reads almost nothing | count | 3.4 | 14.3 | 26.8 | shared hit=6017 |
| capped-500 | 1 team | list | 4.2 | 10.5 | 23.9 | shared hit=3280 |
| capped-500 | 1 team | count | 3.2 | 9.2 | 19.7 | shared hit=3190 |
| capped-500 | 5 teams | list | 4.6 | 11.3 | 32.5 | shared hit=3850 |
| capped-500 | 5 teams | count | 2.9 | 8.2 | 22.1 | shared hit=3575 |
| capped-500 | 20 teams | list | 3.5 | 8.4 | 25.2 | shared hit=2442 |
| capped-500 | 20 teams | count | 3.3 | 14.7 | 29.8 | shared hit=3873 |
| capped-500 | 1 team, reads almost nothing | list | 4.0 | 6.0 | 19.6 | shared hit=3011 |
| capped-500 | 1 team, reads almost nothing | count | 3.7 | 8.0 | 17.6 | shared hit=3011 |
