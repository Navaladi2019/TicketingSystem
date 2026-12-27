**TRIAL on small data: it shows that the harness works. None of its times is a result.**

### create, gaps, large tenant: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Difference, ms | 95% interval | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, no row | 8 of 0.2 s | 34 / 33 | 72.0 / 75.1 | **+3.06** | -105.01 to +3.06 | 0 | (trial) |
| today / today | 8 of 0.2 s | 26 / 28 | 132.9 / 90.7 | **-42.15** | -70.82 to -4.08 | 0 | (the noise) |
| today / 0 handlers, 10 false | 8 of 0.2 s | 27 / 32 | 148.8 / 128.1 | **-20.69** | -107.47 to +22.63 | 0 | (trial) |

- Flagged: today / 0 handlers, no row: slow host probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1
- Flagged: today / today: slow host probe; slow storage probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1
- Flagged: today / 0 handlers, 10 false: slow host probe; slow storage probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1

### create, gaps, small tenants: 0 handlers against today, in pairs

| Pair | Blocks | Saves, today / other | p95 ms, today / other | Difference, ms | 95% interval | Failed | Line: at most 1 ms |
|---|---|---|---|---|---|---|---|
| today / 0 handlers, no row | 8 of 0.2 s | 23 / 19 | 111.8 / 156.2 | **+44.38** | +31.37 to +44.38 | 0 | (trial) |
| today / today | 8 of 0.2 s | 22 / 17 | 143.5 / 167.9 | **+24.46** | +2.88 to +24.46 | 0 | (the noise) |
| today / 0 handlers, 10 false | 8 of 0.2 s | 35 / 30 | 114.3 / 92.1 | **-22.29** | -47.64 to +47.95 | 0 | (trial) |

- Flagged: today / 0 handlers, no row: slow host probe; slow storage probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1 tick1725-pg
- Flagged: today / today: slow host probe; slow storage probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1 tick1725-pg
- Flagged: today / 0 handlers, 10 false: slow host probe; slow storage probe; other containers: nava-keycloak-1 nava-nava-groupsync-1 nava-nava-onboard-1 nava-nava-purge-1 nava-otel-collector-1 nava-temporal-1 tick1725-pg

