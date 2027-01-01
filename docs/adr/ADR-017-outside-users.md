---
type: adr
id: ADR-017
title: "Outside users: customers, partners, citizens and guests raise and follow tickets through a separate sign-in service, one identity per tenant, limited to their own tickets"
status: ACCEPTED
date: 2026-12-10
issue: TICK-176
rfc: docs/adr/ADR-017/rfc/RFC-039-outside-users.md (rev 1, final; rev-0/ archived)
supersedes: none
amends: "[[ADR-001-platform-blueprint]] I2, D26, A.3, A.4"
---

# ADR-017: Outside users raise and follow tickets

**Status: ACCEPTED** on 2026-12-10 by the Solution Architect. Round 1: Technical Architect, Security & Multi-Tenancy Reviewer and Postgres & Data Modeling Specialist each said CHANGES; all 15 blocking items were accepted in rev 1. Round 2: all three APPROVE, and Security found no isolation gap. No tie-break was needed.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9.
> **Numbering.** Comments on TICK-176 say RFC-038 and ADR-016. TICK-1479 took those numbers first, so this is RFC-039 and ADR-017.

> **Corrected by [[ADR-017-E1-product-review-fixes]]** (ACCEPTED 2026-12-11): D5, D6, D9, D11, D12, D17, D18 and the claim route.
>
> **Corrected by [[ADR-017-E2-cleanup-audit-admin]]** (ACCEPTED 2026-12-11): D4, D12, D14, the Annex and RFC-039 §3 and S15.
>
> **Corrected by [[ADR-017-E3-company-sign-in-steps]]** (ACCEPTED 2026-12-24): D5, D10, D11 and the API test scenarios for `POST /portal/code`, `GET /portal/config` and `/portal/sso/*`.
>
> **Corrected by [[ADR-017-E4-which-ticket-a-guest-code-opens]]** (ACCEPTED 2026-12-25): D8 and D12 for guests, and which ticket a claim moves.
>
> **Corrected by [[ADR-017-E5-current-mail-domain]]** (ACCEPTED 2026-12-27): D4, D13 and the Annex, for the saved address of people who sign in through their company.
>
> **Amended by [[ADR-017-A1-company-ticket-sharing]]** (ACCEPTED 2026-12-28, not built yet): D8, D13 and D14, so that groups at a customer company can see and answer their colleagues' tickets.

> **Amended by [[ADR-007-A4-customer-approves-sign-in-addresses]]** (ACCEPTED, 2026-12-28; not built yet): D11. A company connection works only after the tenant's administrator has approved its issuer and client id.

> **Amended by [ADR-033](ADR-033-ticket-attachments.md)** (ACCEPTED, 2027-01-01; not built yet). Five more operations for outside users: list, add, upload, download and delete files on tickets they can read.

## In plain words

- **What changes:** customers, partners, citizens and one-time guests can raise a ticket and follow it on an organisation's own support page. They no longer need to be in that organisation's staff sign-in.
- **Why:** today only an organisation's own staff can get in, so its customers cannot ask for help through our product.
- **What you'll see when it's done:** once the operator has set up a mail server and a web address for the support page, an administrator switches outside access on. A customer opens the support page and proves who they are, with a code sent by email or through their own company's sign-in. They raise a ticket at once and see only their own tickets. Someone with no email gets a secret code that opens the one ticket they raised.
- **Codes used below:** *Tenant* = an organisation that uses our product. *Operator* = whoever runs the installation, not a tenant's administrator. *Staff* = people who sign in through Keycloak, our staff sign-in product. *Outside user* = anyone else. *Principal* = our database row for a person. *IdP* = a company's sign-in system. *Connection* = the link between one tenant's support page and one customer company's IdP. `nava-core` = our existing API service. *Group sync* = the job that copies staff from Keycloak every five minutes. *Row-level security* = the database refusing rows of other tenants. I1 to I9, D26, A.3 and A.4 = rules and sections in [[ADR-001-platform-blueprint]]; here, I1 = every tenant's rows are walled off in the database, I2 = the tenant comes only from a source we verified, I5 = access rules are applied inside the database query. ADR-007 = embedding our screens in other applications. ADR-010 = access rules. ADR-011 = inbound callers. R1 = the first release. CI-X*n* = the tests in [RFC-039](ADR-017/rfc/RFC-039-outside-users.md) §12. CP-*xx* = a competitor's weakness listed in ADR-008.
- **Code names used below:** `plan()` = the function that turns access rules into a query; `AllRows` = its flag for "no filter needed". `internal` = a comment only staff see. *Outbox* = the table of messages waiting to be sent. *Client gate* = the check that a tenant allows the calling application. *Bot proof* = a small calculation the browser does before we send a code. *Invite-only* = only people whose address was invited, or whose company domain was accepted, may sign in. *Pending* = proved who they are, but waiting for an administrator's approval. *Claim* = moving a guest's ticket to their signed-in account. `nava_app`, `nava_worker`, `nava_groupsync`, `nava_erasure` = the database roles of the API, the workflow worker, group sync and data erasure. `AllowList()` and `PinnedTenantPolicies()` = the two lists of unusual database policies that a test compares with the real database.

