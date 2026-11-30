# T9: A3-7 band reruns and the 11 pk fixtures on A3-1's partial slot index

TICK-1214, ADR-006-A3 §8 T9, design spike. Plan: PLAN-007-A3 (TICK-1211). Scored in the CTO's window on 2026-11-29 (range 14:00–18:00 UTC, 60 min of bench time). The run started at 14:00:25 UTC and ended at 14:28:25 UTC.

## Setup

| Item | Value |
| --- | --- |
| Commit | `6f95ec37` (PR #1004 head) |
| Harness | `sh scratch/field-index-measured/t9.sh`: `TestFieldIndexPerf800k`, phase `t9` |
| Data | 800k records, one 400k ticket type, 8 clients, 20 s per cell, real handler, as `nava_app` under forced RLS with `plan_cache_mode = force_custom_plan` |
| PostgreSQL | 16.10 in Docker. `shared_buffers` 2.5 GB, `work_mem` 4 MB, `random_page_cost` 4, `jit` off, fsync on |
| Host | Windows 11 (MINGW64_NT-10.0-26300), Docker 29.9.3, WSL2 VM with 16 CPUs and 24.5 GiB |
| Harness database | `nava-fiperf-pg-5418` |
| Other containers | `multica-backend-1`, `multica-frontend-1`, `multica-postgres-1` (the platform; the harness allows them). No `nava-*` or bench containers. A native Windows `postgres.exe` service was resident. |
| Gate (TICK-1009) | Floor p50 0.59 ms before and 2.19 ms after (≤ 3 ms): **passes**. No foreign containers before or after. The queue was held under the CTO's exclusive grant. 0 errors and 0 timeouts in every cell. |

**Host offset (read before the scores).** The gate passed, but the no-filter list controls are about twice TICK-1009's on the same harness:

| Control | This run, before / after | TICK-1009 (2026-11-28) |
| --- | --- | --- |
| Agents' ACL, p95 | 97.0 / 112.2 ms | 52.3 / 67.5 ms |
| No ACL, p95 | 108.5 / 111.6 ms | 46.3 / 51.2 ms |

Single-run server times and plans match the earlier runs. For example, S1 `num lt` 5% no ACL has a 128.0 ms page here against 152.8 ms then, with the same plan. The pk broad a6 cell has a 40.1 ms page against 44.2 ms then, with the same plan. So the extra time is in the request path, not in PostgreSQL. `multica-postgres-1` used 5–13% CPU through the run (see `contention.txt`). Each verdict below says whether it survives subtracting this offset (about +45 ms with an ACL, about +60 ms without, from the controls).

## Verdicts

Scoring follows A1-8: within 10% of the line is provisional.

- **Band (i″), 2–5% without an ACL: MISS. 2–5% no-ACL moves under band (iii). It gets no higher line.**
  - `num lt` 5%: **445.4 ms** against 350. TICK-1009 measured 358.3.
  - `text eq` 5%: 348.8 ms, a provisional pass.
  - Still over the line after the offset (provisional): 445.4 − 62.2 (the no-ACL control's offset, 108.5 − 46.3) = 383.2, within 10% of 350. Subtracting p95 values is only a rough estimate. Both page plans fan out over every match by `records_pkey` (20,292 and 20,087 inner loops, about 125 ms server time), as in TICK-1009.
- **Band (i′), 5% with a narrowing ACL at broader visibility: HOLDS at 350 ms.**
  - Agents seeing 26%: 137.7 (`num lt`) and 160.0 (`text eq`) ms.
  - Agents seeing 50%: 132.4 (`num lt`) and 137.4 (`text eq`) ms.
  - Robust: a pass on a slower host.
- **Band (i), 0.5–2% at a26 and a50: HOLDS at 350 ms.**
  - `num lt` 0.5%: 240.2 ms (26% visible) and 243.9 ms (50% visible).
  - `text in (o1, o2)` **0.47%**: 262.2 and 159.2 ms. This is a stand-in, because the seed has no 0.5% `text eq` value. It is not rounded to 0.5%.
  - Robust: a pass on a slower host.
- **U1 (the partial `WHERE px_<s> IS NOT NULL` index is matched as the full one was): HOLDS. No STOP.**
  - The partial index is read wherever a full index with the same key is (11 of 11). Page plans match node for node in 10 of 11, with buffers within 4%. In the 11th (`19,999 invisible side rows`, a6), only a 0-row inner node differs: `records_list_assignee` under the partial index, `records` under the full one. The raw report's `Same` column (renamed `Same index choice` in the harness) checks only that both runs made the same index choice, not the plan shape.
  - 10 fixtures read the slot index. In the 11th (broad 50%, a50), the planner reads neither index and walks `records_list_updated` 51 rows, under both indexes.
  - Unaffected by the offset, because this is a plan question.
- **U2 (arm (b)+group holds 150 ms at 10% and 20% with an ACL): NOT MET.** 8 of 12 cells pass. All 4 misses have the same mechanism: the page reads every visible match from the slot index and then sorts it. The key `(px, assignment_group_id, updated_at DESC, id DESC)` is ordered only within one value and one group, so a range, or an equality across 13–25 groups, cannot stop at 51 rows. The cost grows with the visible matches:
  - `num lt` 10%, 26% visible: **201.7 ms**. The page reads 10,449 matches, 45.9 ms server time. Still over the line after the offset (provisional, ≈ 157).
  - `text eq` 10%, 50% visible: **199.8 ms**. It reads 19,908, 48.0 ms. Still over the line after the offset (provisional, ≈ 155). TICK-1205 S-c3 measured the same cell at 103.9 ms, when the planner chose `records_list_updated`. The planner's choice flips between runs.
  - `text eq` 10%, 26% visible: 168.9 ms. It reads 10,278. Offset-sensitive (≈ 124).
  - `num lt` 20%, 6% visible: 161.8 ms, provisional. It reads 4,853. Offset-sensitive (≈ 117).

  The passes (118.1–144.2 ms) are the cells where the planner walks `records_list_updated` (51 rows) or reads 2,355–4,857 matches. At about 4,850 matches the cells sit on the line: `text eq` 20% at 6% passes at 134.6 ms, and `num lt` 20% at 6% misses provisionally at 161.8 ms. This is the "every visible match then sort" class that A3-7 records as R-e for broad values. Its candidate fixes are P-1 (steered order key) and the per-group merge (SP-4). It does **not** change A3-1's columns or the partial index shape, which U1 confirms.
- **Cell 5, the 11 pk fixtures on the partial slot index: 9 of 11 at 150 ms (27–131 ms in TICK-1039 on the full index, 11 of 11).** The two misses are offset-sensitive:
  - broad 50%, a6: **193.2 ms**. The plan and server time match TICK-1039's 131.3 ms pass (15,482 rows read, 40.1 ms against 44.2 ms).
  - anti-correlated 2%, no ACL: **155.4 ms**, a provisional miss. Same plan as TICK-1039's 76.6 ms pass (8,000 rows read; 33.6 ms against 21.1 ms server time).
  - Range of all 11: 48.6–193.2 ms.
- **U5 (non-group ACL shapes): partly measured.**
  - P3-36's requester / assignee / shared branch alone, as the heavy requesters on the partial slot index, passes at 150 ms: 121.4 ms (pk 40) and 117.4 ms (pk 3).
  - **ADR-010's region shape is not in this fixture and is unmeasured** (not a pass). U5 stays a recorded residual for region rules.

## What changes

- **A3-7 (i″):** 2–5% without an ACL moves under band (iii). That means a measured miss on side tables, with promotion as the remedy, under the rule as written.
- **A3-7 (i) and (i′):** they hold at 350 ms at 26% and 50% visible. The "≤ 6% visible" condition on (i′) can be widened to 50% on this evidence. The 0.5% text value was measured as `text in` at 0.47%.
- **A3-1:** U1 holds, so the partial index stays as specified. The T1 migration needs no change from T9.
- **A3-7 "a promoted field has a target of 150 ms in every band":** U2 shows it does not hold for 10% with 26–50% visible, or for 20% with 6% visible, when the planner reads the slot index. Two misses are still over the line after the offset is removed (provisional). This belongs to the Solution Architect: either an erratum that records it under R-e and points at P-1 and the per-group merge (SP-4), or SP-4's result first.
- **Cell 5's two misses and U2's two offset-sensitive misses** need a rerun on a host whose no-filter control is back near TICK-1009's (≤ 80.3 ms, the TICK-1205 control gate) before they count as misses of the shape. Their plans equal the earlier passes.

## Decision (Solution Architect, TICK-1214, 2026-11-29 14:33Z)

**No A3-7 erratum now.** T9 does not block T1.
- The two U2 misses still over the line after the offset go into the A3 results erratum that §9.2 already requires once SP-4 has scored. The Solution Architect writes it as one document.
- That erratum widens R-e's scope to mid-band with an ACL, where the slot index returns every visible match before a top-N sort. It names SP-4's fix if one passes; otherwise the fallback is A1-7 S2's visible-set cap, keeping the A1-4 slow-list log with `storage = slot`.
- U1 holds, and A3-1's columns and index are unchanged.
- U5's region shape goes into the erratum as an open item.

**Reruns move to SP-4's next window (TICK-1213), on a host whose no-filter control is ≤ 80.3 ms.** They do not gate T1. The cells are cell 5's 2 misses and all 4 U2 misses. SP-4 also scores (b) and (c) on `num lt` 10% at a26 and `text eq` 10% at a50.

## Files

- `raw.md`: the run's report, with every cell, plan summary and control.
- `explain.md`: one `EXPLAIN (ANALYZE, BUFFERS, SETTINGS)` as `nava_app` per cell and per captured statement, including the full-index plan captures for U1.
- `host.txt`: the host record. `contention.txt`: the other containers' CPU every 10 s.

The 2026-11-29 smoke (`scratch/field-index-measured/t9-smoke-2026-11-29/`) validated the harness only. None of its numbers are used here.
