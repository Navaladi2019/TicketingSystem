---
type: adr-erratum
id: ADR-017-E1
title: "Erratum E1 to ADR-017: refused sign-in requests no longer use up the daily code limit, a guest code always belongs to one ticket, and six gaps in the screens and API are closed"
status: ACCEPTED
date: 2026-12-11
issue: TICK-176
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D5, D6, D9, D11, D12, D17, D18"
source: "The Product Manager's critique on TICK-176, 2026-12-10 16:53 UTC"
---

# ADR-017 erratum E1: fixes from the product review

**Status: ACCEPTED** on 2026-12-11 by the Solution Architect. The Technical Architect and the Security & Multi-Tenancy Reviewer asked for three fixes between them, and approve with those in; all are.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

> **Corrected by [[ADR-017-E3-company-sign-in-steps]]** (ACCEPTED 2026-12-24): E1-8, E1-9 and E1-10, for company sign-in.
>
> **Corrected by [[ADR-017-E4-which-ticket-a-guest-code-opens]]** (ACCEPTED 2026-12-25): E1-5 and E1-6, for guests.

## In plain words

- **What changes:** strangers sending junk sign-in requests can no longer stop new people at a customer company from getting the codes we email them to sign in. A guest (someone who raises one ticket without giving an email) gets a secret ticket code, which now always opens exactly one ticket. Several screens and messages that were left vague are now spelled out.
- **Why:** the product review found that 2,000 junk requests could use up a whole day's codes. It also found that a guest whose connection dropped could be left holding a code that opens nothing.
- **What you'll see when it's done:** flood the support page with junk addresses, and a new person from a company the administrator has accepted still gets a code. Someone waiting for approval sees "waiting for approval", and gets an email when it comes.
- **Codes used below:** D-numbers, RR1 to RR8 and other terms are those of [[ADR-017-outside-users]]. *New address* = one that is neither an active outside user nor invited. *Eligible* = the tenant's settings let it sign in: its domain is accepted, or registration is open. *Tenant* = an organisation that uses our product. P1 and P2a to P2c = the Product Manager's findings. *Challenge row* = our stored record of one code request. *Lookup* = a guest entering their code to see their ticket. *Claim* = a signed-in person entering a guest's code to move that ticket into their own account. `nava-portal` = the new sign-in service; `nava-core` = the existing API. R1 = the first release. [[ADR-007-A2-requester-widget-v2]] = our embedded widget. *Competitive Gate* = ADR-017's closing section. E1-*n* = this erratum's rules.

## The rules

| # | Corrects | Rule |
|---|---|---|
| **E1-1** | D18 (P1) | **Only codes mailed to eligible new addresses count toward the 2,000 a day.** Refused requests no longer count. **The automatic banner is dropped**, because any banner tied to a count reveals who is a customer. Instead every code screen always says: "No code after a few minutes? Try again later or contact support." **Every request still writes a challenge row**, so response times match; the bot check, the per-network-address ceiling and the 24-hour purge bound those rows. |
| **E1-2** | D10, D18 | **A per-address limit (1 a minute, 10 a day) gives the same 202 as success, with no mail.** Only the per-network-address ceiling gives 429. |
| **E1-3** | D12 (P2b) | **One code, one ticket.** `POST /portal/guest` makes the guest, a 1-hour session and the code, in a new identity state `unused`. The session check lets an `unused` guest through. `createRecord`, in the ticket's own transaction, claims its idempotency key, then changes `unused` to `active` with one conditional update, then takes a ticket number. No row changed is 409 `guest_ticket_exists`; a retry with the same key returns the first ticket. Lookup and claim refuse an `unused` code. The page holds the code in memory and shows it only after the ticket exists. If the tab is lost in between, staff reissue the code (E1-5). |
| **E1-4** | D12 (P2a) | **A guest gets no mail in R1, and the page says so before they submit.** An uninvited person on an invite-only portal is refused by email, but may be a guest if guests are on. A tenant that wants to notify the public sets registration to open. Mail to an unregistered guest is phase 2. |
| **E1-5** | D12 (P2c) | **Reissue:** `POST /api/v1/records/{entity}/{id}/guest-code`, for staff who may write that ticket, only if its requester is a guest (else 409 `not_a_guest_ticket`). 201 with a new code, audited without it. **Reissue and revoke delete that guest's sessions in the same transaction**, and the old code dies. The new code is never stored in the idempotency table: a replay is 409 `code_already_issued`. **Claim:** `POST /api/v1/guest-tickets:claim` with `{code}` replaces `/records/{entity}/claim`, and returns the ticket's type, id and number. A wrong, dead or used code is 404, not 401, because the person is signed in. `nava-core` holds the same code key as `nava-portal`. **Only the session check sets a caller's identity id and sign-in method**, which `createRecord` and claim read. |
| **E1-6** | D9, D17 | **The operations marked `x-nava-external`** are in the table below. No others. A ticket type with no requester field cannot be exposed: its tickets would have no owner. |
| **E1-7** | D9 | **No staff identity in any answer.** Every person id but the caller's own is null: `author_id` and `actor_id` stay required but become nullable. A label is added: the tenant's support name if the author is staff, "Guest" for an earlier guest's replies. History drops every entry with nothing visible in it, **before** paging, so a short page gives nothing away. A ticket's `version` and `updated_at` still move when staff change something hidden (RR10). |
| **E1-8** | D5, D15 | **Waiting for approval.** A correct code for a `pending` person returns 200 `{"status":"pending"}` and no cookie; company sign-in lands on the same screen. This reveals nothing, because they have just proved who they are. Approval sends one mail, "you can now sign in", if their address is proven. |
| **E1-9** | D6, D11 | **`GET /portal/config` returns only:** tenant name, support contact, terms and privacy links, consent text and version, banner, whether emailed code and guest are on, and the sign-in buttons. **Buttons** (`id`, label) are connections marked `listed`; the database refuses `listed` on one that belongs to a customer company. **`GET /portal/sso/start?connection=<id>`** accepts any enabled connection of that tenant, so a host application can link straight to it. Any other id is 404. **It takes no return address**, so it can never redirect elsewhere. The banner is the outage notice a tenant posts itself. The theme still loads after sign-in. |
| **E1-10** | RFC-039 §5 | **Consent is stored.** New tenant table `external_consent`, PK `(tenant_id, identity_id, version)`, plus `accepted_at`. `nava_portal` inserts, `nava_app` reads, `nava_erasure` deletes. If the tenant has a consent text, sign-in and guest start must send its current version, else 422 `consent_required`. That is checked before the code, so it costs no try and is the same for every address. |
| **E1-11** | D6 | **A portal address also refuses `/api/v1/operator`, with 404**, matched on the cleaned path, so `//` or an encoded slash cannot get past. ADR-017 named `/operator`, but that is not the real path. |

