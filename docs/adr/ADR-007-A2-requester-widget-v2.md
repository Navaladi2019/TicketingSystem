---
type: adr-amendment
id: ADR-007-A2
title: "Amendment A2 to ADR-007: requester widget v2, one published design-token set (@nava/tokens), a contrast-checked tenant theme, and a state-only transitions route"
status: ACCEPTED
date: 2026-12-09
accepted: 2026-12-09 (Solution Architect verdict, TICK-1397)
issue: TICK-1397 (from TICK-1367; CTO scope decision 2026-12-09)
rfc: "docs/adr/ADR-007/A2/rfc/RFC-033-adr-007-a2-requester-widget-v2.md (rev 1, final; rev-0/ archived); TICK-1397 thread 01a2599d-6057-7556-9d8b-300f169a7f70"
supersedes: none
amends: "[[ADR-007-embedding-widget-and-sdk]] D7 (widget scope), D8 (server truth), D9 (contract), 'Out of scope for v1' (requester screens, theming)"
depends_on: "[[ADR-010-A6-transition-rule-op]] (the `transition` rule op); the attachments ADR (not yet opened; A2 does not wait for it)"
evidence: "docs/adr/ADR-007/A2/spikes/t1-t3-css-theming.md (T1–T3, Technical Architect, 3 engines); docs/adr/ADR-007/A2/critique/ (two rounds, three reviewers)"
deciders: "Solution Architect (author; verdict); Technical Architect (round 1 CHANGES TA-1, round 2 APPROVE with C1–C6); Security & Multi-Tenancy Reviewer (round 1 CHANGES B1, B2, round 2 APPROVE with S1–S4); UX Design Lead (round 1 CHANGES U1–U3, round 2 APPROVE with C1, C2); CTO (scope decision on TICK-1367; routing; no tie-break needed)"
---

# ADR-007 amendment A2: requester widget v2, design tokens, tenant theme

> **Status: ACCEPTED (2026-12-09)** by the Solution Architect on TICK-1397. All three reviewers approved round 2 (rev 1) with wording-only conditions, which are folded in below and tagged with their source (TA-C*, SEC-S*, UX-C*). No dissent is outstanding, and the CTO did not need to break a tie. Changing a rule here needs a superseding ADR or a further amendment.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete** against the project. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9 (I8 as amended by ADR-012 D12).

## In plain words

- **What changes:** tenants can put our requester screens inside their own portal, in any frontend framework:
  - raise a request
  - follow "my requests"
  - read and add public comments
  - see the public history
  - reopen or cancel

  They drop in our web components (custom HTML elements with sealed styles) and theme them, or build their own screens on `@nava/sdk`. The console, the hosted portal and the widget share one published set of design tokens (named colours and sizes). A tenant admin can set a brand theme for our hosted portal, and the server refuses a theme that makes text hard to read.
- **Why:** the owner asked for tenant freedom of theme and framework (TICK-1367). The CTO scoped it inside ADR-007: web components and SDK, the hosted portal stays on the Epic 26 critical path, and the console stays a first-party SPA (ADR-013).
- **What does not change:** sign-in (a top-level redirect through the brokered IdP, no token exchange, no iframe). The tenant still comes only from the token. Masks and ACLs still apply on the server.

## Context

ADR-007 v1 shipped `<nava-records>` with 7 CSS variables and left requester screens and theming out of scope. On `main` 3bde294a1, the API had everything a requester view needs except three things:
- **Attachments:** there is no route.
- **Reopen and cancel:** a requester given `write` could take any transition and write every unmasked field (`internal/records/pipeline/pipeline.go:1044-1052`; masks never match `Requester`, `internal/authz/acl.go:112-115`).
- **Tenant theme:** there is no setting.

Spike T1–T3 showed three facts:
- CSP does not police constructed style sheets.
- `:host` defaults hide a host page's theme.
- `::part()` does not cross nested shadow roots.

## Decision

