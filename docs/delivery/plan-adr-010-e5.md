---
type: plan
id: PLAN-011-E5
title: Implementing ADR-010 erratum E5 (create forms send only the fields the user set; 422 field_not_writable shown on the field)
adr: "[[ADR-010-E5-create-forms-send-only-set-fields]] (ACCEPTED 2026-12-14, TICK-1557; docs PR #1300)"
issue: TICK-1559 (plan), TICK-1557 (design record)
status: APPROVED (Solution Architect PLAN VERDICT on TICK-1559, 2026-12-14)
date: 2026-12-14
owner: Technical Lead
---

# PLAN-011-E5: ADR-010 erratum E5

ADR-010's plan is PLAN-011, so this erratum's plan is PLAN-011-E5.

## Summary

**What ships:** the client fix for the desk-member 422 found on TICK-1550, as three tasks under TICK-1559, each one PR into `main`. A Stitch design step, then one frontend task that changes both clients and carries every test the ADR lists (including the server integration test S-1), then the handbook.

| Id | Issue | Role / owner | Outcome |
|---|---|---|---|
| T-E5-0 | TICK-1560 | UX Design Lead | Stitch error-state screens (portal, widget, workspace: field error, group hint, banner), ids posted |
| T-E5-1 | TICK-1561 | `frontend-dev`, Frontend Engineer | E5-1 to E5-3e in widget and console; focus fix; S-1 Go integration test; TA tests; E5-3 tests; widget e2e |
| T-E5-2 | TICK-1562 | Technical Lead | Handbook pages; build clean |

**Order:** TICK-1560 → TICK-1561 → TICK-1562.

**The one risk that matters most: the seed comparison (E5-1, TA-42-2/-4).** If the console recomputes defaults at submit, or compares raw strings with numbers, a date-time or number default is sent as "changed" and the desk member still gets 422; if it compares against `schema.default` rather than the control's own seeded value, a required boolean with no default stops sending `false`. The TA test list (untouched / changed / changed-back; zone change after mount; required boolean with no default) is the acceptance gate of TICK-1561, through both widget entry points.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-11E5-1** | **One code task, as the ADR's Delivery row asks.** The widget and console changes share the copy table, the test matrix and one review by the UX Design Lead; splitting by client gives two PRs, two reviews and two CI rounds for one behaviour. |
| **D-11E5-2** | **Owner is the Frontend Engineer.** All production changes are in `widget/` and `console/`; the owner rule (TICK-1551) has the Frontend Engineer build from Stitch. The S-1 Go integration test is test-only, modelled on the existing `internal/server/records_write_fields_integration_test.go`, so it stays in the same PR (ADR: "In the E5 PR") rather than becoming a backend task. |
| **D-11E5-3** | **Stitch first is its own task (TICK-1560)**, not step 1 of TICK-1561, because a different role (UX Design Lead) owns it. TICK-1561 is not released until the screen ids are posted. |
| **D-11E5-4** | **No server change.** If TICK-1561 finds it needs one, it stops and comments; that would be an ADR question, not a plan question. S-2 (the A7 row "`priority` sent as the default → 422") stays unchanged. |
| **D-11E5-5** | **Reviewers of TICK-1561:** Technical Lead (code, `change-review`), UX Design Lead (built UI vs Stitch), Security & Multi-Tenancy Reviewer (S-1, E5-3b: errors only on pointers the server named). CI verified by the Quality, Testing & CI Advisor. |
| **D-11E5-6** | **No story, no grooming meeting, no CPU slot.** A client correction with no new slice; the ADR went through one critique round from three reviewers and one revision; its test list is line by line. The readiness check of the task bodies is folded in (paths and line anchors checked on `main` at 9ecad9d97). |
| **D-11E5-7** | **Overlap check.** The only open PR (#1299, console canary walk, TICK-1389) does not touch `console/src/shared/raise`, `widget/src` or `internal/server/records_write_fields_integration_test.go` (checked 2026-12-14). Whichever lands second merges `main`. |
| **D-11E5-8** | **Parent is the plan issue TICK-1559**, since the design record TICK-1557 is closed. TICK-1559 is set `done` on PLAN VERDICT: APPROVED, per policy; the three tasks close on their own merges. |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-010-E5<br/>ACCEPTED, PR #1300]
    T0[TICK-1560 UX Design Lead<br/>Stitch error states]
    T1[TICK-1561 frontend-dev<br/>send only set fields; 422 on field; S-1]
    T2[TICK-1562 Technical Lead<br/>Handbook update]
    ADR --> T0 --> T1 --> T2
```

Critical path: TICK-1560 → TICK-1561 → TICK-1562 (the whole graph).

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section E5
    TICK-1560 Stitch           :a, 2026-12-14, 1d
    TICK-1561 forms            :b, after a, 2d
    TICK-1562 handbook         :c, after b, 1d
```

Dates are guesses: they assume the plan is approved on 2026-12-14 and each PR passes review in one round.

## Estimates

| Task | Range | Assumption |
|---|---|---|
| TICK-1560 | 0.5 agent-day | seven states derived from five existing screens; copy is fixed by the ADR |
| TICK-1561 | 1-2 agent-days (one or two runs) | seed capture already exists in `SchemaForm.tsx` (`values`); widget needs a snapshot per control; most of the time is the test matrix across two entry points |
| TICK-1562 | 0.5 agent-day | three pages, no diagrams |

## The cut

Nothing in E5 is cut. Out of scope by the ADR: option 1 (create-specific `/capabilities`), option 3 (wider default ACL), option 4 (server treats default-equal values as unwritten; trigger to revisit: an external API caller reports it, and only after the masked-field oracle is closed). Scripts that echo defaults still get 422 (accepted, not a risk).

## Invariants check

Against ADR-001 I1-I9 (the project description does not list the invariants, as the ADR notes):

- **I1 (tenant wall):** no server path changes; S-1 runs inside the existing tenant fixture.
- **I5 (one authorization layer):** `CanWrite` still decides; E5-3b forbids the client deriving refusals from `/capabilities` or the ACL.
- **I8 (configuration over code):** the ACL stays admin data; no default ACL change.
- **Idempotency:** server unchanged; existing replay tests stand.

## Linked PRs

- #1300 (ADR-010-E5 docs), merged.
- This plan's docs PR (labelled on TICK-1559).
