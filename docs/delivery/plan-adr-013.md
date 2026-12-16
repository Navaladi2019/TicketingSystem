---
type: plan
id: PLAN-014
title: Implementing ADR-013 (platform console, Epic 26 milestone 1)
adr: "[[ADR-013-console-frontend-stack]] (ACCEPTED 2026-12-08, TICK-1366; docs PR #1169, `main` at `f34a9ad54`)"
issue: TICK-1368 (plan), TICK-1366 (design record), TICK-29 (Epic 26), TICK-1367 (UX boards and spec)
status: DRAFT, awaiting the Solution Architect's plan verdict
date: 2026-12-08
owner: Technical Lead
---

# PLAN-014: ADR-013, the platform console

## Summary

**What ships, and in what order.** Four stories under Epic 26 (TICK-29), run one after another because they share the console's router, navigation and message catalog (D-14-4).

| Order | Story | What the human can try | ADR-013 |
|---|---|---|---|
| 1 | **S46** Console foundation | Open the console, sign in through Keycloak, see your name and tenant, sign out; a second tab signs out too | D1, D2, D3, D4, D5 (API, canary harness), D6, D7; spikes S1, S2 |
| 2 | **S47** Requester portal | Raise an incident from the tenant's published form, see it in "My requests", follow its public comments and history | D1 (`forms-core`), D8 portal; spike S3 |
| 3 | **S48** Fulfiller workspace | Take an incident from the queue, assign it to yourself, add a work note, resolve it | D8 workspace, D5 canary on record screens |
| 4 | **S49** Admin console | Look at entity types and backfill progress, edit access rules, ask the explainer, read the audit timeline, download an export | D8 admin, D5 full canary walk, CR-AUDIT-1 |

S47 + S48 together meet Epic 26's first acceptance criterion (a seeded requester raises an incident, a seeded fulfiller works it to resolved). S49 meets CR-AUDIT-1. The epic's other criteria (public API only, accessibility, masked fields never in the browser) are CI gates built in S46 and extended by every later story.

**The one risk that matters most: spike S2.** It decides whether UI SDK `0.1.0-beta.24` plus the generated shadcn/ui `ui-sdk` components render under the exact D4 CSP with zero `<style>` elements. If UI SDK itself breaks the CSP, D4 needs a per-response nonce (an amendment that changes the serving task). It therefore runs first, inside the task that builds `ui/` (P14-01), and the serving task (P14-03) waits for it. Unblock owner: Technical Lead, with the Solution Architect for an amendment.

**Second risk: the realm change (N1).** Moving every password-grant caller from `nava-web` to `nava-test` touches acceptance kits, Bruno files, compose test cases and Go stack tests across the repo. It is mechanical but wide, and a miss turns CI red on unrelated stories. It is one task (P14-02) with one PR, started on day one so it lands before any other story branches from `main`.

**Third risk: one Frontend Engineer.** Every screen task is `frontend-dev`. The critical path is that agent's queue (P14-01 → P14-05 → P14-09 → P14-10 → P14-12 → P14-13 → P14-15 → P14-16). Backend, QA and Security work runs alongside it. If the queue becomes the bottleneck, the Senior Software Engineer (also `frontend-dev`) takes P14-09 (`forms-core`) and the admin task P14-15.

## Issue map

All created in `backlog` on 2026-12-08. Stories are assigned to the Technical Lead under Epic 26 (TICK-29); tasks to the Delivery squad with their role label; handbook tasks to the Technical Lead. Stories TICK-1369 to TICK-1372, tasks TICK-1373 to TICK-1390 (note: P14-04 is TICK-1375 and P14-03 is TICK-1376).

