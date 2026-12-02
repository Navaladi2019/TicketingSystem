# TICK-1101 filtered region rows, 2026-12-02 07:49-08:17Z (PR #1023 at 96e07a1e)

```
### 2026-12-02T07:49:09Z postgres:16.10
### host: MINGW64_NT-10.0-26300; docker 29.9.3
### docker VM: 16 CPUs, 26260877312 bytes, kernel 5.15.167.4-microsoft-standard-WSL2
### other containers at start: multica-backend-1 multica-frontend-1 multica-postgres-1 
contention sampler: 163 samples, no foreign container, longest gap 11 s
REGION branch field on bench_conc: ready, 20000 side rows, 215 on ou-9103
REGION estimate bench_conc: N̂_e 20000, K* 1000
REGION setup (tree, closure, sets, bench_rare, bench_conc, VACUUM FULL, refresh, ACLs): 9m18s
```


## Sets (as each row ran)

| Set | Type | \|S\| | m | N̂_e | K* | Shape (A2-5) |
| --- | --- | --- | --- | --- | --- | --- |
| bench_conc, regions 0-8 (\|S\| 9,099) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111, info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |
| bench_conc, regions 0-8 (\|S\| 9,099), state=new (info) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111), state=new (info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |
| bench_conc, regions 0-8 (\|S\| 9,099), branch+state=new (info) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111), branch+state=new (info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |
| bench_conc, regions 0-8 (\|S\| 9,099), branch (info) | bench_conc | 9099 | 0 | 20000 | 1000 | C3 (m <= K*) |
| bench_conc at root (\|S\| 10,111), branch (info) | bench_conc | 10111 | 20000 | 20000 | 1000 | W0 (m > K*) |

## Rows: handler p95 against 150 ms, paired base beside it (1 client)

| Row | Attempt | n | p50 | **p95** | Base n | Base p50 | Base p95 | Δp95 vs base | Net p50 | Floor p50 before / after | Gate | Verdict | Shape (authz_under_list_shape_total) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| region: bench_conc, regions 0-8 (\|S\| 9,099), agents | 1 | 728 | 51.58 | **76.31** | 727 | 24.53 | 43.65 | +32.66 | +27.05 | 1.11 / 1.30 |  | pass | records 753 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), count-only | 1 | 897 | 38.57 | **60.01** | 896 | 22.98 | 37.83 | +22.18 | +15.58 | 1.28 / 1.61 |  | pass | records 922 |
| region: bench_conc at root (\|S\| 10,111, info), agents | 1 | 888 | 37.08 | **59.04** | 888 | 24.13 | 39.59 | +19.46 | +12.95 | 1.09 / 1.11 |  | info (not scored) | records 913 |
| region: bench_conc at root (\|S\| 10,111, info), count-only | 1 | 870 | 39.41 | **60.71** | 869 | 24.57 | 38.75 | +21.96 | +14.84 | 1.09 / 1.13 |  | info (not scored) | records 895 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), agents | 1 | 983 | 36.30 | **52.51** | 982 | 20.00 | 32.08 | +20.43 | +16.30 | 1.19 / 0.78 |  | info (not scored) | records 1008 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), state=new (info), count-only | 1 | 1240 | 25.30 | **37.93** | 1240 | 19.09 | 32.36 | +5.57 | +6.21 | 0.63 / 0.68 |  | info (not scored) | records 1265 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), agents | 1 | 920 | 37.82 | **71.52** | 920 | 19.63 | 38.17 | +33.35 | +18.19 | 0.68 / 0.81 |  | info (not scored) | records 945 |
| region: bench_conc at root (\|S\| 10,111), state=new (info), count-only | 1 | 975 | 36.78 | **54.44** | 974 | 19.70 | 33.16 | +21.28 | +17.08 | 0.64 / 1.18 |  | info (not scored) | records 1000 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), branch+state=new (info), agents | 1 | 1110 | 30.79 | **51.08** | 1109 | 17.48 | 30.88 | +20.19 | +13.31 | 1.12 / 1.18 |  | info (not scored) | records 1135 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), branch+state=new (info), count-only | 1 | 1175 | 28.83 | **47.66** | 1175 | 16.58 | 29.95 | +17.71 | +12.25 | 1.13 / 1.10 |  | info (not scored) | records 1200 |
| region: bench_conc at root (\|S\| 10,111), branch+state=new (info), agents | 1 | 1049 | 33.70 | **52.55** | 1049 | 18.45 | 29.57 | +22.98 | +15.26 | 0.61 / 1.19 |  | info (not scored) | records 1074 |
| region: bench_conc at root (\|S\| 10,111), branch+state=new (info), count-only | 1 | 1079 | 32.78 | **50.59** | 1079 | 18.24 | 30.04 | +20.55 | +14.54 | 0.58 / 1.17 |  | info (not scored) | records 1104 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), branch (info), agents | 1 | 819 | 45.66 | **65.20** | 818 | 22.83 | 36.01 | +29.19 | +22.84 | 1.11 / 0.75 |  | info (not scored) | records 844 |
| region: bench_conc, regions 0-8 (\|S\| 9,099), branch (info), count-only | 1 | 873 | 40.18 | **63.39** | 872 | 22.50 | 36.21 | +27.18 | +17.68 | 0.67 / 1.17 |  | info (not scored) | records 898 |
| region: bench_conc at root (\|S\| 10,111), branch (info), agents | 1 | 569 | 72.20 | **102.93** | 568 | 24.40 | 42.63 | +60.30 | +47.80 | 0.71 / 1.16 |  | info (not scored) | records 594 |
| region: bench_conc at root (\|S\| 10,111), branch (info), count-only | 1 | 591 | 69.63 | **95.77** | 591 | 25.36 | 41.10 | +54.67 | +44.27 | 1.05 / 1.20 |  | info (not scored) | records 616 |


