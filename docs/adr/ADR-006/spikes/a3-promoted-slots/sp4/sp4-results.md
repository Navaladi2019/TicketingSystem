# SP-4 results (TICK-1213): slot order key, plain index, shape rule, §7 lines 1a and 3

ADR-006-A3 §3 SP-4 and condition §9.1. These are numbers only; the Solution Architect decides. Raw report: `sp4-raw.md`. Plans: `sp4-explain.md`, one `EXPLAIN (ANALYZE, BUFFERS, SETTINGS)` per read cell, run as `nava_app` under forced RLS with `plan_cache_mode = force_custom_plan`. Host: `sp4.host`. Harness: phase `sp4` (`scratch/field-index-measured/sp4.sh`, `internal/server/records_fieldindex_sp4_perf_integration_test.go`).

## Verdicts

| Item | Verdict | Rests on |
| --- | --- | --- |
| **§7 line 1a** (insert with 1 promoted field, tps ≥ 90% of D7) | **pass (provisional)**: 0.954 with the group index only, 0.936 with group + plain (A1-8: within 10% of the line) | (d) insert, 1 promoted, 3 reps per arm |
| **§7 line 3** (delete p95 ≤ 1.15 × D7) | **fail**: 1.441 with the group index only, 1.475 with group + plain. **The stop rule fired** (posted 08:34Z; Solution Architect asked for the erratum) | (d) delete, 3 reps per arm |
| **P-1** (order key `px_list_at`) | **pass for equality on a slot**: on the compiled or single-scan shape, all 12 equality cells read ≤ 51 rows per slot scan except one (a6 pk 40, 475 rows at 94.0 ms; the merge reads 51 there). p95 was 72.6–129.1 ms. R-e's broad case went from 290–559 ms (TICK-1205) to 72.6–108.9 ms. **Ranges and `in` lists are recorded misses** (the plan fetches every match, then sorts): 326–1,108 ms. The unsteered `created_at` sort misses (844.2 ms), which is R-e's remaining scope | (b) S-b1, S-b2, S-b3, S-c2/S-c3 equality; range, `in` and R-e cells |
| **P-2** (plain partial index) | **The reads need it, and it serves them**: the no-ACL broad page reads 51 rows on it, 72.6 ms at 400k and 116.1 ms at 2.78M. **Its write cost is mixed**: line 2a (promoted update) is 1.207 with plain against 1.076 without (provisional fail). Line 1b is 0.904 with plain (provisional pass) against 0.899 without (provisional fail). Line 3 fails in both sets | (b) S-b2, S-b3 no ACL; (d) |
| **P-3** (shape rule, G = 8) | **fail on 1 of 17 pairs**: S-b3 a6 (2.78M). The rule picks the merge at 152.3 ms; compiled reads 129.1 ms, so the merge is neither ≤ 150 nor within 10% of the faster shape. The MCV variant (rule B) fails the same cell. **The compiled shape was faster in all 17 pairs** | (c) |

## (d) Write run: 8 clients, 30 s per cell, 3 alternating reps (D7, group, group + plain; rep 2 reversed), 0 errors in 45 cells

| Line | Op | D7 | Group only (ratio) | Group + plain (ratio) |
| --- | --- | --- | --- | --- |
| 1a | insert, 1 promoted: ops/s | 259.9 [244.5–281.2] | 248.0 [222.0–270.3] (0.954) | 243.2 [210.0–274.8] (0.936) |
| 1b | insert, 3 promoted: ops/s | 214.1 [202.1–228.6] | 192.4 [185.6–198.0] (0.899) | 193.5 [162.4–215.5] (0.904) |
| 2a | update promoted field: p95 ms | 114.7 [85.7–151.9] | 123.4 [97.7–158.3] (1.076) | 138.4 [102.2–176.3] (1.207) |
| 2b | update unrelated field: p95 ms | 117.7 [85.8–139.3] | 91.6 [85.4–101.2] (0.778) | 110.9 [92.8–138.6] (0.943) |
| 3 | delete: p95 ms | 19.9 [19.2–21.3] | 28.7 [18.7–48.5] (1.441) | 29.4 [18.9–49.1] (1.475) |

