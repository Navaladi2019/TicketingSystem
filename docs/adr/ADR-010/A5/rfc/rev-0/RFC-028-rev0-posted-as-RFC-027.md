---
type: rfc
id: RFC-027
title: "ADR-010-A5: a selective data filter picks shape R for the region count (filter-driven R selector)"
status: DRAFT (rev 0)
date: 2026-12-06
issue: TICK-1293
from: TICK-1244 (fail clause at 200k, SSE comment 01a24b15, 2026-12-06 11:20Z)
amends: "ADR-010-A2 A2-5 (the count is no longer always CC), A2-6 requirement 1 (a request filter feeds a probe); ADR-010-A3 A3-2 (selector order), A3-5 (bounds), A3-7 (security); ADR-010-A4 A4-8 (bound wording)"
numbering: "RFC-027 assumed: the highest RFC in docs/adr/ is RFC-026 (ADR-004-A3). ADR-010-A5 assumed: A4 is the highest ADR-010 amendment."
author: Solution Architect
---

# RFC-027: a selective data filter picks shape R for the region count

> **Invariants source.** The project description is empty, so the invariant check is **incomplete**. As in ADR-010-A2, A3 and A4, this RFC checks against ADR-001 I1 to I9. It touches I1 (tenant wall), I5 (the SQL list filter and the Go single-record check agree) and I8 (configuration over code), plus the Epic 06 150 ms list budget. It does not touch Temporal determinism, the script sandbox or Mastra.

## In plain words

- **The problem.** A ticket list filtered by one rare value (`filter[branch]=ou-9103`, 215 matches) should cost about the same however many tickets of that type exist. For a caller with a region rule ("tickets in my part of the organisation", an `under` rule), it does not. The total above the list (the **count**) visits every unit (box in the org chart) of the caller's subtree and reads that unit's tickets, and only then checks the filter. At 200,000 tickets of one type and 10,111 units that takes 123 ms and 68,109 buffer reads. The page itself is fine (4 to 5 ms).
- **The fix already exists as SQL.** ADR-010-A3 added shape **R**: build the subtree's unit set once (a hash table), then read candidate tickets and keep those whose unit is in the set. With the filter present, PostgreSQL then reads the 215 matches from the filter's index and checks each one: **5.5 ms** in the same hand replay. A3 just never picks R for a big type, because without a filter R would read all 200,000 tickets.
- **What changes.** One new rule in the shape selector: if the request carries an equality filter on a text field, first count that filter's matches, stopping early at a small limit. If the matches are few, both next to a fixed ceiling and next to the subtree's size, the count uses R. Otherwise nothing changes.
- **What does not change.** Rows and totals. Every shape asks the same question of each ticket (A2-6). The selector changes speed, never results.
- **Codes used below** (as in A2 to A4): **U** the start units of one `under` leaf; **S** the units at or below U; **n** the folded probe's closure count of S (capped at U_hash); **N̂_e** the estimated records of this type in this tenant; **K\*** A2's density threshold, clamp(0.8·√(page·N̂_e), 1,000, 20,000); **α = 3.3**, **U_cert = 10,111**, **U_hash = 20,222** A3's constants; **C3, W0, CC, P3** A2's SQL texts; **R** A3's records-driven text. New here: **f** the filter's match count, **F\*** its ceiling, **β** the matches-per-unit crossover.

## Recommendation

Amend A2/A3 with **a selection rule, not a new SQL leaf**:

> For a surviving `under` leaf, when A3-2 would not pick R and the request carries at least one **eligible** data filter (below), the folded probe also returns **f**, the smallest capped match count among the eligible filters. **R is used for the count when f ≤ F\*, f ≤ β·n and n < U_hash.** The page keeps A3's choice in rev 0. In every other case A3's order is unchanged.

Provisional numbers, to be set by the spike (SP-1g, below): **F\* = K\***, **β = 1.0**. At the bench point (N̂_e = 200,000, page 51) F\* = 2,555.

## Context

### What TICK-1244 measured (SSE, comment 01a24b15; InstaBox 4 vCPU / 7 GiB, `postgres:16.10`, P3-36 seed plus `bench_conc` at 200,000)