| Id | Issue | Title | Role |
|---|---|---|---|
| **S46** | TICK-1369 | Console foundation: sign in, see who you are, sign out | story |
| P14-01 | TICK-1373 | npm workspaces and `@nava/ui` design system: tokens, vendored shadcn/ui `ui-sdk` components, Tailwind build, lint gates (CI-C2, CI-C15), spike S2 | `frontend-dev` |
| P14-02 | TICK-1374 | Keycloak realm for the console: PKCE S256, refresh rotation, session limits, `nava-test` client, password-grant callers moved (N1), CI-C11, CI-C12, CI-C14, spike S1 | `backend-dev` |
| P14-03 | TICK-1376 | `internal/consolebundle`: serve the console from `nava-core` with the D4 CSP, cache rules, `config.json` and SPA fallback (CI-C6) | `backend-dev` |
| P14-04 | TICK-1375 | Console read APIs: `GET /principals`, `GET /entity-types/{key}/capabilities`, `Me.display_name` and `Me.tenant_display_name`, `principals.display_name` (CI-C9, CI-C13) | `backend-dev` |
| P14-05 | TICK-1377 | Console shell and sign-in: `console/` app, in-memory OIDC session, nav shell, shared states, i18n catalog, `console` CI job | `frontend-dev` |
| P14-06 | TICK-1378 | Console guard suite: HAR contract (CI-C1), storage scan (CI-C3), logout and switch (CI-C4), axe and keyboard (CI-C7), air-gap (CI-C10), three engines, S46 kit | `qa` |
| P14-07 | TICK-1379 | Browser canary harness for field masks (CI-C5), with both negative fixtures | `security` |
| P14-08 | TICK-1380 | Handbook update (S46) | Technical Lead |
| **S47** | TICK-1370 | Requester portal: raise and follow a request | story |
| P14-09 | TICK-1381 | `@nava/forms-core` extracted from the widget, spike S3 | `frontend-dev` |
| P14-10 | TICK-1382 | Portal screens: raise, my requests, request view with public comments and history; portal journey (CI-C8) and S47 kit | `frontend-dev` |
| P14-11 | TICK-1383 | Handbook update (S47) | Technical Lead |
| **S48** | TICK-1371 | Fulfiller workspace: pick up, note, resolve | story |
| P14-12 | TICK-1384 | Workspace queue: TanStack data table, cursor paging, filters, counts, `field_not_ready` | `frontend-dev` |
| P14-13 | TICK-1385 | Workspace ticket page: edit with `If-Match`, assign to me, move to my group, resolve, work notes, history; fulfiller journey (CI-C8) and S48 kit | `frontend-dev` |
| P14-14 | TICK-1386 | Handbook update (S48) | Technical Lead |
| **S49** | TICK-1372 | Admin console: entity types, access rules, explainer, audit | story |
| P14-15 | TICK-1387 | Admin: entity types with backfill progress, access rules editor, access explainer | `frontend-dev` |
| P14-16 | TICK-1388 | Admin: audit timeline and export download (31-day cap); S49 kit | `frontend-dev` |
| P14-17 | TICK-1389 | Full-console canary walk: every M1 screen and the export body as the masked role (CI-C5 final) | `security` |
| P14-18 | TICK-1390 | Handbook update (S49) | Technical Lead |

## Task graph

```mermaid
flowchart LR
  subgraph S46[S46 foundation]
    T01[P14-01 ui + S2<br/>frontend-dev]
    T02[P14-02 realm + S1 + N1<br/>backend-dev]
    T03[P14-03 consolebundle CSP<br/>backend-dev]
    T04[P14-04 principals, capabilities, Me<br/>backend-dev]
    T05[P14-05 shell + sign-in<br/>frontend-dev]
    T06[P14-06 guard suite + kit<br/>qa]
    T07[P14-07 canary harness<br/>security]
    T08[P14-08 handbook<br/>TL]
  end
  subgraph S47[S47 portal]
    T09[P14-09 forms-core + S3<br/>frontend-dev]
    T10[P14-10 portal screens + kit<br/>frontend-dev]
    T11[P14-11 handbook<br/>TL]
  end
  subgraph S48[S48 workspace]
    T12[P14-12 queue<br/>frontend-dev]
    T13[P14-13 ticket page + kit<br/>frontend-dev]
    T14[P14-14 handbook<br/>TL]
  end
  subgraph S49[S49 admin]
    T15[P14-15 types, access, explainer<br/>frontend-dev]
    T16[P14-16 audit, export + kit<br/>frontend-dev]
    T17[P14-17 full canary walk<br/>security]
    T18[P14-18 handbook<br/>TL]
  end
  T01 --> T03
  T01 & T02 & T03 & T04 --> T05
  T05 --> T06 & T07
  T06 & T07 --> T08
  T08 -->|S46 merged to main| T09
  T09 --> T10 --> T11
  T11 -->|S47 merged| T12
  T12 --> T13 --> T14
  T14 -->|S48 merged| T15
  T15 --> T16 --> T17 --> T18
```

