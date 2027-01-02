---
title: "The console: the platform's web app"
section: system
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/adr/ADR-013-E1-tenant-display-name.md, docs/delivery/plan-adr-013.md, internal/consolebundle/consolebundle.go, cmd/nava-core/main.go, internal/platform/config/config.go, internal/server/server.go, internal/server/principals.go, internal/server/groups.go, api/paths/groups.yaml, internal/server/capabilities.go, internal/authz/capabilities.go, internal/server/tenantsettings.go, internal/server/mytimezone.go, internal/tenantsettings/principal.go, console/src/hooks/useDisplayTimeZone.ts, console/src/profile/TimeZoneDialog.tsx, docs/adr/ADR-013-A1-per-user-time-zone.md, console/src/auth/session.ts, console/src/reload-guard.ts, console/src/shell/Shell.tsx, tools/ci/consoleembed/main.go, make/console.mk, console/src/main.tsx, console/src/drafts/index.tsx, console/scripts/check-no-drafts.mjs, docs/quality/console-guards.md, console/src/auth/suspension.ts, console/src/states/states.tsx]
adrs: [ADR-013, ADR-013-A1, ADR-013-A2, ADR-013-E1, ADR-013-E2, ADR-013-E4, ADR-007, ADR-010-A7, ADR-016, ADR-012]
stories: [S46, S47, S48, S49, S55, S57, S58, S76, S67, S89, S88, S39]
operations: [getMe, getMyTimeZone, putMyTimeZone, listPrincipals, listGroups, getEntityTypeCapabilities, getTenantDisplayName, putTenantDisplayName, putTenantTimeZone]
packages: [internal/consolebundle, internal/server, internal/authz, internal/tenantsettings]
invariants: [I1, I2, I5]
tests: [TestCSPIsExact, TestEveryResponseCarriesSecurityHeaders, TestIndexIsNoCacheAndCarriesTheMeta, TestHashedAssetsAreImmutable, TestConfigJSON, TestFallbackAndMissingFiles, TestReservedPrefixesAreNeverTheShell, TestHandlerFailsWithoutAValidBundle, TestConsoleIsServedByNavaCore, TestListPrincipalsResolvesOwnTenantOnly, TestCapabilitiesEqualAuthzForEveryMaskFixtureField, TestCapabilitiesOpsFollowTheRules, TestGetMeDisplayName, TestMeTenantDisplayName, TestMyTimeZoneSetClearAndRead, TestMyTimeZoneRefusals, TestMyTimeZoneCompareAndSetRace, TestMyTimeZoneCrossTenant, TestMyTimeZoneIntegrationPrincipal, TestListGroupsTenantAdminSeesOwnLiveGroups, TestListGroupsTruncatesAt1000, TestListGroupsRefusals, TestListGroupsNeedsAnEnabledClient]
---

