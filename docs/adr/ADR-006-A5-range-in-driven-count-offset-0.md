---
type: adr-amendment
id: ADR-006-A5
title: "Amendment A5 to ADR-006 (amends A4-1, A4-2, A4-6 (2); supersedes E7-1 and E7-2 for range and in): the driven count keeps its dedupe correlated with OFFSET 0 for range and in, and orders a range by the value index, so the 1,001-row bound holds for all three operators"
status: PROPOSED
date: 2026-12-07
issue: TICK-1299
rfc: "No RFC. Source: TICK-1299 result (Senior Software Engineer, comment 01a24d4d-35ff) and PR #1138. Archived in docs/adr/ADR-006/A5/"
supersedes: "[[ADR-006-E7-a4-6-plan-shape-eq-only]] E7-1 and E7-2, for range and in only (E7-3 and E7-4 are closed by this amendment)"
amends: "[[ADR-006-A4-all-rows-driven-count]] A4-1 (statement text for range and in), A4-2 (Bound), A4-6 (2) (case list); narrows residual R-A4-3"
source: "PR #1138 (branch TICK-1299/range-driver, into TICK-1159/s21c-e2): TestDrivenCountPlan and TestDrivenCountArrays on postgres:16.10, 400k fixture; PostgreSQL REL_16_10 src/backend/optimizer/plan/subselect.c"
deciders: "Solution Architect (author; verdict pending); Technical Architect (critique pending); CTO (tie-break only if contested); Technical Lead (trigger owner, R-A4-3)"
---

# ADR-006 amendment A5: the bounded driven count for range and `in`

> **Status: PROPOSED, rev 0** (2026-12-07). Waiting for the Technical Architect's critique. Number A5 is assumed: A4 is the highest ADR-006 amendment in `docs/adr/` on `main`.
>
> **What this amendment is.** It changes the SQL text of A4-1's statement for range and `in`, and restores the 1,001-row bound and the plan-shape test that E7 had narrowed to `eq`. `eq` is unchanged byte for byte. No schema, index, API, setting or permission changes. The code is PR #1138, which waits for this amendment.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete**. It is checked against [[ADR-001-platform-blueprint]] I1–I9.

## In plain words

- **The problem (E7).** An admin list with one custom-field filter counts its matches from the field's value index and stops after 1,001. For an exact value (`eq`) the plan test proved this. For a range or a list of values (`in`), PostgreSQL rewrote the dedupe step (one row per ticket, for array fields) into a join that read every match first, or walked the whole primary key. E7 kept those counts correct and capped by the 170 ms budget, but dropped the 1,001-row promise for them.
- **The fix.** Two small changes to the SQL for range and `in`:
  1. `OFFSET 0` inside the dedupe's `NOT EXISTS`. PostgreSQL 16 does not rewrite a sub-query that has an `OFFSET` into a join, so the dedupe stays a quick per-row check, and the outer read can stop at 1,001.
  2. For a range only, `ORDER BY v.value, v.record_id`, which is exactly the value index's order. Without it, a range covering the whole field was planned as a full table scan.
- **What it costs.** A broad range or `in` now reads about 3,100 buffers instead of 130–200, because each of the 1,001 rows gets its own small lookup. Time is similar (8–12 ms in single runs). In exchange the cost no longer depends on how many tickets match or where they sit on disk: the earlier cheap plans for broad filters became 8,100-buffer plans for selective ones.
- **What stays open.** An `in` that matches nearly the whole field may still be a full scan, and only the number table (`rfv_num`) was plan-checked. Both stay under R-A4-3, bounded by the 170 ms budget as today.

**Terms.** *Driven count*, *side table*, *all-rows caller*, *budget*: as in A4. *Dedupe*: the `NOT EXISTS` on a lower `ord` that keeps one driver row per record. *Pull-up*: the planner rewriting a `NOT EXISTS` sub-query into an anti-join. *SubPlan*: a sub-query the executor runs once per outer row. *Buffers*: 8 kB pages read, from cache or disk.

## Decisions

