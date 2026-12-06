---
type: adr-amendment
id: ADR-006-A4
title: "Amendment A4 to ADR-006: when the caller reads every row of the type, a single side-table filter's count is driven from the value index"
status: ACCEPTED
date: 2026-12-06
issue: TICK-1294
rfc: "RFC-028 (TICK-1294 thread; rev 0 posted as RFC-027, rev 1 12:35Z), archived in docs/adr/ADR-006/rfc/RFC-028/"
supersedes: none
amends: "[[ADR-006-A1-d13-fanout-bands-350ms]] A1-6 (narrowed: only the count, only all-rows callers); leaves [[ADR-006-E2-count-budget-170-serial-count]] unchanged"
source: "Design spike S-1294 (TICK-1295, PR #1130 head 6cc9d963, docs/adr/ADR-006/spikes/s-1294/result.md); S21 kit runs 9 and 10 (PR #1126, e2-green-2, e2-red-5)"
deciders: "Solution Architect (author; verdict ACCEPTED 2026-12-06, rev 1); Technical Architect (rev 0 critique, TICK-1294 comment 01a24bd6-6a59: findings 1 and 2 blocking, fix proposed; 'If the revision takes the fix as written, I don't need another pass'; taken as written); Security & Multi-Tenancy Reviewer (comment 01a24bd1-1d73: VERDICT APPROVE (isolation) on S1, S3, S5, S6 (a)-(d), no new accepted-risk row); CTO (no tie-break needed: nothing contested)"
---

# ADR-006 amendment A4: a driven count for all-rows callers

