# RFC-039: Outside users raise and follow tickets, configurable per tenant

> **Renumbered on 2026-12-10** from RFC-038/ADR-016 to RFC-039/ADR-017: TICK-1479 had taken those numbers first. Comments on TICK-176 use the old numbers.

**Status: Draft, rev 0** (2026-12-10). Solution Architect, TICK-176. Product input: TICK-1484. Next: Technical Architect critique, Security & Multi-Tenancy review, Postgres & Data Modeling review.
**Numbers assumed:** RFC-039 and ADR-017 (highest in the repository: RFC-037, ADR-015).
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
4. **One access-rules layer, with a floor.** For an outside user, every access policy is also limited to "I raised it, or it is shared with me". Without this floor, a policy already published for staff, such as "everyone may read resolved tickets", would open to the public.
5. **Main cost:** we write and own emailed codes, sessions and an OIDC client. Keycloak 26.8.1 has no emailed-code sign-in, so we would own that code in any design.
6. **New for operations:** an outgoing mail relay (we send no email today) and a wildcard web address with its certificate.

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1** | **`principals.kind = 'external'`.** These rows have `keycloak_user_id NULL`; `CHECK ((kind = 'external') = (keycloak_user_id IS NULL))`. Their group list is always empty. | Staff lookup is by Keycloak id, so a staff token can never reach an external row, or the reverse. No groups means no admin, auditor or service-desk rights. |
| **D2** | **Group sync ignores `external` rows.** This is deployed **before** the first external row can exist. | Today it reads every principal and disables any that Keycloak does not list (`internal/groupsync/apply.go:406`, `:490-501`), so it would disable every outside user within five minutes. |
| **D3** | **`external_identity`** holds how a person proves themselves: unique on `(tenant_id, method, connection_id, subject)`. Method `email`: subject is the verified address. Method `oidc`: subject is the IdP's `sub`, byte-exact, under one connection. Method `guest`: the access-code hash. **Never linked or merged by email.** | Account takeover and pre-hijack in both directions. |
| **D4** | **`nava-portal`**, a separate process with its own database role, runs the steps before a session: read the public settings, send and check a code, OIDC start and callback, guest start and lookup. It has **no grant on `records`, comments or audit**. Everything after sign-in is ordinary `/api/v1` on `nava-core`. | The public, unauthenticated code cannot read tickets. There is one write pipeline (I4). |
| **D5** | **Sessions are opaque and stored.** The token is `<tenant_id>.<256-bit secret>`; we store its SHA-256. `nava-core` opens a transaction under the *candidate* tenant (the ADR-011 D6 term) and looks for the hash under row-level security. No row means 401. The row, not the string, is the tenant source (I2). Every request rechecks: tenant active, outside access on, method on, customer enabled, principal enabled, session not expired. | Disabling a person, customer, method or tenant takes effect on the next request. A forged tenant id finds no row. No new cross-tenant policy is needed. |
| **D6** | **Each tenant has its own web address**, `<slug>.<portal domain>`. The session is a `__Host-` cookie (HttpOnly, Secure, SameSite=Lax), so the browser keeps tenants apart. Writes also need an exact `Origin` match and a custom header. A session whose tenant differs from the address's tenant gets 401. | Two tenants in two tabs; cross-site forgery. |
| **D7** | **`portal_address(host → tenant_id)`** is written by the platform and never reassigned (tombstones, as ADR-011 D4). One new allow-listed policy, `portal_address_lookup FOR SELECT TO nava_portal`. The address may select a tenant **only** for the D4 steps, which show public settings and write only pre-session and identity rows. | I2. **Security must confirm this reading:** the visitor picks which tenant's front door to knock on; the door gives nothing until they prove something. |
| **D8** | **The floor.** In the access planner, for an external caller, every policy becomes `(requester is me OR shared with me) AND policy`, in both the SQL and the Go rendering. `internal` is never granted. An external caller cannot be assigned a ticket. | A staff-era policy opening to the public; I5. |
| **D9** | **Two refuse-only gates.** (a) An external caller reaches only API operations marked `x-nava-external: true`; all others are 403. (b) Fields are hidden unless the tenant lists them as visible to outside users. On create, `requester_id` is always the caller. Staff authors appear as the tenant's support name, with no id. | New operations and new fields stay private by default; no staff list. |
| **D10** | **Emailed code:** 8 digits, 10 minutes, 5 tries, stored hashed, usable only in the browser that asked. The reply is always "If this address can use this portal, we sent a code". | No hint about who is a customer. No link for mail scanners to open. |
| **D11** | **Customer company sign-in:** OIDC only, code flow with PKCE, run by `nava-portal`. A connection belongs to one tenant, and a login through it can only create an identity in that tenant. The operator adds connections in release 1. URLs go through today's checks, and the address is checked again **when we connect**. | An IdP that asserts another tenant's email gains nothing. Closes the DNS-rebinding part of AR-035 for these connections. |
| **D12** | **Guest = no email.** A visitor who gives an email proves it with a code and is a normal outside user. A visitor without one gets a guest principal, one ticket, and a ticket number plus a 12-character access code (60 bits). | We never store an unproven address, and never mail it anything but a code (S19). |
| **D13** | **`external_customer`** groups people by customer company: accepted domains, connections, invitations, an on/off switch. | S4 and S7: one switch cuts off a whole company. |
| **D14** | **Settings** are one versioned, audited document per tenant, edited by the tenant admin with `If-Match`. Everything is off by default. | §5. |
| **D15** | **Mail port** `internal/mail` with one SMTP adapter. Codes are sent directly and may be lost (the user asks again). Ticket notices go through the outbox, and say only "there is an update on <number>, sign in to read it". | I6, I7; no ticket content in mail. |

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
    U->>P: the 8-digit code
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
| `external_identity` | PK `(tenant_id, id)`; D3 unique; `principal_id`, `customer_id NULL`, `state` (`pending`, `active`) | `nava_portal` |
| `external_challenge` | PK `(tenant_id, id)`; `code_hash`, `browser_hash`, `attempts`, `expires_at` | `nava_portal` |
| `external_session` | PK `(tenant_id, token_hash)`; `identity_id`, `expires_at`, `idle_at` | `nava_portal` (insert), `nava_app` (read, revoke) |

