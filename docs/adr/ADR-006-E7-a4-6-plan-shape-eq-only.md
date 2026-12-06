---
type: adr-erratum
id: ADR-006-E7
title: "Erratum E7 to ADR-006 (corrects A4-2's bound and A4-6 (2)): the driven count's 1,001-row read bound and its plan-shape test hold for eq only; range and in keep the driven arm, bounded by the count budget"
status: ACCEPTED
date: 2026-12-07
issue: TICK-1298
rfc: "No RFC. Source: TICK-1298 finding (comment 01a24c84-ead0) and the Technical Lead's decision (comment 01a24c9f-d6f8). Archived in docs/adr/ADR-006/E7/"
supersedes: none
amends: "[[ADR-006-A4-all-rows-driven-count]] A4-1 (one sentence), A4-2 (Bound), A4-6 (2); adds residual R-A4-3"
source: "PR #1136 TestDrivenCountPlan (internal/records/store/list_driven_plan_integration_test.go), postgres:16.10, 400k fixture"
deciders: "Solution Architect (author; verdict ACCEPTED 2026-12-07, rev 1); Technical Architect (critique, TICK-1298 comment 01a24ca5-1e93: no blocking findings, three wording fixes, all taken as written); CTO (no tie-break needed: nothing contested); Technical Lead (requester)"
---

# ADR-006 erratum E7: the plan-shape guarantee is for `eq` only

> **Status: ACCEPTED, rev 1** (2026-12-07). The Solution Architect gave the verdict on TICK-1298. The Technical Architect's critique had no blocking findings. Its three wording fixes are taken as written, so nothing is contested and no CTO tie-break is needed. Number E7 is assumed: E6 is the highest ADR-006 erratum in `docs/adr/` on `main`.
>
> **Rev 1 changelog (Technical Architect critique).**
> - **E7-2:** "1,001 dedupe probes" becomes "a dedupe merge over at most 1,001 driver rows plus each record's duplicate array entries". The measured `eq` plan is a Merge Anti Join, not per-row probes.
> - **E7-3:** "no worse in the common case" is marked Inferred. It was never measured against the walked count. The decision rests on budget parity.
> - **E7-4 / Why:** the cause is a costing choice, not a structural impossibility. A nested-loop anti-join probing `rfv_num_pkey` could stream, and the planner rejects it on cost. It stays Inferred, and TICK-1299 gains a falsifier (the range CTE without the dedupe).
> - **R-A4-3:** the trigger no longer relies on the 350 ms slow line, which a fast page can stay under while the count uses its whole budget. It now uses the `phase="count"` histogram and the slow line's missing `count` attribute.
>
> **What this erratum is.** It corrects a claim A4 made without evidence for two of its three operators. Nothing new is built. The code in PR #1136 is unchanged by it.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete**. It is checked against [[ADR-001-platform-blueprint]] I1–I9.

## In plain words

