---
type: rfc
id: RFC-031
title: D13 frontend stack and platform console architecture (Epic 26, Milestone 1)
status: DRAFT (rev 0)
date: 2026-12-08
issue: TICK-1366
target-adr: ADR-013 (assumed next free number; highest in docs/adr/ is ADR-012)
author: Solution Architect
reviewers: Technical Architect (critique), UX Design Lead, Security & Multi-Tenancy Reviewer
supersedes: none
---

# RFC-031: The platform console — frontend stack, sign-in, serving and field-mask safety

> **Invariants source.** The project description has no invariants (it is empty). The CTO's brief speaks of "eight invariants"; the repo has **nine**, I1–I9 in [[ADR-001-platform-blueprint]] §1 (I8 as amended by ADR-012 D12). This RFC is checked against those nine. If a separate list of eight exists, the invariant check below is incomplete until someone points me at it.

**What changes:** we choose how the platform's own browser screens are built and shipped: the requester portal, the fulfiller workspace and the admin console. One web app ("the console") with three areas.
**Why:** the Milestone 1 backend is almost done and nobody can use it without a screen. Epic 26 cannot be planned until this choice is an accepted ADR.
**What you'll see when it's done:** a seeded requester signs in, raises an incident and follows it; a seeded fulfiller picks it from a queue, adds a work note and resolves it; an admin opens entity types, access rules, the access explainer and the audit timeline. All of it is served by the existing `nava-core` binary, with no new container.
**Codes used below:** D1–D8 are this RFC's decisions. I1–I9 are the platform invariants. SPA = a single-page app (one HTML page, the rest is JavaScript talking to the API). PKCE = the browser sign-in flow for apps that cannot keep a secret. CSP = Content-Security-Policy, the browser rule list that says which scripts and servers a page may use. WCAG = the web accessibility standard.

## 1. Summary

