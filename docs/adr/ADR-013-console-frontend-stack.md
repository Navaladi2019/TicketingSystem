---
type: adr
id: ADR-013
title: "Platform console (D13): React 19 + UI SDK + TanStack, shadcn grid and nav as source, served by nava-core, in-memory OIDC with PKCE and rotation, browser canary check for field masks"
status: ACCEPTED
accepted: 2026-12-08 (Solution Architect verdict, TICK-1366, PR #1169)
date: 2026-12-08
issue: TICK-1366
rfc: docs/adr/ADR-013/rfc/RFC-031-console-frontend-stack.md (rev 2 with §3b; rev-0/ and rev-1/ archived)
supersedes: none
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES T1, T3; re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES B1-B4, G1-S1, G1-S2; re-check APPROVE); UX Design Lead (round 1, rulings folded in); CTO (chair, D1 tie-break)"
---

# ADR-013: The platform console: frontend stack, sign-in, serving and field-mask safety

**Status: ACCEPTED** on 2026-12-08 by the Solution Architect (merge policy set by vknavaladi), after the Technical Architect critique and the CTO tie-break. Verdict on TICK-1366, PR #1169. Critique round 1: Technical Architect CHANGES (T1, T3), Security & Multi-Tenancy Reviewer CHANGES (B1–B4, then G1-S1 and G1-S2), UX Design Lead conditions G1–G5 and U1–U4. The CTO broke the D1 tie (below). Re-check of rev 2: Technical Architect **APPROVE**, Security **APPROVE**, no isolation gap.

> **Invariants source.** The project description is empty. Checked against I1–I9 in [[ADR-001-platform-blueprint]] §1 (I8 as amended by ADR-012 D12).

## In plain words

- **What changes:** the platform gets its own browser screens: a portal where requesters raise and follow tickets, a workspace where fulfillers work them, and an admin console. It is one web app, built on React with the owner's chosen libraries (UI SDK for controls, TanStack for routing, data and tables), and served by the server program we already ship.
- **Why:** the Milestone 1 backend works, but nobody can use it without screens. Epic 26 cannot be planned until this choice is recorded.
- **What you'll see when it's done:** a requester signs in, raises an incident and follows it. A fulfiller takes it from a queue, assigns it to themselves, adds a note and resolves it. An admin looks at entity types, access rules, the access explainer and the audit log. People show by name. Nothing new to install.
- **Codes used below:** D1–D9 are this ADR's decisions. SPA: a single-page app (one HTML page plus JavaScript). PKCE: the sign-in flow for browser apps. CSP: Content-Security-Policy, the browser's rule list for scripts and styles. WCAG: the web accessibility standard. UI SDK: `@ui-sdk/*` (ui-sdk.dev). shadcn/ui: a set of copy-in component sources.

## Decision

