---
title: "Embedding the requester screens (widget v2)"
section: operations
status: in-progress
sources: [docs/embedding/widget-v2.md, widget/README.md, widget/src/v2, widget/src/render.ts, widget/src/views.ts, widget/src/ssr.ts, widget/scripts/build.mjs, widget/e2e/hosts, widget/e2e/tests/v2.spec.ts, widget/e2e/tests/s1-hosts.spec.ts, internal/embedbundle/embedbundle.go, make/widget.mk, .github/workflows/ci.yml, docs/adr/ADR-007-A2-requester-widget-v2.md]
adrs: [ADR-007-A2, ADR-007, ADR-010-A7, ADR-010-E5]
stories: [S51, S26, S50, S60]
packages: [widget, internal/embedbundle]
evidence: [docs/acceptance/S51/README.md]
tests: [TestV2ServedNextToV1]
---

How a company's own page shows the requester screens: a list of the person's requests, a form to raise one, and one request. From [S51](../stories/s51.md), on its story branch. The guide to hand to an embedding customer is [`docs/embedding/widget-v2.md`](../../../embedding/widget-v2.md).

Register and switch on the host app first ([Registering a host app](host-apps.md)), and sign users in as [v1 does](embedding.md#signing-in-with-the-pair). Neither changed.

## The snippet

```html
<script type="module"
        src="https://<platform>/embed/v2/nava-widget.<version>.js"
        integrity="sha384-<hash from /embed/v2/manifest.json>"
        crossorigin="anonymous"></script>
<nava-my-requests base-url="https://<platform>" entity="incident" href-template="/support/{record_id}"></nava-my-requests>
<nava-raise base-url="https://<platform>" entity="incident"></nava-raise>
<nava-request base-url="https://<platform>" entity="incident" record-id="<record id>"></nava-request>
<script type="module" src="/my-page.js"></script>
```

```js
// my-page.js: a file of your own, because your CSP forbids inline script
for (const el of document.querySelectorAll("nava-my-requests, nava-raise, nava-request"))
  el.getToken = () => mySession.freshAccessToken();   // returns a Promise<string>
```

## v1 and v2

| | v1 | v2 |
|---|---|---|
| Script | `/embed/v1/nava-records.<version>.js` | `/embed/v2/nava-widget.<version>.js` |
| SRI hashes | `/embed/v1/manifest.json` | `/embed/v2/manifest.json` |
| Elements | `<nava-records>` | `<nava-records>`, unchanged, and the three below |

Both are served the same way ([caching and headers](embedding.md#the-bundle-and-sri)). v1 stays for one major version.

## The elements

All three need `base-url`, `entity` (the record type's key) and the `getToken` property. `getToken` is never an attribute. No attribute names a tenant: it comes from the token (I2).

| Element | Other attributes | What it shows |
|---|---|---|
| `<nava-my-requests>` | `href-template` (optional) | The signed-in person's own records of that type, with "Load more" |
| `<nava-raise>` | none | The form for that type, only the fields `GET …/capabilities` lists as `writable`, then "Request … created" |
| `<nava-request>` | `record-id` (required) | Status, a timeline of public comments and changes, a box to add a comment, the fields the API returned, and a button for each move the API allows |

- **The server decides.** A field the API left out is not shown. A create form offers only the fields `capabilities.writable` lists, which since ADR-010-A7 follows the caller's write rules as well as the masks: on the default incident rules a requester sees `short_description` and `description`. An empty `writable` draws no form; if the capabilities call fails every field is shown, and the server still refuses an unlisted one with `422 field_not_writable`. The same holds for `<nava-records view="create">` (TICK-1551). The buttons are exactly what `GET …/transitions` returns, with the server's labels in the browser's language. Work notes never appear.
- **Categories.** On a type with [categories](embedding.md#types-with-categories-s60), `<nava-raise>` draws `form_schema`, so the fields follow the category the person picks.
- **Not found.** A record the person may not see, or one of another tenant, shows "Not found", the same as one that does not exist.
- **Retries are safe.** Sending the same form, comment or action again after a failure keeps its `Idempotency-Key`, so it happens once (I7).

### What the form sends, and a refused field

Since [ADR-010-E5](../adr/adr-010-e5.md) (TICK-1561), in `<nava-raise>` and `<nava-records view="create">` alike:

- **A default the user did not change is not sent.** The form still shows it (`state` "new", `priority` 3) and the server stores the same value. A field changed and then changed back is not sent either. This covers top-level fields whose schema has a `default`; every other field is sent as before, so an unticked box with no default still sends `false`.
- **Why.** A service-desk member who picks no assignment group may write only what a requester may. Sending the untouched defaults got their request refused.

When the server still answers `422 field_not_writable`, the form keeps what the user typed and shows:

| The server named | The user sees |
|---|---|
| An optional field on the form | Under the field: "You cannot set this field on this request." |
| A required field with a default | Under the field: "You cannot change this field on a new request. Reset it to its default value." |
| No field, or one that is not on the form | A banner (`role="alert"`): "You cannot set one or more fields on this request." Fields that are on the form are still marked. |

The text follows the problem's `code`. The server's `rule` (`mask`) is never shown for this error. A script that calls the API itself and sends a default still gets the `422`.

### Clicks in the list

A plain click or Enter fires `nava-open`. With `href-template` each row is a link, followed unless your handler calls `preventDefault()`. Without it the row is a button, and your handler decides what to show. Ctrl, Cmd, Shift, Alt and middle clicks never fire `nava-open`, so "open in new tab" works. The elements never change the page's address.

### Refreshing the list

The list reads once and does not notice a new request. When `<nava-raise>` fires `nava-created`, set the list's `entity` again, even to the same value; that makes it read afresh:

```js
document.addEventListener("nava-created", () => list.setAttribute("entity", "incident"));
```

## Events

All bubble and cross the shadow root. Apart from `nava-error`, `detail` holds only ids and the new state: never a token or a field's value.

| Event | `detail` | Cancelable |
|---|---|---|
| `nava-open` | `{ entity, record_id }` | yes |
| `nava-created` | `{ entity, record_id }` | no |
| `nava-commented` | `{ entity, record_id, comment_id }` | no |
| `nava-transitioned` | `{ entity, record_id, state }` | no |
| `nava-error` | as in [v1](embedding.md#the-snippet) | no |

v1's `<nava-records>` still sends `nava-created` with `{ id, number }`. A page that uses both must check which element sent the event.

## `getToken`, sign-out and switching user

- **Return a fresh token each time, and never store it.** The elements call it before every request and once more after a `401`, passing `{ rejected: <the refused token> }`; do not return that one again.
- **Replacing the function is safe.** A framework may create a new one on every render: nothing reloads and the form keeps what was typed.
- **On sign-out, set `getToken = undefined`.** The element clears at once. Reads still running are dropped, and a comment, form or action waiting for a token is never sent as the next user. Set the next user's function afterwards.

## What the page must do for security

The elements run inside your page, so **any script on your page can read the user's token**. Use both:

| Protection | What it stops |
|---|---|
| A strict CSP: `script-src 'self' https://<platform>; style-src 'self'; connect-src 'self' https://<platform>` | Other people's scripts running, and a stolen token being sent elsewhere |
| SRI: `integrity` and `crossorigin="anonymous"` on our script | A changed copy of our script |

No `'unsafe-inline'` or `'unsafe-eval'` is needed. Add your sign-in server to `connect-src`. Do not load chat, analytics or tag-manager scripts you do not trust on the page. Why: [Host apps](../security/11-host-apps.md#s51-the-requester-screens-on-a-host-page).

## Styling

Two ways in. All the names are a contract: removing or renaming one needs a new major version.

**1. The shared names, `--nava-*`.** Set them on your page's `:root`. They are the [`@nava/tokens`](../system/design-system.md#the-tokens-navatokens) names; one you leave out gets our default, and the font defaults to your page's. There is no automatic dark mode: set the dark values yourself.

v1's names still work for one major version:

| v1 name | v2 name |
|---|---|
| `--nava-color-text` | the same |
| `--nava-color-muted` | `--nava-color-text-2` |
| `--nava-color-error` | `--nava-color-danger` |
| `--nava-radius` | `--nava-radius-md` |
| `--nava-spacing` | `--nava-space-8` |
| `--nava-font-family` | `--nava-font-family-sans` |
| `--nava-color-bg` | **none: its meaning changed** |

In v1, `--nava-color-bg` was the widget's own background. In `@nava/tokens` it is the background of the whole page, so the new elements ignore it. Set `--nava-color-surface` instead.

**2. Parts, `::part()`.** To restyle one piece:

```css
:root { --nava-color-accent: #0b6e4f; --nava-color-on-accent: #ffffff; }
nava-raise::part(primary) { text-transform: uppercase; }
```

| For | Part names |
|---|---|
| Headings, list | `header`, `title`, `list`, `row`, `row-title`, `row-meta` |
| Status | `status`, `status-open`, `status-closed` |
| Messages | `empty`, `skeleton`, `banner`, `error-summary` |
| Form | `field`, `label`, `hint`, `input`, `invalid`, `field-error` |
| Buttons | `button`, `primary`, `secondary`, `ghost`, `danger` |
| One request | `timeline`, `entry`, `comment`, `change`, `entry-author`, `entry-time`, `composer`, `details`, `details-row`, `actions` |

## Frameworks

No wrapper is needed for React 19, Angular 19, Vue 3 or Svelte 5 (spike S1). Pass `getToken` as a property and listen for the events. `widget/e2e/hosts/` has a sample for each.

Importing the script on a server does not throw (Next.js, Nuxt, Angular SSR): the elements register only in a browser.

## Tests

The [`widget` CI job](embedding.md#the-widget-ci-job-and-its-tests) covers v2 too. On top of the v1 steps it runs:

- `make widget-hosts`: builds the framework samples.
- `make widget-s1-ssr`: imports the script on a server in Next.js, Nuxt and Angular.
- `make widget-e2e`: now also runs the samples and the v2 pages, in three browsers under the strict CSP.

These use a stub API. `widget/src/v2/contract.ts` lists every element, event and part, and a unit test checks `widget/README.md` against it.
