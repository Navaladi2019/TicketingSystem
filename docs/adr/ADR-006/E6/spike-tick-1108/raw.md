# TICK-1108 adaptive shape spike, raw (2026-12-06T10:46:17Z)

- seed: 800k records in 40s
- PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
- settings: default_statistics_target=100, effective_cache_size=7864328kB, jit=off, max_parallel_workers_per_gather=2, random_page_cost=4, shared_buffers=2621448kB, work_mem=4096kB
- nava_app: plan_cache_mode=force_custom_plan
- other containers at start: []
- chooser threshold T = 20000 side rows; count budget 140ms; 8 clients, 20s per arm, 5 reps
- fixtures in 26s: pk values 2:7074 3:171707 4:171282 10:26359 20:15578 50:8000
- groups: g50:200379 g6:24055 g6b:23651 g6c:23982 rest:127933
- pk=20 on g6 (a6 visible): 490; pk=50 on g6 / g50: 488 / 3907
- branched pages: a6 pk=2, a6 pk=50, a6 pk=3, a6 pk=10, a50 pk=2, a50 pk=50, a50 pk=3, a50 pk=10, m2 pk=2, m2 pk=50, m2 pk=3, m2 pk=10, m3 pk=2, m3 pk=50, m3 pk=3, m3 pk=10, a6 pk=20, a50 pw=1

## State none: rfv_num 0% all-visible

Single-client server time (planning + execution, EXPLAIN ANALYZE) / median client time of 5 runs, ms. Matches = today's capped count.

