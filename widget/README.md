# @nava/records-widget

`<nava-records>`: the Nava records web component (ADR-007 D7, contract C7). Built on `@nava/sdk`.

```html
<script type="module" src="nava-records.<version>.js"></script>
<nava-records base-url="https://api.example.com" entity="loan_application" view="list"></nava-records>
<script>document.querySelector("nava-records").getToken = () => hostSession.accessToken();</script>
```

## Contract

| | |
|---|---|
| Attributes | `base-url`, `entity`, `view` (`list` (default) \| `record` \| `create`), `record-id` (required for `record`) |
| Property | `getToken: () => Promise<string>`, **required**. Called before every request and once more after a 401. Without it the element shows an error and fires `nava-error`; it never starts a login and never stores a token. |
| Events | `nava-created` `detail: { id, number }`; `nava-error` `detail: NavaProblem` (`status`, `code`, `title`, `detail`, `fields?`). Both bubble and are composed. A configuration mistake fires `nava-error` with `code: "client_config"`. |

## Theming

Styles reach the shadow root only through `adoptedStyleSheets` (no inline style, CSP-safe). Host CSS does not reach inside.

Custom properties: `--nava-font-family`, `--nava-color-text`, `--nava-color-bg`, `--nava-color-muted`, `--nava-color-error`, `--nava-radius`, `--nava-spacing`.

Parts (`::part()`): `root`, `status`, `error`, `form`, `field`, `label`, `control`, `object`, `field-error`, `json`, `button`, `total`, `results`, `table`, `head`, `header`, `rows`, `row`, `cell`, `empty`, `next`, `fieldset`, `legend`, `record`, `definition`, `value`.

## Form renderer (ADR-007 D8)

`renderCreateForm(schema)` turns the entity type's published JSON Schema into native controls inside the shadow root. Hand-written (the D8 fallback, so no JSONForms/React dependency): no `eval`, no `new Function`, no schema compiler.

- Kinds: `string` (plain; `x-nava-widget: "textarea"`; formats `date`, `date-time`, `email`), `number`, `integer`, `boolean`, single-select (`enum`, or `oneOf` of `const` + `title`), one nested `object` level. Nothing else.
- Anything else is not shown on create. If it is **required**, `renderCreateForm` returns `{ ok: false, message, fields }` and nothing renders. `readOnlyJson(value)` formats such a value for the view screen.
- Rules: a property may carry `x-nava-rule: { "effect": "SHOW" | "HIDE", "when": { "field": "<sibling>", "const": v | "enum": [v, ...] } }`. A rule the interpreter cannot read leaves the field shown. Hidden fields are not sent.
- No client-side validation beyond the HTML input type. `form.setErrors(error.fields)` shows RFC 9457 field errors (JSON pointers such as `/amount`, `/address/city`) against their fields and returns the unmatched ones.
- `npm run lint` also runs `scripts/lint-no-eval.ts`, which fails on `eval`, `Function`, string timers, and `innerHTML`/`outerHTML`/`insertAdjacentHTML`/`document.write` with a non-literal.

## List and record views (ADR-007 D9)

- `view="list"` reads the entity type's published schema (`GET /api/v1/entity-types/{key}`) and shows a filter input only for a top-level property flagged `x-nava-filterable: true`: one fieldset per field: equality and "any of" (`filter[f][in]=a,b`) for text, a select ("Any" first; Yes/No for booleans) for choices, and from/to bounds (`[gte]`, `[lte]`) for number and date fields (equal bounds give equality). Results are a table with column headers from the published schema; a key the API omitted is an empty cell. `total` and `status` are `role="status"` live regions. Controls are at least 44px with a `:focus-visible` outline. "Next page" sends the `next_cursor` of the page shown. The total uses `describeTotal`, so an `unknown` count is never "0".
- `view="record"` shows every field of `data` exactly as returned: a masked value as sent, a field the API omitted stays absent (nothing is filled from the schema). Objects and arrays are read-only JSON. A 404 or any other problem shows the server's `detail`.
- The widget never decides visibility; masking is the server's.

## Create view (ADR-007 D8, D9, I7)

- `view="create"` fetches the published schema through the SDK (`entityTypes.get`), renders the `writable` fields of `entityTypes.capabilities` with `renderCreateForm`, and posts through `client.records.create`.
- One `Idempotency-Key` per submission: kept when the same data is sent again after a failure (network error, 5xx, 4xx), new when the data changed or after a record was created. Submit is disabled while a request is in flight, so a double-click sends one request.
- A 422 puts each error on its field; any other problem (for example 403 `client_not_enabled`) is a page-level alert above the form. The form keeps what the user typed. Every failure also fires `nava-error`; success fires `nava-created` and shows the new number.

## Builds

- npm package: `dist/index.js` (ESM, `@nava/sdk` external) plus types.
- CDN: `dist/cdn/nava-records.<version>.js`, everything inlined. CI-E13 (`npm run check:chunks`) fails the build if `dist/cdn` holds more than one file or the file contains a dynamic `import()`, because the SRI hash covers only the top-level script.

## Develop

`npm test` (typecheck, unit tests, build, CI-E13) and `npm run lint`. `npm test` first builds `../sdk/ts`.

