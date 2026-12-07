---
type: rfc
id: RFC-028
title: "ADR-010-A5: a selective data filter drives the region count (filter-driven count driver F)"
status: REVISED (rev 2, the revise path after SP-1g failed A-1; numbers from SP-1h)
date: 2026-12-07
issue: TICK-1293
from: TICK-1244 (fail clause at 200k, SSE comment 01a24b15, 2026-12-06 11:20Z)
amends: "ADR-010-A2 A2-5 (the count is not always CC), A2-6 requirement 1 (a request filter feeds the probe); ADR-010-A3 A3-2 (selector order), A3-7 (security); ADR-006 D7 is not changed (the filter's EXISTS stays in every arm)"
numbering: "RFC-028. Rev 0 was posted as RFC-027 (TICK-1293, 11:39Z). The TICK-1294 RFC (ADR-006, 12:10Z) also took RFC-027, and PR #1130 carries that number, so this RFC moved to RFC-028 at rev 1. ADR-010-A5 assumed: A4 is the highest ADR-010 amendment."
reviews: "Rev 0: Technical Architect round 1 (comment 01a24b59, no blocking; T1 to T3, T7, T8 fixed in rev 1); Security & Multi-Tenancy Reviewer (comment 01a24b58, APPROVE isolation, H-1 and ordering folded in rev 1). Rev 1 → SP-1g (TICK-1301, SSE comment 01a24e5a): A-1 failed for the un-negated R arm."
author: Solution Architect
---

# RFC-028: a selective data filter drives the region count

> **Invariants source.** The project description is empty, so the invariant check is **incomplete**. As in ADR-010-A2, A3 and A4, this RFC checks against ADR-001 I1 to I9. It touches I1 (tenant wall), I5 (the SQL list filter and the Go single-record check agree) and I8 (configuration over code), and the Epic 06 150 ms list budget. It does not touch Temporal determinism, the script sandbox or Mastra.

## Rev 2 changelog: why the design changed

Rev 1 reused A3's shape R for the count and assumed (A-1) that PostgreSQL would then drive the count from the filter's index. SP-1g (TICK-1301, 200k records, 215 matches, root, 10,111 units, 20 runs each) **refuted that for one of the two positions**:

| Count arm, region rule | Plan | Median / p95 |
|---|---|---|
| Today (CC, per-unit loop), 5 arms | loop over 10,111 units | 131.05 / 136.06 ms |
| R text, negated (after the other arms) | `rfv_text_value` → `records_pkey` (loops=215) | **4.36 / 5.87 ms** pass |
| **R text, alone (un-negated)** | **Index Only Scan `records_list_updated`, 200,000 rows**, then a hash semi-join to the 215 matches | **37.89 / 38.36 ms fail** |
| Predicate form (no `IS TRUE`), alone | `rfv_text_value` → `records_pkey` → closure PK probe | 0.57 / 0.92 ms |
| R alone with A4's covering index dropped (rolled back) | `rfv_text_value` → `records_pkey` | 2.7 to 3.3 ms |
| R alone with hash and merge joins off | still the index scan | 135.49 / 148.64 ms |

- **Cause:** A4's covering index (`records_list_updated … INCLUDE (org_unit_id)`) makes a full scan of the type's slice look cheap to the planner. The SSE's reading of the plan costs: the planner also charges the hashed SubPlan's start-up cost (about 689) on every `records_pkey` loop. That is risk R-1 (T4), and it fires at f = 215, not only near F\*.
- **What it means:** with R, *which* way PostgreSQL reads the count is the planner's choice. The planner chose wrongly at the bench point. No planner setting fixed it (joins off made it worse). **Any design that leaves the drive to the planner is the same bet.** That includes the predicate form, which was fastest here, because it is the text A3 added `IS TRUE` to stop the units from driving.

**Rev 2 makes the drive structural instead.** For the selected count arm, the filter's matches become the arm's **count driver**: the same `FROM … CROSS JOIN LATERAL (… LIMIT 1001)` structure that CC already uses (`internal/records/store/list.go`, `countArm`), driven by the matches instead of by the units. The planner cannot reorder a `LATERAL` subquery that has a `LIMIT`, so the arm reads each match once, whatever the statistics say. This is how A2 chose C3: "reads exactly m records whatever the statistics say".

