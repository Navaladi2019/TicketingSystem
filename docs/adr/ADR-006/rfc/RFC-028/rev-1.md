---
type: rfc
id: RFC-028
title: "Band (i) gets a shape that does not depend on per-stack statistics (ADR-006-A1 A1-6, triggered by TICK-1294)"
status: Revised (rev 1); spike result pending (TICK-1295)
date: 2026-12-06
issue: TICK-1294
reopens: TICK-1290 outcome (a)
amends: "[[ADR-006-A1-d13-fanout-bands-350ms]] A1-6 (trigger met, scope narrowed to band (i) first)"
leaves unchanged: "[[ADR-006-E2-count-budget-170-serial-count]] E2-1 (CountBudget 170 ms), E2-2 (serial count)"
target ADR: ADR-006-A4 (assumed: A3 is the highest ADR-006 amendment in docs/adr/)
author: Solution Architect
---

# RFC-028: a band (i) shape that does not depend on per-stack statistics

> **Renumbered.** Rev 0 was posted as "RFC-027". That number already belongs to the TICK-1293 RFC (ADR-010-A5, posted 11:39Z), so this is RFC-028. Nothing else about rev 0's identity changes.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. It is done against [[ADR-001-platform-blueprint]] I1–I9.

## Rev 1 changelog

| Source | Finding | Taken how |
|---|---|---|
| Technical Architect 5, Postgres Specialist 1–2 | `k` = 2% of the type size has no absolute bound, and it depends on a size estimate | **Taken, in the Postgres Specialist's form.** `k` becomes an absolute platform constant **K**, with no type-size input (§5 P1). Its value comes from spike B's sweep, provisionally **8,192**. This is stricter than `min(2%·N, K_abs)`: it has the same upper bound, and no estimate to go stale. |
| Technical Architect 6 | A plain join hands the join order back to the planner | **Taken.** The driver is an `AS MATERIALIZED` CTE with `LIMIT`, and `records` is reached through `CROSS JOIN LATERAL` by primary key (§5 P2, P3). The pass test is plan stability under three sets of statistics (§6 B). |
| Technical Architect 7 | The probe may not be index-only right after a backfill | **Taken.** B records `Heap Fetches`. Pass: ≤ 5 ms at K, on a fresh stack right after the backfill. |
| Technical Architect 8 | Fold P1 into the count statement | **Not taken (the one disagreement).** `List` runs the page first and reads it to the end, then counts (A2-3, `internal/records/store/list.go:157` on `TICK-1159/s21c-e2`). The page's shape must be chosen before the page runs, so the probe has to come first. Folding the probe into the count would decide the page's shape too late. P1 stays one capped, index-only statement before the page, ≤ 5 ms. The count reuses the probe's answer and does not probe again. |
| Technical Architect 9 | "`S21-19` no worse" cannot fail | **Taken.** Statement-level p95 ≤ today + 10 ms, A/B interleaved on the same stack. |
| Technical Architect 3 | Spike A cannot tell H1 from fresh-stack state | **Taken into the decision rule (§6).** H4 (state, not plan) is added. A uses ≥ 4 fresh stacks through the kit, `auto_explain`, state snapshots and a cold-cache arm. The Alice cell must be explained. TICK-1295 owns the method. |
| Postgres Specialist 3 | Selectivity sweep | **Taken into B** (§6): s ∈ {1, 2, 3, 5, 10}% plus the anti-correlated fixture. K = the largest value that keeps the driven page ≤ 150 ms. |
| Security S1–S6 | Conditions and the accepted-risk row | **Taken as written** (§8). With an absolute K, S2 holds trivially: no size input, local or global. The AR row's wording changes from "2% of a type" to "K records". |

**Still open:** the spike results. They decide H1, H2, H3 or H4 and the value of K. That is the only input left for rev 1 → ADR-006-A4.

## In plain words

