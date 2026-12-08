---
type: rfc
id: RFC-031
title: D13 frontend stack and platform console architecture (Epic 26, Milestone 1)
status: DRAFT (rev 1, owner direction: UI SDK + TanStack)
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
**Codes used below:** D1–D9 are this RFC's decisions. I1–I9 are the platform invariants. SPA = a single-page app (one HTML page, the rest is JavaScript talking to the API). PKCE = the browser sign-in flow for apps that cannot keep a secret. CSP = Content-Security-Policy, the browser rule list that says which scripts and servers a page may use. WCAG = the web accessibility standard. UI SDK = the web-components library `@ui-sdk/web` (https://ui-sdk.dev), named by the owner.

> **Changelog rev 0 → rev 1 (owner direction, CTO comments on TICK-1366).** D1: React Aria replaced by **UI SDK** (`@ui-sdk/web` + `@ui-sdk/core`), TanStack kept (Router, Query, plus Table because UI SDK has no table). New §3a answers the CTO's four questions (framework/events/forms, shared design system via custom parts and theming, air-gapped vendoring, accessibility). D4: CSP note for UI SDK's injected styles. D6: per-user locale and time zone added. **New D9:** tenant-visible diagnostics deferred with a trigger. New residual RC6 (UI SDK is beta), spike S4, test CI-C10. No change to D2, D3, D5, D7, D8.

## 1. Summary