| Item | Rev 1 | Rev 2 |
|---|---|---|
| Count arm text | A3's R leaf (`… IS TRUE`) | **Driver F:** distinct matches of the minimal filter → `LATERAL` read of that record by primary key → region as W0's closure-PK probe (D3) |
| Who picks the drive | the planner | the statement's structure |
| Hash build of the subtree | yes (n < U_hash) | **none**, so U_hash is no longer needed for F |
| Which filter drives with two filters (T3) | the planner | **the one with the smallest f**, chosen in Go |
| Selector inputs | f, n, m, F\*, β, T_min, U_hash | f, i\*, m′, F\*, γ, T_min (no n) |
| Security (D8) | APPROVE | unchanged in substance; one new read of `rfv_text` in the count, same tenant predicate and RLS |
| SP-1g rows 3 to 8 | not run | rerun as **SP-1h** with the F text: F-1 passed at 200k and 400k (Evidence) |
| Selector terms | f ≤ F\*, n < U_hash, max(β·n, m) ≥ T_min, (f ≤ β·n or f ≤ m) | **f ≤ F\*, γ·f ≤ m′, m′ ≥ γ·T_min** (SP-1h: CC follows records, not units; one F match ≈ 5 CC records) |

## In plain words

- **The problem.** A ticket list filtered by one rare value (`filter[branch]=ou-9103`, 215 matches) should cost about the same however many tickets of that type exist. For a caller with a region rule ("tickets in my part of the organisation"), it does not: the total above the list visits every unit (box in the org chart) of the caller's subtree and reads that unit's tickets before it checks the filter. At 200,000 tickets and 10,111 units that is 131 ms. The page itself takes 4 to 5 ms.
- **The first fix did not hold.** Rev 1 asked PostgreSQL to read the matches first. The spike showed that PostgreSQL sometimes still reads all 200,000 tickets instead, because a new index makes that look cheap. The choice belonged to PostgreSQL, so it could get it wrong.
- **What changes now.** For the total, the query is written so that it *must* start from the filter's matches: it takes the 215 matching ticket ids, looks up each ticket, and checks that ticket's unit against the caller's subtree. PostgreSQL has no other way to run it. The cost follows the number of matches.
- **When it applies.** Only when the request filters a text field on one value, and two quick, capped counts show it pays: the matches are at most 2,500, and the tickets under the caller's subtree are at least five times the matches (looking up one match costs about as much as the old way reading five tickets). Very small, sparse subtrees never use it: they are cheap anyway, and this keeps response time from telling a caller whether a value is rare.
- **What does not change.** Rows and totals, and the page list. Every arm still applies the full filter and the full access rule to each ticket. The new text only decides which tickets are looked at first.
- **Codes used below** (as in A2 to A4): **U** the start units of one `under` leaf; **S** the units at or below U; **n** the closure count of S (capped); **N̂_e** the estimated records of this type in this tenant; **K\*** A2's density threshold; **m** P3's capped count of records under S (A2-5); **C3, W0, CC, P3** A2's SQL texts; **R** A3's records-driven text. New here: **F** the filter-driven count driver; **f** the filter's match count; **i\*** the filter that gave it; **F\*** = 2,500 its ceiling; **m′** the records under S counted to 12,501; **γ** = 5, the cost of one F match in CC records; **T_min** = 1,000, the floor of the threshold.

## Recommendation