| # | Decision |
|---|---|
| **D1** | **Stack.** React 19, TypeScript strict, Vite. An SPA with no server-side rendering. **Components:** `@ui-sdk/react` + `@ui-sdk/core`, both exactly `0.1.0-beta.24`, always at the same beta. Only `ui/` may import `@ui-sdk/*` (ESLint). `@ui-sdk/web` is not used in M1. React Aria is not used. **TanStack:** Router, Query (memory only) and Table. There is no global client store. **`@nava/ui`** (`ui/`) holds `tokens.css` (`--nava-*` custom properties, dark mode via `prefers-color-scheme`), CSS keyed on UI SDK's `data-slot` and state attributes, one thin wrapper per UI SDK component, and the layout pieces. **`@nava/forms-core`** (no framework) holds the schema → field model and the ADR-007 D8 rule interpreter; both the widget and the console use it. **Shared design-system contract** for the widget and Epic 27: `tokens.css`, the `--nava-*` names and `forms-core`. The widget keeps its vanilla element (ADR-007 D7/D8 unchanged). **UI SDK features not used in M1:** Preferences, persisted Resizable, `preferencesScript`, the CDN loader, and the **agent bridge** (`createAgent`, `registerTools`, WebMCP). The bridge exposes UI actions to in-browser agents, so it is a new control surface. It is parked for Epic 27, pending a Security review. **Grid and nav from shadcn, as source.** UI SDK is not built on shadcn/ui and has no Radix or Tailwind dependency. The owner's framing: UI SDK is the primitive layer **under** shadcn/ui. The queue and audit grid copy shadcn's Data Table recipe (TanStack Table over native `<table>`) into `ui/`, with server cursor paging (`manualPagination`, `manualSorting`). The shell copies shadcn's Sidebar structure (provider, collapsible-to-icons, header/content/footer/group/menu, keyboard toggle) and a top bar. In both, Radix parts are replaced by `@ui-sdk/react` (Drawer, Tooltip, Menu, Checkbox), Tailwind/cva classes are rewritten as `ui/` CSS on `--nava-*`, and the `sidebar_state` cookie is dropped. No Radix, no Tailwind, one token set. Reason: Radix Dialog's scroll lock injects a `<style>` element with no nonce, which D4 blocks, and a second style vocabulary would split the design system shared with the widget. **Developers may run `shadcn init -b ui-sdk`** (or add shadcn components) while writing code, as long as the committed output follows the same rules: no Radix, no Tailwind, `ui/` CSS on `--nava-*`, no `sidebar_state` cookie, `@ui-sdk/*` at the pinned beta. shadcn/ui is MIT: its notice is kept in `ui/THIRD_PARTY.md` and in a header comment on each adapted file. Repo: npm workspaces `sdk/ts`, `widget`, `ui`, `forms-core`, `console`. |
| **D2** | **Public API only.** The console calls the platform only through `@nava/sdk`. CI enforces it three ways: ESLint bans `fetch`, XHR, `WebSocket`, `EventSource` and `axios` in `console/` and `ui/`, except the OIDC module's calls to the Keycloak token and end-session endpoints; SDK paths are typed; and a HAR contract check fails on any e2e request whose `(method, path template)` is not in `openapi.bundled.yaml`, and on any `/api/v1/operator/*` call. |
| **D3** | **Sign-in and session.** Auth code + PKCE S256 on the public client `nava-web`, scope `openid organization` + the `nava-api` audience. **Realm settings:** `revokeRefreshToken: true` and `refreshTokenMaxReuse: 0`; `ssoSessionIdleTimeout: 1800` and `ssoSessionMaxLifespan: 36000`, set explicitly; on `nava-web`, `pkce.code.challenge.method: S256` and `directAccessGrantsEnabled: false`. `EnsureHostClient` sets S256 on every public host client it creates or adopts. Tests that need the password grant use `nava-test`, which exists only in the dev and CI realm. **Tokens live only in memory** (`console/src/auth/session.ts`), never in any browser storage, cookie or URL. `getToken()` refreshes lazily and single-flight when less than 60 s remain. A refresh failure, or a 401 after one retry, triggers a top-level sign-in redirect. A reload or new tab does a top-level redirect with no prompt while the SSO session lives, with the return path carried in the OIDC `state`. Forms with unsaved changes warn on `beforeunload`. The tenant comes only from the token's single organization (D26), and "switch tenant" clears all state and signs in again. **Logout:** clear tokens and the query cache, broadcast on `BroadcastChannel('nava-session')`, then RP-initiated logout. The installer writes `redirectUris`/`webOrigins`, and the production template allows no wildcard and no `http://` redirect URI. |
| **D4** | **Served by `nava-core`** from `embed.FS` (`internal/consolebundle`, `task console:embed`) at `/`, with an `index.html` fallback outside `/api/`, `/embed/`, health and metrics. `index.html` carries `<meta property="csp-nonce">` with no value, so UI SDK uses constructed style sheets. **CSP:** `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self' <issuer>; form-action 'self' <issuer>; frame-ancestors 'none'; base-uri 'none'; object-src 'none'`, plus `nosniff`, `Referrer-Policy: no-referrer` and COOP `same-origin`. `'unsafe-inline'` is never allowed for scripts, and a style exception needs Security sign-off. Config (issuer, client id, build id) comes from `/console/config.json`. Hashed assets are `immutable`; `index.html` and the config are `no-cache`. One commit builds the console, API and SDK. A chunk-load failure reloads once per build id, then shows "Update available". **Air-gapped:** UI SDK and shadcn code are npm or vendored source with lockfile hashes, bundled by Vite and listed in the SBOM; there is no CDN and no remote font. **No separate container:** for an air-gapped install it would be one more image to mirror, sign, scan and version-pair, for an independent cadence or CDN that M1 does not have. |
| **D5** | **Field masks (I5).** The console cannot ask for unmasked data (no such API, and D2). It renders only keys that are present, and shows a masked fixed column (`state: ""`, `assignment_group` absent) as absent. **`GET /api/v1/entity-types/{key}/capabilities`** returns `{ops, readable, writable}` from the same `authz` code as the pipeline. It answers for the caller only, with no subject parameter; `ops` means "allowed on at least one row" and carries no rule text; it has the `/records` client gate; and it is registered in `internal/tenancy/isolation`. There is no persisted cache. **Canary check** (isolation path kind `Browser`): a masked field `secret` holds `CANARY-M-<uuid>` and a readable sibling `visible` holds `CANARY-V-<uuid>`, in a record, history, audit diff and the export range. Walking every M1 screen as the masked role, `CANARY-M` (plain, JSON-escaped, URL-encoded) must not appear in any response body, export download body, DOM or storage. The key `secret` must not appear in record-carrying responses (it may appear in the schema, capabilities and `masked_field`). `CANARY-V` must appear on every screen. The fixtures "mask removed" and "record not loaded" must each turn the check red. |
| **D6** | **WCAG 2.2 AA.** UI SDK provides APG behaviour but claims no conformance, so contrast, focus, target size, reflow, errors and table semantics are ours. **CI:** axe with zero serious/critical findings on every e2e state, plus keyboard-only journeys. **Each release:** a manual NVDA and VoiceOver pass on both journeys. **i18n:** one ICU catalog (only `en` ships), no literal strings, logical CSS. The locale comes from the ID token `locale`, then the browser, then `en`. **The tenant time zone only**, with the zone shown. `labelOf()` is the hook for tenant labels, and TICK-899 stays parked until the first non-`en` tenant requirement or M2 planning. |
| **D7** | **Testing.** Unit tests in Vitest. Component tests in Vitest ≥ 4 browser mode, with Playwright `1.65.2` and an SDK mock typed from the schema. Browser e2e with Playwright on the real compose stack with real Keycloak, three engines for the two journeys. A `console` CI job. |
| **D8** | **M1 screens.** Portal: raise; my requests; record view with public comments and history. Workspace: queue; record view; edit with `If-Match`; "Assign to me"; "Move to one of my groups"; resolve through the published transitions; work notes; history. Admin: entity types (with backfill progress); access rules; explainer (user id from "copy id"); audit timeline; export (31-day cap; SDK fetch → Blob). Shared states (G5). **Names:** `GET /api/v1/principals?id=…` and `Me.display_name` + `Me.tenant_display_name`. Assigning to any person or group, and people search, are deferred until the first tenant workflow needs cross-group routing. |
| **D9** | **Tenant-visible diagnostics deferred**, with no placeholder in the shell. Revisit when the first tenant-callable diagnostics endpoint lands in the spec, or an M1 support case needs a run history. |

