---
type: adr-erratum
id: ADR-006-E8
title: "Erratum E8 to ADR-006: A2-2 rerun with the measured page p95 (E2-2a's check). The serial formula falls below its floor; the count-leg formula A6 implies keeps CountBudget at 170 ms, on condition that fallbacks stay rare"
status: ACCEPTED
date: 2026-12-08
issue: TICK-1099
rfc: none (mechanical rerun per A2-8 (2) and E2-2a; source: QA's S21c gate runs, TICK-1099 comment 01a25308-23c5; Technical Lead's request, comment 01a25308-dc8e)
supersedes: none
amends: "[[ADR-006-A2-count-time-budget]] A2-2 (the formula, as re-derived by [[ADR-006-E2-count-budget-170-serial-count]] E2-1); closes E2-2a's open point; leaves CountBudget (170 ms), A6 and every other decision unchanged"
source: "S21c gate runs on TICK-1159/s21c-e2 @ ae77d03b8 (PR #1126 merged as 510e435a4): docs/acceptance/S21/evidence/a4-r2-smoke/, a4-r2-1/, a4-r2-2/ p95.txt. Archived in docs/adr/ADR-006/E8/source.md"
deciders: "Solution Architect (author; verdict ACCEPTED 2026-12-08, rev 1); Technical Architect (critique, TICK-1099 comment 01a25311-29dd: E8-2 may replace E8-1, nothing blocking; text for E8-2, E8-3 and R-E8-2 taken as written; no further pass needed); CTO (no tie-break needed: nothing contested)"
---

# ADR-006 erratum E8: the count budget, recomputed with the measured page

> **Status: ACCEPTED, rev 1** (2026-12-08). The Technical Architect confirmed that E8-2 may replace E8-1 and raised no blocking item; their text for E8-2, E8-3 and R-E8-2 is taken as written, so nothing is contested and no CTO tie-break is needed. Number E8 is assumed: E7 is the highest ADR-006 erratum on `main`.
>
> **Rev 1 changelog (Technical Architect, comment 01a25311-29dd).**
> - **E8-2:** it is a tail budget, not a pointwise bound. A6-3 caps the leg's acquire only by the end of the page, so the 25 ms term holds only for requests whose `count_acquire` ≤ 25 ms, and p95 terms don't add.
> - **E8-3:** the trigger counts late leg acquires (> 25 ms) together with fallbacks, since both use the same tail budget.
> - **R-E8-2:** the trigger "`count_acquire` p95 > 25 ms" is replaced; a p95 leaves the lowest bucket only after 5% of counts are late.

> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. Nothing here touches I1–I9 of [[ADR-001-platform-blueprint]].

## In plain words

- **The question:** A2-2 sized the count's 170 ms budget assuming the rest of a list request (mostly the page query) takes 94 ms at p95. E2-2a turned parallel workers off for the page and said that 94 ms was unverified until the S21c rerun measured it.
- **What the rerun measured:** the page query alone took 87–107 ms p95 on the `priority=1` cells, above 94 ms on the smoke run and on scored run 2.
- **If we plug that into the old formula:** the budget comes out at 92 ms. That is below A2-2's 100 ms floor, which would send the decision back to the CTO.
- **Why the old formula no longer describes the system:** it assumes the count starts *after* the page. Since A6, the count starts *with* the page on its own connection; the page time is no longer added to the count's time. Only the 0.5% of requests that fall back to the serial path still add them.
- **The decision:** re-derive the budget for the path 99.5% of requests take. It gives **171 ms, rounded down to 170, so `CountBudget` stays 170 ms**, with no code change. The condition: fallbacks must stay well under 5% of any cell's requests, or the old formula applies again.

## Decision

