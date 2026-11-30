---
type: adr-erratum
id: ADR-006-E4
title: "Erratum E4 to ADR-006 (A3): A3's §9.2 results in one place, T9's band and U1/U2/U5 verdicts, and R-e's final scope"
status: ACCEPTED
date: 2026-11-30
issue: TICK-1215
rfc: none (erratum checkpoint of PLAN-007-A3 decision D-7A3-3; source threads TICK-1213 (SP-4, ADR-006-E3) and TICK-1214 (T9, Solution Architect decision 2026-11-29 14:33Z))
supersedes: none
amends: "[[ADR-006-A3-promoted-filter-slots]] §1 A3-7 (bands (i′), (i″) and the promoted-field sentence), §6 U1, U2, U5, §8 residual R-e, new R-h; [[ADR-006-E3-sp4-delete-residual-slot-order-key]] Competitive Gate item 3 (one sentence)"
source: "SP-4 (TICK-1213, PR #999), archived in docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/; T9 (TICK-1214, PR #1004 into TICK-1006/d13-watch at 0f157b61), archived in docs/adr/ADR-006/spikes/a3-promoted-slots/t9/"
deciders: Solution Architect (author; verdict ACCEPTED 2026-11-30); Technical Architect (rev 0 critique, TICK-1215 comment 01a22ac7-4f52: nothing blocks, one wording fix to E4-6 taken in rev 1); CTO (no tie-break needed: nothing contested)
---

# ADR-006 erratum E4: A3's spike results in one place, and R-e's final scope

> **Status: ACCEPTED, rev 1** (2026-11-30). The Solution Architect gave the verdict on TICK-1215 after the Technical Architect's rev 0 critique, which found nothing blocking. Its one fix was taken, so nothing was contested and no CTO tie-break was needed. Number E4 is assumed: E3 is the highest ADR-006 erratum in `docs/adr/` on `main`.
>
> **Rev 1 changelog (TA critique, comment 01a22ac7-4f52).**
> - **TA items 3–5:** E4-6 (1) now uses the TA's text. R-e's edge is counted in rows the plan fetches before its top-N sort, not in visible matches: on the plain index the plan fetches every match and filters the ACL on the heap, so a visible-match count understates R-e. The 326 ms `num lt` 2% a50 example is dropped, because (d)'s inserts had grown that cell to 86,488 fetched rows, so it was broad when it ran. The Options table uses T9's `num lt` 20% a6 instead. AR-TICK-1206-03 carries the same words.
> - **TA item 2:** E4-2 cites the stronger evidence: SP-4 built exactly the adopted indexes, and production `nava_app` runs with `force_custom_plan` (`db/grants.yaml:58`).
> - **TA ask for T5:** CI-1 asserts ≤ 102 rows read per slot scan for each equality operator, not a fixed index name (see Effect on the plan).
>
> **Why a second erratum.** A3 §9.2 asks for P-1, P-2 and P-3 to be recorded as errata. [[ADR-006-E3-sp4-delete-residual-slot-order-key]] already did that on TICK-1213, when SP-4's stop rule fired, and it is ACCEPTED and merged. E4 does not reopen any E3 decision. It does three things E3 did not: it states the resulting A3 build list once, so T1 and T5 read one place; it records T9's verdicts (TICK-1214), which the Solution Architect's 14:33Z decision on TICK-1214 sent to "the A3 results erratum"; and it fixes R-e's scope, which T9's U2 cells widen past E3-5's wording.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9, as A3 and E3 are.

## In plain words

- **What A3 builds is now settled.** Five slot columns plus one sort column (`px_list_at`), two indexes per slot, a trigger that also fires when only the update time changes, and a query builder that emits one statement. Nothing about this changes in E4; it is restated so the people writing the migration and the compiler read one list.
- **T9 checked A3's speed lines on a second run.** The partial index is used exactly as the full one was (U1 holds), so the index shape stands. A 5% filter without an access rule missed its 350 ms line again, so that range joins band (iii): no relaxed line, and promotion is the fix. A 5% filter with an access rule passes at 350 ms even when the user sees half the tickets, so that band widens.
- **Where a promoted field is still slow (R-e).** An exact-value filter is fast on the adopted design (73–129 ms). A range (`less than`, `between`) or a long `in` list is not, once the database has to fetch more than about 5,000–7,000 matching rows before sorting them. The same goes for any sort other than "last updated". This is a recorded residual with a log line that names it, not a relaxed target.
- **One open item (R-h).** Access rules by region (ADR-010) were not in T9's data set, so a promoted field under a region rule is unmeasured.
- **Codes used below:** *band (i)/(i′)/(i″)/(iii)*: A3-7's latency bands by match share and access rule. *a6/a26/a50*: a user whose groups see 6/26/50% of the type. *U1, U2, U5*: A3 §6's assumptions. *p95*: the 95th-percentile latency. *Provisional* (A1-8): within 10% of the line.

