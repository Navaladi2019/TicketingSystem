---
type: plan
id: PLAN-011-A7
title: Implementing ADR-010 amendment A7 (a `fields` allow-list on write policies; the requester stops choosing assignee, team and priority)
adr: "[[ADR-010-A7-write-field-allow-list]] (ACCEPTED 2026-12-12, TICK-1546; docs PR #1290)"
issue: TICK-1549 (plan), TICK-1546 (bug and design record)
status: APPROVED (Solution Architect PLAN VERDICT on TICK-1549, 2026-12-12, two notes folded in)
date: 2026-12-12
owner: Technical Lead
---

# PLAN-011-A7: ADR-010 amendment A7

ADR-010's plan is PLAN-011, so this amendment's plan is PLAN-011-A7.

## Summary

**What ships:** the bug fix for TICK-1546 as three tasks under the bug, each one PR into `main`. The backend task makes a write rule carry `fields` and gives the requester only `short_description` and `description`; the frontend task makes every create form honour `/capabilities.writable`; the handbook task closes it.

| Id | Issue | Role / owner | Outcome |
|---|---|---|---|
| T-A7-1 | TICK-1550 | `core-dev`, Principal Software Engineer | A7-1 to A7-8: `fields` in `authz`, the check at the existing `CanWrite` call sites, the publish check and CHECK migration, `/capabilities`, the default ACL, the reconcile upgrade; ADR tests 1-6 incl. S1-S3, TA-1, TA-4, Reopen/Cancel unchanged |
| T-A7-2 | TICK-1551 | `frontend-dev` | A7-9: console raise and portal tests, the widget raise element reads `/capabilities`, access screens round-trip `fields` |
| T-A7-3 | TICK-1552 | Technical Lead | Handbook pages; build clean |

**Order:** PR #1290 merged → TICK-1550 and TICK-1551 in parallel → TICK-1552. TICK-1546 closes when all three are merged.