| # | Decision |
|---|---|
| **E8-1** | **The serial formula, rerun as A2-8 (2) provides.** The non-count term, built the way A2-2 built 94 ms (handler p95 + page statement p95), is now the no-filter control's client p95 (≤ 70 ms, worst of all three clean runs) plus the worst `page` p95 (107 ms, smoke admin): **177 ms**. 350 − 177 − 6 − 35 − 40 = **92 ms**, below A2-2's 100 ms floor. **Recorded, not applied:** it describes the serial fallback only (E8-3), not the path A6 runs. |
| **E8-2** | **The count-leg formula (applies).** On the leg path (A6-1, A6-3) the count runs beside the page, so on every leg-path request: latency ≤ H + max(page, acquire + 3 RT + count + overshoot). With count ≤ `CountBudget` the second term dominates whenever page ≤ acquire + 3 RT + `CountBudget` + overshoot, so: **`CountBudget` ≤ 350 − margin 35 − H 70 − acquire 25 − 3 RT 9 − overshoot 40 = 171 ms**, rounded down to **170 ms**. Terms: H, the non-database part of the request at p95, taken as the no-filter control's client p95 (worst 70 ms; it also contains that list's own page and count, so it is an upper bound); acquire, the leg's `count_acquire` p95 (≤ 25 ms, the lowest histogram bucket, in every cell of every run); 3 RT at A2-2's 3 ms transport gate (A6-3); overshoot 40 ms (E2-1, a conservative figure; the only gate-clean measurement gives 22 ms); margin 35 ms (A1-8). **The page term leaves the budget formula** and becomes a condition: page p95 ≤ 25 + 9 + 170 + 40 = **244 ms** (measured: ≤ 107 ms). The bound holds pointwise only for leg-path requests whose `count_acquire` ≤ 25 ms; A6-3 caps acquire by the page alone. E8-2 is therefore a tail budget, not a pointwise bound: fallbacks and late acquires (E8-3) take ≤ 1% of the 5% tail, and H is read at the control's client p95 on the understanding that its own database work (server `request` p95 24–44 ms on the gate runs) covers the step to about p96. The governing check stays A2-8 (7)'s measured client p95. |
| **E8-3** | **Condition: fallbacks stay rare.** The serial path (A6-3's fallback) is bounded only by E8-1's 92 ms figure, so E8-2 holds at p95 only while fallback requests (and late leg acquires, E8-2) are far fewer than 5% of a cell. Measured: at most 3 of 625 counts (0.48%) fell back in any cell, 0 in most; late acquires (above `le="0.025"`) were at most 0.23%. **Revisit trigger:** in a kit run or a production window, (fallbacks + leg acquires over 25 ms) exceed **1%** of a cell's or the service's budgeted counts. Kit: `count_serial` plus the `count_acquire` histogram above `le="0.025"`, both already scraped. Production: A6-7's `count_path_total{path="fallback"}` plus the same histogram bucket. Measured on the gate runs: at most 0.48% + 0.23%. Then E8-1 governs: the decision goes back to the CTO, per A2-2's floor rule, with the options of widening the count pool (A6-2), lowering the page cost, or lowering `CountBudget`. |
| **E8-4** | **E2-2a's open point is closed.** The 94 ms term is retired from the formula; E8-2's terms replace it. A2-8 (2a)'s host rule is met: all three runs report clean conditions and both controls ≤ 80 ms. |

## Evidence

All on `ae77d03b8`, 8 clients, 15 s per cell, clean host, count pool live. Server phases are bucket-interpolated (25 ms buckets from 50 to 200 ms; "13/24" means the lowest bucket).

| Run | Worst `priority=1` page p95 | Worst `count_acquire` p95 | Controls client p95 (admin / Alice) | Worst fallback share | Worst 350-cell client p95 |
|---|---|---|---|---|---|
| smoke | 107 (admin) | 24 | 61 / 70 | 2 of 624 (0.32%) | 260 (Alice `priority=1`) |
| scored 1 | 93 (Alice) | 24 | 54 / 62 | 1 of 567 (0.18%) | 204 (Alice `priority=1`) |
| scored 2 | 99 (admin) | 24 | 67 / 64 | 3 of 625 (0.48%) | 187 (admin `priority=1`) |

**Cross-check against what was measured:** the worst 350 ms cell reached 260 ms client p95 (smoke), 90 ms under its limit, while its count ran far below the budget (p95 120 ms). E8-2 is a worst-case bound for a count that runs the full 170 ms plus overshoot; it is not tight against today's latencies.

## How much slack

E8-2 leaves 1 ms before rounding, as a tail budget (E8-2). That is thin on paper, but each term is an upper estimate: H includes the control's own database work (about 24 ms at p95), and the overshoot term is 40 ms against a gate-clean 22 ms. Together that is about 40 ms of conservatism inside the terms, on top of A1-8's 35 ms margin.

## Consequences

- **No code change.** `CountBudget` stays 170 ms. No test changes.
- **Monitoring:** E8-3's trigger needs the combined share (fallbacks + acquires above `le="0.025"`). The kit scrapes both today; the A6-7 counter PR in this task adds the production counter and has `kit.mjs` print the combined share per budgeted cell in `p95.txt`.
- **Handbook (Technical Lead, TICK-1249):** the A2/E2 count-budget page shows E8-2's formula and E8-3's condition instead of "350 − 94 − 6 − 35 − 40".

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R-E8-1 | The budget now depends on the count pool absorbing nearly all budgeted counts. If fallbacks grow (more replicas' traffic per pool, more concurrent filtered lists than 8 per replica), the serial bound (92 ms) applies. | Technical Lead | E8-3's 1% combined trigger (fallbacks + late acquires). |
| R-E8-2 | E8-2's slack is 1 ms before rounding; a rise in the control's p95 or in `count_acquire` above its lowest bucket uses it up. | Technical Lead | No-filter control client p95 > 70 ms on a clean run, or E8-3's combined share > 1%. |
| R13, R14 | Unchanged. R14 closed on this rerun (worst `unknown` 0.7%). | Technical Lead | As in A2 and E2. |

## Rejected options

| Option | Why |
|---|---|
| Apply E8-1 (92 ms, below the floor, to the CTO) | It prices the 0.5% fallback path as if it were every request. The cells pass with 90+ ms of room. |
| Lower `CountBudget` to 140 ms "to be safe" | Raises the `unknown` share for no measured benefit; E8-2 shows 170 ms fits the path requests take. |
| Keep 94 ms and treat the measurement as noise | The smoke and scored-2 runs were clean (A2-8 (2a)); E2-2a said the measured number replaces the term. |

**Dissent:** none recorded.

## Competitive Gate (ADR-008)

**Result:** PASS (no axis moves backwards). Nothing is built and no product behaviour changes. X3 (speed): the 350 ms list limit and `CountBudget` keep their values; E8 restates the budget's derivation for the overlapped path A6 ships, so CP-FW-01 ("slow loading at high ticket volume") stays covered on the measured evidence.
