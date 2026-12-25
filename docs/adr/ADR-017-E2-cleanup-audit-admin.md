---
type: adr-erratum
id: ADR-017-E2
title: "Erratum E2 to ADR-017: who deletes expired sign-in rows, which tables are audited, the admin screen is in release 1, and a guest code stops 30 days after the last change to a ticket that can no longer be reopened"
status: ACCEPTED
date: 2026-12-11
issue: TICK-1517
rfc: none (corrects docs/adr/ADR-017/rfc/RFC-039-outside-users.md)
supersedes: none
amends: "[[ADR-017-outside-users]] D4, D12, D14 and Annex; [[ADR-017-E1-product-review-fixes]] E1-5; RFC-039 §3 and S15"
source: "PLAN-017 questions Q1 to Q3 on TICK-1501, 2026-12-10, and S72"
---

# ADR-017 erratum E2: clean-up, audit, admin screen and old guest codes

**Status: ACCEPTED** on 2026-12-11 by the Solution Architect. The CTO signed off E2-1's eight policies as written. The Security & Multi-Tenancy Reviewer found no isolation gap and agreed to E2-2; the Technical Architect approved E2-4. Their seven wording fixes are in. No dissent.

> **Invariants source.** The project description is empty, so the check against the project is incomplete. Checked against [[ADR-001-platform-blueprint]] §1, I1 to I9: none changes.

> **Corrected by [[ADR-017-E4-which-ticket-a-guest-code-opens]]** (ACCEPTED 2026-12-25): E2-4 looks only at the ticket the guest raised.

## In plain words

- **What changes:** four gaps in the plan for customer sign-in are closed. Old sign-in records are deleted every hour. What administrators do to customers' accounts is recorded. Administrators get a screen for it in the first release. A guest (someone who raises one ticket without giving an email) can no longer use their secret ticket code once their ticket has been closed for good and nobody on staff has changed it for 30 days.
- **Why:** none of this sign-in is built yet, and the plan for it found that nobody was assigned to delete old sign-in records, and that the service checking guest codes cannot see whether a ticket is closed.
- **What you'll see when it's done:** a day-old sign-in record is gone. The audit log (the permanent record of who changed what) names the administrator who disabled a customer. A guest whose ticket was closed for good 31 days ago, and not touched since, gets "this code no longer works".
- **Codes used below:** D-numbers and E1-*n* are the rules of [[ADR-017-outside-users]] and [[ADR-017-E1-product-review-fixes]]. E2-*n* = this erratum's rules. `nava-portal` = the new sign-in service, `nava_portal` = its database role. `nava-core` = the existing API, `nava_app` = its database role. `nava_purge` = the clean-up job's database role, which works across tenants. `nava_onboard` = the operator tools' role, `nava_worker` = the workflow worker's, `nava_erasure` = the role of the job that erases a person's data. *Group sync* = the job that copies staff from Keycloak, our staff sign-in product. *Tenant* = an organisation that uses our product. *Principal* = our database row for a person. *Guest code* = the secret code that opens a guest's ticket; staff can *reissue* it (give the guest a new one in person) or *revoke* it (cancel it). *Claim* = a signed-in customer enters a guest code to move that ticket into their own account. *Exposed* = the administrator's settings let outside users see that ticket type. A guest is `unused` until their ticket is saved, then `active`. *Challenge row* = our stored record of one request for an emailed code. *Bot proof* = a small calculation the browser does before we send a code. *Final state* = a ticket state the ticket type gives no way out of. *Policy* = a database rule that says which rows a role may see or change. `AllowList()` = the list of policies that are not limited to one tenant; only the CTO can add to it. `PinnedTenantPolicies()` = the list of tenant policies with an extra condition. A test compares both with the real database. *Audit manifest* = `db/audited-tables.yaml`, which lists each table as audited (the database refuses a change that has no audit entry), platform audit (the same, but the entry goes to the operator's own log) or exempt (no such check). Table names are those of RFC-039 §3. S70 to S74 = stories in PLAN-017. RR*n* = accepted risks.

## The rules