### Operations open to outside users in R1

| Operation | Limit |
|---|---|
| `getMe` | Own id and name, and the tenant's name and time zone. No groups, no sign-in provider. |
| `listEntityTypes`, `getEntityType`, `getEntityTypeCapabilities` | Exposed types only; only fields they may see or write, in the schema, layout and categories alike. |
| `listRecords`, `getRecord`, `createRecord` | Own tickets (D8); listed fields (D9). |
| `listRecordComments`, `addRecordComment`, `getRecordHistory` | Public comments only; E1-7. |
| ADR-007-A2's two `transitions` operations and its theme read, when built | Own tickets: reopen and cancel. |
| `claim` (E1-5) | Signed-in people, not guests. |

`patchRecord` is not open: an outside user corrects a ticket by replying. **The ADR-007-A2 widget stays staff-only until phase 2.**

## Checked in the code, no change needed

- **Staff can move a ticket to an outside user.** `requester_id` is an ordinary audited field with a foreign key to `principals`, so it accepts an external one, wherever the type maps it and the field mask allows. There is no person search, so in R1 a tenant admin finds the id under `/external-users`.
- **Outside tickets have no org unit**, because ADR-010 D8 copies the requester's. Staff whose access is *only* by org unit will not see them. The tenant gives those staff a group rule, or a workflow step sets the unit. The new settings screen will warn about this.

## Two statements corrected

- **The Competitive Gate's "settings only".** Adding a company's sign-in needs the operator in R1. The result is still PASS: everything else is settings, with zero code.
- **ADR-017 says another answer to vknavaladi's open business choices "does not undo D1 to D18".** That stands, but two answers need a design amendment first: *B2C first* (signed hand-over, widget) and *text messages in R1*.

## Tests added

| # | Test |
|---|---|
| CI-X17 | 2,000 refused requests, then an eligible new address: mailed. At 1,999 junk requests, at 1,999 eligible ones, and past the cap: a refused, an eligible, an invited and an active address get the same answer, page and rows written; only the mail differs. Asking twice in a minute: the same 202. |
| CI-X18 | The create fails: the code opens nothing, and a retry makes one ticket. Two creates at once: one ticket. After a reissue or revoke, the old session gets 401. A reissued code never appears in `idempotency_keys`, logs or audit. |
| CI-X19 | The marked operations equal E1-6's list exactly. No staff id, name or empty history entry in any answer, and no short history page. A claimed ticket's guest replies are not labelled as staff. `getEntityType` names no hidden field. |
| CI-X20 | Pending: 200, no cookie. Old or missing consent: 422, and no try is used. A company's connection cannot be `listed`. `/api/v1/operator/tenants` on a portal address, also as `//api` or with `%2f`: 404. |

## Risks accepted

**RR9 (Low, owner Technical Lead):** where anyone, or any address at an accepted domain, may register, an attacker can still invent 2,000 *eligible* addresses and use up the day's codes for other new people. Active and invited people are unaffected. They can also fill 1,999 of them, then learn about one address a day by seeing whether their own next code arrives. Revisit at the first report.

**RR10 (Low, owner Technical Lead):** an outside user can tell that staff changed *something* on their ticket, from its version and time of change. They cannot see what or who. Revisit if a tenant objects.

## Rejected

| Option | Why |
|---|---|
| A banner at 2,000 requests, however counted | Leaving out customers reveals them; counting everyone shows it every busy day at a large tenant. |
| Create the ticket inside `nava-portal` | It would need ticket access, which D4 forbids. |
| Mail a guest who has not registered | It needs a second proof step and stores an address that is not an account. |

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** X2 (change cost), as in ADR-017: letting outside users in is settings only, except that the operator adds each company's sign-in in R1.
2. **Pain points:** avoids CP-SF-06, because E1-6 and E1-7 list exactly what outside users may reach. CP-SF-02 stays an accepted risk as in ADR-017: the 2,000 a day is not yet sized from a measurement, but refused requests no longer use it up. Owner: Technical Lead. Revisit at the first pilot.
3. **Measured by:** M-X2 (planned).
4. **Parity:** I1 to I9 unchanged.
