---
type: adr
id: ADR-031
title: "A customer without an administrator gets one again: two of our staff ask, the customer's own people can agree or stop it, and time passes first"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1790, PR #1663)
issue: TICK-1790
rfc: "RFC-064 rev 1 (docs/adr/ADR-031/rfc/RFC-064-restore-an-administrator.md; rev 0 in rfc/rev-0/)"
supersedes: none
amends: "ADR-016-A1 (through ADR-016-A2); ADR-029 D3, D10, D13; ADR-012-A1 A1-8, A1-12; ADR-004-A3 A3-6, A3-7; ADR-022 (one more table)"
evidence: "docs/adr/ADR-031/spikes/ (PostgreSQL 16.10, also on the real schema; Keycloak 26.8.1); docs/adr/ADR-031/critique/"
deciders: "Solution Architect (author); Technical Architect (APPROVE); Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); CTO (periods, the 30-day notice, the sync lock, the stuck restore)"
---

# ADR-031: Giving a customer an administrator again

**Status: ACCEPTED, 2027-01-01**, by the Solution Architect, after the comprehension check. The Technical Architect, Security and the Postgres specialist approve. Postgres approved on condition that a correction to the test SQL goes in; it is in. No tie-break was needed. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

**What changes:** when a customer has no administrator left, two of our staff can together name one of the customer's own people as the new one. Everyone at the customer sees this for at least 7 days first. If other people work there, one of them has to agree, and any of them can stop it.
**Why:** nothing does this today for a customer who is already working with the product. Without an administrator nobody can change the settings. Nobody can allow our staff to look at the tickets either, so that customer can't get help.
**What you'll see when it's done:** a notice in the customer's ticket system says who will become administrator, on which day, and which two of our staff asked for it. After that day the person can manage the settings. For 7 more days they can't allow our staff to look at tickets, or let anyone see more than before, and the screen gives the date from which they can.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Administrators group** = the group in Keycloak, our sign-in system, whose members administer a tenant. **Company sign-in** = the tenant's own login system, through which its staff sign in.
- **Restore** = one run of this procedure, one row in the new table `admin_restore`. **Candidate** = the person to become administrator. **Listed administrator** = an enabled member of the administrators group when the second operator confirms. **Colleague** = another person of the tenant who may be asked to agree; exact rule in D6. **Session** = one sign-in as Keycloak records it.
- **`nava-onboard`** = the service operators use. **`nava-directory`** = the small service that checks operators' sign-ins and makes Keycloak calls (planned, [ADR-016-A1](ADR-016-A1-operator-service-least-access.md)). **`nava-core`** = the API customers use; its database role is **`nava_app`**. **`nava-groupsync`** = the job that copies users and groups from Keycloak every 5 minutes; one such copy is a **cycle**, and it holds a lock per tenant, the **sync lock**. The other roles are named like their services.
- **To place** the candidate = to record in our database that they may now be added to the group; Keycloak changes only after that. **`PlaceInvitee`** = the existing code that makes an invited person administrator. It checks that the account is enabled, its address is confirmed by the company sign-in, and it belongs to this tenant only (`internal/identity/keycloak/invitee.go`). **`principals`** = our table of people and other accounts. **`support_grant`** = the planned table of support requests. **Support request** = an operator's request to read a tenant's tickets, which an administrator approves ([ADR-029](ADR-029-support-access.md)). **Two-person rule** = a tenant's setting that a second administrator must confirm **wider access**, a change of the access rules that lets someone see or do more ([ADR-012-A1](ADR-012-A1-ai-drafted-access-two-person.md)). **Handover check** = the check that the company sign-in really is the customer's ([ADR-007-A4](ADR-007-A4-customer-approves-sign-in-addresses.md)).
- **S95**, **S100**, **S102** = the stories that build `nava-directory`, the approval of support requests, and this decision. **CI-R*n*** = tests. **P*n*** = cases of our trial on simplified tables; **W*n***, **R*n*b** = cases on the real ones ([spikes](ADR-031/spikes/README.md)). **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md).

