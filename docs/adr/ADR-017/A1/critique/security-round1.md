<!-- Archived from TICK-1877 comment 01a2b7ec-eb68-7304-9922-9d53659db439, 2026-12-27T14:34:47Z. Mention links are shown as plain names. -->

**Security review of RFC-059, round 1: the read floor is sound, but four things must change first.** None is exploitable today, because nothing here is built.

I read the RFC against the code: `main` at `f9db7ace`, and the S72 branch at `d41ccf76` for the guest floor. I ran no tests.

## Your four questions

| Question | Ruling |
|---|---|
| **1. New code every 24 hours for managers?** | **Yes**, for company tickets only. See B1. |
| **2. Is the clear-only trigger enough?** | **No.** The database should also check the company on create and when the requester changes. See B2. |
| **Is the delay after a manager leaves safe?** | **8 hours after company sign-in: yes**, I accept it. **7 days after an emailed code: no.** See B1. |
| **Must today's two problems be fixed first?** | **Comments:** no, but the fix must ship in the same PR as the new floor, in `AddComment` itself. Today only the requester can read the ticket, so it's harmless. **Removed domains:** yes, before any ticket can be stamped. It's a separate fix and can start now. See B4. |

## Blocking

**B1 · A manager who left can keep reading for 7 days, or with no limit (Medium)**
- **Attack:** Ana leaves Acme with her browser still signed in. She reads every shared Acme ticket, including new ones, for up to 7 days. Acme can't stop it, because only the tenant's administrator can remove her.
- **The 7 days is also not a real limit.** It assumes her mailbox closes. If she was invited at a private address, she can request new codes for ever.
- **Fix:** set `K` in `checkSQL` only if one of these holds:
  - she signed in through that company's own connection;
  - she used an emailed code, the session is under 24 hours old, and her address is at a domain that company has now.
- Otherwise she sees only her own tickets, and the page offers a new code. `checkSQL` already reads the session, domain and connection rows, so this needs no new table.
- **Cost:** a person invited at a private address can't be a manager. If the owner wants that, record it as a risk with no time limit.
- **Test:** an emailed-code session at 23 and 25 hours; a private address; a domain removed mid-session.

**B2 · One bug in our code could show a ticket to the wrong company (Medium)**
- **Attack:** a create or workflow path stamps Globex's ticket with Acme's id. The foreign key accepts it, since both belong to one tenant, and row-level security doesn't separate companies. Acme's manager reads it.
- `nava_app` and `nava_worker` may both insert any column of `records`, so nothing below the code stops this.
- **Fix, in one trigger that acts only on stamped rows:**
  - **Create:** refuse a stamp unless the requester has an identity in that company.
  - **Requester changed:** clear the stamp if the new requester isn't in that company.
- The second rule also removes §6's unsafe rollback, because older code could no longer leave a stale stamp. The lookup can use the existing index `external_identity_principal`. Spike case 4 should include its cost.
- **Test:** add both to CI-C10, as `nava_app` and as `nava_worker`.

**B3 · Correcting a wrong company doesn't stop the exposure (High once sharing is on)**
- **Attack:** Bob works at Globex but was matched to Acme by a shared domain (RR22). The administrator moves him to Globex. By §4 his tickets "stay with the old company's managers", so Acme's manager keeps reading them. Removing the wrong domain doesn't help either.
- The RFC gives no direct way to unshare a ticket. What's left is switching off all of Acme's sharing, or moving the ticket to another requester and back.
- **Fix:**
  - Moving a person, or removing a domain, must ask: keep the existing tickets shared, or unshare them. The default is unshare.
  - Staff can also unshare one ticket. Each cleared ticket gets its audit entry.
  - If tickets stay shared, the notice must follow **the ticket's stamp**, not Bob's current company. Otherwise he replies on an old ticket without knowing Acme can read it.
- **Test:** extend CI-C4 with a correction: Acme's manager gets 404 on Bob's old tickets.

**B4 · The removed-domain fix misses people already affected, and clears too much (Medium)**
- **Attack:** Acme's domain is removed before the fix ships, and Bob is approved again. He still has Acme's `customer_id`. Sharing goes on later, and his new tickets are stamped for Acme.
- **Fix, existing rows:** a migration clears the company of anyone whose domain that company no longer has. It skips people with a personal invitation naming that company.
- **Fix, scope:** `removedDomainSQL` selects by domain only. As §4 is worded, removing `acme.com` would also clear someone at `acme.com` who was invited to Globex. Limit it to people whose `customer_id` is the company being edited.
- **Test:** add both cases to CI-C8.

## Non-blocking

- **Tickets staff raise for a customer:** N3 is unclear on whether they are stamped. The customer never saw the notice on the form, so I'd stamp only tickets the requester raised.
- **Company sign-in people:** `PUT /external-users/{id}/customer` should refuse a company other than their connection's own.
- **Two identities for one person:** the schema allows them to name different companies, though today's code never creates that. Make `(tenant_id, principal_id)` unique on `external_identity`, or define which one counts.
- **History:** the stamp becomes an audited column, so its changes must be hidden from outside users. Add this to CI-C11.

## Confirmed by reading

- **A tenant's rule can't widen the floor.** `floor` and `oneBranch` keep it whole and outside the OR. Counting "requester is me" as true (`P′`) only affects rows the floor already allows.
- **Field lists don't depend on who the requester is,** so a manager gets the same fields. `dropPeopleFields` already removes a colleague's id.
- **Removing access works on the next request,** because `K` is worked out in the per-request session check.
- **Guests stay out:** they have no company, so no stamp and no manager mark.
- **The tenant wall holds:** every new key starts with `tenant_id`.

If the owner chooses "everyone", B1 needs a new ruling, because the 24-hour code would then apply to every customer.

RESULT: DONE
VERDICT: CHANGES