| Cell | Fixture | Matches | S est / true | Page today | Page walk | Page side | Count today | Count probe | Count side | Choice est / true S | Oracle page + count | Adaptive 1c est / true S |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| admin-large pk=2 | 2% independent (band i) | 1001 | 102492 / 7074 | 14.5 / 9.8 | 9.8 / 10.5 | 47.6 / 45.6 | 217.7 / 195.1 | 234.3 / 224.9 | 9.3 / 7.9 | walk+probe / side+side | 17.7 | 235.4 / 53.5 |
| admin-large pk=50 | 2% anti-correlated with updated_at | 1001 | 4051 / 8000 | 47.8 / 45.7 | 1797.3 / 1653.1 | 45.5 / 43.5 | 61.0 / 53.0 | 1531.8 / 1517.0 | 8.3 / 5.4 | side+side / side+side | 48.9 | 48.9 / 48.9 |
| admin-large pk=3 | about 49% independent (band ii) | 1001 | 85956 / 171707 | 1.6 / 1.3 | 1.3 / 1.2 | 870.4 / 804.9 | 9.3 / 4.5 | 6.2 / 5.9 | 56.4 / 41.1 | walk+probe / walk+probe | 5.6 | 7.1 / 7.1 |
| a6 pk=2 | 2% independent (band i) | 482 | 102492 / 7074 | 63.0 / 59.6 | 26.8 / 26.7 | 39.1 / 38.0 | 40.5 / 40.3 | 98.9 / 77.9 | 34.3 / 29.1 | walk+probe / side+side | 55.8 | 104.7 / 67.1 |
| a6 pk=50 | 2% anti-correlated with updated_at | 488 | 4051 / 8000 | 41.0 / 37.6 | 285.6 / 280.6 | 36.1 / 32.5 | 11.9 / 7.9 | 86.3 / 83.4 | 33.4 / 31.4 | side+side / side+side | 40.5 | 63.9 / 63.9 |
| a6 pk=3 | about 49% independent (band ii) | 1001 | 85956 / 171707 | 49.0 / 49.0 | 3.3 / 3.0 | 614.0 / 577.4 | 54.0 / 49.2 | 11.4 / 6.6 | 100.1 / 82.7 | walk+probe / walk+probe | 9.7 | 9.7 / 9.7 |
| a6 pk=10 | value only on records no agent sees | 0 | 12392 / 26359 | 48.6 / 44.2 | 290.2 / 285.1 | 106.4 / 98.8 | (20.0 / 16.3) | (91.0 / 84.6) | (107.7 / 102.3) | side+side / walk+probe | 44.2 | 98.8 / 285.1 |
| a50 pk=2 | 2% independent (band i) | 1001 | 102492 / 7074 | 12.2 / 8.7 | 8.4 / 8.8 | 45.3 / 43.4 | 157.6 / 154.9 | 197.3 / 181.6 | 12.3 / 8.5 | walk+probe / side+side | 17.2 | 190.4 / 51.8 |
| a50 pk=50 | 2% anti-correlated with updated_at | 1001 | 4051 / 8000 | 34.0 / 35.2 | 944.0 / 889.9 | 44.4 / 42.9 | 50.4 / 39.8 | 716.7 / 680.9 | 11.6 / 7.5 | side+side / side+side | 42.8 | 50.5 / 50.5 |
| a50 pk=3 | about 49% independent (band ii) | 1001 | 85956 / 171707 | 2.4 / 2.5 | 1.5 / 2.1 | 842.7 / 765.4 | 40.6 / 36.7 | 11.2 / 6.2 | 60.0 / 44.3 | walk+probe / walk+probe | 8.3 | 8.3 / 8.3 |
| a50 pk=10 | value only on records no agent sees | 0 | 12392 / 26359 | 871.5 / 880.4 | 985.9 / 819.9 | 103.8 / 97.4 | (59.8 / 44.7) | (651.5 / 602.9) | (104.0 / 100.3) | side+side / walk+probe | 97.4 | 97.4 / 819.9 |
| m2 pk=2 | 2% independent (band i) | 975 | 102492 / 7074 | 20.2 / 14.6 | 15.3 / 15.4 | 38.4 / 32.8 | 43.2 / 40.1 | 167.8 / 146.4 | 33.8 / 35.1 | walk+probe / side+side | 49.7 | 161.7 / 67.9 |
| m2 pk=50 | 2% anti-correlated with updated_at | 973 | 4051 / 8000 | 32.4 / 28.5 | 358.8 / 352.5 | 36.4 / 31.9 | 16.7 / 11.1 | 159.4 / 146.6 | 31.7 / 25.3 | side+side / side+side | 39.6 | 57.3 / 57.3 |
| m2 pk=3 | about 49% independent (band ii) | 1001 | 85956 / 171707 | 2.9 / 2.7 | 1.7 / 2.3 | 661.0 / 594.1 | 53.1 / 48.4 | 11.0 / 6.1 | 78.0 / 62.6 | walk+probe / walk+probe | 8.4 | 8.4 / 8.4 |
| m2 pk=10 | value only on records no agent sees | 0 | 12392 / 26359 | 75.2 / 67.8 | 369.9 / 363.7 | 105.0 / 97.3 | (24.3 / 16.7) | (157.8 / 149.6) | (101.9 / 96.0) | side+side / walk+probe | 67.8 | 97.3 / 363.7 |
| m3 pk=2 | 2% independent (band i) | 1001 | 102492 / 7074 | 20.4 / 14.0 | 14.2 / 14.2 | 38.9 / 32.2 | 46.9 / 43.1 | 165.5 / 156.3 | 24.8 / 17.3 | walk+probe / side+side | 31.3 | 170.5 / 49.5 |
| m3 pk=50 | 2% anti-correlated with updated_at | 1001 | 4051 / 8000 | 28.8 / 23.5 | 437.4 / 431.6 | 37.2 / 32.2 | 21.6 / 15.8 | 237.8 / 220.5 | 22.9 / 16.2 | side+side / side+side | 39.3 | 48.4 / 48.4 |
| m3 pk=3 | about 49% independent (band ii) | 1001 | 85956 / 171707 | 2.6 / 2.6 | 1.6 / 2.2 | 658.1 / 627.6 | 53.0 / 48.8 | 11.2 / 6.3 | 70.7 / 51.4 | walk+probe / walk+probe | 8.5 | 8.5 / 8.5 |
| m3 pk=10 | value only on records no agent sees | 0 | 12392 / 26359 | 94.4 / 89.3 | 448.2 / 432.8 | 106.2 / 98.8 | (30.6 / 23.0) | (237.5 / 220.5) | (103.4 / 99.6) | side+side / walk+probe | 89.3 | 98.8 / 432.8 |
| a6 pk=20 | narrow ACL, count below the cap | 490 | 7633 / 15578 | 44.1 / 40.3 | 36.4 / 34.6 | 71.4 / 64.2 | 15.9 / 10.4 | 83.2 / 74.0 | 66.5 / 60.9 | side+side / side+side | 44.9 | 125.1 / 125.1 |
| a50 pw=1 | diagnostic: broad value wholly outside the ACL | 0 | 100644 / 199621 | 837.3 / 768.7 | 889.8 / 867.2 | 656.2 / 621.2 | (67.4 / 60.8) | (660.2 / 619.5) | (656.8 / 629.2) | walk+probe / walk+probe | 621.2 | 867.2 / 867.2 |

