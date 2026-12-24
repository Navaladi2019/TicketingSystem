---
type: adr-erratum
id: ADR-017-E3
title: "Erratum E3 to ADR-017: company sign-in asks for consent before it leaves our page, a typed address can lead to it, the email field stays when emailed codes are off, and every sign-in comes back to one of four fixed pages"
status: PROPOSED
date: 2026-12-24
issue: TICK-1636
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D10, D11 and API test scenarios; [[ADR-017-E1-product-review-fixes]] E1-8, E1-9, E1-10; RFC-039 §3"
source: "The UX Design Lead's questions Q1 and Q2 and gaps G1 to G3 on TICK-1635, 2026-12-24"
---

# ADR-017 erratum E3: the steps of company sign-in

**Status: PROPOSED** on 2026-12-24 by the Solution Architect. Waiting for the Technical Architect's critique.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

## In plain words

- **What changes:** when people sign in to an organisation's support page through their own company, there is now a rule for each step: when they agree to the consent text, how typing an email address takes them to their company's sign-in page, and where they land when they come back.
- **Why:** none of this is built yet. The screens are drawn, but the design left these steps open, so two teams could have built halves that don't fit. People can also sign in with a code we email them; where an organisation switches that off, people whose company has no button on the page had no way in.
- **What you'll see when it's done:** type an address at a connected company, tick the consent box if there is one, sign in on the company's page, and come back to your tickets. If you are refused, you see one message that never says why, with a way to start again. If your company's page is down, you are told that instead.
- **Codes used below:** D-numbers, RR-numbers and CI-X-numbers are those of [[ADR-017-outside-users]]; E1-*n* and E2-*n* are rules of [[ADR-017-E1-product-review-fixes]] and [[ADR-017-E2-cleanup-audit-admin]]; E3-*n* = this erratum's rules. *Tenant* = an organisation that uses our product. *Connection* = the link between one tenant's support page and one company's sign-in system; a `listed` one has a button on the page. *Customer company* = a tenant's record of one company it serves, with its email domains and connections. *Blocked* = on the list of email domains a tenant refuses. `sso_only` = the operator's "company sign-in only" switch on a connection. *Registration setting* = the tenant's choice of who may sign up: invited people only, anyone after approval, or anyone. `nava-portal` = our sign-in service. *Operator* = whoever runs the installation. *Method* = a way to sign in that the tenant switches on or off: emailed code, company sign-in or guest. *Consent text* = words a tenant can require people to accept; each has a version, and `external_consent` records who accepted which. *State row* = one row of `external_login_state`, our record of one sign-in in progress. *Bot puzzle* = a small calculation the browser does before we act on a typed address. *Challenge row* = our record of one request for an emailed code. *Pending* = waiting for an administrator's approval. *Origin* = the header in which a browser names the page that sent a request. S70 (built, not yet released), S71 and S72 = the stories for emailed codes, company sign-in and guests; P17-14 and P17-15 = S71's server and page tasks. Q1, Q2 and G1 to G3 = the UX Design Lead's questions on TICK-1635, which draws the screens.

## The rules

| # | Settles | Rule |
|---|---|---|
| **E3-1** | Consent (Q1) | **Asked before the redirect, on our own page, and only if the tenant has a consent text.** All three ways in (button, typed address, direct link) go through `GET /portal/sso/start`, which sends the browser to the consent page. Only a POST from that page continues. |
| **E3-2** | Typed address (G1) | **`POST /portal/code` answers 200 with the connection's id when the address's domain leads to a connection.** This is the one exception to "every address gets the same answer", already accepted as RR4. It depends on the domain only, never on the person. Every other address still gets the same 202. |
| **E3-3** | Emailed code off (Q2) | **The email field stays whenever emailed code or company sign-in is on.** `GET /portal/config` gains `company_sign_in`, the tenant's own setting. |
| **E3-4** | Coming back (G2, G3) | **Every start and callback ends at one of our own fixed addresses, or at the company's page.** All refusals share one address with no reason in it. |

