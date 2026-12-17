---
type: plan
id: PLAN-015
title: Implementing ADR-015 (category fields)
adr: "[[ADR-015-category-fields]] (ACCEPTED 2026-12-10, TICK-1457; PR #1229, `main` at `0d04b48f6`)"
issue: TICK-1459
status: APPROVED (2026-12-10, PLAN VERDICT by the Solution Architect on TICK-1459)
date: 2026-12-10
owner: Technical Lead
---

# PLAN-015: ADR-015 category fields

## Summary

**What ships:** three stories under Epic 26. **S59 (TICK-1460)** is the server: D1 to D10, the API part of D11, and D12. **S60 (TICK-1456, narrowed)** is the forms. **S61 (TICK-1471)** is the admin screen, added 2026-12-10 (D-15-10).

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P15-01 | TICK-1461 | `postgres-dev` | The single migration: columns, grants, audit trigger; the list query names its columns | S50 (TICK-1399) merged |
| P15-02 | TICK-1462 | `core-dev` | Metadata engine and store: D1, D2, D3, D6, D9, **D10** | P15-01 |
| P15-03 | TICK-1463 | `core-dev` | **D7:** computed masks, explainer, audit log and export | P15-02 |
| P15-04 | TICK-1464 | `core-dev` | D4, D5, **D8:** save and change category | P15-01, P15-02, P15-03 |
| P15-05 | TICK-1465 | `backend-dev` | D11 API, **D12** switch, S59 kit | P15-02, P15-03, P15-04 |
| P15-06 | TICK-1466 | Technical Lead | Handbook update (S59) | P15-01 to P15-05 |
| P15-07 | TICK-1467 | `frontend-dev` | Portal and workspace forms, S60 kit | S59, S47 (TICK-1370), S48 (TICK-1371) merged |
| P15-08 | TICK-1468 | Technical Lead | Handbook update (S60) | P15-07 |
| P15-09 | TICK-1472 | `frontend-dev` | Admin Categories tab, S61 kit | S60, S49 (TICK-1372) merged |
| P15-10 | TICK-1473 | Technical Lead | Handbook update (S61) | P15-09 |

**The one risk that matters most:** a category published before its isolation and masking work exists. The order removes it: no HTTP route accepts `categories` until P15-05, which merges last (D-15-1).

**S59 cannot start today.** It shares files with S50, which is waiting for S47's acceptance.

```mermaid
flowchart LR
  S47["S47 accepted<br/>TICK-1370"] --> S50["S50 merged<br/>TICK-1399"] --> T1["P15-01<br/>migration"] --> T2["P15-02<br/>engine + D10"] --> T3["P15-03<br/>D7 masks"] --> T4["P15-04<br/>D4 D5 D8"] --> T5["P15-05<br/>API + switch + kit"] --> T6["P15-06<br/>handbook"]
  T6 --> T7["P15-07<br/>forms + kit"] --> T8["P15-08<br/>handbook"]
  S47 --> S48["S48 merged<br/>TICK-1371"] --> T7
  T6 --> S53["S53<br/>TICK-1417"]
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat %d %b
  title S59 (dates are guesses; they assume S50 merges by 14 Dec)
  P15-01 :a, 2026-12-15, 1d
  P15-02 :b, after a, 3d
  P15-03 :c, after b, 2d
  P15-04 :d, after c, 2d
  P15-05 :e, after d, 2d
  P15-06 and acceptance :f, after e, 2d
```

