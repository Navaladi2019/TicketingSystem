---
type: rfc
id: RFC-033
title: "ADR-007-A2: embeddable requester widget v2, one published design-token set, tenant theme setting, API gaps"
status: Draft (rev 0)
date: 2026-12-09
author: Solution Architect
amends: ADR-007 (D7, D8, D9, "Out of scope for v1")
related: ADR-013 (console, `ui/tokens.css`, `forms-core/`), ADR-010 (access rules), ADR-001 I1–I9
origin: TICK-1367 thread (owner's question; CTO scope decision 2026-12-09)
---

# RFC-033: ADR-007-A2, requester widget v2

> **Invariants source.** The project description is empty. Checked against I1–I9 in ADR-001 §1 (I8 as amended by ADR-012 D12). **Numbering:** RFC-032 is the highest number in `docs/adr/`, so I assumed RFC-033.

## In plain words

- **What changes:** tenants can put the requester screens (raise a ticket, follow my tickets, read and add public comments, see the public history, attach files, reopen or cancel) inside their own portal. They drop in our web components and theme them, or build their own screens on `@nava/sdk` in any framework. Our hosted portal and our embeddable widget share one published set of design tokens. A tenant admin can also set a theme that our hosted portal uses.
- **Why:** the owner wants tenants free to choose their theme and their own frontend framework (TICK-1367). The CTO made the scope call: do it through ADR-007's web components and SDK, keep the hosted portal on the Milestone 1 critical path, and keep the console a first-party SPA (ADR-013).
- **What you'll see when it's done:** a tenant's portal page, written in Angular for example, shows `<nava-my-requests>` in the tenant's colours. A requester raises a ticket, follows it, comments, attaches a screenshot and reopens it, and never sees a work note or a masked field.
- **Codes used below:** D1–D10 are this RFC's proposed decisions. "Web component" = a custom HTML element with its own sealed styles (shadow DOM), usable from any framework. "Token" in §4 = a design token (a named colour or size), not an access token.

## 1. Decision (proposed)

| # | Decision |
|---|---|
| **D1** | **Delivery stays ADR-007.** Web components plus `@nava/sdk`. No iframe, no micro-frontend, no token exchange. Sign-in stays a top-level redirect through the brokered IdP (ADR-007 D1). The host supplies `getToken()`. All of this is unchanged. |
| **D2** | **Widget v2 elements**, in the same single-file ES module (CI-E13 still applies): `<nava-records>` (v1, unchanged), `<nava-my-requests entity>` (list scoped to the caller as requester), `<nava-request entity record-id>` (record view, public comments, public history, attachments, the requester's allowed actions), `<nava-raise entity>` (alias of `view="create"` with attachments). Events: v1's set plus `nava-commented`, `nava-transitioned` and `nava-attached`. |
| **D3** | **Server truth only (ADR-007 D8 kept).** The widget renders only keys the API returned. It never decides visibility, never asks for work notes and never computes which transitions are allowed. It asks the server (D7). |
| **D4** | **One published design-token set**, `@nava/tokens`: the `--nava-*` names from `ui/tokens.css` (ADR-013 D1), versioned with semver. The console, the hosted portal and the widget all consume it. The widget's 7 v1 properties become aliases for one major version, then are removed. The token list and the `::part()` names are a public contract: renaming one is a major version. |
| **D5** | **Tenant theme setting:** `GET/PUT /api/v1/tenant/settings/theme` (tenant admin, `If-Match`, audited). The body is a map from `--nava-*` token name to a value, checked against an allow-list of names and a strict value grammar (colour, length, font-family from a list). No free CSS, no URLs, no `url()`. The hosted portal applies it as a constructed style sheet (CSP `style-src 'self'` holds). The widget ignores it: the host page themes the widget itself. |
| **D6** | **Attachments (new API).** `POST /api/v1/records/{entity}/{id}/attachments` (multipart or two-step upload, `Idempotency-Key`), `GET …/attachments`, `GET …/attachments/{aid}` (download). Visibility follows comments: `public` needs `read`, `internal` needs `internal`. A size cap, a content-type allow-list, and malware scanning as an activity are part of this design. Storage goes through a core-owned port (README design rules). This is the largest gap. It may be split into its own ADR if critique says so. |
| **D7** | **Requester actions (new access concept).** Today a transition is only `{from, to}`, and changing `state` needs the ACL `write` op. A requester given `write` to reopen could take *any* published transition (resolve, for example) and write any field that has no write mask. Proposal: a transition gains an optional `who` (an ADR-010 subject or a relative subject such as `requester`). The pipeline checks it at the same point as `illegal_transition`. `GET /api/v1/records/{entity}/{id}/transitions` lists the transitions the caller may take on that record (no rule text). Needs Technical Architect and Security sign-off as an ADR-010 touch. |
| **D8** | **"Mine" needs no new API.** `GET /me` → `user_id`, then `GET /records/{entity}?filter[requester]=<user_id>` (`requester` is a fixed column; fixed-column filters are allowed; the ACL still scopes the rows). Optional sugar `filter[requester]=me` is deferred. |
| **D9** | **Contract and versioning.** Stable surfaces are the public API (ADR-007 D11), the element names, attributes, events and `detail` shapes, `@nava/tokens` names, and `::part()` names. The served path `/embed/v2/` sits next to `/embed/v1/`. v1 stays served for one major version. |
| **D10** | **Sequencing.** The hosted portal (Epic 26) does not wait. The widget v2 plan is placed by the Technical Lead after ADR-007-A2 is accepted. D4 (tokens) should land before or with the portal so neither redoes styling. D6 and D7 are API work the hosted portal needs too, so they are not widget-only cost. |

## 2. API gap list (checked against `api/openapi.yaml` on `main` at 3bde294a1)

| Need | Today | Gap? |
|---|---|---|
| "My requests" | `listRecords` filters on fixed columns; `requester` is fixed; `GET /me` gives `user_id` | **No gap** (D8) |
| Read and add public comments | `addRecordComment` (`visibility: public` needs `read`), `listRecordComments` hides work notes from callers without `internal` | **No gap** |
| Public history | `getRecordHistory`: `read` required, masked fields absent, work-note entries selected only for callers with `internal` (`internal/audit/read/read.go`) | **No gap**. CI should prove the work-note case through the widget. |
| Attachments | No route | **Gap → D6** |
| Reopen / cancel | `patchRecord` with `state`; transitions are `{from,to}` only; ops are `read`, `write`, `internal` | **Gap → D7**: no per-transition authorisation, and no "which transitions may I take" read |
| What may I do here | `GET /entity-types/{key}/capabilities` (ADR-013 D5) is not yet in `main` | Dependency on the ADR-013 plan, not a new gap |
| Display names | `GET /principals` and `Me.display_name` (ADR-013 D8) are not yet in `main` | Dependency on the ADR-013 plan |
| Tenant theme | Only `/tenant/settings/time-zone` exists (settings route pattern from ADR-013-E1) | **Gap → D5** |

## 3. Options considered (why the alternatives lost)

| Option | Theme | Framework | Why not |
|---|---|---|---|
| Iframe the console | URL or config only | n/a | Rejected in ADR-007: third-party-cookie sign-in breaks, needs a postMessage token channel and per-tenant `frame-ancestors` served before the tenant is known; console has `frame-ancestors 'none'` (ADR-013 D4). |
| Micro-frontend (mount our React app) | CSS leaks both ways | Host must match React 19 and our build | Couples every tenant to our stack and their CSP to ours. |
| **Web components + SDK (chosen)** | `--nava-*` + `::part()` | Any (React 19, Angular, Vue, Svelte, plain HTML) | n/a |
| SDK only (no widget v2) | Total | Total | Every tenant rebuilds the requester flow. Kept as the second tier, not the only one. |
| Token exchange from the tenant's IdP | n/a | n/a | Excluded by the CTO decision and ADR-007 (a second way to mint user tokens). |

## 4. Security and isolation (for the Security & Multi-Tenancy Reviewer)

- **Token in a third-party origin:** unchanged from ADR-007. Public client with PKCE, top-level redirect, `nava-api` audience, 5-minute access token held by the host page (residual RR1). CORS echoes only after auth with `allowed_origins` per `(tenant, client)` (D2/D3); `client_not_enabled` and `origin_not_allowed` are both 403.
- **Masks stay server-side (I5):** every widget v2 element reads through routes that already apply masks. A tenant's own SDK frontend receives exactly what the console would.
- **Tenant comes only from the token (I2):** no element attribute names a tenant. `entity` and `record-id` are looked up under RLS (I1); another tenant's id is a 404.
- **New attack surface:** D5 theme values (CSS injection: hence the allow-list grammar, no `url()`); D6 uploads (size, type, scanning, `Content-Disposition: attachment`, no inline rendering of HTML or SVG); D7 `who` (must compile into the same authz layer, I5, with no second evaluator).
- **Audit:** comments, attachments and transitions through a host app carry `via_client_id` (ADR-007 D5).

## 5. Invariants check

| | Effect |
|---|---|
| I1, I2, I3 | Unchanged. New tables (`attachments`, `tenant_theme`) are tenant tables with `ENABLE`+`FORCE` RLS and `tenant_id` leading keys. |
| I4 | Attachments and transitions go through the write pipeline; theme `PUT` uses `If-Match`. |
| I5 | D7 adds a subject check on transitions inside the authz layer. No client-side visibility. |
| I6, I9 | Attachment scanning runs as an activity started through the outbox. |
| I7 | Every new write takes `Idempotency-Key`. |
| I8 | Tenant theme and `who` are configuration; no DDL. |

## 6. Spikes (no CPU slot needed)

| Spike | Question | Pass | If it fails |
|---|---|---|---|
| S1 | Do custom elements with object properties and composed events work in React 19, Angular 19, Vue 3, Svelte 5 under `script-src 'self'`? | All four render, pass `getToken`, receive events | Ship thin framework wrappers |
| S2 | Can `@nava/tokens` be consumed by both Tailwind v4 (console) and `adoptedStyleSheets` (widget) from one source? | One source file, both builds | Generate two outputs from one JSON |
| S3 | Does the D5 value grammar reject every CSS-injection case in a fixed corpus? | 0 accepted | Narrow the grammar |

## 7. Open questions for critique

1. **Technical Architect:** should D6 (attachments) be its own ADR given storage, scanning and quotas? My lean: yes, with A2 depending on it.
2. **Security:** is `who` on a transition, with a relative subject `requester`, acceptable inside ADR-010's compiled model, or does it need an ADR-010 amendment of its own?
3. **UX Design Lead:** are D2's element boundaries right for tenant pages (one `<nava-request>` vs separate comments/history elements)?
4. **All:** is keeping v1's 7 widget properties as aliases for one major version enough?

## 8. Out of scope

Fulfiller or admin screens in the widget; iframe; token exchange; real-time push; tenant-supplied CSS files or fonts by URL; SDK languages other than TypeScript (ADR-007 D12 trigger unchanged).