- **The problem:** one list query (admin, `filter[priority]=1`, about 1% of 400k tickets, no group restriction) is fast on some fresh stacks and twice as slow on others. On two valid runs out of six it missed 350 ms p95, once with the host quiet by every check we have.
- **What it is not:** the count's 170 ms budget. A budget cannot fix a request that got slower at the median.
- **What we think it is (not proven):**
  - either the database picks a different plan on different stacks (H1);
  - or the plan is the same and the stack's cache or visibility state differs (H4).
  The spike tells them apart.
- **The proposal (if H1 or H2):** before the page runs, read at most K entries of the field's value index (a few ms) to measure how many tickets match. Fewer than K: run a plan that starts from those matches, with its join order fixed by the SQL text. Otherwise: today's plans, unchanged.

Terms: *band (i)*: a filter matching 0.5–2% of a type (A1). *Band (ii)*: ≥ 40% with a narrowing ACL. *Side table* (`rfv_num`): one row per indexed field value, which a filter reaches through `EXISTS`. *Driven*: starts from the matches in the value index. *Walked*: walks `records` and checks the side table per row.

## 1. Decision

Outcome **(c)**, a design change. Not **(b)**, an erratum to E2. Unchanged from rev 0. The Technical Architect confirmed this (finding 1).

## 2. Evidence

Unchanged from rev 0: PR #1126, `e2-green-2` (run 9) vs `e2-red-5` (run 10).
- admin `priority=1`: p50 105 → 243 ms, p95 192 → 406 ms, n 580 → 453, `unknown` 0 → 3.1%.
- Its neighbours did not move: Alice `priority=1` 229 → 211, admin `priority=3` 64 → 66, `S21-19` 158 → 94.

Facts added by the Technical Architect (Known):
- **Planning:** custom plans per request (`QueryExecModeExec`, `plan_cache_mode = force_custom_plan`), so this cannot be a switch to a generic plan.
- **Backfill order:** it flipped between runs. Run 10 indexed `priority` first, then wrote `rfv_ts` for about 8 more minutes.
- **Cache size:** `shared_buffers` is 128 MB, the default.
- **Cell order:** admin `priority=1` is S21.19's first cell, so it may run against a cold cache.

## 3. Why not (b)

Unchanged from rev 0 §3: a budget cannot move a median; a lower budget swaps latency for `unknown` in a band where R14 expects none; a per-cell limit above 350 weakens A1's gate.

## 4. Hypotheses

| # | Hypothesis | Signature in spike A |
|---|---|---|
| **H1** | Plan flip: the statistics sample (the `value = 1` MCV, or `n_distinct(rfv_num.record_id)` in the `EXISTS` semi-join estimate) moves the planner between the driven and the walked plan | Slow stacks show the walked plan for the count or the page, fast stacks the driven one, and the `EXISTS` row estimate differs between them. It must also explain why Alice's cell (same filter, ACL) did not flip. |
| **H2** | Stable plans; the page's own fan-out varies | Same plans; the page phase carries the difference |
| **H3** | Neither plan nor state | Same plans, same buffers, all ≤ 350 ms |
| **H4** | State, not plan: cold cache after a different backfill order, or the visibility map not yet set | Same plan shape on slow and fast stacks, but `shared read` or `Heap Fetches` differ ≥ 3× |

## 5. Design (applies under H1 or H2)

The compiler emits shapes bounded **whatever the statistics say**. No `enable_*` settings and no hints.

