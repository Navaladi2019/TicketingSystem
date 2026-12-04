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

Parts (`::part()`): `root`, `status`, `error`.

## Builds

- npm package: `dist/index.js` (ESM, `@nava/sdk` external) plus types.
- CDN: `dist/cdn/nava-records.<version>.js`, everything inlined. CI-E13 (`npm run check:chunks`) fails the build if `dist/cdn` holds more than one file or the file contains a dynamic `import()`, because the SRI hash covers only the top-level script.

## Develop

`npm test` (typecheck, unit tests, build, CI-E13) and `npm run lint`. `npm test` first builds `../sdk/ts`.
