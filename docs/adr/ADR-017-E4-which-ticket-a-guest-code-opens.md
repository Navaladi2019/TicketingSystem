---
type: adr-erratum
id: ADR-017-E4
title: "Erratum E4 to ADR-017: a guest's code opens only the ticket that guest raised, even when staff have named the guest on other tickets, and staff can replace the code only from that ticket"
status: ACCEPTED
date: 2026-12-25
issue: TICK-1637
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D8, D12; [[ADR-017-E1-product-review-fixes]] E1-5, E1-6; [[ADR-017-E2-cleanup-audit-admin]] E2-4; RFC-039 §4 (claim)"
source: "The UX Design Lead's question 3 and the Technical Lead's proposal on TICK-1637, 2026-12-25"
---

# ADR-017 erratum E4: which ticket a guest's code opens

**Status: ACCEPTED** on 2026-12-25 by the Solution Architect. The Security & Multi-Tenancy Reviewer approved it and the Technical Architect found nothing blocking; their additions are in. No dissent.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

## In plain words

- **What changes:** a guest (someone who raises one ticket without giving an email) gets a secret code. That code now opens the ticket they raised and nothing else, even if staff later name the same guest as the person asking on other tickets. Staff can replace a lost code only from the ticket it opens.
- **Why:** the design promised one ticket per code, but its access rule would have shown the guest every ticket in their name. It would also have let a staff member get a code to a ticket they aren't allowed to open.
- **What you'll see when it's done:** raise a ticket as a guest, then have staff put that guest on a second ticket. The code still opens the first ticket only. On the second one, staff who try to replace the code are told that it has none.
- **Codes used below:** D-numbers are rules of [[ADR-017-outside-users]]: D4 = the sign-in service can't read tickets, D8 = outside users see only tickets they are the requester of, D12 = the guest rule. E1-*n* and E2-*n* = rules of [[ADR-017-E1-product-review-fixes]] and [[ADR-017-E2-cleanup-audit-admin]]; E4-*n* = this erratum's. *Tenant* = an organisation that uses our product. *Requester* = the person a ticket is for (`requester_id`); staff can change it. *Creator* = who raised it (`created_by`); no database role may change it. *Outside user* = anyone who isn't the tenant's staff. *Floor* = the condition D8 adds to every access rule for an outside user. *Lookup* = a guest enters their code and gets a session. *Claim* = a signed-in customer enters a guest's code to move the ticket into their own account. *Reissue* = staff replace a lost code; *revoke* = staff cancel it. *Exposed* = the administrator lets outside users see that ticket type. *Live* = E2-4's test: the ticket can still change state, or changed in the last 30 days. `getMe` = the call that tells the page who is signed in. `nava-core` = our existing API, and `nava_worker` = the workflow worker's database role. `external_identity` = the table of how each outside user signs in; a guest's row is `unused` until their ticket is saved, then `active`, and `retired` once claimed. *Access explainer* = the administrator's tool that shows why someone can or can't open a ticket. [RFC-039](ADR-017/rfc/RFC-039-outside-users.md) = the proposal behind ADR-017. *Method* = how someone signed in: `email`, `oidc` (their company) or `guest`. S72 = the guest story; P17-17 and P17-18 = its server and page tasks. CI-X*n* = tests, RR*n* = accepted risks.

## The rules

**The guest's ticket** is the one record whose `created_by` **and** `requester_id` are both that guest. There is never more than one: E1-3 lets a guest create once, and workflows today only update tickets. If a later workflow step creates tickets, its story must keep a guest from being the creator, with a test. There is none before the guest's ticket is saved, or once staff have made someone else the requester.

| # | Corrects | Rule |
|---|---|---|
| **E4-1** | D8 | **For a guest, the floor is `requester_id = me AND created_by = me`.** It applies wherever D8's does: lists and their counts, one ticket, comments, history, linked tickets and state changes. Customers keep D8 as it is. |
| **E4-2** | E1-6 | **`getMe` tells the page which ticket.** For a guest it adds `guest_ticket`: `{entity_type, id, number}`, or null while they are `unused`. For everyone else the field is absent. |
| **E4-3** | E2-4 | **The code works while the guest's ticket is of an exposed type and live.** Other tickets naming the guest no longer count. When this stops being true, an `active` guest's next request gets 401 and their session is deleted, as in E2-4. |
| **E4-4** | E1-5, RFC-039 | **Claim moves the guest's ticket only:** its `requester_id` becomes the claimant and `created_by` stays. If there is none, 404, as for a revoked or claimed code. |
| **E4-5** | E1-5 | **Reissue and revoke work only on the guest's ticket.** On any other, including one that names the guest as requester, 409 `not_a_guest_ticket`. **The guest's `external_identity` must also be `active`, else the same 409,** so a claimed code can't come back to life if staff later make the guest the requester again. Revoke leaves the row `active` with a code that nothing matches, so staff can still reissue. The check for permission to write the ticket still comes first, with the answers `patchRecord` gives: 404 for a ticket the caller can't see, 403 for one they can't change. |

### Details the server task needs