**`GET /api/v1/principals` contract (G1-S1, G1-S2):** it reads `principals`/`groups` only, inside `InTenantTx` as `nava_app`, and **never** the Keycloak admin API. The response is `200 {items:[{id, kind, display_name}]}` with only the ids that resolved. Another tenant's id, an unknown id, a malformed id and a disabled principal all look the same: absent. Tombstoned own principals still resolve. No email and no username fallback: an empty name is `null`. Group names are tenant-relative paths. More than 100 ids, or a `q`/`name`/`email`/`user`/`group` parameter, gives 400. It has the `/records` client gate and an isolation-registry entry. The new column `principals.display_name text NULL` is written by groupsync under the existing policy.

## Context it rests on

D26 tenant resolution (ADR-001 A.1). ADR-007 (`@nava/sdk`, widget, `NAVA_FIRST_PARTY_CLIENTS`, `internal/embedbundle`). Field masks are row-independent (`internal/authz/mask.go`). Facts checked statically: `@ui-sdk/*` `0.1.0-beta.24` tarballs (no runtime dependencies, no Radix or Tailwind, `style.js:44-53` nonce path), and shadcn registry sources `ui.shadcn.com/r/styles/{new-york-v4,base-nova,radix-nova}/{table,sidebar,…}.json`. All checked 2026-12-08 by the Solution Architect and the Technical Architect.