## Decision

**Outside users do not go into Keycloak.** A new service, `nava-portal`, proves who they are and starts a session. Staff sign-in does not change.

| # | Decision |
|---|---|
| **D1 · Kind** | A new principal kind, `external`, with no Keycloak id and no groups. `CHECK ((kind = 'external') = (keycloak_user_id IS NULL))`. Every place that builds a caller reads the kind; an unset kind is refused. |
| **D2 · Group sync** | Row-level security hides `external` rows from group sync (Annex). Deployed before the first such row exists: today one would stop the tenant's sync, so staff leavers would keep access. |
| **D3 · Identity** | `external_identity` says how a person proves themselves, in **one tenant**: `UNIQUE NULLS NOT DISTINCT (tenant_id, method, connection_id, subject)`. A foreign key lets it point only at an external principal. **Never linked or merged by email.** |
| **D4 · `nava-portal`** | A separate process and database role for the steps before a session. It cannot read tickets, comments or audit. After sign-in, requests go to the existing `/api/v1` on `nava-core`, limited by D8 and D9. |
| **D5 · Session** | Cookie `<tenant_id>.<256-bit secret>.<signature>`; we store the secret's hash. `nava-core` checks the signature before any query, then finds the row under row-level security; **the row gives the tenant**. Every request rechecks tenant, settings, method, customer, identity `active`, principal and expiry, so switching any of them off works on the next request. |
| **D6 · Address** | Each tenant has `<slug>.<portal domain>`. **A portal address serves only the portal's pages, `/portal` and `/api/v1`; anything else is 404.** Host-only cookie. Exact `Origin` required on every `/portal` POST and every `/api/v1` write. Staff tokens are refused there; cookie plus token is refused. |
| **D7 · Tenant before sign-in** | `portal_address(host → tenant_id)`, never reassigned, chooses a tenant **only** for D4's steps. Security's four conditions: on `nava-core` the address can only cause a refusal (it differs from the session's tenant), never choose a tenant; the host comes only from our proxy; every pre-session row is read under that tenant; its one cross-tenant policy is pinned and signed off by the CTO. |
| **D8 · Floor** (own tickets only) | For an external caller, `plan()` limits every access policy to `requester_id = me`, before `AllRows` is set. Lists render `requester_id = me AND (P1 OR P2 …)`. Never `internal`; never assignable. |
| **D9 · Two gates** | Only API operations marked `x-nava-external: true`; others 403. Separate lists of fields outside users may see and may write, inside the existing mask check; all others are hidden and refused. They never change requester, assignee or group. Staff appear under the tenant's support name. |
| **D10 · Emailed code** | 8 characters from a 32-character set, ignoring case, no look-alikes. 10 minutes, 5 tries, only in the browser that asked. Every address gets the same answer. |
| **D11 · Company sign-in** | OpenID Connect only, with PKCE, in one new adapter package on `jwx/v3` (exempt from the `identity-port` lint rule). Sign-in state is a single-use row in the tenant, bound to connection and browser. The operator adds connections in R1. |
| **D12 · Guest** | Gave no email. One ticket, one 12-character code that finds it. Someone who gives an email uses D10 instead, and can then claim the guest ticket with its code. |
| **D13 · Customer company** | `external_customer` groups people, email domains and connections, with one off switch. Any number of tenants may accept the same domain; *owning* one stays staff-only. |
| **D14 · Settings** | One versioned, audited document per tenant; tenant admin, `If-Match`; everything off by default, invite-only when on. RFC-039 §5. |
| **D15 · Mail** | A mail port with one SMTP adapter. Ticket notices go through the outbox and carry no ticket content. |
| **D16 · Client gate** | Only the session check sets the reserved client id `nava-portal`. It carries 50% of the tenant's request rate. |
| **D17 · Unique fields** | A ticket type with a unique field that outside users can write cannot be exposed to them. |
| **D18 · Limits** | RFC-039 §7, with three rules. **The per-address ceiling applies only to portal addresses, never to staff requests.** The cap is 2,000 codes a day per tenant, to new addresses; **refused addresses count toward it**. Known addresses are outside the cap and limited only by their own 10 a day, so a known customer always gets a code **unless an attacker has used up that address's 10 (RR3)**. **Past the cap, everyone sees the same answer and the same banner; only the mail differs**: known addresses get one, new ones do not. |

**ADR-001 changes.** *I2:* adds two platform-written sources: the external session row, and `portal_address` for pre-session steps only. *D26:* applies to staff. *A.3:* adds role `nava_portal` and policy `portal_address_lookup`. *A.4:* adds the D11 adapter.

**Phases.** R1 is D1 to D18, in the order D2; D1, D8, D9, D16, D17; settings, portal and emailed code; company sign-in; guests; notices. **Nothing is public until the floor is in and tested.** Phase 2: signed hand-over from a host application (amends ADR-007), the embedded widget, SAML, social sign-in, sharing, linking, phone codes. Scenarios and edge cases: RFC-039 §8.

## Context it rests on

- Keycloak 26.8.1 has no emailed-code sign-in, and emails are unique per realm (spike: `ADR-017/spikes/keycloak/`).
- Group sync re-reads a tenant's whole directory, which a million outside users would break.
- A list with the floor in the slow form took 38–166 ms, against 2–4 ms by index (`docs/data/records-list-indexes.md`).

## Consequences

- We own sign-in code: emailed codes, sessions and the OpenID Connect steps.
- Operators need an SMTP server, a wildcard address and certificate, and a proxy that overwrites client address headers.
- Migration is online. **There is no rollback after the first outside user:** the older version requires a Keycloak id on every principal. If something goes wrong, switch outside access off (D14) and fix forward.
- R1 does not serve 50,000 new people in an hour unless the operator first raises the new-address cap and the tenant's request rate (RFC-039 §7); staff are unaffected.

**Assumed until vknavaladi answers** (TICK-176): business customers first, no SMS, hard limits, invite-only, no social sign-in, and each installation's own mail server. These are R1's starting settings and order; another answer adds to or reorders the phases and does not undo D1 to D18.

## API test scenarios

Isolation tests CI-X1 to CI-X16 are in RFC-039 §12. Added in round 2: CI-X7 also runs **past the cap**, and CI-X14 also asks for `/operator` on a portal address.

Every operation: each documented status; invalid input writes nothing; a replay writes once; cross-tenant refused.

| Operation | Specific scenarios |
|---|---|
| `GET /portal/config` | 200 named fields only, never accepted domains. Unknown, retired, suspended and switched-off hosts: one identical 404. |
| `POST /portal/code` | 202, byte-identical for known, unknown, blocked, uninvited, and past the cap. 403 wrong or missing `Origin`. 429. Replayed bot proof refused. |
| `POST /portal/code/verify` | 200 sets the cookie. Wrong, expired, sixth try, another browser, another tenant's code: one identical 401, nothing written. Two at once: one principal. Pending: no cookie. |
| `GET /portal/sso/start`, `/callback/{connection_id}` (one per connection: E3-5) | 302. Wrong state, nonce or issuer, replay, started at B and finished at A, email outside accepted domains: refused, nothing written. |
| `POST /portal/guest`, `/guest/lookup` | 201, 200. Wrong, revoked and other-tenant codes: one identical 401. 429. |
| `POST /portal/logout` | 204; the cookie then gets 401. |
| `GET/PUT …/settings/external-access` | 200; 403 non-admin; 412 stale; 422 for D17 or an unknown field. Each switch off ends live sessions. |
| `/external-customers`, `/external-invitations`, `/external-users` | 200, 201; 403 non-admin; 404 another tenant's id. Disable: next request 401. |
| `POST …/claim`, `…/guest-code/revoke` | 200; one ticket moves, audited; second claim 401. |
| `/operator/portal-addresses`, `/external-connections` | 201; 401 non-operator; 409 taken host; 409 changing issuer or client id after use; 422 private address. |
| Every `/api/v1` operation, external caller | 403 unless marked; another's ticket 404; hidden field in a filter, sort or write refused; list counts match. `/operator` or `/in/v1` on a portal address: 404. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| RR1 | A customer's leaver keeps access up to 8 hours if only their own IdP knows | Solution Architect | A customer needs less |
| RR2 | A reassigned mailbox opens the previous owner's tickets | Solution Architect | A tenant with sensitive tickets |
| RR3 | An attacker can use up one person's 10 daily codes | Security reviewer | First report |
| RR4 | Typing an address reveals that its company has a connection here | Solution Architect | A tenant objects |
| RR5 | A compromised `nava-portal` can act as any outside user, never as staff, and exposes connection secrets | Security reviewer | A regulated-data tenant |
| RR6 | We own sign-in code | Technical Lead | Passwords or a second factor are requested |
| RR7 | Every abandoned guest leaves a permanent principal row | Solution Architect | 1 million in one tenant |
| RR8 | Per-address limits are per replica, and people behind one address share one | Technical Lead | Shared limiter, or a report |

## Rejected options

| Option | Why |
|---|---|
| Outside users in today's Keycloak realm | Group sync would re-read them all; one email cannot be staff at one tenant and customer of another. |
| One Keycloak realm per tenant | Same sync problem; emailed codes need a Java plug-in; guests need our own code anyway. |
| One extra realm as a relay | Tested: a second tenant's first sign-in in the same browser can leave a stuck account (409). Reconsider for SAML. |
| Passwords | The emailed code does the job with no secret to store. |
| Emailed link | Mail scanners open links; a forwarded link signs in a stranger. |
| A sibling table to `principals` | 17 foreign keys point at `principals`. |
| Adding D8's limit later, when the query text is written | Counts would include other people's tickets. |

**Dissent:** none.

## Annex: new policies, word for word

`T` is the standard tenant predicate. All but `portal_address_lookup` are pinned in `PinnedTenantPolicies()`; that one is in `AllowList()`. Ordinary tenant policies on new tables are not listed.

| Table | Policy | For, to | Predicate |
|---|---|---|---|
| `principals` | `principals_select` (changed) | SELECT, `nava_app`, `nava_worker` | `T` (group sync removed; ordinary, so not pinned) |
| `principals` | `principals_groupsync_select` | SELECT, `nava_groupsync` | `T AND kind <> 'external'` |
| `principals` | `principals_insert` (changed) | INSERT, `nava_groupsync` | check `T AND kind <> 'external'` |
| `principals` | `principals_update` (changed) | UPDATE, `nava_groupsync` | using and check `T AND kind <> 'external'` |
| `principals` | `principals_external_select` | SELECT, `nava_portal` | `T AND kind = 'external'` |
| `principals` | `principals_external_insert` | INSERT, `nava_portal` | check `T AND kind = 'external'` |
| `principals` | `principals_external_update` | UPDATE, `nava_app` (`enabled`, `email`, `display_name`) | using and check `T AND kind = 'external'` |
| `portal_address` | `portal_address_lookup` | SELECT, `nava_portal` (`host`, `tenant_id`) | `retired_at IS NULL` |

**Erasure's `DELETE` on `external_identity` and `external_session` belongs to `nava_erasure`.** Tables, other grants and indexes: RFC-039 §3.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** X2 (change cost): opening a tenant to outside users is settings only, with zero code and zero tenant DDL. Today it is not possible.
2. **Pain points:** avoids CP-SF-06 (D8 and I1 stop a policy change opening other people's tickets). Risks repeating CP-SF-02, because D18 adds limits: they are published, equal at every tier and refused with a typed error, but not yet sized from a measurement. Owner: Technical Lead. Revisit at the first pilot.
3. **Measured by:** M-X2 (planned).
4. **Parity:** I1, I3, I4 and I6 to I9 unchanged; I2 gains two sources, reviewed by Security; I5 strengthened by D8.