Browser tests (CI-E9): `npm run build && npx playwright test` runs `e2e/tests/` in Chromium, Firefox and WebKit on a host page served with `script-src 'self'; style-src 'self'`, same-origin with a stub API (`e2e/server.mjs`); any CSP violation fails the test. `npx playwright install chromium firefox webkit` once first. See `docs/quality/widget-browser-tests.md`.

## Platform-served bundle (TICK-837)

nava-core serves the CDN build at `/embed/v1/nava-records.<version>.js` (immutable, CORS `*`, no auth) and the SRI hashes at `/embed/v1/manifest.json`. `make widget-embed` copies `dist/cdn` into `internal/embedbundle/assets/` before the Go build embeds it.

## v2 elements (`/embed/v2/`, ADR-007-A2)

One single-file ES module, `nava-widget.<version>.js`, defines `<nava-records>` (v1, unchanged), `<nava-my-requests>`, `<nava-raise>` and `<nava-request>`. nava-core serves it at `/embed/v2/nava-widget.<version>.js` with the SRI hashes at `/embed/v2/manifest.json`, next to `/embed/v1/` (v1 stays for one major version). Importing it never throws without a DOM (Next.js, Nuxt, Angular SSR): each element registers only where `customElements` exists and the name is free.

```html
<script type="module" src="https://api.example.com/embed/v2/nava-widget.<version>.js" integrity="sha384-…" crossorigin="anonymous"></script>
<nava-my-requests base-url="https://api.example.com" entity="ticket" href-template="/support/{record_id}"></nava-my-requests>
<nava-raise base-url="https://api.example.com" entity="ticket"></nava-raise>
<nava-request base-url="https://api.example.com" entity="ticket" record-id="…"></nava-request>
<script type="module" src="/my-page.js"></script> <!-- an external file: the CSP we require blocks inline script -->
```

`my-page.js`:

```js
for (const el of document.querySelectorAll("nava-my-requests, nava-raise, nava-request")) el.getToken = () => hostSession.freshAccessToken();
document.addEventListener("nava-open", (e) => { e.preventDefault(); router.go(`/support/${e.detail.record_id}`); });
```

| Element | Attributes | Behaviour |
|---|---|---|
| `<nava-my-requests>` | `base-url`, `entity`, `href-template` (optional, e.g. `/support/{record_id}`) | The caller's own records: `GET /me` then `filter[requester]=<user_id>`. A plain click or Enter on a row fires the cancelable `nava-open`. With `href-template` rows are links, followed unless the host cancels `nava-open`. Ctrl, Cmd, Shift, Alt and middle clicks never fire `nava-open`. The element never touches `location` or `history`. |
| `<nava-raise>` | `base-url`, `entity` | The create form for one entity type (the host picks the type). Uses `form_schema` when the API sends it, otherwise `schema`, and shows only the fields `GET …/capabilities` lists as `writable` (every field if that call fails; the server still refuses). |
| `<nava-request>` | `base-url`, `entity`, `record-id` | One request: status, the public timeline (comments and public changes), a comment composer, Details (only the fields the API returned, titled from `form_schema ?? schema`) and the actions from `GET …/transitions`, shown with the server's labels (sent with `Accept-Language` from the browser locale). Fires `nava-commented` and `nava-transitioned`. 403/412 show an inline status message and re-read; 404 shows the not-found state. One column below 640px. No attachments. |

`getToken` is a JS property, never an attribute. Setting a new function while one is set only replaces it (no reload, a form keeps its input), so an inline function re-created on every host render is fine. Set `getToken = undefined` on sign-out or a user switch: the element clears at once and drops late responses; the next function loads it fresh. Before every request the SDK calls it for a fresh token; it must return a fresh token on each call and never store one. **The embedding page needs a strict CSP or SRI on the script** (ADR-007-A2 RR1): the host page can read the token.

### Events

All bubble and are composed. `detail` carries ids and the new state only: never a token, a payload or a field value.

| Event | `detail` | Cancelable |
|---|---|---|
| `nava-created` | `{ entity, record_id }` | no |
| `nava-open` | `{ entity, record_id }` | yes |
| `nava-commented` | `{ entity, record_id, comment_id }` | no |
| `nava-transitioned` | `{ entity, record_id, state }` | no |
| `nava-error` | `NavaProblem` (v1) | no |

### v2 parts and tokens

Parts: `header`, `title`, `list`, `row`, `row-title`, `row-meta`, `status`, `status-open`, `status-closed`, `empty`, `skeleton`, `banner`, `error-summary`, `field`, `label`, `hint`, `input`, `invalid`, `field-error`, `button`, `primary`, `secondary`, `ghost`, `danger`, `timeline`, `entry`, `comment`, `change`, `entry-author`, `entry-time`, `composer`, `details`, `details-row`, `actions`. Status is shown as colour, a dot and the word.

Theming is `--nava-*` custom properties from `@nava/tokens` set on the host page's `:root`; the widget only reads them as `var(--nava-x, <fallback>)` and never declares one. v1 names still work as fallbacks for one major version (`--nava-color-muted` for `--nava-color-text-2`, `--nava-color-error` for `--nava-color-danger`, `--nava-radius` for `--nava-radius-md`, `--nava-spacing` for `--nava-space-8`, `--nava-font-family` for `--nava-font-family-sans`). v2 elements do not read `--nava-color-bg`: they paint on `--nava-color-surface`. There is no automatic dark switch; apply the dark values yourself. Tenant text is always rendered as text. Attachments have no UI.
