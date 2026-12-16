---
title: "Embedding records in your app"
section: operations
status: delivered
sources: [widget/README.md, widget/package.json, widget/src, widget/scripts/build.mjs, forms-core/src/index.ts, make/widget.mk, scripts/ci/widget-changed.sh, internal/embedbundle/embedbundle.go, examples/host-app/README.md, examples/host-app/pkce.js, examples/host-app/server.mjs, tools/ci/cisteps/required.yaml, .github/workflows/ci.yml, deploy/compose/test/cases/widget_e2e.sh, docs/quality/widget-browser-tests.md, docs/acceptance/S26/README.md]
adrs: [ADR-007, ADR-007-A1, ADR-015]
stories: [S26, S23, S25, S47, S51, S60]
operations: [getEmbeddingClient, putEmbeddingClient, listRecords, getRecord, createRecord]
packages: [widget, examples/host-app, internal/embedbundle]
evidence: [docs/acceptance/S26/README.md, docs/acceptance/S26/evidence/result.txt]
---

How a **host app** (your own web page on your own origin) shows a tenant's records with the `<nava-records>` web component. The host app must already be registered by the operator and switched on by the tenant admin: see [Registering a host app](host-apps.md). Delivered by [S26](../stories/s26.md).

This page is widget v1 (`/embed/v1/`). The requester's own screens are widget v2 (`/embed/v2/`): see [Embedding the requester screens](requester-widget.md). `<nava-records>` is in both.

## The snippet

```html
<script type="module"
        src="https://<platform>/embed/v1/nava-records.<version>.js"
        integrity="sha384-<hash from the manifest>"
        crossorigin="anonymous"></script>
<nava-records base-url="https://<platform>" entity="incident" view="list"></nava-records>
```

```js
// in your own script file (not inline: your CSP forbids it)
const el = document.querySelector("nava-records");
el.getToken = () => mySession.accessToken();   // returns a Promise<string>
el.addEventListener("nava-created", (e) => console.log(e.detail.number));
el.addEventListener("nava-error", (e) => console.warn(e.detail.code));
```

| | |
|---|---|
| Attributes | `base-url`, `entity` (the entity type key), `view`: `list` (default), `record` or `create`; `record-id` is required for `record` |
| Property | `getToken: () => Promise<string>`, required. Set it before the element is attached, or before the module runs |
| Events | `nava-created` (`detail: { id, number }`) and `nava-error` (`detail`: `status`, `code`, `title`, `detail`, `fields?`). Both bubble and cross the shadow root. A configuration mistake is `nava-error` with `code: "client_config"` |

The widget is also an npm package (`widget/`, `dist/index.js`, with `@nava/sdk` as a dependency) for apps that bundle their own code. The CDN file is one self-contained ES module.

## `getToken`

The widget never signs anyone in and never stores a token. It calls `getToken` before every request, and once more after a `401`, then retries that request once (that behaviour comes from `@nava/sdk`, which the widget makes its calls through). Return the current access token, renewing it with the refresh token when it is about to expire. If renewing fails, sending the user to sign in again is your page's job: the widget shows the error and fires `nava-error`, and never redirects. Without `getToken` the element shows an error and fires `nava-error`.

The tenant comes from the token, as for every caller (I2). Nothing in the element can choose another tenant.

## Signing in with the pair

When a tenant admin enables your host app, the `GET` and `PUT` answers of `/api/v1/embedding-clients/{client_id}` carry the tenant's **pair** (ADR-007-A1, D13):

- `organization_alias`: `t-<tenant uuid>`
- `idp_hint`: `idp-<tenant uuid>`

Store the pair with the tenant in your configuration; it does not change. Every sign-in is the authorization-code flow with PKCE (S256) and sends both values:

```
GET {issuer}/protocol/openid-connect/auth
    ?client_id=<your client id>&response_type=code&redirect_uri=<your redirect>
    &scope=openid organization:<organization_alias>
    &kc_idp_hint=<idp_hint>
    &code_challenge=<S256>&code_challenge_method=S256&state=<random>
```

What the user sees:

| Request | What happens |
|---|---|
| Both values from the same pair | The user goes straight to their company's login page and back. The token names the tenant |
| The alias, no `kc_idp_hint` | Keycloak first shows its own page asking for a username, then offers "Sign in with <company>". It works, but it is an extra step on a page that does not look like yours (D1-A1.5, accepted risk **RR-A1-4**). The S26 kit records this once |
| An alias the user cannot use, and no hint | The user is left on Keycloak's sign-in form with no token and no way back to your app (accepted risk **RR-A1-1**). Always send the hint, and always the one from the same pair as the alias |
| The hint, and an alias of an organization the user is not a member of | Keycloak issues a token that names no tenant; the API answers `401 tenant_unresolved`, which your page can handle (sign the user in again with the right pair) |
| An alias that names no organization | Keycloak redirects to your `redirect_uri` with `error=invalid_scope` and no code. Check the pair you stored for that tenant |
| A bare `organization` scope | Not supported for host apps: a user who is a member of more than one organization gets `401 tenant_unresolved` (D1-A1.6) |
| A tenant that has not enabled your app | Every widget call is `403 client_not_enabled`; the widget shows the server's message and no data |

`examples/host-app/pkce.js` is a working helper: `requirePair` refuses to build the request without both values. The dev seed tenants `tenant-a` and `tenant-b` do not follow the derived names, so test with an onboarded tenant (RR-A1-6).

## Content Security Policy the host needs

The widget adds no inline script or style. It styles its shadow root through `adoptedStyleSheets`, which `style-src 'self'` allows, and the build has no `eval` or `new Function` (the `npm run lint` no-eval check). So the strictest usual policy works:

```
Content-Security-Policy: script-src 'self' https://<platform>; style-src 'self'
```

The platform origin is needed in `script-src` only when the bundle loads from the platform. A host that copies the bundle to its own origin can use `script-src 'self'; style-src 'self'`. The page never needs `'unsafe-inline'`, `'unsafe-eval'`, a nonce or a hash. If your CSP has `connect-src`, add the platform origin there too: the widget calls `base-url`.

The API must also accept your page's origin: the tenant admin lists it exactly in `allowed_origins` (otherwise `403 origin_not_allowed`).

## The bundle and SRI

nava-core serves the widget as public static files (no token, no tenant):

| Path | Caching | What it is |
|---|---|---|
| `/embed/v1/nava-records.<version>.js` | `public, max-age=31536000, immutable` | The CDN build. A version's bytes never change |
| `/embed/v1/manifest.json` | `public, max-age=300` | `{"versions":[{"version","file","integrity"}]}`, the `sha384-…` hash of each file, computed from the bytes served |

Both answer with `Access-Control-Allow-Origin: *` (no credentials), `Cross-Origin-Resource-Policy: cross-origin` and `nosniff`. Pin a version: copy its `file` and `integrity` from the manifest into your `<script>` tag with `crossorigin="anonymous"`. The browser refuses the file if a byte differs. The build is checked to be one file with no dynamic `import()` (CI-E13), because the hash covers only the top-level script. `make widget-embed` copies `widget/dist/cdn` into `internal/embedbundle/assets/` before the Go build embeds it.

## Theming

Host CSS does not reach inside the shadow root. Two ways in:

- **Custom properties:** `--nava-font-family`, `--nava-color-text`, `--nava-color-bg`, `--nava-color-muted`, `--nava-color-error`, `--nava-radius`, `--nava-spacing`.
- **Parts** (`nava-records::part(<name>)`): `root`, `status`, `error`, `form`, `field`, `label`, `control`, `object`, `field-error`, `json`, `button`, `total`, `results`, `table`, `head`, `header`, `rows`, `row`, `cell`, `empty`, `next`, `fieldset`, `legend`, `record`, `definition`, `value`.

```css
nava-records { --nava-font-family: Georgia, serif; --nava-radius: 6px; }
nava-records::part(header) { background: teal; color: white; }
nava-records::part(button) { background: orange; }
```

## The three views

- **`list`** reads the entity type's published schema and shows filters only for top-level fields flagged `x-nava-filterable`: equality and "any of" for text, a select for choices (Yes/No for booleans), from/to bounds for numbers and dates. "Next page" follows the API's cursor. An unknown total is never shown as 0.
- **`record`** shows `data` exactly as the API returned it. A masked value appears as sent; a field the API left out stays absent. Objects and arrays are read-only JSON. The widget never decides what a user may see; masking is the server's.
- **`create`** renders a form from the published schema and posts it. Each submission has its own `Idempotency-Key`, kept when the same data is retried after a failure, so a double-click or a retry after a lost answer creates one record (I7). A `422` puts each error on its field (pointers such as `/data/amount`); any other problem is an alert above the form, and the form keeps what the user typed.

