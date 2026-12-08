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

- `view="create"` fetches the published schema through the SDK (`entityTypes.get`), renders it with `renderCreateForm`, and posts through `client.records.create`.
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