- **Stack (D1):** React 19 + TypeScript SPA built with Vite, no server-side rendering. Components: **UI SDK web components** (`@ui-sdk/web`, Apache-2.0, unstyled, light DOM) used directly as `<ui-*>` elements. TanStack Router, Query and Table (headless table; UI SDK has none). Server data only through `@nava/sdk`. Our design system `@nava/ui` = tokens (CSS custom properties) + one stylesheet for the `ui-*` elements + Nava composite elements built with UI SDK's custom parts. The **same** elements and stylesheet are used by the console, the `<nava-records>` widget and Epic 27, so there is one design system. The widget's form logic moves into a framework-free `@nava/forms-core`.
- **Serving (D4):** `nava-core` serves the built console from `embed.FS`, as it already serves the widget bundle (`internal/embedbundle`). Same origin as the API: no CORS for first-party calls, one binary to mirror for air-gapped installs, the UI and API versions can never drift. **A separate static container is not worth it in M1** (reasons in D4).
- **Sign-in (D3):** Keycloak auth code + PKCE with the existing public client `nava-web`. Tokens live **only in memory**; a page reload re-signs-in with a top-level redirect that does not prompt while the Keycloak session lives. No `localStorage`, no `sessionStorage`, no backend session.
- **Field masks (D5):** the console has no way to ask for unmasked data because the API has none. CI proves it with a **canary scan**: a browser test signs in as a masked role, and every byte the browser received is searched for a seeded canary value.
- **What the human must accept:** (a) a page reload costs one Keycloak redirect round trip; (b) a UI fix ships as a `nava-core` release; (c) UI SDK is beta (0.1.0-beta.x): we pin exact versions and own the upgrade work (RC6); (d) one additive API read (`GET /api/v1/entity-types/{key}/capabilities`) so screens can hide actions the caller cannot do — it needs a Security review.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **Stack.** React 19 (needed for native custom-element props and events, and by `@ui-sdk/react` should we fall back to it) + TypeScript strict (5.9.x as `sdk/ts`) + Vite. **SPA, no SSR** (SSR needs a Node runtime in production; see §4). **Components: UI SDK** — `@ui-sdk/web` 0.1.0-beta.23 + peer `@ui-sdk/core` 0.1.0-beta.24, Apache-2.0, source `github.com/vercel-labs/ui`; exact versions pinned, no `^`. **TanStack:** Router (typed routes), Query (server state, memory only), **Table** (headless; renders native `<table>` markup that `@nava/ui` styles, for the queue and lists). No global client store; local UI state stays in components (Principle 13). **Design system `@nava/ui`** in `ui/`: (1) `tokens.css` — CSS custom properties (colour, space, type, radius, focus ring) that also feed UI SDK's own variables (`--input`, `--muted`, `--ring`, …); (2) `nava-ui.css` — styles for `ui-*` elements keyed on tag, `data-slot` and state attributes (`data-disabled`, `data-pressed`, …); (3) Nava composite elements (`nava-field`, `nava-record-form`, `nava-record-header`) built with UI SDK `createParts`; (4) TS JSX typings generated from UI SDK's `custom-elements.json`. **`@nava/forms-core`** (no framework): JSON Schema → field model, the ADR-007 D8 rule interpreter, value coercion; used by the widget and the console. Repo: npm workspaces `sdk/ts`, `widget`, `ui`, `forms-core`, `console`. Details in §3a. | Two form engines that disagree. Two component sets with two themes (one for the widget, one for the console). A framework-bound library the widget and Epic 27 cannot use. A client cache treated as truth. |
| **D2** | **Public API only.** The console calls the platform **only** through `@nava/sdk` (generated from `api/openapi.bundled.yaml`, ADR-007 D10). Three CI gates: (a) **lint** — ESLint `no-restricted-globals`/`no-restricted-imports` ban `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource`, `axios` everywhere in `console/` and `ui/` (one allowed import: `@nava/sdk`; the OIDC module may call only the Keycloak token endpoint); (b) **types** — SDK paths are typed literals, so an unknown path fails `tsc`; (c) **runtime contract check** — every Playwright e2e run records all requests (HAR); `console/e2e/contract-check.mjs` matches each request to the API origin against the `(method, path template)` set from `openapi.bundled.yaml` and **fails on any unmatched call**, and on any `/api/v1/operator/*` call (the tenant console is not an operator tool). | A hidden endpoint the console depends on and integrators cannot use (Principle 11). An escape hatch via raw `fetch`. Lint alone misses dynamic paths; the runtime check catches what was actually sent. |
| **D3** | **Sign-in.** OIDC auth code + PKCE (S256) on the public client `nava-web` (already in `realm-nava.json`, already in `NAVA_FIRST_PARTY_CLIENTS`), scope `openid organization` + the `nava-api` audience. **Token storage:** access and refresh token in a closure inside one module (`console/src/auth/session.ts`), never in `localStorage`, `sessionStorage`, IndexedDB, cookies we set, or a URL after the callback (the `code`/`state` are stripped with `history.replaceState`). **Refresh:** refresh-token grant 60 s before the 300 s access-token expiry; single-flight (one refresh at a time); `getToken()` handed to the SDK as ADR-007 prescribes; on refresh failure or a `401` after one retry → top-level redirect to sign in. **Reload / new tab:** top-level redirect to Keycloak; no prompt while the SSO session lives (no hidden-iframe `check-sso`, per ADR-007 D1). **Tenant selection:** the token must carry exactly one organization (D26 resolver). Default: bare `organization` scope, and Keycloak asks a multi-organization user to pick one (**verify by spike S1**). "Switch tenant" = clear all in-memory state, then sign in again with `organization:<alias>`. The URL carries no tenant; the console never sends one (I2). **Logout:** clear tokens and the whole query cache, then RP-initiated logout at Keycloak's `end_session_endpoint` with `id_token_hint` and `post_logout_redirect_uri`. **Install config:** the per-installation `redirectUris`/`webOrigins` of `nava-web` are set by the installer (today they are localhost-only). | Token theft by a script that reads storage (XSS persistence, shared kiosks). A tenant chosen by a client value (I2). A stale tenant's data shown after switch or logout. Third-party-cookie breakage of iframe-based silent renew. |
| **D4** | **Serving: `nava-core` serves the console.** `vite build` output is copied into `internal/consolebundle/assets` (a `task console:embed` step, like `task widget:embed`) and served from `embed.FS` at `/` (paths outside `/api/`, `/embed/`, health and metrics fall back to `index.html`). **Headers:** `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' <issuer origin>; form-action 'self' <issuer origin>; frame-ancestors 'none'; base-uri 'none'; object-src 'none'` (issuer origin from config, no inline script, no third-party origin, so it works air-gapped). Plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy: same-origin`. **UI SDK styles:** UI SDK injects its CSS; with no `csp-nonce` meta it adopts constructed style sheets on the document and in shadow roots, which CSP does not block, so `style-src 'self'` needs no nonce and no `unsafe-inline` (S2 verifies). Its icons are `data:` SVG URLs, hence `img-src data:`. Runtime config (issuer, client id) is served as `/console/config.json` by the same handler, never inlined. **Caching:** hashed assets `Cache-Control: public, max-age=31536000, immutable`; `index.html` and `config.json` `no-cache`. **Versioning:** the console is built from the same commit as the API and SDK, so it can only talk to the API it shipped with; SDK major = API major (ADR-007 D11). During a rolling upgrade an old `index.html` may ask a new replica for a gone chunk: the router catches a chunk-load error and does one full reload. **Air-gapped (Epic 32):** nothing extra to mirror, sign or scan — no CDN fonts, no telemetry, no external script; fonts are system stack or self-hosted files in the bundle. | A second artefact with its own version matrix, image, SBOM, CVE scan and upgrade order. CORS and cookie edge cases between two first-party origins. Inline-script XSS. A console talking to an API version it was not tested against. |
| **D5** | **Field masks (I5).** (1) No console code path can request unmasked data: the API has no such parameter and D2 forbids non-spec calls. (2) The console renders **only keys present** in the server response; a missing key is shown as absent, never as "hidden" or with a placeholder that implies a value. (3) Forms show a field only if the caller can read it, and enable it only if the caller can write it, from the new additive read **`GET /api/v1/entity-types/{key}/capabilities`** → `{ops: [...], readable: [...], writable: [...]}` for the **caller only**, computed by the same `authz.Policy`/`Readable`/`Writable` code as the pipeline (no other principal's data, no rule text). The server stays the authority: a stale capability still meets `422 field_not_writable`. (4) No persisted client cache (TanStack Query in memory only, cleared on logout and tenant switch). (5) **Isolation-suite check (new `Browser` path kind, CI-2 family):** seed an entity type with a field masked from role R and fill it with a unique canary (`CANARY-<uuid>`) in records, history, comments-adjacent payloads and audit diffs. A Playwright run as R walks every M1 screen that shows that record; CI fails if the canary or the masked key appears in any response body, in the DOM, or in any storage. A fixture that removes the mask must turn the check red. | A masked value reaching a browser through a screen, an export preview, history, or a client cache. A UI that only *hides* data the server sent. A capabilities endpoint that leaks other principals' rights. |
| **D6** | **Accessibility and i18n baseline.** **WCAG 2.2 AA.** What UI SDK gives and what it does not is in §3a(4). CI: `@axe-core/playwright` on every e2e screen state, zero `serious`/`critical` violations; one keyboard-only e2e per journey (raise, work-to-resolved); a manual screen-reader pass (NVDA + Firefox, VoiceOver + Safari) on the two journeys before story acceptance, recorded in the acceptance kit. **i18n hook now, translations later:** every UI string through one message catalog (ICU MessageFormat, pinned library; only `en` ships); lint bans literal strings in JSX/templates; logical CSS properties only (RTL-ready). **Locale (per user):** read once after sign-in from the ID token's standard `locale` claim (Keycloak user profile), else `navigator.languages[0]`, else `en`; display only, never sent to the API as a security input. It picks message catalog, number and date *format*. **Time zone:** business data (created, due, resolved times) renders in the **tenant time zone** from `GET /api/v1/tenant/settings/time-zone`, with the zone shown (`14:05 CET`); hover shows the browser's local time. Business-hours and SLA calculations stay server-side in the calendar's zone; the UI only displays server results. A per-user time-zone preference needs an additive `Me.time_zone`; deferred (open question 5). **Tenant-defined labels (TICK-899):** not built; every schema label renders through one function `labelOf(entityType, pointer)` (schema `title`, else key). TICK-899's recorded trigger ("planning of Epic 26") has fired; the CTO decides whether to un-park it. | Retro-fitting strings, focus handling and date rendering later. Two users reading different times for the same SLA breach. |
| **D7** | **Testing.** **Unit** (Vitest): `forms-core`, formatting, auth state machine, contract-check script. **Component** (Vitest browser mode on Playwright's Chromium): `@nava/ui` components and screens against an SDK mock whose responses are typed from the generated schema (a mock that drifts from the spec fails `tsc`). **Browser e2e** (Playwright, pinned with the widget's version): the two journeys + admin shell against the **real compose stack** in CI (Postgres, PgBouncer, Keycloak, Temporal, `nava-core` serving the embedded console), real Keycloak sign-in, Chromium + Firefox + WebKit for the journeys, Chromium for the rest. The D2 contract check, D5 canary check and D6 axe check run on the same e2e traces. New CI job `console` triggered by changes under `console/`, `ui/`, `forms-core/`, `sdk/ts/`, `api/`. | Tests that pass against mocks and fail against the real API. Three separate browser runs for three checks. |
| **D8** | **M1 screen scope** (table in §6). Portal: raise, my requests, record view with public comments and history. Workspace: queue, record view, edit with `If-Match`, work notes, history. Admin shell: entity types (list, view, publish), access rules (view, publish), access explainer, audit timeline and export (CR-AUDIT-1). Everything else (approvals, SLA, workflow designer, number formats, embedding clients UI, dashboards) is out. The UX Design Lead's flows are referenced by the ADR if ready; this RFC does not wait for them. | Scope creep into Epic 12/20/27 work. |
| **D9** | **Tenant-visible diagnostics (function logs, workflow run history, rule traces): deferred, no placeholder in the M1 shell.** Reason: no tenant-filtered diagnostics read exists in `api/openapi.yaml`, and D2 forbids a private one; designing it (retention, masking of logged payloads, per-tenant filtering of Temporal history) is API and isolation work, not UI work. The shell's TanStack file routes and nav config take a new area as one route plus one nav entry, so reserving an empty slot buys nothing. **Revisit trigger:** the first tenant-callable diagnostics endpoint lands in the spec (expected with Epic 20 or the function runtime), or the first M1 tenant support case that needs a run history. | An empty "coming soon" area. A diagnostics screen built on an endpoint that is not public. |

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
  US["UI SDK: @ui-sdk/web ui-* elements (light DOM, unstyled)"] --> U
  T["ui/tokens.css (custom properties)"] --> U["@nava/ui: nava-ui.css + nava-* elements (createParts)"]
  F["@nava/forms-core (schema, rules, no framework)"] --> U
  U --> CON["console (React 19 + TanStack)"]
  U --> W["widget nava-records (shadow root, adopted sheets)"]
  U --> E27["Epic 27 AI-built frontends"]
  S["@nava/sdk"] --> W
  S --> CON
  S --> E27
```