| # | Settles | Rule |
|---|---|---|
| **E2-1** | RFC-039 §3 (Q1) | **`nava_purge` deletes expired sign-in rows**, through the eight policies below, in its hourly run. **Challenge rows go 24 hours after they were created**, not when the code expires at 10 minutes: they are what counts an address's 10 codes a day. The limit counts the same rolling 24 hours. Each policy ships in the migration that creates its table. |
| **E2-2** | D4, Annex (Q2) | **Every table `nava_portal` writes is exempt in the audit manifest. Administrators' actions on customers' accounts are audited by the route**, in the same transaction. Lists below. |
| **E2-3** | D14 (Q3) | **The administrator's screen is in release 1, as S74, last.** It covers settings, customer companies, invitations, and approving and disabling people. It does not add company sign-ins, which stay with the operator. Until S74, administrators use the API. |
| **E2-4** | D12, RFC-039 S15 | **`nava-core` stops a guest code 30 days after the ticket's last change, once the ticket is in a final state.** Details below. |

### E2-1: the policies the CTO signed off

`AllowList()` gains exactly these, each a SELECT and a DELETE to `nava_purge`:

```go
challengeExpired := "(created_at < (now() - '24:00:00'::interval))"
keyExpired       := "(expires_at < now())" // already there

"public.external_challenge.external_challenge_purge":            {"DELETE", "nava_purge", challengeExpired, ""},
"public.external_challenge.external_challenge_purge_select":     {"SELECT", "nava_purge", challengeExpired, ""},
"public.external_login_state.external_login_state_purge":        {"DELETE", "nava_purge", keyExpired, ""},
"public.external_login_state.external_login_state_purge_select": {"SELECT", "nava_purge", keyExpired, ""},
"public.external_bot_proof.external_bot_proof_purge":            {"DELETE", "nava_purge", keyExpired, ""},
"public.external_bot_proof.external_bot_proof_purge_select":     {"SELECT", "nava_purge", keyExpired, ""},
"public.external_session.external_session_purge":                {"DELETE", "nava_purge", keyExpired, ""},
"public.external_session.external_session_purge_select":         {"SELECT", "nava_purge", keyExpired, ""},
```

| Table | `nava_purge` may read only | Index | Ships in |
|---|---|---|---|
| `external_challenge` | `tenant_id`, `id`, `created_at` | `(created_at)` | S70 |
| `external_bot_proof` | `tenant_id`, `proof_hash`, `expires_at` | `(expires_at)` | S70 |
| `external_session` | `tenant_id`, `token_hash`, `expires_at` | `(expires_at)` | S70 |
| `external_login_state` | `tenant_id`, `state_hash`, `expires_at` | `(expires_at)` | S71 |