```mermaid
sequenceDiagram
  participant B as Browser
  participant P as nava-portal
  participant I as Company sign-in
  B->>P: GET /portal/sso/start with the connection id
  alt the tenant has a consent text
    P-->>B: 302 to /portal/company/consent
    B->>P: POST /portal/sso/start with the accepted version
    P-->>B: 200 with the address of the company's page
  else no consent text
    P-->>B: 302 to the company's page
  end
  B->>I: signs in
  I-->>B: 302 to /portal/sso/callback
  B->>P: callback, same browser
  P->>I: exchange the code, check the ID token
  P-->>B: 302 to done, pending, failed or unreachable
```

### E3-1: start and consent

| Request | Result, in this order |
|---|---|
| `GET /portal/sso/start?connection=<id>` | **302** to `/portal/company/failed` if the connection can't be used (below); to `/portal/company/consent?connection=<id>` if the tenant has a consent text; to `/portal/company/unreachable?connection=<id>` if the company can't be reached; else to the company's page. |
| `POST /portal/sso/start` with `{"connection": "<id>", "consent_version": "<version>"}` | **403** `origin_not_allowed` without our exact `Origin`. **422** `consent_required` if the tenant has a consent text and the version is missing or old, whatever the connection. Else **200** `{"location": "<address>"}`: the same addresses as the GET, without the consent page. |

- **A connection can be used** if it exists in this tenant, it is enabled, the tenant's company sign-in method is on, and its customer company, if it has one, is enabled. Unknown, malformed, missing, disabled and another tenant's ids get the same answer. This replaces the 404 in E1-9, which would show a browser raw JSON.
- **"Can't be reached"** means that reading the company's published sign-in settings (its OpenID Connect discovery document) fails or takes over 5 seconds. A copy up to an hour old is used without asking again.
- **The consent page** gets the text and version from `GET /portal/config`. Opened when the tenant has no text, it goes straight on to `GET /portal/sso/start`.
- **A crafted link can't skip consent.** The GET reads only `connection`; any other parameter is ignored. The page never ticks the box from its address.
- **The POST returns JSON, not a redirect,** because some browsers apply our content policy's `form-action` to the redirect after a form post, which would block the company's page. The page then goes to `location`.
- **The state row is written only when we send the browser to the company.** It gains `consent_version` (text, null without a consent text) and lives 10 minutes, so reading the consent text costs no time. The browser is tied to it by S70's cookie `__Host-nava_portal_browser`; an existing value is kept, so an emailed code asked for earlier still works.
- **Consent is asked at every company sign-in,** as for emailed codes: before the redirect we don't know who the person is.

### E3-2: a typed address

`POST /portal/code` checks the address (422) and spends the bot puzzle (403) as today. Then one query, run for every address, looks for the connection:

- **200** `{"connection": "<id>"}` if company sign-in is on, the domain isn't blocked, and it belongs to an enabled customer company with an enabled connection. No mail, no challenge row, and nothing added to the tenant's daily count of codes. The page then opens `GET /portal/sso/start`.
- **202** `{}` otherwise, by the unchanged S70 path: it writes the challenge row and the daily count for every address, and mails nothing if emailed code is off. A disabled customer company or connection looks exactly like none.

What follows from it:

- **`sso_only` doesn't change this answer.** RFC-039 §4 already says a domain with a connection goes to that company. `sso_only` on also ends that domain's emailed-code sessions and refuses codes already sent; off, those sessions run until they expire.
- **One enabled connection per customer company.** Otherwise a domain could lead to two. `external_connection` gets a unique index on `(tenant_id, customer_id) WHERE enabled AND customer_id IS NOT NULL`; enabling a second is 409 `connection_already_enabled` on `/operator/external-connections`. A company with two sign-in systems is two records, each with its own domains.
- **A connection with no customer company** is reached by its button or a direct link, never by a typed address.

