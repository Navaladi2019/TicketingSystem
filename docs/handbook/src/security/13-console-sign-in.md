---
title: "13. Console sign-in: PKCE, memory-only tokens, logout"
section: security
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/delivery/plan-adr-013.md, console/src/auth/session.ts, console/src/auth/oidc.ts, console/src/auth/pkce.ts, console/src/api/query.ts, docs/adr/ADR-013-E4-refused-sign-in-stops.md, console/src/reload-guard.ts, deploy/compose/keycloak/import/realm-nava.json, deploy/keycloak/realm-nava.production.json, internal/identity/contracttest/signin.go, internal/identity/keycloak/realm_template_test.go, internal/identity/keycloak/hostclient.go, internal/identitystack/console_signin_test.go, tools/realm-upgrade/realm-upgrade.mjs, tools/ci/passwordgrant/main.go, docs/quality/console-guards.md, docs/security/accepted-risks.md]
evidence: [docs/acceptance/S46/README.md, docs/acceptance/S46/fresh-stack-run.txt]
adrs: [ADR-013, ADR-013-E4, ADR-007, ADR-001]
invariants: [I1, I2]
stories: [S46, S57]
packages: [internal/identity/keycloak, internal/identitystack]
tests: [TestConsoleRefreshTokenIsSingleUse, TestConsoleSessionLimitsMatchTheTemplate, TestConsoleClientRequiresPKCEAndRefusesThePasswordGrant, TestHostClientsRequirePKCE]
---

Delivered by [S46](../stories/s46.md) (P14-02 TICK-1374 for the realm, P14-05 TICK-1377 for the session code, P14-06 TICK-1378 for the browser guards).

## Boundary

The console runs in a browser, so the browser is untrusted ground: other tabs, extensions, a stolen disk, a leaked URL. The boundary is that **a console token never leaves page memory**, is bound to one tenant, and dies with the tab, the sign-out (in every tab) or the Keycloak session. The tenant comes only from the token's one `organization` claim, as for every other caller ([Tenant resolution](02-tenant-resolution.md)); the console never picks or sends a tenant.

## Enforcement point

**Keycloak client `nava-web`** (the realm, ADR-013 D3):

| Setting | Value |
|---|---|
| Client type | public, standard flow (auth code) only |
| PKCE | `pkce.code.challenge.method = S256`: a request with no `code_challenge` is refused |
| Password grant | off (`directAccessGrantsEnabled: false`) |
| Access token | 5 minutes (`accessTokenLifespan` 300) |
| Refresh token | rotated, single use (`revokeRefreshToken: true`, `refreshTokenMaxReuse: 0`). A reused refresh token ends the whole client session, the newest token included (spike S1). |
| Session | idle 30 minutes, at most 10 hours (`ssoSessionIdleTimeout` 1800, `ssoSessionMaxLifespan` 36000) |
| Scopes | `openid organization`, audience `nava-api` |

The production template is `deploy/keycloak/realm-nava.production.json`; the installer writes `nava-web`'s redirect URIs and web origins. `tools/realm-upgrade` applies the same settings to an existing realm (see [Keycloak: upgrading the realm](../system/keycloak.md#upgrading-the-realm)).

**The session code** (`console/src/auth/session.ts`, PLAN-014 contract C2):

