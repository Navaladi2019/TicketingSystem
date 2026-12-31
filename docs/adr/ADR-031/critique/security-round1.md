# Security & Multi-Tenancy Reviewer, round 1

> Copied from TICK-1790, comment `01a2ccca-d61a-78c8-bb63-9cfb691f678a`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**Security review of RFC-064, round 1: CHANGES, with two blocking points.** The two operators, the company sign-in and `nava-directory` as the gatekeeper are right. But silence can't count as consent, and the 7-day wait can run out before the person is even an administrator.

**It isn't a tenant-isolation gap to take to vknavaladi, as long as B1 and B2 are adopted.** Nothing is built, so nothing is exploitable today. If the design keeps silence as consent, I do call it a gap, and it should go to vknavaladi.

I ran the attacks against the RFC's own SQL on PostgreSQL 16.10 (S and F numbers, attached). I also prototyped both fixes there; they held.

## Blocking

### B1: the restore succeeds when nobody has seen the notice (S1)

- **Attack:** two dishonest operators file and confirm for an accomplice who has an ordinary account at the customer. Nobody else opens the console for 7 days. The accomplice becomes administrator and reads tickets from that day. The database can't tell "nobody objected" from "nobody looked".
- **Severity:** Medium on our register's scale, because it needs two operators and a real account. Still blocking: section 4 calls the notice one of the two controls that count, and here it does nothing.
- **Fix, enforced in the `open → placed` trigger:**

| Who else is at the customer | Rule |
|---|---|
| At least one other enabled person | **One of them must click "I agree".** Silence never completes it; the restore lapses |
| Nobody, but a gone administrator is still listed | No agreement possible, so **30 days instead of 14** |
| Nobody at all | 7 days, as proposed. A longer notice has no reader |

- **"Other person"** = `kind = 'user'`, enabled, not the candidate, not in `listed_admins`, and with an email different from both operators'. A missing email doesn't qualify to agree. The database checks this again when the person is placed.
- **How they agree:** only in our own console, like Stop. One Stop still ends it, even after someone agreed. The button must say: "Agree only if you know this person and your company wants this."
- **Why 30 days:** a customer has two people, and the only administrator is on leave for three weeks. The other one is the accomplice. After 14 days they are administrator, and D5 never fired.
- **Cost:** former employees whose account is still enabled with us count as "other". A customer with one real person left must then get a second colleague to sign in and agree.
- **Test:** F1, F2 and F5. Add them to CI-R4.

### B2: the waiting period can be over before it starts (S2, S3)

- **Attack:** `placed` is committed, but the Keycloak step keeps failing for 7 days. The person joins on day 14 and approves support access within the hour. `nava_onboard` can also switch the two-person rule off then. No attacker has to cause the failure.
- **Severity:** Medium.
- **Cause:** the wait counts from `placed_at`, not from when the person became administrator.
- **Fix:** both rules (D12, D13) stay closed while `written_at` is empty, then for 7 days after it. Each repeat of the Keycloak step must also check the `PlaceInvitee` conditions and the tenant state again. Today a person who was disabled meanwhile would still be added.
- **Test:** F3 and F4. Add them to CI-R8 and CI-R9.

## Your questions

| Question | Answer |
|---|---|
| **Q1: is silence enough?** | No, see B1. A colleague must agree wherever there is one |
| **Q2: may all staff see the candidate's address?** | Yes, to the tenant's own staff in our own console, and only until the wait ends. Conditions are in N1 |
| **Remaining collusion risk** | **Medium** after B1 and B2. It then takes two dishonest operators, an account at the customer, and a second account or a colleague who is fooled. Where there is no colleague, only the periods and the contact remain. I own R-1 and R-2; revisit when mail to staff ships |
| **Nobody opens the console** | Attack works today (S1). B1 closes it, except where there is no colleague |
| **One person stops every restore** | **Low, accepted.** They gain no access; the customer just gets no help. No operator may override a Stop, because that would remove the control. The customer can block that person in its own login system. The stopper's name must be visible to colleagues and operators |
| **Write access for `nava-directory`** | **Acceptable**, with N2. A takeover could invent two operators and their log entries, but it can already forge sign-ins (AR-030). It still can't place anyone through this table |

## Non-blocking, for the ADR

- **N1 · what the notice shows:** the table has no column for the candidate's name. Take it from `principals`, or show only the address; never let an operator type it. Show the reason as plain text, marked "written by our staff". Say when the address is deleted from the row.
- **N2 · limits on `nava_directory`:** its insert policies on both logs must allow only the subject `admin_restore`. The same goes for `nava_groupsync` on `audit_log`.
- **N3 · a missing policy shortens the notice (S5):** if `nava_directory` can't see the group's rows, `listed_admins` is empty and the notice is 7 days although an administrator is listed. CI-R4 must run case (b) as the real role with the real policies.
- **N4 · false name on a Stop (S4):** `nava_app` can store any id in `stopped_by`. Add a foreign key to `principals`, and have the API take the id only from the token. The same goes for the agreement.
- **N5 · a swapped account:** if the candidate already has an account at confirmation, store its Keycloak id and place only that one.
- **N6 · two new administrators:** D13 stops only `nava_onboard`. Two new administrators could switch the two-person rule off through `nava-core`. No product route adds a second one today, so the same wait must cover `access_change_request` before such a route ships.
- **N7 · handover check (R-7):** operator 2 confirms only if the customer's check has passed. Otherwise the company sign-in proves nothing, and neither does a colleague's agreement.

## Confirmed

- **Tenant wall:** another tenant's row can't be read or written (R2, R17), and every new policy names its own tenant.
- **Outside users** have their own kind, `external`, so they can't stop a restore or agree to one.
- **Email domains** can only be added while a tenant is being set up (`00004_tenant_email_domain.sql`).
- **`added_at`** survives a repeated sync and becomes later after remove and re-add (`internal/groupsync/added_at_integration_test.go`).
- **A new support request** doesn't get around the rule (R11), apart from B2.

**Not checked:** the real schema and policies (S95 and S100 aren't built), and Keycloak itself. The tests go into the repo with S102, since there is no code to test yet.

RESULT: DONE
VERDICT: CHANGES