## Consequences

- New workspaces `ui/`, `forms-core/` and `console/`; new package `internal/consolebundle`; and a `console` CI job.
- **Realm change:** every test and acceptance kit that uses the password grant on `nava-web` moves to `nava-test` (N1). Host clients registered **before** this change are reconciled to PKCE S256, and CI-C12 covers one pre-existing client.
- **S1 gates CI-C11.** If Keycloak scopes `revokeRefreshToken` differently than assumed, fix the realm template, not the test.
- Additive API: `GET /principals`, `GET /entity-types/{key}/capabilities`, and the two `Me` fields. One migration adds `principals.display_name`.
- A UI-only fix ships as a `nava-core` release.
- `docs/pins.md` gains the `@ui-sdk/*` rows (exact, same beta; `@ui-sdk/web` not used).
- Handbook: the Technical Lead adds console, sign-in and design-system pages with the plan.

## Spikes that gate the plan (no CPU slot)

| Spike | Pass | If it fails |
|---|---|---|
| **S1** Keycloak org pick, reload cost, rotation and PKCE attributes | A single-org token after the pick; no prompt for a one-org user; reload p95 recorded; reuse refused; a code without a verifier refused | A console tenant picker (amendment); a realm-template fix |
| **S2 (extended)** React 19 + `@ui-sdk/react` + TanStack on one page: Button, Input, Field, Select, Combobox, Date Picker, Dialog, **Drawer**, Menu, Tabs, Toast, Tooltip, Pagination, Timeline, the **adapted Sidebar (desktop and mobile widths)** and the **adapted Data Table**, under the exact D4 header and meta tag, in Chromium, Firefox and WebKit | Zero CSP violations; styled from `tokens.css`; axe with zero serious/critical findings; keyboard open and close of Dialog, Drawer, Menu and Select | A per-response nonce (amendment). Never `'unsafe-inline'` |
| **S3** Widget imports `forms-core` | One chunk; size recorded | The console vendors a copy |

## Tests (from the RFC, §8)

CI-C1 HAR contract check · C2 lint and import boundary · C3 storage allowlist (M1: the build-id reload guard only) · C4 logout/switch with `BroadcastChannel` · C5 canary · C6 headers and meta tag · C7 axe and keyboard · C8 journeys on three engines · C9 capabilities · C10 air-gap guard · C11 refresh reuse refused · C12 PKCE required and password grant off · C13 principals · C14 production realm template.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `GET /api/v1/principals` | 200 own user and group; a tenant A token asking for `[A-user, B-user, B-group, random]` gets exactly `[A-user]`; the bodies for `[B-user]` and `[random]` are byte-identical; a malformed id is absent; a tombstoned own principal resolves; 101 ids → 400; `q`/`name`/`email`/`user`/`group` → 400; no `email` key; null name stays null; tenant-relative group path; 401; 403 `client_not_enabled`; forged `X-Tenant-Id` ignored; 429 with `Retry-After`; read-only (no write, no audit); isolation-registry entry. |
| `GET /api/v1/entity-types/{key}/capabilities` | 200 equals `authz` for every S10 mask fixture field; `user`/`group` parameter → 400; 401; another tenant's key → reference 404, byte-identical to an unknown key; 403 `client_not_enabled`; forged `X-Tenant-Id` ignored; 429; read-only; isolation-registry entry. |
| `GET /api/v1/me` | `display_name` and `tenant_display_name` present, never an email; existing scenarios unchanged. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| RC1 (`AR-TICK-1366-02`) | Session riding while the console is open, plus one refresh window. A stolen refresh token is single-use: if the attacker refreshes first, the console's next refresh is refused, so the theft becomes visible. Bounded by 30 min idle and 10 h max, strict CSP, and no third-party or inline script. | Security & Multi-Tenancy Reviewer | Any third-party or inline-script need; a pen-test finding (→ BFF) |
| RC2 (`AR-TICK-1366-03`) | A reload or new tab costs a Keycloak redirect; unsaved input is lost, with a warning. | UX Design Lead | S1 p95 > 1 s → "Signing you in…" shell |
| RC4 (`AR-TICK-1366-04`) | Every tenant user can read schema property names, including masked ones, but never their values. A schema never carries record data. | Security & Multi-Tenancy Reviewer | A tenant treats a field's existence as confidential |
| RC6 (`AR-TICK-1366-05`) | UI SDK is beta (24 betas in 26 days, one maintainer, no WCAG claim). Exact pins, gated upgrades, `ui/`-only imports. | Solution Architect | 1.0; 90 days without a release; an upstream defect unfixed for a milestone |
| `AR-TICK-1366-01` | A tenant user can resolve the name of any same-tenant principal or group whose id they hold (UUIDv7, 74 random bits). | Security & Multi-Tenancy Reviewer | A tenant treats group membership or identity as confidential within the tenant |