### E3-3: what the sign-in page shows

`company_sign_in` is `true` exactly when the tenant's company sign-in method is on. It never depends on whether a connection exists. `sign_in_buttons` holds enabled `listed` connections, and is empty when the method is off.

| Emailed code | Company sign-in | Page |
|---|---|---|
| on | on or off | Email field, "Send code", any buttons |
| off | on | Email field, "Continue", any buttons |
| off | off | No email field. "This page isn't available" |

S72 adds the guest entry to each row; with guests on, the last row shows only that.

**With emailed code off, an address with no connection still gets the 202 above.** The page knows codes are off, so instead of the code screen it says that this address can't be used to sign in here, and to check it or contact support. That is the same for every such address, so it says nothing about the person.

### E3-4: coming back

| Address on our page | When | Shows |
|---|---|---|
| `/portal/company/done` | Signed in; the session cookie is set | "Finishing", then My tickets. `getMe` 401: "Could not sign in" |
| `/portal/company/pending` | Pending; no cookie | "Waiting for approval", without "Your email address is confirmed" |
| `/portal/company/failed` | Every refusal, and a link whose connection can't be used | "Could not sign in", with "Start again", which opens Sign in |
| `/portal/company/unreachable?connection=<id>` | We couldn't reach the company's system | "Page unreachable"; "Try again" opens `GET /portal/sso/start` with that id |

`GET /portal/sso/callback` works in this order:

1. **Use up the state row** with one conditional update, committed before any call to the company: this state, this browser, not used, not expired. No row changed: **failed**. Another browser can't use it up.
2. **An `error` from the company**, cancelling included: **failed**.
3. **Exchange the code and check the ID token** (D11). No connection, a timeout, a 5xx or a private network address, which D11's check on outgoing calls refuses: **unreachable**. Anything else wrong: **failed**. Each call has 5 seconds, the request 10. No database transaction is open meanwhile.
4. **In one transaction, read the tenant's rules again,** under `externalaccess.LockShared` as emailed-code sign-in does. Refuse if the connection can't be used any more; the address's domain is blocked, or isn't one of the connection's customer company's domains; the person is disabled or retired; or **the tenant's current consent version isn't the accepted one**: **failed**. Otherwise write the person if new, `external_consent` if there is a consent text, and the session if they aren't pending.

- **"Refused, nothing written" in D11 and CI-X8** means no person, identity, consent or session. The state row stays used.
- **The reason for a failure is only in the log,** with the tenant and connection, as one of: `state`, `company_error`, `token`, `connection_off`, `domain`, `person`, `consent`, `unreachable`. Never the query string, a token, an email address, or the company's own error text.
- **The company must return by GET** (`response_mode=query`). A cross-site POST would arrive without our `Lax` cookie.
- **429, 500 and the 404 of a host with no support page stay plain JSON** on these two GETs. After a 429, reloading works, since nothing was used up.
- **E1-8's screen is the same but for one sentence:** we don't treat an address from a company's system as confirmed. So no approval mail goes to it; they sign in again to check.

## Screens this adds or drops (TICK-1635)

| Screen | Change |
|---|---|
| Company sign-in / Consent, and / Consent missing | **Add.** Text, box, "Continue". A changed text (422) reuses the second, as in S70 |
| Sign in / Emailed code off, without and with sign-in buttons | **Add.** Email field and "Continue" |
| Sign in / Address can't be used | **Add.** For the 202 when emailed code is off |
| Waiting for approval / After company sign-in | **Add.** Without "Your email address is confirmed"; no promise of an email |
| Sign in / Sign-in buttons only, and / One sign-in button only | **Drop.** The email field is always there when company sign-in is on |
| Sending you, Finishing, Could not sign in, Page unreachable, With one or several buttons | No change. An unknown or disabled direct link shows Could not sign in, which has a way back |

