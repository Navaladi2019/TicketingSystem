---
type: plan
id: PLAN-014-A2
title: Implementing ADR-013 amendment A2 (the "No group" queue)
adr: "[[ADR-013-A2-no-group-queue]] (ACCEPTED 2026-12-11, TICK-1529; PR #1263 merged at f6c2c76d1)"
issue: TICK-1529
status: APPROVED (PLAN VERDICT by the Solution Architect, TICK-1529, 2026-12-11)
date: 2026-12-11
owner: Technical Lead
---

# PLAN-014-A2: ADR-013 amendment A2

## Summary

**What ships:** A2-1 to A2-5 as one new story, **S76 (TICK-1530)**, with three tasks. Nothing from the amendment is cut.

| Task | Rules | Owner | Depends on |
|---|---|---|---|
| **P14A2-01** (TICK-1531) API: `[empty]` filter, `GET /groups`, fail fast on a removed group | A2-2, A2-3 (API), A2-5 | Senior Software Engineer (`backend-dev`) | none; starts on approval |
| **P14A2-02** (TICK-1532) Console: No group tab, admin's group picker, S76 kit | A2-1, A2-3 (picker) | Frontend Engineer (`frontend-dev`) | TICK-1531, S48 (TICK-1371), TICK-1528 |
| **P14A2-03** (TICK-1533) Handbook and operator guide | A2-4 | Technical Lead | TICK-1531, TICK-1532 |

**Critical path:** S48 accepted → TICK-1528 → TICK-1532 → TICK-1533. The API is off it.

**Main risk:** the console wait. S48 is still in acceptance, and TICK-1528 must follow it, because A2-3's picker makes the check before saving that TICK-1528 builds. The API can't hold the story up.

**Second risk:** the query plan when the view is sorted by `state`, which the spike didn't run. Test 6 checks it in TICK-1531, before any screen depends on it.

```mermaid
flowchart LR
  API["TICK-1531 API"] --> UI["TICK-1532 console + kit"]
  S48["S48 TICK-1371"] --> BF["TICK-1528 blank fields"] --> UI
  UI --> HB["TICK-1533 handbook"] --> V["S76 kit on a fresh stack, verdict"]
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  title S76 (dates are guesses)
  section API
  TICK-1531                 :a, 2026-12-11, 2d
  section Waiting on
  S48 accepted and merged   :s, 2026-12-11, 1d
  TICK-1528 blank fields    :b, after s, 2d
  section Console
  TICK-1532                 :u, after b, 2d
  section Close
  TICK-1533 handbook        :h, after u, 1d
  Kit and verdict           :k, after h, 1d
```

**Estimates (guesses):** TICK-1531 one to two runs, TICK-1532 two, TICK-1533 one, plus review and CI each. About a week from approval if S48 merges by 2026-12-12. No CPU slot: test 6 checks query plans, not timings.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-14A2-1** | **A new story, not part of S48.** S48's acceptance doesn't need it (TICK-1529), and adding it would reopen a finished kit. |
| **D-14A2-2** | **The story branch is created on approval, before S48 merges**, an exception to "a dependent story's branch waits". The API task shares no file with S48, and the shared files (`console/`, `sdk/ts/src/client.ts`) are reserved for TICK-1532. The Technical Lead merges `main` into the branch before releasing TICK-1532. |
| **D-14A2-3** | **A2-5 goes in the API task**, though it is workflow code: one line in `mapError` and its tests don't justify a separate run. |
| **D-14A2-4** | **The operator-guide section (A2-4) goes in the handbook task**, not the API task, because S62's open PR #1254 edits `docs/operator/onboarding.md`. |
| **D-14A2-5** | **No grooming meeting** (as D-14A1-7). The Technical Architect and Security already reviewed every rule and test. |
| **D-14A2-6** | **TICK-1531 runs alongside S59 and S51, an exception to "no two open stories touch one file"** (CTO, TICK-1531, 2026-12-11). It covers `internal/records/store/list.go` with S59, and the API files, generated SDK and changelog with S59 and S51; any other shared file needs a new decision. Conditions: (1) TICK-1531 leaves the materialized form's SQL in `PageStatement` alone, because S59 owns it. (2) Whichever story reaches `main` second merges `main`, regenerates the API code and SDK, and re-runs full CI before its verdict. (3) That run includes TICK-1531's test 6 (query plan) and `s10MaskOracle`, because TICK-1463 adds masks and `[empty]` must still refuse a masked field. **Extended to TICK-1532 with S51** (CTO, TICK-1532, 2026-12-11): `sdk/ts/src/client.ts`, `sdk/ts/src/index.ts`, `sdk/ts/test/client.test.ts` and `console/test/component/harness.tsx`, which S51 edits in PR #1276. Conditions: (4) TICK-1532 only adds code in these files, apart from extending the list filter and the type-export line in `index.ts`, and leaves `records.transitions` to S51. (5) The second story's full CI run in (2) covers the SDK, console and widget, because both stories extend `NavaClient` and a test fake can stop compiling after a clean merge. |

## Files and overlap

| Task | Files | Open work on the same files |
|---|---|---|
| TICK-1531 | `internal/server/{records_list,principals,groups}.go`, `internal/records/store/list.go`, `internal/workflow/recordports/`, `internal/tenancy/isolation/`, `api/`, `sdk/ts/src/generated/`, Bruno | S59 (PR #1265) also edits `internal/records/store/list.go`; S59 and S51 add to the same API files, generated SDK and changelog. Allowed by D-14A2-6 |
| TICK-1532 | `console/src/workspace/{queue,ticket}/`, i18n catalog, `console/{test,e2e}/`, `sdk/ts/src/{client,index}.ts`, `sdk/ts/test/client.test.ts`, `docs/acceptance/S76/` | S48, TICK-1528 (both merged). S51 (PR #1276) also edits the three `sdk/ts/` files and `console/test/component/harness.tsx`. Allowed by D-14A2-6 |
| TICK-1533 | `docs/handbook/`, `docs/operator/onboarding.md` | S62 (PR #1254), expected to merge first |

S49, S60 and S61 are parked; their overlap is checked when they are released.

## Invariants

I1, I2 and I5 are the ones at stake, and their tests are acceptance criteria of TICK-1531 itself: the isolation-registry entry for `/groups`, the 403 cases, the masked-field checks on `[empty]`, and another tenant's group in a workflow.

## Deferred

| What | Trigger |
|---|---|
| A default group per ticket type (the ADR's option D) | A tenant asks for routing, or admins find sorting by hand too slow |
| Service desk reading tickets with no group (D-3-28, option E) | A tenant needs it |
| Telling anyone about a new ticket (`AR-TICK-1529-01`) | A tenant asks for routing or notifications |
