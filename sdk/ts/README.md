# @nava/sdk

`describeTotal(page, listed?, best?)` returns `{ text, state, value }` for a list's total: `"1,234"`, `"1,000+"`, `"50+"` or `"many"`, never `"0"` for an `unknown` count.
Pass the `TotalView` of an earlier page as `best` so a known total is not replaced by a later `unknown` page.

## Signing in

`createClient({ baseUrl, getToken })` calls `getToken()` before every request (and the widget once more after a 401). The SDK never signs anyone in and never stores a token: your app does both. A browser host app signs its users in as its registered public client with the authorization-code flow and PKCE (ADR-007 D1, amended by ADR-007-A1).

- **Take both values from the platform.** Each tenant that enables your host app has a pair, `organization_alias` and `idp_hint`, in the answer to `GET /api/v1/embedding-clients/{client_id}` (and to the `PUT` that enables it). Keep it with the tenant in your configuration.
- **Send both on every sign-in:** `scope=openid organization:<organization_alias>` and `kc_idp_hint=<idp_hint>`. Never a bare `organization` scope, never one without the other.
- **Without the hint** the user sees a Keycloak page asking for a username before their company's login. It works, but it is an extra step on a page that is not yours.
- **With an alias the user cannot use and no hint** the user is stranded on Keycloak's page (RR-A1-1). Always send the hint from the same pair.
- A token for a tenant that has not enabled your host app gets `403 client_not_enabled` on every call.
- Keep tokens in memory, renew the access token with the refresh token before it expires, and return the current one from `getToken`. When renewing fails, sign the user in again from your page.

A complete browser example, with a PKCE helper whose type requires both members: `examples/host-app/` (`pkce.js`, "Signing in" in its README).

## Outside users (the support page)

`createClient({ baseUrl, cookie: true })` sends the session cookie (same-origin) and no `Authorization` header, on a tenant's support address only. A 401 is not retried. `createPortalClient({ baseUrl })` is the sign-in API served under `/portal` (`api/portal.openapi.yaml`).
