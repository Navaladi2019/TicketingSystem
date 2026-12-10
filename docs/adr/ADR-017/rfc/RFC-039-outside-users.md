# RFC-039: Outside users raise and follow tickets, configurable per tenant

> **Renumbered on 2026-12-10** from RFC-038/ADR-016 to RFC-039/ADR-017: TICK-1479 had taken those numbers first. Comments on TICK-176 use the old numbers.

**Status: Approved, rev 1, final** (2026-12-10). Technical Architect, Security and Postgres approved in round 2. The six sentences they asked for are in ADR-017. Product input: TICK-1484.
**Invariants source.** The project description is empty, so the invariant check against the project is **incomplete**. Checked against ADR-001 §1, I1 to I9.
**Business choices assumed:** vknavaladi has not answered yet. This draft assumes the Product Manager's recommendation on all five (§10).

## In plain words

- **What changes:** customers, partners, citizens and one-time guests can raise a ticket and follow it on the tenant's own support page, without being in the tenant's staff sign-in.
- **Why:** today only people in the tenant's one company sign-in system can get in.
- **What you'll see when it's done:** a tenant admin turns outside access on. A customer opens the tenant's page, proves who they are (an emailed code, or their own company's sign-in), raises a ticket at once and sees only their own tickets. Someone with no email gets a ticket number and a secret code.
- **Codes used below:** *Staff* = people who sign in through Keycloak today. *Outside user* = everyone else. *Principal* = our row for a person. *IdP* = a company's sign-in system. I1 to I9 = the rules in ADR-001; D26 = its sign-in design. S1 to S20 = the scenarios in TICK-176; M1 to M5 = the Product Manager's extra ones.

## 1. Summary