**The one risk that matters most: the check's placement (A7-3).** The field check must run in `CanWrite`, after the mask check and before `checkCreate`, the group and unique lookups and reference resolution, using the caller's map from before `ApplyDefaults`. Put later, it reopens the in-tenant `assignment_group` existence oracle (Security Q1); fed `after`, it refuses every requester create (TA-4). S1, S2, S3 and TA-4 are acceptance criteria of TICK-1550, and the Security & Multi-Tenancy Reviewer reviews that PR.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-11A7-1** | **Three tasks, no story.** This is a bug fix with no new slice for the human to try beyond "the requester's form has two fields"; the tasks sit under the bug TICK-1546, which closes when they merge (as PLAN-011-A5 did under TICK-1244). The backend is one task: the coverage rule, the placement, `/capabilities`, the default ACL and the reconcile share the policy type and the test fixtures; splitting by layer gives PRs that cannot be tested apart. |
| **D-11A7-2** | **Backend owner is the Principal Software Engineer (`core-dev`).** `internal/authz` and `CanWrite` are the core authorization layer (I5), as for ADR-010-A6's `transition` op (PLAN-008-A2). Reviewers: Technical Lead (code, `change-review`), Security & Multi-Tenancy Reviewer (S1-S3, placement, reconcile ownership), Postgres & Data Modeling Specialist (CHECK migration, the audit join in A7-8). |
| **D-11A7-3** | **Isolation and ordering tests are not cut or split off.** S1 (403 before 422), S2 (never 422 on another requester's incident), S3 (cross-tenant group id gives the same 422 as a random UUID; cross-tenant PATCH 404) and the TA-1 regression guard ship in TICK-1550's PR. TICK-1550 is not done without them. |
| **D-11A7-4** | **Reconcile idempotency is an acceptance criterion:** second run, `acltest`-published, admin-published and `ConflictError` all count `Unchanged`; the run exits 0. |
| **D-11A7-5** | **ADR-007-A2 Reopen and Cancel** get an explicit unchanged-behaviour test in TICK-1550 (A7-7 says transitions never pass the field check). TICK-1550 also tests that an onboarding publish (`PublishIfNone`) with an invalid `fields` list is refused, not only the route (Solution Architect note). |
| **D-11A7-6** | **TICK-1551 runs in parallel with TICK-1550, not after it.** A7-6 adds no response key: `/capabilities.writable` keeps its shape, so the forms are built and unit-tested against it now. The console and portal raise already filter by `writable` (`console/src/shared/raise/SchemaForm.tsx:47`); only the widget (`widget/src/v2/raise.ts`) ignores it. If TICK-1551 merges first, nothing changes for users until TICK-1550 lands. Its one live assertion (the seeded requester's widget form shows two fields) is added once TICK-1550 is merged and does not hold its PR. Contract written in TICK-1551. |
| **D-11A7-7** | **The ACL change classifier.** A7-9's rule (adding or shrinking `fields` = narrowing; removing or growing = widening) applies to the console access screen's mock in TICK-1551. The server classifier (`access:evaluate`, ADR-012-A1) is not on `main`; whoever builds it carries this rule. Owner of passing it on: Technical Lead, when that task is planned. |
| **D-11A7-8** | **Handbook is its own last task (TICK-1552, Technical Lead)**, as the plan issue asks, because two PRs change handbook subjects (core ACL, onboarding, capabilities, widget). It depends on both. |
| **D-11A7-9** | **No grooming meeting, no CPU slot, no design spike.** A7 went through RFC, a critique round from the Technical Architect and Security, and one revision; its test list is line by line. The readiness check of the three task bodies is folded in (paths, routes and line anchors verified on `main` at the time of writing). |
| **D-11A7-10** | **Overlap check.** No open PR changes `internal/authz`, `internal/records/pipeline`, `internal/onboard`, `cmd/nava-onboard`, `internal/server/capabilities.go`, `console/src/shared/raise`, `console/src/portal`, `console/src/drafts/access` or `widget/src/v2` (checked against open PRs #1283, #1289, #1291 on 2026-12-12). S51 (PR #1283, story → main) is in `widget/**` but its diff does not touch `widget/src/v2/raise.ts`; whichever lands second merges `main`. |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-010-A7<br/>ACCEPTED, PR #1290]
    T1[TICK-1550 core-dev<br/>fields + check + caps + default ACL + reconcile]
    T2[TICK-1551 frontend-dev<br/>forms honour writable; access screens]
    T3[TICK-1552 Technical Lead<br/>Handbook update]
    B[TICK-1546 bug closes]
    ADR --> T1
    ADR --> T2
    T1 --> T3
    T2 --> T3
    T3 --> B
```

Critical path: PR #1290 → TICK-1550 → TICK-1552.

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section A7
    TICK-1550 backend           :a, 2026-12-13, 2d
    TICK-1551 forms             :b, 2026-12-13, 1d
    TICK-1552 handbook          :c, after a, 1d
```

Dates are guesses: they assume PR #1290 merges and the plan is approved by 2026-12-13 and each PR passes review in one round.

## Estimates

| Task | Range | Assumption |
|---|---|---|
| TICK-1550 | 1.5-2.5 agent-days (two runs) | `plan()` already enumerates every write policy per row, so union coverage is one extra pass; the reconcile reuses the existing publish-when-none transaction |
| TICK-1551 | 0.5-1 agent-day | the console and portal already filter; the widget change is one fetch and a filter |
| TICK-1552 | 0.5 agent-day | five pages, no new diagrams |

## The cut

Nothing in A7 is cut. Out of scope by the ADR: TA-7's `/capabilities` tightening and the `published_by_system` column (AR-TICK-1546-02); repair of existing incidents (AR-TICK-1546-01); separate create and update `writable` lists.

## Invariants check

Against ADR-001 I1-I9 (the project description does not list the eight invariants, as the ADR notes):

- **I1 (tenant wall):** S3 in `internal/tenancy/isolation/`; the check runs before any lookup, so a foreign id discloses nothing.
- **I5 (one authorization layer):** the check lives in `CanWrite` beside the row check; `fields` stays out of `CompileRead` (byte-identical test).
- **I8 (configuration over code):** the limit is ACL data; the reconcile touches only onboarding-owned versions.
- **Idempotency:** reconcile re-run is `Unchanged`; PATCH replay with the same key writes once.

## Linked PRs

- #1290 (ADR-010-A7 docs), open; merged by the Solution Architect's wakeup.
- This plan's docs PR (labelled on TICK-1549).