## Supported field kinds on create

The rules below are `@nava/forms-core` (`forms-core/`), which the widget imports and the console's [requester portal](../system/console-portal.md#the-form) shares since [S47](../stories/s47.md). The widget's builds bundle it in: the CDN file is still one file.

| Schema | Control |
|---|---|
| `string` | text input; `x-nava-widget: "textarea"` for a text area; formats `date`, `date-time`, `email` |
| `number`, `integer` | number input |
| `boolean` | checkbox |
| `enum`, or `oneOf` of `const` + `title` | select |
| `object` | one nested level, as a fieldset |

Anything else is not shown on create. If such a field is **required**, the form does not render and the widget explains why. A field may carry `x-nava-rule` (`effect: SHOW` or `HIDE`, `when: { field, const | enum }` on a sibling field); a hidden field is not sent, and a rule the widget cannot read, or one on a field the schema doesn't have, leaves the field shown. A rule on a field that is in the schema but not on the form, because the user may not write it, is judged as if that field were empty: a `SHOW` field stays hidden and is not sent. There is no client-side validation beyond the input type: the server's `422` is the answer.

### Types with categories (S60)

[S60](../stories/s60.md), on its story branch until it merges. When the type has [categories](../system/core-metadata.md#categories-s59), `<nava-records>` needs no new attribute:

- **`create`** draws `form_schema`, so choosing Hardware shows "Device model" and choosing Software hides it. A hidden field is not sent. The form adds no "required" mark for a category's field: the server's `422` appears on it. Someone who may not set the category gets neither it nor any category field.
- **`record`** takes its labels from `form_schema` too.
- **`list`** still uses `schema`: its columns and filters are the shared fields only.

A bundle from before S60 draws the shared fields only, so a category with a required field is refused. The v2 elements (`<nava-raise>`, `<nava-my-requests>`) already read `form_schema`. Tests: `widget/test/categories.test.ts`.

## The `widget` CI job and its tests

The `widget` job in `.github/workflows/ci.yml` (TICK-832, TICK-836) runs on the Node in `widget/.nvmrc`. Its four v1 steps are pinned in `tools/ci/cisteps/required.yaml`, so none can be dropped quietly ([S51](requester-widget.md#tests) adds two more, not pinned):

1. `make widget-lint`: type-check (the browser tests included) and the no-eval lint (D8).
2. `make widget-test`: unit tests on a fake DOM, and the `forms-core` tests.
3. `make widget-build`: the CDN build, which fails on a second chunk or a dynamic `import()` (CI-E13).
4. `make widget-e2e`: Playwright in Chromium, Firefox and WebKit by default (`WIDGET_BROWSERS` overrides the list), on a host page served with `script-src 'self'; style-src 'self'`. Any `securitypolicyviolation` fails the test, and a **canary** page with one inline style must be reported, which proves the detector works. The cross-origin projects run the sample host `examples/host-app/` on `http://localhost:5174` against a stub platform with nava-core's CORS answers, the `/embed/v1/` manifest and an OIDC stub that refuses a sign-in without the pair (CI-E9).

The job runs only when a file it or the console depends on changed: `widget/`, `sdk/ts/`, `tokens/`, `ui/`, `forms-core/`, `console/` and the others listed in `scripts/ci/widget-changed.sh` (`make ci-widget-changed`); `full-suite` accepts a skipped `widget` only when that step said `false`.

Against the real stack, the `stack` job runs the case `widget_e2e` (CI-E8): Chromium, tenant A, the create form submitted, the first answer lost in the browser, the retry sent with the same key, then exactly one record and one audit entry in Postgres. It runs in the full tier only (the daily run on `main`, `ci:full`, a manual run), like `sdk_ts`. The full test plan, with each risk and the layer that covers it, is `docs/quality/widget-browser-tests.md`.

On a laptop: `cd widget && npm test && npm run lint`; browser tests with `npx playwright install chromium firefox webkit` once, then `make widget-e2e`. Never run `make ci*` or `make stack-*` to verify a change; read the GitHub run.

## Try it end to end

The S26 kit (`docs/acceptance/S26/README.md`) starts a fresh stack, onboards two tenants, registers `kit-host`, and drives the sample host in three browsers: `sh docs/acceptance/S26/tools/run-kit.sh`. See [S26](../stories/s26.md).