## 3a. UI SDK in this design (the CTO's four questions)

Facts below come from the UI SDK docs (ui-sdk.dev, pages named) and from the published npm tarballs `@ui-sdk/web@0.1.0-beta.23` and `@ui-sdk/core@0.1.0-beta.24`, which I unpacked and searched on 2026-12-08. Things the docs do not state are marked **unverified**.

**(1) Framework, events, forms, SSR.**
- UI SDK ships unstyled custom elements (`ui-button`, `ui-dialog`, `ui-select`, `ui-combobox`, `ui-date-picker`, `ui-tabs`, `ui-toast`, `ui-field`, `ui-input`, `ui-textarea`, `ui-checkbox`, …; 361 tags in `custom-elements.json`). They render in **light DOM** (the tarball has no `attachShadow` call), so `nava-ui.css` styles them as ordinary elements.
- The console renders them **directly** in React 19 JSX. React 19 passes properties to custom elements and wires `on<event>` props to custom events. UI SDK's events are lowercase single words (`valuechange`, `valuecommit`, `openchange`, `checkedchange`, `itemselect`, `select`, `submit`, …), so they map cleanly to `onvaluechange` etc. **Unverified:** the exact React 19 rule for these names; spike S4 proves it on Select, Combobox, Dialog and Date Picker. Fallback if S4 fails: thin typed wrappers in `@nava/ui/react` that add listeners in a `ref` callback. `@ui-sdk/react` (React-native components over the same `@ui-sdk/core` behaviours) is the second fallback, only for the console.
- **Forms:** UI SDK controls are form-associated custom elements ("participate in submission, validation, and reset through the browser's form-associated custom element APIs", docs: Forms; `attachInternals` present in the build). The console uses a native `<form>`: `forms-core` builds the field list from the published schema and capabilities (D5), `ui-field` links label, description and error, `FormData` collects values, `forms-core` does client-side hints, and the **server's** `422` `errors[].pointer` is mapped back onto the field. Client validation is a hint; the server decides (I4).
- **SSR:** not chosen. UI SDK supports server-rendered markup that upgrades on import (docs: Server rendering), so a later SSR move would not block on the library.

