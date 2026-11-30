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
| region: area (\|S\| 10), agents | 1 | 853 | 39.42 | **57.42** | 852 | 27.58 | 40.97 | +16.45 | +11.84 | 1.11 / 0.88 |  | pass | c3 878 |
| region: area (\|S\| 10), count-only | 1 | 928 | 36.57 | **49.64** | 928 | 25.61 | 37.39 | +12.24 | +10.96 | 1.10 / 1.14 |  | pass | c3 953 |
| region: district (\|S\| 101), agents | 1 | 768 | 49.07 | **64.11** | 768 | 26.53 | 37.89 | +26.22 | +22.54 | 1.20 / 1.11 |  | pass | c3 793 |
| region: district (\|S\| 101), count-only | 1 | 759 | 48.91 | **65.60** | 758 | 27.17 | 39.98 | +25.62 | +21.74 | 1.10 / 0.57 |  | pass | c3 784 |
| region: region (\|S\| 1,011), agents | 1 | 842 | 40.78 | **54.47** | 841 | 27.76 | 39.85 | +14.62 | +13.02 | 1.05 / 1.32 |  | pass | walk 867 |
| region: region (\|S\| 1,011), count-only | 1 | 884 | 38.78 | **53.60** | 884 | 26.27 | 38.13 | +15.47 | +12.51 | 1.12 / 1.10 |  | pass | walk 909 |
| region: root (\|S\| 10,111), agents | 1 | 899 | 37.25 | **52.85** | 898 | 25.80 | 38.09 | +14.76 | +11.45 | 1.11 / 0.96 |  | pass | walk 924 |
| region: root (\|S\| 10,111), count-only | 1 | 906 | 37.54 | **50.97** | 906 | 25.84 | 38.34 | +12.63 | +11.70 | 0.71 / 1.13 |  | pass | walk 931 |
| region: district hot, agents | 1 | 896 | 38.06 | **52.59** | 896 | 26.30 | 37.93 | +14.66 | +11.75 | 1.19 / 1.12 |  | pass | walk 921 |
| region: district hot, count-only | 1 | 847 | 41.16 | **56.04** | 846 | 27.29 | 39.42 | +16.62 | +13.88 | 1.16 / 1.09 |  | pass | walk 872 |
| region: district thin, agents | 1 | 858 | 40.17 | **55.94** | 857 | 27.05 | 39.58 | +16.36 | +13.12 | 1.12 / 1.06 |  | pass | c3 883 |
| region: district thin, count-only | 1 | 834 | 41.16 | **56.36** | 833 | 28.18 | 41.78 | +14.57 | +12.99 | 0.84 / 1.09 |  | pass | c3 859 |
| region: uniform m=1001, agents | 1 | 808 | 43.02 | **59.66** | 808 | 28.18 | 40.10 | +19.56 | +14.84 | 0.85 / 1.13 |  | pass | c3 833 |
| region: uniform m=1001, count-only | 1 | 812 | 43.54 | **58.21** | 811 | 28.41 | 40.72 | +17.49 | +15.13 | 1.15 / 1.10 |  | pass | c3 837 |
| region: uniform m=3000, agents | 1 | 733 | 50.47 | **64.90** | 732 | 28.74 | 40.89 | +24.01 | +21.73 | 1.16 / 1.13 |  | pass | c3 758 |
| region: uniform m=3000, count-only | 1 | 720 | 51.91 | **68.30** | 719 | 28.76 | 41.52 | +26.78 | +23.15 | 1.12 / 0.77 |  | pass | c3 745 |
| region: uniform m=4500, agents | 1 | 826 | 42.27 | **56.75** | 825 | 27.77 | 39.58 | +17.17 | +14.50 | 1.12 / 1.27 |  | pass | walk 851 |
| region: uniform m=4500, count-only | 1 | 752 | 49.85 | **64.30** | 751 | 27.68 | 39.48 | +24.82 | +22.17 | 1.10 / 1.11 |  | pass | walk 777 |
| region: uniform m=10000, agents | 1 | 890 | 38.81 | **53.29** | 889 | 25.97 | 36.98 | +16.30 | +12.84 | 0.81 / 0.72 |  | pass | walk 915 |
| region: uniform m=10000, count-only | 1 | 836 | 43.29 | **57.86** | 835 | 25.98 | 38.22 | +19.65 | +17.31 | 1.23 / 1.16 |  | pass | walk 861 |
| region: bench_rare at root, agents | 1 | 1042 | 34.70 | **49.58** | 1041 | 19.76 | 30.29 | +19.29 | +14.94 | 1.24 / 1.06 |  | pass | walk 1067 |
| region: bench_rare at root, count-only | 1 | 1027 | 35.81 | **48.94** | 1026 | 20.05 | 31.24 | +17.70 | +15.76 | 1.13 / 1.11 |  | pass | walk 1052 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), agents | 1 | 625 | 63.01 | **78.71** | 625 | 30.41 | 42.62 | +36.09 | +32.60 | 1.13 / 1.13 |  | pass | records 650 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), count-only | 1 | 779 | 47.87 | **62.05** | 778 | 26.50 | 38.10 | +23.95 | +21.37 | 1.11 / 1.13 |  | pass | records 804 |
| region: bench_conc at root (\|S\| 10,111, info), agents | 1 | 728 | 48.67 | **63.45** | 728 | 31.02 | 44.40 | +19.04 | +17.66 | 1.12 / 1.15 |  | info (not scored) | records 753 |
| region: bench_conc at root (\|S\| 10,111, info), count-only | 1 | 679 | 52.23 | **73.67** | 678 | 32.10 | 47.07 | +26.60 | +20.13 | 1.34 / 0.96 |  | info (not scored) | records 704 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), agents | 1 | 761 | 48.49 | **66.75** | 760 | 27.50 | 41.22 | +25.53 | +20.98 | 1.07 / 0.62 |  | info (not scored) | records 786 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), count-only | 1 | 961 | 34.04 | **47.23** | 961 | 25.94 | 39.30 | +7.93 | +8.10 | 1.10 / 0.77 |  | info (not scored) | records 986 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), agents | 1 | 706 | 53.23 | **71.16** | 705 | 29.29 | 40.88 | +30.29 | +23.94 | 1.11 / 1.13 |  | info (not scored) | records 731 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), count-only | 1 | 726 | 51.39 | **68.82** | 725 | 28.07 | 41.26 | +27.55 | +23.32 | 1.10 / 1.23 |  | info (not scored) | records 751 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, agents | 1 | 430 | 101.65 | **124.73** | 429 | 34.34 | 47.51 | +77.22 | +67.31 | 1.13 / 1.30 |  | pass | records 455 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, count-only | 1 | 535 | 78.65 | **100.08** | 534 | 30.60 | 43.48 | +56.60 | +48.05 | 1.10 / 0.77 |  | pass | records 560 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, agents | 1 | 730 | 49.28 | **63.35** | 730 | 30.18 | 42.06 | +21.29 | +19.10 | 1.03 / 1.18 |  | pass | records 755 |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, count-only | 1 | 507 | 84.42 | **102.96** | 506 | 30.56 | 42.43 | +60.53 | +53.86 | 1.18 / 1.10 |  | pass | records 532 |

## Count plans, wide cell (A3-R2, A4-10)

| Row | Count plan (captured request) |
| --- | --- |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, agents | stmt 9, count 0.959 ms; IOS of records_list_updated: no; regional arm: Bitmap Heap Scan on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=0, count-only | no list count statement (A2-4: the count is skipped) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, agents | stmt 9, count 0.787 ms; IOS of records_list_updated: no; regional arm: Bitmap Heap Scan on records; Index Cond starts with tenant_id: yes; rows read 0 (N̂_e 33366) |
| region: wide 250k, bench_wide at root (\|S\| 10,111), m=500, count-only | stmt 9, count 36.256 ms; IOS of records_list_updated: no; regional arm: Bitmap Heap Scan on records; Index Cond starts with tenant_id: yes; rows read 33366 (N̂_e 33366) |