Ratios are the mean of the 3 reps against D7's mean. Brackets show the range over the reps.

Delete p95 per rep (6,400 deletes per cell, as `nava_app`, one record per tenant transaction, with its `audit.Append` entry; the D4 purge runs):

| Arm | rep 1 | rep 2 | rep 3 | median |
| --- | --- | --- | --- | --- |
| D7 | 21.3 | 19.3 | 19.2 | 19.3 |
| group only | 18.9 | 18.7 | 48.5 | 18.9 |
| group + plain | 49.1 | 18.9 | 20.3 | 20.3 |

**Line 3's miss comes from one cell per slot arm, at about 49 ms.** The other four slot cells read 18.7–20.3 ms, level with D7. On medians the ratios would be 0.98 and 1.05, but the line is the mean and this report does not rescore it. Position in the rep order does not explain the two cells: they are rep 3 (second arm) and rep 1 (third arm). The contention sampler shows no other container above 15% CPU during (d) (08:00–08:34Z). WAL per delete is similar across the arms (12.4–24.6 kB), which is consistent with A3 §7's mechanism (a heap delete adds no index entries). The cause is not identified.

CI-4-style check after (d): `count(*) WHERE px_list_at IS DISTINCT FROM CASE WHEN <any px_* non-null> THEN updated_at END` = **0 of 864,924**. It was also 0 after (a) and after (e).

## (b) Read cells on the P-1/P-2 shapes: line 150 ms, 20 s per cell

Equality cells. Pass means every slot arm reads ≤ 102 rows (51 + ε) and p95 ≤ 150 ms.

| Cell | Compiled p95 (rows/slot scan) | Merge p95 (rows/slot scan) |
| --- | --- | --- |
| S-b1 broad 50% (pk 3), a6 / a25 / a50 | 105.1 (51) / 95.6 (51) / 108.9 (51) | 118.3 (51) / 124.6 (51) / 141.6 (51) |
| S-b1 anti-correlated 2% (pk 40), a6 / a25 / a50 | **94.0 (475)** / 94.0 (51) / 90.2 (51) | 108.2 (51) / 123.0 (51) / 148.0 (51) |
| S-b2 broad 50% (pk 3), no ACL, plain index | 72.6 (51) | - |
| S-b3 broad 50% (pk 3), 2.78M, no ACL / a6 | 116.1 (51) / 129.1 (51) | - / **152.3** (51) |
| S-c2 text eq 2% (tier v2), a50 | 89.9 (51) | **154.9** (51) |
| S-c3 text eq 10% / 20%, a50 | 97.3 (51) / 88.2 (51) | **152.5** / **162.5** (51) |

Range and `in` cells (recorded; a fail here is not worked around):

| Cell | p95 compiled / merge (no ACL: one scan) |
| --- | --- |
| S-b2 `in` 17% (pk 10, 20, 30), no ACL | **710.8** (68,079 rows fetched and sorted) |
| S-c2 num lt 2% / gte 2% / range 2%, a50 | **326.0** / 627.9; 112.5 / 196.1; 119.4 / 190.4 |
| S-c2 text `in` 3 values / num `in` 3 values, a50 | 107.5 / 172.8; 100.3 / 151.7 |
| S-c3 num lt 10% / 20%, a50 | **469.9** / 821.8; **605.1** / 1,202.8 |
| num lt 30%, spread evenly (score < 3000; 181,737 matches): no ACL / a6 | **1,107.9**; **219.0** / 220.1 |
| num lt 30%, anti-correlated (age < 3000; 103,564 matches, the oldest rows): no ACL / a6 | **751.7**; **158.0** / 201.0 |
| R-e: anti-correlated, `sort=-created_at` (not steered), no ACL | **844.2** |

