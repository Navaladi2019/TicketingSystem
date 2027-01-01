---
type: rfc
id: RFC-064
title: "Giving a customer an administrator again when none is left"
status: DRAFT (rev 0)
date: 2026-12-31
issue: TICK-1790
story: S102 (TICK-1775)
becomes: "ADR-031 (next free number, assumed). It carries the amendments to ADR-016-A1 and ADR-029 listed in section 6"
evidence: "rfc064_rules.sql, rfc064_rules.txt (PostgreSQL 17.11, simplified tables)"
---

# RFC-064: giving a customer an administrator again

> Rev 0, superseded by [rev 1](../RFC-064-restore-an-administrator.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 7).

**What changes:** when a customer has no administrator left, two of our staff can together name one of the customer's own people as the new administrator. Everyone at the customer sees this for at least 7 days first, and any of them can stop it.
**Why:** nothing does this today for a customer who is already running. Without an administrator nobody can approve support access either, so that customer can't get help.
**What you'll see when it's done:** a notice in the customer's ticket system says who will become administrator, on which day, and which two of our staff asked for it. After that day the person can manage the settings. For 7 more days they can't approve support access, and the screen gives the date from which they can.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Listed administrator** = a person in the tenant's administrators group whose account is enabled. **Candidate** = the person to become administrator. **Company sign-in** = the tenant's own login system, through which all its staff sign in.
- **Keycloak** = our sign-in system. **`nava-onboard`** = the service operators use. **`nava-directory`** = the small internal program that alone may change Keycloak for `nava-onboard` and checks the operator's sign-in itself. **`nava-core`** = the API customers use; its database role is **`nava_app`**. **`nava-groupsync`** = the job that copies people and groups from Keycloak every 5 minutes, and already makes invited people administrators. **`nava_onboard`**, **`nava_directory`**, **`nava_groupsync`** = the database roles of those services.
- **ADR-016-A1** = what `nava-onboard` may hold and `nava-directory` accepts. **ADR-029** = support access; its D3 says who approves, D10 what the database enforces, D13 "no approval, no access". **Two-person rule** = a second administrator must agree before more people can see something (ADR-012-A1).
- **S95** (TICK-1731) builds ADR-016-A1. **S100** (TICK-1773) builds the approval of support access. **R1 to R17** = cases in the trial run. **CI-R*n*** = tests.

## 1. Summary

- **Two operators, the tenant's own company sign-in, and a public notice.** One operator files, another confirms. The candidate must sign in through the company sign-in, which our staff can't change for a running tenant.
- **`nava-onboard` gets no right to do this.** `nava-directory` checks both operators' sign-ins and writes the request. `nava-groupsync` makes the person an administrator, with the checks it already has for invitations. No new service.
- **The notice runs before the person becomes administrator, not only after.** An administrator can read tickets directly, so a wait on support approvals alone would protect too little.
- **The database enforces both periods.** The rule doesn't look at when a support request was filed, so a new request doesn't get around it.
- **To accept:** a tenant with no administrator waits at least 7 days for one and 14 for support access. If a gone administrator is still listed, it is 14 and 21. And someone with a real account at the customer can still succeed if nobody there objects (section 4).

## 2. Decisions