**What is normative.** This file. For the columns, moves and rights of the table, also [RFC-064](ADR-031/rfc/RFC-064-restore-an-administrator.md) sections 3 and 6, and for the tests its section 10. The trial's [SQL](ADR-031/spikes/solution-architect/adr031_rules.sql.md) shows rules that work; it isn't the migration. **This file changes the RFC in these places:** placing needs the candidate's visible, enabled account (D8); filing needs an `active` tenant in the trigger too (D3); one more log entry (D13); which code uses the two-person condition (D11); a 10-second limit, and unchanged cycles ("The order"); how a stuck restore ends (D12); tests CI-R3, R5, R9, R10 and R12.

## Decision

| # | Decision |
|---|---|
| **D1 · when** | Only for an `active` tenant, in two cases. **(a) Nobody is listed:** every administrator left the group, was disabled or was deleted. **(b) Someone is listed but gone:** the account is enabled, but the person no longer signs in. This is the usual case, because nobody tells our Keycloak when someone leaves the company. That someone is gone is only what the customer tells us; the notice puts it to the test (D7). |
| **D2 · who is listed** | The database finds out, when the second operator confirms, and stores the list. So it also decides between (a) and (b). No operator types it. |
| **D3 · two operators** | One files, with the candidate's address and a reason. The database refuses this unless the tenant is `active`. **Another** confirms within 72 hours, after asking the customer through a contact we had before, and only if the handover check has passed. They enter a reference to the customer's answer and one to the handover check. Both are required, but the program can't check them, so nothing relies on them. |
| **D4 · who can be named** | An address in one of the tenant's own domains, different from both operators'. The candidate must sign in through the company sign-in after the notice began, and stay signed in for about 10 minutes, so that a cycle sees it. The second operator asks the customer's contact to tell them. Then today's `PlaceInvitee` checks apply. |
| **D5 · notice** | From the confirmation: **7 days** in case (a), **14** in case (b), **30** in case (b) without a colleague. All staff of the tenant see it on every page of our console: the candidate's address, the date, both operators' names, and the reason as plain text, marked as written by our staff. If the candidate still isn't placed 14 days after the end of the notice, the restore lapses. |
| **D6 · a colleague must agree** | If a colleague exists, at the confirmation or when the person is placed, one of them must click **I agree** in our own console, or the restore lapses. The button says: "Agree only if you know this person and your company wants this." **Colleague** = a person (`kind = 'user'`), enabled, not the candidate, not listed, and not using an operator's address. Someone without an address in our database counts but can't agree, because we can't rule out that they are one of the operators. If there is nobody else, the restore lapses. Whoever agreed must still qualify when the person is placed. |
| **D7 · stopping it** | Any enabled person of the tenant can click **Stop this** from the confirmation until the person is placed, also after someone agreed. Any operator can too. Nobody can override a stop; a new restore can be filed. **A working administrator stops it without a click:** each cycle asks Keycloak for the sessions of every enabled member of the administrators group, and one used after the notice began ends the restore. A suspension of the tenant also ends it. |
| **D8 · placing fails closed** | The database refuses to place the candidate if: the candidate's own account **isn't visible or isn't enabled**; they haven't signed in since the notice began; the notice isn't over; a needed agreement is missing; the tenant was suspended; or an enabled administrator exists who wasn't listed. A tenant, administrators group or group member's account that the check can't see is an error, never "nobody". |
| **D9 · waiting period** | From the confirmation until **7 days after the candidate is administrator in our own database** (`admin_since`), only listed administrators can approve a support request or a request for wider access. A new request doesn't get around it. If the restore is stopped or lapses before placing, the waiting period ends at once. |
| **D10 · fixed periods** | 7, 14, 30 and 7 days are constants in the database function, not settings. A trigger sets every time itself; no role has the right to write one. |
| **D11 · two-person rule** | From the confirmation to the end of the waiting period it **counts as on**, whatever is stored. **Only code that lets wider access through uses this condition:** today the check when access rules are published (`internal/authz/twoperson.go:90`), later also the app keys of [ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md). The two callers in `internal/authz/changerequest.go` (lines 248 and 443) change the setting itself and keep reading the stored value. So `twoPersonOn` keeps returning the stored value, and a second function returns "stored as on, or a restore is running". |
| **D12 · a candidate who can't be added** | 7 days after placing, `nava-groupsync` closes the restore as `not_added`, if Keycloak says they aren't in the group and our database shows no membership. The waiting period then runs 7 more days. For a candidate who **is** in the group but disabled, see "A stuck restore". |
| **D13 · logs** | Every change writes the tenant's `audit_log` in the same transaction, with the new subject `admin_restore`: filed, confirmed, **candidate signed in**, agreed, stopped, placed, became administrator. What operators do also goes to our `platform_audit_log`. No log holds the candidate's address. The row loses all addresses when the restore is stopped or the person is administrator. |

