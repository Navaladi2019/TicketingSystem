# ADR-006-A6 source (archived from TICK-1099)

No RFC. A6 is written from the two comments below, in the TICK-1099 thread rooted at comment `01a25137-c1ed-7e4e-91f4-1bec6581b7cc`.

## Evidence

TICK-1099 scored runs final-1 and final-2 on `TICK-1159/s21c-e2` @ `8ee8d8fc` (QA comment `01a251bb-7399`, evidence in PR #1126: `a4-final-1/`, `a4-final-2/`).

| Run | Cell | page p50/p95 | count p50/p95 | request p50/p95 | acquire p50/p95 |
|---|---|---|---|---|---|
| final-1 | admin `priority=1` | 87/156 | 103/181 | 218/370 | 13/24 |
| final-1 | Alice `priority=1` | 117/201 | 88/142 | 232/379 | 13/24 |
| final-2 | admin `priority=1` | 58/95 | 64/110 | 141/228 | 13/24 |
| final-2 | Alice `priority=1` | 98/189 | 70/120 | 188/340 | 13/24 |

Client p95: admin `priority=1` 428 / 273 ms; Alice `priority=1` 429 / 386 ms (limit 350).

## Technical Architect ruling (comment `01a251c2-32d2`, 2026-12-07)

**Ruling: yes, with an amendment.** Running `count` on its own connection at the same time as `page` breaks no isolation or budget decision in ADR-006-A2, E2 or A4, but changes the text of A2-3, A2-8 (3c) and (4), and A4 S1. Checked against `TICK-1159/s21c-e2` @ `8ee8d8fc`, pgx `v5.11.0`.

Findings:
1. Different snapshot: confirmed sound. `InTenantTx` runs at READ COMMITTED (`internal/tenancy/tenancy.go:44`), so page and count already read different snapshots; A2-1's best-known total covers it. Known.
2. Second connection from the same pool: blocking unless C1. `pgxpool.Pool.Acquire` blocks until free or ctx ends (`pgxpool/pool.go:615`); hold-and-wait deadlock once N requests hold N connections; the same cycle one layer down in PgBouncer (`default_pool_size = 20`). nava-core's pool is `max(4, NumCPU)`.
3. Cancelling the short-page count through ctx closes the connection (`DeadlineContextWatcherHandler`, `pgconn/config.go:472`): blocking unless C2.
4. Tenant scoping on the second connection: non-blocking (C3); A4 S1 and A2-8 (3b)/(3c) need rewording.
5. A2-2's bound: sound. `CountBudget` stays 170 ms.
6. Gain: verify-by-spike (the rerun). max(156, 24 + 181) ≈ 205 vs 370 ms only if Postgres has idle cores.

Conditions:
- **C1** own pgxpool and PgBouncer entry (the `nava_alloc` pattern), in `connbudget_test.go` and `docs/budgets.md`; acquire/`BEGIN` deadline with serial fallback; test with count pool width 1 and 2 concurrent lists.
- **C2** stop the short-page leg with `PgConn.CancelRequest`, wait, plain `ROLLBACK`; a failed rollback destroys the connection; A2-8 (4) reworded.
- **C3** the leg runs in its own `InTenantTx` with the principal's tenant, `SET LOCAL statement_timeout` and `max_parallel_workers_per_gather = 0`, no savepoint; rerun A2-8 (3b)/(3c) and A4 S6 (a)–(d) on the leg.
- **C4** no work outlives the request; one pgx connection per goroutine.
- **C5** one statement under one timeout; A4-1, A4-2 unchanged.
- **C6** `p95.txt` adds the leg's acquire, the fallback count and the stack's own Postgres CPU during S21.19.

For the amendment: changed A2-3, A2-8 (3c), A2-8 (4), A4 S1; new count pool in the connection budget; unchanged E2, `CountBudget`, A2-6 (a), (b), (d), A4-1, A4-2; Security re-approves A2-6 (c).

## Technical Lead decision (comment `01a251c2-88fa`, 2026-12-07)

Build the overlap under C1–C6 together with the Postgres specialist's plan fix, in one PR, measured in one rerun. Drop the snapshot export/import. The Solution Architect writes this amendment as a second PR from TICK-1099 into `TICK-1159/s21c-e2`; the Security & Multi-Tenancy Reviewer re-approves A2-6 (c) and A4 S1; the fix PR merges only after the amendment is accepted.
