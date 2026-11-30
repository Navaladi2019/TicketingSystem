# TICK-1037 region rows (A2-11)

## Sets (as each row ran)

| Set | Type | \|S\| | m | N̂_e | K* | Shape (A2-5) |
| --- | --- | --- | --- | --- | --- | --- |
| area (\|S\| 10) | ticket | 10 | 220 | 400000 | 3613 | C3 (m <= K*) |
| district (\|S\| 101) | ticket | 101 | 3379 | 400000 | 3613 | C3 (m <= K*) |
| region (\|S\| 1,011) | ticket | 1011 | 37930 | 400000 | 3613 | W0 (m > K*) |
| root (\|S\| 10,111) | ticket | 10111 | 380048 | 400000 | 3613 | W0 (m > K*) |
| district hot | ticket | 101 | 22996 | 400000 | 3613 | W0 (m > K*) |
| district thin | ticket | 101 | 600 | 400000 | 3613 | C3 (m <= K*) |
| uniform m=1001 | ticket | 101 | 1001 | 400000 | 3613 | C3 (m <= K*) |
| uniform m=3000 | ticket | 101 | 3000 | 400000 | 3613 | C3 (m <= K*) |
| uniform m=4500 | ticket | 101 | 4500 | 400000 | 3613 | W0 (m > K*) |
| uniform m=10000 | ticket | 101 | 10000 | 400000 | 3613 | W0 (m > K*) |
| bench_rare at root | bench_rare | 10111 | 500 | 500 | 1000 | A2-5a rare: W0, no probe |
| bench_conc, regions 0-8 (\|S\| 9,099) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111, info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |
| bench_conc, regions 0-8 (\|S\| 9,099), state=new (info) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111), state=new (info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |
| wide 250k, bench_wide at root (\|S\| 10,111), m=0 | bench_wide | 10111 | 0 | 33366 | 1043 | see the shape column of the rows |
| wide 250k, bench_wide at root (\|S\| 10,111), m=500 | bench_wide | 10111 | 500 | 33366 | 1043 | see the shape column of the rows |

## Rows: handler p95 against 150 ms, paired base beside it (1 client)

| Row | Attempt | n | p50 | **p95** | Base n | Base p50 | Base p95 | Δp95 vs base | Net p50 | Floor p50 before / after | Gate | Verdict | Shape (authz_under_list_shape_total) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| region: area (\|S\| 10), agents | 1 | 1020 | 36.05 | **48.34** | 1019 | 22.69 | 30.93 | +17.40 | +13.37 | 0.62 / 1.17 |  | pass | c3 1045 |
| region: area (\|S\| 10), count-only | 1 | 1072 | 33.53 | **45.02** | 1071 | 22.66 | 31.43 | +13.59 | +10.87 | 1.15 / 1.12 |  | pass | c3 1097 |
| region: district (\|S\| 101), agents | 1 | 892 | 45.93 | **57.80** | 891 | 20.38 | 28.38 | +29.41 | +25.55 | 1.14 / 1.55 |  | pass | c3 917 |
| region: district (\|S\| 101), count-only | 1 | 890 | 46.04 | **58.18** | 889 | 20.30 | 28.70 | +29.48 | +25.74 | 1.12 / 1.09 |  | pass | c3 915 |
| region: region (\|S\| 1,011), agents | 1 | 1028 | 35.54 | **47.84** | 1027 | 21.98 | 29.75 | +18.09 | +13.56 | 1.10 / 1.14 |  | pass | walk 1053 |
| region: region (\|S\| 1,011), count-only | 1 | 1025 | 36.09 | **48.56** | 1024 | 21.84 | 29.90 | +18.66 | +14.25 | 1.15 / 1.11 |  | pass | walk 1050 |
| region: root (\|S\| 10,111), agents | 1 | 898 | 39.30 | **61.12** | 897 | 25.06 | 42.08 | +19.04 | +14.24 | 1.12 / 1.82 |  | pass | walk 923 |
| region: root (\|S\| 10,111), count-only | 1 | 631 | 55.83 | **78.73** | 631 | 37.94 | 56.45 | +22.28 | +17.90 | 1.99 / 0.71 |  | pass | walk 656 |
| region: district hot, agents | 1 | 876 | 39.65 | **57.05** | 875 | 25.62 | 38.72 | +18.33 | +14.03 | 0.82 / 1.20 |  | pass | walk 901 |
| region: district hot, count-only | 1 | 885 | 39.22 | **54.74** | 884 | 25.76 | 38.76 | +15.97 | +13.46 | 1.25 / 1.12 |  | pass | walk 910 |
| region: district thin, agents | 1 | 903 | 38.28 | **54.74** | 902 | 24.73 | 37.77 | +16.96 | +13.55 | 1.23 / 1.10 |  | pass | c3 928 |
| region: district thin, count-only | 1 | 876 | 38.80 | **55.42** | 875 | 26.18 | 39.72 | +15.69 | +12.62 | 0.71 / 1.10 |  | pass | c3 901 |
| region: uniform m=1001, agents | 1 | 813 | 42.56 | **60.36** | 812 | 27.99 | 42.11 | +18.25 | +14.58 | 0.60 / 1.09 |  | pass | c3 838 |
| region: uniform m=1001, count-only | 1 | 882 | 39.91 | **54.72** | 881 | 25.47 | 38.74 | +15.98 | +14.44 | 1.16 / 1.08 |  | pass | c3 907 |
| region: uniform m=3000, agents | 1 | 802 | 46.04 | **62.12** | 801 | 26.14 | 38.66 | +23.46 | +19.89 | 1.10 / 0.80 |  | pass | c3 827 |
| region: uniform m=3000, count-only | 1 | 784 | 47.82 | **64.87** | 783 | 26.23 | 38.30 | +26.56 | +21.59 | 1.05 / 1.11 |  | pass | c3 809 |
| region: uniform m=4500, agents | 1 | 878 | 39.84 | **56.28** | 878 | 25.30 | 37.80 | +18.49 | +14.54 | 1.12 / 1.08 |  | pass | walk 903 |
| region: uniform m=4500, count-only | 1 | 787 | 48.42 | **63.93** | 786 | 25.21 | 37.42 | +26.51 | +23.22 | 0.59 / 1.10 |  | pass | walk 812 |
| region: uniform m=10000, agents | 1 | 856 | 40.62 | **56.19** | 856 | 26.16 | 41.17 | +15.02 | +14.46 | 0.62 / 1.11 |  | pass | walk 881 |
| region: uniform m=10000, count-only | 1 | 817 | 44.08 | **59.35** | 817 | 26.80 | 38.94 | +20.42 | +17.28 | 1.17 / 1.07 |  | pass | walk 842 |
| region: bench_rare at root, agents | 1 | 934 | 36.70 | **51.38** | 933 | 24.28 | 34.84 | +16.54 | +12.42 | 1.11 / 1.07 |  | pass | walk 959 |
| region: bench_rare at root, count-only | 1 | 967 | 34.98 | **50.84** | 967 | 23.59 | 34.83 | +16.01 | +11.39 | 1.04 / 1.17 |  | pass | walk 992 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), agents | 1 | 577 | 69.44 | **89.97** | 577 | 30.83 | 46.40 | +43.57 | +38.61 | 1.15 / 1.08 |  | pass | c3 602 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), count-only | 1 | 542 | 79.75 | **97.29** | 541 | 28.42 | 41.16 | +56.13 | +51.33 | 1.16 / 1.17 |  | pass | c3 567 |
| region: bench_conc at root (\|S\| 10,111, info), agents | 1 | 824 | 40.72 | **55.30** | 823 | 29.52 | 40.97 | +14.34 | +11.19 | 1.25 / 1.83 |  | info (not scored) | walk 849 |
| region: bench_conc at root (\|S\| 10,111, info), count-only | 1 | 771 | 44.98 | **60.29** | 771 | 30.43 | 43.35 | +16.94 | +14.55 | 1.15 / 1.14 |  | info (not scored) | walk 796 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), agents | 1 | 495 | 87.73 | **112.55** | 494 | 29.21 | 41.26 | +71.29 | +58.52 | 1.13 / 1.14 |  | info (not scored) | c3 520 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), count-only | 1 | 520 | 83.64 | **101.56** | 519 | 28.83 | 42.62 | +58.95 | +54.81 | 1.15 / 1.16 |  | info (not scored) | c3 545 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), agents | 1 | 539 | 79.23 | **98.31** | 538 | 28.82 | 40.45 | +57.87 | +50.41 | 1.16 / 1.14 |  | info (not scored) | walk 564 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), count-only | 1 | 567 | 75.64 | **93.23** | 567 | 27.44 | 40.84 | +52.39 | +48.20 | 0.97 / 1.31 |  | info (not scored) | walk 592 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, agents | 1 | 559 | 73.53 | **92.54** | 558 | 30.14 | 43.24 | +49.30 | +43.40 | 0.64 / 0.69 |  | pass | c3 584 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, count-only | 1 | 526 | 83.38 | **99.50** | 525 | 28.25 | 39.48 | +60.02 | +55.13 | 1.18 / 1.17 |  | pass | c3 551 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, agents | 1 | 529 | 77.80 | **99.62** | 528 | 31.56 | 43.54 | +56.08 | +46.24 | 1.11 / 1.09 |  | pass | c3 554 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, count-only | 1 | 446 | 97.88 | **119.86** | 445 | 31.77 | 44.63 | +75.22 | +66.10 | 1.01 / 2.27 |  | pass | c3 471 |

## Count plans, wide cell (A3-R2, A4-10)

| Row | Count plan (captured request) |
| --- | --- |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, agents | stmt 8, count 0.836 ms; IOS of records_list_updated: no; regional arm: Index Scan using records_org_unit on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, count-only | stmt 8, count 24.812 ms; IOS of records_list_updated: no; regional arm: Index Scan using records_org_unit on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, agents | stmt 8, count 0.929 ms; IOS of records_list_updated: no; regional arm: Index Scan using records_org_unit on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, count-only | stmt 8, count 101.996 ms; IOS of records_list_updated: no; regional arm: Index Scan using records_org_unit on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
