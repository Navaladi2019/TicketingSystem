# CI-12 result (TICK-927, 2026-12-02)

**Run:** the real `schema.backfill` on `main` plus PR #1025. The base commit is `3cfb18bc`; the harness fixes listed below were applied before the pause-0 run and are committed in this change. 100,000 records of one type in tenant A. 4 live writers at a 20 ms cadence, each write one transaction through the real pipeline. One `nava-worker` replica at `NAVA_SCHEMA_BACKFILL_CONCURRENCY` 4 (the default), so the effective cap is 4 × 1 = 4 (PLAN-010 D-10-4).

**Host:** Docker Desktop with 16 vCPU and 24.5 GiB. `postgres:16.10` with the dev stack's settings: `fsync=off`, `synchronous_commit=off`, `full_page_writes=off`, `shared_buffers=128MB`, `max_wal_size=1GB`.

**Confound:** another agent's stack (`nava-s21d`) started at 05:36 UTC, after this slot's idle check, and ran through both runs. At teardown it was using about 1 core.

Raw data: `out/ci12-pause-0.json`, `out/ci12-pause-500ms.json` (5 s samples), `out/*.log`.

## Numbers

| | pause 0 | pause 500 ms (start value) |
|---|---|---|
| Live p95: baseline → during → after (ms) | 18.1 → 24.4 → 20.5 | 35.7 → 38.8 → 15.8 ⚠ |
| **Live p95 change** | **+35.2%** vs. baseline, +19.3% vs. after | not usable ⚠ |
| Live p50 / p99 during (ms) | 14.3 / 37.6 | 16.1 / 67.0 |
| Live write errors | 0 | 0 |
| **Job wall time** | **24 min 23 s** (1,463 s) | **51 min 57 s** (3,117 s) |
| Rewritten / skipped / failed | 48,566 / 51,162 / 0 | 29,890 / 69,874 / 0 |
| WAL in the window (live + backfill) | 915 MB | 1,520 MB |
| WAL from the backfill (estimate) | 151 MB, 3.1 KB per rewrite | 286 MB, 9.6 KB per rewrite ⚠ |
| `records` growth | +150 MB (602 → 753 MB) | not measured (size-query bug) |
| `audit_log` growth | +235 MB (524 → 759 MB) | +325 MB (103 → 429 MB) |
| **Max sealer lag** | **14 s** | **12 s** |
| **Workflow history events** | **6,044** | **11,028** |

- **Backfill WAL estimate:** the window's WAL minus the writers' own WAL rate, measured alone during the baseline, times the window length.
- **Skipped records:** "skipped" means a live write had already added the default, so the job had nothing to do (D3). Over the job's length the writers reach about half the records at pause 0, and 70% at 500 ms.
- **The ⚠ pause-500 ms p95 is not usable.** Its baseline was taken straight after the 100k seed, with dead tuples and dirty buffers. It read 35.7 ms, more than twice the after-job control of 15.8 ms. The harness now runs `VACUUM (ANALYZE)`, `CHECKPOINT` and a 30 s warm-up before the baseline, and also reports p95 against the after-job control. The pause-0 run used the fixed harness; the 500 ms run was not repeated inside the slot. Its WAL figure includes that run's autovacuum of the seed.

## Revisit triggers

| Trigger | Limit | Result | Owner |
|---|---|---|---|
| **R1** (p95) | live p95 ≤ +25% at pause 0 | **TRIPPED: +35.2%** against the settled baseline (+19.3% against the after-job control) | Postgres & Data Modeling Specialist |
| R1 (wall time) | ≤ 30 min for 100k | pass at pause 0 (24.4 min); **52 min at the 500 ms start value** | Postgres & Data Modeling Specialist |
| R5 | sealer lag ≤ 600 s (ADR-004 R-A2) | pass: 14 s at most | Postgres & Data Modeling Specialist |
| R9 | ≤ 25k history events for 100k | pass: 6,044 at pause 0, 11,028 at 500 ms | Technical Architect |

**What this means for tuning.** Neither setting meets both R1 limits:
- At pause 0 the job is fast enough, but live p95 rises more than 25%.
- At 500 ms the job takes 52 minutes, beyond R1's 30 min.

A value in between (for example 100–250 ms) may meet both, but it has not been measured, so the default stays 500 ms. `NAVA_SCHEMA_BACKFILL_CONCURRENCY` stays at 4: one job ran at a time here, so this run says nothing about the cap. Per the task, R1 is reported on TICK-915 and not fixed here.
