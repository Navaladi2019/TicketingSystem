---
type: plan
id: PLAN-008-A2
title: Implementing ADR-007-A2 (requester widget v2, @nava/tokens, tenant theme, transitions routes) and ADR-010-A6 (the `transition` rule op)
adr: "[[ADR-007-A2-requester-widget-v2]] and [[ADR-010-A6-transition-rule-op]] (both ACCEPTED 2026-12-09, TICK-1397; docs PR #1181 merged at 0dfc330f2)"
issue: TICK-1398 (plan), TICK-1397 (design record), TICK-29 (Epic 26), TICK-1367 (origin)
status: APPROVED (Solution Architect PLAN VERDICT on TICK-1398, 2026-12-09 09:35, with five edits folded in)
date: 2026-12-09
owner: Technical Lead
---

# PLAN-008-A2: requester widget v2, design tokens, tenant theme, transitions

Numbering: ADR-007's plan is PLAN-008 (`plan-adr-007.md`), so this amendment's plan is PLAN-008-A2. It also covers ADR-010-A6, which ships with it.

## Summary

**What ships, in what order (ADR-007-A2 A2-11).** Tokens first, inside the hosted portal story. Then the API (the `transition` op, the transitions routes, the theme setting). Then the widget v2 elements and the branded portal, in parallel.

| Order | Story | What the human can try | ADRs |
|---|---|---|---|
| 1 | **S47** Requester portal (existing, TICK-1370) **+ 2 tasks** | The portal is styled from the published `@nava/tokens`; a `--nava-*` value set on the page changes it | A2-4; spike S2 |
| 2 | **S50** Requester actions and tenant theme: the API | As the seeded requester, reopen your own resolved incident and cancel an open one, but not resolve it or edit a field. As a tenant admin, save a brand theme; an unreadable one is refused with the failing pair | A6-1…A6-7; A2-5, A2-6, A2-8; spike S3 |
| 3 | **S51** Requester widget v2 | On a plain host page (and a React, Angular, Vue, Svelte page), embed "my requests", "raise" and "request" elements, theme them with `--nava-*` and `::part()`, reopen a request | A2-1…A2-3, A2-10; spike S1 |
| 3 | **S52** Branded hosted portal with reopen and cancel | As a tenant admin, set the brand theme in the console with a live contrast preview; as the requester, see the portal in that brand and reopen or cancel a request | A2-5 (screen, client re-check), A2-6 (portal actions) |

S51 and S52 run in parallel: S51 lives in `widget/**` and `internal/embedbundle/**`, S52 in `console/**`.

**The one risk that matters most: the frontend queue.** Every console and widget task is `frontend-dev`, and PLAN-014's S47 to S49 already fill the Frontend Engineer's queue. S51 goes to the **Senior Software Engineer** (also `frontend-dev`) so it does not wait behind S48/S49. If both are busy, S51 slips; it is off the Epic 26 critical path, so nothing else waits on it.

**Second risk: authorisation correctness of the new op (I1, I5).** `transition` is the first op with an extra decision input. A mistake grants a requester a state change they should not have. It is built first (P8A2-03, Principal Software Engineer), alone in its PR, with A6's five tests and the property test that `GET …/transitions` and `POST` agree (A2 test 5) as acceptance criteria. Security reviews both P8A2-03 and P8A2-04.

**The hosted portal does not wait (A2-11).** S47 gains one prerequisite (the token JSON, P8A2-01) and one task (P8A2-02). P14-10 depends on P8A2-02. Everything else in A2 runs after S47 or beside it.

## Issue map

Stories are assigned to the Technical Lead under Epic 26 (TICK-29), in `backlog`. Tasks go to the Delivery squad with a role label, in `backlog`; P8A2-01 goes to the UX Design Lead directly (D-8A2-3); handbook tasks to the Technical Lead. Created 2026-12-09: stories S50 TICK-1399, S51 TICK-1400, S52 TICK-1401; tasks TICK-1402 to TICK-1413.