**(2) One design system for console, widget and Epic 27 (custom parts and theming).**
- "Custom parts" in UI SDK (docs: Custom parts) is **not** CSS `::part()`. It is `createParts`, the API for building a component: bind a part to the element or a child (`target`), and expose `api` methods and `state` on the root. We use it to build Nava composites (`nava-field`, `nava-record-form`, `nava-record-header`) **once**, as custom elements, so the console (React), the widget (vanilla) and Epic 27 (any framework) all get the same element.
- Theming has three layers, all plain CSS: `tokens.css` custom properties → UI SDK's own variables and `nava-ui.css` → state attributes (`data-disabled`, `data-pressed`, `data-slot`). Custom properties inherit through shadow boundaries, so a host page's `--nava-*` overrides still reach the widget.
- **Widget:** it keeps its shadow root (ADR-007 D8). It imports the same `ui-*` and `nava-*` elements and adopts `tokens.css` + `nava-ui.css` into the shadow root with `adoptedStyleSheets` (UI SDK itself adopts its sheets in shadow roots, docs: CSP). Its existing `::part()` names stay its public theming API. It must still be one chunk (ADR-007 D7); spike S3 checks that and the size.
- **Epic 27:** AI-built frontends import `@nava/ui` (elements + CSS) and `@nava/sdk`; they inherit the same look, the same components and the same accessibility work. Epic 27 decides its own framework; the design system does not force React.