| Row, root, handler p95 | Today |
|---|---|
| branch only, agents / count-only | **136.0 / 131.3 ms** |
| `state=new` | 16.9 / 20.5 ms |
| branch + `state=new` | 11.7 / 9.7 ms |
| unfiltered | 10.5 / 9.8 ms |

- N̂_e = 200,000 > α·U_cert ≈ 33,400, so **A3-2 step 3** rules R out with no closure count. P3 picks W0 for the page, and the count is **CC**.
- The count has five `UNION ALL` arms. Four take under 3 ms. The region arm (`internal/authz/acl.go:763`, `shape.go:167`) loops `loops=10111` over units through `records_org_unit`, 139 ms, 65,392 buffers, estimate 7 rows against 202. The `rfv_text_value` probe (215 rows, 5 buffers) is inside that loop.
- Hand replay of the same count, three runs each:

| Region arm / data filter | Time |
|---|---|
| CC (today) / correlated `EXISTS` (today) | 156 ms |
| CC / `r.id IN (SELECT record_id …)` | 5,850 ms |
| CC / `r.id = ANY(ARRAY(…))` | 2,140 to 6,100 ms |
| `r.org_unit_id IN (closure descendants)` / correlated `EXISTS` (today) | **5.5 ms** (plan: `rfv_text_value` → `records_pkey`, 215 probes) |

- The count runs under `CountBudget` = 140 ms (`internal/records/store/list.go:141`, ADR-006-A2 A2-2). Above it the total becomes "unknown" instead of failing. At 200k the count is already at 123 ms; at 400k it would cross the budget and the list would lose its total. That is the user-visible failure.

### Why this is A3's R and not a new shape

The 5.5 ms row is the region term as `r.org_unit_id IN (closure of U)`. A3-1's R text is the same membership test wrapped in `( … ) IS TRUE`, which keeps the sublink a hashed SubPlan. **Assumption A-1 (not verified):** the exact A3-1 text, inside the five-arm `UNION ALL` count and in its negated form (`AND NOT <earlier branches>`, A4), gets the same `rfv_text_value` → `records_pkey` plan. The SSE's replay did not say whether `IS TRUE` was present or which arm order was used. SP-1g verifies it; if it fails, this RFC is wrong and comes back as rev 1 with a new leaf text.

### Where the code is today

- `ChooseListShapes(ctx, tx, pol, p, def, page)` (`internal/authz/shape.go:195`) sees the policy, the principal, the type and the page size. It does **not** see the request's filters, by design (A2-6 requirement 1: "P3 runs only for ACL-policy `under` leaves").
- The handler (`internal/server/records_list.go:505`) calls it after `checkPlan` (the masked-field gate) and `resolveFilters`, so by then every data filter is resolved to a `fieldindex` field with a storage kind and a value type.
- A data filter renders as `EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $f AND v.value = $v COLLATE "C")` (`records_list_index.go:164`), or, while an ADR-009 backfill window is open on that field, as `(<stored> OR (<default true> AND <field absent>))` or a `UNION ALL` second arm (`records_list.go:247-262`).
- `rfv_text_value ON rfv_text (tenant_id, field_id, value, record_id)`, with MCV statistics on (tenant, field, value).

## Domain model and boundaries

| Concept | Owner | Change |
|---|---|---|
| Request filter parsing, masked-field gate, backfill window | `internal/server` (list handler) | Builds a new, narrow value: the eligible filters, as (field id, value) pairs. No SQL. |
| Shape selection, probe SQL, shape texts | `internal/authz` (`shape.go`) | Accepts the eligible filters, adds f to the folded probe, adds the new rule. Owns the probe's SQL text, including the fixed table name `rfv_text`. |
| Count and page statements | `internal/records/store` | None. R's count text already exists (A3-1, A4). |
| Field index tables | `internal/fieldindex`, migrations | None. No schema change, no new index. |

The handler passes **values, not SQL**: `authz.MatchFilter{FieldID uuid.UUID; Value string}`. `authz` renders the probe itself, so the request never contributes SQL text to an authz statement, and the probe can only ever read `rfv_text` by `(tenant_id, field_id, value)`.