| # | Rule |
|---|---|
| **A2-1** | **Delivery stays ADR-007 D1.** Web components plus `@nava/sdk`. No iframe, no micro-frontend, no token exchange. The host supplies `getToken()` as a JS property, never as an attribute. |
| **A2-2** | **Server truth only (D8 kept).** The widget renders only keys the API returned, never asks for work notes, and never computes allowed transitions: it reads them (A2-8). |
| **A2-3** | **Elements (v2, in the single-file ES module, CI-E13 still applies):** `<nava-records>` (v1, unchanged), `<nava-my-requests entity [href-template]>`, `<nava-raise entity>`, `<nava-request entity record-id>`. `<nava-request>` holds the timeline (public comments and public changes), the composer, Details and the actions in one element. Choosing the request type stays with the host. Each public element has **one shadow root and no nested custom elements** (spike T2). If nesting is ever added, `exportparts` re-exports every inner part and that list joins the contract. |
| **A2-4** | **`@nava/tokens`** is the single token set, exported from the `NAVA / Design System` Penpot file as one token JSON. From it, the build generates the CSS custom properties, the console's Tailwind v4 theme and the widget's fallbacks. Naming: Penpot `a.b-c` becomes `--nava-a-b-c`. **Names are the contract** (§ Token names): renaming or removing one is a major version, and changing a value is a minor version. The default look is **NAVA / Design System `Final`**. The widget **never declares `--nava-*` on `:host` or inside its shadow root**: defaults are only `var(--nava-x, <default>)` fallbacks (spike T1). |
| **A2-5** | **Tenant theme setting**, `GET/PUT /api/v1/tenant/settings/theme` (§ Theme). Brand-layer tokens only, the body keyed by `light`/`dark`, colours as hex without alpha, contrast checked on save, values applied only through `setProperty`. The theme loads after sign-in only. The widget ignores it, because the host page themes the widget. |
| **A2-6** | **Requester actions** go through a new route, `POST /api/v1/records/{entity}/{id}/transitions`. It changes `state` only and is authorised by `read(before) ∧ edge published ∧ (write(before) ∧ write(after) ∨ transition-rule match(before, to))` (§ Transitions). The rule op `transition` is defined by [[ADR-010-A6-transition-rule-op]]. `patchRecord` is unchanged. |
| **A2-7** | **"Mine" needs no new API:** `GET /me` → `user_id`, then `filter[requester]=<user_id>`, using the fixed column and the index `records_list_requester`. The ACL and RLS still scope the rows. |
| **A2-8** | **`GET /api/v1/records/{entity}/{id}/transitions`** returns `[{to, label}]`. Each entry is decided by the same Go function the `POST` uses, so the list and the write cannot disagree. It is advisory, and the write checks again. A record the caller cannot read returns 404, with the same body as a missing id. It returns target states and labels only: no rule ids, group ids or `who` text. |
| **A2-9** | **Attachments are split out** into their own ADR (storage port, object store and scanner images, a streaming upload beyond the 1 MiB `StrictBody` buffer and its idempotency, quotas, blob GC). Until that ADR's API ships, no element shows any attachments UI: no disabled control and no "coming soon". There is no `attachment` part and no `nava-attached` event. Security's round-1 requirements (`critique/security-round1.md`, § D6) carry into that ADR. |
| **A2-10** | **Contract and versioning (D9 extended).** The stable surfaces are: the public API (D11), element names, attributes, events and `detail` shapes, the `@nava/tokens` names and the `::part()` names. The served path `/embed/v2/` sits next to `/embed/v1/`. v1 stays served for one major version. |
| **A2-11** | **Sequencing.** The hosted portal does not wait. `@nava/tokens` lands first, with or before the portal's styling. ADR-010-A6 and the `transitions` routes are API work the portal also uses. The widget v2 elements follow, and the attachments ADR runs in parallel. |

### Elements: behaviour

- **No navigation (U5, UX-C2).**
  - A plain click or Enter on a `<nava-my-requests>` row fires a cancelable `nava-open` `{entity, record_id}`.
  - With `href-template` (for example `/support/{record_id}`), rows are real links: if the host does not cancel `nava-open`, the link is followed. Modified clicks (Ctrl, Cmd, Shift, middle-click) never fire `nava-open`, so "open in new tab" always works.
  - Without `href-template`, rows are buttons.
  - No element touches `location` or `history`.