Counts in parentheses do not run in a request: the page is not full (first-page shortcut).

### 8-client request latency, 20s per arm (ms)

| Cell | today p50 / p95 (count timeouts) | adaptive p50 / p95 (count timeouts) | adaptive ≤ 150 | true-S p50 / p95 (count timeouts) | true-S ≤ 150 |
| --- | --- | --- | --- | --- | --- |
| admin-large pk=2 | 160.9 / 172.5 (988 of 989) | 163.0 / 175.4 (984 of 984) | **no, +25.4** | 86.4 / 119.8 (0 of 1864) | yes |
| admin-large pk=50 | 264.0 / 311.6 (503 of 615) | 83.0 / 121.3 (0 of 1927) | yes | 83.3 / 116.7 (0 of 1937) | yes |
| admin-large pk=3 | 14.8 / 22.1 (0 of 10599) | 17.6 / 26.1 (0 of 8972) | yes | 18.2 / 29.2 (0 of 8486) | yes |
| a6 pk=2 | 338.9 / 423.1 (167 of 473) | 191.3 / 212.1 (729 of 857) | **no, +62.1** | 120.1 / 161.6 (0 of 1341) | **no, +11.6** |
| a6 pk=50 | 96.7 / 137.9 (0 of 1653) | 146.6 / 197.9 (0 of 1111) | **no, +47.9** | 144.9 / 191.8 (0 of 1118) | **no, +41.8** |
| a6 pk=3 | 346.7 / 432.2 (439 of 459) | 29.5 / 42.2 (0 of 5346) | yes | 27.9 / 41.0 (0 of 5619) | yes |
| a6 pk=10 | 91.0 / 120.7 (0 of 0) | 225.7 / 262.9 (0 of 0) | **no, +112.9** | 597.8 / 673.8 (0 of 0) | **no, +523.8** |
| a50 pk=2 | 171.1 / 184.0 (936 of 936) | 170.4 / 184.1 (938 of 938) | **no, +34.1** | 116.2 / 168.2 (0 of 1392) | **no, +18.2** |
| a50 pk=50 | 204.4 / 242.0 (280 of 821) | 115.7 / 160.3 (0 of 1397) | **no, +10.3** | 115.0 / 163.6 (0 of 1405) | **no, +13.6** |
| a50 pk=3 | 164.5 / 185.4 (878 of 977) | 25.5 / 36.6 (0 of 6190) | yes | 24.3 / 34.7 (0 of 6509) | yes |
| a50 pk=10 | 1634.1 / 1748.7 (0 of 0) | 216.0 / 253.2 (0 of 0) | **no, +103.2** | 1859.3 / 2212.6 (0 of 0) | **no, +2062.6** |
| m2 pk=2 | 207.6 / 243.7 (365 of 783) | 188.6 / 208.4 (847 of 847) | **no, +58.4** | 143.0 / 192.7 (0 of 1126) | **no, +42.7** |
| m2 pk=50 | 108.0 / 171.6 (0 of 1445) | 148.0 / 203.0 (0 of 1088) | **no, +53.0** | 144.2 / 192.4 (0 of 1108) | **no, +42.4** |
| m2 pk=3 | 171.9 / 189.9 (891 of 934) | 29.0 / 41.9 (0 of 5438) | yes | 28.7 / 41.5 (0 of 5483) | yes |
| m2 pk=10 | 147.2 / 184.6 (0 of 0) | 226.5 / 267.9 (0 of 0) | **no, +117.9** | 790.1 / 877.5 (0 of 0) | **no, +727.5** |
| m3 pk=2 | 211.8 / 248.2 (511 of 767) | 189.2 / 209.2 (844 of 844) | **no, +59.2** | 120.1 / 163.2 (0 of 1334) | **no, +13.2** |
| m3 pk=50 | 111.4 / 148.3 (0 of 1467) | 121.2 / 167.3 (0 of 1331) | **no, +17.3** | 130.4 / 179.1 (0 of 1241) | **no, +29.1** |
| m3 pk=3 | 171.6 / 189.6 (894 of 935) | 27.8 / 39.4 (0 of 5676) | yes | 27.6 / 39.1 (0 of 5737) | yes |
| m3 pk=10 | 190.3 / 225.8 (0 of 0) | 223.3 / 254.0 (0 of 0) | **no, +104.0** | 957.2 / 1028.0 (0 of 0) | **no, +878.0** |
| a6 pk=20 | 122.3 / 168.8 (0 of 1332) | 280.6 / 328.5 (231 of 588) | **no, +178.5** | 281.4 / 328.1 (223 of 589) | **no, +178.1** |
| a50 pw=1 | 1816.0 / 2072.0 (0 of 0) | 1848.0 / 2190.8 (0 of 0) | **no, +2040.8** | 1832.0 / 1939.5 (0 of 0) | **no, +1789.5** |