**(3) Self-hosted, air-gapped, no CDN.**
- Licence **Apache-2.0** (npm metadata), so vendoring and redistribution are allowed; the `NOTICE`/`LICENSE` text ships in the console bundle's third-party licence file.
- The console imports UI SDK from npm and Vite bundles it into our hashed assets, which `nava-core` embeds (D4). The CDN path on ui-sdk.dev is never used. The docs also allow copying the package's `browser/` folder to self-host; we do not need it.
- Tarball check: the only `url(...)` values are `data:` SVG icons; no `http(s)` font, icon or script URL, no `@import` of a remote sheet, no `eval` or `new Function`. CI-C10 keeps it so after every upgrade.
- Build time needs the npm registry or the installation's internal mirror, as `sdk/ts` and `widget/` already do. Runtime needs nothing outside the installation.

**(4) Accessibility toward WCAG 2.2 AA.**
- UI SDK gives: ARIA roles and attributes, focus management (dialog focus trap and return, roving focus), keyboard interaction per pattern (docs: "keyboard, focus, and screen reader support built in"), and form-associated validity.
- UI SDK does **not** state a WCAG level or publish an audit (**unverified** beyond the docs), and it is unstyled. So these are ours, in `nava-ui.css` and our tests: colour contrast (1.4.3, 1.4.11), visible focus not obscured (2.4.7, 2.4.11), target size (2.5.8), reflow at 320 px (1.4.10), error identification text (3.3.1), headings and landmarks, and the data table (TanStack Table, native `<table>` semantics).
- Gates: axe in CI, keyboard-only journeys, manual screen-reader pass (D6). An accessibility defect in a UI SDK element is reported upstream and patched in our wrapper meanwhile.