| # | Decision |
|---|---|
| **P1, the size probe** | **When:** the list's data filter is one side-table predicate (`eq`, `in`, or a range on one field), after `checkPlan`. **What:** the store first runs `SELECT count(*) FROM (SELECT 1 FROM rfv_<t> WHERE tenant_id = $1 AND field_id = $2 AND <D7 cmp> LIMIT $K+1) p` in the request's transaction. **K** is an absolute platform constant: provisionally 8,192, final value from B's sweep. It has no type-size input. **Cost:** ≤ K + 1 index entries, pass line ≤ 5 ms including heap fetches. **Use:** the answer picks the shape for both the page and the count, and is never returned. |
| **P2, driven count** (probe ≤ K) | `WITH d AS MATERIALIZED (SELECT record_id FROM rfv_<t> WHERE tenant_id = $1 AND field_id = $2 AND <cmp> LIMIT $K+1) SELECT count(*) FROM (SELECT 1 FROM d CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.id = d.record_id AND <full WHERE incl. ACL>) x LIMIT 1001) c`. **Bound:** ≤ K driver rows and ≤ K primary-key probes. Runs under the existing savepoint and `CountBudget` (E2 unchanged). |
| **P3, driven page** (probe ≤ K) | The same `d`, `CROSS JOIN LATERAL` to `records` by primary key with the full `WHERE` and the keyset, then the definition and group joins, `ORDER BY <sort> … LIMIT 51`. **Bound:** a top-51 sort of ≤ K rows. |
| **P4, fallback** (probe = K + 1) | Today's page and count shapes, unchanged, C3 included. Band (ii) pays only P1. |
| **P5, unchanged** | `CountBudget` = 170 ms and the serial count. Band (i) should no longer reach the budget. |

**Scope:** one side-table predicate. A list with two or more side-table predicates (AND) keeps today's shapes in this amendment. Extending it is a later amendment with its own plan evidence. **Why:** a driver for the smallest of several predicates needs one probe per predicate, which is the multi-filter problem the TICK-1293 critique raises (its T3/T7), and the kit's failing cell has one predicate.

## 6. Design spike S-1294 (TICK-1295, in the CPU slot now)

**A. Diagnose.** The method is the Postgres Specialist's, with the Technical Architect's changes:
- ≥ 4 fresh stacks through the kit;
- `auto_explain` capturing plans in place (spike stack only);
- state snapshots at S21.19 start (`pg_stat_user_tables`, `relallvisible`, `pg_stats` with `n_distinct(record_id)`, `pg_buffercache`);
- a cold-cache arm;
- the 10-cycle `ANALYZE` loop as a secondary arm.

**B. Prototype, SQL only.** P1–P3 as written in §5:
- **Selectivity sweep:** s ∈ {1, 2, 3, 5, 10}% plus the anti-correlated fixture, with M = 8k / 16k / 32k matches.
- **Cells:** the narrow-ACL fixture, and `S21-19` for the fallback.

**Pass lines for B:**

| Item | Pass |
|---|---|
| Driven page and count, band (i) cells, every fixture | ≤ 150 ms p95 statement level, idle host (A1-6 exit); 0% `unknown` |
| Plan stability (TA 6) | P2 and P3 keep the driver-then-`LATERAL` shape under (1) a fresh `ANALYZE`, (2) `ALTER TABLE rfv_num ALTER value SET STATISTICS 1` + `ANALYZE`, (3) statistics restored from a slow stack. A walked plan in any of them fails. |
| P1 cost (TA 7) | ≤ 5 ms at K on a fresh stack right after the backfill, `Heap Fetches` reported |
| **K** | The largest M at which the driven page stays ≤ 150 ms. Confirm today's shape does not flip above it. |
| `S21-19` (TA 9) | Statement-level p95 ≤ today + 10 ms, A/B interleaved on the same stack |

**Decision rule (set now):**

| A shows | Then |
|---|---|
| **H1** | Build P1–P5 through ADR-006-A4. B gives K and the evidence. |
| **H2** | Build P1, P3, P4. The count stays as it is. |
| **H4** | **Kit fix:** after the backfills, `VACUUM ANALYZE` the side tables and records, plus a warm-up pass, before S21.19. Then **separate decision on P1–P5:** I recommend building them only if B shows they also bound the cold or partly visible case, because production has cold caches too. Otherwise the kit fix alone, recorded as an erratum to the kit's method. |
| **H3** | H1, H2 and H4 rejected. I return with A's data and a new cause, not a rerun. |

