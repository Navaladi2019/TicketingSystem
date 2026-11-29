# TICK-1105 step 9 floor probe, 2026-11-28 23:17-23:22Z (sh benchtools/probe.sh 300)

```
23:17:51 window p50 1.01 ms (n=10728)
23:18:01 window p50 1.09 ms (n=10205)
23:18:11 window p50 1.10 ms (n=10148)
23:18:21 window p50 1.09 ms (n=10140)
23:18:31 window p50 1.09 ms (n=10106)
23:18:41 window p50 0.88 ms (n=10926)
23:18:51 window p50 0.81 ms (n=10924)
23:19:01 window p50 1.11 ms (n=9118)
23:19:11 window p50 0.84 ms (n=10869)
23:19:21 window p50 0.71 ms (n=11118)
23:19:31 window p50 1.10 ms (n=10042)
23:19:41 window p50 0.77 ms (n=11252)
23:19:51 window p50 0.66 ms (n=11744)
23:20:01 window p50 1.09 ms (n=9918)
23:20:11 window p50 0.69 ms (n=11602)
23:20:21 window p50 1.08 ms (n=10392)
23:20:31 window p50 0.82 ms (n=11076)
23:20:41 window p50 1.07 ms (n=10208)
23:20:51 window p50 0.96 ms (n=10848)
23:21:01 window p50 1.03 ms (n=10474)
23:21:11 window p50 1.10 ms (n=9811)
23:21:21 window p50 1.10 ms (n=10109)
23:21:31 window p50 1.10 ms (n=9578)
23:21:41 window p50 1.08 ms (n=10471)
23:21:51 window p50 1.06 ms (n=10457)
23:22:01 window p50 1.05 ms (n=10483)
23:22:11 window p50 1.08 ms (n=10263)
23:22:21 window p50 1.11 ms (n=9956)
23:22:31 window p50 0.89 ms (n=10852)
23:22:41 window p50 0.84 ms (n=11188)
PROBE PASS: median of 30 window p50s = 1.07 ms (gate 3 ms), min 0.66, max 1.11
```

## Void rules (python -I gaps.py <out>.contention <run>.log)

### control

```
gaps>30s: 0; timeouts: 0
ORDER OK: wide setup (log line 92) after the last TICK-1037 result (line 91)
```

### main

```
gaps>30s: 0; timeouts: 0
ORDER OK: wide setup (log line 92) after the last TICK-1037 result (line 91)
```

