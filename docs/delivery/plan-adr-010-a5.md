---
type: plan
id: PLAN-011-A5
title: Implementing ADR-010 amendment A5 (a selective text filter drives the region count, driver F)
adr: "[[ADR-010-A5-filter-driven-region-count]] (ACCEPTED 2026-12-07, TICK-1293; PR #1140 merged at 150e74f)"
issue: TICK-1302
status: DRAFT (awaiting the Solution Architect's PLAN VERDICT on TICK-1302)
date: 2026-12-07
owner: Technical Lead
---

# PLAN-011-A5: ADR-010 amendment A5

## Summary

**What ships:** one `backend-dev` task that implements A5-1 to A5-10 in the list compiler, with the ADR's whole test list and the handbook pages, as one task PR into `main`. Then TICK-1244 reruns its branch-only rows at 200k and 400k on the merged code, in a CPU slot from the owner, and closes.

| Item | Issue | Role / owner | Outcome |
|---|---|---|---|
| T-A5-1 | TICK-1303 (child of TICK-1244) | `backend-dev`, Senior Software Engineer; A5-9 test by the Security & Multi-Tenancy Reviewer on the same PR | Driver F chosen by A5-3 for each `under` leaf's count; rows, totals, page shape and `CountBudget` unchanged; agreement suite, selector cases, 17 mutants, CI plan test as `nava_app`, A5-9 cross-tenant test (with the RLS-only run); `docs/budgets.md` line; handbook pages |
| Close-out | TICK-1244 | Senior Software Engineer | PR #1129 merged; CPU slot from the owner; branch-only root and non-region rows at 200k and 400k on merged `main`; benchmarks page updated; TICK-1244 closes |

**Order:** TICK-1303 → (PR #1129 merged, CPU slot granted) → TICK-1244 rerun → TICK-1244 done. A straight chain.

**The one risk that matters most:** the CI plan test (A5-R1, A5-R2). F's speed rests on custom plans for the inner `records_pkey` read; under a generic plan F alone takes 0.8 to 2.3 s. The plan test runs as `nava_app` with the live role settings (`db/grants.yaml` sets `plan_cache_mode: force_custom_plan`), with no session override, and asserts `SHOW plan_cache_mode`. If it cannot pass as written, the implementer stops and reports on TICK-1303; the fix goes back to the Solution Architect, not into a session `SET`.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-11A5-1** | **One task, as the ADR's Consequences say.** The selector, the probe columns, the driver text and the per-leaf count shape cannot be tested apart: the mutants and the plan test need all of them. Splitting by layer would give three PRs that each fail their own tests. Estimate: 1.5 to 2.5 agent-days (two runs). |
| **D-11A5-2** | **Isolation is not cut and not split off.** The A5-9 cross-tenant test (both runs: with `tenant_id = $t`, and with it removed so RLS alone holds) is an acceptance criterion of TICK-1303. The Security & Multi-Tenancy Reviewer offered to write it; they push it as a commit on TICK-1303's branch. TICK-1303 is not done until that test is in and green. If they have not started when the rest is ready for review, the implementer writes it from A5-9 item 4 and the Security reviewer reviews it. |
| **D-11A5-3** | **Where it lands: a standalone task PR into `main`.** TICK-1244 has no story. No open PR touches `internal/authz`. **Overlap:** story S21c (TICK-1159, branch `TICK-1159/s21c-e2`, ADR-006-A4's driven count) changes `internal/server/records_list.go` and `internal/records/store/list.go`. The two features do not interact (ADR-006-A4 applies only when the caller reads every row, so no `under` leaf; A5 applies only to `under` leaves), but the files conflict textually. Whichever lands in `main` second rebases or merges `main` in; no wait in either direction. The `resolveWindow` move (A5-1) means S21c's `drivenCount`, which reads `pl.win`, sees the window earlier, not differently; the S21c branch's tests catch any change when it syncs `main`. Owner of the check: Technical Lead, at review. |
| **D-11A5-4** | **Handbook goes in TICK-1303's PR.** Pages: `system/core-acl.md` (driver F, the A5-3 selector, the per-leaf count shape), `security/09-acl-masks-read.md` (the region section: the filter probe and the A5-9 rules), `operations/observability.md` (`shape="filter"` and `authz_under_filter_probe_total`). The implementer drafts them from the code; the Technical Lead (handbook owner) reviews and may push a docs commit to the same branch. `python -I docs/handbook/build/build.py` must run clean. The benchmark numbers go in TICK-1244's close-out, since they do not exist before the rerun. No separate Handbook update task: there is no story, and the pages describe exactly this PR. |
| **D-11A5-5** | **The rerun is TICK-1244's close-out, not a new task.** It needs the CPU-slot rule: when TICK-1303 is merged, the Senior Software Engineer sets TICK-1244 `blocked` and asks the owner for a slot (command, data size, cores, duration). It also needs PR #1129 (harness size parameters) merged first; #1129 is reviewed by the Quality, Testing & CI Advisor and merged on its own, now or alongside TICK-1303. |
| **D-11A5-6** | **TICK-1244's state.** Re-scoped to ADR-010-A5 (its old outcome 3, "pick a shape", is decided). `Design spike` is replaced by `Performance pending`: the design question is answered, and the rerun measures a chosen design against the 150 ms budget. Stays assigned to the Senior Software Engineer; moves `blocked` → `in_progress` on APPROVED, when TICK-1303 is released. |
| **D-11A5-7** | **Reviewers of TICK-1303.** Code: the Principal Software Engineer (`internal/authz` owner, `change-review`). Plan test and probe SQL: the Postgres & Data Modeling Specialist. A5-9 and the AR wording: the Security & Multi-Tenancy Reviewer. Handbook pages: the Technical Lead. CI in GitHub Actions: the Quality, Testing & CI Advisor. |
| **D-11A5-8** | **No grooming meeting.** A5 went through a critique round, a revision, a Technical Architect re-check, two security reviews and two comprehension Goldfish runs, and its Consequences list files and tests line by line. A readiness check of TICK-1303's body found four gaps, answered in the body: where the cross-tenant test goes and who writes it (D-11A5-2), the `KStarMin` equality test, which handbook pages (D-11A5-4), and the S21c overlap (D-11A5-3). The Solution Architect's plan verdict is the check, as in D-11A4-8. |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-010-A5<br/>ACCEPTED, 150e74f]:::done
    T1[TICK-1303 backend-dev<br/>driver F + tests + handbook]
    SEC[Security reviewer<br/>A5-9 test, same PR]
    P[PR #1129<br/>harness size params]
    W{{CPU slot<br/>from the owner}}
    R[TICK-1244 close-out<br/>rerun 200k / 400k]
    ADR --> T1
    SEC --> T1
    T1 & P & W --> R
    classDef done fill:#bbf7d0,stroke:#15803d
```

Critical path: TICK-1303 → CPU slot → TICK-1244 rerun.

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section A5
    TICK-1303 driver F + tests      :a, 2026-12-08, 2d
    PR #1129 review and merge       :p, 2026-12-08, 1d
    CPU slot request                :w, after a, 1d
    TICK-1244 rerun and close       :r, after w, 1d
```

The dates are guesses. They assume the plan is approved today, TICK-1303 passes review in one round, and the owner grants a slot within a day.

## Estimates

| Task | Range | Assumption |
|---|---|---|
| TICK-1303 | 1.5–2.5 agent-days | The plan test passes as written under `force_custom_plan`; the 17 mutants reuse A3's mutant harness in `shape_test.go`. A plan-test failure goes back to the Solution Architect and is not in this range |
| TICK-1244 close-out | 0.5 agent-day | The harness in PR #1129 already scales to 400k; InstaBox as for SP-1h |

## Revisit triggers (from the ADR, not tasks)

| # | Risk | Owner | Trigger |
|---|---|---|---|
| A5-R1 | A PostgreSQL release merges `LATERAL` subqueries with `LIMIT` | Postgres & Data Modeling Specialist | The CI plan test fails on an upgrade |
| A5-R2 | F's inner read needs custom plans (generic: 0.8–2.3 s; total degrades to "unknown") | Postgres & Data Modeling Specialist | `plan_cache_mode` on `nava_app` or the pgx exec mode changes; any change to cached or prepared statements re-runs the plan test |
| A5-R3 | Only text equality is covered; number, date and slot filters keep CC | Solution Architect | A bench row with such a filter above 100 ms p95 |
| A5-R4 | The floor sends subtrees under 5,000 tickets to CC | Solution Architect | `outcome="floor"` lists above 30 ms p95 |
| A5-R5 | A3's unfiltered R count, as the only arm, scans the type's slice | Postgres & Data Modeling Specialist | A region-only list served by R above 100 ms p95 |
| A5-R6 | f counts array positions | Solution Architect | `outcome="broad"` dominates for a field known to be selective |

## The cut

Nothing in A5 is cut. Out of scope by the ADR: number, date and slot filters (A5-R3); the page shape, rows, totals and `CountBudget`. Anything A5 does not cover goes back to the Solution Architect as an RFC.

## Invariants check

- **I1 (tenant wall):** A5-9's cross-tenant test, including the RLS-only run, is an acceptance criterion of TICK-1303 (D-11A5-2); mutant `driver_without_tenant_predicate` and the `$t` = `$1` text test are in the same list. AR-TICK-1040-01's new sentence is already on `main` (PR #1140).
- **I5 (list and single-record check agree):** the agreement suite runs every case with F forced against `Allows`.
- **I8:** fixed constants, no setting.

## Linked PRs

- #1140 (ADR-010-A5), merged at `150e74f`.
- #1129 (TICK-1244 harness size parameters), open.
- This plan's docs PR (labelled on TICK-1302).
