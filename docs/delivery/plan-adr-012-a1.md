---
type: plan
id: PLAN-013-A1
title: Implementing ADR-012-A1 (AI-drafted access, two-person approval, ACL dry run) and ADR-014 (form layout)
adr: "[[ADR-012-A1-ai-drafted-access-two-person]] and [[ADR-014-entity-layout]] (both ACCEPTED 2026-12-09, TICK-1395; docs PR #1185, `main` at `01eb31a8`)"
issue: TICK-1414 (plan), TICK-1395 (design record)
status: DRAFT, awaiting the Solution Architect's plan verdict
date: 2026-12-09
owner: Technical Lead
---

# PLAN-013-A1: ADR-012-A1 and ADR-014

## Summary

**What ships, and in what order.** One feature (TICK-1415), four stories and one desk spike. The server half comes first, because nothing in it waits for the ADR-012 AI foundation. The AI drafters come last, because they do.

| Order | Story / issue | What | Designs |
|---|---|---|---|
| 0 | P13A1-01 **SP-T2** (Technical Architect, desk, no CPU slot) | Membership-set count and fold time for the impact panel; fixes the 256 cap | A1-9, R10 |
| 1 | **S53** | Classifier (with `transition`), gate in `publishRaw`, change requests, two-person setting and operator override, `:evaluate`, `GET /groups`, **explainer `400 masked_field`** | A1-2, A1-6 to A1-12 |
| 2 | **S54** | `definition.layout`: storage, checks, always compatible, API | L1 to L4 |
| 3 | **S55** | Admin console: impact panel, second-approval flow, Layout tab; portal and ticket page follow the layout | A1-7 to A1-9 UI, L4, L6 |
| 4 | **S56** | Design-assist host, access drafter, layout drafter, console controls | A1-1, A1-3 to A1-5, A1-11, L5 |

**The one risk that matters most: a widening change classified as narrowing skips the second approval.** The classifier (P13A1-02) is the isolation item of this plan. It carries table tests for every A1-6 clause, including the `transition` fold-in that neither reviewer saw (subset, equal, superset, disjoint), a fuzz test, and the SP-A1 false-positive measurement. The Security & Multi-Tenancy Reviewer reviews it, and the gate (P13A1-04) and the access drafter (P13A1-13).

**Second risk: S53 waits for two other stories.** The classifier needs the `transition` op, which PLAN-008-A2 builds in S50 (TICK-1404), and S53 touches the same files as S50 and S46 (`internal/authz/**`, `internal/server/**`, `internal/tenantsettings/**`, `api/openapi.yaml`, `sdk/ts/**`). So the chain is S46 → S50 → S53. Nothing in S53 can start earlier without editing those files in parallel. SP-T2 runs now so it is not on the path. Unblock owner if S50 slips: the Technical Lead (it is in the same delivery tree).

**Third risk: the drafters (S56) wait for S37 and S40 of PLAN-013, which are parked** in `backlog` on the owner's instruction (D-13-14). S56 cannot start until the owner releases PLAN-013 and S37 and S40 are accepted. Everything else in this plan does not wait for them.

## A6 confirmed at planning

`group_members.added_at` survives a groupsync re-sync. `applyMembers` (`internal/groupsync/apply.go:542-643`) reads the tenant's pairs, deletes only pairs no longer wanted and inserts only new ones, so an unchanged membership row is never rewritten and keeps its `DEFAULT now()` value. A member removed and re-added gets a newer `added_at`, which fails closed (a newly added admin cannot approve older requests). The only other writer is a test fixture (`internal/tenancy/isolation/boundary_paths.go:131`). P13A1-03 adds a regression test for this. Existing rows get the migration time (D-13A1-6).

## Issue map

All created in `backlog` on 2026-12-09. Feature and stories are assigned to the Technical Lead, tasks to the Delivery squad with their role label, handbook tasks to the Technical Lead, SP-T2 to the Technical Architect.