`nava_portal` may `INSERT` into `principals` only under a policy that requires `kind = 'external'`. `nava_purge` removes expired challenges and sessions. Group sync's read gets a partial index `(tenant_id) WHERE kind <> 'external'`.

### API (release 1)

- **`nava-portal`:** `GET /portal/config`, `POST /portal/code`, `POST /portal/code/verify`, `GET /portal/sso/start`, `GET /portal/sso/callback`, `POST /portal/guest`, `POST /portal/guest/lookup`, `POST /portal/logout`.
- **`nava-core`:** `GET/PUT /api/v1/tenant/settings/external-access`; tenant-admin routes under `/api/v1/external-customers`, `/external-invitations` and `/external-users` (list, approve, disable); `POST /api/v1/records/{entity}/claim`; `POST /api/v1/records/{entity}/{id}/guest-code/revoke`.
- **Operator:** `/operator/portal-addresses`, `/operator/external-connections`.

### What the invariants say

| Invariant | Effect |
|---|---|
| I1 | One new allow-listed policy (D7). All other tables are tenant-scoped. Holds. |
| I2 | Two sources: the session row (D5), and the address row for pre-session steps only (D7). **Needs Security's confirmation and an ADR-001 amendment.** |
| I3 | One new role, `nava_portal`, with no ticket grants. Holds. |
| I4, I6, I7 | Same pipeline, outbox and `Idempotency-Key`. Hold. |
| I5 | One planner, with the floor in both renderings. Strengthened. |
| I8, I9 | Configuration only; no change. Hold. |

## 4. Answers to the nine questions