- **Events:**
  - `nava-created` `{entity, record_id}`
  - `nava-open` `{entity, record_id}` (cancelable)
  - `nava-commented` `{entity, record_id, comment_id}`
  - `nava-transitioned` `{entity, record_id, state}`
  - `nava-error` (v1)
  - Every event uses `bubbles: true, composed: true`. **`detail` carries ids and the new state only: never a token, a payload or field values.**
- **Tenant-authored text is text (SEC-S3).** Comments, titles, field values and transition `label`s are rendered with `textContent` or Lit text bindings, never with `innerHTML` or `unsafeHTML`. This applies in the widget and in the hosted portal. The widget runs in the host's origin, so markup would run as the host's script.
- **Object fields** render as a labelled `fieldset` through `forms-core`. The v2 requester elements have no `json` part.
- **Layout:**
  - Container queries, not viewport queries (`<nava-request>` goes to one column below a 640px container width).
  - The widget's `font-family-sans` default is `inherit`.
  - There is no automatic `prefers-color-scheme` switch: the host opts in by applying the dark values.
  - The focus ring uses `--nava-color-focus`, 2px wide with a 3px offset.
  - Feedback is inline `role=status`, never toasts.
- **SSR-safe module (TA-C1).** The base class is `typeof HTMLElement === "undefined" ? class {} : HTMLElement`, so declaring the class does not throw in Node. `customElements.define` runs only when `typeof customElements !== "undefined"` and the name is not already defined. Spike S1 checks the import under Next.js, Nuxt and Angular SSR.
- **`::part()` names (v2 contract).** States are part names, because `::part()` cannot reach attributes or descendants:
  - `header`, `title`
  - `list`, `row`, `row-title`, `row-meta`
  - `status`, `status-open`, `status-closed`
  - `empty`, `skeleton`, `banner`, `error-summary`
  - `field`, `label`, `hint`, `input`, `invalid`, `field-error`
  - `button`, `primary`, `secondary`, `ghost`, `danger`
  - `timeline`, `entry`, `comment`, `change`, `entry-author`, `entry-time`
  - `composer`, `details`, `details-row`, `actions`
  - Status is shown as colour plus a dot plus the word, so colour is never the only signal.

### Token names (`@nava/tokens` 1.0)

- **Colour** (`--nava-color-*`, with a light and a dark value each): `bg`, `surface`, `surface-sunken`, `text`, `text-2`, `text-3`, `text-inv`, `border`, `border-strong`, `accent`, `accent-hover`, `accent-subtle`, `accent-text`, `on-accent`, `success`, `success-subtle`, `warning`, `warning-subtle`, `warning-border`, `danger`, `danger-hover`, `danger-subtle`, `focus`, `scrim`.
- **Core:** `space-4…64`, `radius-sm/md/lg/xl/pill`, `font-size-display…overline`, `font-weight-*`, `font-family-sans`, `border-width-default/focus`, `motion-fast/base/slow`.
- **Added before 1.0:** `line-height-*` and `shadow-*`. The UX Design Lead moves the tokens into `NAVA / Design System` before S2.
- **v1 aliases, for one major version.** Each is a fallback chain `var(--nava-new, var(--nava-old, <default>))`:

  | v1 | v2 |
  |---|---|
  | `--nava-color-bg` | `--nava-color-surface` |
  | `--nava-color-text` | same name |
  | `--nava-color-muted` | `--nava-color-text-2` |
  | `--nava-color-error` | `--nava-color-danger` |
  | `--nava-radius` | `--nava-radius-md` |
  | `--nava-spacing` | `--nava-space-8` |
  | `--nava-font-family` | `--nava-font-family-sans` |

  **The meaning of `--nava-color-bg` changes** (the TA nit): in v1 it was the widget's own background, and in v2 it is the page background. While the alias major lasts, **v2 elements do not read `--nava-color-bg`** (they paint on `surface`), so a v1 host's value cannot repaint anything unexpected. The 2.0 release notes call out the change.

