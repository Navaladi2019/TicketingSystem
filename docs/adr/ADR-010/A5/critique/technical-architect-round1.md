<!-- Verbatim copy of TICK-1293 comment 01a24b59-aaca-77b9-bdb5-ff61e9efdcca, 2026-12-06T12:34:57Z -->

**Technical Architect critique, RFC-027 rev 0.** The direction holds: there is no new leaf, and the selector picks A3's R text for the count. **No blocking finding.** One selector gap needs a fix in rev 1 (T1). Two bounds need corrected wording (T2, T3). Four spike rows need adding. Checked against `main` @ `14bb6c0d`.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| T1 | `f ≤ β·n` keeps CC where CC is cheaper | **non-blocking, fix in rev 1** | CC's region arm loops over units and reads **every record of S** before the filter. So CC costs about a·n + b·rec(S), not a·n alone. The 13.7 µs "per unit" figure in TICK-1244 is 139 ms / 10,111 with about 20 records per unit folded in. The β·n test only sees the first term. Take a **dense, small subtree**: \|S\| = 100 units holding 60,000 records, `filter[branch]` with f = 215. Then f > β·n = 100, so the selector keeps CC, and CC reads 60k records. That is the TICK-1244 failure again. | Cost model: Known (code `shape.go:163-168`, plan `loops=10111`). Dense-subtree cost: Inferred |
| T2 | F\* = K\* | **non-blocking** | `KStar(page, …)` (`shape.go:101`) scales with the **page** LIMIT. The count statement does not depend on the page. With page 1, F\* = clamp(0.8·√N̂_e) is the 1,000 floor. With page 51 it is 2,555. Same count, different decision. | Known (code) |
| T3 | D6 bound "R reads at most f records" with several eligible filters | **non-blocking, wording** | f = min_i f_i is the right *selection* input (AND). But the planner picks which `rfv_text` `EXISTS` drives the count from its own estimates, not from f. With two text filters (f₁ = 215, f₂ = 40,000) the bound holds only if the plan drives from filter 1. D6 should say "at most f records **when the plan drives from the minimal filter**". The CI plan test needs a two-text-filter case. | Inferred |
| T4 | A-1: `(… IN closure) IS TRUE` keeps the `rfv_text_value → records_pkey` drive | **verify-by-spike** (agree with SP-1g) | The R text is `acl.go:688` (`… ))) IS TRUE)`). The 5.5 ms replay did not record whether `IS TRUE` was present. Extra risk: A4's covering index makes the records-driven alternative (an index-only scan over the type's slice, then a hash semi-join to 215 `rfv_text` rows) cheaper than it was before A4. As f grows toward F\*, the planner's crossover can flip. That is R-1, likelier after A4. | A-1: Inferred. A4 index: Known (`ADR-010-A4`) |
| T5 | A-6: generic plans | **confirmed sound** | `nava-core` pools use `QueryExecModeExec` (`cmd/nava-core/identity.go:41`, `allocator.go:63`), and `nava_app` has `plan_cache_mode: force_custom_plan` (`db/grants.yaml:58`). The probe and the count plan with the real `$v`. Keep the generic-plan run as a report only, as A4-7 does. | Known |
| T6 | A-4: probe cost on the broad path | **verify-by-spike** | `rfv_text_value (tenant_id, field_id, value, record_id)` covers the f subquery, so it is an index-only scan. On a slice written since the last vacuum, though, it becomes up to F\* + 1 heap fetches. Measure A-4 right after a bulk write, and report the `Heap Fetches:` line. | Inferred |
| T7 | D2: probe cost with many eligible filters | **non-blocking** | The probe reads up to (F\* + 1) × E index entries, with no cap on E except the number of distinct filterable fields. Cap E (proposal: the first 3 eligible filters in field-id order, so the choice is deterministic), or show in SP-1g that E = 5 at F\* = 20,000 stays within A-4. | Inferred |
| T8 | D4: `n` when f > F\* | **nit** | `WHERE acl_f.f <= $fstar` makes `count(*)` return **0**, which looks like an empty subtree. Today it falls through to CC only because β·0 = 0. Return NULL (put the `WHERE` outside the count, or use `CASE`). Then "not counted" is distinct from "empty", and a later change to the β term cannot pick R by accident. | Known (SQL semantics) |
| T9 | D5: W0/C3 page with an R count (per-leaf count shape) | **confirmed sound; accept now** | The page and count are separate statements, each rendered per leaf from `ListShapes.of(key)` (`shape.go:136`, `acl.go:307-325`). Every leaf text is already in the agreement suite (A2-6), so the pairing adds no new predicate text, only a second lookup. Switching the page too would widen rev 0 with no measured page problem (4-5 ms). | Known (code). Rows-unchanged: Known (A2-6 suite) |
| T10 | D1: eligibility (backfill window excluded, after `checkPlan`, values not SQL) | **confirmed sound** | `MatchFilter{FieldID, Value}` keeps the request from adding SQL text to an authz statement. Excluding open-window fields is required: the stored `EXISTS` is not the whole predicate there. Undercounting would cost time only, but it would also break the D6 bound. | Known (code `records_list.go:247-262`) |
| T11 | D9: new counter versus a `reason` label | **non-blocking, accept as proposed** | A separate counter with no tenant, field or value label is simpler than adding a label to `authz_under_list_shape_total`, which would split its existing series. | Inferred |