| Issue | Code | Title | Role |
|---|---|---|---|
| TICK-1415 | F | Feature: AI-drafted access, two-person approval and form layout | TL |
| TICK-1416 | P13A1-01 | SP-T2: membership-set count and impact-fold time (desk) | Technical Architect |
| TICK-1417 | **S53** | Two-person approval and the access dry run (API) | TL |
| TICK-1418 | P13A1-02 | `authz.ClassifyChange` (with `transition`), SP-A1, explain `400 masked_field` (A1-10) | core-dev, Security reviews |
| TICK-1419 | P13A1-03 | Migration: `access_change_request`, `acl_versions.change_request_id`, `group_members.added_at`, `tenants.access_two_person` | postgres-dev |
| TICK-1420 | P13A1-04 | Gate in `publishRaw` and `authz.ApproveChangeRequest`; seam fixtures fixed (N1) | core-dev, Security reviews |
| TICK-1421 | P13A1-05 | `POST …/access:evaluate` with the membership-set fold | core-dev |
| TICK-1422 | P13A1-06 | Change-request API, `PUT` 409, setting and operator override, `GET /groups`; S53 kit | backend-dev |
| TICK-1423 | P13A1-07 | Handbook update (S53) | TL |
| TICK-1424 | **S54** | Form layout in the ticket type definition (API) | TL |
| TICK-1425 | P13A1-08 | `definition.layout`: storage, checks, compatible, API; S54 kit | core-dev |
| TICK-1426 | P13A1-09 | Handbook update (S54) | TL |
| TICK-1427 | **S55** | Admin console: approve access changes, see their impact, arrange the form | TL |
| TICK-1428 | P13A1-10 | Layout rendering in `forms-core` and the Layout tab | frontend-dev |
| TICK-1429 | P13A1-11 | Access tab: impact panel, second approval, requests, setting; S55 kit | frontend-dev |
| TICK-1430 | P13A1-12 | Handbook update (S55) | TL |
| TICK-1431 | **S56** | AI drafts access rules and form layouts | TL |
| TICK-1432 | P13A1-13 | Design-assist host and access drafter, `ai_run_id` on publish | backend-dev, Security reviews |
| TICK-1433 | P13A1-14 | Layout drafter (SP-A2 first), `ai_run_id` on versions | backend-dev |
| TICK-1434 | P13A1-15 | Console: Describe box, Draft layout, AI-off states; S56 kit | frontend-dev |
| TICK-1435 | P13A1-16 | Handbook update (S56) | TL |

## Task graph

```mermaid
flowchart LR
  S46[S46 console foundation<br/>TICK-1369, in progress]:::ext
  S50[S50 incl. transition op<br/>TICK-1399 / TICK-1404]:::ext
  S49[S49 admin console<br/>PLAN-014]:::ext
  S37[S37 AI foundation<br/>TICK-1330, parked]:::ext
  S40[S40 skeleton + CI evals<br/>TICK-1333, parked]:::ext
  SPT2[P13A1-01 SP-T2<br/>TA, desk]
  subgraph S53[S53 two-person approval + dry run]
    T02[P13A1-02 classifier, SP-A1, A1-10<br/>core-dev]
    T03[P13A1-03 migration<br/>postgres-dev]
    T04[P13A1-04 gate + approve, N1<br/>core-dev]
    T05[P13A1-05 :evaluate<br/>core-dev]
    T06[P13A1-06 routes, setting, groups, kit<br/>backend-dev]
    T07[P13A1-07 handbook<br/>TL]
  end
  subgraph S54[S54 layout API]
    T08[P13A1-08 layout L1-L4, kit<br/>core-dev]
    T09[P13A1-09 handbook<br/>TL]
  end
  subgraph S55[S55 console]
    T10[P13A1-10 renderer + Layout tab<br/>frontend-dev]
    T11[P13A1-11 Access tab, kit<br/>frontend-dev]
    T12[P13A1-12 handbook<br/>TL]
  end
  subgraph S56[S56 AI drafters]
    T13[P13A1-13 host + access drafter<br/>backend-dev]
    T14[P13A1-14 layout drafter, SP-A2<br/>backend-dev]
    T15[P13A1-15 console controls, kit<br/>frontend-dev]
    T16[P13A1-16 handbook<br/>TL]
  end
  S46 --> S50 --> T02
  T02 --> T04
  T03 --> T04
  T02 --> T05
  SPT2 --> T05
  T04 --> T06
  T05 --> T06
  T06 --> T07
  T07 -.story merged.-> T08
  T08 --> T09
  S49 -.-> T10
  T09 -.story merged.-> T10
  T10 --> T11 --> T12
  S37 -.-> T13
  S40 -.-> T13
  T12 -.story merged.-> T13
  T13 --> T14 --> T15
  T13 --> T15
  T15 --> T16
  classDef ext fill:#eee,stroke:#999,color:#333
```