```mermaid
stateDiagram-v2
  [*] --> filed: operator 1
  filed --> open: operator 2, within 72 hours
  open --> open: candidate signs in, colleague agrees
  open --> placed: after 7, 14 or 30 days
  placed --> done: administrator in our database (admin_since)
  filed --> stopped: operator, or lapsed
  open --> stopped: anyone at the customer, operator, working administrator, suspension, or lapsed
  placed --> stopped: not_added, after 7 days
  done --> [*]: 7 days later the waiting period ends
```

`done` isn't a stored state. It is `placed` with `admin_since` filled. A tenant has at most one row in `filed`, `open` or `placed` without `admin_since`.

### The order in `nava-groupsync`

Today's code for invitations works in another order and must not be copied.

1. **After** a cycle has copied Keycloak's state, in the same transaction: close what has lapsed, look for working administrators, note the candidate's sign-in, and place the candidate if D8 allows it. **Commit.**
2. **A second transaction takes the sync lock** and reads the row again. If the `PlaceInvitee` checks pass and the tenant is `active`, it adds the person to the group in Keycloak. If they don't, it adds nobody, and the next cycle tries again; after 7 days D12 ends this.
   **All Keycloak calls of this step together get 10 seconds,** a constant. After that the transaction rolls back, which frees the lock, and the next cycle tries again. Adding someone twice changes nothing.
3. **A later cycle** copies the membership and sets `admin_since`.

**All three steps also run when Keycloak's state hasn't changed.** Today the sync returns early then (`changes.Unchanged` in `internal/groupsync/groupsync.go`), and one missed step would never be repeated.

**Why the wait starts at `admin_since`:** if it started when Keycloak answers and the sync then stalled for 7 days, it would be over on the day the person gets their rights.

### A stuck restore: a step in the runbook, no code

If the person is added to the group and then disabled before `admin_since` is set, the row can't finish, because `admin_since` needs an enabled administrator. It can't close either, because `not_added` needs someone who isn't in the group. It gives nobody access, but it blocks a new restore, and the waiting period stays on.

- **What to do:** remove the person from the group `/t/<tenant id>/admins` in Keycloak's admin console. The next cycle copies that, and `not_added` closes the row once 7 days have passed since placing (tried: P28, W7).
- **Who:** someone who holds Keycloak's administrator password, when the Technical Lead asks for it on an issue.
- **Logged:** that person writes an entry by hand in `platform_audit_log`, subject `admin_restore` with the restore's id, with the database superuser and the statement that [the handover runbook](../operator/customer-handover.md), step 2, uses for invitations. We need this because our Keycloak isn't set up to record such changes. The closing is in the tenant's log.

## What it rests on

