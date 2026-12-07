---
type: rfc
id: RFC-028
title: "ADR-010-A5: a selective data filter picks shape R for the region count (filter-driven R selector)"
status: REVISED (rev 1)
date: 2026-12-06
issue: TICK-1293
from: TICK-1244 (fail clause at 200k, SSE comment 01a24b15, 2026-12-06 11:20Z)
amends: "ADR-010-A2 A2-5 (the count is no longer always CC), A2-6 requirement 1 (a request filter feeds a probe); ADR-010-A3 A3-2 (selector order), A3-5 (bounds), A3-7 (security); ADR-010-A4 A4-8 (bound wording)"
numbering: "RFC-028. Rev 0 was posted as RFC-027 (TICK-1293, 11:39Z). The RFC on TICK-1294 (ADR-006, 12:10Z) also took RFC-027, and PR #1130 already carries that number, so this RFC moves to RFC-028 to avoid a collision. ADR-010-A5 assumed: A4 is the highest ADR-010 amendment."
reviews: "Technical Architect round 1 (TICK-1293 comment 01a24b59, no blocking; T1 to T3, T8 to fix); Security & Multi-Tenancy Reviewer (comment 01a24b58, APPROVE isolation, H-1 and an ordering requirement)"
author: Solution Architect
---

# RFC-028: a selective data filter picks shape R for the region count

> **Invariants source.** The project description is empty, so the invariant check is **incomplete**. As in ADR-010-A2, A3 and A4, this RFC checks against ADR-001 I1 to I9. It touches I1 (tenant wall), I5 (the SQL list filter and the Go single-record check agree) and I8 (configuration over code), plus the Epic 06 150 ms list budget. It does not touch Temporal determinism, the script sandbox or Mastra.

## Rev 1 changelog

| Item | Change |
|---|---|
| **TA T1:** β·n misses a dense small subtree (CC reads every record of S, not only one row per unit) | **Adopted as proposed.** The rule gains the term `f ≤ m`, where m comes from P3, which already runs on this path: R iff f ≤ F\*, n < U_hash and (f ≤ β·n or f ≤ m). When f ≤ m, R reads at most f ≤ m records and CC reads at least m, so R never reads more than CC, whatever β is. D3. A spike row decides it (dense small subtree). |
| **TA T2:** F\* = K\* depends on the page size, but the count does not | **Adopted.** F\* becomes a **computed constant** set by SP-1g's f sweep: the largest f at which the R count (un-negated and negated) still drives from `rfv_text_value` and stays at or under 30 ms at \|S\| = U_cert. It is clamped at 20,000. Provisional value until SP-1g: **2,500**. D3, D10. Spike row: page 1 and page 51 pick the same shape. |
| **TA T3:** "R reads at most f records" holds only if the plan drives from the minimal filter | **Adopted.** D6 is reworded. The CI plan test gains a two-text-filter case. |
| **TA T7:** no cap on the number of probed filters E | **Adopted.** At most the **first 3 eligible filters in field-id order** are probed, so the choice is deterministic. D2. |
| **TA T8:** n = 0 when not counted looks like an empty subtree | **Adopted.** n is NULL when f > F\* ("not counted"), and the rule treats NULL n as "no R". D4. |
| **TA T9, T10, T11, T5** | Confirmed. The per-leaf count shape is accepted now (D5), and so are eligibility (D1), the separate counter (D9) and custom plans (A-6). No change. |
| **TA T4, T6** (verify-by-spike) | Stay with SP-1g. T6 adds a probe row right after a bulk write that reports `Heap Fetches:`. |
| **Security H-1:** with a tiny subtree, the threshold min(F\*, β·n) becomes an exact existence test | **Adopted, adapted to T1.** A floor on n alone would undo T1's dense small subtree (\|S\| = 100, m > K\*). So the floor is on the **effective threshold**: the A5 step runs only when max(β·n, m) ≥ **T_min = 1,000** (K\*'s floor). Then any threshold timing can reveal is at least 1,000 records. Below the floor, CC reads fewer than 1,000 records and visits fewer than 1,000/β units, about 14 ms at most, so little is lost. D3, D8. |
| **Security ordering requirement** | **Adopted.** D1 states the order checkPlan → resolveFilters → resolveWindow → probe. Today `resolveWindow` runs after `ChooseListShapes` (`records_list.go:505` against `:511`), so the implementation moves it earlier. An architecture test, `probe_before_window`, sits next to `f_before_mask_gate`. |
| **Security tests** | D8 item 4 adds the same-UUID case: B holds a `record_index_fields` row with A's field id. A mutant removes the explicit `tenant_id = $t`, so the test shows RLS alone holds. |
| **TA note: m feeds the selection** | D8 item 5 lists m beside f. It is the same class of bit that A2-6 already accepts for P3. |