The `score < 3000` match count is above 30% of the seeded type because (d)'s inserts carry `score` and grew the type. `age` is only on seeded rows.

## (c) P-3 rule

Rule A: no ACL means one scan; with an ACL, merge iff the group branch has ≤ 8 groups. Rule B: merge iff groups × 51 < the estimated matches in the visible groups, and groups ≤ 16. Pass: the chosen shape is ≤ 150 ms, or within 10% of the faster shape.

- **Rule A: 16 of 17 pass.** The fail is S-b3 a6.
- **Rule B: 16 of 17 pass.** Same cell. Rule B also picks the merge for a25, where compiled is faster, but both shapes are under 150 ms there.
- **Merge vs compiled:** with `px_list_at` steering, the compiled shape is faster than the per-group merge in every pair, by 13–74 ms on equality cells. A rule of "compiled always" would have passed all 17 pairs here. That is an observation, not a scored rule.

## (e) Sweeps and REINDEX under the live mix

8 clients, 500 ms pause, zone → `px_text_2`.

| Step | Duration | Strongest relation lock | Live p95 (before: 125.1 ms) | D10 (+25%) | WAL | n_dead_tup after |
| --- | --- | --- | --- | --- | --- | --- |
| Demote sweep (to NULL) | 10m10s, 480 batches | RowExclusiveLock | 128.2 | +2.5%, pass | 5.59 GB | 132,869 |
| Promote sweep | 13m49s, 522 batches | RowExclusiveLock | 132.4 | +5.9%, pass | 6.82 GB | 68,943 |
| `REINDEX INDEX CONCURRENTLY` (group index, 400k filled) | 6.8 s | ShareUpdateExclusiveLock | **964.9** | **+671.5%** (7 s window, about 200 ops) | - | - |

- The live mix had no errors. Autovacuum finished on `records` 2m19s after the promote sweep ended.
- **The `REINDEX CONCURRENTLY` window is a finding.** Live p95 rose about 7.7× over its 6.8 s. That cell does not show whether the cause is the build's I/O or its waits. It bears on A3-1's operations note, not on the §7 lines.

## Host gate

- **Before:** no foreign containers; floor p50 0.55 ms (pass); no-filter control admin p95 72.1 ms (pass).
  - **a6 control:** the harness's a6-only control read 92.5 ms. That is not P3-36's control, which is the agent-set `list` scenario. The same control read 88.2 ms on the idle smoke. The 10 s sampler caught one platform blip (postgres 22.6%, frontend 18.3%) at 07:50:31, at the end of that control.
- **After:** floor p50 1.11 ms (pass). The after controls ran on the 2.78M type (a6 125.6 ms, admin 109.0 ms), so they are not comparable to the 73 ms reference.
- **Platform load:** the `multica-*` containers peaked at 88.6% CPU at 09:25–09:37Z, during S-b3's bulk copy (fixture, not scored). That ended before the S-b3 cells ran. No other container was above 15% during (a)–(e)'s scored cells.
- **The run:** one window (CTO grant 07:30–10:30Z), 07:39:07Z to 09:44Z, PR #999 head `07423414`, no `NAVA_PERF_SP4_QUICK`.

## Setup and sizes

- **Data:** 800k seed (TICK-1205's harness and settings: PostgreSQL 16.10, shared_buffers 2 GB, work_mem 4 MB, jit off) and a 400k type.
- **Host:** 16-CPU WSL2 Docker VM.
- **(a) sweeps:** five promotion sweeps, alone with no pause, took 2m27s–2m53s each.
- **Slot indexes:**
  - group: 51–95 MB per slot
  - plain: 43–78 MB per slot

  `records` was 1,580 MB heap and 1,388 MB indexes after the sweeps. The "sizes" line under (a) in `sp4-raw.md` gives each index.
- **Churn before the read cells:** 3.02M updates since the fixture, autovacuum 9 times.