## Decisions proposed (become A5-1 … A5-n in the ADR)

### D1. Eligible filter

A data filter is eligible for f iff **all** hold:
1. its field's storage is the text side table (`rfv_text`); slot-stored fields (ADR-006-A3 promoted slots) and other side tables are not eligible in v1;
2. its operator is `eq`, or `in` with exactly one value (the renderer already turns that into `=`);
3. no ADR-009 backfill window is open on that field for this request (`pl.windowFor(prop)` false), because then the stored `EXISTS` is not the whole predicate and f would undercount;
4. it passed `checkPlan` (the masked-field gate). This already holds by order; the ADR states it as a requirement so a refactor cannot move the probe before the gate.

Fixed-column filters (`state`, `group_id`, …) and non-equality operators are not eligible. A request with no eligible filter runs A3 unchanged, with no extra statement and no extra column.

### D2. The match count f

For each eligible filter i: `f_i = count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $t AND field_id = $fi AND value = $vi COLLATE "C" LIMIT F*+1)`. That is an index-only range read of `rfv_text_value`, at most F\* + 1 entries. **f = min_i f_i.** Several eligible filters are ANDed in the list, so the list's matches are at most f; taking the minimum is sound and costs at most (F\* + 1) index entries per eligible filter. The number of eligible filters is bounded by the number of distinct filterable fields in the request (one `EXISTS` per field, ADR-006 D7).

f counts rows of `rfv_text`, so an array field with a value repeated at several `ord` positions counts once per position. That over-counts, which only makes R less likely (cost only, never rows).

### D3. The selector (amends A3-2)

Per surviving `under` leaf, in order:
1. **A2-5a** (N̂_e ≤ K\*): W0 page and count, no probe. Unchanged.
2. **A3-2 steps 2 to 4** as today. If they pick R, done: R already reads at most about 33,400 records, and the filter only narrows it.
3. **New step (A5).** Otherwise, if the request has eligible filters, the probe also computes f and n (D4). **R for the count iff f ≤ F\*, f ≤ β·n and n < U_hash.** The page takes the shape A3 gives it (C3 or W0, from P3).
4. Otherwise A3's result, unchanged.

Missing N̂_e: F\* = K\* at its floor of 1,000; step 3 still applies. A missing estimate makes F\* small, which errs toward CC.

Why each test:
- **f ≤ F\*** bounds R's work by a ceiling that does not depend on the subtree: at most F\* pkey probes. F\* = K\* reuses A2's computed threshold, which already scales with √(page·N̂_e) and is clamped to 20,000.
- **f ≤ β·n** keeps CC where CC is cheaper: a small subtree with a broad filter. CC's cost grows with n (about 13.7 µs per unit in TICK-1244: 139 ms / 10,111); R-with-filter grows with f (about 12 µs per match: (5.5 ms − about 3 ms hash build) / 215). So provisionally β = 1.0. SP-1g measures it.
- **n < U_hash** keeps R's closure set a hashed SubPlan (A3-5, A3-R4).

### D4. One statement (amends A3-2 step 4)

The f counts and the closure count fold into the probe statement, so the round trips do not change:

This applies on the path where A3 ran P3 alone (step 3, N̂_e > α·U_cert, or a missing N̂_e). Where A3's folded probe already runs (step 4), f is one more column of it.

```sql
SELECT acl_f.f, acl_s.n, (<P3 at K*>) AS m
FROM (SELECT LEAST(<f_1>, <f_2>, …) AS f) acl_f
CROSS JOIN LATERAL (
  SELECT count(*) AS n FROM (SELECT 1 FROM <canonical-U closure> LIMIT $uhash) acl_z
  WHERE acl_f.f <= $fstar          -- no closure rows read when the filter is broad
) acl_s
```

- **P3 still runs in rev 0**, because the page keeps A3's choice and needs P3's m (D5). If rev 1 switches the page to R as well, P3 moves under a `CASE` as in A3-2 step 4 and is skipped on the R path.
- When f > F\*, the closure count reads nothing. The added cost is the f reads only (at most F\* + 1 index entries per eligible filter).
- When f ≤ F\*, the closure count reads at most U_hash rows (about 5 ms at 10,111 units, A3-5).
- The exact text is the implementation's. The ADR fixes the inputs, the order and the bounds.
- A probe error is a 500 and never falls back (A2-6).