- **Stack (D1):** React + TypeScript SPA built with Vite; server data through the existing `@nava/sdk` plus TanStack Query; our own design system `@nava/ui` = CSS-custom-property tokens (shared with the `<nava-records>` widget and Epic 27) + React components on React Aria (accessible headless primitives). The widget's form logic moves into a framework-free `@nava/forms-core` that both the widget and the console use, so a form behaves the same everywhere.
- **Serving (D4):** `nava-core` serves the built console from `embed.FS`, as it already serves the widget bundle (`internal/embedbundle`). Same origin as the API: no CORS for first-party calls, one binary to mirror for air-gapped installs, the UI and API versions can never drift. **A separate static container is not worth it in M1** (reasons in D4).
- **Sign-in (D3):** Keycloak auth code + PKCE with the existing public client `nava-web`. Tokens live **only in memory**; a page reload re-signs-in with a top-level redirect that does not prompt while the Keycloak session lives. No `localStorage`, no `sessionStorage`, no backend session.
- **Field masks (D5):** the console has no way to ask for unmasked data because the API has none. CI proves it with a **canary scan**: a browser test signs in as a masked role, and every byte the browser received is searched for a seeded canary value.
- **What the human must accept:** (a) a page reload costs one Keycloak redirect round trip; (b) a UI fix ships as a `nava-core` release; (c) one additive API read (`GET /api/v1/entity-types/{key}/capabilities`) so screens can hide actions the caller cannot do — it needs a Security review.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **Stack.** React (current major, pinned at plan time) + TypeScript (strict, same pinned 5.9.x as `sdk/ts`) + Vite build. Router: TanStack Router (typed routes). Server state: TanStack Query over `@nava/sdk`; no global client store (no Redux) — server is authoritative (Principle 13), local UI state stays in components. Design system `@nava/ui` in `ui/` at the repo root: (1) `tokens.css` — CSS custom properties (colour, space, type, radius, focus ring), the **same names** the widget's `::part()`/custom-property theming already exposes; (2) React components built on **React Aria Components** (Adobe; ARIA patterns, keyboard, focus, i18n built in). `@nava/forms-core` (new, no framework): JSON Schema → field model, the ADR-007 D8 SHOW/HIDE rule interpreter, value coercion. The widget keeps its vanilla web component and single-chunk rule (ADR-007 D7) and imports `forms-core` + `tokens.css`; the console wraps `forms-core` in React. Repo layout: npm workspaces `sdk/ts`, `widget`, `ui`, `forms-core`, `console`. | Two form engines that disagree on a rule or a field kind. A component library whose theme cannot be shared with the widget. A framework Epic 27's AI builders generate poorly (React is the framework LLM tools produce most reliably — a practical, not a principled, reason). A client-side cache treated as truth. |
| **D2** | **Public API only.** The console calls the platform **only** through `@nava/sdk` (generated from `api/openapi.bundled.yaml`, ADR-007 D10). Three CI gates: (a) **lint** — ESLint `no-restricted-globals`/`no-restricted-imports` ban `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource`, `axios` everywhere in `console/` and `ui/` (one allowed import: `@nava/sdk`; the OIDC module may call only the Keycloak token endpoint); (b) **types** — SDK paths are typed literals, so an unknown path fails `tsc`; (c) **runtime contract check** — every Playwright e2e run records all requests (HAR); `console/e2e/contract-check.mjs` matches each request to the API origin against the `(method, path template)` set from `openapi.bundled.yaml` and **fails on any unmatched call**, and on any `/api/v1/operator/*` call (the tenant console is not an operator tool). | A hidden endpoint the console depends on and integrators cannot use (Principle 11). An escape hatch via raw `fetch`. Lint alone misses dynamic paths; the runtime check catches what was actually sent. |
| **D3** | **Sign-in.** OIDC auth code + PKCE (S256) on the public client `nava-web` (already in `realm-nava.json`, already in `NAVA_FIRST_PARTY_CLIENTS`), scope `openid organization` + the `nava-api` audience. **Token storage:** access and refresh token in a closure inside one module (`console/src/auth/session.ts`), never in `localStorage`, `sessionStorage`, IndexedDB, cookies we set, or a URL after the callback (the `code`/`state` are stripped with `history.replaceState`). **Refresh:** refresh-token grant 60 s before the 300 s access-token expiry; single-flight (one refresh at a time); `getToken()` handed to the SDK as ADR-007 prescribes; on refresh failure or a `401` after one retry → top-level redirect to sign in. **Reload / new tab:** top-level redirect to Keycloak; no prompt while the SSO session lives (no hidden-iframe `check-sso`, per ADR-007 D1). **Tenant selection:** the token must carry exactly one organization (D26 resolver). Default: bare `organization` scope, and Keycloak asks a multi-organization user to pick one (**verify by spike S1**). "Switch tenant" = clear all in-memory state, then sign in again with `organization:<alias>`. The URL carries no tenant; the console never sends one (I2). **Logout:** clear tokens and the whole query cache, then RP-initiated logout at Keycloak's `end_session_endpoint` with `id_token_hint` and `post_logout_redirect_uri`. **Install config:** the per-installation `redirectUris`/`webOrigins` of `nava-web` are set by the installer (today they are localhost-only). | Token theft by a script that reads storage (XSS persistence, shared kiosks). A tenant chosen by a client value (I2). A stale tenant's data shown after switch or logout. Third-party-cookie breakage of iframe-based silent renew. |
| **D4** | **Serving: `nava-core` serves the console.** `vite build` output is copied into `internal/consolebundle/assets` (a `task console:embed` step, like `task widget:embed`) and served from `embed.FS` at `/` (paths outside `/api/`, `/embed/`, health and metrics fall back to `index.html`). **Headers:** `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' <issuer origin>; form-action 'self' <issuer origin>; frame-ancestors 'none'; base-uri 'none'; object-src 'none'` (issuer origin from config, no inline script, no third-party origin, so it works air-gapped). Plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy: same-origin`. Runtime config (issuer, client id) is served as `/console/config.json` by the same handler, never inlined. **Caching:** hashed assets `Cache-Control: public, max-age=31536000, immutable`; `index.html` and `config.json` `no-cache`. **Versioning:** the console is built from the same commit as the API and SDK, so it can only talk to the API it shipped with; SDK major = API major (ADR-007 D11). During a rolling upgrade an old `index.html` may ask a new replica for a gone chunk: the router catches a chunk-load error and does one full reload. **Air-gapped (Epic 32):** nothing extra to mirror, sign or scan — no CDN fonts, no telemetry, no external script; fonts are system stack or self-hosted files in the bundle. | A second artefact with its own version matrix, image, SBOM, CVE scan and upgrade order. CORS and cookie edge cases between two first-party origins. Inline-script XSS. A console talking to an API version it was not tested against. |
| **D5** | **Field masks (I5).** (1) No console code path can request unmasked data: the API has no such parameter and D2 forbids non-spec calls. (2) The console renders **only keys present** in the server response; a missing key is shown as absent, never as "hidden" or with a placeholder that implies a value. (3) Forms show a field only if the caller can read it, and enable it only if the caller can write it, from the new additive read **`GET /api/v1/entity-types/{key}/capabilities`** → `{ops: [...], readable: [...], writable: [...]}` for the **caller only**, computed by the same `authz.Policy`/`Readable`/`Writable` code as the pipeline (no other principal's data, no rule text). The server stays the authority: a stale capability still meets `422 field_not_writable`. (4) No persisted client cache (TanStack Query in memory only, cleared on logout and tenant switch). (5) **Isolation-suite check (new `Browser` path kind, CI-2 family):** seed an entity type with a field masked from role R and fill it with a unique canary (`CANARY-<uuid>`) in records, history, comments-adjacent payloads and audit diffs. A Playwright run as R walks every M1 screen that shows that record; CI fails if the canary or the masked key appears in any response body, in the DOM, or in any storage. A fixture that removes the mask must turn the check red. | A masked value reaching a browser through a screen, an export preview, history, or a client cache. A UI that only *hides* data the server sent. A capabilities endpoint that leaks other principals' rights. |
| **D6** | **Accessibility and i18n baseline.** **WCAG 2.2 AA.** CI: `@axe-core/playwright` on every e2e screen state, zero `serious`/`critical` violations; `eslint-plugin-jsx-a11y`; one keyboard-only e2e per journey (raise, work-to-resolved). **i18n hook now, translations later:** every UI string goes through one message catalog (ICU MessageFormat via a pinned library; only `en` ships), lint bans literal strings in JSX; dates and numbers through `Intl` in the tenant's time zone (`GET /api/v1/tenant/settings/time-zone`); logical CSS properties only (RTL-ready). **Tenant-defined labels (TICK-899):** not built; every schema label is rendered through one function `labelOf(entityType, pointer)` that today returns the schema `title` or the key, so TICK-899 changes one function. Note: TICK-899's recorded trigger is "planning of Epic 26" — it has fired; the CTO decides whether to un-park it. | Retro-fitting strings and focus handling across every screen later. A11y regressions slipping in unnoticed. |
| **D7** | **Testing.** **Unit** (Vitest): `forms-core`, formatting, auth state machine, contract-check script. **Component** (Vitest browser mode on Playwright's Chromium): `@nava/ui` components and screens against an SDK mock whose responses are typed from the generated schema (a mock that drifts from the spec fails `tsc`). **Browser e2e** (Playwright, pinned with the widget's version): the two journeys + admin shell against the **real compose stack** in CI (Postgres, PgBouncer, Keycloak, Temporal, `nava-core` serving the embedded console), real Keycloak sign-in, Chromium + Firefox + WebKit for the journeys, Chromium for the rest. The D2 contract check, D5 canary check and D6 axe check run on the same e2e traces. New CI job `console` triggered by changes under `console/`, `ui/`, `forms-core/`, `sdk/ts/`, `api/`. | Tests that pass against mocks and fail against the real API. Three separate browser runs for three checks. |
| **D8** | **M1 screen scope** (table in §6). Portal: raise, my requests, record view with public comments and history. Workspace: queue, record view, edit with `If-Match`, work notes, history. Admin shell: entity types (list, view, publish), access rules (view, publish), access explainer, audit timeline and export (CR-AUDIT-1). Everything else (approvals, SLA, workflow designer, number formats, embedding clients UI, dashboards) is out. The UX Design Lead's flows are referenced by the ADR if ready; this RFC does not wait for them. | Scope creep into Epic 12/20/27 work. |

## 3. Architecture

```mermaid
flowchart LR
  subgraph Browser
    C["console SPA (React)"] --> SDK["@nava/sdk getToken()"]
    C --> AUTH["auth/session.ts (tokens in memory)"]
  end
  subgraph core["nava-core (one binary)"]
    CB["consolebundle: / and assets (embed.FS, CSP)"]
    EB["embedbundle: /embed/v1"]
    API["/api/v1 (D26 resolver, ACL, masks)"]
  end
  KC["Keycloak (realm nava, client nava-web)"]
  C -- "GET index.html, assets" --> CB
  SDK -- "Bearer token, same origin" --> API
  AUTH -- "auth code + PKCE, refresh" --> KC
