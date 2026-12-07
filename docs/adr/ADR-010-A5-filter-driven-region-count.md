---
type: adr-amendment
id: ADR-010-A5
title: "Amendment A5 to ADR-010: a selective text filter drives the region count (count driver F), chosen by f ≤ 2,500, 5·f ≤ m′ and m′ ≥ 5,000"
status: ACCEPTED
date: 2026-12-07
issue: TICK-1293 (from TICK-1244)
rfc: "RFC-028 rev 0 (posted as RFC-027), rev 1 and rev 2, archived at docs/adr/ADR-010/A5/rfc/; TICK-1293 thread 01a24b26"
supersedes: none
amends: "[[ADR-010-A2-region-leaf-closure-probe-switch]] A2-5 (the count is not always CC), A2-6 requirement 1 (a request filter feeds the probe); [[ADR-010-A3-records-driven-region-shape]] A3-1 (count part), A3-2 (selector order), A3-7; A2-R4 as extended by A3 and A4"
evidence: "docs/adr/ADR-010/A5/spikes/ (SP-1g and SP-1h, TICK-1301, InstaBox 4 vCPU, postgres 16.10); docs/adr/ADR-010/A5/critique/"
deciders: "Solution Architect (author; verdict); Technical Architect (round 1, no blocking; rev 2 re-check, no BLOCKER); Security & Multi-Tenancy Reviewer (round 1 APPROVE; rev 2 re-check APPROVE); CTO (routing; no tie-break needed)"
---

# ADR-010 amendment A5: a selective text filter drives the region count