| # | Decision | Why, or what it prevents |
|---|---|---|
| **D1 · two cases** | **(a) Nobody listed:** every administrator left the group, was disabled in Keycloak, or was deleted. **(b) Listed but gone:** someone is still listed but no longer signs in. | (b) is the usual case: when the only administrator leaves the company, nobody tells our Keycloak, and the account stays enabled |
| **D2 · who establishes it** | **The database,** when the second operator confirms. It stores the listed administrators in `listed_admins`, from `tenant_admin_group`, `group_members` and `principals` (`kind = 'user'`, `enabled`, not deleted). No operator types it | An operator can't claim it. The data is one sync cycle old, 5 minutes, or older if the sync has stalled. So the last check runs again when the person is made administrator, inside a cycle that has just copied Keycloak's state |
| **D3 · disabled administrators** | **Covered without a new Keycloak call.** `nava-groupsync` already copies Keycloak's `enabled` into `principals.enabled` | Answers the gap in A1 |
| **D4 · locked out** | A lock at the customer's own login system is invisible to us. It falls under (b). Keycloak's own lock after wrong passwords doesn't matter: tenants' staff have no password there | No false claim that we can see it |
| **D5 · a working administrator stops it** | If a listed administrator uses our product while the notice runs (`GET /me`, any client), `nava-core` stops the restore with `admin_present`. If an enabled administrator appears who wasn't listed, the database refuses to finish it | "Still has a working administrator" becomes something we can test: they sign in |
| **D6 · two operators** | One files. Another confirms within 72 hours, after asking the customer through a contact we had before, and records a reference to that answer. `CHECK (confirmed_by <> filed_by)` | One dishonest operator or one stolen session isn't enough. The reference proves nothing by itself, so nothing relies on it |
| **D7 · who can be named** | An email address in one of the tenant's own domains, different from both operators' addresses. A missing operator address counts as equal, as in ADR-029 D3 | |
| **D8 · proof of belonging** | The candidate signs in through the company sign-in. `nava-groupsync` then applies today's `PlaceInvitee` checks: account enabled, address verified by the company sign-in, every link to this tenant's company sign-in, member of this organization only, in no other tenant's group | An emailed link or a call would be proof that our staff judge. This one the customer's own system gives |
| **D9 · notice** | **7 days in case (a), 14 in case (b),** counted from the confirmation. All tenant staff see it on every page of our console: candidate's name and address, date, both operators' names, reason, and **Stop this** | 7 days always hold five weekdays. 14 cover a two-week holiday of an administrator who is still there |
| **D10 · anyone can stop it** | Any enabled person of the tenant (`kind = 'user'`), in our own console, until the person becomes administrator. Any operator too. A stopped restore never continues, but a new one can be filed | No administrator is left to ask. Stopping only delays help; it opens nothing |
| **D11 · suspension** | If the tenant is suspended at any time during the notice, the restore can't finish, even after reactivation (`state_version` must be the same) | While suspended, nobody sees the notice. A taken-over `nava-onboard` can suspend |
| **D12 · waiting period** | **For 7 days after the person becomes administrator, and during the notice, only administrators from before the notice can approve support access.** Section 3 | Also covers a second administrator whom the new one adds |
| **D13 · two-person rule** | During the notice and the waiting period, `nava_onboard` can't switch it off | Otherwise operators could let a lone new administrator widen access |
| **D14 · fixed periods** | They are constants in the database function, not settings | Configuration can't shorten them |
| **D15 · logs** | Section 5 | |

**Left out, on purpose**
- **The company sign-in itself is broken or replaced.** A new administrator couldn't sign in either.
- **The administrators group was deleted in Keycloak.** Filing answers 409 `admin_group_missing`; the runbook in `docs/operator/onboarding.md` repairs the group first.
- **A suspended or leaving tenant.** Only `active`.
- **Removing the gone administrator** in case (b). No product route removes one today. It is done by hand, as in `docs/operator/customer-handover.md`, step 2.

### How it runs

```mermaid
sequenceDiagram
  participant A as Operator 1
  participant B as Operator 2
  participant N as nava-onboard
  participant D as nava-directory
  participant P as PostgreSQL
  participant C as nava-core
  participant T as Customer's staff
  participant G as nava-groupsync
  A->>N: file, with address and reason
  N->>D: file, with operator 1's token
  D->>P: row filed
  B->>N: confirm
  N->>D: confirm, with operator 2's token
  D->>P: row open, notice starts
  T->>C: use the console
  C-->>T: notice with Stop this
  Note over P: 7 or 14 days
  G->>P: person has signed in, row placed, commit
  G->>G: add the person to the group in Keycloak
  Note over P: 7 days without support approvals by new administrators
```

**`placed` is committed before Keycloak changes.** The other order has a hole: if the commit failed, the person would be administrator while the row still said `open`; the next cycle would take them for a returned administrator and stop the restore, and no waiting period would apply. After the commit, every cycle repeats the group change until `written_at` is set.

## 3. The database

New tenant table **`admin_restore`**, forced row-level security, key `(tenant_id, id)`, and at most one row in `filed` or `open` per tenant.

| Group | Columns |
|---|---|
| Request | `email`, `reason`, `filed_by` (issuer, subject, name), `filed_at` |
| Confirmation | `confirmed_by` (same three), `contact_reference`, `notice_at`, `not_before`, `lapses_at` (14 days after `not_before`), `listed_admins`, `state_version` |
| Result | `keycloak_user_id`, `placed_at`, `written_at`, `stopped_at`, `stopped_by` or `stopped_by_operator`, `stop_reason` |

A trigger allows only these moves, refuses every other role, the owner included, and sets every time itself:

| Move | Role | Conditions |
|---|---|---|
| new → `filed` | `nava_directory` | Tenant `active`, administrators group exists, address in the tenant's domain |
| `filed` → `open` | `nava_directory` | Another operator, within 72 hours |
| `open` → `placed` | `nava_groupsync` | Between `not_before` and `lapses_at`; tenant `active` with the same `state_version`; no enabled administrator outside `listed_admins` |
| `placed`, sets `written_at` | `nava_groupsync` | Once |
| `filed` or `open` → `stopped` | `nava_directory` | Names the operator |
| `open` → `stopped` | `nava_app`, `nava_groupsync` | `objection` or `admin_present`; `admin_present` or `tenant_suspended` |

**The waiting period** goes into S100's trigger on `support_grant`. The move `pending → approved` is refused if both hold:

1. the tenant has a restore that is `open` and not lapsed, or `placed` less than 7 days ago;
2. `decided_by` has no administrators-group membership with `added_at` before that restore's `notice_at`. A missing `added_at` counts as "none".

It never reads `support_grant.created_at`, so **a new support request changes nothing** (R11). `nava-core` answers `409 admin_restore_wait` with the date.

| Attempt to get around it | Result |
|---|---|
| File a new request after the person became administrator | Refused (R11). ADR-029 D3 alone would allow it |
| The new administrator adds a second one, who approves | Refused (R11) |
| Remove the person from the group and add them again | `added_at` becomes later: still refused |
| Delete and recreate the account | A new principal with a later `added_at`: still refused |
| Change `placed_at` or `not_before` | No role has the right (R6); the trigger refuses the owner (R14) |
| Stop the restore after it was placed | Not possible (R13) |

Rows without an R number follow from the rule and weren't tried.

**Rights added**

| Role | Gains |
|---|---|
| `nava_directory` | On `admin_restore`: read, insert the request columns, update `state`, `confirmed_by`, `contact_reference`, `stopped_by_operator`. Read `tenants (state_version)`, `tenant_admin_group`, `group_members`, and `principals (tenant_id, id, kind, enabled, deleted_at)`, for `active` tenants. Insert its own entries in both logs |
| `nava_groupsync` | On `admin_restore`: read, update `state`, `keycloak_user_id`, `written_at`, `stop_reason`. Read its tenant's `tenants (id, state, state_version)`. Insert its own entries in `audit_log` |
| `nava_app` | On `admin_restore`: read all but `contact_reference`, update `state`, `stopped_by`, `stop_reason` |
| `nava_onboard` | On `admin_restore`: read only |

Every policy names its own tenant. None looks across tenants.

## 4. Attacks

### Two dishonest operators

Goal: an administrator they control, who approves their own support request.

| Step | They try | What happens |
|---|---|---|
| 1 | One of them does it all | Refused: the second must be another operator (R4) |
| 2 | Name an outside address | Refused: not in the tenant's domains (R2) |
| 3 | Name an invented address inside the domain | They must sign in with it through the customer's login system, where they have no account. **This ends the attack for operators without an account at the customer.** |
| 4 | Point the company sign-in at their own server | No route changes it for a running tenant (ADR-016-A1). One planted during setup is what the handover check looks for (ADR-007-A4) |
| 5 | Use a real account at the customer, their own or an accomplice's | Everyone there sees name, date and both operators for 7 or 14 days, and one click ends it |
| 6 | Hide the notice by suspending the tenant | The restore can't finish (R8) |
| 7 | Nobody objects, so the person becomes administrator. They file a support request and approve it | Refused for 7 days, also for a new request and for an administrator the person adds (R11). The notice stays visible |

**What this doesn't prevent.** After step 5, with a real account and nobody objecting, they have an administrator, and after the wait that person can approve. From day one that administrator can also read what the tenant's access rules give administrators, without any support request. **So the controls that count are steps 3 and 5; the waiting period is the third line.** Proposed as a Medium risk; Security rates it.

### A taken-over `nava-onboard`

| It has | What it can do |
|---|---|
| Nobody signed in | **Nothing.** Its database role can only read `admin_restore` (R1), and `nava-directory` refuses a call without an operator's token |
| One operator's copied session (up to 10 hours) | File, or stop. Not confirm its own request |
| Two operators' copied sessions | File and confirm. Then steps 3, 5, 6 and 7 above apply: it has no account at the customer. It can't hide the notice, because `nava-core` shows it. An alert goes out |

A taken-over `nava-directory` or `nava-groupsync` can already make a false sign-in (AR-030, AR-TICK-40-01). This design doesn't change that. Whoever has Keycloak's administrator password can add an administrator by hand and skip all of this, as today.

## 5. Who is told, and what is logged

