| variant | reader | query | fastest planning | fastest execution | median planning + execution | buffers |
|---|---|---|---|---|---|---|
| asis | 1 team | list | 2.2 | 210.6 | 402.0 | shared hit=112806 |
| asis | 1 team | count | 1.7 | 195.2 | 340.7 | shared hit=110910 |
| asis | 5 teams | list | 2.2 | 239.2 | 354.1 | shared hit=121081 |
| asis | 5 teams | count | 2.4 | 66.5 | 108.5 | shared hit=26879 |
| asis | 20 teams | list | 2.3 | 276.6 | 440.3 | shared hit=151938 |
| asis | 20 teams | count | 3.1 | 16.5 | 47.9 | shared hit=4958 |
| asis | 1 team, reads almost nothing | list | 2.6 | 273.9 | 438.0 | shared hit=113190 |
