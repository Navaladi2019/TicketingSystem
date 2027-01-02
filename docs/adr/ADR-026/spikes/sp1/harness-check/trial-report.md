**TRIAL on small data: it shows that the harness works. None of its times is a result.**

### create, gaps, large tenant: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 8 of 0.2 s | 86 / 92 | 42.3 / 32.6 | **-9.64 (-22.8%)** | -11.33 to +4.83 | 0 | (trial) |
| today / 0 handlers, no row | 8 of 0.2 s | 104 / 118 | 28.3 / 18.1 | **-10.19 (-36.0%)** | -12.92 to -8.04 | 0 | (trial) |
| today / today | 8 of 0.2 s | 78 / 93 | 46.6 / 22.2 | **-24.41 (-52.4%)** | -31.33 to -0.89 | 0 | (the noise) |


### create, gaps, small tenants: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Added p95, ms (%) | 95% interval, ms | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, 10 false | 8 of 0.2 s | 108 / 103 | 18.5 / 20.5 | **+1.95 (+10.5%)** | -1.06 to +1.98 | 0 | (trial) |
| today / 0 handlers, no row | 8 of 0.2 s | 93 / 100 | 36.1 / 20.8 | **-15.23 (-42.2%)** | -15.23 to -6.60 | 0 | (trial) |
| today / today | 8 of 0.2 s | 108 / 106 | 19.8 / 19.4 | **-0.42 (-2.1%)** | -1.65 to +2.62 | 0 | (the noise) |