> **Status: ACCEPTED (2026-12-07).** Accepted by the Solution Architect on TICK-1293 after the Technical Architect and Security re-checks (no blocking item), the CTO routing check, and two comprehension Goldfish runs.
>
> **Invariants source.** The project description is empty, so the invariant check is **incomplete**. Checked against ADR-001 I1 to I9, as A2 to A4 were. A5 touches I1 (tenant wall), I5 (the list's SQL and the single-record check agree) and I8 (configuration over code). It does not touch Temporal determinism, the script sandbox or Mastra.

**What changes:** a support agent (a person working tickets) may have the access rule "tickets in my region". When such an agent filters a ticket list on one value of a custom text field, the total above the list is counted from the tickets that hold that value, not from every office in the agent's region. The example field is branch: a field on the ticket, separate from the office the ticket belongs to, with values such as `ou-9103`.
**Why:** today the total reads every ticket in the region before it checks the filter, so its cost grows with the number of tickets, not with the number of matches. Tickets come in types that a customer defines (incident, request, …), and lists are per type. At 200,000 tickets of one type the total takes 102 to 141 ms, and 396 to 513 ms at 400,000. The total has a 140 ms limit; past it, the list still shows its page, with the total shown as "unknown".
**What you'll see when it's done:** the same tickets and the same total. With 215 matches in a region holding at least 5,000 tickets of the type, the total takes 1.3 to 3.9 ms at 200,000 tickets and 1.6 to 7.8 ms at 400,000. Regions with fewer than 5,000 tickets of the type keep today's count, which is already fast there (about 17 ms at most). So does any list whose value matches more than 2,500 tickets, or more than a fifth of the region's tickets: there today's count is the cheaper one.
**Codes used below:**
- **ADR-010** is the access-rule decision. **A2 to A4** are its earlier amendments on how a region rule (`under` a unit: the ticket's org unit is at or below one of the caller's units) becomes SQL. **A5-1 …** are this amendment's rules.
- An **org unit** is one box in the customer's org chart. **U** is the caller's start units; **S** every unit at or below U.
- A **count arm** is the SQL for one alternative of an access rule (for example "in my region" or "raised by me"), inside the list's total. Arms are joined with `UNION ALL`; a later arm excludes earlier ones with `NOT (…)`.
- A **count driver** is the set a count arm reads first; each row of the set then fetches its ticket. **CC** is today's region count: driven by the units, it reads each unit's tickets. **F** is this amendment's driver: the tickets that hold the filtered value. **R** is A3's region text (the ticket's unit tested against an in-memory set of S). **W0** is A2's one-lookup-per-ticket region test. **P3** is A2's capped probe that counts tickets under S.
- **f** is the number of matches of the filter, counted up to 2,501. **i\*** is the filter with the smallest f. **m′** is the tickets of the type under S, counted up to max(K\*, 12,500) + 1 (12,501 in practice). **F\***, **γ**, **T_min** are the constants of A5-3. **K\*** is A2's page-size-dependent threshold.
- `rfv_text` is the table holding one row per value of a text field (an array field has one row per element), indexed by (tenant, field, value, ticket id) as `rfv_text_value`. `record_index_fields` lists a tenant's indexed fields. `records` holds the tickets: `records_pkey` is its primary key, and `records_list_updated` is the list's sort index, which A4 made *covering* (it also stores each ticket's org unit, so a scan of it never visits the table).
- `org_unit_closure` is the table with one row per (ancestor unit, descendant unit) pair; a **closure-PK probe** is one primary-key lookup in it ("is this unit under U?").
- A **leaf** is one `under` condition inside an access rule; each leaf gets its own SQL shape. **C3** is A2's other page shape (the region's tickets read into a list, then sorted). `ListShapes` is the per-request record of each leaf's shapes.
- The **masked-field gate** refuses a request that filters on a field the caller may not read. An **ADR-009 backfill window** is the period while a schema change rewrites stored values; during it, a filter on that field also matches tickets not yet rewritten, so its SQL is not a plain lookup in `rfv_text`.
- **A2-6** is A2's rule that every region shape computes the same rows and that the probe only picks SQL text; **A3-4** extends it to R. **A2-R4** is the risk that a PostgreSQL change alters a pinned plan. **C1** is an option A2 rejected because its plan followed a sampled statistic.
- A **custom plan** is PostgreSQL planning a statement with its actual values; a **generic plan** is one reused for any values. `nava_app` is the database role the server uses; it is set to always plan custom.
- **30 ms** is the spikes' pass line for one count: it leaves the 150 ms list budget room for the page and the other arms.
- The **Competitive Gate** (ADR-008) is the check each decision passes: which product quality it moves (X3 is speed), whether it adds a limit or setting users would feel, and that the core invariants still hold.
- **SP-1g, SP-1h** are this amendment's spikes; **TICK-1244** the issue that found the problem and will implement A5; **AR-TICK-1040-01** the accepted risk about what list timing reveals inside a tenant.

## Decision

| # | Rule |
|---|---|
| **A5-1** | **Eligible filter.** A data filter feeds A5 iff its field is stored in `rfv_text`, its operator is `eq` (or `in` with one value), no ADR-009 backfill window is open on that field for this request, and it passed the masked-field gate. **Order:** `checkPlan` → `resolveFilters` → `resolveWindow` → `ChooseListShapes`. These are the list handler's steps in `internal/server/records_list.go`: `checkPlan` checks the request against the access policy, `resolveFilters` maps each filter to its indexed field, `resolveWindow` finds open ADR-009 backfill windows, and `ChooseListShapes` runs the probe and picks the SQL shapes. Today `resolveWindow` runs after `ChooseListShapes`; it moves ahead of it so the selector knows which filters are eligible. A request with no eligible filter runs A2/A3 unchanged. |
| **A5-2** | **Driver F, the count arm's text.** Each `under` leaf is decided on its own (A5-3 runs per leaf, as A2 and A3 do), so F can apply to several leaves of one rule. For each leaf whose count F is chosen, that leaf's arm becomes:<br/>`(SELECT 1 FROM (SELECT DISTINCT acl_fv.record_id FROM rfv_text acl_fv WHERE acl_fv.tenant_id = $t AND acl_fv.field_id = $fi* AND acl_fv.value = $vi* COLLATE "C") acl_fm CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND <term> AND r.id = acl_fm.record_id LIMIT 1001) acl_x LIMIT 1001)`<br/>• `<term>` is the arm's existing condition, unchanged: it keeps every data filter, the full access rule and the earlier arms' negations. Its region leaf renders as **W0** (one closure-PK probe per ticket, no in-memory set).<br/>• **The drive is fixed by the text.** PostgreSQL does not merge a subquery with `LIMIT` or `DISTINCT` into its parent (`is_simple_subquery`, PG 16). The inner side reads `acl_fm.record_id`, so it can only be the inner side of a nested loop. The inner `LIMIT 1001` is the fence: a code comment says so, and mutant `driver_without_lateral_limit` is killed by the plan test.<br/>• `DISTINCT` stops a ticket from being counted twice when an array holds the value at two positions.<br/>• `$t` and `$1` bind the same tenant (the transaction's `app.tenant_id`); a text test asserts they are equal in the args. |
| **A5-3** | **The selector.** A3 runs first and fixes the **page** shape and A3's count (CC or R). Then, with eligible filters:<br/>**The count uses F iff f ≤ F\*, γ·f ≤ m′, and m′ ≥ γ·T_min,** with **F\* = 2,500**, **γ = 5**, **T_min = 1,000** (= `KStarMin`, asserted by a test). So: f ≤ 2,500, f ≤ m′/5, m′ ≥ 5,000.<br/>• F also replaces an R count that A3 picked: SP-1g showed R's count can scan the type's whole slice when it is the only arm.<br/>• **γ = 5:** one F match costs about five CC tickets (F about 14 to 18 µs per match; CC about 3 µs per ticket under S).<br/>• **m′ ≥ 5,000** keeps the threshold that timing can reveal, min(2,500, m′/5), at 1,000 records or more, so timing never answers "do fewer than a few records hold this value?". Below it, A3's count stays: CC reads fewer than 5,000 tickets (≤ about 17 ms). An R count reads at most the type's tickets, and A3 only picks R for types of at most about 33,400 tickets (A3-2 step 3); A5 leaves that case as it is.<br/>• **f ≤ F\*** is implied by γ·f ≤ m′ when `$mcap` is 12,501 (K\* ≤ 12,500, the usual case). When K\* is larger, m′ can reach K\* + 1 (at most 20,001) and f ≤ F\* is the binding guard. Its test stubs an uncapped m′ (20,000), so mutant `no_fstar` dies.<br/>• No per-unit term: CC's cost follows the tickets under S, not the units (an empty 10,111-unit subtree takes 0.2 ms). |
| **A5-4** | **f and i\*.** At most the first three eligible filters, by field id, are probed (any others still apply inside `<term>`): `f_i = count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $t AND field_id = $fi AND value = $vi COLLATE "C" LIMIT 2501)`. f = min f_i; i\* is that filter (a tie picks the lower field id). |
| **A5-5** | **The probe, one statement as today.** It returns f, i\* and m′ beside A3's values.<br/>• **m′ is P3 with both of its LIMITs** (the per-unit one and the total) set to **`$mcap` = max(K\*, γ·F\*) + 1 when f ≤ F\***, else K\* + 1, which is P3 as today. K\* is at most 20,000 and usually 1,000 to 3,000, so `$mcap` is 12,501 in practice. The page reads min(m′, K\* + 1), exactly as before.<br/>• **On the probe that also counts the subtree's units** (A3's combined statement, used for small ticket types, those with N̂_e ≤ α·U_cert ≈ 33,400 estimated tickets (A3-2 step 4), which returns the unit count n beside P3): today it skips P3 whenever n says R will be used. Under A5 it skips P3 only when n says R **and** f > F\*, so m′ is always there when A5 needs it.<br/>• The probe for large ticket types (above about 33,400, A3-2 step 3), which today runs P3 alone, only gains the f columns. It adds no unit count.<br/>• A probe error is a 500 and never falls back (A2-6). |
| **A5-6** | **The page is unchanged.** It keeps A3's choice (C3, W0 or R). `ListShapes` gains a per-leaf count shape (CC, R or F). |
| **A5-7** | **Bounds.** F's arm reads at most the distinct matches of i\* (≤ about 2,500), one `records_pkey` probe per match, and one closure PK probe per surviving ticket, stopping at 1,001 rows. **The outer drive is fixed by the text. The inner `records_pkey` read needs custom plans** (risk A5-R2: under a generic plan F alone takes 0.8 to 2.3 s, so the total degrades to "unknown"). The probe reads at most 3 × 2,501 `rfv_text_value` entries and, when f ≤ F\*, at most 12,501 tickets for m′ (about 4 ms, inferred from P3's rate). Concurrent writes between the probe and the count can add matches: cost only. |
| **A5-8** | **Visibility (A2-6, A3-4).** Rows and totals never change. `<term>` already contains the filter's `EXISTS` on i\*, so every row of the arm is in the driver exactly once, and every row the driver yields satisfies `<term>`. f, i\*, m′ and the constants select SQL text only. |
| **A5-9** | **Security.** A2-6's requirements apply, amended:<br/>1. The probe and F read `rfv_text` only for eligible filters (at most three for the probe, i\* for F), with field id and value bound as parameters. `internal/authz` renders the SQL from `MatchFilter{FieldID, Value}` values; the request never supplies SQL text.<br/>2. f, i\*, m′, F\*, γ, T_min and the count shape never reach a response, a log or a span with a tenant or user id.<br/>3. Every `rfv_text` read carries `tenant_id = $t`; RLS on `rfv_text` (enabled and forced) also applies.<br/>4. Cross-tenant test: tenant B's `rfv_text` rows with A's value, under A's field id (the field FK is (tenant_id, field_id) → `record_index_fields`, so the test first inserts a tenant-B `record_index_fields` row with A's field id; if the key refuses that id, the test asserts the refusal), change neither A's f, nor A's choice, nor A's rows, nor A's total. It runs once with the explicit `tenant_id = $t` removed from the probe and the driver (RLS alone holds).<br/>**AR-TICK-1040-01 gains this sentence** (Security & Multi-Tenancy Reviewer's wording, 01a24e97): *"Under ADR-010-A5, time-to-response can reveal an estimate of how many records of the entity type, in the caller's tenant, hold a filtered value of a field the caller may read, counting records the caller cannot read. Count timing already depended on this before A5. A5's selector adds one threshold, min(F\*, m′/γ), that is never below 1,000 records. It changes no rows and depends on no other tenant's data."* |
| **A5-10** | **Observability.** `authz_under_list_shape_total` gains `shape="filter"`. New counter `authz_under_filter_probe_total{outcome="filter\|cc\|broad\|floor"}`, with no tenant, user, field or value label. Outcomes, checked in this order: `broad` f > F\*; `floor` m′ < 5,000; `cc` γ·f > m′; `filter` F chosen. |

## Evidence

**SP-1g** (TICK-1301; 200,000 tickets, 215 matches, caller at the root of 10,111 units; 20 runs, median / p95 ms) refuted reusing R:

| Count | Plan | Time |
|---|---|---|
| Today (CC), 5 arms | loop over 10,111 units | 131.05 / 136.06 |
| R, after the other arms | from `rfv_text_value` | 4.36 / 5.87 |
| **R as the only arm** | **all 200,000 rows of `records_list_updated`** (A4's covering index looks cheap) | **37.89 / 38.36** |

**SP-1h** (TICK-1301; same seed and method; F and CC totals equal in every cell; median ms, F after the other arms / alone):

| Caller, f = 215 | F | CC |
|---|---|---|
| 200,000, root | 3.88 / 1.33 | 140.65 / 125.24 |
| 200,000, dense district (101 units, all tickets) | 3.84 / 1.31 | 116.78 / 101.77 |
| 400,000, root | 7.76 / 1.59 | 513.03 / 417.19 |
| 400,000, dense district | 7.78 / 1.62 | 464.55 / 395.70 |

- All 96 custom-plan F cells drove `rfv_text_value` → `Unique` → nested loop `records_pkey` → closure PK probe.
- **f sweep:** the largest f at or under 30 ms was 4,000 (worst case). F\* = 2,500 because a 3,033-unit caller with spread tickets already reads 30.8 ms there.
- **CC follows the tickets:** 101 units with about 2,000 tickets, 6.9 ms; 1,011 / about 20,000, 55 ms; 3,033 / about 60,000, 172 ms; an empty subtree, 0.2 ms.
- **The rule's only wrong call measured:** 101 spread units, f = 215 → CC (floor), losing 3.7 ms.
- **Probe:** 1.80 ms broad (one filter), 3.00 ms (three), 1.93 ms selective at root.
- **Generic plan:** F alone 845.60 ms (200,000) and 2,276 ms (400,000).

## Risks and residuals

| # | Risk | Owner | Trigger |
|---|---|---|---|
| A5-R1 | A PostgreSQL release starts merging `LATERAL` subqueries with `LIMIT` | Postgres & Data Modeling Specialist | The CI plan test fails on an upgrade |
| A5-R2 (A2-R4 extended) | F's inner `records_pkey` read needs custom plans; under a generic plan F alone takes 0.8 to 2.3 s. The total then degrades to "unknown" under the 140 ms count limit, and the page still returns | Postgres & Data Modeling Specialist | `plan_cache_mode` on `nava_app` or the pgx exec mode changes; a change to cached or prepared statements re-runs the plan test |
| A5-R3 | Only text-field equality is covered; a selective number, date or slot filter keeps CC's cost | Solution Architect | A bench row with such a filter above 100 ms p95 |
| A5-R4 | The floor sends subtrees with fewer than 5,000 tickets to CC (≤ about 17 ms) | Solution Architect | `outcome="floor"` lists above 30 ms p95 |
| A5-R5 | A3's R count with no filter keeps SP-1g's slice scan when it is the only arm (37.89 ms at 200,000; only types of ≤ about 33,400 tickets reach R). An A3/A4 residual, not new | Postgres & Data Modeling Specialist | A region-only list served by R above 100 ms p95 |
| A5-R6 | f counts array positions, so a heavily repeated value under-uses F | Solution Architect | `outcome="broad"` dominates for a field known to be selective |
| AR-TICK-1040-01 | Extended (A5-9) | Security & Multi-Tenancy Reviewer | As today, plus any requirement that per-value counts are confidential from callers who can filter on that field |

## Competitive Gate (ADR-008)

**Result:** PASS.
1. **Axis moved:** X3 (speed). The filtered region count goes from 102–141 ms to 1.3–3.9 ms at 200,000 tickets, and from 396–513 ms to 1.6–7.8 ms at 400,000 (SP-1h). At 400,000 the total stays known instead of hitting the 140 ms count limit.
2. **Pain points:** none added. No setting, limit or refusal; F\*, γ and T_min are fixed constants derived from measurement, not admin settings.
3. **Measured by:** SP-1h, then TICK-1244's rerun.
4. **Parity:** I1, the tenant wall (every `rfv_text` read carries the tenant and row-level security); I5, list and single-ticket checks agree (the agreement suite runs every case with F against the single-ticket check `Allows`); I8, configuration over code (no new setting).

## Rejected options

| Option | Why not |
|---|---|
| R for the count (RFC-028 rev 0 and rev 1) | SP-1g: as the only arm, PostgreSQL scanned the type's whole slice (37.89 ms at f = 215), because A4's covering index looks cheap. The drive was the planner's choice and it chose wrongly. |
| The predicate form without the per-unit loop | Fast in SP-1g (0.57 ms alone), but the drive is still the planner's. A3 added `IS TRUE` to this text because the units can drive it. A2 rejects plans that follow a sampled statistic (C1). |
| Drop or narrow A4's covering index | R alone ran 2.7 to 3.3 ms without it, but that undoes A4's fix for every unfiltered region count. |
| Always F when any data filter is present | An empty subtree: F 13.7 ms against CC 0.2. A broad filter (f = 20,000): F alone 104 ms against 0.2. |
| A per-unit term (β·n, rev 1) | CC's cost follows tickets, not units, so it would pick F for a large empty subtree, where F loses. |
| m′ capped at K\* + 1 | K\* follows the page size, so the count's shape would depend on the page. |
| Planner settings per statement | Turning hash and merge joins off made R slower (135 ms). Settings apply to every arm. |
| Planner estimates instead of f | A2 C1. |
| A `MATERIALIZED` CTE for the matches | Adds nothing: `DISTINCT` already blocks the merge, and the inner `LIMIT` is the fence that matters (Technical Architect). |

## Consequences

- **One implementation task** on TICK-1244 (backend, list compiler), created by the Technical Lead on ACCEPTED:
  - `MatchFilter`, eligibility and the `resolveWindow` move (`internal/server`);
  - f, i\* and m′ in the probe, and A5-3 (`internal/authz/shape.go`, plus its header comment);
  - driver F and a `Col` field on `CountDriver` (`internal/authz`, `internal/records/store/list.go`);
  - the per-leaf count shape;
  - the constants, the metric value and the counter;
  - the `docs/budgets.md` line (`ADR-010-A5 F selector: F* = 2,500, γ = 5; SP-1h, TICK-1301, 2026-12-07, postgres 16.10, main 6cc0f72 + PR #1129. F count 1.3–7.8 ms at f = 215, 200k–400k, against CC 102–513 ms.`);
  - the AR-TICK-1040-01 sentence, already in this PR.
- **Tests:**
  - **Agreement suite**, every case also with F forced against `Allows`:
    - a value at two array positions;
    - a NULL `org_unit_id`;
    - an empty U;
    - F in the first arm and in a later (negated) arm;
    - F driven by i\* while another filter has an open ADR-009 window and renders the `UNION ALL` second arm.
  - **Selector:**
    - no eligible filter → unchanged, with no f column;
    - γ·f = m′ picks F, and m′ − 1 does not;
    - m′ = 5,000 picks F, and 4,999 does not;
    - with a stubbed m′ = 20,000: f = 2,500 picks F, and 2,501 does not;
    - A3 picked R and A5-3 holds → F, with m′ non-NULL;
    - a one-unit U holding more than K\* + 1 tickets gives m′ = min(tickets, 12,501);
    - four eligible filters → the first three are probed and the argmin drives; a tie picks the lower field id;
    - the page's m = min(m′, K\* + 1).
  - **Mutants:**
    - `no_gamma`;
    - `no_floor`;
    - `no_fstar`;
    - `mcap_follows_kstar`;
    - `per_unit_limit_follows_kstar`;
    - `r_path_skips_mprime`;
    - `driver_without_distinct`;
    - `driver_without_lateral_limit`;
    - `driver_drops_filter_from_term`;
    - `driver_uses_max_filter`;
    - `driver_without_tenant_predicate`;
    - `f_uncapped`;
    - `e_uncapped`;
    - `f_ignores_window`;
    - `f_before_mask_gate`;
    - `probe_before_window`;
    - `tmin_differs_from_kstarmin`.
  - **CI plan test:**
    - connected as `nava_app` after the roles applier, with `PREPARE` + `EXPLAIN EXECUTE` and no session override;
    - asserts `SHOW plan_cache_mode` = `force_custom_plan`;
    - at f = 215 and f = 2,500, alone and negated: a nested loop over a `rfv_text_value` range, `records_pkey` inner, the closure PK probe, and no more `records` rows than the distinct matches;
    - the generic plan is reported.
  - **Cross-tenant test:** A5-9 item 4.
- **Then TICK-1244 reruns** its branch-only rows at 200,000 and 400,000.
- **Handbook:** the `core-acl` and region pages gain driver F (Technical Lead).
