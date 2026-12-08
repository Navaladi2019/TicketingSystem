---
type: rfc
id: RFC-031
title: D13 frontend stack and platform console architecture (Epic 26, Milestone 1)
status: DRAFT (rev 2, the single revision after critique round 1; amended the same day with §3b, the owner's shadcn question)
date: 2026-12-08
issue: TICK-1366
target-adr: ADR-013 (assumed next free number; highest in docs/adr/ is ADR-012)
author: Solution Architect
reviewers: Technical Architect, Security & Multi-Tenancy Reviewer (re-check of blocking items only), UX Design Lead
supersedes: none
---

# RFC-031: The platform console: frontend stack, sign-in, serving and field-mask safety

> **Invariants source.** The project description is empty. This RFC is checked against the nine invariants I1–I9 in [[ADR-001-platform-blueprint]] §1 (I8 as amended by ADR-012 D12). The CTO ruled that "eight" in the squad roster is out of date.

**What changes:** we choose how the platform's own browser screens are built and shipped: the requester portal, the fulfiller workspace and the admin console. It is one web app ("the console") with three areas.
**Why:** the Milestone 1 backend is almost done, and nobody can use it without a screen. Epic 26 cannot be planned until this choice is an accepted ADR.
**What you'll see when it's done:**
- A seeded requester signs in, raises an incident and follows it.
- A seeded fulfiller picks the incident from a queue, assigns it to themselves, adds a work note and resolves it.
- An admin opens entity types, access rules, the access explainer and the audit timeline.
- People show by name, not by id.
- The existing `nava-core` binary serves all of it. There is no new container.

**Codes used below:**
- D1–D9 are this RFC's decisions. I1–I9 are the platform invariants.
- **SPA:** a single-page app, meaning one HTML page; the rest is JavaScript that talks to the API.
- **PKCE:** the browser sign-in flow for apps that cannot keep a secret.
- **CSP:** Content-Security-Policy, the browser's list of which scripts, styles and servers a page may use.
- **WCAG:** the web accessibility standard.
- **UI SDK:** the component library the owner named (https://ui-sdk.dev, packages `@ui-sdk/*`).

## Changelog rev 1 → rev 2

Each item is from critique round 1 and the CTO's tie-break.

| Item | Where it is resolved |
|---|---|
| **Tie-break / T1:** the console uses `@ui-sdk/react` over `@ui-sdk/core`. It does not use `@ui-sdk/web` in M1 and does not use React Aria. TanStack Table renders native `<table>` markup. The widget is unchanged. | D1, §3a, §4 |
| **B1:** refresh-token rotation, reuse refused, explicit session limits, RC1 restated | D3, RC1, CI-C11 |
| **B2:** PKCE S256 enforced on `nava-web` and on every host client | D3, CI-C12 |
| **B3:** the canary value is checked everywhere; masked keys are checked only in responses that carry records | D5(5), CI-C5 |
| **B4:** a positive control, the JSON-escaped canary, and the export download body | D5(5), CI-C5 |
| **G1-S1 / G1-S2:** principals lookup reads the tenant's RLS tables only. Every miss looks the same. The cap is 100 ids. No email and no username fallback. `principals.display_name` is synced by groupsync. | D8, §6a, CI-C13 |
| **T3:** `<meta property="csp-nonce">` in `index.html`; S2 is replaced by the extended S2 | D4, §7 |
| **T2:** exact same-beta pins, an import boundary, and a pin-list entry | D1, §3a |
| **T5:** the shared contract is the `--nava-*` names, not `::part()` | D1, §3a |
| **T8:** no Preferences and no persisted Resizable; CI-C3 checks storage against an allowlist | D1, CI-C3 |
| **T9:** refresh is lazy and single-flight in `getToken()` | D3 |
| **T10:** one reload per build id | D4 |
| **N1:** password grant off on `nava-web` | D3, CI-C12 |
| **N2:** production realm template check; `BroadcastChannel` logout across tabs | D3, CI-C4, CI-C14 |
| **N3:** a masked fixed column is shown as absent | D5(2), CI-C5 |
| Capabilities conditions 1–4 | D5(3), §6a, CI-C9 |
| `AR-TICK-1366-01` (tenant-wide name resolution by id) | §5 |
| UX rulings: G1–G5, U1–U4, the RC2 conditions | D1, D3, D6, D8, §6 |
| Time zone: tenant time zone only (CTO ruling) | D6 |
| TICK-899 stays parked; its trigger moves to "first non-`en` tenant requirement or M2 planning" | D6 |
| RC6 (UI SDK is beta) accepted | §5 |
| S4 dropped; S1, S3 and the extended S2 kept (no CPU slot needed) | §7 |
| **Owner's question (CTO, same day): is UI SDK built on shadcn, and can we use shadcn for the grid and nav layout?** UI SDK is not built on shadcn/ui. shadcn's Table + Data Table and its Sidebar layout are adopted as source patterns, restyled in plain CSS on `tokens.css`, with UI SDK in place of Base UI/Radix and no Tailwind. | D1, §3b, §4 |
| **Correction to rev 1:** rev 1 said UI SDK adopts constructed sheets when no nonce meta is present. The Technical Architect's reading of `@ui-sdk/core/dist/foundation/platform/style.js:47-56` shows the opposite. Without the meta tag it writes a `<style>` element. With the tag present and its nonce empty, it uses `adoptedStyleSheets`. D4 now requires the tag. | D4 |

## 1. Summary

- **Stack (D1):** a React 19 + TypeScript SPA built with Vite, with no server-side rendering.
  - Components come from **`@ui-sdk/react` over `@ui-sdk/core`**, both at exactly `0.1.0-beta.24`. Only `ui/` may import them.
  - **TanStack** provides Router, Query and Table. Table renders native `<table>` markup.
  - Server data goes only through `@nava/sdk`.
  - The design system that the console, the `<nava-records>` widget and Epic 27 share is `ui/tokens.css`, the `--nava-*` custom-property names, and the framework-free `@nava/forms-core`. The widget keeps its vanilla element.
- **Serving (D4):** `nava-core` serves the built console from `embed.FS`, as it already serves the widget (`internal/embedbundle`).
  - The console runs on the same origin as the API.
  - The CSP is strict, with no inline script.
  - `index.html` carries `<meta property="csp-nonce">`, so UI SDK uses constructed style sheets.
  - A separate container is not worth it for air-gapped installs (reasons in D4).
- **Sign-in (D3):** auth code + PKCE S256 on `nava-web`, now enforced by Keycloak.
  - Tokens live in memory only.
  - Refresh tokens rotate and cannot be reused, under explicit session limits.
  - The password grant is off on the browser client.
- **Field masks (D5):** the API has no unmasked mode, and the console renders only the keys the server returns. CI walks every M1 screen as a masked role:
  - The canary value must appear nowhere.
  - A readable sibling canary must appear on every screen visited.
  - The export download body is scanned too.
- **What the human must accept:**
  - (a) A reload costs one Keycloak round trip (RC2).
  - (b) A UI fix ships as a `nava-core` release (RC3).
  - (c) UI SDK is beta (RC6).
  - (d) Any tenant user can resolve the name of a same-tenant principal whose id they hold (`AR-TICK-1366-01`).
  - (e) Two additive API reads plus two `Me` fields. They are specified in §6a and built through the plan.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **Stack.** React 19 + TypeScript strict (5.9.x, as `sdk/ts`) + Vite. **SPA, no SSR.** **Components:** `@ui-sdk/react` + `@ui-sdk/core`, both **exactly** `0.1.0-beta.24` (no `^`, always the same beta for both). `@ui-sdk/web` is not used in M1, and its npm `latest` tag lags behind. React Aria is not used. **TanStack:** Router (typed routes), Query (server state, memory only), Table (headless; native `<table>`, `<th scope>`, `aria-sort` header buttons) for the queue, lists and the audit timeline. There is no global client store; local UI state stays in components (Principle 13). **`@nava/ui`** (in `ui/`) is the only package allowed to import `@ui-sdk/*`. ESLint `no-restricted-imports` in `console/` enforces this. It contains (1) `tokens.css`: `--nava-*` custom properties for colour, space, type, radius and focus ring, with dark mode via `prefers-color-scheme`, plus the mapping onto UI SDK's variables; (2) component CSS keyed on UI SDK's `data-slot` and state attributes; (3) one thin React wrapper per UI SDK component used, so a breaking beta change touches one file per component (U1); (4) layout pieces UI SDK does not ship (side nav, top bar, breadcrumb, badge, card, empty state, skeleton) as semantic HTML; (5) **`DataTable` and `AppShell` (sidebar + top bar), adapted from shadcn/ui source (MIT) per §3b**: Tailwind classes become plain CSS on `--nava-*`, Base UI/Radix pieces become UI SDK wrappers, and the sidebar cookie is removed. **`@nava/forms-core`** (no framework) holds the JSON Schema → field model, the ADR-007 D8 rule interpreter and value coercion. Both the widget and `@nava/ui` use it. **Shared design-system contract** for the widget and Epic 27: `tokens.css`, the `--nava-*` names and `forms-core`. The widget keeps its vanilla custom element and its `--nava-*` theming on its shadow root (ADR-007 D7/D8 unchanged). Moving the widget to `@ui-sdk/web` is re-weighed with Epic 27 against the single-chunk budget. **UI SDK features not used in M1 (T8, U3):** Preferences, persisted Resizable, `preferencesScript` and the CDN loader. Repo: npm workspaces `sdk/ts`, `widget`, `ui`, `forms-core`, `console`. | Two form engines that disagree on a rule. A beta API change spreading across every screen. A client cache treated as the truth. Custom-element interop risk inside React (removed by the adapter). |
| **D2** | **Public API only.** The console reaches the platform **only** through `@nava/sdk`. Three CI gates: (a) **lint**: `fetch`, `XMLHttpRequest`, `WebSocket`, `EventSource` and `axios` are banned in `console/` and `ui/`; the one exception is the OIDC module, which may call only the Keycloak token and end-session endpoints; (b) **types**: SDK paths are typed literals; (c) **runtime contract check**: every Playwright e2e run records a HAR (the browser's network log), and `console/e2e/contract-check.mjs` fails on any request to the API origin whose `(method, path template)` is not in `openapi.bundled.yaml`, and on any `/api/v1/operator/*` call. | A hidden endpoint the console depends on and integrators cannot use (Principle 11). |
| **D3** | **Sign-in and session.** OIDC auth code + **PKCE S256** on the public client `nava-web`, scope `openid organization` + the `nava-api` audience. **Realm changes (B1, B2, N1), in `realm-nava.json` and the production realm template:** realm `revokeRefreshToken: true`, `refreshTokenMaxReuse: 0`; `ssoSessionIdleTimeout: 1800` (30 min), `ssoSessionMaxLifespan: 36000` (10 h), set explicitly rather than inherited as defaults; on `nava-web`: attribute `pkce.code.challenge.method: S256`, `directAccessGrantsEnabled: false`. Tests that need the password grant get their own client, `nava-test`, which exists in the dev and CI realm only and never in the production template. `EnsureHostClient` (`internal/identity/keycloak/hostclient.go`) sets `pkce.code.challenge.method: S256` on every public host client it creates or adopts. Attribute names and realm-versus-client scope are checked against the pinned Keycloak's docs at plan time; CI-C11 and CI-C12 prove the behaviour. **Token storage:** access, refresh and ID token live in a closure in `console/src/auth/session.ts`, never in `localStorage`, `sessionStorage`, IndexedDB, our cookies or a URL. `code` and `state` are stripped with `history.replaceState`. **Refresh (T9):** `getToken()` checks expiry lazily. If less than 60 s remain, it refreshes single-flight (one request, all callers await it). A timer is only a hint. After a refresh failure, or a `401` after one retry: a top-level redirect to sign in. **Reload / new tab:** a top-level redirect to Keycloak, with no prompt while the SSO session lives. There is no hidden-iframe `check-sso` (ADR-007 D1). The **deep link survives**: the return path (same-origin path only, validated) rides in the OIDC `state`. A form with unsaved changes warns on `beforeunload`. **Tenant:** the token carries exactly one organization (D26). Bare `organization` scope lets a multi-org user pick one (S1). "Switch tenant" clears all in-memory state, then signs in again with `organization:<alias>`. The console never sends a tenant (I2). **Logout:** clear tokens and the whole query cache, post `logout` on a `BroadcastChannel('nava-session')` so other tabs clear theirs at once (N2), then RP-initiated logout at `end_session_endpoint` with `id_token_hint` and `post_logout_redirect_uri`. **Install config (N2):** the installer writes `nava-web`'s `redirectUris`/`webOrigins` for the installation's host. CI-C14 fails on a wildcard or `http://` redirect URI in the production template. | Code interception (B2). A stolen refresh token reused off the machine (B1). Password guessing that skips MFA and IdP routing (N1). Token theft from storage. A tenant chosen by a client value (I2). A stale tenant's data after a switch or logout. A refresh landing late in a throttled background tab (T9). |
| **D4** | **Serving: `nava-core` serves the console.** `vite build` output goes into `internal/consolebundle/assets` (`task console:embed`, like `task widget:embed`) and is served from `embed.FS` at `/`. Paths outside `/api/`, `/embed/`, health and metrics fall back to `index.html`. **`index.html`** carries `<meta property="csp-nonce">` with no `nonce` value (T3). It is a meta tag, not inline script, and it makes UI SDK use `new CSSStyleSheet()` + `adoptedStyleSheets` instead of writing `<style>` elements. **Headers:** `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' <issuer origin>; form-action 'self' <issuer origin>; frame-ancestors 'none'; base-uri 'none'; object-src 'none'`, plus `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and `Cross-Origin-Opener-Policy: same-origin`. **`'unsafe-inline'` is never allowed for scripts.** Any style exception needs the Security & Multi-Tenancy Reviewer's sign-off. A per-response nonce would be an amendment (S2 fail path). Runtime config (issuer, client id, **build id**) is served as `/console/config.json`, never inlined. **Caching:** hashed assets get `public, max-age=31536000, immutable`; `index.html` and `config.json` get `no-cache`. **Versioning:** the console, API and SDK come from one commit; SDK major = API major (ADR-007 D11). **Mixed-version rollout (T10):** when a chunk fails to load, the router reloads once per build id. The guard key is the build id, which is non-secret and the only allowlisted `sessionStorage` key (CI-C3). A second failure under the same build id shows the "Update available, reload" state and does not loop. **Air-gapped (Epic 32):** nothing extra to mirror, sign or scan. UI SDK comes from npm with lockfile integrity hashes and is bundled by Vite and listed in the SBOM. The documented CDN loader (`https://ui-sdk.dev/web@0.js`) is never used, and `script-src 'self'` would block it anyway. Fonts are the system stack or self-hosted. **Why not a separate container:** for an air-gapped install it is one more image to mirror, sign, CVE-scan and patch, plus a version pairing to document and a proxy route to configure. It only pays off with an independent UI release cadence or a CDN, and M1 has neither. The later split is a packaging change. | A second artefact with its own version matrix. CORS between two first-party origins. Inline-script XSS. A reload loop during a rollout. |
| **D5** | **Field masks (I5).** (1) No console path can ask for unmasked data: the API has no such parameter, and D2 forbids non-spec calls. (2) The console renders **only keys that are present**. A missing key is absent, never "hidden" and never a placeholder that implies a value. A masked fixed column arrives as `state: ""` with `assignment_group` absent (`internal/server/records.go:374`). The console shows that `""` as absent, never as a default or a "New" label, and hides the state control (N3). (3) Forms show a field only if the caller can read it, and enable it only if the caller can write it. The source is **`GET /api/v1/entity-types/{key}/capabilities`** → `{ops, readable, writable}`, built by the same `authz` code as the pipeline. **Conditions:** (c1) it answers only for the caller, with no parameter that names a subject (`user`, `group` and similar return `400`); (c2) `ops` means "allowed on at least one row" under ADR-010 rules: a UI hint that grants nothing, with no rule text in the response; (c3) the same embedding-client gate as `/records`; (c4) an entry in the `internal/tenancy/isolation` path registry with the cross-tenant actor (another tenant's key gives the reference 404). The server stays the authority, so a stale capability still meets `422 field_not_writable`. (4) There is no persisted client cache. TanStack Query is memory only and is cleared on logout and tenant switch. (5) **Canary check (B3, B4):** a new isolation-suite path kind `Browser` (`console/e2e/isolation/`), registered like `Stack` paths. **Seed:** entity type with field `secret` masked from role R, holding canary `CANARY-M-<uuid>`, and sibling field `visible`, readable by R, holding `CANARY-V-<uuid>`. Both are present in the record, a history change, an audit diff and the export range. **Walk:** as R, through every M1 screen that shows that record: portal view, workspace view, history, queue row, audit timeline (R as tenant admin whose mask still hides `secret`) and export. **Captured:** every HTTP response body, raw **and** decoded, including the export download body taken from the download event, not from XHR; the final DOM of each screen; and `localStorage`, `sessionStorage`, IndexedDB and cookies. **Assertions:** (a) `CANARY-M` (plain, JSON-escaped and URL-encoded forms) appears **nowhere**; (b) the key `secret` does not appear in **responses that carry records**: record, list, history, comments, audit entries and diffs, and the export. It may appear in `GET /entity-types/{key}`, capabilities and `400 masked_field` (RC4); (c) **positive control:** `CANARY-V` must be found on **every** screen visited. A screen that fails to load therefore fails the run. (d) For masked fixed columns, the value is asserted empty or absent. **Fixtures:** "mask removed" must turn (a) red, and "record not loaded" must turn (c) red. | A masked value reaching a browser through a screen, history, an export or a cache. A check that is always red (B3) or that passes because nothing loaded (B4). A capabilities answer that leaks other principals' rights. |
| **D6** | **Accessibility and i18n.** **WCAG 2.2 AA.** UI SDK provides ARIA, focus and keyboard behaviour per WAI-ARIA APG pattern (its `ACCESSIBILITY.md`). It makes no WCAG conformance claim and is unstyled. So contrast (1.4.3, 1.4.11), visible and unobscured focus (2.4.7, 2.4.11), target size (2.5.8), reflow at 320 px (1.4.10), error identification (3.3.1), landmarks, headings and table semantics are ours. **CI:** `@axe-core/playwright` on every e2e screen state, zero `serious`/`critical` findings; one keyboard-only e2e per journey (raise; work to resolved). **Manual, per release:** a screen-reader smoke pass (NVDA + Firefox, VoiceOver + Safari) on both journeys, covering at least Combobox, Date Picker, Dialog and Toast, recorded in the acceptance kit (U2). **i18n hook now, translations later:** every UI string goes through one ICU message catalog (only `en` ships); lint bans literal strings in JSX; CSS uses logical properties only. **Locale:** the ID token's `locale` claim, else `navigator.languages[0]`, else `en`. It is display only and never an API input. It picks number and date *format*. **Time zone: the tenant time zone only** (CTO ruling), from `GET /api/v1/tenant/settings/time-zone`, with the zone shown (`14:05 CET`). Business-hours and SLA calculations stay on the server. `Me.time_zone` stays out until a tenant asks. **Tenant labels:** one `labelOf(entityType, pointer)` returns the schema `title` or the key. TICK-899 stays parked, with its trigger moved to "first non-`en` tenant requirement or M2 planning". | Retro-fitting strings, focus and dates later. Two users reading different times for one SLA breach. |
| **D7** | **Testing.** **Unit** (Vitest): `forms-core`, formatting, the auth state machine (lazy refresh, single-flight, rotation failure → redirect), the contract-check script. **Component:** Vitest ≥ 4 browser mode with the Playwright provider, pinned to the widget's `@playwright/test` `1.65.2` (one browser download in CI). It covers `@nava/ui` wrappers (with `@ui-sdk/core/testing` where useful) and screens against an SDK mock typed from the generated schema, so a drifting mock fails `tsc`. **Browser e2e:** Playwright against the **real compose stack** (Postgres, PgBouncer, Keycloak, Temporal, `nava-core` serving the embedded console). It uses real Keycloak sign-in, Chromium + Firefox + WebKit for the two journeys, and Chromium for the rest. The D2 contract check, D5 canary check, D6 axe check and CI-C3 storage check run on the same traces. A new CI job `console` runs on changes under `console/`, `ui/`, `forms-core/`, `sdk/ts/` or `api/`. | Tests that pass against mocks and fail against the real API. |
| **D8** | **M1 screen scope** (table in §6). Portal: raise; my requests; record view with public comments and history. Workspace: queue; record view; edit with `If-Match`; **"Assign to me" and "Move to one of my groups"** (from `me.group_paths`); resolve through the published transitions; work notes; history. Admin shell: entity types (list, view, publish, backfill progress); access rules; explainer (the user id comes from a "copy id" action on authors in history and comments); audit timeline and export (CR-AUDIT-1). **Deferred, with trigger "first tenant workflow that needs cross-group routing":** assigning to any person or group, and any people search (`?q=`). **Names, not ids (G1, G4):** `GET /api/v1/principals?id=…` and `Me.display_name` + `Me.tenant_display_name` (specified in §6a). | Raw UUIDs on most screens. A tenant-wide people search, which is an enumeration surface, in the walking skeleton. |
| **D9** | **Tenant-visible diagnostics: deferred, with no placeholder in the M1 shell.** No tenant-filtered diagnostics read exists in the spec, and D2 forbids a private one. Adding a console area later is one route plus one nav entry. **Revisit trigger:** the first tenant-callable diagnostics endpoint lands in the spec (expected with Epic 20 or the function runtime), or the first M1 tenant support case needs a run history. | A "coming soon" area. A screen built on a non-public endpoint. |

## 3. Architecture

```mermaid
flowchart LR
  subgraph Browser
    C["console SPA (React 19, TanStack)"] --> SDK["@nava/sdk getToken()"]
    C --> AUTH["auth/session.ts (tokens in memory)"]
  end
  subgraph core["nava-core (one binary)"]
    CB["consolebundle: / and assets (embed.FS, CSP)"]
    EB["embedbundle: /embed/v1"]
    API["/api/v1 (D26 resolver, ACL, masks)"]
  end
  KC["Keycloak (realm nava, client nava-web, PKCE S256, rotation)"]
  C -- "GET index.html, assets, config.json" --> CB
  SDK -- "Bearer token, same origin" --> API
  AUTH -- "auth code + PKCE, refresh" --> KC
```

```mermaid
sequenceDiagram
  participant B as Browser
  participant N as nava-core
  participant K as Keycloak
  B->>N: GET / (index.html, no-cache, csp-nonce meta)
  B->>N: GET /console/config.json (issuer, client id, build id)
  B->>K: top-level redirect, code_challenge S256, state carries return path
  K-->>B: redirect back with code (no prompt if SSO session exists)
  B->>K: POST token endpoint (code, verifier)
  K-->>B: access 300 s, refresh, id token (kept in memory)
  B->>N: GET /api/v1/me with Bearer
  N-->>B: user, display name, tenant, groups
  Note over B,K: getToken() under 60 s left - one refresh, old refresh token now refused
```

```mermaid
flowchart TB
  CORE["@ui-sdk/core 0.1.0-beta.24"] --> RA["@ui-sdk/react 0.1.0-beta.24"]
  RA --> U["@nava/ui (only importer of ui-sdk)"]
  T["ui/tokens.css, --nava-* names"] --> U
  T --> W["widget nava-records (vanilla, shadow root)"]
  T --> E27["Epic 27 AI-built frontends"]
  F["@nava/forms-core"] --> U
  F --> W
  F --> E27
  U --> CON["console"]
  S["@nava/sdk"] --> CON
  S --> W
  S --> E27
```

## 3a. UI SDK in this design (the CTO's four questions)

Sources: the ui-sdk.dev docs, and the published tarballs of `@ui-sdk/core`, `@ui-sdk/react` and `@ui-sdk/web` (rev 1 and the Technical Architect's critique, both read statically).

1. **Framework, events and forms.** The console uses the **React adapter**. Components take typed controlled or uncontrolled props (`value` / `defaultValue` / `onValueChange` in `select.d.ts`). There is no custom-element event or property interop, so S4 is dropped. For forms, the adapter renders hidden native `<input>`s (`form-inputs.js`), so a native `<form>`, `FormData` and reset work. `forms-core` builds the field list from the published schema and capabilities. UI SDK's Field connects label, description and error. The server's `422` `errors[].pointer` is mapped onto the field. Client checks are hints, and the server decides (I4). **SSR:** not chosen, because it would need a Node runtime in production. U4 (elements render before upgrade) only matters if Epic 27 server-renders.
2. **One design system.** The shared contract is `tokens.css`, the `--nava-*` custom-property names and `forms-core` (T5). The widget themes through `--nava-*` on its open shadow root (`widget/src/element.ts`). It has no `::part()`, so rev 1's `::part()` wording was wrong. UI SDK components are unstyled and expose `data-slot` and state attributes, so `@nava/ui`'s CSS styles them from the same tokens. "Custom parts" (`createParts`) is UI SDK's API for building a component from parts. In M1 we use it only if a Nava composite needs its own behaviour. **Recorded dissent:** rev 1 (Solution Architect) and the UX Design Lead preferred one set of shared elements across the console and the widget. That stays open for Epic 27 and is not settled against it.
3. **Self-hosted, air-gapped, no CDN.** All three packages are Apache-2.0, with no install scripts and no runtime `dependencies`. Across the tarballs, `fetch(`, `XMLHttpRequest`, `sendBeacon`, `eval(`, `new Function` and remote URL literals match 0 files; the only `url()` values are `data:` SVG icons. The packages come from npm (or the installation's mirror) with lockfile integrity hashes, are bundled by Vite and listed in the SBOM, and the licence text ships in the bundle's third-party file. CI-C10 keeps this true after every upgrade. **Pin-list entry** (the Technical Lead adds it to `docs/pins.md` with the plan):
   ```
   @ui-sdk/core   0.1.0-beta.24  exact. Beta (first published 2026-11-12). Upgrade only as a deliberate PR running the full e2e + axe + CSP header suite.
   @ui-sdk/react  0.1.0-beta.24  exact, same beta as core. Peer: react >=19.
   @ui-sdk/web    not used in M1. npm "latest" tag lags (beta.23 on 2026-12-08); never install untagged.
   ```
4. **Accessibility toward WCAG 2.2 AA.** UI SDK gives APG roles, names, states and keyboard handling (claimed, with no conformance claim). Everything else in D6 is ours, and D6's gates prove it, not the vendor's claim.

## 3b. Is UI SDK built on shadcn, and can shadcn give us the grid and nav layout? (owner's question)

**In plain words:**
- UI SDK is **not** built on shadcn/ui. It is published by the same author: the only npm maintainer of `@ui-sdk/*` is "shadcn", and `shadcn` is one of its npm keywords. But it is a separate library with its own code.
- shadcn/ui is a set of components you copy into your project. They are styled with Tailwind and built on Base UI or Radix. UI SDK uses none of these.
- **Yes, we use shadcn's table and sidebar layouts**, but as **source we copy and adapt**, not as a dependency. We keep their structure and behaviour, restyle them with our own design tokens, and swap the few interactive parts (menus, tooltips, the mobile drawer) for UI SDK. That keeps one component library and one token set, and it works with no internet.

**Evidence.** I checked the published tarballs of `@ui-sdk/core` and `@ui-sdk/react` `0.1.0-beta.24`, `npm view`, and shadcn's registry source (`ui.shadcn.com/r/styles/{base-nova,radix-nova}/{sidebar,table}.json`), all on 2026-12-08:

| Question | Finding |
|---|---|
| UI SDK runtime dependencies | `@ui-sdk/core`: none. `@ui-sdk/react`: peers `react`/`react-dom` ≥ 19 and `@ui-sdk/core` only. |
| Radix or Base UI inside UI SDK | No `@radix-ui` or `@base-ui` import in either tarball. |
| Tailwind inside UI SDK | None in code (it ships no CSS framework). The docs show Tailwind only as an optional way to style its `data-slot` attributes, next to plain CSS. |
| Link to shadcn | npm maintainer `shadcn <m@shadcn.com>`, keyword `shadcn`, and shadcn's avatar used in doc samples. Same author, separate code. |
| shadcn `table` | Plain `<table>`/`<thead>`/`<tr>`/`<td>` wrappers. Imports only `react` and `cn`, with Tailwind classes. No primitives. |
| shadcn Data Table | A guide, not a package. TanStack Table (which we already chose) + `Table`, plus `DropdownMenu`, `Checkbox`, `Button`, `Input`, `Select` (Base UI or Radix underneath). |
| shadcn `sidebar` | Imports `@base-ui/react` (base style) or `radix-ui` (radix style), plus its own `sheet` (mobile), `tooltip`, `button`, `input`, `separator`, `skeleton`, `use-mobile`, and `class-variance-authority`. **Persists open/closed in a cookie** `sidebar_state` (7 days). Keyboard shortcut Ctrl/Cmd+B. Sets `--sidebar-width` through React `style` props. Tailwind classes throughout. |
| shadcn/ui licence | MIT (`LICENSE.md`, "Copyright (c) 2023 shadcn"). |

**Check against our constraints:**

| Constraint | shadcn as-is | What we do |
|---|---|---|
| Strict CSP (D4) | React `style` props are set through the DOM (CSSOM) in an SPA, and CSP does not block that, so they pass. Radix/Base UI style injection is not verified under our CSP. | We remove Base UI/Radix entirely (next row), so the question does not arise. `--sidebar-width` becomes a class in CSS. The extended S2 renders `DataTable` and `AppShell` too. |
| One component library (D1) | It would add Base UI or Radix as a second primitive library beside UI SDK. **Fails.** | `DropdownMenu` → UI SDK Menu, `Checkbox`/`Button`/`Input`/`Select` → UI SDK, `Sheet` → UI SDK Drawer, `Tooltip` → UI SDK Tooltip. `class-variance-authority` is not needed. |
| One token set, no Tailwind (D1) | Tailwind utility classes and shadcn's own variables (`--background`, `--sidebar`, …). **Fails as-is.** | Classes become plain CSS in `ui/` on `--nava-*`. Tailwind is build-time only, so CSP and air-gap are **not** the reason. The reasons are a second styling vocabulary beside `tokens.css`, and that the widget's shadow root cannot use the page's utility classes. Revisit at Epic 27 planning if its generators emit shadcn + Tailwind code; Tailwind v4 can map its theme onto `--nava-*` then. |
| No storage (D3, CI-C3) | Sidebar writes the `sidebar_state` cookie. **Fails.** | The cookie is removed. Open/closed lives in memory, and the default comes from the viewport. |
| Air-gapped | Copied source, no runtime fetch. **Passes.** | MIT notice kept in `ui/THIRD_PARTY.md` and in a header comment on each adapted file. |
| Accessibility (D6) | Table semantics pass. The sidebar shortcut is a modifier chord, so WCAG 2.1.4 does not apply. | Add `<nav aria-label>`, `aria-current="page"`, `<th scope>` and `aria-sort` header buttons. Ignore the shortcut while focus is in an editable field. axe and the keyboard journeys cover both. |

**What we adopt:**
- **`DataTable` (queue, my requests, audit timeline):** the shadcn Data Table composition on TanStack Table, with `manualSorting` and `manualPagination` because the server sorts and pages (cursor) and `describeTotal` gives the count. Columns come only from fields the caller can read (D5), since sorting or filtering on a masked field is a `400 masked_field`. Row action: "Assign to me". Column visibility uses UI SDK Menu. Row selection is not in M1.
- **`AppShell`:** the shadcn Sidebar structure (provider, header, groups, menu, collapsible-to-icons, inset content) and a top bar from the sidebar blocks, with the changes above. Mobile uses UI SDK Drawer. Nav groups are Portal, Workspace and Admin, shown by `me` and capabilities.

## 4. Options considered

### D1 stack
| Option | Why it lost |
|---|---|
| **React 19 + `@ui-sdk/react` + TanStack (owner direction, CTO tie-break)** | **Chosen.** |
| React 19 + `@ui-sdk/web` custom elements, shared with the widget (rev 1) | One element set everywhere, but it carries custom-element interop risk inside React (event and prop typing, a spike) and would have changed the widget under ADR-007 D7's single-chunk budget now. Re-weighed with Epic 27 (recorded dissent). |
| React + React Aria (rev 0) | The owner directed UI SDK, and there was no defect to justify React Aria. No gap remains for it to fill. |
| Angular, Vue, Svelte, or Lit with no app framework | No requirement met better. `@ui-sdk/react` and TanStack are React-first. |
| Styled kits (MUI, Ant, Chakra) | Their theme cannot be shared with the widget's `--nava-*` contract, and they lock in a visual style. |
| Next.js / any SSR | Needs a Node server in production to ship, patch and mirror air-gapped. M1 has no need for it. |
| JSONForms for record forms | One interpreter in `forms-core` keeps the widget and console identical and CSP-clean. |

### Grid and nav layout (§3b)
| Option | Why it lost |
|---|---|
| **shadcn Table/Data Table + Sidebar adapted as source: plain CSS on `--nava-*`, UI SDK in place of Base UI/Radix, no cookie** | **Chosen.** |
| shadcn components as-is (Tailwind + Base UI/Radix) | A second primitive library and a second token vocabulary; the sidebar cookie breaks D3/CI-C3. |
| Write grid and shell from scratch | Re-solves layout and TanStack wiring that shadcn already has, under a licence (MIT) that allows reuse. |
| A data-grid product (AG Grid and similar) | M1 needs a semantic table, not cell focus or range selection. It would be a new vendor and a heavy bundle. |

### D3 token storage
| Option | Why it lost |
|---|---|
| **In memory, with rotation and no reuse; top-level redirect on reload** | **Chosen.** Security accepted it with B1 and B2 fixed. |
| Backend-for-frontend (session cookie in `nava-core`) | It adds server session state, CSRF defence and a second authentication path into `/api/v1`. Script in the page can still ride the session either way (Security, Q1). Revisit after a pen-test finding or a tenant requirement. |
| `localStorage` / `sessionStorage` refresh token | Any XSS reads it, and it survives the tab. |
| Service-worker token holder | Same XSS exposure, more moving parts. |
| Hidden-iframe silent renew | Breaks under third-party-cookie blocking (ADR-007 D1). |

### D4 serving
| Option | Why it lost |
|---|---|
| **`nava-core` from `embed.FS`** | **Chosen.** |
| Separate static container | One more image to mirror, sign, scan and pair with a version, for an independent cadence or CDN that M1 does not need. Revisit trigger in RC3. |
| Separate origin | CORS for first-party calls, and extra origin configuration per install. |
| Per-response nonce in `index.html` | Needs templating, which ends static `embed.FS` serving. It is only the S2 fail path, as an amendment. |

### D5 capability discovery
| Option | Why it lost |
|---|---|
| **`GET /entity-types/{key}/capabilities`, caller only, conditions c1–c4** | **Chosen** (Security confirmed it). |
| Try the write and show the 403/422 | Users fill in forms they can never submit. |
| Send the ACL policy to the browser | It is admin-only, and it exposes other principals' rights. |
| `/access/explain` per field | One call per field. It is built for admins, not for rendering. |

### D8 names (G1)
| Option | Why it lost |
|---|---|
| **Batch lookup by id from `principals`/`groups` under RLS** | **Chosen** (Security addendum). |
| Narrow to principals on records the caller can read | An expensive reachability check that could itself become an oracle. It hides only ids that leaked outside the system. Deferred (`AR-TICK-1366-01`). |
| Look up in the Keycloak admin API | Keycloak users are realm-wide and can belong to two organizations, so the lookup would resolve another tenant's people (I1, I2). |
| Names embedded in every record response | Changes every record-bearing response and its cache, and still needs a lookup for audit actors. |

## 5. Risks and accepted residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| RC1 | **Session riding while the console is open, plus one refresh window.** A script in the page can call the API with the live token and can start a new sign-in while the SSO session lives; a BFF would not stop this either. A stolen refresh token is single-use. If the attacker refreshes first, the console's next refresh is refused and the user is sent to sign in, so the theft becomes visible. A chain the attacker keeps rotating still ends at the session limits (30 min idle, 10 h max). The bounds are strict CSP, no third-party script and no inline script. | Security & Multi-Tenancy Reviewer | Any third-party or inline-script need; a pen-test finding (→ BFF). |
| RC2 | A reload or new tab costs a Keycloak redirect round trip (measured by S1). Unsaved form input is lost, with a `beforeunload` warning. | UX Design Lead | S1 p95 > 1 s → a "Signing you in…" screen that keeps the shell layout. |
| RC3 | A UI-only fix needs a `nava-core` release. | Technical Lead | UI releases needed more often than core releases, or a customer requires the UI on a separate host. |
| RC4 | Entity-type schemas (property names, titles) are readable by every tenant user, including the names of masked fields. Values never are. **Condition:** a schema never carries record data (no `default` or `examples` taken from records). | Security & Multi-Tenancy Reviewer | A tenant treats a field's existence as confidential. |
| RC5 | Capabilities can go stale between fetch and submit; the server still refuses. | Technical Lead | None (by design). |
| RC6 | UI SDK is beta (`0.1.0-beta.N`, 24 betas in 26 days, one npm maintainer, "APIs may still change"). It has no WCAG conformance claim and no support policy. **Accepted (CTO).** Mitigation: exact same-beta pins, upgrades only as deliberate PRs through the e2e + axe + CSP suite, only `ui/` imports it, one wrapper per component. | Solution Architect | 1.0 release; no release for 90 days; an upstream a11y or security defect left unfixed for a milestone. |
| **`AR-TICK-1366-01`** | A tenant user can resolve the display name of any same-tenant principal or group whose id they hold. Ids are UUIDv7 with 74 random bits and come from data the caller could already read. Added to `docs/security/accepted-risks.md` in the ADR PR. | Security & Multi-Tenancy Reviewer | A tenant treats group membership (for example a confidential HR group) or a person's identity as confidential within the tenant → narrowing, or a `hidden` flag on the group. |

## 6. M1 screens and the API they use (D8)

| Area | Screen | API (in `openapi.yaml` today unless marked **new**) |
|---|---|---|
| All | Session, nav, tenant name | `GET /me` (**new fields** `display_name`, `tenant_display_name`), `GET /tenant/settings/time-zone` |
| All | People and group names | **new** `GET /principals?id=…` (§6a) |
| Portal | Raise | `GET /entity-types` + **new** `GET /entity-types/{key}/capabilities` per type to find the types the caller can create (N+1; fine while Incident is the only type; revisit trigger: a second raisable type), `GET /entity-types/{key}`, `POST /records/{entity}` with `Idempotency-Key` |
| Portal | My requests / follow | `GET /records/{entity}` (requester = me), `GET /records/{entity}/{id}`, `GET/POST .../comments` (`public`), `GET .../history`. **Freshness:** TanStack Query refetches on focus and every 30 s on the open record. There is no push channel, so no live updates. |
| Workspace | Queue | `GET /records/{entity}` filtered by assignment group ∈ `me.groups` and state; cursor paging; `describeTotal`; TanStack Table; `field_not_ready` shows "Still indexing, NN%" from `index_progress` |
| Workspace | Record view, edit, assign, resolve | `GET`, `PATCH` with `If-Match` (412 → reload-and-merge dialog). Assign to me: `PATCH assignee = me.user_id`. Move to my group: `PATCH assignment_group` from `me.group_paths`. Resolve: the legal next states from the published `states`/`transitions`, sent as `PATCH {state}`. A masked `state` hides the control. |
| Workspace | Work notes, history | `POST .../comments` `visibility=internal` (shown only if capabilities has `internal`), `GET .../history` |
| Admin | Entity types | `GET/POST /entity-types`, versions, publish, `GET .../backfill/failures` for progress and failures after publish |
| Admin | Access rules | `GET/PUT /entity-types/{key}/access` with `If-Match` |
| Admin | Explainer | `GET /access/explain`; the user id comes from "copy id" on history and comment authors |
| Admin | Audit timeline, export | `GET /audit/entries`, `GET /audit/entries:export`. Export is an SDK fetch → Blob → download (no `<a href>`, because tokens are in memory), with the range capped at 31 days per export and progress shown. |
| All | **Shared states (G5)** | 403 (an admin item opened without rights); the reference 404; session expired or refresh refused; 412 conflict; chunk-load "Update available" (D4); offline / 5xx; `field_not_ready`. Designed by the UX Design Lead. |

Any further gap found while planning becomes an additive OpenAPI change, never a private endpoint (D2).

### 6a. New API reads (specified here, built through the plan)

**`GET /api/v1/principals?id=<uuid>,<uuid>,…`**: G1-S1 and G1-S2 are binding.
- Reads only `principals` and `groups` inside `InTenantTx` as `nava_app` (RLS forced on `app.tenant_id`, `db/migrations/00003_identity_tables.sql`). **Never** the Keycloak admin API.
- Response: `200 {items: [{id, kind: "user"|"group", display_name}]}` holds **only the ids that resolved**. Another tenant's id, an unknown id, a malformed id and a disabled principal all look the same: absent. There is no per-id 404 and no `errors[]`. Tombstoned principals in the caller's own tenant still resolve, because history needs their names.
- Exactly `{id, kind, display_name}`. Never `email`, and never a `username` fallback: an empty name is `null`, and the UI shows "User" plus a short id. A group's `display_name` is its path relative to the tenant root (as in `Me.group_paths`), never `/t/<tenant_id>/…`.
- More than 100 ids → `400`. Any `q`, `name`, `email`, `user` or `group` parameter → `400`. The embedding-client gate is the same as for `/records`. 429 applies.
- Needs `principals.display_name text NULL`, written by groupsync under the existing `WITH CHECK` policy (I1, I3 unchanged; migration in the plan).

**`Me.display_name`, `Me.tenant_display_name`:** from the tenant's own rows, never email.

**`GET /api/v1/entity-types/{key}/capabilities`:** D5(3), conditions c1–c4.

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `GET /principals` | 200 for own-tenant user and group ids; tenant A token asking for `[A-user, B-user, B-group, random-uuid]` returns exactly `[A-user]`; body for `[B-user]` byte-identical to body for `[random-uuid]`; malformed id is absent, not 400; tombstoned own principal resolves; 101 ids → 400; `q`/`name`/`email`/`user`/`group` → 400; no `email` key in any response; null `display_name` stays null; group path is tenant-relative; 401 no token; 403 `client_not_enabled`; forged `X-Tenant-Id` ignored; 429 with `Retry-After`; read-only (no write, no audit row); registered in `internal/tenancy/isolation`. |
| `GET /entity-types/{key}/capabilities` | 200 with `ops`/`readable`/`writable` equal to `authz` for every field in the S10 mask fixtures; `user`/`group` parameter → 400; 401; another tenant's key → reference 404, byte-identical to an unknown key; 403 `client_not_enabled`; forged `X-Tenant-Id` ignored; 429; read-only; registered in `internal/tenancy/isolation`. |
| `GET /me` | `display_name` and `tenant_display_name` present, never an email; existing scenarios unchanged. |

## 7. Spikes that gate the plan (none needs a CPU slot)

| Spike | Question | Pass | If it fails |
|---|---|---|---|
| **S1** Keycloak org selection and reload cost | With the pinned Keycloak, does bare `organization` scope make a two-org user pick one and give a single-org token? Is there no prompt for a one-org user? What is the reload-redirect p95 (dev stack, Chromium/WebKit, a handful of loads)? Do PKCE S256 enforcement and refresh rotation behave as CI-C11/C12 expect? | A single-org token after the pick; no prompt for a one-org user; number recorded; reuse refused; no-verifier code refused. | A console tenant picker fed by a public alias list, sending `organization:<alias>`, as an amendment. A realm-attribute mismatch is fixed in the realm template. |
| **S2 (extended)** UI SDK under strict CSP + axe | A Vite build of React 19 + `@ui-sdk/react@0.1.0-beta.24` + TanStack Router/Query/Table rendering Button, Input, Field, Select, Combobox, Date Picker, Dialog, Menu, Tabs, Toast, Tooltip, Pagination, Timeline and a TanStack Table, served with the **exact** D4 header and the `csp-nonce` meta tag, in Chromium, Firefox and WebKit. | Zero `securitypolicyviolation` events and CSP console errors on all three engines; every component visibly styled from `tokens.css`; axe with zero serious/critical findings; keyboard-only open and close of Dialog, Menu and Select. | A per-response nonce (`style-src 'self' 'nonce-…'`) templated into `index.html`, as an amendment. **`'unsafe-inline'` is never the fallback.** |
| **S3** `forms-core` extraction | Can the widget import `forms-core` and still pass `check:chunks` (single chunk) and its e2e, with the bundle size recorded before and after? | Widget tests green, one chunk, size recorded. | The console vendors its own copy behind the same tests until it is fixed. |

## 8. Tests that prove the decisions

| Id | Test | Catches |
|---|---|---|
| CI-C1 | Contract check over the e2e HAR (D2) | A call not in the spec; any operator call. |
| CI-C2 | ESLint network-primitive ban; `@ui-sdk/*` imports only from `ui/` (D1, D2) | Raw `fetch`; beta API spreading across screens. |
| CI-C3 | Storage scan after sign-in, refresh, tenant switch and logout. `localStorage`, `sessionStorage`, IndexedDB and our cookies must hold no JWT-shaped value and **no key outside the allowlist**. The allowlist in M1 has one entry: the D4 reload-guard key (build id). | Tokens or library state persisted (T8). |
| CI-C4 | Logout and tenant switch: fresh calls, empty query cache, the old tenant's record id gives the reference 404; a second tab drops its token on the `BroadcastChannel` logout (D3) | Stale tenant data; a tab that keeps its token after logout. |
| CI-C5 | Canary check per D5(5): value checked everywhere, key checked in record-carrying responses only, positive control on every screen, escaped forms, export body; fixtures "mask removed" and "record not loaded" turn it red | Masked value reaching the browser; a vacuous pass. |
| CI-C6 | Response headers on `/`, assets and `config.json`: CSP exactly as in D4, cache headers, `nosniff`, `frame-ancestors 'none'`, `csp-nonce` meta present | Header regressions. |
| CI-C7 | axe zero serious/critical; keyboard-only journeys (D6) | Accessibility regressions. |
| CI-C8 | Journeys e2e on three engines against the real stack (D7) | Integration breakage. |
| CI-C9 | Capabilities API scenarios (§6a), including the isolation-registry entry | Capabilities disagreeing with enforcement; cross-tenant reach. |
| CI-C10 | Air-gap guard: built console and widget bundles have no `http(s)://` in `url()`, `@import`, `import()` or `src` (except the configured issuer), and no `eval`/`new Function` | An upgrade that pulls in a CDN asset. |
| CI-C11 | `internal/identity/contracttest`: refreshing twice with the same refresh token, the second is refused; session limits match the realm template (B1) | Reusable refresh tokens. |
| CI-C12 | contracttest: an authorize request on `nava-web` without `code_challenge` is refused; the same for a host client created by `EnsureHostClient`; the password grant on `nava-web` is refused (B2, N1) | Code interception; password grant on the browser client. |
| CI-C13 | Principals API scenarios (§6a), including the cross-tenant byte-identity test and the isolation-registry entry | A cross-tenant name oracle; email leak. |
| CI-C14 | The production realm template has no wildcard and no `http://` redirect URI, and no `nava-test` client (N2) | Dev settings shipped to production. |

## 9. Invariant check (I1–I9, ADR-001)

| Inv. | Effect |
|---|---|
| I1, I3 | One nullable column, `principals.display_name`, written under the existing policy. New reads run in `InTenantTx` as `nava_app`. No new role, grant or policy. |
| I2 | The tenant comes only from the token's organization. The console never sends one, and switching tenant means a new token. Principals are never resolved through the realm-wide IdP. |
| I4 | Edits send `If-Match`; a 412 is shown, never retried blindly. |
| I5 | D5; capabilities reuses the enforcement code; canary check with a positive control. |
| I6, I9 | Not touched. |
| I7 | Every create and comment carries a per-submission `Idempotency-Key`. |
| I8 | The console is a public-API client like any integrator (D2). |

## 10. Open questions

None blocking. The Technical Architect and the Security & Multi-Tenancy Reviewer re-check the blocking items (T1, T3; B1–B4, G1-S1, G1-S2) on this revision.