1. **Outside users do not go into Keycloak.** A new small service, `nava-portal`, proves who they are and starts a session. Staff sign-in (D26) is unchanged.
2. **An outside identity belongs to one tenant.** The same email at two tenants is two unrelated identities. "Email already in use" cannot occur, and nothing done at one tenant affects another.
3. **They are principals of a new kind, `external`, created the moment they prove themselves.** Nobody waits for the five-minute group sync.
4. **One access-rules layer, with a floor.** For an outside user, every access policy is also limited to "I raised it". Without this floor, a policy already published for staff, such as "everyone may read resolved tickets", would open to the public.
5. **Main cost:** we write and own emailed codes, sessions and the OIDC sign-in steps. Keycloak 26.8.1 has no emailed-code sign-in, so we would own that code in any design.
6. **New for operations:** an outgoing mail relay (we send no email today), a wildcard web address with its certificate, and a proxy that routes it.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **`principals.kind = 'external'`.** These rows have `keycloak_user_id NULL`; `CHECK ((kind = 'external') = (keycloak_user_id IS NULL))`. Their group list is always empty. `kind` is read wherever a caller is built, including `authz.PrincipalOf` (access explainer, workflow policy steps) and `authz/under.go:221`, and carried on `identity.Principal`. **An unset kind is refused.** | Staff lookup is by Keycloak id, so a staff token can never reach an external row, or the reverse. No groups means no admin, auditor or service-desk rights. A code path we forget fails closed. |
| **D2** | **Group sync cannot see `external` rows, by row-level security.** `nava_groupsync` gets its own SELECT, INSERT and UPDATE policies with `kind <> 'external'`. Deployed **before** the first external row can exist. | Today one such row breaks the tenant's whole sync (a NULL Keycloak id cannot be read), so **staff leavers would keep access**; without that error, it would disable every outside user (`internal/groupsync/apply.go:406`, `:490-501`). |
| **D3** | **`external_identity`** holds how a person proves themselves: `UNIQUE NULLS NOT DISTINCT (tenant_id, method, connection_id, subject)`. Method `email`: subject is the verified address. Method `oidc`: subject is the IdP's `sub`, byte-exact, under one connection. Method `guest`: the access code's HMAC. Its principal must be external: `principal_kind` is fixed to `'external'` by a CHECK, with an FK `(tenant_id, principal_id, principal_kind)` to `principals_tenant_id_kind_key`. **Never linked or merged by email.** | Account takeover and pre-hijack in both directions; a portal identity pointing at a staff member. |
| **D4** | **`nava-portal`**, a separate process with its own database role, runs the steps before a session: read the public settings, send and check a code, OIDC start and callback, guest start and lookup. It has **no grant on `records`, comments or audit**. Everything after sign-in is ordinary `/api/v1` on `nava-core`. | The public, unauthenticated code cannot read tickets. There is one write pipeline (I4). |
| **D5** | **Sessions are stored, and cheap to refuse.** The cookie is `<tenant_id>.<256-bit secret>.<HMAC>`; we store the SHA-256 of the secret. `nava-core`, in order: (1) per-address ceiling; (2) check the HMAC, with no database; (3) in-memory limit per cookie; (4) open a transaction under the *candidate* tenant (the ADR-011 D6 term) and find the hash under row-level security; no row is 401. The row, not the string, is the tenant source (I2). Every request rechecks: tenant active, outside access on, method on, customer enabled, **identity `active`**, principal enabled and `external`, session not expired. The HMAC only sheds load: its leak costs a flood, not access. | Disabling a person, customer, method or tenant takes effect on the next request. Someone awaiting approval gets no session. Made-up cookies never reach the database, so they cannot slow staff. |
| **D6** | **Each tenant has its own web address**, `<slug>.<portal domain>`. Our proxy routes `/portal` there to `nava-portal` and everything else to `nava-core`. The session is a `__Host-` cookie (HttpOnly, Secure, SameSite=Lax). **The defence against a sibling tenant is an exact `Origin`**, required on every `/portal` POST and every `/api/v1` write; missing is 403. (Browsers count all tenant addresses as one site, so SameSite does not separate them.) The cookie works only on portal addresses, staff tokens never do, and a request with both is refused. | Two tenants in two tabs; cross-site forgery. |
| **D7** | **`portal_address(host → tenant_id)`** is written by the platform and never reassigned (tombstones, as ADR-011 D4). It selects a tenant **only** for the D4 steps. Security's four conditions: (1) on `nava-core` the address can only refuse, never choose: an ordinary tenant policy lets `nava_app` compare it with the session's tenant; (2) the host comes from our own proxy, matched exactly, with `X-Forwarded-Host` ignored, and unknown, retired, suspended and switched-off addresses give one answer; (3) every pre-session row is read under the address's tenant; (4) the one new allow-listed policy, `portal_address_lookup FOR SELECT TO nava_portal`, is pinned in `AllowList()` with column grants on `host` and `tenant_id` only, and the CTO signs it off. | I2. Anyone may knock on any tenant's public door; it gives nothing until they prove something. |
| **D8** | **The floor.** For an external caller, `plan()` limits every policy to `requester_id = me`, **before** `AllRows` is set, so SQL, Go and list counts all follow. The list query renders one branch: `requester_id = me AND (P1 OR P2 …)`. `internal` is never granted. An external caller cannot be assigned a ticket. Sharing joins the floor in phase 2. | A staff-era policy opening to the public; a count that includes other people's tickets; the slow OR form (38–166 ms against 2–4 ms). I5. |
| **D9** | **Two refuse-only gates.** (a) An external caller reaches only API operations marked `x-nava-external: true`; all others are 403. (b) The tenant lists, separately, the fields outside users may **see** and may **write**; every other field is hidden and refused, inside the existing mask check (`authz.Readable`, `Writable`), so reads, filters, sorting and writes all follow. `assignment_group` and assignee are always removed. On create, `requester_id` is always the caller; they never change requester, assignee or group. Staff authors appear as the tenant's support name, with no id. | New operations and fields stay private by default; no guessing a hidden field by filtering on it; no staff list. |
| **D10** | **Emailed code:** 8 letters and digits (40 bits), 10 minutes, 5 tries counted by one atomic update, stored as an HMAC, usable only in the browser that asked. A challenge row is made for refused addresses too, so the verify step gives nothing away. The reply is always "If this address can use this portal, we sent a code". | No hint about who is a customer. No link for mail scanners to open. |
| **D11** | **Customer company sign-in:** OIDC only, code flow with PKCE, in one new adapter package on the pinned `lestrrat-go/jwx/v3` (`go-oidc` is forbidden, `docs/pins.md`). The sign-in state is a **single-use row in the tenant**, bound to the connection and the browser; it and the identity reference the connection by `(tenant_id, connection_id)`. We check `nonce`, `iss`, `aud`, `exp` and a fixed algorithm list. Keys are fetched during sign-in; an unknown key id forces at most one refetch per 30 seconds per connection. Outgoing calls use the existing guard (`internal/platform/telemetry/egress.go`), which checks the address when we connect. Issuer and client id are fixed once anyone has signed in. The operator adds connections in release 1. | A sign-in started at B and finished at A. An IdP that asserts another tenant's email gains nothing. Changing the client id would turn everyone into a new person at some IdPs. |
| **D12** | **Guest = no email.** A visitor who gives an email proves it with a code and is a normal outside user. A visitor without one gets a guest principal, one ticket, and a 12-character access code (60 bits). The code alone finds the ticket; the ticket number is only for talking to support. | We never store an unproven address, and never mail it anything but a code (S19). |
| **D13** | **`external_customer`** groups people by customer company: accepted domains, connections, invitations, an on/off switch. | S4 and S7: one switch cuts off a whole company. |
| **D14** | **Settings** are one versioned, audited document per tenant, edited by the tenant admin with `If-Match`. Everything is off by default. | §5. |
| **D15** | **Mail port** `internal/mail` with one SMTP adapter. Codes are sent directly and may be lost (the user asks again). Ticket notices go through the outbox, and say only "there is an update on <number>, sign in to read it". | I6, I7; no ticket content in mail. |
| **D16** | **The client gate.** The session check, and nothing else, sets the reserved client id `nava-portal`. The gate admits it only for an `external` principal. The embedding registry cannot register the name, and a Keycloak token carrying it is refused. The existing per-client limiter gives it 50% of the tenant's rate. | Without this every outside request gets 403, since the gate refuses a caller with no client id. |
| **D17** | **No ticket type with a unique field that outside users can write may be exposed to them**, checked when exposing the type and when publishing the schema. | A 409 on a unique passport number would confirm someone else's ticket (S14). |