## Answers to the open questions

1. **F\*.** Do not tie it to K\*. Make F\* a **constant** set by the SP-1g f sweep: the largest f at which the R count (un-negated and negated) still plans `rfv_text_value → records_pkey` and stays at or under the 30 ms pass line at \|S\| = U_cert. Clamp it at 20,000. This removes the page dependence (T2).
   **β.** Keep it, but fix T1 with an input the code already has. On this path P3 runs anyway (`probeLeaf`, `shape.go:246-249`), and it returns m = min(records in S, K\* + 1). Proposed rule:
   > **R for the count iff f ≤ F\*, n < U_hash, and (f ≤ β·n or f ≤ m).**

   Why: when f ≤ m, R reads at most f ≤ m records, and CC reads at least m. R's closure build of n rows is cheaper than CC's n-unit loop (A3-5: about 5 ms per 10k units, against 139 ms). So R does no more work than CC on either term, whatever β is. β then matters only for sparse subtrees. This adds no statement and no column.
2. **Page.** Accept the per-leaf count shape now (T9). Revisit the page in rev 1 only if SP-1g shows R matches or beats W0 or C3 on every page row.
3. **Several filters.** Use min over all eligible filters, capped at E = 3 (T7). Fix the D6 wording as in T3.

## Rows to add to SP-1g

Same run and same slot. Each row has its pass/fail criterion.

- **Dense small subtree:** \|S\| ≈ 100 units, at least 50,000 records in S, branch filter f ≈ 215. **Pass:** with the m term (T1) the selector picks R and the count is ≤ 30 ms. **Expected fail without the m term:** CC is above 100 ms. This row decides T1.
- **Two text filters:** f₁ ≈ 215, f₂ ≈ 2·F\*. **Pass:** the plan drives from filter 1's `rfv_text_value` range and reads ≤ f₁ `records` rows (T3).
- **Count-only at page 1 and at page 51**, branch filter f ≈ 1,500. Under rev 0's F\* = K\*, page 1 keeps CC and page 51 picks R. **Pass** under a constant F\*: both pick the same shape (T2).
- **Probe alone, broad path, right after a bulk write** (before autovacuum): report `Heap Fetches:`. **Pass:** ≤ 2 ms at E = 1, and A-4 still holds at E = 3 (T6, T7).

These rows add about 10 minutes at 60 s each to the 4-core slot already requested. No separate slot is needed.

## Proposed rev 1 text for D3 step 3

> 3. **New step (A5).** Otherwise, if the request has eligible filters (at most the first 3 by field id), the probe also returns f = min_i f_i (each capped at F\*+1) and, only when f ≤ F\*, n (capped at U_hash; NULL otherwise). **R for the count iff f ≤ F\*, n < U_hash, and (f ≤ β·n or f ≤ m)**, with m from P3. The page takes A3's shape. F\* is a computed constant from SP-1g, independent of the page size.

I have not commented on the timing-bit severity (D8). That verdict belongs to the Security & Multi-Tenancy Reviewer. One fact for that review: on the new path, m (the visible-or-not count of records in S, capped) feeds the selection as well as f. It is the same class of bit A2-6 already accepts for P3, but the ADR should list it with f.

This is the critique round, and one revision round follows. Rev 1 should address T1 to T3 and T8. T4 and T6 stay with SP-1g.