Not registered: RC3 (a UI fix needs a core release; process cost, revisit if a separate UI host is required) and RC5 (stale capabilities; the server still refuses).

## Rejected options

| Option | Why |
|---|---|
| `@ui-sdk/web` custom elements in React, shared with the widget (RFC rev 1) | Custom-element interop risk inside React, and it would change the widget under ADR-007 D7's single-chunk budget now. **CTO tie-break.** |
| React Aria (rev 0) | The owner directed UI SDK, and no gap is left for React Aria to fill. |
| shadcn/ui as shipped (Radix + Tailwind) | Radix scroll-lock `<style>` is blocked by D4; a second token vocabulary; the `sidebar_state` cookie breaks D3. |
| Tailwind (even build-time) | It is not a CSP or air-gap problem. It is a second styling vocabulary beside `tokens.css`, and the widget's shadow root cannot use the page's utilities. Revisit at Epic 27 planning. |
| A data-grid product | M1 needs a semantic table; a grid product is a new vendor and a heavy bundle. |
| Angular, Vue, Svelte; Next.js / SSR | No requirement they meet better; SSR needs a Node runtime to ship air-gapped. |
| Backend-for-frontend session | Server session state, CSRF and a second auth path into `/api/v1`, while script in the page can still ride the session. |
| Tokens in `localStorage`/`sessionStorage`; iframe silent renew | XSS persistence; third-party-cookie breakage (ADR-007 D1). |
| Separate static container or origin | Another image to mirror, sign and version-pair; CORS between first-party origins. |
| Narrowing name resolution to principals on readable records | An expensive reachability check that could itself be an oracle (`AR-TICK-1366-01`). |
| Name lookup in the Keycloak admin API | Realm-wide users span organizations, so it would resolve other tenants' people (I1, I2). |

**Dissent (recorded):** the Solution Architect (RFC rev 1) and the UX Design Lead preferred one set of shared elements (`@ui-sdk/web`) across the console and the widget. The CTO chose `@ui-sdk/react` for M1. The choice stays open for Epic 27, to be re-weighed against the widget's single-chunk budget, and is not settled against it.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X1a (first routed record, self-serve). Today a tenant cannot raise or work a record without calling the API by hand. After this ADR, the portal and workspace give the path the X1a timed run needs. No number is claimed until M-X1a runs.
2. **Pain points:** avoids CP-FW-04 (audit logs locked to higher tiers): the audit timeline and export are in the base admin shell. Avoids CP-FW-02 (limited portal customisation): portal forms render each tenant's own published schema and rules. Risks repeating CP-SF-05 (slow pages): bounded by immutable cached assets, no SSR server, and the X3 API budgets. Owner: Technical Lead; revisit trigger: CI-C8 journey timings over budget.
3. **Measured by:** CI-C8 journeys (planned), spike S1 reload p95 (planned), M-X1a (planned).
4. **Parity:** I1–I9 unchanged. I5 is strengthened by the CI-C5 browser canary check.