### D5. The page in rev 0: unchanged

The page is 4 to 5 ms today at 200k. TICK-1244 shows no page problem. Rev 0 keeps the page on A3's choice (W0 or C3), which means a leaf can now have **W0/C3 page with R count**. That pairing is new: `ListShapes` today holds one shape per leaf for both statements. The ADR adds a per-leaf count shape. SP-1g also measures R for the page; if it is no worse at every row, rev 1 may switch the page too and drop P3 from the R path. Not switching keeps the change narrow.

### D6. Bounds (amends A3-5, A4-8)

- On the new path R's count reads at most **f ≤ F\* ≤ 20,000** records through `records_pkey`, driven from `rfv_text_value`, plus one hashed build of n < U_hash closure rows, plus the earlier branches' arms as today.
- **This bound depends on the plan** (assumption A-2): R's text itself does not force the drive from `rfv_text_value`. If the planner drives from `records` instead, R reads the type's records (200,000 here, worse than CC). The CI plan test pins the drive (Consequences). A stale-high `rfv_text` statistic is the realistic trigger; it is a cost risk, never a rows risk.
- The probe reads at most (F\* + 1) × (eligible filters) index entries, plus U_hash closure rows only when f ≤ F\*.

### D7. Visibility (A2-6, A3-4)

Unchanged. R is already in the agreement suite. f, F\*, β and n select SQL text only. A wrong f changes cost, never rows. The data filter is still applied to every row in every shape; f is never used as a predicate.

### D8. Security (A2-6 requirement 1 is amended; needs the Security & Multi-Tenancy Reviewer)

A2-6 requirement 1 and AR-TICK-1040-01's trigger both say: no client-supplied filter may run the probe without a new security review. This RFC asks for that review. Proposed text:

