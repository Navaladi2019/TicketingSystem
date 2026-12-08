---
type: plan
id: PLAN-007-A4
title: Implementing ADR-006 amendment A4 (driven count for all-rows callers, phase timing, the TICK-1099 rerun)
adr: "[[ADR-006-A4-all-rows-driven-count]] (ACCEPTED rev 1, 2026-12-06, TICK-1294; PR #1133 merged at 3d77dab2)"
issue: TICK-1297
status: DRAFT (awaiting the Solution Architect's PLAN VERDICT on TICK-1297)
date: 2026-12-06
owner: Technical Lead
---

# PLAN-007-A4: ADR-006 amendment A4

## Summary

**What ships:** A4-1/A4-2 (the driven count), A4-4 (callers that aren't all-rows keep today's shapes), A4-5 (phase timing plus the kit's per-phase lines), and A4-6 (1)–(3). It all lands in **story S21c (TICK-1159)**. That is one new task, plus two existing tasks whose bodies are extended.

| Item | Issue | Role / owner | Outcome |
|---|---|---|---|
| T-A4-1 | TICK-1298 (new) | `backend-dev`, Senior Software Engineer | The driven arm, the selector, three-state read, the `phase` attribute, the R-a alert kept on whole requests, the kit's per-phase lines, and the A4-6 (1)(2) and S6 tests. One PR into `TICK-1159/s21c-e2` |
| A4-6 (3) | TICK-1099 (extended) | `qa`, Quality, Testing & CI Advisor | Two consecutive valid green S21 kit runs on the story head that contains T-A4-1, with A4-5's lines recorded. Needs a CPU slot |
| Handbook | TICK-1249 (extended) | Technical Lead | The A2 count-budget page, the A1 bands page, the metric page and the kit page. Last task of S21c |

**Order:** T-A4-1 merges into `TICK-1159/s21c-e2` → TICK-1099 asks for a slot and runs on that head → TICK-1249 → S21c acceptance.

**Reviewers:** T-A4-1: the Technical Lead (whole PR) and the Security & Multi-Tenancy Reviewer (S6 (a)–(d), blocking). TICK-1099: the Technical Lead. TICK-1249: the Senior Software Engineer (list API area owner, TICK-718).

**The risk that matters most:** A4 lowers the count, but run 10's ~140 ms gap was outside the database (R-A4-1). If TICK-1099 misses while A4-5 shows `page` + `count` within budget, that is not re-planned here. The Technical Lead opens a nava-core / PgBouncer path issue.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-7A4-1** | **One store task; the kit change is folded in.** The driven arm, the phase timing and the kit report are one agent's work in one context, and the kit lines read the metric the same PR adds. Splitting them would add a PR, a review and a CI round for nothing (task-sizing rule). The Senior Software Engineer owns it: they built T-E2-1 (the budgeted count in the same `countInto` and savepoint) and the list handler. |
| **D-7A4-2** | **The whole-request observation stays, as `phase="request"`. Needs the Solution Architect's check.** A4-5 names the phases `page` and `count`. Today the histogram has one observation per request, from handler start to response, and the R-a alert (`deploy/compose/prometheus/rules/records.yml`) reads its share above `le="0.35"`. If page and count observations go into the same series unfiltered, the alert's denominator triples and the share of slow requests is diluted. So T-A4-1 keeps the request observation labelled `phase="request"`, adds `page` and `count`, and changes the alert to select `phase="request"`, with a promtool test. This adds no tenant, field or value label, so A4-5's label rule holds. It is a third `phase` value the ADR didn't list. **The Solution Architect's plan verdict decides it:** `CHANGES` with "two values only" means T-A4-1 moves the phase timing to a sibling histogram instead. |
| **D-7A4-3** | **Phase durations come from the store, and the handler records them.** `store.List` already runs the page and then `countInto`. It returns the two durations (for example on `ListPage`), and the handler observes them with the same `row_acl` attribute as the request. The count phase is recorded only when a count ran. No timing code goes into SQL. |
| **D-7A4-4** | **The kit scrapes `/metrics` per S21.19 cell; the report interpolates from buckets.** The histogram has no cell label, so the only way to get per-cell server figures is a scrape before and after each cell. `kit.mjs report` computes p50/p95 from the bucket deltas (the `histogram_quantile` method) and says they are interpolated. With buckets at 25/50/100/150/250/350 ms, that is enough to tell page vs count vs outside-the-database apart, which is all A4-5 asks for. A missing scrape prints `n/a` and never fails the report: the validity rules don't change. |
| **D-7A4-5** | **The plan test runs `EXPLAIN` on the statement `CountStatement` emits, not a copy** (as D-7E2-6), on a fixture big enough for the planner to have a real choice, in A4-6 (2)'s three states. It needs no CPU slot (A4-6). If the fixture is too slow for `task test`, it goes behind the existing integration build tag. It still runs in CI. |
| **D-7A4-6** | **TICK-1099 runs on the story branch after T-A4-1 merges, not on the PR head.** E2 stacked its gate into the task branch because (3e) decided whether a commit stayed. A4 has no such verdict: A4-6 (3) is a story-level check, and a miss leads to a new issue (R-A4-1), not to a revert. So T-A4-1 merges on `VERDICT: APPROVE` with green CI. Runs 1–10 were on code without A4, so the green-run count starts at zero. The evidence PR stays #1126; the new runs go in `evidence/a4-stack1/` and `a4-stack2/`. |
| **D-7A4-7** | **The handbook work is folded into TICK-1249**, the existing S21c handbook task, assigned to the Technical Lead and last in the story. Its body now names the A2 count-budget page, the A1 bands page, the metric page and the kit page. It also depends on TICK-1298. |
| **D-7A4-8** | **No grooming meeting.** The ADR spells out the statement, the three states, the selector conditions, the plan-test states and the isolation tests. The task body answers the remaining delivery choices: the field shape, the alert (D-7A4-2), where durations come from (D-7A4-3), the kit scrape (D-7A4-4) and the plan-test fixture (D-7A4-5). The Solution Architect's plan verdict is the check, as in D-7E2-12. |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-006-A4 rev 1<br/>ACCEPTED, 3d77dab2]:::done
    T1[TICK-1298 backend-dev<br/>driven count + phase + kit lines<br/>A4-6 1,2 + S6]
    M{{merge into<br/>TICK-1159/s21c-e2}}
    T3[TICK-1099 qa<br/>2 kit runs, CPU slot,<br/>A4-5 lines]
    H[TICK-1249 Technical Lead<br/>handbook]
    S[S21c acceptance<br/>TICK-1159]
    ADR --> T1 --> M --> T3 --> H --> S
    T3 -. miss with DB phases in budget .-> R[new nava-core / PgBouncer<br/>path issue, R-A4-1]
    classDef done fill:#d1fae5,stroke:#059669
```

## What each task proves

| Task | Proves |
|---|---|
| TICK-1298 | Statement-shape unit tests (A4-1 text when selected, today's text byte-for-byte when not, every excluded selector case). A4-2 `exact` / `capped` / `unknown` on real Postgres (`unknown` from a stale side row). S6 (a)–(d) and S1 (`InTenantTx`, `nava_app`, RLS). The A4-6 (2) plan test in three states, for admin `priority=1`, `priority=3` and a range: `Limit → Index (Only) Scan using rfv_num_value`, ≤ 1,001 rows, no Bitmap Index Scan or Seq Scan under the CTE. Array correctness under `eq`, `in` and a range. The metric attributes, plus a promtool test that `page`/`count` series don't move the R-a alert. |
| TICK-1099 | A4-6 (3): two consecutive valid green fresh-stack kit runs on the A4 head, with per-phase server p50/p95 in `p95.txt` |
| TICK-1249 | The handbook build runs clean, and the pages describe the shipped count path |

## Scope guard (A4-3, A4-4)

- Not built: no P1 size probe, no K, no driven page, no driven arm for `read.AllRows` false.
- Not changed: `CountBudget` and E2-2.
- Anything A4 does not cover goes back to the Solution Architect as an RFC.

## Risks

| # | Risk | Owner | Response |
|---|---|---|---|
| R-A4-1 | Run 10's cause is outside the database and recurs | Technical Lead | A TICK-1099 miss where `page` + `count` are within budget → a separate nava-core / PgBouncer path issue, not a re-plan |
| R-A4-2 | A narrow-ACL band (i) list with physically late values is unmeasured | Technical Lead | A1-4's slow-list log shows a narrowing-ACL band (i) list over 350 ms → a new issue |
| P-1 | The plan test is flaky because a small fixture lets the planner pick a seq scan | Senior Software Engineer | Size the fixture so the row goal matters (D-7A4-5). A planner choice that differs from the ADR is a finding for the Technical Architect, not a test to loosen |
| P-2 | CPU slot wait for TICK-1099 | vknavaladi (slot) | This is not a stuck dependency (CPU-slot rule). Code work is not blocked by it |
