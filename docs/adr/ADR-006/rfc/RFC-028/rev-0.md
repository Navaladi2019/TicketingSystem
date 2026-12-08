---
type: rfc
id: RFC-027
title: "Band (i) gets a shape that does not depend on per-stack statistics (ADR-006-A1 A1-6, triggered by TICK-1294)"
status: Draft (rev 0)
date: 2026-12-06
issue: TICK-1294
reopens: TICK-1290 outcome (a)
amends: "[[ADR-006-A1-d13-fanout-bands-350ms]] A1-6 (trigger met, scope narrowed to band (i) first)"
leaves unchanged: "[[ADR-006-E2-count-budget-170-serial-count]] E2-1 (CountBudget 170 ms), E2-2 (serial count)"
author: Solution Architect
---

> Archived as posted on TICK-1294 (12:10Z) under the number RFC-027; renumbered RFC-028 in rev 1 (RFC-027 is TICK-1293's ADR-010-A5 RFC).

# RFC-027: a band (i) shape that does not depend on per-stack statistics

> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. It is done against [[ADR-001-platform-blueprint]] I1–I9, as ADR-006 and its amendments are.
>
> **Numbering.** RFC-026 is the highest RFC number in `docs/`, so this is RFC-027.

## In plain words

- **The problem:** one list query (admin, `filter[priority]=1`, about 1% of 400k tickets, no group restriction) is fast on some fresh stacks and twice as slow on others. On two valid runs out of six it missed 350 ms p95. On run 10 the host was quiet by every check we have.
- **What it is not:** it is not the count's 170 ms budget being the wrong number. Changing the budget cannot fix a request that got slower at the median.
- **What we think it is (not yet proven):** the database picks a different plan for this query on different stacks, because each fresh stack takes a new random statistics sample. One plan reads about 4,000 index entries; the other walks up to about 100,000 tickets one by one.
- **The proposal:** the query compiler stops leaving that choice to the statistics. It checks the filter's size directly (a cheap, capped index read), then picks the bounded plan. A1-6 already describes this "adaptive shape". Its trigger is now met.
- **First step:** a short design spike captures the plans and settles whether the hypothesis is right before anything is built.

Terms: *band (i)* is a filter matching 0.5–2% of a type (A1). *Band (ii)* is ≥ 40% with a narrowing ACL. *Side table* (`rfv_num`): the table holding one row per indexed field value, which a filter reaches through `EXISTS`. *Driven* count: a count that starts from an index of matches and reads at most the cap, instead of walking `records`. *p95*: the time 95% of requests finish within.

## 1. Decision asked for

Outcome **(c), a design change**, through this RFC. Not **(b)**, an erratum to E2.

## 2. Evidence

| Reading | Run 9 | Run 10 | Note |
|---|---|---|---|
| admin `priority=1` p50 / p95 | 105 / 192 | **243 / 406** | Same build `924f2c78`, same kit `1cf8873d`, quiet host both times |
| admin `priority=1` n in the fixed window | 580 | **453** | 22% fewer requests: each one cost more |
| admin `priority=1` `unknown` | 0% | 3.1% (14) | 97% of requests got slower without reaching the budget |
| Alice `priority=1` (same filter, ACL) p95 | 229 | 211 | did not move |
| admin `priority=3` (band ii, no ACL) p95 | 64 | 66 | did not move |
| `S21-19` (≥ 40% ACL cell) p95 | 158 | 94 | faster |
| No-filter controls | 50 / 51 | 43 / 48 | quiet |
| `rfv_num` last autoanalyze | 11:37:57 | 11:51:21 | a different sample on each stack |

Earlier admin `priority=1` p95 readings on valid stacks: 228, 230, 257, 276, 294, 377. The values sit in two groups. Only this one cell moves; its neighbours, which share the host, the pool and the budget, do not.

Source: PR #1126, `docs/acceptance/S21/evidence/e2-summary.md`, folders `e2-green-2` and `e2-red-5`.

## 3. Why not (b)

1. **A budget cannot move a median.** The p50 more than doubled (105 → 243 ms), and 439 of 453 requests never reached the budget. A lower `CountBudget` trims at most 14 requests. A higher one does nothing for the other 97%.
2. **Lowering the budget swaps a latency miss for an `unknown` miss.** A band (i) count is capped at 1,001 rows of a 1% filter. With the right plan it costs a few milliseconds and never gets near any budget. R14 (E2-5) expects budget hits only in band (ii). 3.1% `unknown` in band (i) is a sign of the wrong plan, not of a budget that is too high.
3. **A per-cell limit above 350 ms** would weaken A1's band (i) gate with no measured cause. That is a rerun by another name.

**Correction to my TICK-1290 decision, point 2.** "The cap can only shorten a count" is still true, but it answered the wrong question. The failing requests are not mainly the budget hits. TICK-1290 recorded a pre-set rule for "code, not host": the ≥ 40% cell at or below 134 ms, the floor clean, and admin `priority=1` still over 350 ms. Run 10 meets it (94 ms; controls 43/48; other stacks' CPU at most 3%). That rule sends the miss to A1-6, not to the budget. This RFC follows it.

## 4. Hypothesis H1 (inferred, not known)

Both statements of this request are `LIMIT` queries over a side-table `EXISTS` (`internal/server/records_list_index.go:168`):

- **Count** (`CountStatement`, `internal/records/store/list.go:340`): `SELECT 1 FROM records r WHERE tenant AND type AND EXISTS (SELECT 1 FROM rfv_num v WHERE … v.value = 1) LIMIT 1001`.
- **Page** (`PageStatement`): the same `WHERE`, `ORDER BY updated_at DESC … LIMIT 51`.

For each, the planner chooses between two plans:

| Plan | Count reads | Page reads | Depends on |
|---|---|---|---|
| **Driven:** `rfv_num_value (tenant_id, field_id, value, record_id)`, then `records` by primary key | ≤ ~4,000 index entries, stops at 1,001 | ~4,000 rows, top-51 sort | |
| **Walked:** `records` (or its sort index), probing `rfv_num` per row | ~1,001 / 0.0099 ≈ **100k probes** | ~51 / 0.0099 ≈ 5k probes, more if `priority=1` is anti-correlated with `updated_at` | the estimate of `value = 1` for this field, and correlation |

The estimate comes from `ANALYZE`'s random sample, retaken on each fresh stack. A 100k-probe count lands near 170 ms. That fits both the median shift and the 3.1% `unknown`.

**H2 (also possible):** the plans are stable and the page's own fan-out varies. **H3:** neither; something outside the plan. The spike separates the three. I have no `EXPLAIN` from runs 9 or 10, so H1 is a hypothesis, not a finding.

## 5. Proposed design (subject to the spike)

The compiler emits a shape that is bounded **whatever the statistics say**. No `enable_*` settings and no hints (A1-6's rule).

| # | Proposal |
|---|---|
| **P1, a size probe** | For a list whose data filter is one side-table predicate (`eq`, `in`, or a range on one field), the store first runs a capped, index-only probe: `SELECT count(*) FROM (SELECT 1 FROM rfv_<t> WHERE tenant_id = $1 AND field_id = $2 AND <cmp> LIMIT $k) p`, with `k` = 2% of the type's row count, from the cached type size. It is tenant-scoped by RLS like every other read and costs ≤ `k` index entries (~8,000 at 400k, about 1–2 ms). It reads values the request is already allowed to filter on, and it returns only a number that never leaves the store. |
| **P2, driven count** | Probe < `k` (band (i) or narrower): the count becomes a driven arm. It starts from `rfv_<t>_value`, joins `records` by primary key, keeps the full `WHERE` (the ACL predicate included) on `records`, and stops at `LIMIT 1001`. The `CountDriver` / `countArm` path already used by the region branch (SP-1d, TICK-946) is reused. Reads are bounded by the match count. |
| **P3, driven page** | Probe < `k`: the page also drives from the value index and sorts at most `k` rows (top-51). Probe ≥ `k`: today's shapes are kept unchanged for band (ii), including C3 materialization. |
| **P4, unchanged** | `CountBudget` 170 ms and the serial count (E2-1, E2-2) stay. The budget becomes a safety net that band (i) should never reach. |

The ACL predicate stays inside the count (TICK-1294 constraint). The probe does not change which rows a statement can see. It only decides which of two equivalent statements runs.

## 6. Design spike S-1294 (runs before any code; needs a CPU slot)

Owner: Postgres & Data Modeling Specialist. Label: `Design spike`. On the kit's fresh stack (400k seed), workers off, `CountBudget` 170.

- **A. Diagnose (about 20 min, 8 cores).** Ten cycles. In each, `ANALYZE records, rfv_num`, then `EXPLAIN (ANALYZE, BUFFERS, SETTINGS)` of the count (under the savepoint's `SET LOCAL`s) and the page, for admin `priority=1` and Alice `priority=1`. Record the plan shape, estimated vs actual rows for `value = 1`, and the time. Then run a 20 s, 8-client loop at statement level per cycle: page p50/p95 and count p50/p95, kept separate.
- **B. Prototype (SQL only, no Go).** Run P1–P3 by hand on the same stack, on the kit's cells and on A1-6 (3)'s adversarial fixtures: a value anti-correlated with `updated_at`, and a narrow ACL whose count does not reach the cap. Also run band (ii)'s `S21-19`, to show P3's fallback leaves it alone.

**Decision rule (set now):**

| A shows | Then |
|---|---|
| Plans flip between cycles, and the slow cycles are the walked plan (H1) | Build P1–P3 through an ADR-006 amendment (A4). B's numbers are its evidence. |
| Plans are stable, and the page phase is the one that varies (H2) | Build P1 + P3 only. The count stays as it is. |
| Plans and timings are stable, all ≤ 350 ms (H3) | H1 and H2 are both rejected. I return to this issue with A's data and a new cause, not with a rerun. |

**Exit criterion for B** (from A1-6): band (i) cells ≤ 150 ms p95 at statement level on an idle host, in every fixture. `S21-19` no worse than today. 0% `unknown` in band (i).

## 7. What does not change

RLS; the ACL predicate in the count; D7's `EXISTS` semantics and the leakproof contract (CI-2); the 1,001 cap and the `total_state` contract; `CountBudget` = 170 ms and E2-2; A2-6's isolation argument; A3 promoted slots (still the operator lever for a tenant over 350 ms in production).

## 8. Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds. The probe runs inside the request's transaction under RLS, with `tenant_id = $1` in its predicate. The driven arms keep the full `WHERE`. The probe's number is never returned. |
| I5 one authorization layer | Holds. The ACL predicate stays in both count and page. The probe has no ACL because it only picks a shape. **For the Security & Multi-Tenancy Reviewer:** can the shape choice, seen through latency, show a user how many records match a value outside their ACL? It is bounded by what the 350 ms gate already lets latency show. I ask for a verdict on it, and do not assume one. |
| I8 configuration over code | `k` = 2% comes from A1's band edge; it is a platform constant, like `CountBudget`. |
| I2, I3, I4, I6, I7, I9 | Not touched. |

## 9. Delivery impact

- S21c (TICK-1159) stays blocked: acceptance needs TICK-1099's two runs on the head that ships P1–P3, or on the head that A's H3 outcome leaves.
- Order: S-1294 (CPU slot) → if H1/H2: this RFC rev 1 with the numbers → Technical Architect critique → ADR-006-A4 (docs PR) → Plan → one store task (Go and its tests) → TICK-1099 reruns.
- I don't have the data to estimate the timeline before A has run.

## 10. Rejected options

| Option | Why |
|---|---|
| (b) Lower `CountBudget` | Does not move the median (§3.1). Turns latency into `unknown` in a band where R14 expects none. |
| (b) Per-cell limit above 350 ms | Weakens A1's band (i) gate with no measured cause. |
| Another rerun | Two valid misses out of six. The TICK-1294 brief rules it out, and I agree. |
| Pin plans with `enable_*` or `pg_hint_plan` | A1-6 forbids it. It changes global planner behaviour and adds an extension dependency. |
| Raise the statistics target / more extended statistics on `rfv_num` | Cheap, and the spike may record its effect. But it narrows the flip without removing it, and the `k` probe makes it unnecessary. A fallback only if B fails. |
| Promote `priority` to an A3 slot in the kit | It would hide the side-table path, which is the subject of A1's band (i) gate. A3 stays the production lever, not a way around an acceptance gate. |

## 11. Open questions for reviewers

1. **Technical Architect:** is a request-time probe acceptable as the "adaptive" part of A1-6, or do you want the selector read from `pg_stats` with hysteresis? I prefer the probe because it is measured, not estimated. Statistics instability is exactly what H1 blames.
2. **Security & Multi-Tenancy Reviewer:** the I5 latency question above.
3. **Postgres & Data Modeling Specialist:** is `k` = 2% of the cached type size the right bound for P1, given that S1 (A1-7) has not yet measured the 5% edge?