Dotted arrows are story-level waits (the story branch is created after the earlier story merges to `main`); solid arrows are task `Depends on` lines.

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section Spike
    SP-T2 desk (TA)                        :sp, 2026-12-10, 1d
    section Waits
    S46 then S50 merged (other plans)      :w, 2026-12-10, 8d
    section S53
    P13A1-02 classifier + A1-10            :a, after w, 3d
    P13A1-03 migration                     :b, after w, 1d
    P13A1-05 evaluate                      :c, after a, 3d
    P13A1-04 gate + approve                :d, after a, 4d
    P13A1-06 routes + kit                  :e, after d, 4d
    P13A1-07 handbook + acceptance         :f, after e, 1d
    section S54
    P13A1-08 layout + kit                  :g, after f, 3d
    P13A1-09 handbook + acceptance         :h, after g, 1d
    section S55 (also after S49)
    P13A1-10 renderer + Layout tab         :i, after h, 4d
    P13A1-11 Access tab + kit              :j, after i, 4d
    P13A1-12 handbook + acceptance         :k, after j, 1d
    section S56 (also after S37, S40)
    P13A1-13 host + access drafter         :l, after k, 6d
    P13A1-14 layout drafter                :m, after l, 3d
    P13A1-15 console + kit                 :n, after m, 3d
    P13A1-16 handbook + acceptance         :o, after n, 1d
