---
type: adr-amendment
id: ADR-006-A4
title: "Amendment A4 to ADR-006: when the caller reads every row of the type, a single side-table filter's count is driven from the value index"
status: PROPOSED
date: 2026-12-06
issue: TICK-1294
rfc: "RFC-028 (TICK-1294 thread; rev 0 posted as RFC-027, rev 1 12:35Z), archived in docs/adr/ADR-006/rfc/RFC-028/"
supersedes: none
amends: "[[ADR-006-A1-d13-fanout-bands-350ms]] A1-6 (narrowed: only the count, only all-rows callers); leaves [[ADR-006-E2-count-budget-170-serial-count]] unchanged"
source: "Design spike S-1294 (TICK-1295, PR #1130 head 6cc9d963, docs/adr/ADR-006/spikes/s-1294/result.md); S21 kit runs 9 and 10 (PR #1126, e2-green-2, e2-red-5)"
deciders: "Solution Architect (author; verdict pending); Technical Architect (critique pending); Security & Multi-Tenancy Reviewer (RFC-028 rev 0 verdict APPROVE on S1-S6; confirmation of the narrowed scope pending); CTO (tie-break only if contested)"
---

# ADR-006 amendment A4: a driven count for all-rows callers

> **Status: PROPOSED** (2026-12-06). It awaits the Technical Architect's critique. Number A4 is assumed: A3 is the highest ADR-006 amendment in `docs/adr/` on `main`.

> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. It is checked against [[ADR-001-platform-blueprint]] I1–I9, as ADR-006 and its amendments are.

## In plain words

- **The problem we saw:** in the S21 acceptance kit, one list missed its 350 ms limit on two of six valid runs. The list was an admin's `filter[priority]=1`: about 1% of 400k tickets, and the admin can read every ticket.
- **What the spike found:**
  - The query plan is the same on every stack, so that was not the cause.
  - The count behind that list has a real weakness, though. To count up to 1,001 matches, it reads tickets in the order they sit on disk until it has found 1,001. For a 1% filter that is about 101,000 tickets.
  - If the matching tickets sit at the end of the table, the count runs out of its 170 ms budget on 28–30% of requests. The list then shows "N+" with no number.
- **The decision:** when the caller can read every ticket of the type, and the list filters on one indexed field, the count starts from that field's value index and stops after 1,001 matches. It never walks the table. The spike measured this at 34–36 ms p95, with no budget hits, wherever the matches sit.
- **What it does not do:**
  - It does not change the page, the budget, or what any user can see.
  - It does not prove what made run 10 slow. That cause is outside the database plan. This amendment adds the measurement that will locate it on the next run.

**Terms.**
- *Side table* (`rfv_num`, `rfv_text`, …): one row per indexed field value. Its index `rfv_<t>_value (tenant_id, field_id, value, record_id)` lists the matching tickets for a value.
- *All-rows caller:* `read.AllRows` is true, meaning one read policy admits every row of the type for this caller (TICK-1231). The seeded admin is one.
- *Budget:* `CountBudget`, the 170 ms a count may take before its total is reported `unknown` (A2, E2).
- *Driven:* the count starts from the matches in the value index.
- *Walked:* it scans `records` and checks the side table for each row.

## Decisions