## 7. What does not change

RLS; the ACL predicate in page and count; D7's `EXISTS` semantics and the leakproof contract (CI-2); the 1,001 cap and `total_state`; `CountBudget` = 170 ms and E2-2; A2-6's isolation argument; A3 promoted slots (the operator lever in production).

## 8. Isolation conditions (Security & Multi-Tenancy Reviewer, VERDICT: APPROVE on these)

| # | Condition for ADR-006-A4 and the store task |
|---|---|
| **S1** | P1 runs in the request's own `InTenantTx`. The tenant comes from `tenancy.TenantOf(tx)`, and `tenant_id = $1` is bound to it. The store refuses to probe if the plan's tenant differs. |
| **S2** | Holds by construction: K is a constant, with no type-size input from `pg_class`, `pg_stats` or any other source. |
| **S3** | P1 runs only after `checkPlan`, on the same compiled `field_id`, operators and value as the D7 `EXISTS`. Never on a raw client id. |
| **S4** | The probe count never appears in the response, headers, problem details, info-level logs or tenant-labelled metric values. A shape enum in a server-side trace is fine. |
| **S5** | Same operators and casts as D7 (CI-2), so no hidden row's value can raise an error. |
| **S6** | Adversarial tests in the store task PR, which the Security & Multi-Tenancy Reviewer reviews as blocking: (a) a narrow-ACL caller with a band (i) filter under both probe outcomes; page and `total` hold only readable rows (extend `TestListRecordsHidesUnreadableFromPageAndTotal` / `records_list_shape_leak_integration_test.go`); (b) tenant B with ≥ K matches on the same field id and value and tenant A with fewer: A gets the driven shape and sees no B rows; (c) P1 under a role with no `app.tenant_id` returns 0, not an error. |

**New accepted-risk row (ADR-006-A4), Low:**
- **What latency shows:** band (i) list latency shows whether at least K records in the caller's tenant match a filter on a field the caller may filter. That count includes records the caller cannot read.
- **Limits:** same tenant only; rows never change.
- **Revisit when:** a requirement makes per-field value counts confidential from users who may filter on that field.
- **Link:** referenced from AR-TICK-1040-01, whose revisit trigger ("a client-supplied filter that runs the probe") this fires.

## 9. Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds (S1, S6 b). |
| I5 one authorization layer | Holds. The ACL is in both statements. The probe has no ACL because it only picks a shape. Its timing bit is the Low row above. |
| I8 configuration over code | K is a platform constant, like `CountBudget`. |
| I2–I4, I6, I7, I9 | Not touched. |

## 10. Delivery

- **Order:** TICK-1295 result → rev 1 folded into ADR-006-A4 (docs PR, Technical Architect's one round) → Plan → one store task (Go and S6 tests) → TICK-1099's two runs.
- **Under H4:** the path may be only a kit change, which is shorter.
- **S21c (TICK-1159):** stays blocked until then.

## 11. Rejected options

| Option | Why |
|---|---|
| (b) Lower `CountBudget` | Does not move the median. It turns latency into `unknown` in band (i). |
| (b) Per-cell limit above 350 ms | Weakens A1's gate with no measured cause |
| Another rerun | Two valid misses out of six |
| `enable_*` / `pg_hint_plan` | A1-6 forbids it: it changes global planner behaviour and adds an extension |
| `pg_stats` selector with hysteresis | It reads the input H1 blames, and it is global across tenants (TA 4, Security Q1) |
| `k` = 2% of the type size, or `min(2%·N, K_abs)` | Depends on a size estimate. The absolute K has the same bound and no estimate. |
| Fold P1 into the count (TA 8) | The page runs first (A2-3) and needs the shape before the count runs |
| Raise statistics targets on `rfv_num` | Narrows the flip without removing it. Fallback only if B fails. |
| Promote `priority` to an A3 slot in the kit | It would hide the side-table path that A1's gate is about |
