# Sample host app (S26)

A static page on its own origin (`http://localhost:5174`) that signs a user in as the registered host app `kit-host` and shows `<nava-records>` from the platform. It is the page of the S26 acceptance kit (`docs/acceptance/S26/`) and of the widget's cross-origin browser tests (CI-E9, `widget/e2e/cross-origin/`). TICK-838; ADR-007 D1 (amended by ADR-007-A1), D7.

No npm install: `server.mjs` uses Node's standard library only.

```sh
PLATFORM_URL=http://localhost:18080 CONFIG=path/to/host-config.json node examples/host-app/server.mjs
# open http://localhost:5174
```

| File | What it is |
|---|---|
| `server.mjs` | Serves the page with the host CSP and writes the widget's `<script>` tag from the platform's `/embed/v1/manifest.json` (newest version, its `sha384` integrity, `crossorigin="anonymous"`). Listens on 127.0.0.1 and ::1 only. |
| `pkce.js` | The sign-in helper: authorization code with PKCE (S256), always with the pair (below). Tokens stay in memory; only the PKCE verifier and state cross the redirect, in `sessionStorage`. |
| `host.js` | Signs in, then creates `<nava-records>` with `getToken` set before the element is attached. View from the hash: `#view=list`, `#view=create`, `#view=record&id=<id>[&entity=<key>]`. |
| `host.css` | The host's look, including the widget's `--nava-*` variables and `::part()` rules. |
| `csp-log.js` | Loaded first: every `securitypolicyviolation` goes to the console and `window.__csp`. |
| `config.json` | Not checked in. `platform_url`, `issuer`, `client_id`, `redirect_uri`, `entity`, `create_entity`, and `tenants: [{id, label, pair}]`, where `pair` is the tenant's `GET /api/v1/embedding-clients/kit-host` answer. Public values only: the client is public and has no secret. |

## Content Security Policy

Every response carries

```
Content-Security-Policy: script-src 'self' <platform origin>; style-src 'self'
```

The platform origin is in `script-src` only because the widget is loaded from the platform URL. There is no `'unsafe-inline'`, `'unsafe-eval'` or nonce, so an inline script or style, from the page or the widget, is a violation. The widget styles its shadow root through `adoptedStyleSheets`, which `style-src 'self'` allows. A host that self-hosts the bundle can drop the platform origin and run under `script-src 'self'; style-src 'self'`.

## Signing in

The platform gives each tenant that enables your host app a **pair**: `organization_alias` and `idp_hint`. Both are in the answer to `GET /api/v1/embedding-clients/{client_id}` (and to the `PUT` that enables it), which the tenant's admin reads. Store the pair with the tenant in your app's configuration; it does not change.

Every sign-in sends both values from that answer:

```
GET {issuer}/protocol/openid-connect/auth
    ?client_id=kit-host
    &response_type=code
    &redirect_uri=http://localhost:5174/
    &scope=openid organization:<organization_alias>
    &kc_idp_hint=<idp_hint>
    &code_challenge=<S256 of the verifier>&code_challenge_method=S256
    &state=<random>
```

`pkce.js` will not build the request without both members (`requirePair` throws a `TypeError`), and there is no way to ask for a bare `organization` scope.

- **With both values,** the user goes straight to their own company's login page and back. The token names the tenant's organization.
- **Without the hint,** the user first sees a Keycloak page asking for a username, then continues to their company's login. It works, but it is an extra step and a page that does not look like yours (ADR-007-A1 D1-A1.5).
- **With an alias the user cannot use and no hint,** the user is left on Keycloak's page with no way forward (RR-A1-1). So always send the hint, and always the one that belongs to the same pair as the alias.
- A token for a tenant that has not enabled your host app is refused by every API call with `403 client_not_enabled`; the widget shows that error and no data.

Then redeem the code at `{issuer}/protocol/openid-connect/token` with the verifier, keep the tokens in memory, and give the widget a `getToken` that returns the current access token and renews it with the refresh token when it is about to expire (`tokenSource` in `pkce.js`). The widget calls `getToken` before each request and once more after a 401. It never redirects to a login page itself; when renewing fails, signing in again is your page's job.

The same rules in the SDK's words: `sdk/ts/README.md`, "Signing in".