```

```mermaid
sequenceDiagram
  participant B as Browser
  participant N as nava-core
  participant K as Keycloak
  B->>N: GET / (index.html, no-cache)
  B->>N: GET /console/config.json
  B->>K: top-level redirect, code + PKCE, scope openid organization
  K-->>B: redirect back with code (no prompt if SSO session exists)
  B->>K: POST token endpoint (code, verifier)
  K-->>B: access 300 s + refresh (kept in memory)
  B->>N: GET /api/v1/me with Bearer
  N-->>B: user, tenant, groups
  Note over B: at 240 s, refresh once, single-flight
```

```mermaid
flowchart TB
  T["ui/tokens.css (custom properties)"] --> W["widget nava-records (web component)"]
  T --> U["@nava/ui (React Aria components)"]
  F["@nava/forms-core (schema, rules, no framework)"] --> W
  F --> U
  U --> CON[console]
  U --> E27["Epic 27 AI-built frontends"]
  S["@nava/sdk"] --> W
  S --> CON
  S --> E27
```

## 4. Options considered

### D1 stack
| Option | Why it lost |
|---|---|
| **React + Vite + own `@nava/ui` on React Aria** | **Chosen.** |
| Lit / web components for the whole console | Unifies with the widget, but routing, data fetching, accessible primitives and test tooling are thinner; we would build what React Aria gives us. The shared part (tokens + `forms-core`) already unifies widget and console. |
| Angular | Heavier toolchain, fewer headless accessible-primitive options, weaker fit for Epic 27 generation. No requirement it meets better. |
| Vue or Svelte | Viable; no advantage that pays for being off the mainstream for Epic 27 and for hiring. |
| Off-the-shelf kit (MUI, Ant Design, Chakra) | Its theme system cannot be shared with the shadow-DOM widget; heavy bundles; visual lock-in for tenant theming. |
| Next.js / any SSR | Needs a Node server in production: one more runtime to ship, patch and mirror air-gapped. M1 has no SEO or first-paint need that SSR solves. |
| JSONForms for record forms | ADR-007 S3 fallback only; one hand-written interpreter in `forms-core` keeps the widget and console identical and CSP-clean. |

### D3 token storage
| Option | Why it lost |
|---|---|
| **In memory, top-level redirect on reload** | **Chosen.** Cost: one redirect round trip per reload/new tab (unmeasured; S1 measures it). |
| Backend-for-frontend (session cookie in `nava-core`, tokens server-side) | The OAuth browser-apps BCP's strongest option, but it adds server session state, CSRF defence, and a second authentication path into `/api/v1` beside bearer tokens — a new surface on the identity path for a gain (XSS cannot read tokens) that strict CSP mostly delivers. Revisit if a pen test or a tenant requirement asks for it. |
| `localStorage` / `sessionStorage` refresh token | Any XSS reads it and keeps it after the tab closes. No written reason justifies it here. |
| Service-worker token holder | Same XSS exposure as memory in practice, more moving parts. |
| Hidden-iframe silent renew (`check-sso`) | Broken by third-party-cookie blocking; already rejected in ADR-007 D1. |

### D4 serving
| Option | Why it lost |
|---|---|
| **Served by `nava-core` from `embed.FS`** | **Chosen.** Precedent: `internal/embedbundle`. |
| Separate static container (nginx/Caddy) | For air-gapped installs it is one more image to mirror, sign, CVE-scan and patch, plus a version pairing to document and support and a reverse-proxy route to configure. It pays off only for an independent UI release cadence or a CDN, neither of which M1 has. Revisit trigger: UI releases needed more often than `nava-core` releases, or a customer requires the UI on a separate host. The build output is a plain directory, so the later split is a packaging change. |
| Console on a separate origin | Needs CORS for first-party calls and adds origin configuration per install, for no gain. |

### D5 capability discovery
| Option | Why it lost |
|---|---|
| **Additive `GET /entity-types/{key}/capabilities` (caller only)** | **Chosen**, subject to Security review. |
| Try the write and show the 403/422 | Users fill forms they can never submit; work-note button visible to requesters. |
| Derive from the full ACL policy (`GET .../access`) | Admin-only today, and sending rule text to every browser exposes other principals' rights. |
| Use `/access/explain` per field | One call per field per record; built for admins diagnosing, not for rendering. |

## 5. Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| RC1 | A script running in the console page (XSS) can use the in-memory token for its 300 s life. Bounded by strict CSP, no third-party script, no inline script. | Security & Multi-Tenancy Reviewer | Any third-party script or inline-script need; a pen-test finding → BFF. |
| RC2 | Reload and new tab cost a Keycloak redirect round trip (unmeasured). | UX Design Lead | S1 shows > 1 s p95 on the dev stack. |
| RC3 | A UI-only fix needs a `nava-core` release. | Technical Lead | UI releases needed more often than core releases. |
| RC4 | Entity-type schemas (property names, titles) are readable by every tenant user, including names of masked fields. Values are never sent. Same as the widget today. | Security & Multi-Tenancy Reviewer | A tenant treats a field's *existence* as confidential → shape the schema per caller. |
| RC5 | Capabilities can be stale between fetch and submit; the server still refuses. | Technical Lead | None; by design. |

## 6. M1 screens and the API they use (D8)

| Area | Screen | API (all in `openapi.yaml` today unless marked) |
|---|---|---|
| All | Session, tenant name, nav | `GET /api/v1/me`, `GET /tenant/settings/time-zone` |
| Portal | Raise | `GET /entity-types/{key}` (published schema), **`GET /entity-types/{key}/capabilities` (new)**, `POST /records/{entity}` with `Idempotency-Key` |
| Portal | My requests / follow | `GET /records/{entity}` (filter `requester = me`), `GET /records/{entity}/{id}`, `GET .../comments` (public only — server filters), `POST .../comments` `visibility=public`, `GET .../history` |
| Workspace | Queue | `GET /records/{entity}` filtered by assignment group ∈ `me.groups`, state; cursor paging; `describeTotal` for counts |
| Workspace | Record view and edit | `GET`, `PATCH` with `If-Match` (412 `version_conflict` → reload-and-merge prompt), links read |
| Workspace | Work notes, history | `POST .../comments` `visibility=internal` (shown only if capabilities has `internal`), `GET .../history` |
| Admin | Entity types | `GET/POST /entity-types`, `GET .../versions`, publish |
| Admin | Access rules | `GET/PUT /entity-types/{key}/access` with `If-Match` |
| Admin | Explainer | `GET /access/explain` |
| Admin | Audit timeline and export | `GET /audit/entries`, `GET /audit/entries:export` (CR-AUDIT-1) |

**Gaps to confirm at plan time** (not designed here): whether the list filters needed for "my requests" and "my groups' queue" are expressible with today's list filters, and whether `Me` needs a display name and an "is tenant admin" flag (otherwise the admin nav appears and a 403 page explains). Any gap becomes an additive OpenAPI change in the plan, never a private endpoint (D2).

## 7. Spikes that gate the plan

| Spike | Question | Pass | If it fails |
|---|---|---|---|
| **S1** Keycloak org selection and reload cost | With the pinned Keycloak, does bare `organization` scope make a two-org user pick one and give a single-org token? How long is the reload redirect (p95, dev stack, Chromium/WebKit)? | Single-org token after a pick; no prompt for a one-org user; number recorded. | Console shows its own tenant picker fed by a public alias list, then sends `organization:<alias>` — amendment. |
| **S2** Strict CSP | React + React Aria + Vite build under the D4 CSP with no `unsafe-inline`: any violation reported? | Zero CSP reports on all M1 screens. | Swap the offending primitive, or add a hashed `style-src`; never `unsafe-inline` for scripts. |
| **S3** `forms-core` extraction | Can the widget import `forms-core` and still pass `check:chunks` (single chunk) and its e2e? | Widget tests green, one chunk. | Console vendors its own copy behind the same tests until fixed. |

None of these is CPU-heavy; S1's timing is a handful of sign-ins, not a benchmark.

## 8. Tests that prove the decisions

| Id | Test | Catches |
|---|---|---|
| CI-C1 | Contract check over e2e HAR (D2) | Any call not in the spec; any operator call. |
| CI-C2 | ESLint network-primitive ban (D2) | Raw `fetch`/XHR outside the SDK. |
| CI-C3 | Storage scan after sign-in, refresh and logout: `localStorage`, `sessionStorage`, IndexedDB, cookies on our origin hold no token, no JWT-shaped string (D3) | Token persisted by us or a dependency. |
| CI-C4 | Logout and tenant switch: next screen makes fresh calls, query cache empty, old tenant's record id gives the reference 404 (D3, I2) | Stale tenant data after switch. |
| CI-C5 | Canary mask scan (D5), with fixture "mask removed" turning it red | Masked value in any response, DOM or storage. |
| CI-C6 | Response-header check on `/`, assets, config: CSP exactly as D4, cache headers, `nosniff`, `frame-ancestors 'none'` | Header regressions. |
| CI-C7 | axe zero serious/critical; keyboard-only journeys (D6) | A11y regressions. |
| CI-C8 | Journeys e2e on three engines against the real stack (D7) | Integration breakage. |
| CI-C9 | Capabilities endpoint: 200 own rights only; same answer as the pipeline for every field in the S10 mask fixtures; unknown/other-tenant entity type gives the reference 404; no tenant from headers (D5, I2, I5) | Capabilities disagreeing with enforcement; cross-tenant read. |

**API test scenarios — `GET /api/v1/entity-types/{key}/capabilities`:** 200 for a tenant user with `ops`, `readable`, `writable` equal to the `authz` results; 401 no/invalid token; 404 unknown key, byte-identical to another tenant's key; 403 `client_not_enabled` for a disabled embedding client; forged `X-Tenant-Id` ignored; read-only, so no write and no audit row; 429 with `Retry-After`.

## 9. Invariant check (I1–I9, ADR-001)

| Inv. | Effect |
|---|---|
| I1, I3 | No database change. Capabilities runs in `InTenantTx` as `nava_app` like every read. |
| I2 | Tenant only from the token's organization; the console never sends a tenant; switch = new token. |
| I4 | Edits send `If-Match`; 412 is shown, never retried blindly. |
| I5 | D5; capabilities reuses the enforcement code; canary test. |
| I6, I9 | Not touched (the console only calls the API). |
| I7 | Every create and comment carries a per-submission `Idempotency-Key` (SDK). |
| I8 | Console is a public-API client like any integrator (D2). |

## 10. Open questions

1. **Security & Multi-Tenancy Reviewer:** accept RC1 (in-memory tokens + strict CSP, no BFF) and RC4 (schema property names visible to all tenant users)? Is the capabilities endpoint acceptable as specified?
2. **Technical Architect:** React Aria vs. another headless library, and Vitest browser mode vs. Playwright component testing — challenge if you have data.
3. **CTO:** TICK-899's trigger ("planning of Epic 26") has fired — un-park it, or record that D6's hook is enough for M1?
4. **UX Design Lead:** do the flows need anything in §6 that is not there?