> **Status: ACCEPTED, rev 1** (2026-12-06). The Solution Architect gave the verdict on TICK-1294. The Technical Architect's rev 0 critique had two blocking findings, each with a proposed fix; both fixes are taken as written, so nothing is contested and no CTO tie-break is needed. The Security & Multi-Tenancy Reviewer approved isolation. Number A4 is assumed: A3 is the highest ADR-006 amendment in `docs/adr/` on `main`.
>
> **Rev 1 changelog.**
> - **TA 1 / Security (arrays):** rev 0's driver returned one row per matching array element, so a record with two matching elements counted twice (TA fixture: 6,000 driven vs 3,000 walked). A4-1 now keeps only the first matching element of each record (`NOT EXISTS` on a lower `ord`). S6 (d) tests it.
> - **TA 2 (full retrieval):** PostgreSQL plans a CTE for full retrieval (`subselect.c`, REL_16_10). With the visibility map unset, the planner chose a Bitmap Index Scan that read every match (178k–396k entries for broad values) before the first row. A4-1 now puts `LIMIT 1001` inside the CTE, so the planner gets a row goal and picks the index scan in both visibility states. A4-2 now reads the result in three states, with no fallback statement.
> - **TA 6:** A4-1 (b) now excludes any other filter predicate next to the side-table one, so the bound stays 1,001 driver rows.
> - **A4-6 (2):** the plan test gains both visibility states, a band (ii) value, a range, the no-Bitmap/no-Seq-Scan assertion, and the array-correctness assertion.
> - **S3, S5:** they now name the dedupe `NOT EXISTS` too.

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
| **A4-1** | **The driven count.** It applies when (a) `read.AllRows` is true, (b) the list's data filter is exactly one side-table predicate (`eq`, `in` or a range on one field, compiled by D7) and **no other filter predicate** (no fixed-column filter beside it), (c) there are no `Branches`, `CountDrivers` or `UnionWhere` (no region shape and no D12 backfill window), and (d) the count is budgeted. `CountStatement` then emits one statement:<br>`WITH d AS MATERIALIZED (SELECT v.record_id FROM rfv_<t> v WHERE v.tenant_id = $1 AND v.field_id = $f AND <D7 cmp on v.value> AND NOT EXISTS (SELECT 1 FROM rfv_<t> w WHERE w.tenant_id = v.tenant_id AND w.record_id = v.record_id AND w.field_id = v.field_id AND w.ord < v.ord AND <same D7 cmp on w.value>) LIMIT 1001) SELECT (SELECT count(*) FROM d) AS driven, count(*) AS passed FROM d CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.id = d.record_id AND <CountWhere>) x`<br>The `NOT EXISTS` keeps one driver row per record: the first matching array element. A scalar has only `ord = 0`, so its probe returns at once. The inner `LIMIT 1001` is the existing cap. It gives the planner a row goal, so the CTE's child is an index scan on `rfv_<t>_value` that stops at 1,001 rows, in either visibility state. The full `CountWhere` (the read term, `EXISTS` and all) still applies on `records`. |
| **A4-2** | **Reading the result.** `passed = 1001` → `capped`. `driven < 1001` → `exact`, total = `passed`. `driven = 1001` and `passed < 1001` → `unknown`, an existing legal state. The last case needs a driver row that fails `CountWhere`. For an all-rows caller that is only a stale side row; the FK `rfv_num_record_fk` rules out a missing record. **Bound:** at most 1,001 driver rows, 1,001 dedupe probes and 1,001 `records_pkey` lookups, whatever the tenant's size or the value's selectivity. No probe, no K and no fallback statement. The budget (E2, unchanged) still applies to the statement. |
| **A4-3** | **Not built: P1 (a separate size probe) and P3 (a driven page).** S-1294 B: P3 roughly doubled the page (137–176 ms p95 against 62–91 ms), because today's page already starts from `rfv_num_value`. Without P3 the page needs no shape choice, and with A4-2's bound the count needs none either. So P1 has nothing to decide. RFC-028's K therefore drops out. |
| **A4-4** | **Not applied when the ACL narrows the read.** S-1294 B: for a narrow ACL (Alice), the driven count went from 41–50 to 80–91 ms p95, because her group's sort index already narrows the read. Today's shapes stay for every caller with `read.AllRows` false. |
| **A4-5** | **Phase timing, recorded and not gated.** `nava_records_list_data_filter_seconds` gains a `phase` label (`page`, `count`), and no tenant, field or value label. Each S21 kit run records, per S21.19 cell, the server-side p50/p95 per phase from a before/after scrape, next to the client p95 in `p95.txt`. The next miss then shows by itself whether the time is in the page, in the count, or outside the database (S-1294's H3). |
| **A4-6** | **Acceptance.** (1) The store tests, including the isolation tests below. (2) A plan test (`EXPLAIN (ANALYZE)` on the seeded fixture, with no CPU slot): for admin `priority=1`, a band (ii) value (`priority=3`) and a range, the CTE's child is `Limit → Index (Only) Scan using rfv_num_value` with at most 1,001 rows, and there is no `Bitmap Index Scan` or `Seq Scan` under the CTE. This holds in three states: after `VACUUM ANALYZE`; with `autovacuum_enabled = off`, a reload and `ANALYZE` only (visibility map unset); and after `ALTER TABLE rfv_num ALTER value SET STATISTICS 1; ANALYZE`. **Correctness:** on an array fixture where records hold two matching elements, the driven total equals today's `EXISTS` total, `min(n, 1001)`, under `eq`, `in` and a range. (3) TICK-1099's two kit runs on the head that ships A4, with A4-5's lines recorded. Pass is the kit's existing rule: two consecutive valid green runs. |

## Isolation conditions (from the Security & Multi-Tenancy Reviewer's RFC-028 verdict, narrowed)

| # | Condition |
|---|---|
| S1 | Both legs bind `tenant_id = $1` from `tenancy.TenantOf(tx)`, run in the request's `InTenantTx` under RLS as `nava_app`, with no `SECURITY DEFINER` function and no owner role. |
| S3 | The driver and its dedupe `NOT EXISTS` use the same compiled `field_id`, operators and value as the D7 `EXISTS`, after `checkPlan`. They never take a raw client id. |
| S5 | The driver and the dedupe use the same operators and casts as D7 (CI-2), so no hidden row can raise an error. |
| S6 | Blocking tests in the store task PR: (a) a caller with `read.AllRows` false never gets the driven arm, and their page and `total` hold only readable rows; (b) a tenant A token with a filter value whose `rfv_num` entries exist only in tenant B gets count 0; (c) tenant B holds a field with the same id: A's driven count includes no B rows; (d) an all-rows caller, an array field with duplicate and overlapping elements, under `eq`, `in` and a range: the driven `total` equals today's `EXISTS` total. |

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
| The side-index count is cheap for no-ACL filters | TICK-1108 (A1-6 spike, on `main`): side count 2.5–6 ms for values ≤ 2% with no ACL; a broad value stops at the cap within 6–8 ms | Known (4 vCPU host) |
| The CTE needs an inner `LIMIT` and a dedupe | TA plan check on `postgres:16.10` (TICK-1294 comment 01a24bd6-6a59): without the `LIMIT`, Bitmap Index Scans read 178k–396k entries with the visibility map unset; with it, an Index Only Scan reads 1,001 rows. Without the dedupe, an array fixture counted 6,000 for 3,000 records | Known |
| A4 lowers admin `priority=1`'s count p95 by about 30–40 ms | S-1294: today 64–77 (A) / 68–98 (B) ms; driven 32–35 ms | Known at statement level; the effect on the kit's client p95 is inferred |

**I don't have the data to say whether A4 alone makes run 10's pattern pass.** If run 10's gap recurs and lies outside the database, A4-5 shows it, and it becomes a new issue against the nava-core / PgBouncer path, not against this ADR.

**Relation to [[ADR-006-E6-r-a-hidden-value-residual]]:** not changed. E6-3 (A1-6 option (a) not built) and E6-4 still stand. A4 builds no page shape and no selector. It is a count shape chosen only by `read.AllRows`, a server-side fact, so E6-6's selector condition has nothing to apply to. E6-7 already keeps the two issues apart.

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
| P2 with a materialized `LIMIT K+1` driver and a fallback | Needs a second statement and a split budget. A4-1's `LIMIT 1001` driver reads the three states from one statement. |
| Rev 0's CTE with no inner `LIMIT` and no dedupe | Full-retrieval planning reads every match when the visibility map is unset, and arrays double-count (TA 1, 2) |
| `DISTINCT` in the driver for arrays | For `in` and ranges the index is ordered by value, not `record_id`, so the dedupe becomes a hash step that reads every match before the first row (Security) |
| Another kit rerun with no change | Two valid misses out of six. And without A4-5 a third miss would teach us nothing. |
| Physically cluster `records` by the filter, or promote `priority` (A3) in the kit | Clustering helps one field and decays with writes. Promotion hides the side-table path that A1's gate is about. |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS.
1. **Axis moved:** X3 (speed). Band (i) counts for all-rows callers become bounded by the cap, not by physical order.
2. **Pain point:** reduces CP-FW-01 ("slow loading at high ticket volume"). The admin "N+" share drops for selective filters.
3. **Measured by:** S-1294 (A, B), A4-6 (2) and (3).
4. **Parity:** I1–I9 unchanged.