| # | Answer |
|---|---|
| 1. Who are they? | A new principal kind, `external` (D1). A tenant may use every method at once. |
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
| Company connections (**operator** in release 1) | "Company sign-in only" ends emailed-code sessions for that company's domains. |
| Ticket types and fields outside users see | Next request. An unlisted type answers like a type that does not exist. |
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
| B. Outside users in today's realm | Rejected. Emails are unique in a realm, so a customer of B who is staff at A collides with themselves, and A's sign-in is then refused. A user linked to A's IdP can never be used at B (ADR-001 A.1). Password, disabling and deletion are shared across tenants. |
| C. One Keycloak realm per tenant | Rejected, and the **fallback if Security refuses A**. Isolation is good. But emailed codes need a Java plug-in (a new language), guests need our own code anyway, each realm adds an issuer and settings that can drift, and we have no data on hundreds of realms. |
| D. One extra Keycloak realm used only to relay company sign-ins | Rejected for OIDC. **Measured on 26.8.1:** it works if we log out of Keycloak after every sign-in. If a session from another tenant is live, the next tenant's first sign-in fails ("already authenticated as different user") and **leaves a half-made account that blocks that person in every browser** (409). Reconsider for SAML in phase 2, with one realm per connection, so that we do not write SAML ourselves. |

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

| Limit | Initial value (operator may change) |
|---|---|
| Outside users' share of the tenant's request rate | 50%, so a public flood cannot stop the tenant's own staff |
| Codes per address | 1 per minute, 10 per day |
| Codes per tenant | 2,000 per day. With 5 tries each, that is at most 10,000 guesses a day against 10^8 codes: about 1 chance in 10,000 per day for the whole tenant |
| Guest lookups | 10 per hour per network address, 1,000 per hour per tenant |
| New tickets | 10 per hour per person; 1 per guest |
| Bot check | Required for guest and open registration. Self-hosted proof-of-work, so no vendor and no puzzle (accessibility). |

**S16 in numbers:** 50,000 people in an hour is 14 a second on average. At an estimated 6 calls each, that is 83 calls a second, against today's default of 50 per tenant per replica (25 for outside users). Release 1 sheds the rest with 429 and a "high volume" page, and the tenant can show an outage banner. It stays up, but does not serve all 50,000 unless the operator raises the ceiling.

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
| S11 phone only / neither | Guest number and code. Phone code: phase 2. | R1 |
| S12 shared inbox | The inbox holder sees all its tickets. The child's name is a field. Privacy inside one inbox: not supported, because the inbox is the proof. | R1 |
| S13 two departments | As S5. | R1 |
| S14 same application number | It is a field, never a key: nothing is looked up, so no answer differs. Only staff see the duplicate. | R1 |
| S15 never returns / two years later | The guest code stops 30 days after close. The emailed-code user signs in again and sees what is kept. | R1 |
| S16 50,000 people | §7. | R1 |
| S17 guest code lost / leaked | Lost: the tenant reissues it in person, since there is no address to send to. Leaked: the holder sees one ticket; staff revoke at once. | R1 |
| S18 guest registers | Signed in, they enter number + code. The requester changes through the write pipeline, audited; the code dies. | R1 |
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
| `a+b@x`, capitals, look-alikes | Lower-cased. `+tag` stays distinct, but limits count the base address. The domain is compared and shown in ASCII or punycode. |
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
| Erasure with open tickets | Delete the identity and sessions, and clear the principal's email and name. The row stays so that tickets keep a requester. Text inside tickets: TICK-38. |
| Merging duplicates | Phase 2, inside one tenant only. |
| Link to A opened while signed in to B | Different address, so no session: A's sign-in page, the same for any ticket id. |
| Same error and timing | Same body and status. The code mail is sent after the reply, so its time does not show. |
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
| **R1** | D1 to D15, in this order: group sync (D2); principal kind, floor and gates (D1, D8, D9); settings, portal and emailed code; company OIDC; guests and claim; notices. Nothing is public until the floor is in and tested. |
| **2** | Signed hand-over; bearer token for the widget; SAML; social; customer-company sharing and its own admin; linking and merging; session length; phone code if bought. |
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
| Access gone within 5 minutes | Next request, when the **tenant** acts. When only the customer's **IdP** disables someone: up to 8 hours (RR1) | The IdP does not tell us |