## 3. How it works

```mermaid
sequenceDiagram
  participant U as Customer's browser
  participant P as nava-portal
  participant C as nava-core
  participant DB as Database
  U->>P: opens acme.portal.example, types an email
  P->>DB: address row gives tenant, then settings under that tenant
  alt the domain has a company connection
    P-->>U: redirect to that company's IdP
    U->>P: callback with a code, P checks the ID token
  else otherwise
    P-->>U: same answer for everyone, code mailed only if allowed
    U->>P: the emailed code
  end
  P->>DB: create or find identity and principal, insert session hash
  P-->>U: session cookie for this address only
  U->>C: POST /api/v1/records with the cookie
  C->>DB: session row under row-level security gives tenant and principal
  C-->>U: 201, ticket number
```

### Data model

All are tenant tables: `tenant_id` first in every key, `ENABLE` and `FORCE` row-level security.

| Table | Key and main columns | Written by |
|---|---|---|
| `portal_address` | PK `host`; `tenant_id`, `retired_at` | `nava_onboard` |
| `external_access_settings` | PK `tenant_id`; `version`, `doc jsonb` | `nava_app` |
| `external_customer` | PK `(tenant_id, id)`; `name`, `enabled` | `nava_app` |
| `external_customer_domain` | PK `(tenant_id, domain)`; `customer_id` | `nava_app` |
| `external_connection` | PK `(tenant_id, id)`; `customer_id NULL`, `issuer`, `client_id`, secret reference, `sso_only`, `enabled` | operator role |
| `external_invitation` | PK `(tenant_id, id)`; `email`, `customer_id`, `expires_at`, `used_at` | `nava_app` |
| `external_identity` | PK `(tenant_id, id)`; D3 keys; `customer_id NULL`, `email_domain`, `state` (`pending`, `active`, `retired`) | `nava_portal` (insert), `nava_app` (named columns: approve, claim, reissue) |
| `external_challenge` | PK `(tenant_id, id)`; `address_key`, `code_hmac`, `browser_hash`, `attempts`, `created_at`, `expires_at`. Kept 24 hours, to count | `nava_portal` |
| `external_login_state` | PK `(tenant_id, state_hash)`; `connection_id`, `browser_hash`, `nonce`, PKCE verifier, `expires_at`, `used_at` | `nava_portal` |
| `external_code_day` | PK `(tenant_id, day)`; codes to new addresses, all codes | `nava_portal` |
| `external_bot_proof` | PK `(tenant_id, proof_hash)`; `expires_at`. Stops one solution being replayed | `nava_portal` |
| `external_session` | PK `(tenant_id, token_hash)`; `identity_id`, `expires_at`, `idle_at` | `nava_portal` (insert), `nava_app` (read, revoke, and `idle_at` at most every 5 minutes) |

**Grants.**
- **`nava_portal` reads** `portal_address` (two columns), tenant state, settings, customers and their domains, connections with their secret, invitations, and its own tables; of `principals`, only external rows. **It inserts** external principals only, by policy. It marks invitations, challenges and login states used.
- **`nava_app` updates** `principals (enabled, email, display_name)` under a policy limited to `kind = 'external'`, which disabling and erasure need.
- **`nava_worker`** reads `principals.kind`.