| Whom | How | When |
|---|---|---|
| All staff of the tenant | Notice in our console, from an `admin_restore` object in `GET /me`. Not for outside users, apps or support sessions | From the confirmation to the end of the waiting period |
| The customer's contact | Operator 2 asks, through a contact we had before setup | Before confirming |
| Two of our people (ADR-027 D7) | Alert `AdminRestoreConfirmed` (warning) | At the confirmation |
| Everyone by email | **Not in this version:** mail to staff isn't built. Added when it is | Trigger: the first mail to a tenant's staff ships |

| Log | Entries, each in the same transaction as the change |
|---|---|
| The tenant's `audit_log`, new subject `admin_restore` | Filed, confirmed, stopped (by whom and why), placed. Operators by name |
| Our `platform_audit_log`, same subject | Filed, confirmed, stopped by an operator. `nava-groupsync` gets no right on this log; operators see the outcome on the row |

The candidate's address is personal data: it is in the row and the notice, and in no log. Both logs hold the restore's id.

## 6. Interfaces and amendments

| Route | Who | Answers |
|---|---|---|
| `POST /api/v1/operator/tenants/{tenant}/admin-restores` `{email, reason}`; the `Idempotency-Key` is a UUID and becomes the id | Operator | 201; repeat 200; 404; 409 `admin_restore_open`, `admin_group_missing`, `tenant_not_active`, `operator_profile_incomplete`; 422 address; 503 |
| `POST …/admin-restores/{id}/confirm` `{contact_reference}` | Another operator | 200, repeat by the same operator 200; 404; 409 `second_operator_required`, `admin_restore_closed`; 422; 503 |
| `POST …/admin-restores/{id}/stop` | Operator | 200, repeat 200; 404; 409 `admin_restore_closed`; 503 |
| `GET …/admin-restores` | Operator | 200; 404 |
| `POST /api/v1/admin-restores/{id}/stop` | Tenant's staff, own console | 200, repeat 200; 403 `client_not_allowed`; 404; 409 `admin_restore_closed` |
| `GET /api/v1/me` | As today | Gains the optional `admin_restore` |
| Approve a support request (S100) | Administrator | New: 409 `admin_restore_wait` |

**Amends ADR-016-A1**

| Place | Change |
|---|---|
| "What `nava-directory` accepts" | Three calls for `active` tenants: file, confirm and stop a restore. **None of them changes Keycloak** |
| "Database", I1 and I3 | `nava_directory` is no longer read-only: it writes `admin_restore` and its log entries, nothing else |
| AR-030 text | "no write access to the database" becomes "it can write only restore requests and their log entries" |
| AR-TICK-1479-01 text | Add: with two operators' copied sessions it can start a restore, which the customer sees and can stop |
| A1-8, CI-A4, CI-A6 | The new alert; the new calls in every tenant state; `nava_onboard` can't write the table |

**Amends ADR-029:** D3 and D10 gain the waiting period; D13 points here. **ADR-012-A1** A1-12 gains D13. **ADR-004-A3** A3-6 and A3-7: `nava_directory` becomes a second role that may write `platform_audit_log`, for this subject only. **ADR-022:** the table is exported and deleted with the tenant, without `contact_reference`.

**Order:** after S95 (`nava-directory`) and S100 (`support_grant`). Neither has started.

## 7. Invariants (ADR-001)

| Invariant | Effect |
|---|---|
| I1 tenant wall, I3 least rights | Hold. Own-tenant policies only (R2, R17). `nava_directory` gains one table to write |
| I2 tenant from a verified source | Holds. Operator routes name the tenant after the token check (ADR-018 D11); staff routes use their own |
| I4 one write path, I7 safe to repeat | Hold. Log entry in the same transaction; every call and the Keycloak step can be repeated |
| I5 one authorization layer, I8 contracts | Hold |
| I6 workflows, I9 chains | Not touched. A timer in the row, not a workflow, because the 5-minute sync already runs |

## 8. Options considered

| Option | Why not |
|---|---|
| **A colleague at the customer must confirm (runner-up)** | Stronger than silence: attackers would need two accounts there. But a tenant with one user could never be helped. Security may ask for it, for tenants that have other staff |
| `nava-onboard` writes the request | A taken-over service would only need to invent two operator names |
| `nava-directory` changes Keycloak itself | A second way to make administrators, next to `PlaceInvitee`. It would have to repeat those checks and keep time |
| `nava-directory` stays read-only and signs a statement | Needs a new key, and a program that checks it |
| Reopen the setup invitation (`pending_invite`) for running tenants | It has no notice and no second operator, and `nava_onboard` writes it |
| One operator | One stolen session would start it. ADR-022 also needs two for a final export |
| Only a wait after the person is administrator | They could read tickets from the first minute |
| The wait counted from the support request | A new request gets around it |
| The wait only for the restored person | They add a second administrator, who approves at once |
| The two operators may never get approval from this administrator | A team of two could then never support that customer |
| A call to Keycloak to see disabled accounts | `principals.enabled` already has it |