> For a surviving `under` leaf of a list with at least one **eligible** data filter (D1), the probe also returns **f** (the smallest capped match count among at most three eligible filters, and which filter gave it, i\*) and **m′** (the type's records under S, counted to 12,501). **The leaf's count arm uses driver F iff f ≤ F\*, γ·f ≤ m′, and m′ ≥ γ·T_min.** Otherwise the count is what A3 picks (CC or R). The page always takes A3's shape. No schema change and no new index.

Constants, set by SP-1h: **F\* = 2,500**, **γ = 5** (one F match costs about five CC records), **T_min = 1,000** (K\*'s floor). So: f ≤ 2,500, f ≤ m′/5, m′ ≥ 5,000.

## Context

### Where the code is today

- `ChooseListShapes(ctx, tx, pol, p, def, page)` (`internal/authz/shape.go:195`) picks each region leaf's shape. It does not see the request's filters, by design (A2-6 requirement 1).
- The handler (`internal/server/records_list.go:505`) calls it after `checkPlan` (the masked-field gate) and `resolveFilters`, and before `resolveWindow` (`:511`).
- The count statement is built by `CountStatement` (`internal/records/store/list.go:318`). A count term with a `CountDriver{From, Key}` renders as `(SELECT 1 FROM <From> CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE <term> AND r.org_unit_id = <Key> LIMIT 1001) acl_x LIMIT 1001)` (`countArm`, `:363`). CC is this, with the units and closure as `From`.
- A data filter renders as `EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $f AND v.value = $v COLLATE "C")` (`records_list_index.go:164`). It is ANDed into every count term.
- `rfv_text_value ON rfv_text (tenant_id, field_id, value, record_id)`; `records_pkey (tenant_id, id)`; `org_unit_closure` PK `(tenant_id, ancestor_id, descendant_id)`.

## Domain model and boundaries

| Concept | Owner | Change |
|---|---|---|
| Request filter parsing, masked-field gate, backfill window | `internal/server` | Builds `[]authz.MatchFilter{FieldID, Value}` for the eligible filters. No SQL. Moves `resolveWindow` before `ChooseListShapes`. |
| Shape selection, probe SQL, leaf texts, the F driver text | `internal/authz` | Takes the eligible filters, adds f to the probe, picks F, and returns F's driver for the leaf's count term as a `RegionDriver` (rendered by `authz`, fixed table name `rfv_text`). |
| Count statement | `internal/records/store` | `CountDriver` gains a `Col` field: the `records` column the driver's key equals (`org_unit_id` for CC, `id` for F). One line in `countArm`. |
| Field index tables | `internal/fieldindex`, migrations | None. |

The request never contributes SQL text: `authz` renders the driver from bound `MatchFilter` values.

## Decisions proposed (become A5-1 … A5-n)

### D1. Eligible filter, and the order of steps (unchanged from rev 1)

A data filter is eligible iff: (1) its storage is the text side table `rfv_text`; (2) its operator is `eq`, or `in` with one value; (3) no ADR-009 backfill window is open on its field for this request; (4) it passed `checkPlan`. **Order:** `checkPlan` → `resolveFilters` → `resolveWindow` → `ChooseListShapes`. Architecture tests `f_before_mask_gate` and `probe_before_window` pin it. A request with no eligible filter runs A3 unchanged, with no extra column.

### D2. The match count f (unchanged from rev 1, plus the argmin)

At most **E = 3** eligible filters, the first three by field id. For each: `f_i = count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $t AND field_id = $fi AND value = $vi COLLATE "C" LIMIT F*+1)`. **f = min_i f_i, and i\* = the filter that gave it** (ties: the lower field id). f counts `rfv_text` rows, so a value repeated at several `ord` positions of an array counts each time. That over-counts and only makes F less likely.

### D3. Driver F (new in rev 2): the text of the count arm

For a leaf whose count F was chosen, its count term gets this driver; the term's own text (`<term>`, which already ANDs the region leaf, every data filter and the earlier branches' negations) is unchanged:

```sql
(SELECT 1
 FROM (SELECT DISTINCT acl_fv.record_id
       FROM rfv_text acl_fv
       WHERE acl_fv.tenant_id = $t AND acl_fv.field_id = $fi* AND acl_fv.value = $vi* COLLATE "C") acl_fm
 CROSS JOIN LATERAL (
   SELECT 1 FROM records r
   WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND <term>
     AND r.id = acl_fm.record_id
   LIMIT 1001) acl_x
 LIMIT 1001)
```

- **The region leaf inside `<term>` renders as W0** (`walkLeaf`: `org_unit_id IS NOT NULL AND EXISTS (one closure-PK probe … OFFSET 0)`). That is one PK probe per match, no hash build and no dependence on n. The leaf's negated form, in later arms, is unchanged.
- **Why the plan is fixed.** A `LATERAL` subquery with a `LIMIT` is not pulled up, so the outer side (the matches) drives and each match costs one `records_pkey` probe. `DISTINCT` runs over at most about f `rfv_text_value` entries.
- **Why `DISTINCT`.** An array field can hold the same value at two `ord` positions. Without it, the record would be counted twice. Mutant `driver_without_distinct` is killed by an agreement case with such a record.
- **Why rows cannot change.** `<term>` already contains the filter's `EXISTS` on i\*. So every row of the term has a match and appears in `acl_fm` exactly once, and every row the driver yields satisfies `<term>`. The driver changes order and access, never membership. The data filter stays in the term on purpose: dropping it would make the driver part of the predicate.
- `$fi*` and `$vi*` reuse the filter's own placeholders where the renderer allows; otherwise they are new bound parameters. Either way they are values, never SQL.

### D4. The selector (amends A3-2; rule fixed by SP-1h)

Per surviving `under` leaf, A3 runs first and fixes the **page** shape and A3's count:
1. **A2-5a** (N̂_e ≤ K\*): W0 page and count, no probe. Unchanged. F is not considered.
2. **A3-2 steps 2 to 4** give the page shape and A3's count (CC or R).
3. **New step (A5).** If the request has eligible filters, the probe also returns f, i\* and **m′**: the records of this type under S, counted up to γ·F\* + 1 = 12,501 (D5). Then:

   > **The count uses F iff f ≤ F\*, γ·f ≤ m′, and m′ ≥ γ·T_min.**
   > With **F\* = 2,500**, **γ = 5** and **T_min = 1,000**: f ≤ 2,500, f ≤ m′/5, and m′ ≥ 5,000.

   This applies whether A3 picked CC or R.
4. Otherwise A3's count, unchanged.

**Why this form (SP-1h, TICK-1301 comment 01a24e91):**
- **CC's cost follows the records under S, not the units.** CC reads every record of S and probes the filter on each: about 3 µs per record (101 units / about 2,000 records: 6.9 ms; 1,011 / about 20,000: 55 ms; 3,033 / about 60,000: 172 ms). An empty subtree costs almost nothing even at 10,111 units (0.2 to 0.3 ms alone). TICK-1244's "13.7 µs per unit" was records per unit folded in. **So rev 1's β·n term is dropped:** it would pick F for a large empty subtree, where F loses (13.7 ms against 0.2 ms at f = 1,000).
- **F's cost follows f:** about 14 to 18 µs per match at small f, down to about 6 µs at f = 10,000 (the worst case, where no match is in S). One F match costs about **γ = 5** CC records. So rev 1's "f ≤ m" picked F where CC was 3 times faster (101 units, f = 1,000: F 18.2 ms against CC 6.9 ms, SP-1h finding 1). γ·f ≤ m′ fixes that cell: 5,000 > 1,998, so CC.
- **m′ is counted to a fixed cap, 12,501, not to K\* + 1.** K\* follows the page size, so a K\*-capped m would make the count's shape depend on the page (T2's objection, reappearing). The cap γ·F\* + 1 is the most the rule ever needs to compare. P3 already counts these records; on this path it runs with LIMIT max(K\*, γ·F\*) + 1, and the page reads min(m′, K\* + 1) exactly as before.
- **m′ ≥ γ·T_min keeps Security's H-1 promise:** the threshold timing can reveal, min(F\*, m′/γ), is never below 1,000 records. Below it, CC reads fewer than 5,000 records, about 17 ms at most.
- **F\* = 2,500:** the largest swept f at or under 30 ms was 4,000 (worst case, negated: p95 30.75 ms). But on spread data the 3,033-unit caller at f = 2,500 already reads 30.8 ms negated, so 2,500 keeps the margin (SSE's recommendation, adopted).

**Every SP-1h cell under this rule** (median ms, negated / alone):

| Caller, f | m′ | Rule picks | F | CC | Right call |
|---|---|---|---|---|---|
| root, 215 (200k) | ≥ 12,501 | F | 3.88 / 1.33 | 140.65 / 125.24 | yes |
| `ou-9101` dense, 215 (200k) | ≥ 12,501 | F | 3.84 / 1.31 | 116.78 / 101.77 | yes |
| root / `ou-9101`, 215 (400k) | ≥ 12,501 | F | 7.76 / 1.59; 7.78 / 1.62 | 513.03 / 417.19; 464.55 / 395.70 | yes |
| root, 1,000 (200k) | ≥ 12,501 | F | 22.5 / 16.3 | 393 / 391 | yes |
| empty subtree, any f | 0 | CC | 13.7+ | 0.2 to 6.2 | yes |
| 101 units spread, 215 | about 2,000 | CC (floor) | 3.2 / 0.9 | 6.9 / 4.0 | loses 3.7 ms, accepted (H-1) |
| 101 units spread, 1,000 / 2,500 | about 2,000 | CC | 18.2; 19.5 | 6.9; 7.6 | yes (finding 1 fixed) |
| 1,011 units spread, 215 / 2,500 | ≥ 12,501 | F | 3.4; 21.7 | 58.6; 54.7 | yes |
| 1,011 units spread, 10,000 | — | CC (f > F\*) | 38.5 | 30.3 | yes |
| 3,033 units spread, 215 / 2,500 | ≥ 12,501 | F | 3.8; 30.8 | 172.4; 171.8 | yes |

**The worst wrong call the rule can make:** m′ just above 5·f, with f near F\*. F reads about 20 to 30 ms where CC reads m′ ≈ 12,500 records, about 40 ms, so F still wins. Below the floor, CC is ≤ about 17 ms. F's cost is capped by F\* (about 30 ms); CC's is not (513 ms at 400k).

### D5. The probe (amends A3-2 step 4)

```sql
SELECT acl_f.f, acl_f.i,
       (SELECT count(*) FROM (<P3's records under canonical U>
                              LIMIT CASE WHEN acl_f.f <= $fstar THEN $mcap ELSE $kstar1 END) acl_p) AS m
FROM (<argmin of up to 3 capped f_i>) acl_f
```

- **No closure count n on this path.** Rev 1's n fed only β·n, which is dropped. Where A3's folded probe runs (A3-2 step 4), it keeps its own n for R, and f and i\* are extra columns of it.
- `$mcap` = max(K\*, γ·F\*) + 1 = 12,501 at the provisional values; `$kstar1` = K\* + 1, which is P3 as today. P3 reads at most `$mcap` records whatever \|S\| is (A2-5).
- **Measured** (SP-1h row 6, with the closure-count variant): P3 alone 1.11 ms; broad path E = 1, 1.80 ms; E = 3, 3.00 ms; selective at root, 1.93 ms; broad right after a bulk update with no vacuum, 2.42 ms. Reading m′ to 12,501 instead of 2,556 adds about 4 ms, inferred from P3's rate. It is paid only when f ≤ F\*, where F, if chosen, saves 30 ms or more. The implementation's plan test reports it.
- A probe error is a 500 and never falls back (A2-6).

### D6. The page stays on A3's choice (T9, confirmed)

`ListShapes` gains a per-leaf count shape (CC, R or F) next to the page shape. The page and the count already render per leaf.

### D7. Bounds

- F's arm reads at most the distinct matches of filter i\* (≤ about F\* = 2,500 `rfv_text_value` entries), one `records_pkey` probe per match, and one closure PK probe per match that passes the other conditions, stopping at 1,001 rows.
- **The outer drive comes from the text. The inner index comes from custom planning (SP-1h finding 2).** Under a generic plan, F alone reads `records` through `records_list_updated` rather than `records_pkey`: 845.60 ms at 200k and 2,276 ms at 400k (negated: 40.75 and 90.21 ms). The server plans every statement with its values: `QueryExecModeExec` (`cmd/nava-core/identity.go`, `allocator.go`) and `plan_cache_mode = force_custom_plan` on `nava_app` (`db/grants.yaml:58`; TA T5 confirmed). So F's bound holds **under custom plans**, and that dependency is written into A2-R4 (risk R-6). The CI plan test pins `records_pkey` as the inner node under the custom plan and reports the generic plan.
- A `LATERAL` with a `LIMIT` is not pulled up on PG 16.10. All 96 custom-plan F cells in SP-1h drove from the matches. A PostgreSQL change here is caught by the CI plan test (R-1).
- Earlier branches' arms run as today.
- The probe reads at most 3 × (F\* + 1) `rfv_text_value` entries and at most 12,501 records for m′ (only when f ≤ F\*).
- Concurrent writes between the probe and the count can add matches. Cost only.

### D8. Visibility (A2-6, A3-4)

F joins the agreement suite: every case also runs with F forced, with an eligible filter, against `Allows`. That includes a record with the filter value at two `ord` positions, a NULL `org_unit_id`, an empty U, and F in a negated (later) arm and in the first arm. f, i\*, m′, F\*, γ and T_min select SQL text only.

### D9. Security (A2-6 requirement 1 amended; rev 0 APPROVE carried, re-check asked for the driver)

1. **Requirement 1, amended.** The probe and driver F may read `rfv_text` only for eligible filters (D1), at most three for the probe and one (i\*) for the driver. Field id and value are bound parameters, and `internal/authz` renders the SQL from `MatchFilter` values. They run after the masked-field gate and after `resolveWindow`.
2. **Requirement 2** adds f, i\*, m′, F\*, γ, T_min and the per-leaf count shape to the never-exposed list.
3. **Requirement 3:** `$t` in every f subquery **and in the driver's `rfv_text` read** is the transaction's tenant (`tenancy.TenantOf`). RLS on `rfv_text` (enabled and forced) also applies. The driver's `records` read keeps `r.tenant_id = $1`.
4. **Requirement 4, the cross-tenant test (rev 1 items (a) to (d), extended):** with F forced, B's `rfv_text` rows under A's field id and A's value, and B's `record_index_fields` row with A's field id, change neither A's f, nor A's choice, nor A's rows, nor A's total. The RLS-only mutant (`tenant_id = $t` removed from the probe **and from the driver**) still passes. A text test checks `tenant_id = $t` in every f subquery and in the driver, and `LIMIT` in every f subquery.
5. **Accepted risk.** The sentence for AR-TICK-1040-01: *"Under ADR-010-A5, time-to-response can also reveal whether at most a threshold of records of the entity type, in the caller's tenant, hold a filtered value of a field the caller may read, counting records the caller cannot read. The threshold is min(F\*, m′/γ), where m′ is the type's records under U counted up to 12,501, and it is never below 1,000 records. It changes no rows and depends on no other tenant's data."* The driver adds no new signal: the count's time already depended on the filter's matches before A5.

### D10. Observability

`authz_under_list_shape_total` gains `shape="filter"` for a count that F drives. That is a new value on an existing label, so no series splits. `authz_under_filter_probe_total{outcome="filter|cc|broad|floor"}` (broad: f > F\*; floor: m′ < γ·T_min) has no tenant, user, field or value label.

### D11. Constants, not settings

F\* = 2,500, γ = 5 and T_min = 1,000 are computed constants, like K\*, α and U_cert. A test asserts T_min == KStarMin. The `docs/budgets.md` line: `ADR-010-A5 F selector: F* = 2,500, γ = 5 (SP-1h, TICK-1301, 2026-12-07, postgres 16.10, main 6cc0f72 + PR #1129): F count 1.3–7.8 ms at f = 215, 200k–400k, against CC 102–513 ms.`

## Candidate designs

| | Design | Drive chosen by | Evidence | Verdict |
|---|---|---|---|---|
| **F** | **Rev 2:** the filter's matches as the count driver (`LATERAL` + `LIMIT`), W0 region probe per match | the text (outer), custom plan (inner) | SP-1h: 96 of 96 custom cells drive from the matches; 1.3 to 7.8 ms at f = 215, 200k and 400k | **Recommended** |
| R | Rev 1: A3's R leaf for the count | the planner | SP-1g: alone, **37.89 ms, full slice scan** (A4 index) | Rejected |
| P | Predicate form without the per-unit loop | the planner | SP-1g: alone 0.57 ms, negated 3.02 ms; not swept | Rejected: a planner-chosen drive (A2 C1); A3 put `IS TRUE` on this text because the units can drive it. A concurrent decision on TICK-1301 (02:37Z) proposed it; rev 2 (02:39Z) superseded it before SP-1h ran |
| R−A4 | Drop A4's covering index | n/a | SP-1g: R alone 2.7 to 3.3 ms without it | Rejected: undoes A4 |
| B | Always F when a data filter is present, no probe | the text | SP-1h: empty subtree F 13.7 ms against CC 0.2 ms; f = 20,000 alone 104 ms against 0.2 | Rejected |
| β·n | Rev 1's sparse-subtree term | n/a | SP-1h: CC's cost follows records, not units | Dropped |
| H | Planner settings per statement | settings | SP-1g: joins off made it worse (135 ms) | Rejected |

## Evidence

**SP-1g** (TICK-1301, SSE comment 01a24e5a): refuted A-1 for R. See the rev 2 changelog.

**SP-1h** (TICK-1301, SSE comment 01a24e91; InstaBox 4 vCPU / 8 GB, `postgres:16.10`, `main` at `6cc0f72` + PR #1129, 20 runs per cell, `nava_app` with RLS, F and CC totals equal in every cell):
- **F-1 pass:** F negated / alone at f = 215: 3.88 / 1.33 ms (200k root), 3.84 / 1.31 (dense `ou-9101`), 7.76 / 1.59 (400k root), 7.78 / 1.62 (400k `ou-9101`). CC: 101.77 to 513.03 ms. Plan: `rfv_text_value` → `Unique` → Nested Loop `records_pkey` (loops=215) → closure PK SubPlan.
- **F-2:** F\* = 2,500 (D4).
- **F-3, replaced:** β is dropped; γ = 5 (D4).
- **F-4 pass:** probe ≤ 2 ms broad at E = 1, ≤ 6 ms selective (D5).
- **Generic plan:** F alone 845.60 ms (200k), 2,276 ms (400k). Custom plans are required (D7, R-6).
- **Also found:** today's CC at root with f = 1,000 takes about 390 ms (it probes `rfv_text` once per record, 200,000 loops). TICK-1244's 123 ms was the f = 215 cell.
- Raw output (`raw-200k.md`, `raw-400k.md`) and scripts (`sp1g.py`, `sp1h.py`, `seed.sh`, `plancheck.py`, `diag.py`) are archived with the ADR under `docs/adr/ADR-010/A5/spikes/`.

## Consequences (for the ADR)

- **One implementation task** on TICK-1244 (backend, list compiler), created by the Technical Lead on ACCEPTED:
  - `MatchFilter`, eligibility and the `resolveWindow` move (`internal/server`);
  - f, i\* and m′ in the probe, and the new step (`internal/authz/shape.go`);
  - driver F and `CountDriver.Col` (`internal/authz`, `internal/records/store/list.go`);
  - the per-leaf count shape;
  - the constants, the metric label and the counter;
  - the `docs/budgets.md` line;
  - the AR-TICK-1040-01 sentence.
- **Tests:**
  - **Agreement suite:** D8.
  - **Selector unit tests:**
    - no eligible filter → A3 unchanged and no f column;
    - f = F\* picks F, and F\* + 1 does not;
    - γ·f = m′ picks F, and m′ − 1 does not;
    - m′ = γ·T_min picks F, and γ·T_min − 1 does not;
    - A3 picked R and F's conditions hold → F;
    - four eligible filters: the first three are probed, the argmin drives, and a tie picks the lower field id;
    - m′ is read with `$mcap` only when f ≤ F\*;
    - the page's m equals min(m′, K\* + 1).
  - **Mutants:**
    - rev 1's list, without `no_beta_term`;
    - `no_gamma` (f ≤ m′), killed by the 101-unit f = 1,000 case;
    - `mcap_follows_kstar`;
    - `no_floor`;
    - `driver_without_distinct`;
    - `driver_drops_filter_from_term`;
    - `driver_uses_max_filter`;
    - `driver_without_tenant_predicate` (the RLS-only run);
    - `tmin_differs_from_kstarmin`.
  - **CI plan test (custom plan):** at f = 215 and f = F\*, alone and negated, the F arm is a Nested Loop over a `rfv_text_value` range, with `records_pkey` as the inner node and the closure PK SubPlan, and it reads no more `records` rows than the distinct matches. The generic plan is reported. A test asserts that `nava_app` keeps `plan_cache_mode = force_custom_plan`.
  - **Cross-tenant test:** D9 item 4.

## Risks and residuals

| # | Risk | Owner | Trigger |
|---|---|---|---|
| R-1 (rev 2) | A PostgreSQL release pulls up `LATERAL` + `LIMIT` | Postgres & Data Modeling Specialist | The CI plan test fails on an upgrade |
| R-2 | Only `rfv_text` equality is covered | Solution Architect | A bench row with a selective numeric, timestamp or slot filter above 100 ms p95 |
| R-3 | f counts array positions | Solution Architect | `outcome="broad"` dominates for a field known to be selective |
| R-4 | The H-1 floor sends subtrees with fewer than 5,000 records to CC (≤ about 17 ms; measured 3.7 ms lost at 101 units, f = 215) | Solution Architect | `outcome="floor"` lists above 30 ms p95 |
| R-5 | A3's R count without a filter keeps SP-1g's slice scan when it is the only arm (37.89 ms at 200k; types with N̂_e ≤ about 33,400 only) | Postgres & Data Modeling Specialist | A region-only list served by R above 100 ms p95 |
| **R-6 (new, A2-R4 extended)** | F's inner `records_pkey` read needs custom plans. Under a generic plan F alone takes 845 ms (200k) to 2,276 ms (400k) | Postgres & Data Modeling Specialist | `plan_cache_mode` on `nava_app` or the pgx exec mode changes; a change to cached or prepared statements re-runs the plan test under `force_generic_plan` |
| AR-TICK-1040-01 (extended) | D9 item 5 | Security & Multi-Tenancy Reviewer | As today |

## Competitive Gate (ADR-008)

1. **Axis moved:** X3 (speed). At f = 215 the filtered region count goes from 101.77 to 140.65 ms to 1.3 to 3.9 ms at 200k, and from 395.70 to 513.03 ms to 1.6 to 7.8 ms at 400k (SP-1h). At 400k the total stays known instead of hitting `CountBudget` (140 ms).
2. **Pain points:** none added. F\*, γ and T_min are computed.
3. **Measured by:** SP-1h, then TICK-1244's rerun.
4. **Parity:** I1 (tenant predicate and RLS on every `rfv_text` read), I5 (agreement suite with F), I8 (computed constants).

## Open questions for the re-check

1. **Technical Architect:** D3's guarantee is measured (96 of 96 cells). Do you accept `LATERAL` + `LIMIT` without a `MATERIALIZED` CTE? Do you accept the D4 rule (γ·f ≤ m′, a fixed 12,501 cap on m′, no β·n), and F overriding A3's R count?
2. **Technical Architect:** R-6. Is custom planning, plus the role-setting test, enough of a guard, or should F's inner read also be made index-explicit for generic plans?
3. **Security & Multi-Tenancy Reviewer:** does the rev 0 APPROVE carry to the driver's `rfv_text` read (D9 item 3), and to the floor as now written (m′ ≥ 5,000, so the threshold is never below 1,000)?

## Response to the rev 2 re-check (folded into ADR-010-A5)

The re-check was routed by the CTO (comment 01a24e95-d6f7). Security: APPROVE (isolation), one CONCERN and two NITs (comment 01a24e97). Technical Architect: no BLOCKER, two CONCERNs and two NITs (comment 01a24e98). Every item is adopted as proposed. They are text and test changes; no spike is needed.

| Item | Change in the ADR |
|---|---|
| **TA C1:** P3's per-unit `LIMIT` still caps m′ at K\* + 1 per unit | **Adopted.** On this path both of P3's LIMITs take `$mcap` when f ≤ F\*, else K\* + 1 (A5-5). Selector test: a one-unit U holding more than K\* + 1 records gives m′ = min(records, 12,501). Mutant `per_unit_limit_follows_kstar`. |
| **TA C2:** on the folded R path, P3 is NULL, so m′ does not exist | **Adopted.** The folded probe's `CASE` skips P3 only when n picks R **and** f > F\* (A5-5). The R-path test asserts m′ is non-NULL when f ≤ F\*. Mutant `r_path_skips_mprime`. |
| **TA N1:** the inner `LIMIT 1001` is the fence | **Adopted.** Mutant `driver_without_lateral_limit` (the CI plan test fails), and a code comment marks the `LIMIT` as a fence. |
| **TA N2:** f ≤ F\* is implied by γ·f ≤ m′ ≤ 12,501 | **Adopted.** The ADR says the term is redundant under the current constants and is kept as a guard. The F\* test stubs an uncapped m′ (20,000), so mutant `no_fstar` is killed. |
| **TA §3:** F over R is an amendment | **Adopted.** A5 amends A3-2 and A3-1 (the "page and count" sentence, count part), and the `shape.go` header comment. No erratum. |
| **TA §4:** R-6 guard | **Adopted.** The CI plan test connects as `nava_app` after the roles applier, uses `PREPARE` + `EXPLAIN EXECUTE` with no session override, and asserts `SHOW plan_cache_mode` = `force_custom_plan`. Lost custom plans degrade the total to "unknown" under `CountBudget`; the page still returns. |
| **Security CONCERN:** D9-5 under-reports the signal | **Adopted verbatim.** The AR-TICK-1040-01 sentence becomes the reviewer's wording: the count's time gives an estimate of the per-value count, which already held before A5; A5's selector adds one threshold, never below 1,000. |
| **Security N1:** one tenant source | **Adopted.** `$t` and `$1` bind the same value; the text test asserts they are equal in the args. |
| **Security N2:** window union arm | **Adopted.** Agreement case: F driven by i\* while a second filter has an open ADR-009 window and renders the `UNION ALL` second arm; the total equals `Allows` in both arms. |
