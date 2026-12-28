---
type: adr-erratum
id: ADR-017-E3
title: "Erratum E3 to ADR-017: company sign-in asks for consent before it leaves our page, a typed address can lead to it, the email field stays when emailed codes are off, and every sign-in comes back to one of four fixed pages; each connection gets its own return address, and switching one off ends its sessions"
status: ACCEPTED
date: 2026-12-24
issue: TICK-1636
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D5, D10, D11 and API test scenarios; [[ADR-017-E1-product-review-fixes]] E1-8, E1-9, E1-10; RFC-039 §3"
source: "The UX Design Lead's questions Q1 and Q2 and gaps G1 to G3 on TICK-1635, 2026-12-24"
---

# ADR-017 erratum E3: the steps of company sign-in

**Status: ACCEPTED** on 2026-12-24 by the Solution Architect. The Technical Architect found nothing blocking. The Security & Multi-Tenancy Reviewer found one isolation gap and two smaller ones, and approved once E3-5 to E3-8 closed them. No dissent.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

> **Corrected by [[ADR-017-E5-current-mail-domain]]** (ACCEPTED 2026-12-27): E3-4 step 4, which now also saves a known person's address, and E3-8, when a changed connection is checked for a shared issuer.

> **Amended by [[ADR-007-A4-customer-approves-sign-in-addresses]]** (PROPOSED 2026-12-28, not in force yet): E3-1 and E3-6 (an unapproved connection can't be used), and E3-8 (administrators see the issuer; `sso_only` and `admits_new_people` need an approval).

## In plain words

- **What changes:** when people sign in to an organisation's support page through their own company, there is now a rule for each step: when they agree to the consent text, how typing an email address takes them to their company's sign-in page, and where they land when they come back. A flaw in the earlier design is also closed: one connected company could have signed in as another company's employee.
- **Why:** company sign-in isn't built yet. The screens are drawn, but the design left these steps open, so two teams could have built halves that don't fit. People will also be able to sign in with a code we email them; where an organisation switches that off, people whose company has no button on the page had no way in.
- **What you'll see when it's done:** type an address at a connected company, tick the consent box if there is one, sign in on the company's page, and come back to your tickets. If you come back refused, you see one message that never says why, with a way to start again. If your company's page is down, you are told that instead.
- **Codes used below:** D-numbers, RR-numbers and CI-X-numbers are those of [[ADR-017-outside-users]]; E1-*n* and E2-*n* are rules of [[ADR-017-E1-product-review-fixes]] and [[ADR-017-E2-cleanup-audit-admin]]; E3-*n* = this erratum's rules. *Tenant* = an organisation that uses our product. *Connection* = the link between one tenant's support page and one company's sign-in system; a `listed` one has a button on the page. *Customer company* = a tenant's record of one company it serves, with its email domains and connections. *Blocked* = on the list of email domains a tenant refuses. `sso_only` = the operator's "company sign-in only" switch on a connection. *Registration setting* = the tenant's choice of who may sign up: invited people only, anyone after approval, or anyone. `nava-portal` = our sign-in service. `nava-core` = our existing API, and `nava_app` = its database role. *Issuer* = the address that names a company's sign-in system; a *shared* one serves many organisations, as Google's does. `getMe` = the call that tells the page who is signed in. *Retired* = an account closed for good. *Operator* = whoever runs the installation. *Method* = a way to sign in that the tenant switches on or off: emailed code, company sign-in or guest. *Consent text* = words a tenant can require people to accept; each has a version, and `external_consent` records who accepted which. *State row* = one row of `external_login_state`, our record of one sign-in in progress. *Bot puzzle* = a small calculation the browser does before we act on a typed address. *Challenge row* = our record of one request for an emailed code. *Pending* = waiting for an administrator's approval. *Origin* = the header in which a browser names the page that sent a request. S70 (built, not yet released), S71 and S72 = the stories for emailed codes, company sign-in and guests; P17-14 and P17-15 = S71's server and page tasks. S74 = the administrator's screen. Q1, Q2 and G1 to G3 = the UX Design Lead's questions on TICK-1635, which draws the screens.

## The rules

| # | Settles | Rule |
|---|---|---|
| **E3-1** | Consent (Q1) | **Asked before the redirect, on our own page, and only if the tenant has a consent text.** All three ways in (button, typed address, direct link) go through `GET /portal/sso/start`, which sends the browser to the consent page. Only a POST from that page continues. |
| **E3-2** | Typed address (G1) | **`POST /portal/code` answers 200 with the connection's id when the address's domain leads to a connection.** This is the one exception to "every address gets the same answer", already accepted as RR4. It depends on the domain only, never on the person. Every other address still gets the same 202. |
| **E3-3** | Emailed code off (Q2) | **The email field stays whenever emailed code or company sign-in is on.** `GET /portal/config` gains `company_sign_in`, the tenant's own setting. |
| **E3-4** | Coming back (G2, G3) | **Every start and callback ends at one of our own fixed addresses, or at the company's page.** All refusals share one address with no reason in it. |
| **E3-5** | Security review, D11 | **Each connection has its own return address,** `/portal/sso/callback/<connection id>`. One shared address would let one connected company sign in as another's employee. |
| **E3-6** | Security review, D5 | **Switching a connection off, or making it company sign-in only, ends the sessions it affects** on their next request. |
| **E3-7** | Both reviews | **A slow company can't hold up anyone else.** No database transaction is open during a call to a company, and calls are shared. |
| **E3-8** | Open question, security review | **A tenant's own button states whether it lets new people in.** The operator must answer when adding it. For a customer company that uses Google, Google must also say that the company manages the account. |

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
  I-->>B: 302 to this connection's own callback address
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
- **"Can't be reached"** means that reading the company's published sign-in settings (its OpenID Connect discovery document) fails, takes over 5 seconds, or gives settings we refuse: the document's `issuer` must equal the connection's exactly, and every address in it must be absolute `https`. E3-7 says how often we ask.
- **The consent page** gets the text and version from `GET /portal/config`. Opened when the tenant has no text, it goes straight on to `GET /portal/sso/start`.
- **A crafted link can't skip consent.** The GET reads only `connection`; any other parameter is ignored. The page never ticks the box from its address.
- **The POST returns JSON, not a redirect,** because some browsers apply our content policy's `form-action` to the redirect after a form post, which would block the company's page. The page then goes to `location`.
- **The state row is written only when we send the browser to the company.** It gains `consent_version` (text, null without a consent text) and lives 10 minutes, so reading the consent text costs no time. The browser is tied to it by S70's cookie `__Host-nava_portal_browser`, which sets `SameSite=Lax` explicitly; an existing value is kept, so an emailed code asked for earlier still works.
- **Consent is asked at every company sign-in,** as for emailed codes: before the redirect we don't know who the person is.

### E3-2: a typed address

`POST /portal/code` checks the address (422) and spends the bot puzzle (403) as today. Then one query, run for every address, looks for the connection:

- **200** `{"connection": "<id>"}` if company sign-in is on, the domain isn't blocked, and it belongs to an enabled customer company with an enabled connection. No mail, no challenge row, and nothing added to the tenant's daily count of codes. The page then opens `GET /portal/sso/start`.
- **202** `{}` otherwise, by the unchanged S70 path: it writes the challenge row and the daily count for every address, and mails nothing if emailed code is off or `sso_only` forbids it. A disabled customer company or connection looks exactly like none.

What follows from it:

- **`sso_only` doesn't change this answer.** RFC-039 §4 already says a domain with a connection goes to that company. `sso_only` on also ends that domain's emailed-code sessions (E3-6) and refuses codes already sent; off, those sessions run until they expire.
- **While a domain's customer company has an enabled `sso_only` connection, no emailed code works for it,** even if the tenant switches company sign-in off. Asking still gets the 202 but no mail, and a code already sent gets the usual 401 `code_refused`. Those people then can't sign in until the tenant switches it on again or the operator changes the connection. The other choice would let someone who left the company back in.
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

`GET /portal/sso/callback/{connection_id}` works in this order:

1. **Use up the state row** with one conditional update, committed before any call to the company: this state, this browser, **the connection in the path**, not used, not expired. No row changed: **failed**, with no call to any company. Another browser or another connection's address can't use it up.
2. **An `error` from the company**, cancelling included, or an `iss` parameter that isn't the connection's issuer: **failed**. Many systems don't send `iss`, so it is only a second check.
3. **Exchange the code and check the ID token** (D11). No connection, a timeout, a 5xx or a private network address, which D11's check on outgoing calls refuses: **unreachable**. Anything else wrong: **failed**. Each call has 5 seconds, the request 10; past either, **unreachable**. An ID token signed with a key we don't have makes us fetch the company's keys again, at most once per 30 seconds per connection (D11); still unknown: **failed**.
4. **In one transaction, read the tenant's rules again,** under `externalaccess.LockShared` as emailed-code sign-in does. Refuse if the connection can't be used any more; the address's domain is blocked; the address isn't in one of the customer company's domains (E3-8 replaces this check if there is no customer company, and adds one for a shared issuer); the person is disabled or retired; or **the tenant's current consent version isn't the accepted one**: **failed**. If the tenant has removed its text meanwhile, the sign-in goes on and no consent is written. Otherwise write the person if new, `external_consent` if there is a consent text, and the session if they aren't pending. A person's customer company always comes from the connection, never from an invitation to the same address.

- **"Refused, nothing written" in D11 and CI-X8** means no person, identity, consent or session. The state row stays used.
- **The reason for a failure is only in the log,** with the tenant and connection, as one of: `state`, `company_error`, `token`, `connection_off`, `domain`, `person`, `consent`, `unreachable`. Never the query string, a token, an email address, or the company's own error text.
- **The company must return by GET** (we send `response_mode=query` in every request). A cross-site POST would arrive without our `Lax` cookie.
- **429, 500 and the 404 of a host with no support page stay plain JSON** on these two GETs. After a 429, reloading works, since nothing was used up.
- **E1-8's screen is the same but for one sentence:** we don't treat an address from a company's system as confirmed. So no approval mail goes to it; they sign in again to check.

### E3-5: one return address per connection

**The attack this stops** (the "mix-up" of RFC 9700 §4.4). Mallory runs company A's sign-in system; Bob works at company B; both are connected to one tenant. Mallory starts a sign-in for B. Bob is lured into starting one for A, and A's system passes him on to B's real page with values from Mallory's sign-in. With one shared return address, we would take B's code for Bob to be A's and send it to A. Mallory could then finish their own sign-in with it, as Bob.

- We send `https://<support address>/portal/sso/callback/<connection id>` as `redirect_uri`, at start and in the code exchange. The company registers exactly that.
- In the attack, B returns Bob to B's address, but his state row says A. Step 1 changes no row, so the code goes nowhere.
- The operator's answer when adding a connection includes this address, to give to the company.

### E3-6: switching a connection off

`nava-core`'s session check (D5) also refuses, with its usual 401:

- a company sign-in session whose connection isn't enabled;
- an emailed-code session whose email domain belongs to a customer company with an enabled `sso_only` connection.

As built in S70, it already refuses when the method or the customer company is switched off.

`nava_app` may read `external_connection` for this, but not its issuer, client id or secret reference. **The operator's routes that add or change a connection take `externalaccess.Lock`,** the exclusive form of the lock in callback step 4. A sign-in that the change rules out therefore either sees it and is refused, or finishes before it, and its session fails on the next request.

### E3-7: calls to a company

- **No database transaction or connection is held during any outgoing call,** at both start requests and at the callback. `nava-portal` has 5 database connections for all tenants, so five slow starts would otherwise stop everyone.
- **One settings fetch at a time per connection;** others wait for it, for up to 5 seconds. One visitor leaving doesn't cancel it.
- **A good copy lasts an hour, a failure 30 seconds.** Starts within those 30 seconds go straight to **unreachable**. Both are kept by tenant, connection and issuer.

### E3-8: who a connection lets in

**A connection with no customer company**

This is a tenant's own sign-in system behind a button. `external_connection` gains `admits_new_people` (boolean, no default). The operator must set it when there is no customer company, and may not when there is one: 422 either way, and the database checks it too. Changes are audited, as the whole table is (E2-2).

| `admits_new_people` | Someone new |
|---|---|
| yes | Let in at once, even if the tenant is invite-only |
| no | The registration setting decides. Anyone: let in. After approval: pending. Invited people only: **failed**, even for someone who was invited, because this address doesn't prove who they are |

- **"Yes" is refused for an issuer shared by many organisations,** with 422 `shared_issuer`: it would let in anyone with an account there. The list is one shared code package, starting with Google and Microsoft's personal accounts. The operator's routes check it when a connection is added and whenever its issuer changes. Microsoft's `common` and `organizations` addresses can't be used at all, because their `issuer` doesn't match exactly.
- **An address from such a connection never puts someone in a customer company and never uses up an invitation.** Blocked domains and disabled people are still refused.
- **The tenant's administrator can see the choice,** because it overrides their setting: `GET /api/v1/external-connections` lists each connection's id, label, customer company, `listed`, `enabled`, `sso_only` and `admits_new_people`. 200; 403 for anyone else. It isn't open to outside users, so E1-6's list stays as it is. The API ships in S71, its screen in S74.

**A customer company's connection through a shared issuer**

- **Allowed only if we know which claim in the issuer's ID token names the organisation that manages the account.** For Google that is `hd`: it must be present and be one of the customer company's domains, besides the check on the address's own domain. Otherwise: **failed** (`domain`). `nava-portal` checks this in callback step 4, from the same package.
- **Any other issuer on the list,** Microsoft's personal accounts included, is refused with 422 `shared_issuer`.
- **Why the address isn't enough:** someone can make a personal Google account with their work address and keep it after they leave. Google says `email_verified` can stay true then too.
- **Unverified:** Google doesn't say what `hd` holds for an organisation's second domain. If it is the main domain, the tenant adds that one to the customer company too. Until then those people are refused, never wrongly let in.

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

All ship with S71: the server's in P17-14, the page's in P17-15. P17-15 runs the whole path in Chromium, Firefox and WebKit.

| # | Test |
|---|---|
| CI-X24 (E3-1) | With a consent text: button, typed address and direct link all reach the consent page, and `GET` start with any extra parameter still does. `POST` with a wrong or missing `Origin`: 403; old or missing version: 422, the same for a real and an unknown connection; both write no state row. The text changes between start and callback: failed, no person, consent or session. Success writes one `external_consent` row with the accepted version. The text is removed between start and callback: signed in, no consent row. Without a consent text: straight to the company. |
| CI-X25 (E3-2) | Two addresses at a connected domain, one known and one not: identical 200, no mail, no challenge row. A domain with `sso_only` on and the method off: 202, no mail, and an earlier code gets 401. Method off, domain blocked, customer company or connection disabled, or connected only at another tenant: the same bytes as an address with no connection. A reused bot puzzle: 403. A second enabled connection for one customer company: 409, and the database refuses it too. |
| CI-X26 (E3-3) | `GET /portal/config` is byte-identical with and without an unlisted connection. Each row of E3-3's table in a browser. With emailed code off, known, unknown and blocked addresses with no connection get the same 202 and the same screen, and no mail. |
| CI-X27 (E3-4) | Each outcome redirects to its exact page. Unknown, malformed, missing, disabled and another tenant's connection: the same 302. The company times out or returns 5xx, at start and at callback: unreachable. Ten starts against a stalled company make one call, and another tenant's `GET /portal/config` still answers. A second start within 30 seconds of a failure makes none. A settings document with another `issuer` or an `http` address: unreachable. No failure leaves its reason, a token or an email address in the response, nor the last two in the log. |
| CI-X28 (E3-8) | Each row of E3-8's table, with each registration setting. Field missing, or set beside a customer company: 422, nothing written. "Yes" with a shared issuer: 422. An address that matches an invitation or a customer company's domain: no customer company, invitation unused. A Google-like issuer for a customer company, with an accepted address: `hd` missing, or another organisation's: failed, nothing written; the right `hd`: signed in. Another shared issuer: 422. The administrator's list: no issuer, client id or secret; 403 for others; never another tenant's connection. |
| CI-X8, extended | Every case it lists, plus cancelled, expired state and wrong browser, gives the same 302 to failed. The wrong browser's try leaves the state row usable by the right one. Two callbacks at once: one session. **The mix-up of E3-5, with two fake companies at one tenant:** failed, A's token address gets no request, no session, and Bob's state row is unused. A wrong `iss`: failed. A key changed since our last fetch: signed in after one new fetch. |
| CI-X9, extended | Disable the connection during a live company session, or during a callback: no working session is left; the next request gets 401. Turn on `sso_only` during a live emailed-code session at that company's domain, or during `POST /portal/code/verify`: the same. Turn on `sso_only` during a live company session or a callback: the person is signed in and stays so. `nava_app` can't read a connection's secret reference. (Corrected 2026-12-26, TICK-1640: this read as if `sso_only` also ended company sign-ins. E3-6 ends only emailed-code sessions, and the code was built to that rule.) |
| CI-X12, extended | A private address, a host name that resolves to one, and a 302 to one from the settings address, at start and at callback: unreachable, and no connection is opened. |
| CI-X20, extended | Pending by company sign-in: `/portal/company/pending`, no cookie. |

**A replayed `POST /portal/sso/start` writes a second state row.** That is harmless: each row starts one sign-in at most and holds nothing about a person.

## Risks accepted

RR4 stands. Following the 200 also shows which sign-in system the company uses.

**RR13 (Low, owner Solution Architect):** someone at a connected domain who has no account in that company's system, such as an invited contractor, can't get a code. Sending one would reveal who is invited. The tenant can invite another address of theirs. Revisit at the first report.

**RR14 (Low, owner Technical Lead):** `GET /portal/sso/start` writes a row with no bot puzzle, because a direct link can't solve one. One network can leave about 84,000 rows (ADR-017's limit of 20 requests a second, for the 70 minutes until the hourly clean-up). Revisit if `external_login_state` passes 1 million rows.

**RR15 (Low, owner Solution Architect):** the list of shared issuers can't be complete, so an operator could still say "yes" for one we don't know. Those people would see only their own tickets. Revisit when one is reported.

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
| One return address, with the `iss` parameter as the only check | Many systems don't send `iss`, so the mix-up would still work. |
| Every connection with no customer company lets people in | A button for Google would open an invite-only tenant to anyone. |
| Trust the address, or `email_verified`, from Google | A personal account with a work address would outlive the job. |
| A reason in the failed address | It would say which check refused someone. |

## Competitive Gate (ADR-008)

**Result:** N/A. E3 completes the steps of a sign-in that ADR-017 already decided, and adds no limit a tenant is sold. Parity: I1 to I9 unchanged.