## In plain words

- **The problem.** A ticket list filtered by one rare value (`filter[branch]=ou-9103`, 215 matches) should cost about the same however many tickets of that type exist. For a caller with a region rule ("tickets in my part of the organisation", an `under` rule), it does not. The total above the list (the **count**) visits every unit (box in the org chart) of the caller's subtree and reads that unit's tickets, and only then checks the filter. At 200,000 tickets of one type and 10,111 units that takes 123 ms and 68,109 buffer reads. The page itself is fine (4 to 5 ms).
- **The fix already exists as SQL.** ADR-010-A3 added shape **R**: build the subtree's unit set once (a hash table), then read candidate tickets and keep those whose unit is in the set. With the filter present, PostgreSQL then reads the 215 matches from the filter's index and checks each one: **5.5 ms** in the same hand replay. A3 just never picks R for a big type, because without a filter R would read all 200,000 tickets.
- **What changes.** One new rule in the shape selector. If the request carries an equality filter on a text field, the selector first counts that filter's matches, stopping early at a small limit. The count uses R when the matches are few on two tests. First, they are below a fixed ceiling. Second, they are below either the subtree's size or the number of tickets already found in the subtree. Otherwise nothing changes. Very small, sparse subtrees never use the new rule: they are cheap anyway, and this keeps response time from telling a caller whether a value is rare.
- **What does not change.** Rows and totals. Every shape asks the same question of each ticket (A2-6). The selector changes speed, never results.
- **Codes used below** (as in A2 to A4): **U** the start units of one `under` leaf; **S** the units at or below U; **n** the folded probe's closure count of S (capped at U_hash); **N̂_e** the estimated records of this type in this tenant; **K\*** A2's density threshold, clamp(0.8·√(page·N̂_e), 1,000, 20,000); **α = 3.3**, **U_cert = 10,111**, **U_hash = 20,222** A3's constants; **C3, W0, CC, P3** A2's SQL texts; **R** A3's records-driven text. New here: **f** the filter's match count; **F\*** its ceiling, a constant; **β** the matches-per-unit crossover; **m** P3's capped count of records under S (A2-5); **T_min** = 1,000, the floor of the threshold.

## Recommendation

Amend A2/A3 with **a selection rule, not a new SQL leaf**:

> For a surviving `under` leaf, when A3-2 would not pick R and the request carries at least one **eligible** data filter (below), the probe also returns **f**, the smallest capped match count among at most three eligible filters, and n, the closure count. **R is used for the count iff f ≤ F\*, n < U_hash, max(β·n, m) ≥ T_min, and (f ≤ β·n or f ≤ m).** The page keeps A3's choice. In every other case A3's order is unchanged.

