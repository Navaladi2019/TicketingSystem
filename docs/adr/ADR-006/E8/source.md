# ADR-006-E8 source (archived from TICK-1099)

- Request: Technical Lead, TICK-1099 comment `01a25308-dc8e` (2026-12-08): rerun A2-2's formula with the measured `page` p95, as A2-8 (2) provides; say whether `CountBudget` 170 ms holds.
- Measurement: QA, TICK-1099 comment `01a25308-23c5`: S21c gate green on `ae77d03b8`, two scored runs plus a smoke run, all clean.
- Raw lines: `docs/acceptance/S21/evidence/a4-r2-smoke/p95.txt`, `a4-r2-1/p95.txt`, `a4-r2-2/p95.txt` (merged with PR #1126 as `510e435a4`).

## Inputs used

| Input | Value | Where |
|---|---|---|
| Worst `page` p95, `priority=1` cells | 107 ms (smoke admin); scored 93 / 99 | p95.txt `server page` |
| Worst `count_acquire` p95 | 24 ms, lowest bucket, every cell, every run | p95.txt `count_acquire` |
| No-filter control client p95 | admin 61 / 54 / 67, Alice 70 / 62 / 64 | p95.txt `no-filter control` |
| Fallbacks (`count_serial`) | worst 3 of 625 (0.48%) | p95.txt `count_serial n` |
| Overshoot term | 40 ms | ADR-006-E2 E2-1 |
| Margin | 35 ms | ADR-006-A1 A1-8 |
| Round trips | 3 × 3 ms on the leg path; 2 × 3 ms serial | ADR-006-A6 A6-3; A2-2 |

## Arithmetic

- Serial (E8-1): 350 − (70 + 107) − 6 − 35 − 40 = 92 ms (< 100 ms floor).
- Leg path (E8-2): 350 − 35 − 70 − 25 − 9 − 40 = 171 ms → 170 ms. Page condition: page p95 ≤ 25 + 9 + 170 + 40 = 244 ms.