- **It never reads** an address, a code, a browser hash, a nonce or an identity id. The hashes it can read belong to rows that no longer open anything.
- **`24 hours`, not `1 day`:** a "day" is 23 hours long when a database time zone changes its clocks, which would free the 10-a-day limit an hour early.
- **A bot proof row's `expires_at` is 5 minutes after its puzzle expires.** Otherwise a small clock difference between server and database could delete the row while the puzzle still works, and it could be replayed.
- **Invitations are erased with the person.** An `external_invitation` holds an email address, so erasing a person also deletes the invitations to their address, before that address is cleared from the person's row. `nava_erasure` gets the DELETE grant, under an ordinary tenant policy.
- **Not purged:** `external_invitation` (a record of who was invited; needs no `expires_at` index), `external_code_day` (counts each tenant's codes against its own daily limit, one row a day), `external_consent`, and unused guests, which need no job: their session ends after an hour and their code never works (E1-3).

### E2-2: the audit manifest

| Tables | Entry |
|---|---|
| `external_identity`, `external_invitation`, `external_consent`, `external_session`, `external_challenge`, `external_login_state`, `external_bot_proof`, `external_code_day` | **Exempt.** For the first two, the reason says that `nava-core`'s routes write their own entries. |
| `principals` | **Already exempt**, but as "written by group sync", which stops being the whole truth. The reason gains: external rows are written by `nava_portal` at sign-in and by audited administrator routes. |
| `external_access_settings`, `external_customer`, `external_customer_domain` | **Audited**, writer `nava_app`. |
| `external_connection` | **Audited**, writer `nava_onboard`, as `tenant_limits` is. The generated audit policies cover only tenants still being set up, so S71 adds two to `PinnedTenantPolicies()` on `audit_log`, for `nava_onboard`: INSERT (check) and SELECT (using), both `T AND subject_type = 'external_connection'`, where `T` is the standard tenant predicate. |
| `portal_address` | **Platform audit**, writer `nava_onboard`, as `tenant_email_domain` is. |

| Action, and who takes it | Audit entry |
|---|---|
| Approve, disable or enable a person (administrator) | `external_user`, the principal's id |
| Reissue or revoke a guest code (staff) | `external_user`, the guest's principal id; never the code |
| Claim a guest ticket (the signed-in customer) | `external_user`, the guest's principal id, besides the ticket's own entry |
| Create or withdraw an invitation (administrator) | `external_invitation`, its id |

- **Entries hold ids and what changed, never an email address or name**, so erasing a person leaves nothing behind in them.
- **Entries never hold a secret or its value.** Changing one records only that it changed, because tenant auditors read these entries.
- **`nava-portal` logs every sign-in and registration** in the service log: the tenant, principal id, method and result; never an address, code or token.
- `external_user` and `external_invitation` are new subject types: one registry line and one CHECK migration each. The audited tables bring their own types.
- **Any later `nava_app` or `nava_worker` write to an exempt table here needs an audit entry or a security review.** Session housekeeping (`idle_at`, sign-out) needs neither.

### E2-4: when a guest code stops

A guest raises one ticket, though staff can make them the requester of others. Their code works while **at least one ticket they are the requester of, of a type exposed to outside users, is live**. A ticket is **live** if its state has any transition out to a different state in the type's current published version, or it changed in the last 30 days (`records.updated_at`).

| Where | What happens with no live ticket |
|---|---|
| Session check, guests in state `active` only | 401 on every request, and the session is deleted |
| Claim | 404, as for a dead code |
| Reissue | 409 `guest_ticket_closed`; staff can still give the ticket to a customer's account by changing its requester |

- **One function in `nava-core` serves all three.** It reads the guest's tickets under row-level security, one query per guest request, limited to the exposed types so that it can use the `records_list_requester` index (`tenant_id, entity_definition_id, requester_id, …`). It returns only yes or no to the caller. **If the check fails, answer 503 and keep the session.**
- **`nava-portal` still accepts the code and starts a session**, because it cannot read tickets (D4). The next request gets 401, and the page says "this code no longer works". Only someone holding the right code can tell a stopped code from a wrong one.
- **Why "final state" and not "closed":** ticket types name their own states, and nothing marks one as closed. In all three built-in types, `closed` is final. While a ticket can still be reopened, its guest can still reach it.
- A reply does not change the ticket, so it does not extend the 30 days. A staff edit does, and one made after the code stopped makes it work again.
- **If an administrator stops exposing a ticket type, its guest codes stop at once**, since that type answers as if it did not exist (RFC-039 §5).
- This adds `guest_ticket_closed` to E1-5's reissue route.

## Tests added

| # | Test | Story |
|---|---|---|
| CI-X21 | With two tenants, `nava_purge` sees and deletes only expired rows of both, and reads no other column. An address that used its 10 codes 23 hours ago still gets no mail after a purge. Each batch can use its index. A used bot proof is still refused just after its puzzle expires. | S70; login state in S71 |
| CI-X22 | Each route in E2-2 leaves exactly one entry naming the caller; a replay adds none; if the entry fails, so does the change; no entry holds an address, name, code or secret. Each sign-in and registration leaves the log line above, with no address, code or token. | S70; guests in S72 |
| CI-X23 | A guest's ticket in a final state, last changed 31 days ago: session 401, claim 404, reissue 409, all writing nothing but the session's deletion. At 29 days, or in a state with a way out: all work. Another tenant's tickets never count. If the check fails: 503, and the session stays. | S72 |

## Risks accepted

**RR11 (Low, owner Technical Lead):** outside users' own sign-ins and registrations appear in service logs but not the audit log. And for administrators' changes to the exempt tables, tests, not the database, catch a route that forgets its entry. Revisit if a tenant must prove who signed in.

**RR12 (Low, owner Solution Architect):** while a ticket stays in a state with a way out, such as a resolved incident nobody closes, its guest code never stops. Staff can revoke the code, or close the ticket, which stops it 30 days later. Revisit if a tenant leaves resolved guest tickets open.

## Rejected

| Option | Why |
|---|---|
| Purge challenge rows when the code expires | The 10-a-day limit would reset every 10 minutes. |
| Let `nava_portal` write the audit log | Someone who broke into it could forge entries. |
| Let `nava-portal` read ticket states | It would need ticket access, which D4 forbids. |
| Store a stop date on the identity when its ticket closes | Every ticket write, in the API and in workflows, would have to maintain it. |
| Stop the code 30 days after any last change | It would lock a guest out of a ticket that is still waiting for staff. |

## Competitive Gate (ADR-008)

**Result:** N/A. E2 assigns clean-up and audit duties inside ADR-017 and adds no limit a tenant is sold. Parity: I1 to I9 unchanged.
