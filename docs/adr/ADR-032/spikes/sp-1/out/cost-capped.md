| variant | reader | query | fastest planning | fastest execution | median planning + execution | buffers |
|---|---|---|---|---|---|---|
| capped-500 | 1 team | list | 3.8 | 8.3 | 22.4 | shared hit=3367 read=8 |
| capped-500 | 1 team | count | 2.9 | 7.2 | 19.0 | shared hit=3270 |
| capped-500 | 5 teams | list | 2.8 | 8.2 | 17.9 | shared hit=4219 read=7 |
| capped-500 | 5 teams | count | 2.3 | 7.2 | 19.4 | shared hit=3951 |
| capped-500 | 20 teams | list | 3.5 | 9.5 | 24.9 | shared hit=3954 read=27 |
| capped-500 | 20 teams | count | 2.5 | 11.3 | 22.6 | shared hit=5412 |
| capped-500 | 1 team, reads almost nothing | list | 3.1 | 5.5 | 13.8 | shared hit=3091 |
| capped-500 | 1 team, reads almost nothing | count | 2.1 | 5.3 | 11.7 | shared hit=3091 |
| capped-1000 | 1 team | list | 3.2 | 13.5 | 25.7 | shared hit=6696 read=5 |
| capped-1000 | 1 team | count | 2.6 | 13.6 | 23.1 | shared hit=6522 |
| capped-1000 | 5 teams | list | 3.9 | 19.3 | 47.1 | shared hit=6810 |
| capped-1000 | 5 teams | count | 2.5 | 15.9 | 50.5 | shared hit=7663 |
| capped-1000 | 20 teams | list | 3.5 | 11.6 | 27.4 | shared hit=4073 |
| capped-1000 | 20 teams | count | 3.3 | 19.1 | 35.4 | shared hit=5504 |
| capped-1000 | 1 team, reads almost nothing | list | 4.0 | 15.3 | 26.7 | shared hit=6183 |
| capped-1000 | 1 team, reads almost nothing | count | 2.7 | 12.4 | 22.1 | shared hit=6183 |