- **What A4 promised.** An admin list with one side-table filter counts its matches from the value index and stops after 1,001. A4 said this holds for `eq`, `in` and a range, and asked a plan test to prove it for `eq` and a range.
- **What the test found (PR #1136, 400k fixture, PostgreSQL 16.10).**
  - `eq` (`priority=1` at 1%, `priority=3` at 20%): passes in all three table states. The planner reads at most 1,002 index rows.
  - A range over about 1% of the field: the planner joins two bitmap scans, so it reads every match before it returns the first row. With statistics target 1 it scans the whole table.
  - A range over about 30%: the planner walks the primary key with a value filter instead of using the value index.
- **Why (inferred).** PostgreSQL decorrelates the dedupe `NOT EXISTS` (one row per record for array fields) into an anti-join. For `eq`, both inputs come out of the value index in record order, so a merge anti-join stops early under the `Limit`. For a range or `in`, they come out in value order. The planner could still stream with a nested-loop anti-join probing `rfv_num_pkey`, but on cost it picks a hash/bitmap plan or a pkey walk. TICK-1299 tests this with and without the dedupe.
- **The decision.** Keep the driven count for all three operators. Correct the guarantee: the 1,001-row read bound and the plan test cover `eq` only. For a range or `in`, the count is still correct, and the existing 170 ms budget still bounds it. If it runs out, the total shows as "N+", which is what today's walked count does for a physically late value.

**Terms.** *Driven count*, *side table*, *all-rows caller*, *budget*: as in A4. *Anti-join*: the planner's rewrite of `NOT EXISTS` into a join that keeps rows with no partner. *Plan shape*: the operators the planner picks (`Index Scan`, `Bitmap Index Scan`, `Hash Join`, …).

## Decisions

| # | Decision |
|---|---|
| **E7-1** | **A4-6 (2) is narrowed to `eq`.** The plan-shape assertion (CTE child `Limit → Index (Only) Scan using rfv_num_value`, at most 1,001 driver rows, no `Bitmap Index Scan` or `Seq Scan` under the CTE, in the three states) applies to `eq` only: admin `priority=1` and the band (ii) value `priority=3`. The range case is not a plan-shape assertion. In `TestDrivenCountPlan` it stays a skipped subtest whose message cites ADR-006-E7 and TICK-1299. The correctness half of A4-6 (2) and S6 (d) (driven total equals today's `EXISTS` total under `eq`, `in` and a range) is **unchanged** and stays blocking. |
| **E7-2** | **A4-2's "Bound" is corrected.** Old: "at most 1,001 driver rows … whatever the tenant's size or the value's selectivity". New: "For `eq`: at most 1,001 driver rows, a dedupe merge over at most 1,001 driver rows plus each record's duplicate array entries, and 1,001 `records_pkey` lookups, whatever the tenant's size or the value's selectivity. For `in` and a range: the result is correct and the three-state read is unchanged, but the planner may read every match (or every `rfv_<t>` row of the tenant) before the first row. The statement's only cost bound is then `CountBudget` (170 ms, E2), and a budget timeout gives `unknown`." A4-1's "in either visibility state" sentence is read as "for `eq`, in either visibility state". |
| **E7-3** | **The selector is unchanged.** A4-1 (b) still admits `eq`, `in` and a range. Reason: for a range or `in`, the walked count A4 replaced has the same worst case (it times out to `unknown` when matches sit late on disk, 28–30% of requests in S-1294 B), and the same 170 ms budget savepoint ends either arm (E2), even in the statistics-target-1 shape where the driven range plan reads the tenant's whole `rfv_<t>` table. Isolation is the same for every operator. That the driven range plans (a hash join over about 4k matches, or a pkey walk that stops at the cap) are no worse than the walked count in the common case is *Inferred*: it was not measured head-to-head. Narrowing the selector would trade one budget-bounded shape for another and add a code change to a merge-ready PR. |
| **E7-4** | **The amended range statement is deferred, not dropped:** TICK-1299 (`Performance pending`). The first candidate keeps the dedupe correlated (`OFFSET 0` inside the `NOT EXISTS`: PG16 `simplify_EXISTS_query` in `src/backend/optimizer/plan/subselect.c` refuses the pull-up when `limitOffset` is set, *Known*), so the outer driver can be a `Limit` over the value index. That forces the per-row-probe shape the planner had rejected on cost, so TICK-1299 must judge it with `EXPLAIN (ANALYZE, BUFFERS)`, not plan shape alone. Falsifier first: the same range CTE with no dedupe. If it still bitmaps or hashes, the cause is the selectivity estimate and `OFFSET 0` will not fix it. If it holds, it comes back as an ADR-006 amendment, not an erratum. |

## Evidence

| Fact | Evidence | Known / inferred |
|---|---|---|
| `eq` meets the A4-6 (2) shape in all three states | PR #1136 `TestDrivenCountPlan`: Merge Join of two `rfv_num_value` index scans under the CTE `Limit`, ≤ 1,002 rows, no Bitmap/Seq Scan | Known |
| A range over ~1% does not | Same test: Hash Join of two Bitmap Index Scans; Seq Scan with statistics target 1 | Known |
| A range over ~30% does not | Same test (outside the committed case list): walk of `rfv_num_pkey` with a value filter | Known (as reported on TICK-1298) |
| Range and `in` totals are correct | S6 (d), PR #1136 `list_driven_integration_test.go`; fails with the dedupe removed | Known |
| The decorrelated anti-join, costed against a nested-loop probe, is the cause | The `eq` plan is a merge anti-join on record order, which a value-ordered range scan cannot feed; a nested-loop anti-join could stream but is rejected on cost | Inferred; TICK-1299 tests it with and without the dedupe |
| No current acceptance cell uses a range | S21c's cell (TICK-1099) is `priority=1`, `eq` | Known |
| `in` plan shape | Not tested. Assumed like a range: PostgreSQL 16 returns `= ANY` matches value by value, not in record order | Inferred |

## Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Unchanged. S1, S3, S5, S6 (a)–(c) still hold for every operator. |
| I5 one authorization layer | Unchanged. The full `CountWhere` applies on `records`. |
| I2–I4, I6–I9 | Not touched. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R-A4-3 (new) | An all-rows list with one range or `in` filter on a side-table field may spend its whole count budget and show "N+" (`unknown`), where `eq` would not. Performance only, no isolation effect. | Technical Lead | A story whose acceptance cell uses a range or `in` filter on a side-table field at 400k or more; or, in a kit run or in production, `nava_records_list_data_filter_seconds{phase="count"}` p95 at or above the 150 ms bucket for side-table lists; or A1-4's slow-list line with `storage=side`, `op` range/`in`, `row_acl=false` and no `count` attribute. Then TICK-1299 runs before that story. (The 350 ms slow line alone can miss it: `internal/server/records_list_watch.go` omits `count` when the total is `unknown`, and a fast page keeps the request under 350 ms.) |

**No new accepted-risk row.** R-A4-3 is a case of AR-TICK-1022-01 (a list `total` may be `unknown` under the count budget) in `docs/security/accepted-risks.md`: same state, same budget, same caller's tenant. It adds no timing signal: the driven arm runs only for an all-rows caller, whose count time depends only on rows that caller can read (A4's isolation note).

## Rejected options

| Option | Why |
|---|---|
| Amend the range statement now | The candidate is unverified, and no acceptance cell needs it. It would hold PR #1136 for a shape nobody measures yet. |
| Narrow the selector to `eq` (ranges and `in` go back to the walked count) | The same budget-bound worst case, plus a code change. See E7-3. |
| Loosen the range assertion until it passes (for example allow Bitmap scans) | That keeps a test whose name promises the bound while it checks nothing. |
| Silent skip | The Quality, Testing & CI Advisor flagged it as spec drift. E7-1 cites this erratum in the skip. |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moves backwards). Nothing is built, so no product behaviour changes. X3 (speed): E7 narrows A4's claim to what is measured, so CP-FW-01 ("slow loading at high ticket volume") is not over-claimed for range and `in` filters on side-table fields. Those keep a count that is correct and budget-bounded (R-A4-3, TICK-1299).