## Tests

All ship with S71: the server's in P17-14, the page's in P17-15.

| # | Test |
|---|---|
| CI-X24 (E3-1) | With a consent text: button, typed address and direct link all reach the consent page, and `GET` start with any extra parameter still does. `POST` with a wrong or missing `Origin`: 403; old or missing version: 422, the same for a real and an unknown connection; both write no state row. The text changes between start and callback: failed, no person, consent or session. Success writes one `external_consent` row with the accepted version. Without a consent text: straight to the company. |
| CI-X25 (E3-2) | Two addresses at a connected domain, one known and one not: identical 200, no mail, no challenge row. Method off, domain blocked, customer company or connection disabled, or connected only at another tenant: the same bytes as an address with no connection. A reused bot puzzle: 403. A second enabled connection for one customer company: 409, and the database refuses it too. |
| CI-X26 (E3-3) | `GET /portal/config` is byte-identical with and without an unlisted connection. Each row of E3-3's table in a browser. With emailed code off, known, unknown and blocked addresses with no connection get the same 202 and the same screen, and no mail. |
| CI-X27 (E3-4) | Each outcome redirects to its exact page. Unknown, malformed, missing, disabled and another tenant's connection: the same 302. The company times out or returns 5xx, at start and at callback: unreachable. No failure leaves its reason, a token or an email address in the response, nor the last two in the log. |
| CI-X8, extended | Every case it lists, plus cancelled, expired state and wrong browser, gives the same 302 to failed. The wrong browser's try leaves the state row usable by the right one. Two callbacks at once: one session. |
| CI-X12, extended | A private address at start and at callback: unreachable, and no connection is opened. |
| CI-X20, extended | Pending by company sign-in: `/portal/company/pending`, no cookie. |

**A replayed `POST /portal/sso/start` writes a second state row.** That is harmless: each row starts one sign-in at most and holds nothing about a person.

## Risks accepted

RR4 stands. Following the 200 also shows which sign-in system the company uses.

**RR13 (Low, owner Solution Architect):** someone at a connected domain who has no account in that company's system, such as an invited contractor, can't get a code. Sending one would reveal who is invited. The tenant can invite another address of theirs. Revisit at the first report.

**RR14 (Low, owner Technical Lead):** `GET /portal/sso/start` writes a row with no bot puzzle, because a direct link can't solve one. One network can leave about 84,000 rows (ADR-017's limit of 20 requests a second, for the 70 minutes until the hourly clean-up). Revisit if `external_login_state` passes 1 million rows.

## Rejected

| Option | Why |
|---|---|
| Ask for consent after coming back | We would hold a verified person who has agreed to nothing, and need a second half-signed-in state. |
| Put the accepted version in the start link | Anyone could send a link that agrees for you. |
| A tick box on the Sign in page | A direct link skips that page. |
| Answer 202 and email a link to the company's page | It hides RR4 but needs mail to work, and mail scanners open links. |
| Offer a code as well as the company's page | Two accounts for one person, never linked (D3); it also undoes "someone who leaves loses access". |
| With emailed code off, a direct link as the only way in | A tenant with no site of its own would have no way in at all. |
| Show the email field only if an unlisted connection exists | It would tell every visitor that one does. |
| A reason in the failed address | It would say which check refused someone. |

## Not settled here

**Who may sign in through a connection with no customer company** (a tenant's own system behind a button). ADR-017 tests an address against the customer company's domains, and such a connection has none. Either the connection itself admits people, or the registration setting decides. **P17-14 needs this answer before it is written.** One part is decided now, because the safe answer is clear: an address such a connection asserts never puts the person in a customer company and never uses up an invitation.

## Competitive Gate (ADR-008)

**Result:** N/A. E3 completes the steps of a sign-in that ADR-017 already decided, and adds no limit a tenant is sold. Parity: I1 to I9 unchanged.
