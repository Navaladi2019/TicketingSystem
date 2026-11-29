# TICK-1214 (T9) smoke, 2026-11-29: unscored

One end-to-end run of `sh scratch/field-index-measured/t9.sh` with
`NAVA_PERF_LIST_SECONDS=2` and `NAVA_PERF_T9_PLAN_SECONDS=1`, outside a bench
window, to check the harness before the scored run. **Not evidence: nothing
here is scored.** The cells are 2 s (n 25 to 480), and the first cells ran
while `task lint` loaded the host (floor before: p50 8.61 ms, gate fails;
after: 1.68 ms). The p95 column is warm-up and contention, not the plan: the
page statements' server time is 2 to 47 ms where p95 reads 140 to 860 ms.

What the smoke checked:
- the phase runs end to end in 21 min (800k seed included) and exits 0;
- the pk fixture matches TICK-1039's counts (3: 200,000; 10: 26,593; 20:
  21,487 with 494 visible to a6; 30: 19,999; 40: 8,000);
- the three partial slot indexes build (40 MB each at 400k filled rows);
- every cell's page statement is captured and EXPLAINed as nava_app under
  force_custom_plan.

Harness bug found and fixed: the U1 table counted only `Index Scan using
<idx>`, so a page that read the slot index through `Bitmap Index Scan on
<idx>` showed as not reading it. Under the bug, the comparison still showed
the partial and full indexes giving the same plan shape in 11 of 11 fixtures
(an early sign for U1, not a score).

The EXPLAIN file (1.3 MB) is not kept.