1. **Requirement 1, amended.** The folded probe may read `rfv_text` for eligible filters (D1) only, with the field id and value bound as parameters, rendered by `internal/authz` from `MatchFilter` values. It runs after the masked-field gate. A masked field never reaches it.
2. **Requirement 2** gains f, F\*, β and the per-leaf count shape on the never-exposed list (no response header, no log or span with a tenant or user id).
3. **Requirement 3:** `$t` in every f subquery is the transaction's tenant (`tenancy.TenantOf`), as for P3. RLS on `rfv_text` (`rfv_text_select_app`) also applies.
4. **Requirement 4, extended cross-tenant test:** tenant B has more than F\* `rfv_text` rows with A's field id and A's value (FKs permitting, else B's own field with the same value). A's f, A's choice and A's rows and total are unchanged by B.
5. **Accepted risk, one more bit, inside the tenant.** Time-to-response can reveal whether the number of this type's records in the tenant whose field equals the filter value is at most min(F\*, β·n), **including records the caller cannot read**. Proposed sentence for AR-TICK-1040-01: *"Under ADR-010-A5, time-to-response can also reveal whether at most min(F\*, β·|S|) records of the entity type, in the caller's tenant, hold the filtered value, counting records the caller cannot read. It changes no rows and depends on no other tenant's data."* My view, for the reviewer to confirm or reject: today's filtered list already reads every match through `rfv_text_value` (the 215-row probe in TICK-1244 includes invisible records), so its timing already carries a coarser form of this bit. A5 makes it a threshold. Severity proposal: 🟡 Low. This is not a tenant-isolation gap, so no human gate.

### D9. Observability

`authz_under_list_shape_total` gets no new label value: R chosen by A5 counts as `shape="records"` for the count. One new counter, `authz_under_filter_probe_total{outcome="records|cc|broad"}`, with no tenant, user, field or value label, so the trigger in R-3 can be read. (Open to dropping it if the Technical Architect prefers reusing the shape counter with a `reason` label.)

### D10. Constants, not settings

F\* and β are computed constants like K\*, α and U_cert: they guard a budget every tenant shares (I8 does not argue for a setting here; nothing an admin knows would set them better).

## Candidate designs

| | Design | Count cost at 200k, branch-only, root | Small subtree, broad filter | Change | Verdict |
|---|---|---|---|---|---|
| **A** | **This RFC:** f probe, R for the count when f ≤ min(F\*, β·n) and n < U_hash | about 5.5 ms + probe (Inferred) | keeps CC (f > β·n) | selector + one probe column; no SQL leaf, no schema | **Recommended** |
| B | Always R for the count when any data filter is present, no probe | about 5.5 ms | R reads every match of the type in the tenant (up to the type's size if the filter is broad) instead of the few units' records | smallest | Rejected: no bound when the filter is broad |
| C | Use planner estimates (`EXPLAIN` or `pg_stats` MCV on `rfv_text_value_mcv`) instead of f | about 5.5 ms | depends on statistics | no extra read | Rejected: a sampled statistic picks the plan, which A2 rejected for C1; MCV misses rare values, and `EXPLAIN` per request costs a planning round trip |
| D | A new filter-driven region text (`FROM rfv_text v JOIN records r … WHERE <region>`) | probably similar | n/a | new leaf text, new agreement-suite shape, branch negation rework | Rejected for rev 0: R already gives the plan in the replay (A-1); a new text is only the fallback if A-1 fails |

### Rejected so far (from TICK-1244)
- Data-filter rewrites (`IN`, `= ANY(ARRAY())`): measured 14 to 40 times worse.
- Join order and extended statistics: the per-unit `LATERAL` in CC fixes the loop, so neither removes it.
- Lifting R's `N̂_e ≤ α·U_cert` limit when a filter is present, without f: that is option B.

## Assumptions not verified

| # | Assumption | How it is checked |
|---|---|---|
| A-1 | The exact A3-1 R text (with `IS TRUE`), un-negated and negated inside the five-arm count, plans `rfv_text_value` → `records_pkey` at f = 215 | SP-1g plans, then the CI plan test |
| A-2 | The drive from `rfv_text_value` holds up to f = F\* (2,555 at the bench point; 20,000 at the clamp), so R's cost follows f | SP-1g f sweep |
| A-3 | β ≈ 1 (R-with-filter per match ≈ CC per unit) | SP-1g: CC and R at several (n, f) pairs |
| A-4 | The probe adds ≤ 2 ms on the broad-filter path (f > F\*) and ≤ 6 ms on the selective path at 10,111 units | SP-1g, probe timed alone |
| A-5 | `state=new`, unfiltered and branch+state rows do not regress (unfiltered has no eligible filter, so the code path is A3's; branch+state is eligible) | SP-1g |
| A-6 | Generic plans: the drive holds under `force_generic_plan` or the app keeps custom plans (`plan_cache_mode = force_custom_plan` on `nava_app`, A4-7) | plan test under both, report only for generic |

## Spike SP-1g (needs a CPU slot from the owner)

- **Who:** Technical Architect (verification seat), or the SSE with the TICK-1244 harness (PR #1129 adds the type-size env parameters). The throwaway diff adds `FixedCountShape(ShapeRecords)` for the count only, and the f probe behind a spike flag.
- **Where:** InstaBox 4 vCPU / 7 GiB, `postgres:16.10`, P3-01 settings, alone on the host.
- **Data:** P3-36 seed plus `bench_conc` at **200,000 and 400,000** records of one type, `ou-9103` at 215 matches; plus three more branch values at about 1,000, F\* (2,555 at 200k, 3,614 at 400k) and 2·F\* matches.
- **Rows** (handler p95 / p50, paired with the plain agent request, behind the floor gate, `NAVA_PERF_SECONDS=60`): branch-only at root (agents, count-only); unfiltered; `state=new`; branch + `state=new`; a small-subtree caller (|S| ≈ 100) with a broad filter (f > β·n), which must keep CC; the f sweep at root for β; the probe alone.
- **Plans:** R count un-negated and negated, at each f; the page under A3 and under R (for D5); one run under `force_generic_plan`.
- **Expected cost:** 4 cores for about 3 hours (two seeds of about 20 min each, about 40 rows at 60 s plus warm-up).
- **Pass:** branch-only at root ≤ 30 ms count at 200k and 400k (the 5.5 ms replay plus probe and noise); no other row worse than its TICK-1244 value beyond noise; the small-subtree row keeps CC; A-1 holds. **Fail on A-1 → rev 1 with design D.**

## Consequences (for the ADR)

- **One implementation task**, on TICK-1244 (backend, list compiler), created by the Technical Lead on ACCEPTED: `MatchFilter` and eligibility in `internal/server`, the f column and the new step in `internal/authz/shape.go`, a per-leaf count shape in `ListShapes`, F\* and β constants, the counter, the `docs/budgets.md` line, the AR-TICK-1040-01 sentence.
- **Tests:**
  - **Agreement suite:** every case also runs with W0/C3 page + R count, with and without a data filter, against `Allows`.
  - **Selector unit tests:** no eligible filter → A3 unchanged and no f column; f = F\* picks R, f = F\* + 1 does not; f = ⌊β·n⌋ picks R, one more does not; n = U_hash − 1 picks R, n = U_hash does not; a field in an open backfill window is not eligible; `in` with two values is not eligible; two eligible filters take the minimum; A2-5a still wins; a NULL P3 when the page needs it is a 500.
  - **Mutants:** `f_max_not_min`; `f_ignores_window`; `f_before_mask_gate` (an architecture test that the probe is called after `checkPlan`); `no_beta_term` (killed by the small-subtree selector test); `f_uncapped` (text test: the f subquery carries `LIMIT`).
  - **CI plan test:** at f = 215 and f = F\*, the R count (un-negated and negated) reads `rfv_text` through `rfv_text_value` and `records` through `records_pkey`, with `(hashed SubPlan n) IS TRUE`, and reads no more than f records rows.
  - **Cross-tenant test:** D8 item 4, plus a text test that every f subquery carries `tenant_id = $t`.

## Risks and residuals

| # | Risk | Owner | Trigger |
|---|---|---|---|
| R-1 | The planner drives R from `records` despite the filter (stale `rfv_text` statistics), so R reads the type's records | Postgres & Data Modeling Specialist | CI plan test fails, or a list with `shape="records"` from A5 above 100 ms p95 |
| R-2 | Only `rfv_text` equality is covered: a selective numeric, timestamp or slot filter keeps CC's cost | Solution Architect | A bench row with such a filter above 100 ms p95; extension is a further amendment with the same pattern |
| R-3 | f counts array positions, so a heavily repeated value under-uses R | Solution Architect | `outcome="broad"` dominates for a field known to be selective |
| AR-TICK-1040-01 (extended) | One more timing bit inside the tenant (D8 item 5) | Security & Multi-Tenancy Reviewer | As today, plus any requirement that per-value record counts are confidential from callers who can filter on that field |

## Competitive Gate (ADR-008), draft

1. **Axis moved:** X3 (speed). The filtered region count stops growing with the type's size: 123 ms → about 5.5 ms plus probe at 200k (Inferred until SP-1g), and the total stays known at 400k instead of hitting `CountBudget`.
2. **Pain points:** none added. No setting, limit or refusal. F\* and β are computed.
3. **Measured by:** SP-1g, then TICK-1244's rerun.
4. **Parity:** I1 (tenant-scoped probe, RLS), I5 (agreement suite), I8 (computed constants).

## Open questions for reviewers

1. **Technical Architect:** is F\* = K\* the right ceiling, or should F\* be its own crossover from the f sweep? Is the β·n term worth its complexity, or does F\* alone with A3's U_hash suffice in practice?
2. **Technical Architect:** the W0/C3 page + R count pairing (D5): accept a per-leaf count shape now, or wait for SP-1g and switch both statements together?
3. **Technical Architect:** multiple eligible filters: min over all (D2), or only the first, to bound probe cost?
4. **Security & Multi-Tenancy Reviewer:** D8, especially whether the new bit is Low given that today's filtered list already reads all matches.
5. **Postgres & Data Modeling Specialist:** A-1, A-2 and R-1: is there a planner input that makes the `rfv_text_value` drive fragile at f near F\*?