### Theme

- **Storage:** the tenant table `tenant_theme` (`ENABLE` + `FORCE` RLS, `tenant_id` leading its keys). `PUT` is for tenant admins only (others get 403), with `If-Match` and `Idempotency-Key`, and every change is audited.
- **Body:** `{ "light": { "<token>": "<value>" }, "dark": { … } }`. A missing `dark` leaves dark mode on our defaults. Light values are never mixed into dark mode.
- **Allow-list (brand layer):**
  - `color-accent`, `color-accent-hover`, `color-accent-subtle`, `color-accent-text`, `color-on-accent`
  - `color-focus`, `color-bg`, `color-surface`, `color-text`, `color-border`
  - `radius-sm/md/lg`
  - `font-family-sans`, from a fixed list of self-hosted or system font stacks
  - Status colours, spacing, font sizes and motion cannot be set.
- **Grammar (server-side, the only control; TA-C5, SEC-S4):**
  - A colour is `#rgb` or `#rrggbb`, with no alpha and no colour functions.
  - A radius is `px` or `rem` within fixed bounds.
  - A font is an entry name from the list.
  - Values are ASCII only.
  - The grammar has no `(` at all, so `url(`, `var(`, `env(`, `attr(`, `image-set(` and `expression(` are impossible, and `\`, `;`, `{`, `}`, `/*` and `@` are rejected.
- **Contrast check on `PUT`.** It uses the final values (tenant values over the defaults) for each mode. A failing pair returns 422 `theme_contrast` with the pair name and its ratio:
  - **4.5:1:**
    - `on-accent`/`accent`
    - `accent-text`/`surface`, `accent-text`/`bg`, `accent-text`/`accent-subtle`
    - `text`/`surface`, `text`/`bg`, `text`/`accent-subtle`
    - `text-2`/`surface`, `text-2`/`bg`
    - `danger`/`surface`
  - **3:1:** `focus`/`surface`, `focus`/`bg`, `border`/`surface`, `border-strong`/`surface`
  - The admin theme screen previews and checks the same pairs before save.
- **When defaults change (TA-C6).** Before any `@nava/tokens` release, CI re-runs the contrast check over every stored theme of the release's test fixtures and over a dump of production themes supplied at release time. **A failure blocks the release.** There is no tenant notification channel, so the release is fixed instead.
- **How it is applied.** The hosted portal calls `CSSStyleDeclaration.setProperty(name, value)` on one rule of a constructed style sheet, and never builds CSS text from tenant values. The client re-checks each value against the same grammar. **CSP gives no protection for constructed sheets** (T3). The grammar is the only control, and the portal's `img-src 'self' data:` / `default-src 'none'` is the backstop.
- **After sign-in only.** A2 adds no unauthenticated read. Theming the pre-sign-in page (UX gap G8) would need a public read keyed on host or alias, which is a new way to derive the tenant. That needs its own security review.

### Transitions

- **Route:** `POST /api/v1/records/{entity}/{id}/transitions`, with body `{ "to": "<state>", "comment"?: "<text>" }` plus `If-Match` and `Idempotency-Key`. The body accepts no other keys: an unknown key returns 400 `unknown_field`, and nothing is written.
- **Authorisation:** `read(before) ∧ the edge before.state → to is published in the state model ∧ ( write(before) ∧ write(after) ∨ transition-rule match(before, to) )`. `requester` is matched against the stored row's `requester_id`, never against the request. Allow-only: a `transition` rule never takes anything away from a `write` holder.
- **One pipeline (TA-C3, SEC-S2).** `transitions` is a pipeline update whose patch is `{state}`, with the write check replaced by the formula above. Every other step is unchanged:
  - version bump
  - audit with `via_client_id`
  - `on_updated` through the outbox (I6)
  - cycle suppression (I9)

  There is no second `UPDATE` path. The optional `comment` goes through the existing comment write, with `visibility: public` fixed by the server, in the **same transaction**. The body cannot set `internal`.
- **Response (TA-C4, SEC-S1):** 200 `{record_id, state, version}` only, never the record body. A `read` rule that stops matching in the new state therefore cannot hand back a row. The widget re-reads.
- **`patchRecord` is unchanged:** changing `state` through it still needs `write` on both rows. A `transition` grant never authorises a `PATCH`.
- **Labels.** A transition on the state model gains an optional `label`: a map from BCP-47 locale to a verb phrase (for example `{"en":"Reopen","fr":"Rouvrir"}`). It is presentation, not authorisation. The read picks, in this order (UX):
  1. the exact locale
  2. the language only (`fr-CA` → `fr`)
  3. `en`
  4. the target state's title

  The caller's locale comes from the ID token's `locale`, then the browser (ADR-013 D6).
- **Default workspace (SEC note):** it ships "Reopen" (`resolved → in_progress`) and "Cancel request" as `transition` rules for `who: requester`, each with an explicit `where: state in [...]`. They are never shipped with an empty `where`.
- **Out of scope:** listing records by transition ("every record I may reopen"). `transition` rules have no SQL form (ADR-010-A6).

## Security

- **Identity (D1):** confirmed by Security. No element attribute or SDK option names a tenant. `entity` and `record-id` are looked up under RLS, and another tenant's id returns 404.
- **Origin gate:** every route v2 reaches with a widget-client token sits behind the client gate (`client_not_enabled`, `origin_not_allowed`, both 403, inside `InTenantTx`): `transitions` GET and POST, comments, history, `me` and list. This gets its own CI-E row.
- **RR1 re-rated** (the host page can read the token; Medium, accepted for v2):
  - Requester portals often run tag managers, analytics or chat scripts, so the old trigger is now an expected deployment. The token can also take transitions.
  - The bounds still hold: a lifetime of 5 minutes or less, the `nava-api` audience, the client gate, the origin list, ACLs and masks.
  - **Additions:**
    - The embed docs require a strict CSP or SRI on the embedding page.
    - `getToken` returns a fresh token on each call and never caches it in storage.
  - `AR-TICK-792-01` is updated in this PR, and the iframe option is named as the planned answer if a tenant reports a compromised script.
- **Theme grammar as a single control:** recorded as `AR-TICK-1397-01`. The S3 corpus is the evidence and stays as a regression test.

## Invariants

| | Effect |
|---|---|
| I1, I2, I3 | `tenant_theme` is a tenant table (`ENABLE`+`FORCE` RLS, `tenant_id` leading). The tenant comes only from the token. |
| I4 | Transitions go through the write pipeline. The theme `PUT` uses `If-Match`. |
| I5 | The `transition` op is compiled by the same `plan` and checked by the same `policycheck` (ADR-010-A6). There is no client-side visibility. |
| I6, I9 | A transition enqueues `on_updated` through the outbox and goes through cycle suppression, as a `PATCH` does. |
| I7 | `POST …/transitions` and the theme `PUT` take `Idempotency-Key`. |
| I8 | Themes, `transition` rules and labels are configuration. Only `tenant_theme` needs a migration. |

## Tests (required in the plan)

1. A requester reopens their own resolved record: `POST …/transitions {to: in_progress}` → 200 `{record_id, state, version}`. The same body plus `priority` or `assignment_group` → 400 `unknown_field`, and **the version and the audit are unchanged** (SEC). `PATCH` with `state` and no `write` → 403.
2. An edge with no matching rule (`in_progress → resolved`) → 403. Another requester's record → 404. A `write` holder's `PATCH` transitions are unchanged.
3. A tenant A token with tenant B's `record-id` on `GET`/`POST …/transitions`, comments and history → 404, with the same body as a missing id.
4. A `transition` rule naming another tenant's group → voided by `policycheck` (ADR-010-A6).
5. `GET …/transitions` and `POST` agree on every edge for a property-based set of rules and rows.
6. A workflow triggered by a `state` change starts for a requester's reopen through `POST …/transitions` (TA-C3).
7. A `read` rule with `where: state in [resolved]`: the `POST` response holds no field values (TA-C4).
8. A forced failure after the comment insert leaves neither the comment nor the state change.
9. Theme `PUT` by a non-admin → 403. Every S3 corpus item → 422, including a label of `<img src=x onerror=…>`, which renders literally. Every failing contrast pair → 422 `theme_contrast`. Tenant A's theme is never served to tenant B. The release gate re-checks stored themes.
10. Widget:
    - A `:root` token set by the host page changes the computed style.
    - `detail` never holds a token or field values.
    - Modified clicks do not fire `nava-open`.
    - Importing the module in Node does not throw.

## Spikes (at plan time, no CPU slot)

| Spike | Pass | If it fails |
|---|---|---|
| S1: React 19, Angular 19, Vue 3, Svelte 5 under `script-src 'self'`, plus the import under Next.js, Nuxt and Angular SSR | All render, pass `getToken`, receive events, and the import does not throw | Thin framework wrappers |
| S2: one token JSON → Tailwind v4 theme, CSS properties and widget fallbacks | One source, three outputs | Generate them separately from the JSON |
| S3: the grammar against a fixed injection corpus (incl. Security N3, TA-4 and label markup) | 0 accepted | Narrow the grammar |

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). A tenant brands the hosted portal with a validated setting, which is configuration and needs no code or redeploy, and embeds the requester flow in its own portal in any framework without writing it. No number is claimed: no M-X2 run covers embedding yet.
2. **Pain points:** avoids CP-FW-02 (limited portal customisation), because there is a theme setting, published `--nava-*` tokens and `::part()` names, and the SDK tier for full control. No new tier limit: the theme allow-list and the contrast check are the same for every tenant and return a typed 422 before any write (D11 limit test).
3. **Measured by:** spikes S1–S3 and the tests listed above (planned). M-X2 can add an embed step once the plan ships.
4. **Parity:** I1, I2 (the tenant comes only from the token, and another tenant's id returns 404), I5 (the `transition` op goes through the one `plan`/`policycheck`, ADR-010-A6), I6/I9 (transitions use the same pipeline), I7, I8. All are unchanged or strengthened.

## Options rejected

| Option | Why not |
|---|---|
| Iframe the console | Rejected in ADR-007: sign-in through third-party cookies breaks, it needs a postMessage token channel and per-tenant `frame-ancestors`, and the console has `frame-ancestors 'none'`. It is kept as the planned answer to RR1. |
| Mount our React app in the host (micro-frontend) | It couples tenants to our framework, build and CSP. CSS leaks both ways. |
| SDK only | Every tenant would rebuild the requester flow. Kept as the second tier. |
| Token exchange from the tenant's IdP | Excluded by ADR-007 and the CTO decision. |
| `who` on the state model (RFC rev 0) | A second authorisation document that skips `policycheck` and `plan` (Security B2). |
| `who` added on top of `write` | The requester still needs `write`, so the hole stays open (Security B1). |
| `who` also restricts `PATCH` | A deny rule, which ADR-010 does not have. The TA withdrew it in round 2. |
| One theme value per token | It cannot carry dark mode (TA-7). |
| `rgb()`/`hsl()`/`oklch()` and alpha in the theme | The contrast check could not compute the painted colour (gamut mapping, backdrop), and it adds `(` to the grammar (TA-C5, SEC-S4). |
| Free tenant CSS | CSP cannot police constructed sheets (T3). |
| Separate comments and history elements | The timeline, the status and focus must refresh together. Split elements push that syncing onto every tenant (UX U4). |

## Residuals

- **RR1** (`AR-TICK-792-01`, Medium): updated as above.
- **RR-A2-1** (`AR-TICK-1397-01`, Low): the theme value grammar is the only control against CSS injection in the hosted portal. `img-src`/`default-src` is a partial backstop. The trigger to revisit is any new allow-listed token type or any `(` in the grammar.
- **RR-A2-2** (Info): status has only two tones (open and closed), because tenant states have no category. Accepted for v2.