## 10. Open questions

| # | Question | For | Assumed until answered |
|---|---|---|---|
| Q1 | The five business choices on TICK-176 | vknavaladi | The recommendations: business customers first, no SMS, hard limits, invite-only, no social sign-in |
| Q2 | Which outgoing mail relay? Release 1 cannot ship without one, and a hosted one is a new vendor with a cost per message | vknavaladi | Each installation supplies its own SMTP server |
| Q3 | Is the D7 reading of I2 acceptable? | Security & Multi-Tenancy Reviewer | Yes |
| Q4 | External rows in `principals` (perhaps a million), or a sibling table? Three foreign keys from `records` point at `principals` | Postgres & Data Modeling Specialist | In `principals` |
| Q5 | Go OIDC client library and proof-of-work library | Technical Architect | Maintained, pinned, permissive licence |

## 11. Risks and accepted residuals

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| RR1 | A customer's leaver keeps access up to 8 hours if only their IdP knows | Solution Architect | A customer needs less: phase 2 session length |
| RR2 | A reassigned mailbox opens the previous owner's tickets | Solution Architect | A tenant with sensitive tickets: second factor |
| RR3 | An attacker can use up a victim's daily codes | Security reviewer | First report |
| RR4 | Typing an address reveals that its company has a sign-in connection here | Solution Architect | A tenant objects: a private link per customer instead |
| RR5 | A compromised `nava-portal` can act as any outside user of any tenant, never as staff | Security reviewer | A regulated-data tenant |
| RR6 | We own sign-in code | Technical Lead | Any password or second-factor request: reconsider option C |

## 12. Tests that prove it

| # | Test | Catches |
|---|---|---|
| CI-X1 | Tenant A's secret with B's tenant id, and A's session on B's address, on every `/api/v1` operation: 401 | Cross-tenant session |
| CI-X2 | A staff token and an external session can never resolve to each other's principal | Kind confusion |
| CI-X3 | The access agreement suite with external callers, including a policy with no caller condition: only own or shared tickets, and SQL equals Go. The mutant "floor removed" fails | D8 |
| CI-X4 | Every API operation without `x-nava-external` gives 403; every unlisted field is absent | D9 |
| CI-X5 | Group sync with external rows present: none changes, and the sync succeeds | D2 |
| CI-X6 | Same email at A and B, by code and by OIDC, in one browser: two principals; disabling one leaves the other | D3, D6 |
| CI-X7 | Known, unknown, blocked and uninvited addresses: byte-identical answer | D10 |
| CI-X8 | OIDC with a wrong issuer, nonce or state, another connection's code, a replayed callback, or an email outside the accepted domains: refused, nothing written | D11 |
| CI-X9 | Each switch in §5 turned off with a live session: the next request fails | D5 |
| CI-X10 | `nava_portal` cannot read `records`, comments or audit, or insert a staff principal | D4 |
| CI-X11 | Guest: wrong code, revoked code and another tenant's code give the same answer; a claim moves exactly one ticket and is audited | D12 |
| CI-X12 | Connecting to an IdP whose name resolves to a private address at connect time: refused | D11 |

Every new operation also gets the standard set: each documented status, invalid input writes nothing, a replay writes once, cross-tenant refused. The ADR lists them.

## 13. Evidence, and what is not verified

- **Measured** (Keycloak 26.8.1, one container, functional only, no load): no emailed-code authenticator; option D's behaviour. Attached: `spike-keycloak-26.8.1.md`.
- **Read in the code and ADRs:** group sync disables unlisted principals; three `records` foreign keys point at `principals`; the ADR-010 grammar allows a policy with no caller condition; the default rate is 50 a second.
- **Not verified:** Keycloak with hundreds of realms (matters only for option C); the 6-calls estimate in §7; how many R1 customers need SAML.
- **No design spike is proposed.** New lookups are by primary key, and the floor uses the existing requester index. The Postgres reviewer may ask for one.