**Estimates:** S59 takes 9 to 13 agent-days after S50 merges; S60 takes 3 to 4 after S48. Both are guesses: one review round per task, and P15-02 is the largest. No CPU slot.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-15-1** | **P15-05 merges last of the code tasks.** D10 lands in P15-02, D7 in P15-03 and D8 in P15-04. Until P15-05, tests publish through the store, not HTTP. It costs some parallel work and removes the worst failure. |
| **D-15-2** | **S59 waits for S50** (rule: no two open stories touch one file). S50 changes `internal/metadata`, `internal/authz`, `internal/records/pipeline`, `internal/server` and `api/`. So on plan approval S59 stays in `backlog` and starts when S50 merges. |
| **D-15-3** | **S59 goes before S53 (TICK-1417).** They share files, and both wait for S50. S59 feeds S60, which follows S48; S53 feeds S55, which follows S49. S59 is needed sooner. |
| **D-15-4** | **S60 goes after S48 and before S49**, so S49's full hidden-field check covers the category forms. If S59 has not merged when S48 does, S49 goes first. **Outcome (2026-12-11): S49 goes first**, so S60 extends the check to the category forms (TICK-1467); see D-14-15 in PLAN-014. |
| **D-15-5** | **Who turns the switch on:** the operator who deploys, after every `nava-core` and `nava-worker` runs the new build. It is `NAVA_CATEGORIES_ENABLED` on `nava-core`, default `false`; the runbook is in P15-06. The acceptance stack and CI's stack jobs set it to `true`. While off, a publish that omits `categories` still works and keeps stored ones. |
| **D-15-6** | **Handbook:** P15-06 and P15-08. |
| **D-15-7** | **Scope moved, not dropped:** hiding a layout section whose fields are all hidden moves from TICK-1456 to S55's TICK-1428, which builds section drawing. |
| **D-15-8** | **No grooming meeting** (precedent D-14A1-7): the ADR had a critique round and a re-check by three reviewers, and fixes the tests. The comprehension Goldfish ran on both stories and the readiness Goldfish on the five S59 code tasks and P15-07; blockers are answered in the bodies. |
| **D-15-9** | **The ADR-015 migration has a third column,** `categories_sha256`. D1 asks for "a SHA-256 check like `schema`", and `schema` keeps its hash in its own column. `nava_app` also needs `INSERT` on both category columns, because that grant lists columns. |
| **D-15-10** | **Added after the Product Manager's review (TICK-1457, 2026-12-10).** (a) **S61**, the admin screen for categories, right after S49 and S60: without it, only API callers can set categories up. (b) **The shipped v1 widget's create form reads `form_schema ?? schema`**, in P15-07; `<nava-raise>` (TICK-1408) does the same. ADR-015's answer 6 is about older widgets, as RFC-037 says. (c) **A form layout decides field order**; category fields come after the shared ones only where there is no layout. |

## ADR questions, answered by the Solution Architect (TICK-1459, 2026-12-10)

| # | Question | Answer |
|---|---|---|
| 1 | D5: how does the audit entry say the server made the move? | No marker. A category change in an update's diff means the server moved fields. `source_ref` and a new action are never redacted, so either would reveal a hidden category change; an extra diff line breaks history. The entry does not say which values the server moved |
| 2 | D6: what does entering a retired category answer? | 422 at the selector, rule `category_retired` |
| 3 | D1: may a category's `required` name a shared field? | No: its own fields only |
| 4 | D5: changing category while sending an old-category field as `null` | Cleared, not set aside; 200, subject to the mask check. A value there is 422 |
| 5 | D7: does `GET /entity-types/{key}` hide `categories` from a user who may not read the selector? | No: it is configuration, as `schema` is today |
| 6 | D8, added by the Solution Architect: `null` sent for a required category field the caller may write but not read | 422 `required` whether or not it has a value, outside a category change too (P15-04) |

## Files

**S59:** `db/migrations/*`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/metadata/**`, `internal/entitytypes/**`, `internal/authz/**`, `internal/audit/read/**`, `internal/audit/export/**`, `internal/records/**`, `internal/server/**`, `internal/platform/config/**`, `internal/tenancy/isolation/**`, `cmd/nava-core/**`, `api/**`, `sdk/ts/**`, `compose.yaml`, `scripts/acceptance/**`, `.github/workflows/**` (the switch), the Bruno collection, `docs/acceptance/S59/**`, handbook pages.

**S60:** `forms-core/**`, `widget/src/views.ts` and its tests, `console/src/**` (portal, workspace, i18n), `console/e2e/**`, seed scripts, `docs/acceptance/S60/**`, handbook pages.

**S61:** `console/src/admin/**`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S61/**`, handbook pages.

## The cut

Nothing from ADR-015 is cut. Out of scope by the ADR, with its triggers: access rules that depend on category; converting a type that keeps every category's fields in one schema (R4).

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P15-02: the two-tenant test in both load orders, and a test that fails when a definition field is missing from the cache key. Repeated through HTTP in P15-05 |
| I4 one write path | P15-04: every move happens inside the pipeline |
| I5 hidden stays hidden | P15-03 and the D8 test in P15-04. The Security & Multi-Tenancy Reviewer reviews every S59 code task |
| I8 no database change per tenant | P15-01 is the only migration |
