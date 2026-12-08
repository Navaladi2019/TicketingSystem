## 2026-12-08: S21c gate green; `AR-S21-01` closed; a performance miss is fixed in the task that measured it

- **Decided by:** the Technical Lead, on the owner's instructions on TICK-1159 (2026-12-07). Story S21c (TICK-1159).
- **Result:** on 2026-12-08, two consecutive scored fresh-stack runs of the S21 kit on `ae77d03b8` (TICK-1099) kept every cell within budget, under clean run conditions. The ≥ 40% filter under a narrowing row ACL measured 120 / 119 ms p95 against 350 ms. S21 had measured 578–983 ms. The worst `unknown` share was 0.7%. Evidence: `docs/acceptance/S21/evidence/a4-r2-1/`, `a4-r2-2/`, `a4-r2-smoke/` and `e2-summary.md`.
- **What closed it:** `CountBudget` at 170 ms with no parallel workers (ADR-006-E2, (3e) PASS); the driven count for all-rows callers (ADR-006-A4, A5); and the count running as a leg beside the page on its own `nava_count` pool (ADR-006-A6 rev 2, erratum E2-2a, PR #1150).
- **`AR-S21-01`:** fixed. The row is deleted from `docs/security/accepted-risks.md`, as that file's rule asks. It is replaced by this note and by the [S21c story page](../../handbook/src/stories/s21c.md).
- **Process change (owner, 2026-12-07):** S21c spent a week turning each missed number into a new issue (TICK-1291, 1298, 1306, 1309, 1310), and each new issue needed its own CPU slot. From now on, a missed budget is fixed inside the task that measured it. The experts are brought into that issue, the fixes are batched, and one slot covers each round of measurement. A miss is not parked as an accepted risk unless the owner says so. The rule is in the workspace context ("Performance misses: fix in the same task") and in the Technical Lead's instructions.
- **Recorded, not blocking:**
  - The `priority=1` `page` p95 of 99–107 ms is above A2-2's 94 ms term. Per E2-2a, the Solution Architect reruns A2-2's formula with the measured number (A2-8 (2)).
  - The cancelled-leg share is not yet measured, because the kit shows fallbacks but not cancels.
  - The 0.25% `bool eq` + ACL cell's 7.8% margin (target 10%) is reported at the story verdict. Its budget is unchanged.
- **Dissent:** none.