- **Memory only.** Access, refresh and ID tokens live in a closure. Nothing writes one to `localStorage`, `sessionStorage`, IndexedDB, a cookie or a URL. The one storage write is the single-use PKCE record `nava.oidc.pending` in `sessionStorage`: exactly `{state, verifier, nonce, expires}` (10 minutes), deleted the moment the redirect returns, whatever happens next. The only other key is the build id of the [reload guard](../system/console.md#the-build-id-reload). The code and `state` are stripped from the address bar before anything can fail.
- **Refresh.** `getToken()` refreshes lazily, once at a time, when less than 60 s remain. Because a reused refresh token kills the session, a refresh is never retried with an old token; a refused refresh ends the session (next point). After a `401` the API call (never the refresh) is retried once after a fresh refresh.
- **When the session ends** ([ADR-013-E4](../adr/adr-013-e4.md), S57). On a refused refresh, or a `401` after that one retry, the console asks one question: has the API accepted this user since they signed in? **Yes:** the session expired, so it redirects to sign-in once. A user whose access is removed mid-session also takes this path first, then reaches the error screen when the API refuses the new sign-in. **No:** the API does not accept this user at all, for example because their tenant is not set up. Redirecting would loop forever, because Keycloak signs them straight back in. So the console clears its tokens and the query cache and shows an error screen, which says that sign-in worked but the platform did not accept it. It does not show the API's own error. The screen's button signs out of Keycloak in every tab first, so another account can sign in. "Accepted" is a flag in memory, set by the first successful API call; a token refresh does not reset it. It grants nothing: the server still decides every request. For the sign-out the console keeps the ID token, in memory only, until that click, another tab's sign-out, a new sign-in or the page closing.
- **Generation guard.** Every clear (sign-out, another tab's logout, expiry, tenant switch, refused refresh) bumps a counter. A code exchange or refresh that finishes under an older generation is thrown away, so a late answer cannot revive a cleared session.
- **One tenant.** A token with more than one organization is refused with the "several tenants" state; the console never guesses. **Switch tenant** clears everything and signs in again with `prompt=login`.
- **Reload and new tab.** Each tab has its own session. A reload or a new tab does one top-level redirect to Keycloak and comes back with no prompt while the Keycloak session lives (AR-TICK-1366-03). The return path travels in the OIDC `state` and is checked to be a same-origin path.
- **Sign out.** Clear the tokens and the query cache, post `{type: "logout"}` on the `BroadcastChannel` `nava-session` (every other tab clears its own tokens and shows the signed-out state), then RP-initiated logout to Keycloak's end-session endpoint as a top-level **form POST**, so `id_token_hint` never appears in a URL.
- **Network.** The app reaches the API only through `@nava/sdk`; the ESLint network ban (CI-C2) has one exception, the OIDC module's calls to Keycloak's token and end-session endpoints. The [CSP](../system/console.md#the-security-headers) allows only `'self'` and the issuer's origin.

**`nava-test`: the dev and CI client.** Tests and acceptance kits that need a token without a browser use the password grant on `nava-test`, a public client with only that grant, in the dev and CI realm (`deploy/compose/keycloak/import/realm-nava.json`) only (N1). It is listed in `NAVA_FIRST_PARTY_CLIENTS` there. The production template must not hold it, nor any user with credentials, client secret, wildcard or `http://` redirect, and nothing in the repository may use the password grant on `nava-web` (`tools/ci/passwordgrant`).

**Host clients** registered by the platform also require PKCE S256. A realm created before S46 holds host clients that accept a code flow without PKCE until `tools/realm-upgrade` runs; `EnsureHostClient` refuses to adopt such a client (`ErrClientConflict`) rather than editing it, because the onboarding account has no `manage-clients` right (TICK-814).

## Proving tests

| Id | What it proves | Where |
|---|---|---|
| CI-C11 | A refresh token works once; the second use is refused. The running realm's session limits equal the template's. | `TestConsoleRefreshTokenIsSingleUse`, `TestConsoleSessionLimitsMatchTheTemplate` (`internal/identitystack`), helper `contracttest.RefreshReuseRefused` |
| CI-C12 | `nava-web` and every platform host client refuse an authorization request without `code_challenge` (`invalid_request`); `nava-web` refuses the password grant (`unauthorized_client`). One host client created before the change is covered. | `TestConsoleClientRequiresPKCEAndRefusesThePasswordGrant`, `TestHostClientsRequirePKCE` |
| CI-C14 | The shipped realm files hold what they may: the production template has no `nava-test`, no user with credentials, no client secret, no wildcard or `http://` URI; it has `sslRequired: all` and the session policy. The dev realm is the control: the same check must find each of those in it. | `internal/identity/keycloak/realm_template_test.go` (no Keycloak needed) |
| CI-C3 | No JWT-shaped value and no key outside the two-key allowlist in any storage, at every state: redirecting, signed in, after a refresh, after a switch, after sign-out, in the signed-out second tab, after each failed callback. | `console/e2e/guards.spec.ts`, `guards/storage.ts`, three engines |
| CI-C4 | The second tab drops its session on the logout broadcast and never calls with its old token; after a switch every call carries only the new tenant's token; the old tenant's record URL is the reference 404. | `guards.spec.ts`, `guards/session.ts`; unit tests "a late code exchange never revives a cleared session", "a late refresh never revives…" in `console/test/unit/session.test.ts` |
| E4 | A `401` or a refused refresh before any successful call shows the error screen with no redirect; after one, it redirects once. The button posts Keycloak's logout with the ID token, and another tab's logout drops that token. | `console/test/unit/session.test.ts`, `query-client.test.ts`; in the browser, "the API refuses a fresh sign-in with 401" in `console/e2e/stub.spec.ts` |
| CI-C1 | Every request in a HAR of each run is an operation of `api/openapi.bundled.yaml` or an OIDC call to the issuer; no `/api/v1/operator/*`, no other origin; the tenant display name never in a URL or a log line. | `guards/har.ts`, `guards/fixture.ts` |

The S46 kit re-checks sign-in, reload, second tab and sign-out on a fresh stack in Chromium (AC1 to AC3, [`docs/acceptance/S46/`](../../../acceptance/S46/README.md)).

## Fixture that turns it red

Each guard has a negative test that stays in the suite (`console/e2e/guards-negative.spec.ts`): a JWT written to `sessionStorage`, extra fields in the PKCE record, the PKCE record in `localStorage`, a JWT cookie and an IndexedDB database each fail CI-C3; a second tab with no `BroadcastChannel` that keeps its shell fails CI-C4; a raw `fetch("/internal/debug")`, a `POST /api/v1/operator/tenants` and the display name in a query string or a `console.log` line each fail CI-C1. The full list is [console-guards.md](../../../quality/console-guards.md#each-guard-turns-red).

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-1366-02,AR-TICK-1366-03 -->

## Related

- [The console](../system/console.md), [Keycloak](../system/keycloak.md), [Token validation](01-token.md), [Tenant resolution](02-tenant-resolution.md), [Host apps](11-host-apps.md)
- [ADR-013](../adr/adr-013.md) D3, [ADR-013-E4](../adr/adr-013-e4.md)