Provisional numbers, set by the spike (SP-1g, below): **F\* = 2,500** (a constant, not K\*), **β = 1.0**, and **T_min = 1,000** (fixed, K\*'s floor).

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

The 5.5 ms row is the region term as `r.org_unit_id IN (closure of U)`. A3-1's R text is the same membership test wrapped in `( … ) IS TRUE`, which keeps the sublink a hashed SubPlan. **Assumption A-1 (not verified):** the exact A3-1 text, inside the five-arm `UNION ALL` count and in its negated form (`AND NOT <earlier branches>`, A4), gets the same `rfv_text_value` → `records_pkey` plan. The SSE's replay did not say whether `IS TRUE` was present or which arm order was used. SP-1g verifies it. If it fails, this RFC comes back on the revise path with design D, a new leaf text.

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

### D1. Eligible filter, and the order of steps

A data filter is eligible for f iff **all** hold:
1. its field's storage is the text side table (`rfv_text`). Slot-stored fields (ADR-006-A3 promoted slots) and other side tables are not eligible in v1.
2. its operator is `eq`, or `in` with exactly one value (the renderer already turns that into `=`).
3. no ADR-009 backfill window is open on that field for this request (`pl.windowFor(prop)` false). With a window open, the stored `EXISTS` is not the whole predicate, so f would undercount and break D6's bound.
4. it passed `checkPlan` (the masked-field gate).

**Order (rev 1, Security):** `checkPlan` → `resolveFilters` → `resolveWindow` → `ChooseListShapes` (the probe). Today `resolveWindow` runs after `ChooseListShapes` (`internal/server/records_list.go:505` against `:511`), so the implementation moves it before. Architecture tests `f_before_mask_gate` and `probe_before_window` pin the order.

Fixed-column filters (`state`, `group_id`, …) and non-equality operators are not eligible. A request with no eligible filter runs A3 unchanged, with no extra statement and no extra column.

### D2. The match count f

- **At most E = 3 eligible filters are probed (rev 1, T7):** the first three in field-id order, so the choice is deterministic and the probe's cost is bounded.
- For each probed filter i: `f_i = count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $t AND field_id = $fi AND value = $vi COLLATE "C" LIMIT F*+1)`. That is a range read of `rfv_text_value`: index-only when the visibility map is current, up to F\* + 1 heap fetches right after a bulk write (T6, measured by SP-1g).
- **f = min_i f_i.** The list ANDs its filters, so its matches are at most f. As a *selection* input the minimum is sound. Which filter drives the plan is the planner's choice (D6).
- f counts rows of `rfv_text`, so a value repeated at several `ord` positions of an array field counts once per position. That over-counts, which only makes R less likely (cost only, never rows).

### D3. The selector (amends A3-2)

Per surviving `under` leaf, in order:
1. **A2-5a** (N̂_e ≤ K\*): W0 page and count, no probe. Unchanged.
2. **A3-2 steps 2 to 4** as today. If they pick R, done: R already reads at most about 33,400 records, and the filter only narrows it.
3. **New step (A5, rev 1).** Otherwise, if the request has eligible filters, the probe also returns f and, only when f ≤ F\*, n (D4; NULL otherwise). With m from P3 (which runs on this path anyway):

   > **R for the count iff f ≤ F\*, n is not NULL, n < U_hash, max(β·n, m) ≥ T_min, and (f ≤ β·n or f ≤ m).**

   The page takes A3's shape (C3 or W0, from m).
4. Otherwise A3's result, unchanged.

A missing N̂_e changes nothing here: F\* is a constant, and P3 runs at K\*'s floor as in A2.

Why each test:
- **f ≤ F\*** bounds R's work with a ceiling that does not depend on the subtree or the page: at most F\* `records_pkey` probes. **F\* is a computed constant (rev 1, T2),** not K\*. K\* scales with the page LIMIT, but the count does not depend on the page. SP-1g sets F\*: the largest f at which the R count, un-negated and negated, still drives from `rfv_text_value` and stays at or under 30 ms at \|S\| = U_cert. It is clamped at 20,000. Provisional value: 2,500.
- **f ≤ m (rev 1, T1)** covers a dense subtree. CC's region arm visits each unit and reads **every record of S** before the filter, so it reads at least m records. When f ≤ m, R reads at most f ≤ m records plus a hashed build of n closure rows, which is cheaper than CC's n-unit loop (A3-5). So R never reads more than CC, whatever β is. m is capped at K\* + 1, which only makes this term conservative. Example: \|S\| = 100 units holding 60,000 records with f = 215. β·n = 100 fails, but m = K\* + 1 ≥ 1,001 ≥ 215 passes, so R is chosen. Under rev 0, CC would have read 60,000 records.
- **f ≤ β·n** covers a sparse subtree, where m is small. CC's cost there is mostly the unit loop (about 13.7 µs per unit in TICK-1244, 139 ms / 10,111). R-with-filter costs about 12 µs per match ((5.5 ms − about 3 ms hash build) / 215). So β is provisionally 1.0, and SP-1g measures it.
- **max(β·n, m) ≥ T_min = 1,000 (rev 1, Security H-1)** keeps the threshold that timing can reveal at 1,000 records or more. Without it, a one-unit caller would get "does at most one record in the tenant hold this value?", an exact existence test on records the caller may not read. Below the floor, CC reads fewer than 1,000 records and visits fewer than 1,000/β units, about 14 ms at most, so little speed is lost. The floor applies to the effective threshold, not to n alone, so T1's dense small subtree keeps R. T_min is fixed at K\*'s floor, and SP-1g does not tune it.
- **n < U_hash** keeps R's closure set a hashed SubPlan (A3-5, A3-R4).

### D4. One statement (amends A3-2 step 4)

On the path where A3 ran P3 alone (step 3, N̂_e > α·U_cert, or a missing N̂_e), f, n and m fold into one probe statement, so the round trips do not change. Where A3's folded probe already runs (step 4) and does not pick R, f is one more column of it.

```sql
SELECT acl_f.f,
       CASE WHEN acl_f.f <= $fstar
            THEN (SELECT count(*) FROM (SELECT 1 FROM <canonical-U closure> LIMIT $uhash) acl_z)
       END AS n,                         -- NULL = not counted (rev 1, T8)
       (<P3 at K*>) AS m
FROM (SELECT LEAST(<f_1>, <f_2>, <f_3>) AS f) acl_f
```

- **n is NULL, not 0, when f > F\* (rev 1, T8).** "Not counted" stays distinct from "empty subtree", and D3 treats NULL n as no R, so a later change to the β term cannot pick R by accident. The `CASE` keeps the closure read off the broad path. The plan test checks that the scalar subquery is `never executed` when f > F\*.
- **P3 still runs,** because the page keeps A3's choice and D3 reads m.
- When f > F\*, the added cost is the f reads only: at most 3 × (F\* + 1) index entries.
- When f ≤ F\*, the closure count reads at most U_hash rows (about 5 ms at 10,111 units, A3-5).
- The exact text is the implementation's. The ADR fixes the inputs, the order and the bounds.
- A probe error is a 500 and never falls back (A2-6).

### D5. The page stays on A3's choice (confirmed, T9)

The page takes 4 to 5 ms today at 200k, and TICK-1244 shows no page problem. The page keeps A3's choice (W0 or C3). A leaf can now have a **W0/C3 page with an R count**, so `ListShapes` gains a per-leaf count shape. The page and count statements already render per leaf from `ListShapes.of(key)`, and every leaf text is in the agreement suite, so the pairing adds no predicate text (TA, T9: accept now). R for the page is out of scope. It would be a further amendment if a page row ever shows a need.

### D6. Bounds (amends A3-5, A4-8)

- On the new path, R's count reads at most **f ≤ F\* ≤ 20,000** records through `records_pkey`, **provided the plan drives from the `rfv_text_value` range of the minimal filter** (rev 1, T3). It also does one hashed build of n < U_hash closure rows, and the earlier branches' arms run as today.
- **The bound depends on the plan** (assumptions A-1, A-2). R's text does not force the drive from `rfv_text_value`, and the planner picks which filter's `EXISTS` drives from its own estimates, not from f. If the planner drives from `records` instead, R reads the type's slice of the covering index (A4). The TA notes that A4 made this alternative cheaper, so the flip is likelier as f grows toward F\*. That is risk R-1. The CI plan test pins the drive at f = 215 and f = F\*, with one and with two text filters. It is a cost risk, never a rows risk.
- The probe reads at most 3 × (F\* + 1) `rfv_text_value` entries, plus U_hash closure rows only when f ≤ F\*, plus P3 as today.

### D7. Visibility (A2-6, A3-4)

Unchanged. R is already in the agreement suite. f, n, m, F\*, β and T_min select SQL text only. A wrong f changes cost, never rows. The data filter still applies to every row in every shape, and f is never used as a predicate.

### D8. Security (A2-6 requirement 1 amended; Security APPROVE, comment 01a24b58)

1. **Requirement 1, amended.** The probe may read `rfv_text` only for eligible filters (D1), at most three. The field id and the value are bound as parameters, and `internal/authz` renders the SQL from `MatchFilter{FieldID, Value}` values. The probe runs after the masked-field gate and after `resolveWindow` (D1 order). A masked field never reaches it.
2. **Requirement 2** adds f, n, F\*, β, T_min and the per-leaf count shape to the never-exposed list: no response header, and no log or span that carries a tenant or user id.
3. **Requirement 3:** `$t` in every f subquery is the transaction's tenant (`tenancy.TenantOf`), as for P3. RLS on `rfv_text` (enabled and forced, `rfv_text_select_app`) also applies.
4. **Requirement 4, the extended cross-tenant test:**
   - (a) Tenant B holds more than F\* `rfv_text` rows with A's value: under A's field id where the FKs allow, otherwise under B's own field.
   - (b) **The same-UUID case (Security):** B has a `record_index_fields` row with A's field id, plus more than F\* `rfv_text` rows with A's value.
   - In both, A's f, A's chosen shape, A's rows and A's total are unchanged by B.
   - (c) A mutant removes the explicit `tenant_id = $t` from the f subquery, and (b) must still pass, which shows that RLS alone holds.
   - (d) A text test checks that every f subquery carries `tenant_id = $t` and `LIMIT`.
5. **Accepted risk, inside the tenant (Low, accepted by Security).** The sentence for AR-TICK-1040-01: *"Under ADR-010-A5, time-to-response can also reveal whether at most a threshold of records of the entity type, in the caller's tenant, hold a filtered value of a field the caller may read, counting records the caller cannot read. The threshold is min(F\*, max(β·|S|, m)) and is never below 1,000 records. m is P3's capped count of records under U. It changes no rows and depends on no other tenant's data."* m already feeds A2's page choice, under the same accepted bit (TA note).

### D9. Observability

`authz_under_list_shape_total` gets no new label value: a count R that A5 chose counts as `shape="records"`. One new counter, `authz_under_filter_probe_total{outcome="records|cc|broad|floor"}`, has no tenant, user, field or value label (TA, T11: accepted). `floor` marks the cases that T_min sent to CC.

### D10. Constants, not settings

F\*, β and T_min are computed constants, like K\*, α and U_cert. They guard a budget every tenant shares, so I8 does not argue for a setting, and no admin knowledge would set them better. **F\* no longer follows K\* (T2).** A test asserts T_min == KStarMin, so the two move together.

## Candidate designs

| | Design | Count cost at 200k, branch-only, root | Small sparse subtree, broad filter | Dense small subtree, selective filter | Verdict |
|---|---|---|---|---|---|
| **A** | **This RFC (rev 1):** f probe; R for the count iff f ≤ F\*, n < U_hash, max(β·n, m) ≥ T_min, and (f ≤ β·n or f ≤ m) | about 5.5 ms + probe (Inferred) | keeps CC | R (f ≤ m) | **Recommended** |
| A0 | Rev 0: f ≤ min(F\*, β·n), F\* = K\* | same | keeps CC | keeps CC and reads all of S (T1) | Superseded by A |
| B | Always R for the count when any data filter is present, no probe | about 5.5 ms | R reads every match of the type in the tenant instead of a few units' records | R | Rejected: no bound when the filter is broad |
| C | Planner estimates (`EXPLAIN`, or `pg_stats` MCV on `rfv_text_value_mcv`) instead of f | about 5.5 ms | depends on statistics | depends on statistics | Rejected: a sampled statistic picks the plan, which A2 rejected for C1. MCV misses rare values, and `EXPLAIN` per request costs a planning round trip |
| D | A new filter-driven region text (`FROM rfv_text v JOIN records r … WHERE <region>`) | probably similar | n/a | n/a | Rejected while A-1 holds. It is the fallback if SP-1g fails A-1 |
| E | Floor on n alone (Security H-1 as first worded): the step runs only when n ≥ 1,000 | same | keeps CC | keeps CC (n = 100 < 1,000) | Rejected: it undoes T1. The floor on max(β·n, m) gives the same timing guarantee and keeps the dense case |

### Rejected so far (from TICK-1244)
- Data-filter rewrites (`IN`, `= ANY(ARRAY())`): measured 14 to 40 times worse.
- Join order and extended statistics: the per-unit `LATERAL` in CC fixes the loop, so neither removes it.
- Lifting R's `N̂_e ≤ α·U_cert` limit when a filter is present, without f: that is option B.

## Assumptions not verified

| # | Assumption | How it is checked |
|---|---|---|
| A-1 | The exact A3-1 R text (with `IS TRUE`), un-negated and negated inside the five-arm count, plans `rfv_text_value` → `records_pkey` at f = 215, **with A4's covering index present** (T4) | SP-1g plans, then the CI plan test |
| A-2 | The drive from `rfv_text_value` holds up to f = F\* (provisional 2,500), so R's cost follows f. With two text filters, the planner drives from the minimal one (T3) | SP-1g f sweep and two-filter row; this sets F\* |
| A-3 | β ≈ 1 (R-with-filter per match ≈ CC per unit on a sparse subtree) | SP-1g: CC and R at several (n, f) pairs |
| A-4 | The probe adds ≤ 2 ms on the broad path (f > F\*) at E = 1, stays within budget at E = 3, and adds ≤ 6 ms on the selective path at 10,111 units, **including right after a bulk write** (T6) | SP-1g, probe timed alone, `Heap Fetches:` reported |
| A-5 | The `state=new`, unfiltered and branch + state rows do not regress. Unfiltered has no eligible filter, so its code path is A3's. Branch + state is eligible | SP-1g |
| A-6 | Generic plans: the app keeps custom plans (`QueryExecModeExec`; `plan_cache_mode = force_custom_plan` on `nava_app`). **Confirmed by the TA (T5).** The generic plan is reported only, as in A4-7 | plan test report |

## Spike SP-1g (needs a CPU slot from the owner)

SP-1g is shape-deciding. A-1 decides between this design and option D, and A-2 and A-3 set F\* and β. So the ADR is not accepted before it runs.

- **Who:** the Technical Architect (verification seat), or the SSE with the TICK-1244 harness (PR #1129 adds the type-size env parameters). A throwaway diff adds `FixedCountShape(ShapeRecords)` for the count only, and the f probe behind a spike flag.
- **Where:** InstaBox 4 vCPU / 7 GiB, `postgres:16.10`, P3-01 settings, alone on the host.
- **Data:** the P3-36 seed plus `bench_conc` at **200,000 and 400,000** records of one type, with `ou-9103` at 215 matches. Three more branch values have about 1,000, 2,500 and 5,000 matches.
- **Rows:** handler p95 and p50, paired with the plain agent request, behind the floor gate, `NAVA_PERF_SECONDS=60`.
  1. branch only at root (agents, count-only); unfiltered; `state=new`; branch + `state=new`.
  2. **Small sparse subtree** (\|S\| ≈ 100, about 20 records per unit) with a broad filter. **Pass:** CC is kept (by T_min or β).
  3. **Dense small subtree (T1):** \|S\| ≈ 100 units holding at least 50,000 records, branch filter f ≈ 215. **Pass:** R is chosen through f ≤ m, and the count is ≤ 30 ms. Shown for contrast: CC above 100 ms.
  4. **Two text filters (T3):** f₁ ≈ 215 and f₂ ≈ 5,000. **Pass:** the plan drives from filter 1's `rfv_text_value` range and reads ≤ f₁ `records` rows.
  5. **Page 1 and page 51 (T2),** count-only, f ≈ 1,500. **Pass:** both pick the same shape.
  6. **f sweep** at root (215, 1,000, 2,500, 5,000, and up to 20,000 if the drive holds): sets F\* and β.
  7. **Probe alone** at E = 1 and E = 3, on the broad path, once settled and once right after a bulk write (before autovacuum), with `Heap Fetches:` (T6, T7).
- **Plans:** the R count, un-negated and negated, at each f; one report under `force_generic_plan`.
- **Expected cost:** 4 cores for about 3 h 10 min (two seeds of about 20 min each, about 50 rows at 60 s, plus warm-up).
- **Pass overall:**
  - the branch-only count at root is ≤ 30 ms at 200k and 400k;
  - no other row is worse than its TICK-1244 value beyond noise;
  - rows 2 to 5 pass;
  - A-1 holds.
- **On a failure:**
  - **A-1 fails** → back to this RFC with design D (a new leaf text). That counts as the revise path, not a third round.
  - **A-2 fails at small f** → F\* is set below the failing f. If F\* would fall under 500, the design is reconsidered.

## Consequences (for the ADR)

- **One implementation task** on TICK-1244 (backend, list compiler), created by the Technical Lead on ACCEPTED. It covers:
  - `MatchFilter`, eligibility, and the `resolveWindow` move in `internal/server`;
  - the f and n columns and the new step in `internal/authz/shape.go`;
  - the per-leaf count shape in `ListShapes`;
  - the F\*, β and T_min constants;
  - the counter;
  - the `docs/budgets.md` line;
  - the AR-TICK-1040-01 sentence.
- **Tests:**
  - **Agreement suite:** every case also runs with a W0/C3 page and an R count, with and without a data filter, against `Allows`.
  - **Selector unit tests:**
    - no eligible filter → A3 unchanged and no f column;
    - f = F\* picks R, and f = F\* + 1 does not;
    - with m small: f = ⌊β·n⌋ picks R, and one more does not;
    - with n small and m ≥ T_min: f = m picks R, and m + 1 does not;
    - max(β·n, m) = T_min − 1 keeps CC whatever f is;
    - n = U_hash − 1 picks R, and n = U_hash does not;
    - n NULL (f > F\*) never picks R;
    - a field in an open backfill window is not eligible;
    - `in` with two values is not eligible;
    - four eligible filters probe the first three by field id, and the result takes the minimum;
    - A2-5a still wins;
    - a NULL m is a 500.
  - **Mutants:**
    - `f_max_not_min`;
    - `f_ignores_window`;
    - `f_before_mask_gate` and `probe_before_window` (architecture tests on the call order);
    - `no_beta_term`;
    - `no_m_term` (killed by the dense selector test);
    - `no_tmin_floor`;
    - `n_zero_not_null`;
    - `f_uncapped` (a text test that every f subquery carries `LIMIT`);
    - `e_uncapped`;
    - `tmin_differs_from_kstarmin`;
    - `f_without_tenant_predicate` (the RLS-only run of D8-4c).
  - **CI plan test:**
    - at f = 215 and f = F\*, the R count (un-negated and negated) reads `rfv_text` through `rfv_text_value` and `records` through `records_pkey`, with `(hashed SubPlan n) IS TRUE`, and reads no more than f `records` rows;
    - with two text filters (215 and above F\*), it drives from the 215-match range;
    - when f > F\*, the probe's closure subquery is `never executed`.
  - **Cross-tenant test:** D8 item 4 (a) to (d).

## Risks and residuals

| # | Risk | Owner | Trigger |
|---|---|---|---|
| R-1 | The planner drives R from `records` (the covering index slice) instead of from the filter, so R reads the type's slice. Likelier after A4 as f grows toward F\* (T4) | Postgres & Data Modeling Specialist | CI plan test fails, or a list whose count A5 put on R is above 100 ms p95 |
| R-2 | Only `rfv_text` equality is covered. A selective numeric, timestamp or slot filter keeps CC's cost | Solution Architect | A bench row with such a filter above 100 ms p95. The extension would be a further amendment using the same pattern |
| R-3 | f counts array positions, so a heavily repeated value under-uses R | Solution Architect | `outcome="broad"` dominates for a field known to be selective |
| R-4 | T_min sends sparse subtrees with fewer than 1,000 units and records to CC even when R would be faster | Solution Architect | `outcome="floor"` lists above 30 ms p95 |
| AR-TICK-1040-01 (extended) | One more timing bit inside the tenant, with a threshold of at least 1,000 (D8 item 5) | Security & Multi-Tenancy Reviewer | As today, plus any requirement that per-value record counts are confidential from callers who can filter on that field |

## Competitive Gate (ADR-008), draft

1. **Axis moved:** X3 (speed). The filtered region count stops growing with the type's size: from 123 ms to about 5.5 ms plus the probe at 200k (Inferred until SP-1g). At 400k the total stays known instead of hitting `CountBudget`.
2. **Pain points:** none added. No setting, limit or refusal. F\*, β and T_min are computed.
3. **Measured by:** SP-1g, then TICK-1244's rerun.
4. **Parity:** I1 (a tenant-scoped probe under RLS), I5 (the agreement suite), I8 (computed constants).

## Open questions

All five rev 0 questions are closed:
1. **F\*:** a constant from SP-1g (T2). **β·n:** kept, with the m term added (T1).
2. **Page:** stays on A3's choice; the per-leaf count shape is accepted now (T9).
3. **Several filters:** the minimum over the first three by field id (T7).
4. **Security:** APPROVE at Low, with H-1 folded in as T_min (D3, D8).
5. **Postgres:** A-1, A-2 and R-1 go to SP-1g and the CI plan test. No further question.

None remain for the design. Two values are open, F\* and β, and SP-1g sets them.