| Id | Issue | Story | Title | Role | Depends on |
|---|---|---|---|---|---|
| P8A2-01 | TICK-1402 | S47 | Tokens in Penpot `NAVA / Design System` (adds `line-height-*`, `shadow-*`), exported as one token JSON | UX Design Lead | none |
| P8A2-02 | TICK-1403 | S47 | `@nava/tokens` 1.0: one JSON → CSS properties, Tailwind v4 theme, widget fallbacks; contrast pairs; spike S2 | `frontend-dev` | P8A2-01; S46 merged to `main` |
| **S50** | TICK-1399 | | Requester actions and tenant theme: the API | story | S46 merged to `main` |
| P8A2-03 | TICK-1404 | S50 | ADR-010-A6: `transition` op in `authz` (`ValidOp`, `plan`, the decision with a target), `policycheck` voiding, `CompileRead` and P3-32 exclusions | `core-dev` | none (in S50) |
| P8A2-04 | TICK-1405 | S50 | `GET`/`POST /records/{entity}/{id}/transitions`, state-model `label`s, default Reopen/Cancel rules, client gate row | `backend-dev` | P8A2-03 |
| P8A2-05 | TICK-1406 | S50 | `tenant_theme`, `GET`/`PUT /tenant/settings/theme`, grammar + spike S3, contrast check, token-release gate; S50 kit | `backend-dev` | P8A2-04; S47 merged to `main` |
| P8A2-06 | TICK-1407 | S50 | Handbook update (S50) | Technical Lead | all S50 tasks |
| **S51** | TICK-1400 | | Requester widget v2 | story | S47 and S50 merged to `main` |
| P8A2-07 | TICK-1408 | S51 | Widget v2 module: spike S1, SSR-safe base, alias chain, `/embed/v2/`, `<nava-my-requests>`, `<nava-raise>`, embed docs | `frontend-dev` | none (in S51) |
| P8A2-08 | TICK-1409 | S51 | `<nava-request>`: timeline, composer, Details, actions; S51 kit | `frontend-dev` | P8A2-07 |
| P8A2-09 | TICK-1410 | S51 | Handbook update (S51) | Technical Lead | all S51 tasks |
| **S52** | TICK-1401 | | Branded hosted portal with reopen and cancel | story | S49 and S50 merged to `main` |
| P8A2-10 | TICK-1411 | S52 | Admin theme screen with contrast preview; portal applies the theme after sign-in | `frontend-dev` | none (in S52) |
| P8A2-11 | TICK-1412 | S52 | Portal Reopen/Cancel actions through the transitions routes; canary registration; S52 kit | `frontend-dev` | P8A2-10 |
| P8A2-12 | TICK-1413 | S52 | Handbook update (S52) | Technical Lead | all S52 tasks |

Changes to PLAN-014 issues: P14-10 (TICK-1382) `Depends on:` gains P8A2-02. P14-11 (TICK-1383, S47 handbook) gains P8A2-02 and the `system/design-system.md` token section.

## Task graph

```mermaid
flowchart LR
  ADR[ADR-007-A2 + ADR-010-A6<br/>ACCEPTED 0dfc330f2]:::done
  S46[S46 merged to main]
  subgraph S47[S47 portal, PLAN-014]
    U01[P8A2-01 Penpot tokens JSON<br/>UX Design Lead]
    T02[P8A2-02 nava/tokens + S2<br/>frontend-dev]
    P10[P14-10 portal screens + kit]
    P11[P14-11 handbook S47]
  end
  subgraph S50[S50 API]
    T03[P8A2-03 transition op<br/>core-dev]
    T04[P8A2-04 transitions routes<br/>backend-dev]
    T05[P8A2-05 theme API + S3 + gate + kit<br/>backend-dev]
    T06[P8A2-06 handbook S50]
  end
  subgraph S51[S51 widget v2]
    T07[P8A2-07 module + S1 + 2 elements<br/>frontend-dev]
    T08[P8A2-08 nava-request + kit<br/>frontend-dev]
    T09[P8A2-09 handbook S51]
  end
  subgraph S52[S52 branded portal]
    T10[P8A2-10 theme screen + apply<br/>frontend-dev]
    T11[P8A2-11 portal actions + kit<br/>frontend-dev]
    T12[P8A2-12 handbook S52]
  end
  S49[S49 merged to main]
  ADR --> U01 & T03
  S46 --> T02 & T03
  U01 --> T02 --> P10 --> P11
  T03 --> T04 --> T05 --> T06
  P11 -->|S47 merged| T05
  P11 -->|S47 merged| T07
  T06 -->|S50 merged| T07
  T07 --> T08 --> T09
  T06 -->|S50 merged| T10
  S49 --> T10
  T10 --> T11 --> T12
  classDef done fill:#bbf7d0,stroke:#15803d
```

**Critical path for A2:** S46 merged → P8A2-03 → P8A2-04 → (S47 merged) → P8A2-05 → P8A2-06 → S50 accepted → P8A2-07 → P8A2-08 → P8A2-09 → S51 accepted. S52 hangs off S49, which is PLAN-014's tail.