```

The dates are guesses. The 8-day wait for S46 and S50 is the largest guess: it is the tail of two other plans. S55 also waits for S49 and S56 for S37 and S40; if those are later than shown, S55 and S56 move with them. Each extra review or CI round adds about half a day.

## Estimates

| Task | Range (agent-days) | Assumption |
|---|---|---|
| P13A1-01 SP-T2 | 0.5–1 | Desk: one query plan and one Go micro-benchmark |
| P13A1-02 | 2–3 | Pure Go; most of the time is the table tests. +1 if SP-A1 shows many false positives and examples must be written up |
| P13A1-03 | 1 | One migration pair, registry entry, groupsync test |
| P13A1-04 | 3–4 (**guess**) | The approval transaction and its 10 refusals, plus an unknown number of seam fixtures to fix (N1) |
| P13A1-05 | 2–4 (**guess**) | Depends on SP-T2: one SQL for sets, the planner fold, statement capture test |
| P13A1-06 | 3–4 | About 10 operations, ~40 integration cases, the operator command, Bruno and the kit. May take two runs |
| P13A1-08 | 2–3 | One column, one validator with one test per L2 rule, `Classify` change, kit |
| P13A1-10 | 3–4 (**guess**) | Depends on what `forms-core` and the S49 admin shell look like when this starts |
| P13A1-11 | 3–4 (**guess**) | Same |
| P13A1-13 | 4–6 (**guess**) | Depends on S37's `ModelProvider` and S40's eval runner as built |
| P13A1-14 | 2–3 | Reuses the host; SP-A2 may switch to the assignments shape |
| P13A1-15 | 2–3 | Reuses S55's panels |
| Handbook tasks | 0.5–1 each | |

Critical path: S46 → S50 → P13A1-02 → P13A1-04 → P13A1-06 → S53 accepted → P13A1-08 → S54 accepted → (S49) → P13A1-10 → P13A1-11 → S55 accepted → (S37, S40) → P13A1-13 → P13A1-14 → P13A1-15 → S56 accepted. About 20–28 agent-days of this plan's own work after S50, plus the external waits.

## Interface contracts

Each contract is written in full in the producing task's body; this is the index.

| # | Producer → consumers | Contract |
|---|---|---|
| C1 | P13A1-02 → 04, 05, 06, S55 | `authz.ClassifyChange(old, new *Prepared) Change` with `Kind` (`initial`, `narrowing`, `widening`) and `Reasons[]` (`Code`, `Pointer`, `Op`, `Field`); nine reason codes, `undecidable` fails closed |
| C2 | P13A1-03 → 04, 06, 13 | `access_change_request` columns and CHECKs, `acl_versions.change_request_id`, `group_members.added_at`, `tenants.access_two_person` (default true). `ai_run_id` columns get their FK in P13A1-13 |
| C3 | P13A1-04 → 06 | `CreateChangeRequest`, `ApproveChangeRequest`, `RejectChangeRequest`, `WithdrawChangeRequest` and eight sentinel errors mapped to HTTP codes; no exported bypass |
| C4 | P13A1-05 → 06, S55, 13 | `:evaluate` response: `problems[]`, `classification`, `impact` (`approximate`, `principals_total`, per op `before`/`after` with `all`/`conditional`/`none` counts, `masks[]` with `hidden_from` counts) |
| C5 | P13A1-06 → S55, S56 | Change-request resource shape, setting route `GET/PUT /api/v1/tenant/settings/access-two-person`, `GET /api/v1/groups` |
| C6 | P13A1-08 → S55, 14 | `layout` shape (ADR-014 L1), `422 invalid_layout` with a JSON pointer |
| C7 | P13A1-13 → 14, 15 | `internal/ai/assist` host (two calls, bounds, `design_assist` run), `ai_run_id` validation rule |

## Files each story is expected to change

| Story | Files and packages |
|---|---|
| S53 | `internal/authz/**`, `internal/groupsync/**` (test only), `internal/tenantsettings/**`, `internal/server/**`, `cmd/nava-onboard/**`, `db/migrations/*` (one pair), `db/grants.yaml`, `db/audited-tables.yaml`, `internal/tenancy/isolation/**`, `api/openapi.yaml`, `api/paths/**`, `api/errors.yaml`, `api/CHANGELOG.md`, `sdk/ts/**`, Bruno collection, `docs/acceptance/S53/**` |
| S54 | `internal/metadata/**`, `internal/entitytypes/**`, `internal/server/**`, `db/migrations/*` (one pair), `api/**`, `sdk/ts/**`, Bruno, `docs/acceptance/S54/**` |
| S55 | `forms-core/**`, `console/src/admin/**`, `console/src/portal/**`, `console/src/workspace/**`, `console/src/app/routes.tsx`, `console/src/i18n/**`, `console/e2e/**`, `ui/**` (on demand), `docs/acceptance/S55/**` |
| S56 | `internal/ai/assist/**` (new), `internal/authz/**`, `internal/metadata/**`, `internal/entitytypes/**`, `internal/server/**`, `db/migrations/*` (one pair), the S40 eval directory, `api/**`, `sdk/ts/**`, Bruno, `console/src/admin/**`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S56/**` |

**Overlaps and ordering.**
- S53 overlaps S46 and S50 (`internal/server/**`, `internal/authz/**`, `internal/tenantsettings/**`, `api/openapi.yaml`, `sdk/ts/**`) and needs S50's `transition` op → its branch is created after S50 merges to `main`.
- S54 overlaps S53 (`internal/server/**`, `api/**`, `sdk/ts/**`, migrations) → after S53 merges (D-13A1-4). It also overlaps S50 (`internal/metadata/**`, transition labels), which is already before S53.
- S55 overlaps S47, S48, S49 and S52 (`console/src/app/routes.tsx`, i18n, `console/e2e/**`, `console/src/portal/**`, `forms-core/**`) and needs S53's and S54's routes → after S49, S52 (if still open) and S54 merge.
- S56 overlaps S37 and S40 (`internal/ai/**`, migrations, eval directory) and S55 (console admin) → after all three merge.
- Checked on 2026-12-09 against every open story (S46 in progress; S47 to S52 in `backlog`; S36 to S45 parked). No two open stories touch the same file.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-13A1-1** | **One plan, one feature, four stories.** The issue allows separate features. They share one here because the console and AI stories each carry both halves; splitting them per ADR would make six stories that run in series anyway (same console and `internal/server` files) and cost two more acceptance runs and two more handbook tasks. |
| **D-13A1-2** | **The server half (S53, S54) runs before the AI foundation; only S56 waits for S37 and S40** (the order constraint on TICK-1414). S56 needs S40 only for the builtin-agent CI eval runner with the injection set (P13-24), not for workflows. It does **not** need S42's publish-time eval gate, which is for tenant-authored agents; both drafters are builtin agent versions. |
| **D-13A1-3** | **S53 waits for S50**, because the classifier must handle `transition` (CTO ruling, TICK-1395) and the op is built by TICK-1404 in S50. Building the classifier first and adding `transition` later in another plan's task would put this plan's isolation item in a task whose reviewers did not sign up for it. Trigger to revisit: S50 is blocked for more than one run; then the Technical Lead asks the CTO whether P13A1-02 ships first and TICK-1404 gains the `transition` table tests (Security reviewing both). |
| **D-13A1-4** | **S53 before S54.** They do not depend on each other; they share files. S53 is the riskier integration (isolation) and goes first. Trigger: S53 blocked for more than one run → S54 goes first. |
| **D-13A1-5** | **A1-10 is in S53's first task (P13A1-02)**, as Security asked. It is in `internal/authz/explain.go` and the explain route, the same reviewer and package as the classifier. |
| **D-13A1-6** | **`group_members.added_at` gets `DEFAULT now()`; existing rows take the migration time.** A6 is confirmed (above). The migration time is earlier than any change request, so existing admins can approve; a NULL still refuses (A1-8). |
| **D-13A1-7** | **OQ1 as a setting:** `tenants.access_two_person boolean NOT NULL DEFAULT true`. Turning it off is a `kind = 'setting'` request under the A1-8 checks; turning it on is immediate. The operator override is a `nava-onboard two-person-off` subcommand (the operator tool that already writes tenant rows), refused unless the tenant has exactly one admin, with a platform audit entry. Changing the default later is a one-line migration, no redesign. |
| **D-13A1-8** | **N1:** P13A1-04 fixes every seam fixture that publishes a widening version above 1 (setting off in the fixture, or an approved request) and lists them in its PR. No bypass parameter on any publish function or seam; the arch test keeps `insertACLSQL` in `publishRaw` only. |
| **D-13A1-9** | **SP-T2 is its own issue, assigned to the Technical Architect, labelled `Design spike`**, and runs now with no CPU slot (desk). It is a separate issue because a different agent owns it. A lower cap is a constant in P13A1-05; a result that makes even per-group folding too slow would change the API, which is why it carries the label. **SP-A1** runs inside P13A1-02 and **SP-A2** inside P13A1-14, first, with the ADR's fail branch (precedent D-8A2-6). None needs a CPU slot. |
| **D-13A1-10** | **The engine/API split in S53 follows role, not layer** (precedent D-8A2-2): classifier, gate and fold are core engine (`core-dev`), the routes and kit are `backend-dev`, the migration is `postgres-dev`. P13A1-04 and P13A1-05 can run in parallel after P13A1-02. |
| **D-13A1-11** | **Cross-tenant and isolation tests are acceptance criteria of the tasks that build each surface**, with Security reviewing P13A1-02, P13A1-04 and P13A1-13 (precedent D-8A2-7). No separate security task. Every row of both ADRs' API test-scenario tables is placed: ADR-012-A1 rows in P13A1-02 (explain), P13A1-05 (`:evaluate`), P13A1-06 (`PUT`, change requests, groups), P13A1-13 (`:draft`, `ai_run_id`); ADR-014 rows in P13A1-08 (versions, GET) and P13A1-14 (`layout:draft`, `ai_run_id`). |
| **D-13A1-12** | **Kits ride in the last implementation task of each story** (P13A1-06, -08, -11, -15), verified on a fresh stack per `story-acceptance`; CI results come from the Quality, Testing & CI Advisor in GitHub Actions. |
| **D-13A1-13** | **No grooming meeting** (precedent D-8A2-11). Both ADRs carry their test lists and passed two review rounds. The Solution Architect's plan verdict is the check. The comprehension Goldfish runs on each story and the readiness Goldfish on each task before release. |
| **D-13A1-14** | **Release on approval:** SP-T2 (TICK-1416) moves to `todo`. The stories stay in `backlog` until their `Depends on` stories merge: S53 when S50 is merged to `main`, then P13A1-02 and P13A1-03 move to `todo`. |
| **D-13A1-15** | **Handbook.** S53: `system/core-acl.md`, `system/access-api.md`, the database page, the access security page, the ADR-012-A1 summary page. S54: the entity-definition page, the database page, the ADR-014 summary page. S55: admin console, portal and `forms-core` pages. S56: AI pages (design assistant, D23 as amended), access API, entity-definition and console pages, residual L-R1. Each story page and `stories.yaml` entry as usual. |

## The cut, said out loud

- **Per-record impact counts** in the dry run (A1 rejected options). Trigger: admins ask and a spike shows < 2 s at 800k records.
- **Approval of IdP group-membership changes** (R5) and of widening by record data or org-unit moves (R9). Trigger: a tenant asks, or an incident.
- **Approver separation by device or IdP** (R1). Trigger: an incident or a tenant asks.
- **Splitting an object property across sections** (L-R2). Trigger: a tenant needs it.
- **Nothing from I1 to I9 is cut.** I1: `access_change_request` with `ENABLE` + `FORCE` RLS, tenant-leading keys and the isolation registry entry (P13A1-03), cross-tenant 404s on every new route. I4: one publish path, the gate inside `publishRaw`, the arch test (P13A1-04). I5: A1-10 (P13A1-02), `:evaluate` reads no record (statement capture, P13A1-05), layouts drop masked fields (P13A1-10). I7: `If-Match` and `Idempotency-Key` on every write. I8: the drafters only draft; AI and integration principals get 403 on publish, approve and the setting (P13A1-13).

## Open items

| Item | Owner | Needed for |
|---|---|---|
| Plan verdict | Solution Architect | Releasing SP-T2 and, later, the stories |
| SP-T2 result | Technical Architect (TICK-1416) | P13A1-05's cap |
| S50 merged to `main` | Technical Lead (PLAN-008-A2 delivery) | S53's branch |
| S49 merged to `main` | Technical Lead (PLAN-014 delivery) | S55 |
| PLAN-013 released, S37 and S40 accepted | Owner (release, D-13-14), then Technical Lead | S56 |
| OQ1 default | Owner (vknavaladi), on TICK-1395 | Nothing blocks; a different default is a one-line migration |