| # | Decision |
|---|---|
| **A4-1** | **The driven count.** It applies when (a) `read.AllRows` is true, (b) the list's data filter is exactly one side-table predicate (`eq`, `in` or a range on one field, compiled by D7), (c) there are no `Branches`, `CountDrivers` or `UnionWhere` (no region shape and no D12 backfill window), and (d) the count is budgeted. `CountStatement` then emits: `SELECT count(*) FROM (SELECT 1 FROM (WITH d AS MATERIALIZED (SELECT v.record_id FROM rfv_<t> v WHERE v.tenant_id = $1 AND v.field_id = $f AND <D7 cmp on v.value>) SELECT d.record_id FROM d) d CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.id = d.record_id AND <CountWhere>) x LIMIT 1001) c`. The full `CountWhere` (the read term, `EXISTS` and all) still applies on `records`, so the rows counted are exactly today's. |
| **A4-2** | **Bound and exactness.** PostgreSQL evaluates a `WITH` query only as far as its parent reads it (PG 16 manual, §7.8). The count therefore reads matches in index order and stops at 1,001 passing rows: at most 1,001 index entries and 1,001 primary-key lookups when every match passes. For an all-rows caller every match passes, unless a side row is stale. The result is `min(passing matches, 1,001)`, which is exact by construction. No probe and no K are needed. Stale side rows only make the count read further, and the budget (E2, unchanged) still bounds that. The CI plan test checks the "stops early" claim (A4-6 (2)). |
| **A4-3** | **Not built: P1 (a separate size probe) and P3 (a driven page).** S-1294 B: P3 roughly doubled the page (137–176 ms p95 against 62–91 ms), because today's page already starts from `rfv_num_value`. Without P3 the page needs no shape choice, and with A4-2's bound the count needs none either. So P1 has nothing to decide. RFC-028's K therefore drops out. |
| **A4-4** | **Not applied when the ACL narrows the read.** S-1294 B: for a narrow ACL (Alice), the driven count went from 41–50 to 80–91 ms p95, because her group's sort index already narrows the read. Today's shapes stay for every caller with `read.AllRows` false. |
| **A4-5** | **Phase timing, recorded and not gated.** `nava_records_list_data_filter_seconds` gains a `phase` label (`page`, `count`), and no tenant, field or value label. Each S21 kit run records, per S21.19 cell, the server-side p50/p95 per phase from a before/after scrape, next to the client p95 in `p95.txt`. The next miss then shows by itself whether the time is in the page, in the count, or outside the database (S-1294's H3). |
| **A4-6** | **Acceptance.** (1) The store tests, including the isolation tests below. (2) A plan test (`EXPLAIN (ANALYZE)` on the seeded fixture, with no CPU slot): for admin `priority=1` the driven arm shows a CTE scan of at most 1,001 rows over `rfv_num_value`, then `records_pkey`, and no seq scan of `records`; the same holds with `ALTER TABLE rfv_num ALTER value SET STATISTICS 1; ANALYZE`. (3) TICK-1099's two kit runs on the head that ships A4, with A4-5's lines recorded. Pass is the kit's existing rule: two consecutive valid green runs. |

## Isolation conditions (from the Security & Multi-Tenancy Reviewer's RFC-028 verdict, narrowed)

| # | Condition |
|---|---|
| S1 | Both legs bind `tenant_id = $1` from `tenancy.TenantOf(tx)`, run in the request's `InTenantTx` under RLS as `nava_app`, with no `SECURITY DEFINER` function and no owner role. |
| S3 | The driver uses the same compiled `field_id`, operators and value as the D7 `EXISTS`, after `checkPlan`. It never takes a raw client id. |
| S5 | The same operators and casts as D7 (CI-2), so no hidden row can raise an error. |
| S6 | Blocking tests in the store task PR: (a) a caller with `read.AllRows` false never gets the driven arm, and their page and `total` hold only readable rows; (b) a tenant A token with a filter value whose `rfv_num` entries exist only in tenant B gets count 0; (c) tenant B holds a field with the same id: A's driven count includes no B rows. |

- **S2 and S4 have nothing left to apply to:** no probe exists and no size input exists.
- **No new accepted-risk row:**
  - For an all-rows caller, the count's timing depends only on rows that caller can already read.
  - For other callers nothing changes.
  - The RFC-028 row for "≥ K records" belonged to P1, which is not built.
  - AR-TICK-1040-01's trigger ("a client-supplied filter that runs the probe") does not fire.

## Context it rests on

| Fact | Evidence | Known / inferred |
|---|---|---|
| Plans do not flip between `ANALYZE` resamples | S-1294 A: 10 cycles; the `value = 1` estimate was 3,680–4,400 against 3,955 actual; both admin plans identical in all 10 | Known |
| Today's admin count reads about 101k records in physical order | S-1294 A: Hash Semi Join over a seq scan of `records`, about 101,380 rows to reach the cap | Known |
| A physically late value breaks the budget | S-1294 B, admin F1: count p95 171 ms, 27.7–30.1% `unknown`. Driven: 34–36 ms, 0% | Known |
| The driven count is the right shape only for all-rows callers | S-1294 B: Alice count 41–50 → 80–91 ms driven | Known |
| Run 10's ~140 ms extra median is outside the SQL plan | S-1294: the whole database request is p50 96–102 / p95 121–145 ms at statement level, under heavier load than the kit applies. Run 10's client figures were 243 / 406 ms | Known (database side); **cause not known** |
| A4 lowers admin `priority=1`'s count p95 by about 30–40 ms | S-1294: today 64–77 (A) / 68–98 (B) ms; driven 32–35 ms | Known at statement level; the effect on the kit's client p95 is inferred |

**I don't have the data to say whether A4 alone makes run 10's pattern pass.** If run 10's gap recurs and lies outside the database, A4-5 shows it, and it becomes a new issue against the nava-core / PgBouncer path, not against this ADR.

## Consequences

- **Code (one store task, story S21c):**
  - `internal/records/store/list.go`: the driven arm in `CountStatement`, selected by a new `ListQuery` field set from `read.AllRows` and the filter plan in `internal/server/records_list.go`.
  - The phase label on the existing histogram.
  - The A4-6 tests.
  - `CountBudget` and E2-2 are unchanged.
- **Kit:** `kit.mjs report` writes A4-5's lines. The validity rules are unchanged.
- **Handbook:** the A2 count-budget page and the A1 bands page change subject (Technical Lead).
- **Admin band (ii) cells (for example `priority=3`):** their count changes from a short walk (about 7.5 ms p95) to the driven arm, which is bounded at 1,001 lookups (about 35 ms by S-1294's per-lookup cost). That is within every limit, and it is the cost of a bound that holds wherever the matches sit. The plan test records it.

## Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds: S1, S6 (b), (c). |
| I5 one authorization layer | Holds. The full `CountWhere` applies on `records`. The arm is used only when the caller's read term admits every row. |
| I8 configuration over code | No new setting. |
| I2–I4, I6, I7, I9 | Not touched. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R-A4-1 | Run 10's cause is not found. | Technical Lead | A kit run where A4-5 shows the database phases within budget and the client p95 over 350 ms. That opens a nava-core / PgBouncer path issue. |
| R-A4-2 | Narrow-ACL band (i) counts keep today's walk. A physically late value with a broad but narrowing ACL is unmeasured. | Technical Lead | A1-4's slow-list log shows a narrowing-ACL band (i) list over 350 ms. |
| R13, R14 | Unchanged. Band (i) all-rows lists should no longer reach the budget. | Technical Lead | As in A2 and E2 |

## Rejected options

| Option | Why |
|---|---|
| (b) Change `CountBudget` or the cell's limit | A budget cannot move a median (RFC-028 §3). S-1294 confirms the count is not where run 10's time went. |
| P1 + P2 + P3 as in RFC-028 rev 1 | Fails S-1294 B's 150 ms bar (169–216 ms). P3 doubles an already-driven page, and P1 then decides nothing. |
| P2 for every caller | Doubles the narrow-ACL count (S-1294 B, Alice). |
| P2 with a materialized `LIMIT K+1` driver and a fallback | Needs a second statement and a split budget. A4-2's lazy CTE is exact with one statement. |
| Another kit rerun with no change | Two valid misses out of six. And without A4-5 a third miss would teach us nothing. |
| Physically cluster `records` by the filter, or promote `priority` (A3) in the kit | Clustering helps one field and decays with writes. Promotion hides the side-table path that A1's gate is about. |

**Dissent:** none yet.

## Competitive Gate (ADR-008)

**Result:** PASS.
1. **Axis moved:** X3 (speed). Band (i) counts for all-rows callers become bounded by the cap, not by physical order.
2. **Pain point:** reduces CP-FW-01 ("slow loading at high ticket volume"). The admin "N+" share drops for selective filters.
3. **Measured by:** S-1294 (A, B), A4-6 (2) and (3).
4. **Parity:** I1–I9 unchanged.