| # | Decision |
|---|---|
| **A5-1** | **A4-1's statement gets a shape.** The selector (A4-1 (a)–(d)) is unchanged. The comparison D7 renders for the one field picks one of three texts, the rest of the statement being A4-1's:<br>• **eq** (any equality on the field, including `in` with one value, and an equality ANDed with a bound): A4-1's text, unchanged.<br>• **in** (`= ANY` over two or more values, no equality): `… AND <same D7 cmp on w.value> OFFSET 0) LIMIT 1001) …`<br>• **range** (one or two bounds, no equality): `… AND <same D7 cmp on w.value> OFFSET 0) ORDER BY v.value, v.record_id LIMIT 1001) …`<br>`in` gets no `ORDER BY`: PostgreSQL 16 would sort every match to order an `= ANY` scan (reported in PR #1138). The rule lives in `internal/server/records_list.go` (`drivenShape`) and the text in `internal/records/store/list.go` (`drivenCountStatement`). |
| **A5-2** | **A4-2's Bound is restored for range and `in`, superseding E7-2 for them.** For all three shapes, in the three tested states on `rfv_num`: at most 1,001 driver rows from `rfv_<t>_value`, at most 1,001 dedupe probes (for `in` and range, one SubPlan per driver row on `rfv_<t>_pkey`, reading only that record's earlier elements of the field; for `eq`, A4/E7's merge), and at most 1,001 `records_pkey` lookups. **Where it is not shown** (an `in` matching nearly every row of the field; `rfv_text` and `rfv_ts`), E7-2's fallback wording still applies: correct, and bounded only by `CountBudget` (170 ms, E2). A4-2's reading of the result (`capped` / `exact` / `unknown`) is unchanged; the driver's order does not change `driven` or `passed`, because the dedupe keeps one row per record whichever row is read first. |
| **A5-3** | **A4-6 (2) is restored for range and `in`, superseding E7-1.** `TestDrivenCountPlan` asserts, in all three states (after `VACUUM ANALYZE`; visibility map unset; statistics target 1): the CTE node is `Limit`, the driver is `Index (Only) Scan using rfv_num_value`, it returns at most 1,002 rows, and there is no `Bitmap` or `Seq Scan` under the CTE. Cases: `priority=1`, `priority=3` (eq); ranges over about 1%, 33% and 100% of the field; `in (1,3)` and `in (1,99)`. The range subtest is no longer skipped. `TestCountStatementDrivenByShape` pins each shape's text. S6 (d) correctness (driven total equals today's `EXISTS` total for arrays below and above the cap, under `eq`, `in` and a range) is unchanged and blocking. |
| **A5-4** | **The buffer cost is accepted.** Broad range and `in` cases read about 3,100 buffers (≈ 1,001 probes × 3 pages) instead of 130–200 for the old `rfv_num_pkey` merge that stopped early. The old plan was cheap only when the planner guessed right: the same statement read 8,136 buffers for a 1% range. A5 trades a cheaper best case for a constant worst case, which is what A4 promised. Time is similar in single runs (8–12 ms against 8–10 ms); this is not a latency benchmark, and none is required (no acceptance cell uses a range or `in`). |
| **A5-5** | **E7 is closed for range and `in`.** E7-3 (keep the selector) stays true and needs no follow-up. E7-4 (the deferred statement) is delivered by this amendment and PR #1138. R-A4-3 narrows to the cases in A5-2's "not shown" list. |

## Evidence