**Critical path:** P14-01 (with S2) → P14-03 → P14-05 → P14-06 / P14-07 → P14-08 → S46 accepted → P14-09 → P14-10 → P14-11 → S47 accepted → P14-12 → P14-13 → P14-14 → S48 accepted → P14-15 → P14-16 → P14-17 → P14-18 → S49 accepted.

**Parallel from approval:** P14-01, P14-02 and P14-04 have no dependency and start together (frontend, backend; P14-02 and P14-04 are both `backend-dev`, so the second waits for a free slot or goes to the Principal Software Engineer if the Senior Software Engineer is busy).

## Sequence

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat %d %b
  title PLAN-014 (agent-days; S2 and N1 are guesses)
  section S46
  P14-01 ui + S2            :crit, t01, 2026-12-09, 3d
  P14-02 realm + S1 + N1    :t02, 2026-12-09, 3d
  P14-04 read APIs          :t04, 2026-12-09, 3d
  P14-03 consolebundle      :crit, t03, after t01, 2d
  P14-05 shell + sign-in    :crit, t05, after t03, 4d
  P14-06 guards + kit       :crit, t06, after t05, 3d
  P14-07 canary harness     :t07, after t05, 3d
  P14-08 handbook, accept   :crit, t08, after t06, 1d
  section S47
  P14-09 forms-core + S3    :crit, t09, after t08, 2d
  P14-10 portal + kit       :crit, t10, after t09, 4d
  P14-11 handbook, accept   :crit, t11, after t10, 1d
  section S48
  P14-12 queue              :crit, t12, after t11, 3d
  P14-13 ticket page + kit  :crit, t13, after t12, 4d
  P14-14 handbook, accept   :crit, t14, after t13, 1d
  section S49
  P14-15 types, access      :crit, t15, after t14, 3d
  P14-16 audit, export + kit:crit, t16, after t15, 3d
  P14-17 canary walk        :crit, t17, after t16, 2d
  P14-18 handbook, accept   :crit, t18, after t17, 1d