## 4. Options considered

### D1 stack
| Option | Why it lost |
|---|---|
| **React 19 + UI SDK web components + TanStack (owner direction)** | **Chosen.** One element set for console, widget and Epic 27. |
| React + `@ui-sdk/react` as primary | Better React ergonomics, but the widget (vanilla) and non-React Epic 27 builds cannot use React components: two element sets, two stylesheets to keep equal. Kept as console-only fallback (S4). |
| React + React Aria (rev 0) | Superseded by owner direction. Also React-only, so the same sharing problem. |
| Lit or vanilla web components with no app framework | UI SDK already gives the elements; the app still needs routing, data and testing tooling where React + TanStack are stronger. |
| Angular, Vue, Svelte | No requirement they meet better; React 19 is the best-documented host for custom elements' props and events, and the framework Epic 27 tools generate most reliably. |
| Off-the-shelf styled kit (MUI, Ant, Chakra) | Theme cannot be shared with the shadow-DOM widget; visual lock-in for tenant theming. |
| Next.js / any SSR | A Node server in production to ship, patch and mirror air-gapped; no M1 need for SEO or server first paint. |
| JSONForms for record forms | One interpreter in `forms-core` keeps widget and console identical and CSP-clean. |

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
| RC6 | UI SDK is beta (0.1.0-beta.x; docs: "some APIs may still change"), with no published WCAG audit and no stated support policy. A breaking upgrade costs us work; an abandoned project leaves us owning a fork. Mitigation: exact pins, upgrades only as deliberate PRs with the e2e + axe gates, all usage behind `@nava/ui` so call sites do not change. | Solution Architect | 1.0 release (re-pin and review); no release for 90 days; or a blocking a11y or security defect upstream does not fix within one milestone. |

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
| **S2** Strict CSP | React + UI SDK + Vite build under the D4 CSP with no `unsafe-inline`: any violation reported? | Zero CSP reports on all M1 screens. | Swap the offending primitive, or add a hashed `style-src`; never `unsafe-inline` for scripts. |
| **S3** `forms-core` + UI SDK in the widget | Can the widget import `forms-core` and the `ui-*`/`nava-*` elements it uses and still pass `check:chunks` (single chunk) and its e2e? Record the bundle size before and after. | Widget tests green, one chunk, size recorded. | Console vendors its own copy behind the same tests until fixed. |
| **S4** UI SDK in React 19 | Select, Combobox, Dialog, Date Picker in React 19 JSX: props set, `on<event>` handlers fire with the expected detail, form submission and reset via `FormData`, typed JSX from `custom-elements.json` passes `tsc`. Also the widget renders the same elements inside its shadow root with the shared CSS. | All pass. | `@nava/ui/react` wrappers with `ref` listeners; if forms fail, `@ui-sdk/react` for the console only — amendment. |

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
| CI-C10 | Air-gap guard: the built console and widget bundles contain no `http(s)://` in `url()`, `@import`, `import()` or `src`, except the configured issuer placeholder; no `eval`/`new Function` | A dependency upgrade that pulls a CDN font, icon or script. |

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
2. **Technical Architect:** UI SDK elements used directly in React 19 vs. `@ui-sdk/react` in the console (S4 decides if you agree); Vitest browser mode vs. Playwright component testing.
3. **CTO:** TICK-899's trigger ("planning of Epic 26") has fired — un-park it, or record that D6's hook is enough for M1?
4. **UX Design Lead:** do the flows need anything in §6 that is not there?
5. **CTO / owner:** per-user time-zone preference (additive `Me.time_zone`) in M1, or tenant time zone only for M1 as D6 proposes?