**Indexes.** `expires_at` on every expiring table (purge); `external_challenge (tenant_id, address_key, created_at)`; `external_session (tenant_id, identity_id)` and `external_identity (tenant_id, principal_id)` (erasure); `external_identity (tenant_id, email_domain)` (ending sessions by domain); unique `external_invitation (tenant_id, email) WHERE used_at IS NULL`. No new index for group sync: its query adds `keycloak_user_id IS NOT NULL`, and the migration PR confirms the plan.

**Migration.** Online, no rewrite: split the sync policies; drop `NOT NULL` on `keycloak_user_id`; replace `principals_kind_check` (`NOT VALID`, then validate). **No rollback after the first outside user.**

### API (release 1)

- **`nava-portal`:** `GET /portal/config` (a named list of fields; never accepted domains, which are the customer list), `POST /portal/code`, `POST /portal/code/verify`, `GET /portal/sso/start`, `GET /portal/sso/callback`, `POST /portal/guest`, `POST /portal/guest/lookup`, `POST /portal/logout`.
- **`nava-core`** (claim: signed in and giving a guest's code, it reaches only the one ticket whose requester is that guest, once, with guest-lookup limits): `GET/PUT /api/v1/tenant/settings/external-access`; tenant-admin routes under `/api/v1/external-customers`, `/external-invitations` and `/external-users` (list, approve, disable); `POST /api/v1/records/{entity}/claim`; `POST /api/v1/records/{entity}/{id}/guest-code/revoke`.
- **Operator:** `/operator/portal-addresses`, `/operator/external-connections`.

### What the invariants say

| Invariant | Effect |
|---|---|
| I1 | One new allow-listed policy (D7), pinned and signed off by the CTO. All other tables are tenant-scoped. Holds. |
| I2 | Two sources: the session row (D5), and the address row for pre-session steps only (D7). **Security accepts this reading under the four conditions in D7.** Needs an ADR-001 amendment. |
| I3 | One new role, `nava_portal`, with no ticket grants. Holds. |
| I4, I6, I7 | Same pipeline, outbox and `Idempotency-Key`. Hold. |
| I5 | One planner, with the floor in both renderings. Strengthened. |
| I8, I9 | Configuration only; no change. Hold. |

## 4. Answers to the nine questions

| # | Answer |
|---|---|
| 1. Who are they? | A new principal kind, `external` (D1). A tenant may use every method at once. Rows stay in `principals` (Postgres review): 17 foreign keys point there. |
| 2. Which sign-in methods? | §6. Release 1: emailed code, company OIDC, guest code. |
| 3. Different domain? | Email first. A domain with a company connection goes to that company. Anything else gets the same "if this address can use this portal" answer (D10). |
| 4. One email, two tenants? | Two separate identities (D3). Staff at A and customer of B works: the staff identity is in Keycloak, the customer identity is not. |
| 5. One domain, two tenants? | Yes, for outside users. **Owned** (`tenant_email_domain`: staff, one tenant only) stays. **Accepted** (`external_customer_domain`) is per tenant, so any number of tenants may accept it. Public domains may be accepted, never owned. |
| 6. What may they do? | Raise, see, reply to, reopen and cancel their own tickets (ADR-007-A2 actions). Attachments when that ADR ships. Company-wide sharing and acting for another adult: phase 2. |
| 7. What is configurable? | §5. |
| 8. Tenant before sign-in? | The web address (D7). |
| 9. Abuse limits? | §7. |

## 5. Tenant settings (release 1)

All are off or empty by default, versioned and audited. The tenant admin changes them, unless stated.

| Setting | If changed while people are signed in |
|---|---|
| Outside access on/off | Off: every outside session fails on its next request. Tickets stay. |
| Methods: emailed code, company sign-in, guest | Off: sessions made by that method fail on the next request. |
| Registration: invite-only (default when on), approval, open | Existing users keep access; only new ones are affected. |
| Accepted domains, blocked domains, public domains yes/no | Blocked always wins. A newly blocked or removed domain ends those people's sessions; for a removed domain, people with a personal invitation stay. |
| Company connections (**operator** in release 1) | Issuer and client id cannot change after first use. "Company sign-in only" ends emailed-code sessions for that company's domains. |
| Ticket types and fields outside users see | Next request. An unlisted type answers like a type that does not exist. Refused if D17 applies; a warning if a required field is not writable, since outside users could not then create it. |
| Support contact, terms link, consent text and version | Shown on the next sign-in. Acceptance is stored with its time and version. |
| Who is told about new registrations | Next registration. |
| Limits (within the operator's ceiling) | Next request. |

**No setting here can lock staff out:** staff sign in through Keycloak, which none of this touches. Saving with access on and no method gives a warning; the page then says sign-in is unavailable.

**Keycloak's per-realm limits (password rules, session length) do not apply**, because outside users are not in Keycloak. Release 1 sessions are fixed: 8 hours for company sign-in; 12 hours idle and 7 days total for emailed code; 1 hour for a guest. Per-tenant length is phase 2.

## 6. Options considered

### Where outside identities live

| Option | Result |
|---|---|
| **A. Our own identity tables and `nava-portal`** | **Chosen.** |
| B. Outside users in today's realm | Rejected. Group sync reads a tenant's **whole** directory when it polls, so a million outside users would be re-read each time; avoiding that means creating them at sign-in, which is most of A. Also, emails are unique in a realm, so a customer of B who is staff at A collides with themselves, and a user linked to A's IdP can never be used at B (ADR-001 A.1). |
| C. One Keycloak realm per tenant | Rejected. The same group-sync problem, and: emailed codes need a Java plug-in (a new language), guests need our own code anyway, and each realm adds an issuer and settings that can drift. |
| D. One extra Keycloak realm used only to relay company sign-ins | Rejected for OIDC. **Measured on 26.8.1:** it works if we log out of Keycloak after every sign-in. If a session from another tenant is live, the next tenant's first sign-in fails ("already authenticated as different user") and **leaves a half-made account that blocks that person in every browser** (409). Reconsider for SAML in phase 2 with one realm per connection (untested), so that we do not write SAML ourselves. |

### Sign-in methods

| Method | Security | Cost and effort | Who helps a locked-out user | When |
|---|---|---|---|---|
| Emailed code | As strong as the mailbox | Mail relay; small | Tenant | **R1** |
| Company OIDC, including a portal's own sign-in | Strong; leaver control stays with the company | Medium | That company | **R1** |
| Guest number + code | Whoever holds the code sees that one ticket | Small | Tenant, in person | **R1** |
| Signed hand-over from a host portal | As strong as the host's secret | Medium | Host | Phase 2 |
| SAML | Strong | Medium, through Keycloak | That company | Phase 2 |
| Social sign-in | Strong | App registration per provider; to us, an ordinary OIDC connection | Provider | Phase 2 |
| Phone code | Weak (SIM swap) | New vendor, cost per message, toll fraud | Tenant | Phase 2, vknavaladi's choice |
| National digital ID presets | Strong | Legal rules per country | Government | Later |
| Password | Reuse, resets, breach duty | Medium | Tenant | **Not planned**: the emailed code does the job with no secret to store |

## 7. Abuse limits (release 1)

**Order on every request:** per-address ceiling, then signature, then the tenant's own limits. So a flood is dropped before it costs a database query, on both services (D5). The visitor's network address comes only from our proxy, accepted from configured proxy addresses; a client's own forwarding headers are overwritten.

| Limit | Initial value (operator may change) |
|---|---|
| Requests per network address, before sign-in | 20 a second |
| Outside users' share of the tenant's request rate | 50% (D16), so a public flood cannot stop the tenant's own staff |
| Codes per address | 1 per minute, 10 per day |
| Codes to **new** addresses, per tenant | 2,000 per day |
| Codes to **known** addresses (active or invited) | Not capped per tenant, so a flood cannot lock customers out. The operator is alerted at 20,000 mails a day |
| Guest lookups and claims | 10 per hour per network address, 1,000 per hour per tenant |
| New tickets | 10 per hour per person; 1 per guest |
| Bot check | Before **every** code, guest start and guest lookup. Our own proof-of-work: one HMAC and one SHA-256, no vendor, no puzzle (accessibility). It slows bots; it does not stop them |

**Guessing a code:** 40 bits. Even if a million known addresses were attacked at the full 10 codes and 5 tries a day, the chance that any one guess succeeds is about 1 in 20,000 per day for the whole tenant. (Rev 0's 8 digits relied on the cap that T2 removes.)

**S16 in numbers.** 50,000 people in an hour is 14 a second on average; at an estimated 6 calls each, 83 calls a second, against today's default of 50 per tenant per replica (25 for outside users). What each gets in release 1:
- **Already a customer:** a code, always.
- **New, with an email:** the first 2,000 that day. Everyone else sees one "high volume" page, with the outage banner.
- **Guest** (if on): no mail needed, so limited only by the request rate.

The portal stays up and staff are unaffected, but release 1 does **not** serve all 50,000 unless the operator raises the ceilings first.

## 8. Scenarios and edge cases

| # | Result | When |
|---|---|---|
| S1 own IdP | Domain routes to the company connection. | R1 (OIDC); SAML phase 2 |
| S2 no IdP | Emailed code, if invited or accepted. | R1 |
| S3 contractor hired | Two identities. Staff change the requester on old tickets. | R1; self-service later |
| S4 several domains | Several domains on one `external_customer`; the tenant admin invites and removes. Customer's own admin: phase 2. | R1 |
| S5 two tenants, one email | Two identities, two addresses, two cookies. | R1 |
| S6 company connects an IdP later | "Company sign-in only" ends the emailed-code sessions. Nothing links. Staff move tickets. | R1 |
| S7 customer leaves | Switch the customer off: the next request fails, tickets stay. | R1 |
| S8 portal with OIDC | Its OIDC is a connection. The link opens our page, with no second prompt while the portal's session lives. | R1 |
| S9 portal, signed call | Signed hand-over (§9). | Phase 2 |
| S10 link only | Link to the tenant's address. | R1 |
| S11 phone only / neither | Guest code. Phone code: phase 2. | R1 |
| S12 shared inbox | The inbox holder sees all its tickets. The child's name is a field. Privacy inside one inbox: not supported, because the inbox is the proof. | R1 |
| S13 two departments | As S5. | R1 |
| S14 same application number | It is a field, never a key: nothing is looked up. If the field is unique, its type cannot be exposed to outside users (D17), so no answer differs. Only staff see the duplicate. | R1 |
| S15 never returns / two years later | The guest code stops 30 days after close. The emailed-code user signs in again and sees what is kept. | R1 |
| S16 50,000 people | §7. | R1 |
| S17 guest code lost / leaked | Lost: the tenant reissues it in person, since there is no address to send to. Leaked: the holder sees one ticket; staff revoke at once. | R1 |
| S18 guest registers | Signed in, they enter the code. The requester changes through the write pipeline, audited; the code dies and the guest identity is retired. | R1 |
| S19 someone else's email | They get one code mail with no ticket text. No ticket exists until the code is entered. | R1 |
| S20 unknown sender by email | ADR-011 rules; no link to any identity by sender address. | With S35, not R1 |
| M1 revoke one | Per-person disable; per-ticket code revoke. | R1 |
| M2 changes employer | New address, new identity, no old tickets. | R1 |
| M3 staff and customer / preview | Different addresses and sessions. | R1 |
| M4 widget and portal | Same principal. The widget needs a bearer token. | Phase 2 |
| M5 staff ask a guest | The guest sees the reply when they return with the code. Anyone who gave an email gets a notice. | R1 |

| Edge case | Result |
|---|---|
| Email changed | OIDC: the subject is unchanged, so nothing happens. Emailed code: a new identity; staff move tickets. Self-service: phase 2. |
| Mailbox reassigned | The new holder **can** sign in as the old one until disabled: residual RR2. |
| `a+b@x`, capitals, look-alikes | Lower-cased. `+tag` stays distinct, but limits count the base address (`address_key`). The domain is compared and shown in ASCII or punycode. |
| Unverified email from an IdP | Ignored. Never used for access or notices until proven by a code. |
| IdP sends an address in another tenant's domain | **No lookup is made**, as the check itself would reveal that tenant. The address is tested only against this connection's accepted domains; outside them, refused. |
| Code user before company IdP; two IdPs, one email; two methods | Separate identities, always (D3). Explicit linking while signed in to both: phase 2. |
| Sub-domains | Exact match only. |
| Domain expired or sold | The tenant removes it; sessions end (§5). |
| Two tenants claim one domain | Owned: refused, as today. Accepted: both may. |
| Invitation expired or reused | Same neutral message; single use. |
| Forgotten password | There is none. |
| Lost phone, number reassigned | No phone sign-in in R1. |
| Locked out | After 5 wrong tries, ask for a new code. An attacker can use up a victim's daily codes: RR3. |
| Disabled while signed in | The next request fails. |
| Tenant suspended or removed | Suspended: the session check refuses a tenant that is not `active`; the page is neutral. Removed: rows go, the `portal_address` tombstone stays (TICK-1481). |
| Erasure with open tickets | Delete the identity and sessions, and clear the principal's email and name. The principal row can never be deleted, and stays so that tickets keep a requester. Text inside tickets: TICK-38. |
| Merging duplicates | Phase 2, inside one tenant only. |
| Link to A opened while signed in to B | Different address, so no session: A's sign-in page, the same for any ticket id. |
| Same error and timing | Same body and status, on asking for a code and on checking it. The code mail is sent after the reply, so its time does not show. |
| Person pickers | `listPrincipals` is not marked external, so outside users cannot call it. |
| Method off, last method off, open to invite-only, conflicting lists, bad IdP | §5. |
| A million outside users | Group sync skips them (D2); sign-in and session checks are key lookups. |
| First ticket | No sync; limited only by how fast the code mail arrives. |
| Consent, minors | Stored acceptance; optional age-attestation field. |
| Data residency | Unchanged: same database. The mail relay sees addresses, so it must be in region. |
| Accessibility | WCAG 2.2 AA, as ADR-013 D6. |

## 9. Phases

| Phase | Contents |
|---|---|
| **R1** | D1 to D17, in this order: group sync (D2); principal kind, floor and gates (D1, D8, D9, D16, D17); settings, portal and emailed code; company OIDC; guests and claim; notices. Nothing is public until the floor is in and tested. |
| **2** | Signed hand-over; bearer token for the widget; SAML; social; sharing a ticket with a person, and customer-company sharing with its own admin; linking and merging; session length; phone code if bought. |
| **Later** | National ID presets, custom domains, language picker, retention. |

**ADR changes.** ADR-001 D26, I2 and A.3 gain the external session source, the `portal_address` policy and the `nava_portal` role. ADR-007 changes in phase 2 only: it rejected host-signed users because each host would become an identity provider for our tenants. With this design a host vouches only for outside users of the one tenant that owns the connection, never for staff.

**Where this differs from the Product Manager's requirements:**

| Requirement | This RFC | Why |
|---|---|---|
| Blocked or uninvited address is told "not authorized" | Same answer for everyone | It would reveal who is invited |
| Magic link | Code only | Mail scanners open links; a forwarded link signs in a stranger |
| Guest with an optional email; code resend | With an email, they are a normal outside user | No unproven address is ever stored |
| SAML in R1 | Phase 2 | Writing SAML ourselves is a risk; doing it through Keycloak needs its own design (§6 D). Confirm with the first customer |
| Embedded widget for outside users in R1 | Phase 2; hosted page in R1 | It needs a bearer-token route |
| IdP address in another tenant's domain is refused | Never looked up | The refusal would reveal the other tenant |
| Partner sees tickets shared with them | Phase 2 | No code writes shares yet, and the floor is simpler and safer without them |
| Ticket number + code to look up | The code alone | `nava-portal` cannot read tickets; the code is 60 bits |
| Access gone within 5 minutes | Next request, when the **tenant** acts. When only the customer's **IdP** disables someone: up to 8 hours (RR1) | The IdP does not tell us |

## 10. Open questions

| # | Question | For | Assumed until answered |
|---|---|---|---|
| Q1 | The five business choices on TICK-176 | vknavaladi | The recommendations: business customers first, no SMS, hard limits, invite-only, no social sign-in |
| Q2 | Which outgoing mail relay? Release 1 cannot ship without one, and a hosted one is a new vendor with a cost per message | vknavaladi | Each installation supplies its own SMTP server |
| ~~Q3~~ | The D7 reading of I2 | Settled | Yes, under D7's four conditions (Security) |
| ~~Q4~~ | External rows in `principals` | Settled | Yes (Postgres) |
| ~~Q5~~ | Libraries | Settled | `jwx/v3`, already pinned; our own proof-of-work (Technical Architect) |

## 11. Risks and accepted residuals

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| RR1 | A customer's leaver keeps access up to 8 hours if only their IdP knows | Solution Architect | A customer needs less: phase 2 session length |
| RR2 | A reassigned mailbox opens the previous owner's tickets | Solution Architect | A tenant with sensitive tickets: second factor |
| RR3 | An attacker can use up a victim's daily codes | Security reviewer | First report |
| RR4 | Typing an address reveals that its company has a sign-in connection here | Solution Architect | A tenant objects: a private link per customer instead |
| RR5 | A compromised `nava-portal` can act as any outside user of any tenant, never as staff, and exposes every customer connection's client secret | Security reviewer | A regulated-data tenant |
| RR6 | We own sign-in code | Technical Lead | Any password or second-factor request: reconsider option C |
| RR7 | Every abandoned guest leaves a permanent principal row | Solution Architect | Guest rows above 1 million in one tenant |
| RR8 | Per-address limits are per replica, and people behind one shared address share a limit | Technical Lead | A shared limiter store lands, or a tenant reports it |

## 12. Tests that prove it

| # | Test | Catches |
|---|---|---|
| CI-X1 | Tenant A's secret with B's tenant id, and A's session on B's address, on every `/api/v1` operation: 401. A forged `X-Forwarded-Host` changes nothing | Cross-tenant session |
| CI-X2 | A staff token and an external session can never resolve to each other's principal; an identity row pointing at a staff principal is refused by the database; an unset kind is refused | Kind confusion |
| CI-X3 | The access agreement suite with external callers, including "everyone may read" and the explainer and workflow callers: only own tickets, SQL equals Go, **and list counts match**. Mutants "floor removed" and "floor after `AllRows`" fail. Plan test: the list uses the requester index | D8 |
| CI-X4 | Every API operation without `x-nava-external` gives 403; every unlisted field is absent on read and refused in a filter, sort, create or update | D9 |
| CI-X5 | Group sync, **old build included**, with external rows present: none changes, the sync succeeds, and a staff leaver is still removed | D2 |
| CI-X6 | Same email at A and B, by code and by OIDC, in one browser: two principals; disabling one leaves the other. Two verifications at once make one principal. A code from B used at A: refused, nothing written | D3, D6 |
| CI-X7 | Known, unknown, blocked and uninvited addresses: byte-identical answer, on asking and on verifying; `/portal/config` returns only its named fields | D10 |
| CI-X8 | OIDC with a wrong issuer, nonce or state, a state started at B and finished at A, a replayed callback, or an email outside the accepted domains: refused, nothing written | D11 |
| CI-X9 | Each switch in §5 turned off with a live session, a pending identity, and a claimed guest's session: the next request fails | D5 |
| CI-X10 | `nava_portal` cannot read `records`, comments or audit, or insert a staff principal | D4 |
| CI-X11 | Guest: wrong code, revoked code and another tenant's code give the same answer; a claim moves exactly one ticket and is audited | D12 |
| CI-X12 | Connecting to an IdP whose name resolves to a private address at connect time: refused | D11 |
| CI-X13 | Exposing a type with a writable unique field, or publishing one onto an exposed type: refused | D17 |
| CI-X14 | A sibling tenant's `Origin`, a missing `Origin`, and cookie plus bearer: 403. A staff token on a portal address, a portal cookie on the staff address: 401 | D6 |
| CI-X15 | A forged cookie runs no database query; only the session check can set client id `nava-portal`; a Keycloak token carrying it: 401 | D5, D16 |
| CI-X16 | With the new-address cap used up, a known address still gets a code; a replayed bot proof is refused; the sixth of six simultaneous tries is refused | §7, D10 |

Every new operation also gets the standard set: each documented status, invalid input writes nothing, a replay writes once, cross-tenant refused. The ADR lists them.

## 13. Evidence, and what is not verified

- **Measured** (Keycloak 26.8.1, one container, functional only, no load): no emailed-code authenticator; option D's behaviour. Attached: `spike-keycloak-26.8.1.md`.
- **Read in the code and ADRs:** group sync's handling of unlisted and NULL-id principals; the ADR-010 grammar allows a policy with no caller condition; the client gate refuses an empty client id; `splitAt` gives up with two "any" children; the default rate is 50 a second.
- **Run by the Technical Architect** (throwaway planner test): with the floor outside `plan()`, `AllRows` stays true.
- **Not verified:** the 6-calls estimate in §7; how many R1 customers need SAML. No load was measured.
- **No design spike or CPU slot is needed** (Technical Architect and Postgres).

## 14. Response — round 1

All blocking items are **accepted**. None is rejected or deferred.

| Item | Where |
|---|---|
| **T1** flood reaches the database | D5 steps 1 to 3, §7, CI-X15 |
| **T2** cap locks customers out | §7, CI-X16. Codes become 8 letters and digits, because lifting the cap made 8 digits too easy to guess |
| **T3** client gate refuses everyone | D16, CI-X15 |
| **T4** `AllRows` leaks a count | D8, CI-X3 |
| **S1** sign-in state | D11, `external_login_state`, CI-X8 |
| **S2** unapproved people get in | D5, CI-X9 |
| **S3** hidden fields | D9, CI-X4 |
| **S4** unique field reveals a ticket | D17, S14, CI-X13 |
| **S5** sibling addresses | D6, CI-X14 |
| **Q3** four conditions | D7 |
| **B1** two accounts for one email | D3, CI-X6 |
| **B2** identity pointing at staff | D3, CI-X2 |
| **B3** slow list | D8, one branch now that the floor is "raised by me" only |
| **B4** floor skipped elsewhere | D1, CI-X3 |
| **B5** code counts | `external_challenge`, `external_code_day` |
| **B6** missing grants and columns | §3 Grants |

All non-blocking items are accepted too, and folded in where they apply.
