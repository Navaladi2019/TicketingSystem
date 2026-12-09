---
type: plan
id: PLAN-014-E1
title: Implementing ADR-013 erratum E1 (tenants.display_name, the display-name settings route, If-Match on both tenant settings routes, Me.tenant_display_name nullable)
adr: "[[ADR-013-E1-tenant-display-name]] (ACCEPTED 2026-12-09, TICK-1391; PR #1176 merged at b73d074c6)"
issue: TICK-1392
status: DRAFT (awaiting the Solution Architect's PLAN VERDICT on TICK-1392)
date: 2026-12-09
owner: Technical Lead
---

# PLAN-014-E1: ADR-013 erratum E1

## Summary

**What ships:** E1-1 to E1-11 as **one** backend task, P14-04b (**TICK-1393**), inside S46 (TICK-1369). It adds a nullable `tenants.display_name` with one named CHECK, an optional onboarding field, `GET`/`PUT /api/v1/tenant/settings/display-name`, `If-Match` on that route and on the existing `time-zone` `PUT` (I4), and `Me.tenant_display_name: string | null`. Three existing S46 tasks absorb the knock-on changes. No new story.

| Item | Issue | Role | Change |
|---|---|---|---|
| P14-04b | **TICK-1393** (new) | `backend-dev` | The whole erratum, one PR into `TICK-1369/s46-console-foundation`, TDD |
| P14-05 | TICK-1377 | `frontend-dev` | Body: render `tenant_display_name` as text; `null` → no tenant label. **No new dependency** (D-14E1-3) |
| P14-06 | TICK-1378 | `qa` | `Depends on:` gains TICK-1393. The S46 kit seeds `acme`'s name through the settings route and checks both the named and unnamed header |
| P14-08 | TICK-1380 | Technical Lead | `Depends on:` gains TICK-1393. Pages for the `tenants` column, constraint and policy rename, the settings route, `If-Match` on `time-zone`, the onboarding field |

**Order:** PR #1175 (P14-04, TICK-1375) merges into the story branch → TICK-1393 branches from it and merges back → TICK-1378 runs the kit → TICK-1380 → S46 acceptance.

**The one risk that matters most:** the DB backstop. `position('@' in normalize(display_name, NFKC))` inside a CHECK, and an `!~` over ranges generated from Go's Unicode tables, have to agree with the Go validator on every corpus case. If `normalize` is refused in a CHECK, the migration fails in CI and the explicit `[@﹫＠]` fallback (E1-3) ships instead. Both outcomes are pre-decided, so a failure costs one CI round, not a design round. **Second risk:** the `time-zone` `If-Match` break touches Bruno collections and integration tests outside S46's original file list (see "Story overlap"). They are all in-repo, and the same PR updates them (E1-9).

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-14E1-1** | **One task, as the erratum's Delivery section says.** The column, validator, CHECK, onboarding field, settings route, I4 change and `Me` read are one subsystem (tenant settings) with one owner (`backend-dev`). Splitting would put the agreement test and the validator in different PRs. Reviewers: the Security & Multi-Tenancy Reviewer (isolation tests 1–5, I4, `CompleteInTx`, the audit manifest) and the Postgres & Data Modeling Specialist (both migrations, the CHECK, the policy rename). |
| **D-14E1-2** | **TICK-1393 depends on TICK-1375 merged into the story branch.** F7 edits `callerDisplayName`, which PR #1175 introduces, and both PRs edit the `Me` schema in `api/openapi.yaml` and regenerate `sdk/ts`. Folding the erratum into PR #1175 was considered. Rejected: #1175 is already under review with its own reviewer set, and the erratum adds a migration pair, onboarding and an I4 change that would restart that review. |
| **D-14E1-3** | **P14-05 (TICK-1377) does not wait for TICK-1393.** The erratum says P14-05 codes against `string \| null` now and needs P14-04b merged only before its acceptance run. That acceptance run is the S46 kit in TICK-1378, so the hard dependency goes on TICK-1378, not TICK-1377. |
| **D-14E1-4** | **The handbook work folds into TICK-1380**, the existing S46 handbook task. It covers the `tenants` page (column, `tenants_display_name_check`, `tenants_own_row_update`, regenerated `schema.json` / `migration-history.json` / `numbering.md`), the API pages (display-name route, `ETag`/`If-Match` on `time-zone`, nullable `Me.tenant_display_name`), the onboarding page, upgrade notes, and the plan pointer on `adr/adr-013-e1.md` (already on `main`). |
| **D-14E1-5** | **The readiness Goldfish's blockers are answered in TICK-1393's body**, under "Choices already made":<br/>- Trim normalises (`" x"` is stored as `"x"`); only an all-trim value is refused.<br/>- The agreement test checks three legs: Go refuses → DB refuses raw; Go accepts `v'` → DB accepts `v'`; `v' ≠ raw` → DB refuses raw.<br/>- Status precedence follows `PutTenantTimeZone`: `403` → `428` → `422` → lock → `412`.<br/>- The idempotency middleware is unchanged, so a replay returns the stored `200`, as on records.<br/>- The time-zone `GET` also returns an `ETag`, so callers can obtain one. |
| **D-14E1-6** | **No grooming meeting** (precedent D-14-11, D-7E2-12). Every rule and test is in an erratum reviewed by the Technical Architect (round 1 and re-check), Security and Postgres, with CTO rulings. The readiness Goldfish ran on the task body (D-14E1-5). S46's comprehension Goldfish is unchanged, because the story's acceptance line 1 already promised the tenant's display name. |
| **D-14E1-7** | **S46 grows to eight tasks plus the handbook (nine).** Reason: the erratum adds a distinct change set (migration pair, onboarding, I4 on an existing route) after P14-04's PR opened (D-14E1-2). It is not a follow-up to a missed number. |
| **D-14E1-8** | **Fallback, with its trigger.** If TICK-1393 has not merged when TICK-1378 is otherwise ready to run the kit, the Technical Lead reports to the owner on S46 with the options. Option C of the erratum is the named fallback: `tenant_display_name` stays absent and acceptance line 1 is amended. That needs a superseding note on ADR-013-E1 by the Solution Architect; this plan does not take the decision. P14-05 works either way (D-14E1-3). |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-013-E1<br/>ACCEPTED, b73d074c6]:::done
    P04[TICK-1375 P14-04<br/>PR #1175 read APIs]
    M{{PR #1175 merges into<br/>TICK-1369/s46-console-foundation}}
    T[TICK-1393 P14-04b backend-dev<br/>display_name + If-Match + Me]
    P05[TICK-1377 P14-05<br/>console shell<br/>codes against string or null]
    P06[TICK-1378 P14-06<br/>guard suite + S46 kit]
    H[TICK-1380 P14-08<br/>handbook]
    S[S46 acceptance TICK-1369]
    ADR --> T
    P04 --> M --> T
    P04 --> P05
    T --> P06
    P05 --> P06
    P06 --> H
    T --> H
    H --> S
    classDef done fill:#bbf7d0,stroke:#15803d
```

## Sequence

```mermaid
gantt
    dateFormat YYYY-MM-DD
    axisFormat %d %b
    section P14-04
    PR #1175 review, CI, merge          :a, 2026-12-09, 1d
    section E1
    TICK-1393 build + tests (TDD)      :b, after a, 2d
    TICK-1393 review + CI + merge      :c, after b, 1d
    section S46 tail
    TICK-1378 kit (also needs P14-05)  :d, after c, 1d
    TICK-1380 handbook                 :e, after d, 1d
```

The dates are guesses. They assume PR #1175 merges within a day and P14-05 is done by the time TICK-1393 merges. Each extra review or CI round adds about half a day.

## Estimates

| Task | Range | Assumption |
|---|---|---|
| TICK-1393 | 2–3 agent-days (**guess**) | Two migrations, a validator with a generated range table, two routes on one shared path, the onboarding field, about 40 integration cases, and Bruno updates. +0.5 day if `normalize` is refused in the CHECK and the fallback corpus is needed |
| TICK-1378 delta | +0.25 agent-day | Two kit steps |
| TICK-1380 delta | +0.5 agent-day | Four pages and generated database files |

Critical path for E1: PR #1175 → TICK-1393 → TICK-1378 → TICK-1380, about 4–5 agent-days.

## Story overlap

TICK-1393 changes these files:
- `db/migrations/*` (two files)
- `db/grants.yaml`, `db/audited-tables.yaml`
- `internal/tenantsettings/**`, `internal/server/tenantsettings*.go`, `internal/server/api.go` / `me*` (`callerDisplayName`)
- `internal/onboard/**`, `internal/audit/platform/detail.go`
- `internal/db/dbtest/tenants_time_zone_update_test.go` (renamed)
- `api/openapi.yaml`, `api/paths/tenant.yaml`, the operator spec, `api/errors.yaml`, `api/CHANGELOG.md`
- `sdk/ts/**`, `go.mod` / `go.sum`
- `docs/acceptance/guide/bruno/{S18-TZ,S18,S19}/**`

Of these, S46's PLAN-014 file list already has `db/migrations`, `internal/server/**`, `api/openapi.yaml`, `sdk/ts/**` and the Bruno collection. **New to S46:**
- `internal/tenantsettings/**`, `internal/onboard/**`, `internal/audit/platform/detail.go`
- `db/grants.yaml`, `db/audited-tables.yaml`
- `api/paths/tenant.yaml`, `api/errors.yaml`, `api/CHANGELOG.md`
- `internal/db/dbtest/**`, `go.mod`

Checked on 2026-12-09: the only open work is S46 itself (TICK-1373, TICK-1375 in progress). The parked ADR-012 stories and S47–S49 are in `backlog` and are checked when released. No overlap.

## The cut

- **Not in this plan:**
  - The D3 tenant switcher (E1-11c). It needs an allow-listed cross-tenant policy and its own security review. Trigger: the first story that lists a user's several tenants.
  - A `version` column on `tenants`. Trigger: settings grow into one document with several fields (Postgres round 1).
  - A "tenant renamed" outbox event (E1-11a). Trigger: the first consumer that needs it.
- **Nothing weakens an invariant.** I1: the own-row policy is renamed, not widened, and there is no UNIQUE constraint, ever. I3: grants and audit manifest in the same PR. I4: closed on both settings routes. I5: the name is never logged. I7: the onboarding hash covers the raw body, and both `PUT`s complete through `CompleteInTx`. The isolation tests 1–5 and the agreement test are acceptance criteria of TICK-1393, not separate or optional work.
