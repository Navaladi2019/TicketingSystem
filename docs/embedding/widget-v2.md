# Embedding the requester widget (v2)

Design: [[ADR-007-A2-requester-widget-v2]]. Package reference: `widget/README.md`.

## What you embed

One script, served by nava-core next to v1:

| | |
|---|---|
| Module | `https://<nava-core>/embed/v2/nava-widget.<version>.js` |
| SRI hashes | `https://<nava-core>/embed/v2/manifest.json` (`{versions: [{version, file, integrity}]}`) |
| Elements | `<nava-records>` (v1, unchanged), `<nava-my-requests entity [href-template]>`, `<nava-raise entity>`, `<nava-request entity record-id>` |
| v1 | `/embed/v1/` is still served, for one major version |

The module is one file with no dynamic `import()`, so the SRI hash covers all of it. It works in any framework, and importing it on a server (Next.js, Nuxt, Angular SSR) does not throw: elements register only where `customElements` exists.

## Required on the host page

1. **A strict CSP and SRI.** You need both: SRI proves the widget file was not changed, but it does not stop other scripts on your page. The widget runs in your origin, so any script on your page can read the token your `getToken` returns. Pin the module with `integrity="sha384-…"` (from the manifest) and `crossorigin="anonymous"`, and use `script-src 'self' https://<nava-core>` with no `unsafe-inline` or `unsafe-eval`. The widget adds no inline script or style (its styles are constructed style sheets), but it calls the API, so a strict CSP also needs `connect-src 'self' https://<nava-core>`. That directive also limits where a stolen token could be sent. Do not load tag managers, analytics or chat scripts you do not trust on a page that embeds it. If a script on your page is compromised, the planned answer is an iframe option (ADR-007-A2 RR1).
2. **`getToken` returns a fresh token on every call and never stores one.** It is a JS property, never an attribute. The widget calls it before each request, and once more after a 401. Do not cache the token in `localStorage`, `sessionStorage` or a cookie. Tokens live 5 minutes or less.
   - **Re-renders are safe.** Setting `getToken` to a new function while the element already has one only replaces it: the element does not reload, a form keeps what the user typed, and the next request calls the new function. A framework that creates a new inline function on every render (`getToken={() => …}`) is fine.
   - **On sign-out or a user switch, set `getToken = undefined`.** That clears the element at once (nothing of the previous user stays on screen) and drops any response still in flight. Set the new user's function afterwards and the element loads fresh.
3. **Sign-in stays with your page.** The widget never starts a login. The tenant comes from the token only: no attribute names a tenant.

```html
<script type="module" src="https://<nava-core>/embed/v2/nava-widget.<version>.js" integrity="sha384-…" crossorigin="anonymous"></script>
<nava-my-requests id="mine" base-url="https://<nava-core>" entity="ticket" href-template="/support/{record_id}"></nava-my-requests>
<script src="/my-page.js"></script> <!-- sets mine.getToken = () => session.freshAccessToken() -->
```

## Events

All bubble and are composed. `detail` holds ids and the new state only, never a token, a payload or a field value.

| Event | `detail` | Cancelable |
|---|---|---|
| `nava-created` | `{ entity, record_id }` | no |
| `nava-open` | `{ entity, record_id }` | yes |
| `nava-commented` | `{ entity, record_id, comment_id }` | no |
| `nava-transitioned` | `{ entity, record_id, state }` | no |
| `nava-error` | `NavaProblem` | no |

`nava-open` fires on a plain click or Enter on a row. With `href-template` rows are links and are followed unless you call `preventDefault()`; without it rows are buttons and your handler navigates. Ctrl, Cmd, Shift, Alt and middle clicks never fire it, so "open in new tab" always works. The widget never changes `location` or `history`.

## Theming

Set `--nava-*` custom properties from `@nava/tokens` on your page's `:root`; the widget never declares them, it only reads them with built-in fallbacks. Restyle with `::part()` (list in `widget/README.md`). There is no automatic dark mode: apply the dark token values yourself. v1 variable names still work as fallbacks for one major version; `--nava-color-bg` is not read by v2 (it paints on `--nava-color-surface`).

## Safe by default

Tenant text (titles, comments, field values, labels) is always set as text, never as HTML. A record id or entity that is not yours shows "Not found", the same as a missing one. There is no attachments UI.

## Frameworks

Spike S1 ran React 19, Angular 19, Vue 3 and Svelte 5 sample hosts under `script-src 'self'; style-src 'self'` in Chromium, Firefox and WebKit: all render, pass `getToken`, and receive `nava-open` and `nava-created`. The hosts are in `widget/e2e/hosts/` (`npm run s1` in `widget/`). Pass `getToken` as a property (`el.getToken = …`, Vue `.getToken`, Angular `[getToken]`, a Svelte action, a React ref effect) and listen for events with the framework's own binding or `addEventListener`.