Delivered by [S46](../stories/s46.md) (story PR #1198). The portal's screens are [S47](../stories/s47.md) ([The requester portal](console-portal.md)). The workspace is [S48](../stories/s48.md) ([The fulfiller workspace](console-workspace.md)). The admin area is [S49](../stories/s49.md) ([The admin console](console-admin.md), story PR #1312).

## In plain words

The console is the platform's own web app. It is one single-page app with three areas: a **portal** where requesters raise and follow tickets, a **workspace** where fulfillers work them, and an **admin** area. S46 built what every screen stands on: sign-in, the shell (header, side menu, account menu), the shared states (not found, forbidden, signed out, update available, offline), and three small API reads the screens need. S47 fills the portal, S48 the workspace and S49 the admin area. The side menu shows only the areas your role may use.

There is no separate web server. `nava-core`, the API service, serves the app from files built into its binary, on the same address as the API. The app talks only to the public API and to Keycloak.

## What the first release has

The console is Epic 26, planned in PLAN-014 ([plan-adr-013.md](../../../delivery/plan-adr-013.md)) as four stories. With S49 its first release (M1) is complete.

| Story | What it brings | Page |
|---|---|---|
| [S46](../stories/s46.md) | Sign-in, the shell, the shared states | This page |
| [S47](../stories/s47.md) | Requesters raise and follow tickets | [The requester portal](console-portal.md) |
| [S48](../stories/s48.md) | Fulfillers work tickets to resolved | [The fulfiller workspace](console-workspace.md) |
| [S49](../stories/s49.md) | Admins manage ticket types and access rules, ask why someone can see a ticket, and read and download the audit log. Since [S88](../stories/s88.md) auditors can open the audit log too | [The admin console](console-admin.md) |

**Left out on purpose**, each with what would bring it back (PLAN-014, "The cut, said out loud"):

| Not in the first release | Comes back when |
|---|---|
| Assigning a ticket to any person, people search, a group directory. [S76](../stories/s76.md) has since given tenant admins a picker of every group. | A tenant's workflow needs routing across groups |
| Free-text ticket search; a dry run of an access change | The owner asks for either; each needs an API design first |
| Diagnostics screens for tenants (ADR-013 D9) | A diagnostics endpoint a tenant may call, or a support case that needs a run history |
| The screen that shows an AI run | TICK-1872 is planned. The API is there ([AI run view](ai-run-view.md), [S39](../stories/s39.md), PR #1689) |
| Approval and SLA views | Epic 20's first story is accepted |
| Languages other than English | The first tenant that needs one, or M2 planning |
| Live updates. An open ticket refreshes every 30 seconds and on focus instead. | No trigger set |

Nothing that protects tenants or hidden fields was cut.

## What it is made of

| Part | Where | What it does |
|---|---|---|
| The app | `console/` (`@nava/console`) | React 19, TypeScript strict, Vite. TanStack Router and Query (in memory only). Every API call goes through the TypeScript SDK (`@nava/sdk`) with the session's `getToken()`. |
| Sign-in and session | `console/src/auth/` | Keycloak auth code with PKCE S256; tokens in memory only. See [Console sign-in](../security/13-console-sign-in.md). |
| Design system | `ui/` (`@nava/ui`) | The vendored shadcn/ui components, styled from `tokens/` (`@nava/tokens`). See [Design system](design-system.md). |
| Form model | `forms-core/` (`@nava/forms-core`) | The schema-to-field model shared with the widget. |
| Serving | `internal/consolebundle` in `nava-core` | The built app, the CSP and cache headers, `/console/config.json`. |
| Text | `console/src/i18n/en.json` | One ICU catalogue. English only, ready for more. No literal strings in components (lint). |

## How `nava-core` serves it

`task console:embed` (`make console-embed` in CI) builds the app and copies `console/dist` into `internal/consolebundle/assets/`, so `go build` embeds it. The step refuses a bundle with no `index.html`, an `index.html` without the `<meta property="csp-nonce">` tag, or any file holding the canary-test route marker (the e2e canary build) or the draft-screen marker `data-nava-draft` (the [drafts build](#the-drafts-build-s57)); neither is ever a production build. `nava-core` runs the same check at start-up and does not start with a bad bundle.

`nava-core` mounts the console only when `NAVA_CONSOLE_ISSUER` is set:

| Variable | Meaning |
|---|---|
| `NAVA_CONSOLE_ISSUER` | The Keycloak realm URL the browser signs in against, for example `http://localhost:18081/realms/nava`. Empty: no console. The value must be an `http`/`https` URL whose host is a DNS name, an IPv4 address or a bracketed IPv6 address and whose port is digits only, because its origin is written into the CSP. Anything else stops `nava-core` at start-up. |
| `NAVA_BUILD_ID` | Any build label. Served to the app for the reload guard below. Not a secret. |

What answers what, for `GET` and `HEAD` (every other method is `405`):

| Path | Answer | `Cache-Control` |
|---|---|---|
| `/api/…`, `/embed/…`, `/healthz`, `/readyz`, `/metrics` | Never the console: the API, the widget bundle or a `404`. The mount cannot stand in for an API route. | as the route sets it |
| `/console/config.json` | `{"issuer", "client_id": "nava-web", "build_id"}` | `no-cache` |
| `/assets/<name>-<8-char hash>.<ext>` | The file | `public, max-age=31536000, immutable` |
| Any other file in the bundle | The file | `no-cache` |
| A missing path with a file extension | `404` (a chunk from an older build is gone) | |
| Any other path (`/`, `/workspace/…`) | `index.html`: the router takes over in the browser | `no-cache` |

CI fails if any file under `console/dist/assets/` does not match the hashed-name pattern (`make console-hashed`), so a Vite upgrade that changed the hash shape cannot quietly turn every asset `no-cache`.

### The security headers

Every console response carries:

```text
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:;
  font-src 'self'; connect-src 'self' <issuer origin>; form-action 'self' <issuer origin>;
  frame-ancestors 'none'; base-uri 'none'; object-src 'none'
X-Content-Type-Options: nosniff
Referrer-Policy: no-referrer
Cross-Origin-Opener-Policy: same-origin
```

No inline script, no inline style, no third-party origin except Keycloak. The empty `csp-nonce` meta tag makes the UI SDK adopt constructed style sheets instead of writing `<style>` elements, so `style-src 'self'` holds. Fonts (Inter) are bundled. The app loads nothing from a CDN, so it works air-gapped; CI scans `console/dist` and `widget/dist` for any remote `url()`, CSS import rule, `import()` or `src`, and for `eval` or `new Function` (CI-C10, `make console-airgap`).

### The build-id reload

After a deploy, an open tab may ask for a chunk the new build no longer has, and gets `404`. The app then reloads once and records the build id under `nava.reloaded-build` in storage (the one app-owned key besides the PKCE record). If the same build id fails again, it shows **Update available** instead of looping.

## API the console reads

S46 added three reads and a few `Me` fields. All run as `nava_app` in the caller's tenant transaction; the tenant is the token's.

<!-- gen:operations ids=getMe,listPrincipals,getEntityTypeCapabilities,getTenantDisplayName,putTenantDisplayName,putTenantTimeZone -->

- **`GET /api/v1/me`** gains `display_name` (the caller's name from the identity provider) and `tenant_display_name` (the tenant's name, ADR-013-E1). Both are nullable and never an email; both are read in the one statement `/me` already runs. A tenant with no name shows no tenant label at all.
- **`GET /api/v1/principals?id=a,b,…`** (at most 100 ids) returns `{items: [{id, kind, display_name}]}` for the ids that resolve in the caller's tenant, sorted by id. Another tenant's id, an unknown id, a malformed id and a disabled principal are all simply absent. A removed principal or group still resolves, because records keep naming them. A service account comes back as `kind: "user"`. There is no search: `q`, `name`, `email`, `user` or `group` is `400`. It reads `principals` and `groups` only, never Keycloak. Any tenant user may resolve any same-tenant id it holds (AR-TICK-1366-01).
- **`GET /api/v1/entity-types/{key}/capabilities`** answers for the caller only: `ops` lists each of `read`, `create`, `write`, `internal` the caller has on at least one record, and `readable`/`writable` list the schema properties the field masks leave open; since ADR-010-A7 `writable` is also cut to what the caller's `write` policies list in `fields` (a caller with no `write` policy gets an empty list). It is computed by the same planner the record routes enforce (`authz.Ops`), so it changes no rule and returns no rule text. It is a hint for a screen: every record request is still authorized on its own row. No published ACL means no ops and no fields. An unknown key and another tenant's key give the same `404`.
- **`GET`/`PUT /api/v1/tenant/settings/display-name`** (tenant admin only) read and set the tenant's display name. `PUT` takes `{display_name}`: a string sets it, `null` clears it. The value is NFC-normalised and trimmed, 1 to 128 code points, with no control, format, private-use or line-separator character and no `@` (also in its NFKC form). `If-Match` is required: missing or `*` is `428 if_match_required`, stale is `412 version_conflict`. `Idempotency-Key` is required too (at most 255 characters). A change writes one `tenant_setting` audit entry. See [Tenancy](../database/tenancy.md#display-name-and-versioned-settings-s46).
- **`PUT /api/v1/tenant/settings/time-zone`** now requires `If-Match` as well (**breaking** for callers that did not send it), with the `ETag` from `GET`.

- **`Me.tenant_time_zone`** ([ADR-013-E2](../adr/adr-013-e2.md), delivered in S46 by TICK-1440): the tenant's IANA zone, required and never null, so every role can see times in it. The console reads it from `useMe()` and never calls `GET /api/v1/tenant/settings/time-zone`, which stays tenant-admin only (`403` for everyone else). [S58](#your-own-time-zone-s58) puts the person's own zone before it.

## Tenant groups (S76)

[ADR-013-A2](../adr/adr-013-a2.md) A2-3, built by [S76](../stories/s76.md) (TICK-1531). The ticket page's group picker uses it so a tenant admin can hand a ticket to any group ([the workspace](console-workspace.md#the-admins-group-picker-s76)).

<!-- gen:operations ids=listGroups -->

- **`GET /api/v1/groups`** (`listGroups`) answers `200 {items: [{id, path}], truncated}`: every live group of the caller's tenant, the path relative to the tenant with a leading `/`, sorted bytewise by path (`COLLATE "C"`). At most 1,000 items; `truncated` is true when there are more. A removed group (`deleted_at` set) is absent, and so is every other tenant's.
- **Tenant admins only.** `authz.RequireTenantAdminTx` is the first statement of the one tenant transaction; anyone else, a member of a subgroup of `admins` and any caller in a tenant with no admins group included, gets `403 forbidden`.
- **No parameters.** Any query parameter is `400 validation_failed` (pointer `/query/<name>`, rule `unknown`), so a forged `tenant_id` is refused, never read. The `/records` client gate (`403 client_not_enabled`) and the rate limit apply as on every tenant route. With no database handle it is `501`, as `listPrincipals`.
- **Paths.** A path outside the tenant's prefix is dropped and logged without the path, with the code `listPrincipals` uses.
- **Writes nothing:** no audit, no outbox row. `nava_app` already had `SELECT` on `groups`; no grant or migration. It has an isolation-registry entry: tenant A's admin never sees B's groups.

## Your own time zone (S58)

Each person may choose the zone the console shows times in ([ADR-013-A1](../adr/adr-013-a1.md), [S58](../stories/s58.md)). The console takes the first of these it can use (`useDisplayTimeZone`), and every time names its zone:

1. `Me.time_zone`: the person's own zone, or `null` when they set none.
2. `Me.tenant_time_zone`: the tenant's zone.
3. `UTC`.

It never uses the browser's own zone. A saved zone this browser does not know falls through to the next one, and the dialog says so.

**The control** is **Time zone** in the user menu, next to **Sign out**. It opens a dialog, not a page. The person picks from the zones the browser knows or chooses **Use tenant default**.

<!-- gen:operations ids=getMyTimeZone,putMyTimeZone -->

`GET /api/v1/me/time-zone` returns `{time_zone}` and an `ETag`. `PUT` takes `{time_zone}`: a name sets it, `null` clears it. It needs that `ETag` in `If-Match`, and an `Idempotency-Key`. The tenant and the person come only from the token. The `PUT` refuses, in this order:

| Request | Answer |
|---|---|
| No `Idempotency-Key` | `400 validation_failed` |
| A body member other than `time_zone`, such as `principal_id` | `400 unknown_field` |
| No `If-Match` | `428 if_match_required` |
| A zone name the server does not know (also `Local`) | `422 invalid_time_zone` at `/time_zone` |
| An `If-Match` that is no longer current | `412 version_conflict`, with the current `ETag` |
| An integration principal | `403` |

The `ETag` is a digest of the value under its own key, `principal_time_zone`, so one from the tenant settings route never matches. The check and the write are one SQL statement (a compare-and-set): of two first writes at once, one gets `200` and the other `412`. A change writes no audit entry and no outbox event.

## The suspended notice (S67)

[S67](../stories/s67.md), [ADR-016](../adr/adr-016.md) (TICK-1496,
`console/src/auth/suspension.ts`). When any API answer is `403` with the code
`tenant_suspended`, one full-screen notice replaces the whole console, in every
area.

- **It matches the code, not the status.** Any other `403` shows its usual state.
- **Nothing of the tenant stays on screen.** The query cache is emptied, no
  screen is mounted, and no request goes out except the one **Retry** sends.
  Only the server's own message is kept, in memory. The notice gives no reason.
- **Retry** asks `GET /api/v1/me` again. `200` returns to the app;
  `tenant_suspended` stays on the notice; any other failure shows its usual state.
- **Sign in with another account** clears the session and signs in again.

Stitch: `Console / Organization suspended`, screens Default
`075d805cb5b040d6b516d9f37bf758a6`, Default (dark)
`d866a3a78c604cc0b4e4eee943b23e10`, Default (mobile)
`d2032e751f2044708a86d00abafb7b08` and Retry running
`9cf97d2d24a04f94aa0e7353ee19bf7b`. Tests:
`console/test/component/suspended.test.tsx`, `console/e2e/suspended-stub.spec.ts`
and, against the real API, `console/e2e/s67-kit.spec.ts` (run by the S67 kit).

## The screens and their designs

The design source is the private Stitch project [`Nava Platform — Unified UX`](https://stitch.withgoogle.com/projects/4532982388408271109) (owner's decision, 2026-12-09). It replaced Penpot, which S46 was built from. States a Stitch screen does not draw (loading, empty, error, sign-in, conflict) follow `epic26-ux-spec.md`, attached on TICK-1367.

| Screens | Where described |
|---|---|
| The portal (S47), with its Stitch links | [The requester portal](console-portal.md#the-stitch-screens) |
| The workspace (S48), with its Stitch links | [The fulfiller workspace](console-workspace.md#the-stitch-screens) |
| The admin area (S49), with its Stitch links | [The admin console](console-admin.md#the-stitch-screens) |
| The shell (S46): side menu, header, account menu with sign out and switch tenant | this page |
| The door states (S46): signed out, session ended, no access, a failed callback, a token bound to several tenants. One centred 440 px card. | [Console sign-in](../security/13-console-sign-in.md) |
| The suspended notice (S67) | [above](#the-suspended-notice-s67) |
| The shared states (S46): forbidden (403), not found (404), update available, offline or server error, `412` conflict, `field_not_ready` | this page |

## The drafts build (S57)

A **drafts build** is the console plus screens the platform does not have yet, or that show a real screen's states on sample data. They run on mock data held in memory, so people can try them before the API behind them exists. Each one carries a visible `Draft` tag, and none of them calls the platform. A release build contains none of it: no screen, no mock data, no menu entry. A runtime switch was rejected because it would ship mock data and fake AI output to every tenant.

### Run it

| Command (in `console/`) | What you get |
|---|---|
| `npm run dev:drafts` | The dev server on `http://localhost:5173` with a **Drafts** section in the side menu of every area. `/api` and `/console/config.json` go to `nava-core` on `127.0.0.1:18080` (IPv4, where the compose stack listens), so a stack must be running: you still sign in. |
| `npm run build:drafts` | The same as files, in `console/dist-drafts/`. Never in `console/dist/`, the folder `nava-core` embeds. |

Both use Vite's `drafts` mode, which reads `VITE_NAVA_DRAFTS=1` from `console/.env.drafts`. Every other mode ignores that variable, so setting it in a shell or a `.env` file cannot put drafts in a release build.

The development realm allows `http://localhost:5173` as a web origin of `nava-web`, so sign-in from the dev server works on the compose stack. A stack started before S57 does not get this by restarting, because Keycloak skips the import when the realm already exists. Either recreate the stack's volumes (`docker compose down -v`, which deletes its data, then start it again), or add the origin by hand in the Keycloak admin console: realm `nava`, client `nava-web`, **Web origins**.

### Why a release build has none of it

`console/src/main.tsx` imports `./drafts` only inside a test of `import.meta.env.VITE_NAVA_DRAFTS`. `console/vite.config.ts` fixes that flag to `undefined` in every mode except `drafts`, so the bundler removes the branch and everything behind it. As a second guard, the embed step and `nava-core`'s start-up both refuse a bundle that holds the `data-nava-draft` marker. CI proves it on each run of the `console` job (`make console-drafts-check`):

1. The release build must have no `drafts/` chunk and no `data-nava-draft` marker.
2. The drafts build must have **both**, so the check cannot pass by looking for the wrong thing.

`console/test/drafts-check.test.mjs` holds the negative tests: an app that imports drafts without the flag must fail the check, and the real console built in production mode with `VITE_NAVA_DRAFTS` set must still have no drafts.

### The drafts

| Draft | Route | Contract the mock follows | Becomes real in |
|---|---|---|---|
| Queue: search, counts, bulk select | `/drafts/queue` | Provisional, no ADR | No story yet: search is Epic 24 (G5), and there is no bulk API |
| AI workflow suggestion | `/drafts/suggestion` | [ADR-012](../adr/adr-012.md): `suggest` autonomy, accept or reject | No story yet: ADR-012 |
| Service catalog and smart intake | `/drafts/catalog` | Provisional, no ADR | No story yet: creatable types are G4, smart intake is Epic 25 |
| AI access draft and dry-run impact | `/drafts/access` | [ADR-012-A1](../adr/adr-012-a1.md); a policy's `fields` shows as "may write" ("may write: none" for an empty list), is kept when the draft is saved, and a change to it is classified as a change (ADR-010-A7 A7-9, TICK-1551) | The real [impact panel and approvals](console-admin.md#the-impact-of-a-change-s55) are built (TICK-1429, S55). The draft stays for the AI drafter, TICK-1434 |
| Form layout designer | `/drafts/layout` | [ADR-014](../adr/adr-014.md): `definition.layout`, which the API takes since [S54](../stories/s54.md) | The real [Layout tab](console-admin.md#layout-s55) is built (TICK-1428, [S55](../stories/s55.md)). The draft stays for its AI bar, which S56 (TICK-1431) makes real |
| A ticket's workflows and the run page, on sample data | `/drafts/runs` | [ADR-024](../adr/adr-024.md) | The real [card](console-workspace.md#workflows-on-a-ticket-s89) and [run page](console-admin.md#one-workflow-run-s89) are built ([S89](../stories/s89.md)), with **Retry** and the diagram ([S88](../stories/s88.md)). The sample pages stay to show every state |

### Making a draft real

A screen depends only on the interface in `console/src/drafts/<name>/client.ts`. The mock implements it in `mock.ts`, and `route.tsx` is the one place that names the mock. To connect a draft, write the real client and delete the mock; the screen stays as it is. Provisional types are in `console/src/drafts/provisional.ts` and will change.

## Proving tests

- `internal/consolebundle`: the exact CSP, the headers on every response, cache rules, `config.json`, the fallback, the reserved prefixes, and refusal of a bad bundle or a bad issuer. `TestConsoleIsServedByNavaCore` runs the same against the real binary on the stack.
- The three reads: `internal/server/console_reads_integration_test.go` and the isolation suite's console paths (`internal/tenancy/isolation/console_paths.go`): tenant A aiming at tenant B gets nothing, with a forged tenant header too.
- The browser: the guard suite in three engines (`console/e2e/guards.spec.ts`, [console-guards.md](../../../quality/console-guards.md)) and the masks canary ([ACL and masks on reads](../security/09-acl-masks-read.md#the-browser-canary-ci-c5)).

## Related

- [The requester portal](console-portal.md), [The fulfiller workspace](console-workspace.md), [The admin console](console-admin.md), [Console sign-in](../security/13-console-sign-in.md), [Design system](design-system.md), [nava-core](nava-core.md), [Keycloak](keycloak.md)
- [ADR-013](../adr/adr-013.md), [ADR-013-E1](../adr/adr-013-e1.md), [ADR-013-A1](../adr/adr-013-a1.md)

[Back to the system map](index.md)