| Fact | Evidence | Known / inferred |
|---|---|---|
| `OFFSET 0` stops the pull-up | PG REL_16_10 `subselect.c`: `simplify_EXISTS_query` returns false when `query->limitOffset` is set, so neither `convert_EXISTS_sublink_to_join` nor the hashed-subplan alternative applies | Known (source checked in PR #1138; matches E7-4's reading) |
| The anti-join was the cause (E7's falsifier) | PR #1138: the 1% range CTE without the dedupe is an Index Only Scan on `rfv_num_value` | Known |
| Range 1%, 33%, 100% and `in (1,3)`, `in (1,99)` meet the A4-6 (2) shape in all three states | PR #1138 `TestDrivenCountPlan`; driver ≤ 1,002 rows (a `Sort` above the driver would fail this check) | Known (author's run; CI pending) |
| Without `ORDER BY`, a range over all of the field was a Seq Scan | PR #1138 author's runs | Known (reported) |
| Totals unchanged | S6 (d), `TestDrivenCountArrays` with the shape set, below and above the cap | Known |
| Buffers and time | PR #1138 table: range 1% 8,136 → 4,023 buf, 18.7 → 10.6 ms; range 33% 128 → 3,123, 10.4 → 11.6 ms; `in (1,99)` 8,142 → 4,023, 17.9 → 11.8 ms; dense `in` 190 → 3,123, 7.8 → 8.4 ms. CTE buffers, whole-statement time, single runs | Known, not a benchmark |
| `in` over nearly all of a field stays bounded | Not tested; a 100% range without `ORDER BY` was a Seq Scan, and `in` has no `ORDER BY` | Inferred: may not hold (R-A4-3) |
| `rfv_text`, `rfv_ts` behave like `rfv_num` | Same index layout `(tenant_id, field_id, value, record_id)` and pkey in `db/migrations/20261127110000_field_index_tables.sql`; not plan-checked. For `rfv_text`, `ORDER BY v.value` uses the column collation, which matches the index unless D7 adds a `COLLATE` | Inferred (R-A4-3) |

## Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Unchanged. The dedupe probe keeps `w.tenant_id = v.tenant_id`; `OFFSET 0` and `ORDER BY` add no predicate and no table. S1, S3, S5, S6 (a)–(c) still hold. |
| I5 one authorization layer | Unchanged. The full `CountWhere` applies on `records`. |
| I2–I4, I6–I9 | Not touched. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R-A4-3 (narrowed) | An all-rows list with one side-table filter may spend its whole count budget and show "N+" (`unknown`) when the filter is an `in` matching nearly every row of the field, or is on `rfv_text` / `rfv_ts` and the planner does not take the value index. Performance only, no isolation effect. | Technical Lead | Unchanged from E7: a story whose acceptance cell uses such a filter at 400k or more; `nava_records_list_data_filter_seconds{phase="count"}` p95 at or above the 150 ms bucket for side-table lists; or A1-4's slow-list line with `storage=side` and no `count` attribute. Then a plan check on that table/operator runs before the story. |
| R-A5-1 (new) | Broad range and `in` counts read about 3,100 buffers where they read 130–200. Under heavy concurrent admin listing this is more shared-buffer traffic, never more than 1,001 probes per statement. | Technical Lead | The same `phase="count"` histogram, if side-table lists regress after PR #1138 merges. |

**No new accepted-risk row.** Both residuals are cases of AR-TICK-1022-01 (a list `total` may be `unknown` under the count budget): same state, same budget, same caller's tenant, all-rows callers only.

## Rejected options

| Option | Why |
|---|---|
| Keep E7 (no statement change) | The candidate passes the original A4-6 (2) shape; E7 was a correction for a missing statement, not a preference. |
| `ORDER BY` for `in` too | PostgreSQL 16 sorts every match to order an `= ANY` index scan, which loses the row goal (reported in PR #1138). |
| A planner hint or `SET enable_*` inside the budget savepoint | Session-level knobs leak to the page statement through the pooled connection unless reset, and PostgreSQL has no per-statement hints without an extension. `OFFSET 0` is a documented, stable optimization fence in the query text. |
| A `LATERAL` per-record probe instead of `NOT EXISTS` | Same per-row shape, but a larger rewrite of A4-1 and of the S6 (d) mutation test, for no measured gain. |
| Dedupe in Go after the CTE | Moves rows to the client and breaks the single-statement read of A4-2. |

**Dissent:** none yet.

## Delivery

PR #1138 (`TICK-1299/range-driver` → `TICK-1159/s21c-e2`) is the whole delivery: code, unit test and plan test. It merges after this amendment is ACCEPTED, its review (VERDICT: APPROVE) and green CI. The handbook page that quotes A4-1's statement needs the two clauses (PR #1138 says so).

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moves backwards). X3 (speed): CP-FW-01 ("slow loading at high ticket volume") now holds for range and `in` filters on number fields as well as exact values, with the two residual cases in R-A4-3.