```

**Estimates.** About 30 to 45 agent-days end to end, driven by the single frontend queue and by CI and review rounds, not by code size. S46 is 10 to 14 days (P14-01 with S2 is a guess: 2 to 5 days, depending on how much of the generated source needs hand fixes). P14-02 is 2 to 4 days, a guess driven by how many password-grant callers exist (about 30 files hold the password grant; `nava-web` appears in about 235). Each screen task is 1 to 2 runs. No task needs a CPU slot (ADR-013: the spikes need none; S1's reload p95 is "a handful of loads" on the dev stack).

## Interface contracts

**C1 · `@nava/ui` public surface** (P14-01 → P14-05, P14-10, P14-12, P14-13, P14-15, P14-16). `ui/` exports, from `ui/src/index.ts`: the vendored shadcn/ui `ui-sdk` components (`Button`, `Input`, `Field`, `Select`, `Combobox`, `DatePicker`, `Dialog`, `Drawer`, `DropdownMenu`, `Tabs`, `Toast`, `Tooltip`, `Pagination`, `Timeline`, `Sidebar`, `Sheet`, `Checkbox`, `Table`), a `DataTable` wrapper (TanStack Table recipe with `manualPagination`, `manualSorting`, a `cursor` / `onNextPage` / `onPrevPage` paging prop pair and a `total` that accepts the SDK's `describeTotal` result), and `ui/tokens.css`. Screens import only from `@nava/ui`, never `@ui-sdk/*` (CI-C2). A component a screen needs that `ui/` does not have is added to `ui/` in that screen's task, through `npx shadcn@4.24.1 add`, unchanged-then-adapted commits.

**C2 · console session** (P14-05 → every screen task, P14-06, P14-07). `console/src/auth/session.ts` exports `getToken(): Promise<string>` (passed to `@nava/sdk` as its token provider), `signIn(returnPath)`, `signOut()`, `switchTenant()` and a `useSession()` hook returning `{me, tenantName, timeZone}`. Screens never read a token. The query client is created in `console/src/app/query.ts` and is the only cache; `signOut` and `switchTenant` clear it.

**C3 · read APIs** (P14-04 → P14-05, P14-10, P14-12, P14-13, P14-15, P14-16). Exactly as ADR-013 "`GET /api/v1/principals` contract", D5 and the API test scenarios table. In `api/openapi.yaml`: `GET /api/v1/principals` (operationId `listPrincipals`, query `id` as a comma-separated list, max 100), `GET /api/v1/entity-types/{key}/capabilities` (operationId `getEntityTypeCapabilities`, response `{ops: string[], readable: string[], writable: string[]}`; `ops` values are the ACL operation names already in `openapi.yaml`, plus `internal` for work notes), and `Me.display_name` (string, nullable), `Me.tenant_display_name` (string) and `Me.tenant_time_zone` (string, required, never null; ADR-013-E2). The SDK (`sdk/ts`, `task sdk:gen`) is regenerated in the same PR. A screen that needs a further field asks for an additive OpenAPI change in its own task, never a private endpoint (D2).

**C4 · canary harness** (P14-07 → P14-10, P14-13, P14-15, P14-16, P14-17). `console/e2e/canary/` exports `seedCanary(stack)` (a tenant with the masked role, the field `secret` = `CANARY-M-<uuid>` and `visible` = `CANARY-V-<uuid>` on a record, its history, an audit diff and the export range), `registerScreen(name, path, steps)` and the walk. Every screen task registers each screen it adds, and the walk must stay green. The negative fixtures ("mask removed", "record not loaded") stay in the suite and must keep turning it red.

**C5 · realm** (P14-02 → P14-05, P14-06, every acceptance kit). Public client `nava-web` (PKCE S256 required, no password grant) is the only browser client. Tests and kits that need a password grant use `nava-test`, present only in `deploy/compose/keycloak/import/realm-nava.json` (dev and CI), never in the production template. The console's redirect URI on the dev stack is `http://localhost:<core port>/*` in the dev template only.

## Files each story is expected to change

| Story | Files and packages |
|---|---|
| S46 | root `package.json` + `package-lock.json` (npm workspaces `sdk/ts`, `widget`, `ui`, `forms-core`, `console`), `ui/**`, `console/**`, `internal/consolebundle/**`, `cmd/nava-core/**` (mount), `internal/server/**` (route registration, `principals*.go`, `capabilities*.go`, `me*.go`), `internal/authz/**` (exported capability helper, no rule change), `internal/groupsync/**` (writes `display_name`), `db/migrations/*` (one new file), `internal/tenancy/isolation/**` (two registry entries), `api/openapi.yaml`, `sdk/ts/**` (regenerated), Bruno collection, `deploy/compose/keycloak/import/*.json`, production realm template, `internal/identity/keycloak/hostclient.go`, `internal/identity/contracttest/**`, every password-grant caller (acceptance tools, Bruno, `deploy/compose/test/cases/*`, `internal/identitystack/*_test.go`, `internal/audit/**/*_test.go`), `Taskfile.yml` (`console:*`), `.github/workflows/ci.yml` (`console` job), `docs/pins.md`, `docs/acceptance/S46/**` |
| S47 | `forms-core/**`, `widget/src/**` (imports `forms-core`), `console/src/portal/**`, `console/src/app/routes.tsx`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S47/**` |
| S48 | `console/src/workspace/**`, `ui/**` (components added on demand), `console/src/app/routes.tsx`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S48/**` |
| S49 | `console/src/admin/**`, `ui/**` (on demand), `console/src/app/routes.tsx`, `console/src/i18n/**`, `console/e2e/**`, `docs/acceptance/S49/**` |

**Overlaps and how they are ordered.** S47, S48 and S49 all touch `console/src/app/routes.tsx`, the message catalog and `console/e2e/**`, and all need S46: **they run one after another** (D-14-4), each branching from `main` after the previous story merged. Open work elsewhere: TICK-646 (`in_review`, governed indexes) does not touch any S46 path except possibly `api/openapi.yaml`; whichever merges second rebases. The parked ADR-012 stories (S36 to S45) are in `backlog` and are checked when released.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-14-1** | **shadcn/ui style: `nova`** (the registry items `ui-sdk-nova` that the Solution Architect and Technical Architect checked on 2026-12-08). Generated with `npx shadcn@4.24.1 add <item>` on base `ui-sdk`, style `nova`. Changing the style later is a regeneration PR in `ui/`, not an ADR change. |
| **D-14-2** | **The spikes run inside the task that builds the thing, first, with a stop rule.** S2 is the first step of P14-01, S1 of P14-02, S3 of P14-09. Each task posts the spike result on its issue before the rest of the work. If the result is the ADR's "amendment" branch (S2: a CSP violation from UI SDK itself; S1: a two-org user gets no single-org token), the task stops, sets itself `blocked` and the Technical Lead asks the Solution Architect for the amendment; the task resumes after it. A result with a non-amendment fix (S2: a type error or a shadcn component that injects `<style>`; S1: a realm attribute) is fixed inside the same task. No separate spike issues. |
| **D-14-3** | **Release on approval.** The owner promoted Epic 26 on 2026-12-08 (TICK-29), and TICK-1366 asks for the plan to start the walking skeleton. On `PLAN VERDICT: APPROVED`, S46 leaves `backlog` and P14-01, P14-02 and P14-04 move to `todo`. S47 to S49 stay in `backlog` until the story before them is accepted and merged. |
| **D-14-4** | **The four stories are serial** (one exception: D-14-15). They share `console/src/app/routes.tsx`, the message catalog and the e2e tree, and one Frontend Engineer builds all screens. Splitting screens by area into parallel stories would only buy merge conflicts. |
| **D-14-5** | **The canary check is built early and grows with the screens.** P14-07 builds the harness in S46 against a test-only page that loads a record through the SDK, with both negative fixtures (C4). Every screen task registers its screens. P14-17 is the final walk over every M1 screen and the export body, and it is the I5 sign-off for Epic 26. |
| **D-14-6** | **API gaps from the UX spec (TICK-1367).** G1 (names): in, `GET /principals` (P14-04). G3 (what can I do): in, `capabilities` (P14-04). G4 (types I may create): in, through `capabilities` per type, N+1 as ADR-013 §6 says (revisit trigger: a second raisable type). G2 (group directory), assigning to any person or group and people search: **deferred** by ADR-013 D8 (trigger: the first tenant workflow that needs cross-group routing). G5 (free-text search), G7 (ACL dry-run): **deferred** (trigger: the owner asks for search or for a dry-run; each needs its own API design). G6, G8, G9, G10: deferred as the UX review recorded, interims in the spec. "My requests" assumes `requester` is filterable on every portal type (UX review note 3); P14-10 verifies it on the seeded Incident type and reports if not. |
| **D-14-7** | **N1 lands as one PR on day one (P14-02).** Every password-grant call on `nava-web` moves to `nava-test` in the same PR as the realm change, with a grep gate in CI (`grant_type=password` together with `client_id=nava-web` fails the build) so no later story reintroduces it. Old recorded evidence under `docs/acceptance/*/evidence/` is not rewritten. |
| **D-14-8** | **The run view screen (PLAN-013 D-13-7) is not in this plan.** Its trigger ("an admin-console story is planned") fires now, but the run view API (S39, TICK-1332) is parked in `backlog` behind the owner's go-ahead on ADR-012. New trigger: S39 accepted; then the screen is a task under a new Epic 26 story. Recorded on TICK-1327. |
| **D-14-9** | **The manual screen-reader pass (D6: NVDA and VoiceOver, each release) is a release checklist item, not a CI job.** Owner: Quality, Testing & CI Advisor, in `docs/quality/release-checklist.md` (P14-06 adds the item). No agent runtime here has a screen reader; the first pass needs the owner (vknavaladi) or a runner with one. Flagged in open items. |
| **D-14-10** | **The UX boards are the screen spec.** Each screen task names its Penpot frames (`Flow / Screen / State`, files `Requester Portal`, `Fulfiller Workspace`, `Admin Console`, `Design System`) and `epic26-ux-spec.md` (Final, on TICK-1367). Where a frame shows a name the API cannot supply, the task builds the G1 interim ("You" plus a short id) as the fallback for a `null` `display_name`. |
| **D-14-11** | **No grooming meeting** (precedent D-12-9, D-13-12). The ADR has the test list (CI-C1 to CI-C15) and the API scenarios, reviewed in two rounds by the Technical Architect and Security. The Solution Architect's plan verdict is the check. The comprehension Goldfish runs on each story and the readiness Goldfish on each task before release. |
| **D-14-12** | **S46 has seven tasks plus the handbook (eight).** Reason: it is the foundation for four roles (frontend, backend, QA, Security), and each of the seven is a different subsystem or owner. Folding P14-03 into P14-04 or P14-06 into P14-05 would put two subsystems and two reviewers in one PR. |
| **D-14-13** | **Handbook.** S46: new pages `system/console.md` (what the console is, how it is served, CSP), `security/console-sign-in.md` (PKCE, in-memory tokens, rotation, logout, `nava-test`), `system/design-system.md` (tokens, `@nava/ui`, shadcn/Tailwind rules, Penpot `Design System` file); the database page for `principals.display_name`; the API pages for the three reads; `adr/adr-013.md` gets the plan pointer (this plan's PR). S47 to S49: one page per area (`system/console-portal.md`, `-workspace.md`, `-admin.md`) linking the Penpot files. Each story page and `stories.yaml` entry as usual. |
| **D-14-14** | **Epic 27 boundary.** The agent bridge, `@ui-sdk/web`, Preferences and the CDN loader stay out (ADR-013 D1); CI-C15 and the ESLint ban enforce it from P14-01. Approval and SLA views (Epic 26 scope "as Epic 20 lands") are not in this plan; trigger: Epic 20's first story is accepted. |
| **D-14-15** | **S49 runs alongside S76 and S51: a one-time exception to D-14-4** (CTO, TICK-1372, 2026-12-11). S49's screens are almost all new code in `console/src/admin/`, and waiting would also hold up S52 and S61. Conditions: (1) S49 only adds code to `console/src/i18n/en.json`, `console/src/routes/router.tsx`, `console/e2e/`, `console/test/component/harness.tsx`, `sdk/ts/src/{client,index}.ts` and `sdk/ts/test/client.test.ts`; any other overlap needs a new decision. (2) "Copy id" is built last: nothing under `console/src/workspace/` changes until S76 is in `main` and merged into the S49 branch. (3) The category picker for masks moves to S61 (TICK-1472); until then the rules editor keeps and shows a mask on a field it doesn't recognise, with a component test in TICK-1387. (4) S60 extends the hidden-field check to the category forms (TICK-1467), because S49 now goes before S60 (D-15-4). (5) Each later story to reach `main` merges `main` and re-runs full CI before its verdict, covering the SDK, console, widget and canary walk. |

## The cut, said out loud

- **Assign to any person or group, people search, a group directory** (ADR-013 D8, UX G2): the workspace offers "Assign to me" and "Move to one of my groups" only. Trigger: the first tenant workflow that needs cross-group routing.
- **Free-text record search (G5) and an ACL dry-run (G7).** Trigger: the owner asks for either; each needs an API design first.
- **Tenant-visible diagnostics** (ADR-013 D9). Trigger: the first tenant-callable diagnostics endpoint, or an M1 support case needing a run history.
- **The AI run view screen** (D-14-8). Trigger: S39 accepted.
- **Approval and SLA views.** Trigger: Epic 20's first story accepted.
- **Translations beyond `en`, tenant labels** (TICK-899 parked). Trigger: the first non-`en` tenant or M2 planning.
- **Live updates.** The open record refetches on focus and every 30 s; there is no push channel.
- Nothing from I1 to I9 is cut. Every CI case is placed: C2, C15 in P14-01; C11, C12, C14 in P14-02; C6 in P14-03; C9, C13 in P14-04; C1, C3, C4, C7, C10 in P14-06; C5 in P14-07 and P14-17 (and every screen task); C8 in P14-10 and P14-13.

## Open items

| Item | Owner | Needed for |
|---|---|---|
| Plan verdict | Solution Architect | Releasing S46 |
| An amendment if S2 or S1 hits its amendment branch (D-14-2) | Solution Architect, with the Technical Architect | P14-03 or P14-05 |
| First NVDA / VoiceOver pass (D-14-9) | Owner (vknavaladi), or a runner with a screen reader | The first release that ships the console |
| TICK-1367 closing (Penpot links for Requester Portal and Design System, three spec notes) | UX Design Lead | P14-09 onward (S46 does not need it) |