## State vacuum: rfv_num 100% all-visible

Single-client server time (planning + execution, EXPLAIN ANALYZE) / median client time of 5 runs, ms. Matches = today's capped count.

| Cell | Fixture | Matches | S est / true | Page today | Page walk | Page side | Count today | Count probe | Count side | Choice est / true S | Oracle page + count | Adaptive 1c est / true S |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| admin-large pk=2 | 2% independent (band i) | 1001 | 104348 / 7074 | 6.3 / 5.2 | 6.0 / 6.5 | 41.3 / 34.9 | 82.6 / 76.5 | 113.4 / 103.6 | 4.9 / 2.5 | walk+probe / side+side | 7.7 | 110.1 / 37.5 |
| admin-large pk=50 | 2% anti-correlated with updated_at | 1001 | 3896 / 8000 | 35.8 / 28.5 | 917.5 / 828.9 | 40.4 / 38.0 | 69.7 / 54.3 | 774.5 / 699.3 | 4.7 / 2.5 | side+side / side+side | 31.0 | 40.5 / 40.5 |
| admin-large pk=3 | about 49% independent (band ii) | 1001 | 84428 / 171707 | 1.4 / 1.5 | 0.9 / 1.2 | 845.5 / 774.6 | 7.5 / 4.6 | 5.9 / 7.6 | 42.4 / 27.3 | walk+probe / walk+probe | 5.8 | 8.8 / 8.8 |
| a6 pk=2 | 2% independent (band i) | 482 | 104348 / 7074 | 63.9 / 59.3 | 22.1 / 17.8 | 32.6 / 25.6 | 11.9 / 8.4 | 49.2 / 46.4 | 30.6 / 21.8 | walk+probe / side+side | 26.3 | 64.2 / 47.4 |
| a6 pk=50 | 2% anti-correlated with updated_at | 488 | 3896 / 8000 | 36.8 / 36.3 | 227.5 / 222.5 | 31.6 / 25.1 | 8.2 / 5.9 | 50.0 / 45.6 | 30.1 / 22.5 | side+side / side+side | 31.0 | 47.7 / 47.7 |
| a6 pk=3 | about 49% independent (band ii) | 1001 | 84428 / 171707 | 55.7 / 53.6 | 2.7 / 2.6 | 591.2 / 550.1 | 12.4 / 8.1 | 8.7 / 6.0 | 84.2 / 66.7 | walk+probe / walk+probe | 8.7 | 8.7 / 8.7 |
| a6 pk=10 | value only on records no agent sees | 0 | 13005 / 26359 | 38.7 / 32.1 | 236.2 / 232.1 | 98.1 / 91.7 | (12.7 / 8.6) | (52.0 / 47.3) | (95.3 / 89.3) | side+side / walk+probe | 32.1 | 91.7 / 232.1 |
| a50 pk=2 | 2% independent (band i) | 1001 | 104348 / 7074 | 7.8 / 6.5 | 6.7 / 7.8 | 40.7 / 39.1 | 18.7 / 15.4 | 105.1 / 96.0 | 8.7 / 5.0 | walk+probe / side+side | 11.5 | 103.8 / 44.1 |
| a50 pk=50 | 2% anti-correlated with updated_at | 1001 | 3896 / 8000 | 28.1 / 26.7 | 570.8 / 533.2 | 39.8 / 38.2 | 47.1 / 33.6 | 405.3 / 360.0 | 9.1 / 5.7 | side+side / side+side | 32.4 | 43.9 / 43.9 |
| a50 pk=3 | about 49% independent (band ii) | 1001 | 84428 / 171707 | 2.5 / 2.5 | 2.6 / 2.2 | 798.9 / 742.1 | 35.3 / 30.6 | 8.9 / 6.0 | 46.2 / 28.6 | walk+probe / walk+probe | 8.1 | 8.1 / 8.1 |
| a50 pk=10 | value only on records no agent sees | 0 | 13005 / 26359 | 513.7 / 475.3 | 610.7 / 571.4 | 97.3 / 91.7 | (52.5 / 37.0) | (426.6 / 385.5) | (106.2 / 101.3) | side+side / walk+probe | 91.7 | 91.7 / 571.4 |
| m2 pk=2 | 2% independent (band i) | 975 | 104348 / 7074 | 17.6 / 17.9 | 16.3 / 19.0 | 37.3 / 38.0 | 29.4 / 23.4 | 100.7 / 92.5 | 33.6 / 33.3 | walk+probe / side+side | 41.3 | 111.5 / 71.3 |
| m2 pk=50 | 2% anti-correlated with updated_at | 973 | 3896 / 8000 | 31.9 / 31.2 | 304.8 / 294.8 | 37.6 / 35.9 | 15.6 / 12.2 | 98.6 / 89.3 | 30.4 / 27.9 | side+side / side+side | 43.4 | 63.8 / 63.8 |
| m2 pk=3 | about 49% independent (band ii) | 1001 | 84428 / 171707 | 3.5 / 6.0 | 2.0 / 5.8 | 694.1 / 636.8 | 21.3 / 16.1 | 11.3 / 8.2 | 65.3 / 49.0 | walk+probe / walk+probe | 14.1 | 14.1 / 14.1 |
| m2 pk=10 | value only on records no agent sees | 0 | 13005 / 26359 | 76.9 / 62.3 | 293.3 / 327.4 | 108.5 / 106.5 | (20.7 / 16.7) | (110.1 / 99.0) | (111.7 / 107.8) | side+side / walk+probe | 62.3 | 106.5 / 327.4 |
| m3 pk=2 | 2% independent (band i) | 1001 | 104348 / 7074 | 16.1 / 20.0 | 17.1 / 19.9 | 40.9 / 41.8 | 41.1 / 34.0 | 104.8 / 95.9 | 24.9 / 24.0 | walk+probe / side+side | 43.9 | 115.8 / 65.8 |
| m3 pk=50 | 2% anti-correlated with updated_at | 1001 | 3896 / 8000 | 34.5 / 32.4 | 348.3 / 314.4 | 35.3 / 27.6 | 18.6 / 12.9 | 145.0 / 139.9 | 23.0 / 25.0 | side+side / side+side | 40.5 | 52.5 / 52.5 |
| m3 pk=3 | about 49% independent (band ii) | 1001 | 84428 / 171707 | 3.7 / 6.8 | 2.9 / 4.4 | 741.6 / 667.7 | 34.4 / 24.0 | 9.4 / 6.1 | 56.2 / 43.0 | walk+probe / walk+probe | 10.5 | 10.5 / 10.5 |
| m3 pk=10 | value only on records no agent sees | 0 | 13005 / 26359 | 116.9 / 118.8 | 357.9 / 352.5 | 103.6 / 98.2 | (25.1 / 18.3) | (158.8 / 144.0) | (102.8 / 97.7) | side+side / walk+probe | 98.2 | 98.2 / 352.5 |
| a6 pk=20 | narrow ACL, count below the cap | 490 | 8032 / 15578 | 40.0 / 44.9 | 36.1 / 39.5 | 69.7 / 64.0 | 10.3 / 7.7 | 50.9 / 47.7 | 65.0 / 61.4 | side+side / side+side | 47.2 | 125.4 / 125.4 |
| a50 pw=1 | diagnostic: broad value wholly outside the ACL | 0 | 99638 / 199621 | 740.9 / 768.8 | 803.1 / 736.6 | 685.4 / 675.1 | (60.0 / 54.1) | (632.4 / 590.7) | (711.1 / 670.6) | walk+probe / walk+probe | 675.1 | 736.6 / 736.6 |