**Parallel from approval:** P8A2-01 starts at once (Penpot only). P8A2-03 starts when S46 is merged; it does not wait for S47.

## Sequence

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat %d %b
  title PLAN-008-A2 (agent-days; dates are guesses keyed off S46 and S47)
  section S47 additions
  P8A2-01 Penpot JSON        :u01, 2026-12-10, 1d
  P8A2-02 tokens + S2        :crit, t02, 2026-12-14, 2d
  section S50
  P8A2-03 transition op      :crit, t03, 2026-12-14, 3d
  P8A2-04 transitions routes :crit, t04, after t03, 3d
  P8A2-05 theme API + kit    :crit, t05, after t04, 3d
  P8A2-06 handbook, accept   :crit, t06, after t05, 1d
  section S51
  P8A2-07 module + S1        :crit, t07, after t06, 3d
  P8A2-08 nava-request + kit :crit, t08, after t07, 3d
  P8A2-09 handbook, accept   :crit, t09, after t08, 1d
  section S52 (after S49)
  P8A2-10 theme screen       :t10, 2027-01-11, 2d
  P8A2-11 actions + kit      :t11, after t10, 2d
  P8A2-12 handbook, accept   :t12, after t11, 1d
```

## Estimates

| Task | Range | Assumption |
|---|---|---|
| P8A2-01 | 0.5–1 day | Tokens already exist in the UX spec; this is moving them and the export |
| P8A2-02 | 1.5–3 days (**guess**) | S2 passes; +1 day if the Tailwind v4 theme has to be generated separately (S2 fail branch) |
| P8A2-03 | 2–3 days | Op plumbing plus five tests and the fuzz exclusion; no SQL |
| P8A2-04 | 3–4 days | Two routes on the existing pipeline, comment in the same transaction, labels, seed rules, about 30 integration cases plus a property test |
| P8A2-05 | 2.5–4 days (**guess**) | Migration, grammar with the S3 corpus, WCAG contrast in Go, the gate command; the kit for both halves |
| P8A2-07 | 3–5 days (**guess**) | S1 across four frameworks and three SSR hosts is the unknown; +2 days if one needs a thin wrapper |
| P8A2-08 | 2–3 days | One element on the `forms-core` model and the transitions read |
| P8A2-10 | 2–3 days | Screen on the S49 admin shell; the contrast function comes from `@nava/tokens` |
| P8A2-11 | 1.5–2 days | Two buttons on the transitions read, canary registration, kit |
| Handbook tasks | 0.5–1 day each | |

About 20–30 agent-days in total. No task needs a CPU slot: spikes S1–S3 are functional checks (ADR-007-A2 § Spikes).

## Interface contracts

**C1 · token JSON** (P8A2-01 → P8A2-02). One file, `tokens/src/nava.tokens.json`, in the W3C Design Tokens format that Penpot exports. Token paths `color.<name>`, `space.<n>`, `radius.<name>`, `font-size.<name>`, `font-weight.<name>`, `font-family.sans`, `line-height.<name>`, `shadow.<name>`, `border-width.<name>`, `motion.<name>`; every colour has a `light` and a `dark` value (`$extensions.mode`). The names are exactly ADR-007-A2 § Token names. P8A2-01 attaches the export to its issue; P8A2-02 commits it.

**C2 · `@nava/tokens` outputs** (P8A2-02 → P14-10, P8A2-05, P8A2-07, P8A2-10). The package `tokens/` (`@nava/tokens`, npm workspace) builds:
- `dist/tokens.css`: `:root { --nava-*: <light> }` and `[data-nava-theme="dark"] { … }`. Naming: path `a.b-c` → `--nava-a-b-c`.
- `dist/tailwind.css`: the Tailwind v4 `@theme` block that `ui/` imports in place of today's hand-written `ui/tokens.css`.
- `dist/fallbacks.ts`: `export const fallback: Record<TokenName, string>` (light defaults) for the widget's `var(--nava-x, <default>)`.
- `dist/names.json`: the sorted list of token names. A CI check fails when a name is removed or renamed without a major version bump (A2-4 "names are the contract").
- `src/contrast.ts`: `export const contrastPairs` (ADR-007-A2 § Theme, both ratio groups) and `export function checkContrast(values): {pair, ratio}[]` (WCAG 2.x relative luminance).
- `defaults.json`: the resolved light and dark values, which P8A2-05 reads through `go generate` (C4).

**C3 · `transition` decision** (P8A2-03 → P8A2-04). In `internal/authz`:
- `const OpTransition = "transition"`; `ValidOp` accepts it; a rule has `To []string`.
- `func AllowsTo(pol *Policy, p identity.Principal, r Row, to string) (policy string, trace []TraceStep, ok bool)`: plans `OpTransition` through the same `planRow`, then keeps rules whose `To` holds `to`. The name avoids `metadata.Compiled.AllowsTransition` (the edge check, unchanged; A6-2).
- `plan` for `read`, `write`, `internal` never returns a `transition` rule; `CompileRead` never renders one.
- `policycheck` voids the four malformed shapes of A6-3, and the A1 size caps count `To` entries.

**C4 · theme** (P8A2-05 → P8A2-10, P8A2-11).
- `GET /api/v1/tenant/settings/theme` → 200 `{light: {…}, dark?: {…}}` with `ETag`; an unset theme returns `{light: {}}` and an `ETag`.
- `PUT` (tenant admin; `If-Match`, `Idempotency-Key`) → 200 with the stored body and a new `ETag`; 403 non-admin; 412 stale; 428 missing `If-Match`; 422 `theme_invalid` `{token, reason}` for an allow-list or grammar miss; 422 `theme_contrast` `{mode, pair, ratio, required}`.
- The grammar's test corpus lives at `tokens/test/theme-corpus.json` (`{value, token, accept}`), read by the Go tests and by P8A2-10's TypeScript re-check, so both agree.
- Defaults come from `@nava/tokens` `defaults.json`, generated into `internal/tenantsettings/theme/defaults_gen.go`; CI fails on drift.
- `nava-themecheck --themes <dump.json>` re-runs the contrast check over stored themes against the current defaults (TA-C6). The `tokens` CI job runs it on the release fixtures and fails the build on a miss; the release checklist runs it on the production dump.

**C5 · transitions** (P8A2-04 → P8A2-07, P8A2-08, P8A2-11). Exactly ADR-007-A2 § Transitions and A2-8:
- `GET /api/v1/records/{entity}/{id}/transitions` (operationId `listRecordTransitions`) → 200 `[{to, label}]`, the label resolved from the request's `Accept-Language` (the API never sees the ID token): exact locale → language only → `en` → target state title. The portal sends `Accept-Language` from the ID token's `locale`, falling back to the browser locale; the widget sends the browser locale. The label is returned unchanged as JSON text; 404 for a record the caller cannot read (body identical to a missing id).
- `POST` (operationId `transitionRecord`) body `{to, comment?}`, `If-Match`, `Idempotency-Key` → 200 `{record_id, state, version}`; 400 `unknown_field`; 403 when no grant holds; 404; 409/412 as `PATCH`.
- Both call one Go function, `records.decideTransition(ctx, tx, before, to) bool`. `sdk/ts` is regenerated in the same PR.

**C6 · widget events and parts** (P8A2-07 → P8A2-08). ADR-007-A2 § Elements: the five events and their `detail` shapes, the `::part()` list, `href-template`. P8A2-07 puts them in `widget/src/v2/contract.ts` with a test that the README table matches; P8A2-08 uses them unchanged.

## Files each story is expected to change

| Story | Files and packages |
|---|---|
| S47 (added by P8A2-02) | `tokens/**` (new), root `package.json` + lock (workspace entry), `ui/tokens.css` → generated import, `ui/src/styles.css`, `Taskfile.yml` (`tokens:*`), `.github/workflows/ci.yml` (`tokens` job). S47 already had `widget/src/**`; P8A2-02 adds no widget file. |
| S50 | `internal/authz/**`, `internal/policycheck/**` (or wherever the checker lives), `internal/records/**` (pipeline, `decideTransition`), `internal/metadata/**` (transition `label`), `internal/metadata/templates/**` (`incident.json`: `cancelled` state and edges), `internal/server/**` (two route files, client gate), `internal/onboard/acl.go` (default rules), `internal/tenantsettings/**` (theme), `db/migrations/*` (one pair), `db/grants.yaml`, `db/audited-tables.yaml`, `internal/tenancy/isolation/**` (registry entry), `cmd/nava-themecheck/**`, `tokens/test/theme-corpus.json`, `api/openapi.yaml`, `api/paths/**`, `api/errors.yaml`, `api/CHANGELOG.md`, `sdk/ts/**`, `.github/workflows/ci.yml` (`nava-themecheck` in the `tokens` job), Bruno collection, `docs/acceptance/S50/**` |
| S51 | `widget/**`, `internal/embedbundle/**`, `internal/server/server.go` (the `/embed/v2/` mount), `docs/embedding/**`, `docs/acceptance/S51/**` |
| S52 | `console/src/admin/theme/**`, `console/src/portal/**`, `console/src/app/routes.tsx`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S52/**` |

**Overlaps and ordering.**
- S50 overlaps S46 (`internal/server/**`, `internal/onboard/**`, `internal/tenantsettings/**`, `api/openapi.yaml`, `sdk/ts/**`; TICK-1393 is in progress) → S50's branch is created after S46 merges to `main`.
- S50 does not overlap S47. P8A2-05 reads `tokens/` output, so it starts after S47 merges; the story branch merges `main` first.
- S51 overlaps S47 (`widget/**`) and needs S50's routes in `sdk/ts` → after both merge. It does not overlap S48/S49 (`console/**`, `ui/**`), so it runs beside them.
- S52 overlaps S48 and S49 (`routes.tsx`, i18n, e2e; PLAN-014 D-14-4) and needs S50's routes → after S49 and S50 merge.
- Checked on 2026-12-09: no other open story touches these paths. The parked ADR-012 stories are in `backlog` and are checked when released.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-8A2-1** | **Tokens go into S47, not into a new story.** A2-11 says tokens land "with or before the portal's styling", and S47 is the portal story. A separate tokens story would either delay S47 or run beside it on the same `ui/` files. P8A2-02 replaces P14-01's hand-written `ui/tokens.css` with the generated file and keeps the visual output the same (the S46 axe and screenshot checks stay green). |
| **D-8A2-2** | **ADR-010-A6 is its own task (P8A2-03, `core-dev`).** It is the core authorisation engine, owned by the Principal Software Engineer, and it is independently mergeable: the op is inert until a route uses it. Folding it into P8A2-04 would mix the engine and an API in one PR with two reviewers. |
| **D-8A2-3** | **P8A2-01 is assigned to the UX Design Lead**, not the Delivery squad. It is Penpot work that only that agent does, and the ADR names it as the step before S2. It is the only task here outside the squad. |
| **D-8A2-4** | **Transitions and the theme API share one story (S50).** Both are backend, both edit `api/openapi.yaml`, `sdk/ts` and `internal/server/**`, so as two stories they would run one after another anyway. One story saves an acceptance run and a handbook task. Both halves are tryable from Bruno. |
| **D-8A2-5** | **The theme screen and the portal actions wait for S49 (S52).** The theme screen sits in the admin console, which S49 builds, and console stories run in series (D-14-4). Putting it earlier would either build an admin shell twice or delay S48/S49, which are on the Epic 26 critical path. The theme API (S50) is usable and testable before then. Trigger to revisit: the owner asks for theming before S49 is accepted; then P8A2-10 builds a minimal settings route instead. |
| **D-8A2-6** | **Spikes run first inside the task that builds the thing, with the ADR's fail branch** (precedent D-14-2). S2 in P8A2-02 (fail → generate the three outputs separately from the JSON, same task). S3 in P8A2-05 (fail → narrow the grammar, same task; a narrower grammar needs no amendment because the ADR fixes only the upper bound). S1 in P8A2-07 (fail → a thin wrapper for the failing framework only, inside P8A2-07; its estimate grows by up to 2 days, recorded on the issue). Each posts its result on its issue before the rest of the work. None needs a CPU slot. |
| **D-8A2-7** | **The S50 kit is in P8A2-05**, the last S50 task. The cross-tenant and isolation tests (A2 test 3, A6 test 4, theme isolation) are acceptance criteria of P8A2-03, P8A2-04 and P8A2-05, with the Security & Multi-Tenancy Reviewer as reviewer, as in PLAN-014-E1. No separate security task. |
| **D-8A2-8** | **"Cancel request" adds a `cancelled` state.** `internal/metadata/templates/incident.json` has `new, in_progress, resolved, closed` and no cancel state. P8A2-04 adds `cancelled` and the edges `new→cancelled` and `in_progress→cancelled` to that template; the "Cancel request" rule is `to: [cancelled]`, `where: state in [new, in_progress]`. A test checks that `onboard.DefaultIncidentRules` passes `policycheck` against the template's published state model (a `to` naming a missing state would void the rule and fail every new tenant's incident ACL closed, A6-3). **Existing tenants are not changed:** `PublishDefaultIncident` uses `PublishIfNone`, so tenants that already have a policy do not get Reopen/Cancel; that is configuration their admin adds (I8), not a gap. The S50 kit uses a freshly onboarded tenant. |
| **D-8A2-9** | **The origin gate gets its own CI-E row** in P8A2-04 (A2 § Security): `transitions` GET and POST with a widget-client token from a disallowed origin → 403 `origin_not_allowed`; a disabled client → 403 `client_not_enabled`. Comments, history, `me` and list already have rows; P8A2-04 checks they still pass. |
| **D-8A2-10** | **The token release gate (TA-C6) is a build check plus a checklist step.** CI runs `nava-themecheck` over the release fixtures on every `tokens/` change. The production dump check is an item in `docs/quality/release-checklist.md`, owned by the Quality, Testing & CI Advisor; CI cannot read production. |
| **D-8A2-11** | **No grooming meeting** (precedent D-14-11, D-14E1-6). Both ADRs carry their test lists and were reviewed in two rounds by the Technical Architect, Security and UX. The Solution Architect's plan verdict is the check. The comprehension Goldfish runs on each new story and the readiness Goldfish on each task before release. |
| **D-8A2-12** | **Release on approval.** P8A2-01 moves to `todo`. P8A2-02 is released with S47 (it needs S46 merged). S50 leaves `backlog` when S46 is merged to `main`, and P8A2-03 moves to `todo` then. S51 and S52 stay in `backlog` until their `Depends on` stories merge. |
| **D-8A2-13** | **Handbook.** S47 (P14-11): `system/design-system.md` gets the `@nava/tokens` section (one source, three outputs, naming, versioning). S50: `system/core-acl.md` and `system/access-api.md` (the `transition` op), `system/core-write-pipeline.md` (the state-only update), the API pages for both route pairs, the database page for `tenant_theme`, `security/11-host-apps.md` (RR1 re-rating, `AR-TICK-1397-01`, origin gate row). S51: the widget pages (`system/` embedding page, v2 elements, parts, events, aliases, `/embed/v2/`). S52: `system/console-portal.md` and `-admin.md` (theme). Each story page and `stories.yaml` entry as usual. |

## The cut, said out loud

- **Attachments** (A2-9). No attachments UI anywhere until its own ADR's API ships. **That ADR is not opened.** Owner: CTO to route to the Solution Architect; inputs `docs/adr/ADR-007/A2/critique/security-round1.md` § D6 and TA-8. Trigger for a plan: that ADR accepted.
- **Theming the pre-sign-in page** (UX G8). Needs an unauthenticated, host-keyed read: a new way to derive the tenant and its own security review. Trigger: the owner asks for it.
- **"Records I may move to X" lists** (A6-6). No SQL form for `transition`. Trigger: a screen needs such a list.
- **Status tones beyond open and closed** (RR-A2-2). Trigger: state categories on the state model.
- **Removing `/embed/v1/` and the v1 aliases.** Stays served for one major version (A2-10). Trigger: widget 3.0 planning.
- **The iframe option** stays the planned answer to RR1 if a tenant reports a compromised host script. Not built.
- **Nothing from I1 to I9 is cut.** I1/I2/I3: `tenant_theme` with `ENABLE` + `FORCE` RLS and the isolation registry entry in P8A2-05; cross-tenant 404s in P8A2-04. I4/I7: `If-Match` and `Idempotency-Key` on both writes. I5: the one `plan`/`policycheck` in P8A2-03. I6/I9: transitions go through the pipeline and outbox (A2 test 6 in P8A2-04). I8: rules, labels and themes are configuration; one migration. ADR-007-A2 tests 1–10 and ADR-010-A6 tests 1–5 are each placed: A6 1–5 in P8A2-03; A2 1–8 in P8A2-04; A2 9 in P8A2-05 (server theme checks), P8A2-10 (theme-value client re-check) and, for "label markup renders literally", P8A2-08 and P8A2-11 where labels render (SEC-S3), with P8A2-04 asserting the server returns the label unchanged as JSON text; A2 10 in P8A2-07 and P8A2-08.

## Open items

| Item | Owner | Needed for |
|---|---|---|
| Plan verdict | Solution Architect | Releasing P8A2-01 and the stories |
| Attachments ADR opened | CTO (routes it), Solution Architect (writes it) | Any attachments UI |
| Token JSON in Penpot | UX Design Lead (P8A2-01) | P8A2-02 |
| Production theme dump for the release gate | Quality, Testing & CI Advisor (release checklist) | The first `@nava/tokens` release after a tenant saves a theme |
