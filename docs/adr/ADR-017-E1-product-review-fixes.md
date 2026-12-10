---
type: adr-erratum
id: ADR-017-E1
title: "Erratum E1 to ADR-017: refused sign-in requests no longer use up the daily code limit, a guest code always belongs to one ticket, and six gaps in the screens and API are closed"
status: PROPOSED
date: 2026-12-11
issue: TICK-176
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D5, D6, D9, D11, D12, D18, Annex"
source: "The Product Manager's critique on TICK-176, 2026-12-10 16:53 UTC"
---

# ADR-017 erratum E1: fixes from the product review

**Status: PROPOSED.** Awaiting the Technical Architect and the Security & Multi-Tenancy Reviewer.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

## In plain words

- **What changes:** strangers sending junk sign-in requests can no longer stop a customer company's new staff from getting their emailed codes. A guest's secret code now always opens exactly one ticket. Several screens and messages that were left vague are now spelled out.
- **Why:** the product review found that 2,000 junk requests could use up a whole day's codes. It also found that a guest whose connection dropped could be left holding a code that opens nothing.
- **What you'll see when it's done:** flood the support page with junk addresses, and a new person from an accepted company still gets a code. Someone waiting for approval sees "waiting for approval", and gets an email when it comes.
- **Codes used below:** D-numbers, RR-numbers and other terms are those of [[ADR-017-outside-users]]. *New address* = one that is neither an active outside user nor invited. *Eligible* = the tenant's settings allow it to sign in. E1-*n* = this erratum's rules.

## The rules

| # | Corrects | Rule |
|---|---|---|
| **E1-1** | D18 (P1) | **Two daily counters per tenant.** `asked` counts every request from a new address, refused or not. `sent` counts only codes mailed to eligible new addresses. **The 2,000 mail cap is on `sent`. The banner depends on `asked` alone**, at 2,000. One shared counter let refused requests use up the mail. A banner driven by `sent` would reveal which addresses are eligible. The banner says codes may be late or not arrive today. Past 2,000 `asked`, refused addresses get no challenge row. |
| **E1-2** | D10, D18 | **A per-address limit (1 a minute, 10 a day) gives the same 202 as success, with no mail.** Only the per-network-address ceiling gives 429. |
| **E1-3** | D12 (P2b) | **One code, one ticket.** `POST /portal/guest` makes the guest, a 1-hour session and the code, in state `unused`. The session check lets an `unused` guest through. `createRecord` locks that identity and sets it `active` in the ticket's own transaction. A second create is 409 `guest_ticket_exists`; a retry with the same `Idempotency-Key` returns the first ticket. Lookup and claim refuse an `unused` code. The page shows the code only after the ticket exists. Unused guests are retired after an hour. |
| **E1-4** | D12 (P2a) | **A guest gets no mail in R1, and the page says so before they submit.** An uninvited person on an invite-only portal is refused by email, but may be a guest if guests are on. A tenant that wants to notify the public sets registration to open. Mail to an unregistered guest is phase 2. |
| **E1-5** | D12 (P2c) | **Reissue:** `POST /api/v1/records/{entity}/{id}/guest-code`, for staff who may write that ticket: 201 with a new code, the old one dead, audited without the code. **The code is never stored in the idempotency table:** a replay is 409 `code_already_issued`. **Claim:** `POST /api/v1/guest-tickets:claim` with `{code}` replaces `/records/{entity}/claim`. It returns the ticket's type, id and number. |
| **E1-6** | D9 | **The operations marked `x-nava-external`** are in the table below. No others. |
| **E1-7** | D9 | **No staff identity in any answer.** Any person id but the caller's own is removed, in comments, history and fields. Staff show as the tenant's support name. History leaves out every entry with nothing visible in it; today it lists such entries empty, which would show that staff did something hidden. |
| **E1-8** | D5, D15 | **Waiting for approval.** A correct code for a `pending` person returns 200 `{"status":"pending"}` and no cookie; company sign-in lands on the same screen. This reveals nothing, because they have just proved who they are. Approval sends one mail, "you can now sign in", if their address is proven. |
| **E1-9** | D6, D11 | **`GET /portal/config` returns only:** tenant name, support contact, terms and privacy links, consent text and version, banner, whether emailed code and guest are on, and the sign-in buttons. **Buttons** (`id`, label) are connections marked `listed`; the database refuses `listed` on one that belongs to a customer company. **`GET /portal/sso/start?connection=<id>`** accepts any enabled connection of that tenant, so a host application can link straight to it. Any other id is 404. The theme still loads after sign-in. |
| **E1-10** | RFC-039 §5 | **Consent is stored.** New tenant table `external_consent`, PK `(tenant_id, identity_id, version)`, plus `accepted_at`. `nava_portal` inserts, `nava_app` reads, `nava_erasure` deletes. If the tenant has a consent text, sign-in and guest start must send its current version, else 422 `consent_required`. That is checked before the code, so it costs no try and is the same for every address. |
| **E1-11** | D6 | **A portal address also refuses `/api/v1/operator`, with 404.** ADR-017 named `/operator`, but that is not the real path. |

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
- **Outside tickets have no org unit**, because ADR-010 D8 copies the requester's. Staff whose access is *only* by org unit will not see them. The tenant gives those staff a group rule, or a workflow step sets the unit. The settings screen warns about this.

## Two statements corrected

- **The Competitive Gate's "settings only".** Adding a company's sign-in needs the operator in R1. The result is still PASS: everything else is settings, with zero code.
- **"Another answer … does not undo D1 to D18"** stands, but two answers need a design amendment first: *B2C first* (signed hand-over, widget) and *text messages in R1*.

## Tests added

| # | Test |
|---|---|
| CI-X17 | 2,000 refused requests, then an eligible new address: mailed. Any mix of refused and eligible requests shows the banner at the same count. Asking twice in a minute: the same 202. |
| CI-X18 | The create fails: the code opens nothing, and a retry makes one ticket. Two creates at once: one ticket. A reissued code never appears in `idempotency_keys`, logs or audit. |
| CI-X19 | The marked operations equal E1-6's list exactly. No staff id, name or empty history entry in any answer. `getEntityType` names no hidden field. |
| CI-X20 | Pending: 200, no cookie. Old or missing consent: 422, and no try is used. A company's connection cannot be `listed`. `/api/v1/operator/tenants` on a portal address: 404. |

## Risk accepted

**RR9 (Low, owner Technical Lead):** where anyone, or any address at an accepted domain, may register, an attacker can still invent 2,000 *eligible* addresses and use up the day's codes for other new people. Active and invited people are unaffected. Revisit at the first report.

## Rejected

| Option | Why |
|---|---|
| A separate cap for refused requests, banner when either is reached | The order in which the caps fill reveals which addresses are eligible. |
| Create the ticket inside `nava-portal` | It would need ticket access, which D4 forbids. |
| Mail a guest who has not registered | It needs a second proof step and stores an address that is not an account. |