- **The rules, PostgreSQL 16.10:** 28 cases on simplified tables, **each role on its own connection**. The first trial used one shared session, and that hid an error: staff couldn't stop a restore. The corrected rules also pass the Postgres specialist's cases on our real tables, competing transactions included.
- **Keycloak 26.8.1:** `nava-groupsync` can read sessions with the rights it has. A session made with the option `offline_access` isn't listed, so an administrator who only has such a session wouldn't stop a restore. CI-R13 therefore checks that no application of our customers' sign-in may ask for it.
- **Not checked:** the Go code, Keycloak and the database together, PgBouncer, `support_grant` and `nava_directory` (neither exists yet), and the cost of the session calls (one per enabled administrator and cycle, only during a notice).

## Consequences

- **How long it takes:** 7 days for an administrator and 14 for support access in case (a); 14 and 21 in case (b); 30 and 37 in case (b) without a colleague.
- **Two dishonest operators** need two accounts at the customer, or one and a colleague who is fooled. The new administrator can then read what the tenant's access rules give administrators, from the first day. The controls that count are D4, D6 and the notice; the waiting period comes third.
- **A taken-over `nava-onboard`** can't start a restore on its own. It needs the copied sign-ins of two operators.
- **No new service.** One tenant table, one alert (`AdminRestoreConfirmed`, to two of our people when the second operator confirms), and new rights for three roles. `nava_directory` can write for the first time: see [ADR-016-A2](ADR-016-A2-restores-through-nava-directory.md).
- **Amended:** ADR-029 D3 and D10 gain the waiting period, and D13 points here. ADR-012-A1 A1-8 gains the waiting period, and A1-12 gains D11. ADR-004-A3 A3-6 and A3-7: `nava_directory` may also write and read `platform_audit_log`, for the subject `admin_restore` only. ADR-022: the table is exported, without the two references and the operators' addresses, and deleted with the tenant.
- **Order:** after S95 and S100. Neither has started.
- **Not covered:** a broken company sign-in (a new administrator couldn't sign in either), an administrators group deleted in Keycloak (repaired first, by hand), suspended or leaving tenants, and removing the gone administrator.

## API test scenarios

All operator routes check the operator's token in `nava-directory`. The tenant's routes accept our own console only. "Closed" = placed, lapsed or stopped by something else; repeating a stop that already happened is 200. `operator_profile_incomplete` = the operator's token has no name or address. The key is the `Idempotency-Key` header.

| Operation | Scenarios |
|---|---|
| `POST /api/v1/operator/tenants/{tenant}/admin-restores` (file) | 201; repeat with the same key 200 and one row; 404; 409 `admin_restore_open`, `admin_group_missing`, `tenant_not_active` (also `suspended`), `operator_profile_incomplete`; 422 for the address, nothing written; 503 when `nava-directory` is down |
| `POST …/{id}/confirm` | 200; repeat by the same operator 200, written once; 404; 409 `second_operator_required`, `admin_restore_closed`; 422 for a missing reference, nothing written; 503 |
| `POST …/{id}/stop` (operator) | 200, repeat 200; 404; 409 `admin_restore_closed`; 503 |
| `GET …/admin-restores` | 200; 404 |
| `POST /api/v1/admin-restores/{id}/agree` | 200, repeat 200; 403 `client_not_allowed`, `not_a_colleague`; another tenant's id 404; 409 `admin_restore_closed` |
| `POST /api/v1/admin-restores/{id}/stop` | 200, repeat 200; 403 `client_not_allowed`; another tenant's id 404; 409 `admin_restore_closed` |
| `GET /api/v1/me` | Shows the notice to staff only, and whether the caller may agree. Writes nothing |
| Approve a support request, or a request for wider access | New: 409 `admin_restore_wait`, nothing written |

**Tests changed from RFC-064 section 10**

| # | Now also |
|---|---|
| **CI-R3** | Filing for a suspended tenant is refused, by the route and straight in the database |
| **CI-R5** | The candidate's account is disabled: not placed |
| **CI-R9** | Keycloak doesn't answer: after 10 seconds the lock is free and the sync of that tenant goes on. `admin_since` is set in a cycle where nothing changed. The stuck restore closes after the removal |
| **CI-R10** | With the rule stored as off, publishing wider access needs a second person; showing the setting still says off |
| **CI-R12** | **Each role on its own connection, also with an empty administrators group.** With each row policy taken away in turn, and with `principals` hidden from both roles at once, **the candidate is never placed.** Some confirmations do pass then, so the test must not expect every move to fail |

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall, I3 least rights | Hold. Every new policy names one role and its own tenant. `nava_directory` gains one table and its log entries to write |
| I2 tenant from a verified source | Holds. Operator routes name the tenant after the token check; staff routes use their own |
| I4 one write path, I7 safe to repeat | Hold. The log entry commits with the change; every call and the Keycloak step can be repeated |
| I5 one authorization layer, I8 contracts | Hold |
| I6 workflows, I9 chains | Not touched. The timer is a time in the row, because the 5-minute sync already runs |

## Risks and residuals

Security rated R-1, R-2, R-4 and R-7 and found **no tenant-isolation gap** as long as D6 and D9 stay. The other ratings are the author's.

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **R-1** (AR-TICK-1790-01) | Two operators with two accounts at the customer, or one and a fooled colleague, succeed | Medium | Security & Multi-Tenancy Reviewer | Email to a tenant's staff is built, or a customer stops a restore |
| **R-2** (AR-TICK-1790-02) | Without a colleague, nobody has to agree and perhaps nobody sees the notice | Medium | Security & Multi-Tenancy Reviewer | Email to a tenant's staff is built |
| **R-3** (AR-TICK-1790-03) | An administrator away for longer than the notice finds a second one beside them | Low | Solution Architect | First case |
| **R-4** (AR-TICK-1790-04) | One person at the customer can stop every restore | Low | Technical Lead | A second stop at one tenant |
| **R-5** (AR-TICK-1790-05) | A suspension after placing hides the notice while the waiting period runs on | Low | Security & Multi-Tenancy Reviewer | With R-1 |
| **R-6** (AR-TICK-1790-06) | An installation with one operator can't restore anyone | Low | CTO | One goes live |
| **R-7** (AR-TICK-1835-01, in the register already) | All of this rests on the company sign-in being the customer's, so on the handover check. D3 requires a passed one | High until the check has passed for the customer, then Low | Security & Multi-Tenancy Reviewer | That check changes |
| **R-8** (AR-TICK-1790-07) | Former employees whose account is still enabled count as colleagues. A customer with one real person left needs a second one to sign in and agree | Low | Technical Lead | First case |
| **R-9** (AR-TICK-1790-08) | An administrator who signs in for less than 5 minutes, or while the sync is stalled, doesn't stop the restore by that alone. They see the notice and can | Low | Solution Architect | First case |
| **R-10** (AR-TICK-1790-09) | During the waiting period, a tenant whose listed administrators are all gone can't widen its own access rules | Low | Solution Architect | First case |
| **R-11** (AR-TICK-1790-10) | A stuck restore needs a manual step in Keycloak (CTO, 2026-12-31) | Low | Technical Lead | A second one |

## Rejected options

| Option | Why |
|---|---|
| Silence during the notice counts as consent (first draft) | The restore went through when nobody had looked (Security's trial) |
| A colleague must always agree | A tenant with nobody else could never be helped |
| No restore if someone is listed and there is no colleague (runner-up to the 30 days) | A very small customer could stay without an administrator for good |
| 14 days for that case too | Over before the only administrator returns from three weeks of leave |
| `nava-onboard` writes the request | A taken-over service would only have to invent two names |
| `nava-directory` changes Keycloak itself | A second way to make administrators, beside `PlaceInvitee` |
| One operator | One stolen sign-in would start it |
| The waiting period counted from the support request, or from Keycloak's answer | A new request, or a stalled sync, gets around it |
| The waiting period only for the restored person | They add a second administrator, who approves at once |
| The Keycloak call without the sync lock | It could cross with `not_added` |
| Undo a stuck restore in code | A new automatic change in Keycloak, for a rare case that gives nobody access |

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** I1 to I9 unchanged.
