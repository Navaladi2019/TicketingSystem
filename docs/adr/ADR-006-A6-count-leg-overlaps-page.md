---
type: adr-amendment
id: ADR-006-A6
title: "Amendment A6 to ADR-006: the budgeted count runs as a leg in its own tenant transaction on a dedicated count pool, at the same time as the page, with a serial fallback"
status: DEFERRED
date: 2026-12-07
issue: TICK-1099
rfc: "No RFC. Source: the Technical Architect's ruling on TICK-1099 (comment 01a251c2-32d2, conditions C1-C6 and 'For the amendment') and the Technical Lead's decision (comment 01a251c2-88fa). Archived in docs/adr/ADR-006/A6/source.md"
supersedes: none
amends: "nothing while DEFERRED. If adopted: [[ADR-006-A2-count-time-budget]] A2-3, A2-6 (c), A2-8 (3c) and (4); [[ADR-006-A4-all-rows-driven-count]] S1. E2-2a (workers off for the whole tx) is recorded in [[ADR-006-E2-count-budget-170-serial-count]] on its own"
source: "TICK-1099 scored runs final-1 and final-2 on TICK-1159/s21c-e2 @ 8ee8d8fc (PR #1126, evidence a4-final-1/, a4-final-2/): page and count run one after the other and make up most of request on the priority=1 cells"
deciders: "Solution Architect (author; verdict ACCEPTED 2026-12-07 rev 2, then DEFERRED, not adopted, 2026-12-07 rev 3 on the Technical Lead's decision, comment 01a251fe-b4d2); Technical Architect (ruling 'yes, with an amendment', C1-C6, taken as written); Security & Multi-Tenancy Reviewer (TICK-1099 comment 01a251cc-d82c: VERDICT APPROVE on A4 S1, A2-6 (c), S8 as written; S7 and S9 conditional on their wording, taken as written; no accepted-risk row); Technical Lead (decision to build overlap with C1-C6 and measure in one rerun); CTO (tie-break only if contested)"
---

# ADR-006 amendment A6: the count runs beside the page