## Decisions

| # | Decision |
|---|---|
| **E4-1** | **The A3 build after §9.2 (restated from E3; no new decision).** **P-1 adopted, P-2 adopted, P-3 not adopted** (E3-4, E3-6). Resting cells: SP-4 (b) 12 equality cells, 51 rows per slot scan, 72.6–129.1 ms; no-ACL broad page on the plain index, 72.6 ms at 400k and 116.1 ms at 2.78M; P-3 rule A failed S-b3 a6 (merge 152.3 ms, compiled 129.1 ms) and the compiled shape won all 17 pairs; consistency check 0 of 864,924. **(a) A3-1 columns:** `px_num_1`, `px_num_2`, `px_text_1`, `px_text_2`, `px_ts_1`, and `px_list_at timestamptz`. **(b) A3-1 indexes, two per slot (10 in all), each partial `WHERE px_<s> IS NOT NULL`, built `CONCURRENTLY`:** group `(tenant_id, entity_definition_id, px_<s>, assignment_group_id, px_list_at DESC, id DESC)` and plain `(tenant_id, entity_definition_id, px_<s>, px_list_at DESC, id DESC)`. **(c) A3-4 trigger:** `BEFORE INSERT OR UPDATE OF data, updated_at ON records`; it sets `px_list_at := NEW.updated_at` when any `px_*` is non-NULL, else NULL; the A3-5 sweeps set it too. **(d) Compiler (T5):** no shape rule and no G; one statement with the compiled row ACL; on the `updated_at` sort a promoted filter orders and keysets by `(px_list_at, id)` and selects `updated_at` as `sort_key`. **(e) §9.1:** decided by E3-1 (delete cost accepted as residual R-g, option D rejected) and E3-3 (line 1a passes). TICK-1212 is not blocked by §9.1. |
| **E4-2** | **U1 holds; A3-1's partial-index shape stands.** T9 cell 5: on the partial index, as `nava_app` under forced RLS with `force_custom_plan`, the planner chose the same index as on the full index in 11 of 11 fixtures, with plans equal node for node in 10 of 11 (buffers within 4%) and only a 0-row inner node differing in the 11th. T9 ran the old key (`updated_at DESC`). The adopted key (`px_list_at DESC`) changes only trailing key columns, and partial-index matching depends on the `WHERE` predicate (a strict comparison on `px_<s>` implies `px_<s> IS NOT NULL`), not on the key. SP-4 built exactly the adopted indexes (`records_fieldindex_sp4_perf_integration_test.go:98,106` on `TICK-1213/sp4-slot-order-key`), and every SP-4 read plan used them as `nava_app` under `force_custom_plan`. Production `nava_app` has the same setting (`db/grants.yaml:58`), so the planner proves the partial predicate against literal values as it did in the spikes. No new cell is needed (TA critique item 2). T5's CI-1 checks it on the shipped migration. |
| **E4-3** | **Band (i″) moves under band (iii).** T9 cell 1, idle rerun: `num lt` 5% no ACL 445.4 ms against 350 (still ≈ 383 after the host offset, a provisional miss), `text eq` 5% 348.8 ms (provisional pass). Under A3-7's rule as written, a miss on the rerun puts **2–5% without an ACL** under (iii): target 150 ms, recorded as a measured miss on side tables, no relaxed line, promotion (A3-3) is the remedy. On a promoted field, equality without an ACL reads the plain index (E4-1 (b); 72.6 ms on S-b2); a range stays under R-e (E4-6). |
| **E4-4** | **Band (i′) is widened to 50% visible.** T9 cell 2: 5% with a narrowing ACL at a26 137.7 / 160.0 ms and at a50 132.4 / 137.4 ms (`num lt` / `text eq`), all under 350 on a host that read about twice TICK-1009's controls. A3-7 (i′) now reads: "2–5% **with** a narrowing ACL at ≤ 50% visible (S1 at a6: 187.4 / 188.8 ms; T9 at a26 and a50: 132.4–160.0 ms)". Band (i) is confirmed: 0.5% at a26/a50 read 240.2–262.2 ms (the `text` cell is `in (o1, o2)` at 0.47%, a stand-in, not rounded). |
| **E4-5** | **U2 is not met on the old key, and is resolved by E4-1 for equality.** T9 cell 4 ran the old key: 8 of 12 cells passed; the 4 misses fetch every visible match from the slot index and sort it. On the adopted key: `text eq` 10% a50 (T9 199.8 ms) reads 51 rows at 97.3 ms (SP-4 S-c3); the cell-5 miss broad 50% a6 (T9 193.2 ms) reads 51 rows at 105.1 ms (SP-4 S-b1). Not rescored on the adopted key, and offset-sensitive on T9's host (≈ 124 and ≈ 117 ms after the offset): `text eq` 10% a26 (168.9 ms) and the cell-5 miss anti-correlated 2% no ACL (155.4 ms). Both are equality cells, so by mechanism they read 51 rows on the group or plain index as SP-4's 12 equality cells did. **They are recorded, not scored as passes**; the rerun is E4-8. The 2 range misses (`num lt` 10% a26 201.7 ms; `num lt` 20% a6 161.8 ms) are R-e (E4-6). A3-7's sentence "A promoted field has a target of 150 ms in every band" now reads: "A promoted field has a target of 150 ms in every band. On the `updated_at` sort, equality and narrow `in` lists are accepted at 150 ms on SP-4's scored cells; the cases in R-e are a measured miss, not a relaxed line." |
| **E4-6** | **R-e's final scope** (replaces E3-5's wording; same mechanism, measured edge added). On a promoted field, R-e covers: **(1) ranges (`lt`, `lte`, `gt`, `gte`, between) and `in` lists whose page plan fetches more than about 5,000–7,000 matching rows before its top-N sort**, with or without a row ACL, at any match share. On the group index the plan fetches the matches visible to the caller. On the plain index it fetches every match in the slot range and applies the ACL afterwards (SP-4 a50: 6,687 fetched for 3,348 visible). Measured: passes fetched ≤ 6,836 rows (100.3–119.4 ms); misses fetched 4,853 (provisional, sensitive to the host offset) to 181,737 rows (158.0–1,107.9 ms). Match share misleads in both directions; rows fetched does not. **(2) Every sort other than `updated_at`** (SP-4: `created_at`, anti-correlated, 844.2 ms). Not built: the per-value `in` merge (E3-5's reason holds: broad `in` is the same top-N problem as a range). **Fallback if R-e fires:** A1-7 S2's visible-set cap, as A3 §3 named it; it needs its own scored cell under A1-2 before it ships. Trigger unchanged: the A1-4 slow-list log line with `storage = slot`. Owner: Solution Architect. Within one tenant; no isolation effect. |
| **E4-7** | **U5 is partly measured; the region shape is residual R-h.** T9 cell 6: P3-36's requester / assignee / shared branch alone, on the partial slot index, passed at 121.4 ms (pk 40) and 117.4 ms (pk 3). ADR-010's region (`under` org unit) shape is not in the fixture and is **unmeasured, not a pass**. R-h: a promoted field under a region rule may fall back to the "(b) without group" behaviour (10 / 11 in TICK-1039) or worse; its cell is added to the first spike that carries a region fixture. Owner: Postgres & Data Modeling Specialist. Trigger: the A1-4 slow-list line with `storage = slot` for a caller whose policy has an `under` branch. Within one tenant; no isolation effect. |
| **E4-8** | **One rerun, Performance pending, not a gate.** After T1 is on `main`, on a host whose no-filter control is ≤ 80.3 ms (the TICK-1205 control gate): the two equality cells of E4-5 (`text eq` 10% a26; pk anti-correlated 2% no ACL) on the shipped indexes, 20 s, 8 clients, one `EXPLAIN (ANALYZE, BUFFERS)` each. A pass records them under A3-7's 150 ms line; a miss reopens through a new erratum. Owner: Postgres & Data Modeling Specialist. It gates no story and does not hold T1 or T5. T9's other offset-sensitive cells (the 2 range misses) are R-e and are not rerun. |
| **E4-9** | **Correction to E3.** E3's Competitive Gate item 3 says "T9 scores 'compiled always' on its shapes". T9 ran only the compiled single statement and scored no merge pair, so E3-6 rests on SP-4's 17 pairs alone. No decision changes. |

**Not changed:** every E3 decision (E3-1 to E3-7), A3-2, A3-3, A3-5's steps, A3-6's static test, A3-8, D1 (slots are derived and never read into a payload), RLS and the row-ACL compiler, A3-7 bands (i), (ii) and (iii) apart from (i″) joining (iii).

## Options considered

| Question | Options | Verdict |
|---|---|---|
| Record T9 in E3 (amend an accepted erratum) or in a new one | Amend E3 / new E4 | **New E4.** E3 is accepted and merged; reopening it to add unrelated results muddles its audit trail |
| E4-5's two unscored equality cells | Score them as passes by mechanism / record them and rerun (E4-8) / hold T1 for a rerun | **Record and rerun after T1.** A3-7 accepts at 150 ms only where a scored cell exists (A1-2); holding T1 would gate a schema that U1 and SP-4 already settle on a timing question |
| R-e's edge | Keep E3-5's "broad" (match share) / visible matches / rows fetched before the top-N sort | **Rows fetched.** Share misleads both ways: T9's `num lt` 20% a6 fetched only 4,853 rows and missed provisionally at 161.8 ms, while a visible-match count understates cells that read the plain index under an ACL (it fetches every match). Rows fetched equals visible matches on the group index and all matches on the plain index |
| A remedy for R-e now | Per-value `in` merge / visible-set cap (A1-7 S2) / nothing until the trigger fires | **Nothing until the trigger fires;** the cap is the named fallback. No tenant has reported it; building either now is unscored code on the read path |

## Effect on the plan (PLAN-007-A3, TICK-1211)

- **T1 (TICK-1216)** builds E4-1 (a)–(c). This is E3-4's list; T1 needs no change from E4. It may merge once E4 is merged (the erratum checkpoint, D-7A3-3).
- **T5** builds E4-1 (d): no shape rule, no merge. CI-1 checks E4-2 on the shipped indexes and asserts **≤ 102 rows read per slot scan** for each equality operator, not a fixed index name. With two indexes per slot the planner may pick `_grp`, `_plain` or `records_list_updated` (T9 saw the choice flip on S-c3), and any of them is fine if it stops at 51 rows (TA critique).
- **New, Performance pending, owner Postgres specialist:** E4-8's rerun. It gates no story.
- **Handbook (Technical Lead):** the ADR-006-A3 page (band (i″) under (iii), (i′) at 50%, R-e scope, R-h) and the benchmark page (T9 row).

## Residuals (A3 §8, after E4)

| # | Residual | Owner | Trigger |
|---|---|---|---|
| R-e (final scope, E4-6) | On a promoted field: ranges and `in` lists whose plan fetches more than about 5,000–7,000 rows before the top-N sort (158.0–1,107.9 ms), and sorts other than `updated_at` (844.2 ms) | Solution Architect | A1-4 slow-list line with `storage = slot` → score A1-7 S2's visible-set cap |
| **R-h (new, E4-7)** | A promoted field under an ADR-010 region (`under`) rule is unmeasured | Postgres specialist | A1-4 slow-list line with `storage = slot` for a caller with an `under` branch; or the first spike with a region fixture |
| R-g, R-c | Unchanged from E3 | — | — |

## Invariants touched (check incomplete; ADR-001 I1–I9)

None. E4 records results and narrows wording. No new code path, table, grant or vendor; every read stays one statement under forced RLS.

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moves backwards). X3 (speed): E4 states where the promoted field's gains hold (equality, 73–129 ms) and where they do not (R-e), so CP-FW-01 is not over-claimed. Measured by SP-4 and T9; E4-8 reruns two cells.

## Evidence

- SP-4: `docs/adr/ADR-006/spikes/a3-promoted-slots/sp4/sp4-results.md`, `sp4-raw.md`, `sp4-explain.md` (PR #999).
- T9: `docs/adr/ADR-006/spikes/a3-promoted-slots/t9/results.md`, `raw.md`, `explain.md`, `host.txt`, `contention.txt` (PR #1004 at `0f157b61`, merged into `TICK-1006/d13-watch`; copied here so that `main` holds the evidence). Host gate passed (floor p50 0.59 / 2.19 ms); the no-filter controls read about twice TICK-1009's (97.0–112.2 against 46.3–67.5 ms), which is why E4-5 marks offset-sensitive cells as unscored instead of passing or failing them.