- **Both conditions stay outside the OR.** A list for an outside user is `requester_id = me AND (rule 1 OR rule 2 …)`. For a guest it is `requester_id = me AND created_by = me AND (rule 1 OR rule 2 …)`. `oneBranch` in `internal/authz/plan.go` assumes the floor is one condition: given two, it can move `created_by` inside the OR, and the list then shows every ticket in the guest's name. The security reviewer reproduced this. Build the guest's floor as one marked unit, never split; a rule with no condition must still come down to the floor alone.
- **Telling a guest apart.** The floor reads the sign-in method that the session check puts on the caller (E1-5). `email` and `oidc` get D8's floor. **`guest`, and any missing or unknown method, get E4-1's**, so a forgotten value shows less, never more. Two callers are built without a session, both by `PrincipalOf`, which must read the method from `external_identity`: the access explainer's, and the one a workflow step tests an access rule for (`TestPolicyRef`). Each outside user has one row, because identities are never linked (D3), and its method never changes, so the row's state doesn't matter here. If there is no row, or rows disagree, use the guest's floor.
- **`created_by` joins the row the access check reads** (`authz.Row`), the columns the floor may use, and `policyTestRecordSQL`, which reads the ticket for that workflow step. It does not become a column that a tenant's own access rules can name.
- **Creating the ticket needs no exception.** The new row already names the guest as creator and requester when the write check runs. A second create is still 409 `guest_ticket_exists`, and a replay still returns the first ticket (E1-3).
- **One query.** E2-4's function adds `created_by = me` to its query and also returns the ticket's type, id and number, which `getMe` uses. It still walks the `records_list_requester` index, so there is no new index or column.
- **One small migration, in P17-17.** `TestPolicyRef` runs as `nava_worker`, which can't read `external_identity` today. The migration adds `nava_worker` to the `external_identity_select` policy, and `db/grants.yaml` gives it SELECT on `tenant_id`, `principal_id` and `method` only. It never gets `subject`, which holds the code's hash. Reissue and revoke also need `subject` added to `nava_app`'s UPDATE columns on that table, which are only `state` today. The migration ships in the same PR as E4-1: without it that step fails, or wrongly says no for customers.
- **When staff change the requester,** the code stops (E4-3). If they make the guest the requester again, the same code works again under E4-3's conditions, unless it was replaced, revoked or claimed.

### Why E4-5 matters

Sam works for the tenant and may edit hardware tickets, but can't open complaints. A guest raised a complaint. Under E1-5, Sam could make that guest the requester of a hardware ticket, reissue "its" code, and open the complaint with it. Both tickets are in one tenant, so no tenant's data reaches another. Nothing is live, because guests aren't built.

## What the screens need

| Screen (TICK-1637) | Change |
|---|---|
| Support page, after lookup, and "Open my ticket" on Already raised | None drawn. The page calls `getMe`, then opens `guest_ticket`. A 401 from that `getMe` is "This code no longer works". |
| Console / Ticket / Guest code, not a guest | The button also shows when the requester is a guest who raised a different ticket, so the reason must cover that: "A ticket code opens only the ticket the guest raised. This ticket's requester didn't raise it as a guest, or it has moved to someone's own account." |
| Console / Ticket / Guest code, ticket finished | The reason must also cover a ticket type that was taken off the support page: "INC-0412 is finished and hasn't changed for 30 days, or this type of ticket is no longer on the support page. Its ticket code has stopped." |

## Tests

All ship with P17-17, except the last, which is P17-18's.

| # | Test |
|---|---|
| CI-X29 (new) | A guest raises ticket A; staff make the guest requester of B, of the same type and then of another exposed type. As the guest: the list and its count hold A only; B, its comments, history and state changes are 404; A linked to B doesn't show B; `getMe` names A. **The list and its count run with two read rules, "the requester" and "everyone", in both orders,** and agree with opening B directly. The workflow step says yes for a customer on a ticket staff raised, and no for the guest on B. `nava_worker` can't read `subject`. A caller with no method gets the guest floor, and the explainer agrees with the API. A customer who is requester of a ticket that staff created still sees it. |
| CI-X11 (extended) | Claim moves A and leaves B alone. With A given to someone else: 404, nothing written. |
| CI-X18 (extended) | Reissue and revoke on B: 409, nothing written, and A's code and sessions still work. Someone who may write B but not A gets no code from either. After a claim, staff make the guest the requester of A again: reissue is 409 and the old code stays dead. After a revoke, reissue gives a working code. |
| CI-X23 (extended) | A finished 31 days ago while B is open: the code has stopped. A given to someone else: 401; given back: the code works. |
| Browser | After lookup the page opens A, with B present. |

## Risks accepted

**RR16 (Low, owner Solution Architect):** a guest can't see other tickets that staff put in their name, and nothing tells staff so. If the guest claims their ticket, those others stay with the retired guest. Staff can make the customer's account the requester instead. Revisit at the first report.

**RR17 (Low, owner Solution Architect):** staff who reissue a code keep it after they lose access to the ticket, for example when it moves to a team whose tickets they can't open. They could then read later public replies, reply as the guest, or claim the ticket into a customer's account. This comes from E1-5. It is one ticket, the reissue is audited under their name, the guest's own code stops working, and staff can revoke the new one. Revisit at the first report, or when a tenant moves sensitive guest tickets between teams.

## Rejected

| Option | Why |
|---|---|
| Show the guest every ticket in their name | Whoever holds or finds one code would see them all, and E4-5's hole would remain. |
| Refuse to make a guest the requester of another ticket | Every write path, workflows included, would need the check, and staff could no longer log a guest's second problem under their name. |
| Store the ticket's id on `external_identity` | It needs a new column, a foreign key set before its ticket exists, and a second copy of what `created_by` already says. |
| Let lookup return the ticket | `nava-portal` would need to read tickets, which D4 forbids. |

## Competitive Gate (ADR-008)

**Result:** N/A. E4 narrows who can see a ticket inside ADR-017 and adds no limit a tenant is sold. Parity: I1 to I9 unchanged.