> **Status: DEFERRED, not adopted (rev 3, 2026-12-07).** Nothing in this document is in force. A2-3, A2-6 (c), A2-8 (3c), (4) and A4 S1 keep their current text, and the list stays serial on one transaction. The design below is kept because it is complete and reviewed (Technical Architect C1–C6, Security S1, S7–S9), so it can be adopted without redesign.
>
> **Why deferred (Technical Lead, comment 01a251fe-b4d2).** After the ruling, the Postgres & Data Modeling Specialist found two simple causes of the `priority=1` misses: admin's count never took the A4 driven path (an empty region driver; 28.5 → 7.2 ms single-client) and Alice's page ran with parallel workers (36 → 18.8 ms with workers off). With both fixed the serial sum is small, so a second pool, a cancel state machine and connection-destroy rules are more machinery than the problem needs. The fix PR ships only those two fixes; the overlap code (`358a71e4` on #1150's branch) is kept so it can be brought back. Workers off for the whole list transaction is recorded as erratum E2-2a in [[ADR-006-E2-count-budget-170-serial-count]], independent of A6.
>
> **Trigger to revisit.** TICK-1099's rerun with both fixes still misses 350 ms p95 on a `priority=1` cell. The Technical Lead then brings the numbers and the options before anything is built: this design (A6), serving the total from a separate request after the page, or an estimated or capped total for large result sets. The Solution Architect then re-opens A6 or writes the alternative.
>
> **Earlier status (superseded):** **Status: ACCEPTED, rev 2** (2026-12-07). The Technical Architect ruled "yes, with an amendment" on TICK-1099 and listed what it must change; this text takes that list and conditions C1–C6 as written. The Security & Multi-Tenancy Reviewer approved A4 S1, A2-6 (c) and S8 as written, and S7 and S9 on condition of their wording, which rev 1 takes as written. Nothing is contested, so no CTO tie-break is needed. Number A6 is assumed: A5 is the highest ADR-006 amendment on `main`.
>
> **Rev 2 changelog (Technical Architect ruling, comment 01a251dc-dad0; Technical Lead, comment 01a251dd-2db4).** E2-2 gains erratum E2-2a, carried on this PR: workers off for the whole list transaction and the count leg, transaction-scoped, and A2-2's 94 ms page term unverified with workers off until the rerun's `page` p95. A6-3 points to it. No new design question; the Security reviewer's approval is unaffected (a planner setting, no change to tenant scoping).
>
> **Rev 1 changelog (Security & Multi-Tenancy Reviewer, comment 01a251cc-d82c).**
> - **S7:** the count pool is built with `tenancy.AllocPoolConfig` (or an equivalent): `nava_app` only, each connection checked for `SUPERUSER` and `BYPASSRLS`. Rev 0 refused only owner and superuser roles; a `BYPASSRLS` login would make the leg a tenant-blind count.
> - **S9:** replaced. A late cancel can reach another request's leg through the pgx pool (the connection is released and re-acquired before the cancel lands), not only through PgBouncer. The guarantee now comes from construction: a leg state machine under one lock, release only after `CancelRequest` returns, and destroy the connection when a cancel was sent and the count didn't end with 57014. A6-5 (c) follows.
> - **S8:** A6-4 gains the test case that pins the leg's tenant to the resolved principal variable.
>
> This amendment goes to `TICK-1159/s21c-e2` (the S21c story branch), not straight to `main`, because the fix it governs ships there. It reaches `main` with the story.

> **Invariants source.** The project description defines no invariants, so the invariant check is incomplete. It is checked against [[ADR-001-platform-blueprint]] I1–I9, as ADR-006 and its amendments are.

## In plain words

- **The problem:** on the S21 kit, the `filter[priority]=1` lists miss their 350 ms limit (final-1: admin 428 ms, Alice 429 ms; final-2: Alice 386 ms). The server timings show why. The list runs two database queries **one after the other**: the *page* (the rows you see) and the *count* (the total). Their sum is most of the request: final-1 admin, 156 + 181 ms against 370 ms.
- **The decision:** run the count **at the same time** as the page, on a second database connection. The request then waits for the longer of the two, not their sum. If no second connection is free in time, the list does exactly what it does today.
- **What does not change:** what any user can see, the 170 ms count budget, the count's query text, and the response's `total` / `total_state` rules.
- **What it costs:** up to one more database connection per list request (from a pool of its own, capped at 8 per API replica), and a wasted count start on short first pages.
- **What we don't know yet:** whether the database has idle CPU to run both at once. If it doesn't, each query slows down by about what the overlap saves. The rerun measures this (A6-7).

**Terms.**
- *Page / count:* the two statements of a filtered list. The page fetches `limit + 1` rows; the count gives `total` up to 1,001 (A2, A4).
- *Count leg:* the count when it runs on its own connection and transaction, beside the page.
- *Serial count:* today's path, the count on the request's own transaction after the page (A2-3).
- *`CancelRequest`:* PostgreSQL's out-of-band "stop this statement" message. pgx sends it on a separate network connection; the statement ends with SQLSTATE 57014 and the session stays usable.
- *Hold-and-wait:* a request holding one connection while waiting for a second; if every request does that, none can proceed (a deadlock).

## Decisions

| # | Decision |
|---|---|
| **A6-1** | **A2-3 amended: the count is a leg beside the page.** For every list with a budgeted count (a data filter), the handler starts the count leg and the page together. The page runs on the request's transaction as today. The count leg runs in **its own** `tenancy.InTenantTx` on the count pool (A6-2), bound to the same server-side principal tenant (A6-4). The handler answers with the page plus the count's result: the latency becomes `handler + max(page, leg acquire + count + overhead)`, not `handler + page + count + overhead`. Everything else in A2-3 holds: the count is **one statement under one `statement_timeout`** (C5), SQLSTATE 57014 on a live request is `unknown`, the budget is never a context deadline, a page-statement timeout is `filter_too_expensive`, and request cancellation is an error. Lists with no data filter keep today's unbudgeted count on the request's transaction. |
| **A6-2** | **New: the count pool (C1).** The leg uses its own pgxpool, `countMaxConns = 8` per nava-core replica, through its own PgBouncer `[databases]` entry `nava_count = host=postgres port=5432 dbname=nava pool_size=8` (× R replicas), connecting as `nava_app`. This follows the `nava_alloc` pattern (`cmd/nava-core/allocator.go`): the client width equals the server pool, so a leg never queues inside PgBouncer, and a leg never needs a main-pool connection, so no hold-and-wait cycle exists (a page holds a main connection and may wait for a count connection; a count connection never waits for anything). The count DSN gets the allocator DSN's checks (its own database name, `MaxConns`, not an owner or superuser role). **Budget:** `docs/budgets.md` adds `+ 8 × R  nava_count/nava_app` and one more `pgbouncer_auth` line; at R = 1 the total goes from 229 to **238**, 9 under 247. `TestConnectionBudgetFits` and a `TestCountPoolSizing` (`deploy/compose/connbudget_test.go`) assert both. Why 8: the kit's concurrency; above 8 concurrent filtered lists per replica the extra requests take the serial fallback, which is today's behaviour, not an error. |
| **A6-3** | **New: the acquire deadline and the serial fallback (C1).** The leg's `Acquire` runs under a context that ends when the page has been read to the end (or the request ends). A leg that holds no connection by then is dropped, and the count runs **serially on the request's transaction**: A2-3's original savepoint path, unchanged. The fallback is never a 5xx and never an unbounded wait. Once a leg holds its connection, it runs to its end; its count is bounded by `statement_timeout`. **Consequence for A2-2's bound:** acquire ≤ page on the leg path, so on every request latency ≤ handler + page + count + 3 round trips (leg: `BEGIN` + tenant, the `SET LOCAL`s, `ROLLBACK`), against today's 2. The extra round trip (≤ 3 ms at the transport gate) fits inside E2-1's 5 ms rounding slack (175 → 170). `CountBudget` stays 170 ms. Folding the `SET LOCAL`s into the `BEGIN` round trip is allowed and removes the extra trip. **Workers:** `max_parallel_workers_per_gather = 0` is set for the whole list transaction and for the leg's transaction, per the E2-2 erratum (E2-2a in [[ADR-006-E2-count-budget-170-serial-count]]); A2-2's 94 ms page term is unverified with workers off until this rerun's `page` p95 confirms it. |
| **A6-4** | **A2-8 (3c) amended; the leg's transaction (C3).** The leg runs `BEGIN` + `set_config('app.tenant_id', …, true)` (InTenantTx), then `SET LOCAL statement_timeout = '<ms>'; SET LOCAL max_parallel_workers_per_gather = 0` (E2-2, one no-argument `Exec`), then the count statement as A4/A5 build it, then `ROLLBACK`. **No savepoint:** the `SET LOCAL`s end with the leg's transaction. The tenant comes from the same resolved principal value the request's transaction was opened with, never from request input and never read back from the other connection. **Test (S8):** the leg's tenant is taken from the resolved principal variable, not from `TenantOf(page tx)` read back; a test pins this (for example, a page transaction opened for a different tenant than the principal's must not change the leg's tenant). One pgx connection per goroutine: the leg never touches the request's transaction, and the page never touches the leg's. A2-8 (3c) now reads: "after an `unknown` response, after a cancelled leg, and after a failed leg `ROLLBACK`, the next transaction on the same pooled **count** connection (possibly for another tenant) has the default `statement_timeout`, the default `max_parallel_workers_per_gather` and no `app.tenant_id`; the same holds for the request's connection on the fallback path." |
| **A6-5** | **A2-4 kept; A2-8 (4) amended (C2).** The first-page shortcut stands: a short first page (≤ `limit` rows) answers `total = len(items)`, `total_state = exact`, from the page. Its count leg, if one started, is stopped and its result is never read: (a) if the leg has not sent its count statement yet, it does not send it; (b) if the count is in flight, the handler stops it with `PgConn.CancelRequest`, **never by cancelling a context** (pgx's default `DeadlineContextWatcherHandler` closes the connection on context cancel, which would destroy a pooled connection on every short page); (c) the handler waits for the leg to end. The leg's connection is not released until `CancelRequest` has returned (S9 (2)). If the count ended with 57014, the leg ends with a plain `ROLLBACK` and the connection goes back to the pool. **If a cancel was sent and the count did not end with 57014** (the cancel may still be in transit), the connection is **destroyed**, never returned to the pool (S9 (3)); `InTenantTx`'s `Release` already destroys any non-idle connection (`internal/tenancy/tenancy.go`). A2-8 (4) now reads: "a short first page takes its total from the page, and its count leg, if one started, is cancelled and its result never read; a full first page reads one count result." |
| **A6-6** | **No work outlives the request (C4).** The handler waits for the leg before it returns, on every path. Page error: stop the leg as in A6-5 (b), wait, return the page error. Request context cancelled: an error, as today (`ctx.Err()` rule); the leg is stopped and awaited. Leg 57014 on a live request: `unknown`. Leg error other than 57014: the list's error path as today for a count error. The goroutine count after the handler returns is the same as before it ran (a test asserts it). |
| **A6-7** | **Observability and the rerun (C6), recorded, not gated.** `nava_records_list_data_filter_seconds` gains `phase="count_acquire"`, and a counter `nava_records_list_count_path_total{path="leg"\|"fallback"\|"cancelled"}`; no tenant, field or value label (A2-7, A4-5). For each S21.19 `priority=1` cell, each kit `p95.txt` adds: the leg's `count_acquire` p50/p95; the share of requests that took the fallback; the share of cancelled legs; and the CPU (median, max) of **the stack's own** Postgres container during S21.19, next to today's other-stacks probe. **Reading:** if `page` and `count` p95 each rise by about the time the overlap saves, the database is CPU-bound and only the plan fix (lever 2) helps. That is visible in the same slot. |
| **A6-8** | **Unchanged.** E2's `CountBudget` = 170 ms and its serial workers-off count (widened to the whole tx by E2-2a), A2-1, A2-2's formula, A2-6 (a), (b), (d), A2-7, A4-1, A4-2, A4-5, A5 and every response field. The count's SQL is the same text on both paths. |

## Isolation (for the Security & Multi-Tenancy Reviewer)

| # | Condition |
|---|---|
| **S1 (A4, reworded)** | Both legs bind `tenant_id = $1` from `tenancy.TenantOf(tx)`. **Each runs in an `InTenantTx` bound to the request's principal tenant**: the page in the request's transaction, the count in its own transaction on the count pool (or in the request's transaction on the fallback). Both run under RLS as `nava_app`, with no `SECURITY DEFINER` function and no owner role. |
| **A2-6 (c), reworded** | A2-4 keeps the single-value existence probe's **response** deterministic: a short first page answers `exact` from the page, whether or not a count leg started. The leg, when it started, is cancelled and its result never read, so the body, status and `total_state` don't depend on it. The **timing** now includes waiting for the cancelled leg to end: at most the cancel overshoot, the same interrupt mechanism `statement_timeout` uses and A2-8 (3a) bounded. That is a duration of a partial read over side rows in the caller's tenant, which (a) already covers. A filter padded with readable matches still runs the count, whose duration reflects hidden side rows in aggregate, as in (a). |
| **S7 (new)** | The count pool is built with `tenancy.AllocPoolConfig` (or an equivalent helper): `nava_app` only, and every connection checked for `SUPERUSER` and `BYPASSRLS` as it opens. It connects through `nava_count`. |
| **S8 (new)** | The leg's tenant equals the request transaction's tenant, and both come from the resolved principal. A test asserts `TenantOf(leg) == TenantOf(page tx)` and pins the leg's tenant to the resolved principal variable, not to `TenantOf(page tx)` read back (A6-4). |
| **S9 (new)** | **A cancel reaches only the leg it was sent for.** (1) The leg has a state machine (`not sent → in flight → ended`), guarded by one lock. `CancelRequest` is sent only in `in flight`; in `not sent` the statement is simply never sent (A6-5 (a)). (2) The leg connection is not released until `CancelRequest` has returned. (3) If a cancel was sent and the count did not end with 57014, the leg connection is **destroyed**, not `ROLLBACK`ed back into the pool (`conn.Hijack()`/close, or `Release` after an error that makes the connection non-idle). **Test**, on the pooled CI suite through PgBouncer 1.24.1: count pool width 1, a cancel forced to land after the count ends (`CountDelay` seam), then a second tenant's list on the same pool. Its count must finish `exact`/`capped`, never `unknown`, over many iterations. *Why by construction:* without (2) and (3), the handler's cancel could land on another request's leg that re-acquired the same pgx connection (same PgBouncer cancel key), giving that request `unknown`. Availability only, no rows or counts cross; a test can't prove a race absent. |
| **Tests (blocking, in the fix PR)** | Rerun A2-8 (3b), (3c) as amended by A6-4, and A4 S6 (a)–(d) **against the leg's connection**, and S6 (b), (c) once more on the fallback path. |

**No new accepted-risk row** (Security & Multi-Tenancy Reviewer). The second connection is tenant-scoped by the same `InTenantTx`; A2-6 (c)'s timing term (the cancel overshoot, plus CPU contention from a count over hidden side rows) is an aggregate duration in the caller's own tenant, which (a) already accepts; S9 (2) and (3) close the cross-client cancel. Without them the reviewer would have added a Low, availability-only row.

## Context it rests on

| Fact | Evidence | Known / inferred |
|---|---|---|
| Page and count run in series and make up most of request on `priority=1` | final-1 admin: page 156, count 181, request 370 ms p95 | Known |
| The pool is not the wait today | `acquire` 13/24 ms p50/p95 in every cell | Known |
| Page and count already read different snapshots | `InTenantTx` opens at READ COMMITTED (no isolation option, no `default_transaction_isolation`); each statement takes its own snapshot. A2-1's best-known total covers it | Known (TA finding 1) |
| One shared pool deadlocks under overlap | `pgxpool.Pool.Acquire` blocks until a connection is free or ctx ends (pgx v5.11.0, `pgxpool/pool.go:615`); nava-core's pool is `max(4, NumCPU)` wide | Mechanism known; whether the kit host hits it is inferred (TA finding 2) |
| Context cancel closes the connection | pgconn's default `DeadlineContextWatcherHandler` (`pgconn/config.go:472`, v5.11.0); the repo doesn't override it | Known (TA finding 3) |
| Overlap gain on final-1 admin `priority=1` | max(156, 24 + 181) ≈ 205 ms against 370 ms | **Inferred**: holds only if Postgres has idle cores; A6-7 measures it |
| A late cancel can reach another request's leg | Through the pgx pool if the leg's connection is released and re-acquired before the cancel lands (same PgBouncer cancel key); possibly one layer down if a PgBouncer server link is reused first | Known for pgx (Security review); inferred for PgBouncer. Closed by construction (S9 (2), (3)); S9's test exercises it |

## Consequences

- **Code (the fix PR from TICK-1099, Principal Software Engineer):** `internal/records/store/list.go` (`List`, `countInto`: the leg, A6-5's stop, A6-6's wait), `internal/server/records_list.go` (pass the count pool and the principal tenant), `cmd/nava-core` (the count pool and its DSN checks), `deploy/compose/pgbouncer/pgbouncer.ini` and CI's `scripts/ci/pgbouncer/pooled.ini` (`nava_count`), `deploy/compose/connbudget_test.go`, `docs/budgets.md`, the A6-7 metric and kit lines (`kit.mjs` and the `.bru` file together). TDD on real PostgreSQL through PgBouncer: wall time ≈ max(page, count) with the `CountDelay` seam; C1's test (count pool width 1, 2 concurrent lists: both complete, one takes the fallback); the isolation tests above; 57014 → `unknown`; request cancel stops both statements.
- **Merge order:** this amendment is accepted before the fix PR merges. Both go into `TICK-1159/s21c-e2`; QA's smoke run and two scored runs follow in the held slot.
- **Handbook:** the A2 count-budget page and the connection-budget page change subject (Technical Lead).
- **Short first pages** pay a count leg start, and a cancel round trip (one extra short-lived connection to PgBouncer) when the count was already in flight. A6-7 records the share.

## Invariant check (incomplete: no project invariants)

| Invariant | Effect |
|---|---|
| I1 tenant wall | Holds: S1, S7, S8, S9 and the rerun of A2-8 (3b), (3c) and S6 on the leg. |
| I5 one authorization layer | Holds. The leg runs the same `CountWhere` under the same RLS. |
| I8 configuration over code | No new tenant setting. `countMaxConns` is a constant matched to the PgBouncer entry, like the allocator's. |
| I2–I4, I6, I7, I9 | Not touched. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R-A6-1 | The overlap gains nothing if Postgres is CPU-bound at the kit's concurrency: twice the active backends. | Technical Lead | A6-7 on the rerun: `page` and `count` p95 each rise by about the saving. Then lever 2 is the only fix, and the overlap may be reverted by the Technical Lead without a new amendment (the serial path is A6-3's fallback). |
| R-A6-2 | Short first pages cost a wasted leg start, sometimes a cancel connection, and a re-dial when the cancel arrived after the count had finished (S9 (3)). | Technical Lead | The cancelled share from A6-7 above 50% of filtered lists in production, or PgBouncer client connections near `max_client_conn`. |
| R-A6-3 | Nine connections of headroom remain at R = 1; each extra replica now needs 32 more server connections, not 24. | Postgres & Data Modeling Specialist | A second nava-core replica (as today's `docs/budgets.md` rule). |
| R13, R14 | Unchanged. | Technical Lead | As in A2 and E2. |

## Rejected options

| Option | Why |
|---|---|
| Leg on the same pool as the page | Hold-and-wait deadlock at the kit's own concurrency (TA finding 2). |
| Export the page's snapshot and import it in the leg (`pg_export_snapshot`, REPEATABLE READ) | Keeps nothing: today's page and count already read different snapshots at READ COMMITTED. One more round trip for no guarantee. |
| Stop the short-page leg by cancelling its context | Closes and re-dials a pooled connection, through PgBouncer auth, on every short first page (TA finding 3). |
| Let the short-page leg run to its end and discard it | The request would wait up to 170 ms for a count it doesn't use, or the work would outlive the request (C4). |
| Raise `CountBudget` or the cell's limit | A budget can't remove a serial sum; the evidence shows the time is page + count. |
| Only the plan fix (lever 2), no overlap | The Technical Lead's call: measuring both in one slot costs no more, and A6-7 shows whether the overlap helped. If lever 2 alone suffices, R-A6-1's revert is open. |

**Dissent:** none recorded.

## Competitive Gate (ADR-008)

**Result:** PASS.
1. **Axis moved:** X3 (speed). A filtered list's latency moves from page + count toward the larger of the two.
2. **Pain point:** reduces CP-FW-01 ("slow loading at high ticket volume").
3. **Measured by:** A6-7 on TICK-1099's rerun.
4. **Parity:** I1–I9 unchanged.