## 9. Risks

| # | Risk | Proposed | Owner | Revisit |
|---|---|---|---|---|
| R-1 | Two operators with a real account at the customer succeed if nobody objects | Medium | Security & Multi-Tenancy Reviewer | First objection by a customer, or mail to staff ships |
| R-2 | At a tenant where nobody else signs in, nobody sees the notice. Only the contact and the alert remain | Medium | Security & Multi-Tenancy Reviewer | Mail to staff ships |
| R-3 | An administrator away for more than 14 days gets a second one beside them | Low | Solution Architect | First case |
| R-4 | One person can keep stopping restores | Low | Technical Lead | A second stop at one tenant |
| R-5 | A suspension during the last 7 days hides the notice, and the wait runs on | Low | Security & Multi-Tenancy Reviewer | With R-1 |
| R-6 | With one operator, no restore is possible | Low | CTO | Such an installation goes live |
| R-7 | The whole design rests on the company sign-in being the customer's. For a tenant without a passed handover check it isn't proven | As in ADR-007-A4 | Security & Multi-Tenancy Reviewer | That check changes |

## 10. Tests

| # | Test |
|---|---|
| **CI-R1** | Every role, old state and new state: only the moves of section 3 pass. Another tenant's row: not visible, 404 |
| **CI-R2** | With every credential in `nava-onboard`'s configuration and no operator token: no restore can be filed or confirmed |
| **CI-R3** | Same operator twice, foreign domain, an operator's own address, no address in the token: refused, nothing written |
| **CI-R4** | One second before `not_before`: not placed. After it, with a sign-in: placed once, and administrator after the next sync |
| **CI-R5** | Each `PlaceInvitee` condition false in turn: not placed |
| **CI-R6** | A listed administrator calls `GET /me`: stopped. A disabled one is enabled again: not placed. A support session of theirs doesn't stop it |
| **CI-R7** | Suspend and reactivate during the notice: not placed |
| **CI-R8** | In the waiting period, straight in the database and through the API: the new administrator and one they add are refused, for an old and a new request. An older administrator can approve. After 7 days the new one can |
| **CI-R9** | A crash between the commit of `placed` and the Keycloak change, and one after the change: the person becomes administrator, and the wait applies |
| **CI-R10** | Switching the two-person rule off as `nava_onboard` is refused until the wait ends |
| **CI-R11** | Every route of section 6 with every status; invalid input writes nothing; a repeat writes once |

## 11. What was checked, and what wasn't

**Read in the code on `main`:** `PlaceInvitee` and its checks (`internal/identity/keycloak/invitee.go`), the copy of `enabled` and the tombstones (`internal/groupsync/apply.go`), `group_members.added_at` (`20261214103000_access_change_request.sql`), `tenants.state_version` (`20261220020000_tenant_suspension.sql`), invitations only during setup (`00006_pending_invite.sql`).

**Tried:** the moves, both periods and the waiting rule, 17 cases, PostgreSQL **17.11**, simplified tables, with a shifted clock. All as described.

**Not verified. For the Technical Architect:**
1. **V1:** every client a tenant's staff uses calls `GET /me`. If one doesn't, a working administrator could go unnoticed in case (b).
2. **V2:** `GET /me` can write that one row without slowing down. It would write only for an administrator while a restore is open.
3. **V3:** `PlaceInvitee` can be split into "check" and "add to group", with a commit in between. Today both run inside one transaction, and before the cycle copies Keycloak's state. This design needs them after it (D2).
4. **V4:** Keycloak shows a login that the customer disabled in its own system as still enabled. I expect so, because Keycloak hears of a person only when they sign in. D1 (b) rests on it.
5. **V5:** no Keycloak lock applies to a person without a password there (D4).

**For the Postgres & Data Modeling Specialist:** the real schema on the version we ship; the policies `nava_groupsync` needs on `tenants`; a restore being placed while a support request is approved; the commit checks for the new log subject.

## 12. Questions for reviewers

| # | To | Question | My proposal |
|---|---|---|---|
| Q1 | Security | Is silence for 7 days enough, or must a colleague confirm where one exists? | Silence, with R-1 and R-2 accepted |
| Q2 | Security | May all staff see the candidate's email address? Elsewhere we show names only | Yes: without it nobody can judge the notice |
| Q3 | CTO | 7, 14 and 7 days: judgement, not measurement | Keep |