Counts in parentheses do not run in a request: the page is not full (first-page shortcut).

### 8-client request latency, 20s per arm (ms)

| Cell | today p50 / p95 (count timeouts) | adaptive p50 / p95 (count timeouts) | adaptive ≤ 150 | true-S p50 / p95 (count timeouts) | true-S ≤ 150 |
| --- | --- | --- | --- | --- | --- |
| admin-large pk=2 | 157.7 / 168.7 (921 of 1037) | 161.4 / 172.5 (987 of 991) | **no, +22.5** | 96.6 / 143.8 (0 of 1672) | yes |
| admin-large pk=50 | 280.6 / 331.1 (559 of 574) | 88.5 / 127.9 (0 of 1806) | yes | 87.6 / 125.3 (0 of 1834) | yes |
| admin-large pk=3 | 18.3 / 27.0 (0 of 8598) | 21.2 / 31.1 (0 of 7448) | yes | 21.0 / 31.7 (0 of 7438) | yes |
| a6 pk=2 | 216.7 / 293.0 (0 of 726) | 179.7 / 211.1 (185 of 924) | **no, +61.1** | 129.2 / 177.1 (0 of 1256) | **no, +27.1** |
| a6 pk=50 | 84.1 / 118.3 (0 of 1913) | 122.2 / 169.5 (0 of 1319) | **no, +19.5** | 124.6 / 169.1 (0 of 1294) | **no, +19.1** |
| a6 pk=3 | 203.2 / 291.6 (0 of 761) | 26.5 / 37.5 (0 of 5999) | yes | 26.7 / 41.5 (0 of 5803) | yes |
| a6 pk=10 | 75.1 / 103.5 (0 of 0) | 204.1 / 237.2 (0 of 0) | **no, +87.2** | 507.4 / 589.7 (0 of 0) | **no, +439.7** |
| a50 pk=2 | 91.3 / 122.2 (0 of 1774) | 164.1 / 176.3 (968 of 973) | **no, +26.3** | 99.8 / 140.1 (0 of 1601) | yes |
| a50 pk=50 | 199.7 / 230.3 (349 of 839) | 100.4 / 136.1 (0 of 1607) | yes | 99.1 / 140.1 (0 of 1630) | yes |
| a50 pk=3 | 107.1 / 151.9 (25 of 1473) | 25.3 / 35.6 (0 of 6300) | yes | 24.7 / 35.4 (0 of 6459) | yes |
| a50 pk=10 | 1209.7 / 1328.4 (0 of 0) | 203.1 / 244.0 (0 of 0) | **no, +94.0** | 1371.9 / 1536.9 (0 of 0) | **no, +1386.9** |
| m2 pk=2 | 76.7 / 112.5 (0 of 2074) | 180.0 / 196.0 (856 of 891) | **no, +46.0** | 114.3 / 169.9 (0 of 1388) | **no, +19.9** |
| m2 pk=50 | 70.0 / 100.0 (0 of 2288) | 98.9 / 143.8 (0 of 1610) | yes | 108.5 / 156.5 (0 of 1430) | **no, +6.5** |
| m2 pk=3 | 45.3 / 64.3 (0 of 3515) | 25.3 / 35.8 (0 of 6298) | yes | 24.5 / 34.8 (0 of 6494) | yes |
| m2 pk=10 | 129.1 / 160.2 (0 of 0) | 215.6 / 266.0 (0 of 0) | **no, +116.0** | 651.8 / 741.0 (0 of 0) | **no, +591.0** |
| m3 pk=2 | 106.1 / 150.1 (0 of 1519) | 182.7 / 200.7 (845 of 874) | **no, +50.7** | 132.3 / 181.0 (0 of 1223) | **no, +31.0** |
| m3 pk=50 | 114.6 / 165.5 (0 of 1396) | 125.6 / 180.1 (0 of 1316) | **no, +30.1** | 124.2 / 166.4 (0 of 1311) | **no, +16.4** |
| m3 pk=3 | 83.3 / 116.5 (0 of 1934) | 28.4 / 39.8 (0 of 5609) | yes | 28.0 / 40.1 (0 of 5685) | yes |
| m3 pk=10 | 191.4 / 228.8 (0 of 0) | 223.2 / 268.0 (0 of 0) | **no, +118.0** | 798.0 / 916.0 (0 of 0) | **no, +766.0** |
| a6 pk=20 | 94.7 / 139.8 (0 of 1707) | 261.6 / 305.4 (100 of 633) | **no, +155.4** | 261.5 / 311.8 (121 of 631) | **no, +161.8** |
| a50 pw=1 | 1604.5 / 1827.2 (0 of 0) | 1824.0 / 2032.0 (0 of 0) | **no, +1882.0** | 1861.2 / 1985.0 (0 of 0) | **no, +1835.0** |