## Plan summary (statements 10 = page, 12 = count; regional arm's bitmap and the closure subplan, rows x loops)

```
bench_conc, regions 0-8 (|S| 9,099), branch+state=new (info), agents
    S8:closure 1011x9 | S8 4.054 ms | S10:records_list_state 982x1 | S10:closure 9099x1 | S10 6.564 ms
bench_conc, regions 0-8 (|S| 9,099), branch+state=new (info), count-only
    S8:closure 1011x9 | S8 3.595 ms | S10:records_list_state 982x1 | S10:closure 9099x1 | S10 3.815 ms
bench_conc at root (|S| 10,111), branch+state=new (info), agents
    S8:closure 10111x1 | S8 4.336 ms | S10:records_list_state 982x1 | S10:closure 10111x1 | S10 5.713 ms
bench_conc at root (|S| 10,111), branch+state=new (info), count-only
    S8:closure 10111x1 | S8 3.339 ms | S10:records_list_state 982x1 | S10:closure 10111x1 | S10 4.727 ms
bench_conc, regions 0-8 (|S| 9,099), branch (info), agents
    S8:closure 1011x9 | S8 3.656 ms | S10:records_list_group_state 1236x1 | S10:records_number_key 20000x1 | S10:closure 9099x1 | S10 12.158 ms
bench_conc, regions 0-8 (|S| 9,099), branch (info), count-only
    S8:closure 1011x9 | S8 3.333 ms | S10:records_number_key 20000x1 | S10:closure 9099x1 | S10 10.321 ms
bench_conc at root (|S| 10,111), branch (info), agents
    S8:closure 10111x1 | S8 3.621 ms | S10:records_list_group_state 1236x1 | S10:records_number_key 20000x1 | S10:closure 10111x1 | S10 14.710 ms | S12:records_number_key 20000x1 | S12:closure 10111x1 | S12 13.746 ms
bench_conc at root (|S| 10,111), branch (info), count-only
    S8:closure 10111x1 | S8 3.290 ms | S10:records_number_key 20000x1 | S10:closure 10111x1 | S10 13.627 ms | S12:records_number_key 20000x1 | S12:closure 10111x1 | S12 13.278 ms
```
