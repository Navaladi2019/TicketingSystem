---
type: rfc
id: RFC-064
title: "Giving a customer an administrator again when none is left"
status: REVISED (rev 1, after round 1)
date: 2027-01-01
issue: TICK-1790
story: S102 (TICK-1775)
becomes: "ADR-031 (next free number, assumed). It carries the amendments to ADR-016-A1 and ADR-029 listed in section 6"
evidence: "rfc064_rev1.sql, .txt (PostgreSQL 16.10, simplified tables); sp064_sessions.py, sp064_roles.py, sp064_sessions.txt (Keycloak 26.8.1); the reviewers' scripts on TICK-1790"
---

# RFC-064: giving a customer an administrator again

> Archived with [ADR-031](../../ADR-031-restore-an-administrator.md). **The ADR is normative; where they differ, it wins.** What it changes in this text is listed there under "What is normative".

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead (section 7).

**What changes:** when a customer has no administrator left, two of our staff can together name one of the customer's own people as the new administrator. Everyone at the customer sees this for at least 7 days first. If there is a colleague who can agree, one of them has to, and any of them can stop it.
**Why:** nothing does this today for a customer who is already running. Without an administrator nobody can approve support access either, so that customer can't get help.
**What you'll see when it's done:** a notice in the customer's ticket system says who will become administrator, on which day, and which two of our staff asked for it. After that day the person can manage the settings. For 7 more days they can't approve support access or widen access rules, and the screen gives the date from which they can.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Listed administrator** = a person in the tenant's administrators group whose account is enabled. **Candidate** = the person to become administrator. **Company sign-in** = the tenant's own login system, through which all its staff sign in.
- **Keycloak** = our sign-in system. **`nava-onboard`** = the service operators use. **`nava-directory`** = the small internal program that alone may change Keycloak for `nava-onboard` and checks the operator's sign-in itself. **`nava-core`** = the API customers use; its database role is **`nava_app`**. **`nava-groupsync`** = the job that copies people and groups from Keycloak every 5 minutes, and already makes invited people administrators. **`nava_onboard`**, **`nava_directory`**, **`nava_groupsync`** = the database roles of those services.
- **ADR-016-A1** = what `nava-onboard` may hold and `nava-directory` accepts. **ADR-029** = support access; its D3 says who approves, D10 what the database enforces, D13 "no approval, no access". **Two-person rule** = a second administrator must agree before more people can see something (ADR-012-A1).
- **Colleague** = another enabled person of the tenant who may be asked to agree; D16 has the exact rule. **Session** = one sign-in as Keycloak records it.
- **S95** (TICK-1731) builds ADR-016-A1. **S100** (TICK-1773) builds the approval of support access. **P1 to P23** = cases in the trial run. **CI-R*n*** = tests. **SEC**, **PG**, **TA** = the round 1 critiques of Security, the Postgres specialist and the Technical Architect.

## 1. Summary

- **Two operators, the tenant's own company sign-in, and a public notice.** One operator files, another confirms. The candidate must sign in through the company sign-in, which our staff can't change for a running tenant.
- **`nava-onboard` gets no right to do this.** `nava-directory` checks both operators' sign-ins and writes the request. `nava-groupsync` makes the person an administrator, with the checks it already has for invitations. No new service.
- **The notice runs before the person becomes administrator, and silence isn't consent.** A colleague must click **I agree**. Where there is no colleague, time alone decides.
- **The database enforces the agreement and all periods.** The wait for support approvals starts only when the person really is an administrator in our database, and a new support request doesn't get around it.
- **To accept:** a tenant with no administrator waits at least 7 days for one and 14 for support access. If a gone administrator is still listed, it is 14 and 21, or 30 and 37 if there is also no colleague. **The 30 days need the CTO's yes** (section 12). Two dishonest operators need two accounts at the customer, or one and a colleague who is fooled (section 4).

## 2. Decisions

| # | Decision | Why, or what it prevents |
|---|---|---|
| **D1 · two cases** | **(a) Nobody listed:** every administrator left the group, was disabled in Keycloak, or was deleted. **(b) Listed but gone:** someone is still listed but no longer signs in. | (b) is the usual case: when the only administrator leaves the company, nobody tells our Keycloak, and the account stays enabled |
| **D2 · who establishes it** | **The database,** when the second operator confirms. It stores the listed administrators in `listed_admins`, from `tenant_admin_group`, `group_members` and `principals` (`kind = 'user'`, `enabled`, not deleted). No operator types it | An operator can't claim it. If it can't see the group or a member's account, it raises an error, never "nobody". The data can be old if the sync has stalled, so the check runs again when the person is placed, after that cycle has copied Keycloak's state |
| **D3 · disabled administrators** | **Covered without a new Keycloak call.** `nava-groupsync` already copies Keycloak's `enabled` into `principals.enabled` | Answers the gap in A1 |
| **D4 · locked out** | A lock at the customer's own login system is invisible to us. It falls under (b). Keycloak's own lock after wrong passwords doesn't matter: tenants' staff have no password there | No false claim that we can see it |
| **D5 · a working administrator stops it** | While the notice runs, `nava-groupsync` asks Keycloak in every cycle for the sessions of **every enabled member** of the administrators group, listed or not. One used after the notice began stops the restore (`admin_present`). The database also refuses to place anyone while an enabled administrator exists who wasn't listed | Covers every client, because every sign-in goes through Keycloak. `GET /me` only reads. No new right: `view-users` is enough, and `nava-groupsync` has it |
| **D6 · two operators** | One files. Another confirms within 72 hours, after asking the customer through a contact we had before, and only if the customer's handover check (ADR-007-A4) has passed. Both references are required. `CHECK (confirmed_by <> filed_by)` | One dishonest operator or one stolen session isn't enough. We can't check the references, so nothing relies on them |
| **D7 · who can be named** | An email address in one of the tenant's own domains, different from both operators' addresses. A missing operator address counts as equal, as in ADR-029 D3 | |
| **D8 · proof of belonging** | The candidate signs in through the company sign-in. `nava-groupsync` then applies today's `PlaceInvitee` checks: account enabled, address verified by the company sign-in, every link to this tenant's company sign-in, member of this organization only, in no other tenant's group. **They must have signed in after the notice began,** seen as a session, or nobody is placed. If the tenant already has an account with that address when operator 2 confirms, only that Keycloak account counts | An emailed link or a call would be proof that our staff judge. This one the customer's own system gives |
| **D9 · notice** | Counted from the confirmation: **7 days** in case (a), **14** in case (b), **30** in case (b) if there is no colleague. All tenant staff see it on every page of our console: the candidate's address, the name if we already have one from the company sign-in, the date, both operators' names, the reason as plain text marked "written by our staff", **I agree** and **Stop this** | 7 days always hold five weekdays. 14 cover a two-week holiday. 30 are for a two-person customer whose administrator is away for three weeks |
| **D10 · anyone can stop it** | Any enabled person of the tenant (`kind = 'user'`), in our own console, until the person is placed, also after someone agreed. Any operator too. No operator can override a stop. Colleagues and operators see who stopped it. A new restore can be filed | Stopping only delays help; it opens nothing |
| **D11 · suspension** | If the tenant is suspended at any time during the notice, the restore can't finish, even after reactivation (`state_version` must be the same) | While suspended, nobody sees the notice. A taken-over `nava-onboard` can suspend |
| **D12 · waiting period** | **From the confirmation until 7 days after the person has become administrator in our database, only the administrators in `listed_admins` can approve support access.** The same holds for a colleague's request for wider access (`access_change_request`). Section 3 | Also covers a second administrator whom the new one adds. If the change in Keycloak is late, the wait starts late too |
| **D13 · two-person rule** | During the notice and the waiting period it **counts as on, whatever the setting says.** One condition in `twoPersonOn`, which every check that asks "is the rule on?" must use. Showing and changing the setting still use the stored value | Refusing to switch it off isn't enough: an operator could do that before filing |
| **D14 · fixed periods** | They are constants in the database function, not settings | Configuration can't shorten them |
| **D15 · logs** | Section 5 | |
| **D16 · a colleague must agree** | If at least one colleague exists, at the confirmation or when the person is placed, **one of them must click "I agree"**, or the restore lapses. In our own console only. The button says: "Agree only if you know this person and your company wants this."<br>**Colleague** = `kind = 'user'`, enabled, not the candidate, not in `listed_admins`, and not using an operator's address. Someone without an address counts as a colleague but can't agree. When the person is placed, the one who agreed must still qualify | The database can't tell "nobody objected" from "nobody looked" |
| **D17 · the address goes away** | The trigger erases the candidate's and both operators' addresses when the restore is stopped, and when the person has become administrator. After that the notice shows the address from the person's own account | Kept no longer than needed |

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
  participant D as nava-directory
  participant P as PostgreSQL
  participant T as Customer's staff
  participant G as nava-groupsync
  A->>D: file, through nava-onboard, own token
  D->>P: row filed
  B->>D: confirm, through nava-onboard, own token
  D->>P: row open, notice starts
  T->>P: a colleague agrees, through nava-core
  G->>P: the candidate has signed in, noted
  Note over P: 7, 14 or 30 days
  G->>P: row placed, commit
  G->>G: add the person to the group in Keycloak
  G->>P: next cycle, membership copied, admin_since set
  Note over P: 7 days without support approvals by new administrators
```

**The order in `nava-groupsync`. Today's code for invitations does it differently, and must not be copied:**

1. **After** the cycle has copied Keycloak's state (or found it unchanged), in the same transaction: close what has lapsed, look for working administrators, note the candidate's session, and move `open` to `placed` if everything holds. Never before the copy.
2. **Commit.**
3. A second transaction takes the tenant's sync lock and reads the row again. For a row that is `placed` without `admin_since`, it repeats the `PlaceInvitee` checks and that the tenant is `active`, then adds the person to the group in Keycloak. If a check fails, it adds nobody in this cycle.
4. A later cycle copies the new membership and sets `admin_since` in that same transaction. The trigger refuses this while the membership isn't in our database.

- **Why commit first:** if the commit failed after the Keycloak change, the person would be administrator while the row still said `open`, and no wait would apply.
- **Why `admin_since` and not "Keycloak answered":** if the sync stalls for 7 days after the Keycloak change, the person becomes administrator with us only when it recovers. A wait counted from the Keycloak change would be over by then.
- **If the person can never be added:** 7 days after `placed`, `nava-groupsync` closes the row as `not_added`, in the transaction of step 3 and only if Keycloak confirms that they aren't in the group. The wait still applies for 7 more days, in case a change was on its way.
- **A short visit can be missed.** The check runs every 5 minutes, and Keycloak drops a session at sign-out. The candidate must stay signed in for about 10 minutes; the notice says so. An administrator who signs out sooner still sees the notice and can stop it.

## 3. The database

New tenant table **`admin_restore`**, forced row-level security, key `(tenant_id, id)`, and at most one unfinished row per tenant: `filed`, `open`, or `placed` without `admin_since`.

| Group | Columns |
|---|---|
| Request | `email`, `reason`, `filed_by` (issuer, subject, name), `filed_by_email`, `filed_at` |
| Confirmation | `confirmed_by` (same three), `confirmed_by_email`, `contact_reference`, `handover_reference`, `notice_at`, `not_before`, `lapses_at` (14 days after `not_before`), `listed_admins`, `needs_agreement`, `state_version`, `candidate_principal_id` |
| Notice | `agreed_by`, `agreed_at`, `keycloak_user_id`, `candidate_seen_at` |
| Result | `placed_at`, `admin_since`, `stopped_at`, `stopped_by` or `stopped_by_operator`, `stop_reason` |

`agreed_by` and `stopped_by` are foreign keys to `principals` within the tenant, and the API takes them only from the token. No index beyond the key and the one-per-tenant rule.

A trigger allows only these moves, refuses every other role, the owner included, and sets every time itself:

| Move | Role | Conditions |
|---|---|---|
| new → `filed` | `nava_directory` | Tenant `active`, administrators group visible, address in the tenant's domain and not the operator's own |
| `filed` → `open` | `nava_directory` | Another operator, both references, within 72 hours, address not that operator's |
| `open`, sets `agreed_by` | `nava_app` | A colleague who may agree (D16), before `lapses_at` |
| `open`, sets `candidate_seen_at` | `nava_groupsync` | Once, and only for the known Keycloak account if there is one |
| `open` → `placed` | `nava_groupsync` | Candidate seen; between `not_before` and `lapses_at`; agreement if needed; tenant `active` with the same `state_version`; no enabled administrator outside `listed_admins` |
| `placed`, sets `admin_since` | `nava_groupsync` | Once, and only if the person is an enabled administrator in our database |
| `filed` or `open` → `stopped` | `nava_directory` | Names the operator |
| `open` → `stopped`, `objection` | `nava_app` | Names an enabled person of the tenant |
| → `stopped` | `nava_groupsync` | `admin_present`: an enabled administrator exists. `tenant_suspended`: `state_version` changed. `lapsed`: 72 hours without a confirmation, or past `lapses_at`. `not_added`: 7 days after `placed_at`, and no membership |

The trigger reads `tenants` only for `nava_directory` and `nava_groupsync`, and **a row it can't see is an error.** A repeated stop or agreement is answered by the service, which reads the row first.

**The waiting period** goes into S100's trigger on `support_grant`. The move `pending → approved` is refused if both hold:

1. the tenant has a restore that is `open` and not lapsed; or `placed` with `admin_since` empty or less than 7 days ago; or closed as `not_added` less than 7 days ago;
2. `decided_by` isn't in that restore's `listed_admins`.

ADR-029's own check, that the approver is an administrator now, stays. An administrator who was disabled at the confirmation also has to wait.

The rule never reads `support_grant.created_at`, so **a new support request changes nothing** (rev 0, R11). `nava-core` answers `409 admin_restore_wait`, with the date once it is known.

| Attempt to get around it | Result |
|---|---|
| File a new request after the person became administrator | Refused. ADR-029 D3 alone would allow it |
| The new administrator adds a second one, who approves | Refused: not in `listed_admins` (P17) |
| Let the Keycloak change fail for a week | Refused until 7 days after they really became administrator (P10, P11) |
| Remove the person and add them again, or recreate the account | Still not in `listed_admins` |
| Change a date | No role has the right (P21); the trigger refuses the owner (P20) |
| Two new administrators approve each other's wider access rules | Refused by the same rule on `access_change_request` (not tried) |
| Switch the two-person rule off before filing | Counts as on anyway (P18) |

**Rights added**

| Role | On `admin_restore` | Elsewhere, own tenant only |
|---|---|---|
| `nava_directory` | Read; insert the request; update `state`, `confirmed_by`, `confirmed_by_email`, both references, `stopped_by_operator` | Read `tenants (id, state, state_version)`, `tenant_email_domain`, `tenant_admin_group`, `group_members`, `principals (tenant_id, id, kind, enabled, deleted_at, email, keycloak_user_id)`. Both logs: insert, and read the commit check's columns, **for the subject `admin_restore` only** |
| `nava_groupsync` | Read; update `state`, `keycloak_user_id`, `stop_reason` | Read `tenants (id, state, state_version)`, **with a new row policy.** `audit_log`: as above, this subject only |
| `nava_app` | Read all but both references and both operators' addresses; update `state`, `agreed_by`, `stopped_by`, `stop_reason` | Nothing new |
| `nava_onboard` | Read | Nothing new |

- **One row policy per role and table,** each naming its own tenant and pinned by the catalogue check. Without one, the trigger must fail (P22), never pass.
- **The generated log policies are too wide:** today's generator would let the first two roles write entries on any subject. These two are written by hand.
- **The commit check on `platform_audit_log` fires only for `nava_directory`.** On every role it would block the staff's **Stop this**.

## 4. Attacks

### Two dishonest operators

Goal: an administrator they control, who approves their own support request.

| Step | They try | What happens |
|---|---|---|
| 1 | One of them does it all | Refused: the second must be another operator (P19) |
| 2 | Name an outside address | Refused: not in the tenant's domains |
| 3 | Name an invented address inside the domain | They must sign in with it through the customer's login system, where they have no account. **This ends the attack for operators without an account at the customer.** |
| 4 | Point the company sign-in at their own server | No route changes it for a running tenant (ADR-016-A1). One planted during setup is what the handover check looks for (ADR-007-A4) |
| 5 | Use a real account at the customer, their own or an accomplice's | **A colleague has to agree (P1),** and can't be the candidate or use an operator's address (P2). Everyone sees who is named and by whom, and one click ends it |
| 6 | Hide the notice by suspending the tenant | The restore can't finish (P16) |
| 7 | They have a second account there, or fool a colleague. The person becomes administrator, files a support request and approves it | Refused for 7 days, also for a new request and for an administrator the person adds. The notice stays visible |

**What this doesn't prevent.** After step 7 they have an administrator, who from day one can read what the tenant's access rules give administrators, without any support request. **So the controls that count are steps 3 and 5; the waiting period is the third line.** Where there is no colleague, only the periods, the contact and the alert remain. Security rates what is left **Medium** and doesn't call it a tenant-isolation gap, as long as D12 and D16 stay.

### A taken-over `nava-onboard`

| It has | What it can do |
|---|---|
| Nobody signed in | **Nothing.** Its database role can only read `admin_restore` (P20), and `nava-directory` refuses a call without an operator's token |
| One operator's copied session (up to 10 hours) | File, or stop. Not confirm its own request |
| Two operators' copied sessions | File and confirm. Then steps 3 and 5 to 7 above apply: it has no account at the customer. It can't hide the notice, because `nava-core` shows it. An alert goes out |

A taken-over `nava-directory` or `nava-groupsync` can already make a false sign-in (AR-030, AR-TICK-40-01). This design doesn't change that. Whoever has Keycloak's administrator password can add an administrator by hand and skip all of this, as today.

## 5. Who is told, and what is logged

| Whom | How | When |
|---|---|---|
| All staff of the tenant | Notice in our console, from an `admin_restore` object in `GET /me`, which only reads. Not for outside users, apps or support sessions | From the confirmation to the end of the waiting period |
| The customer's contact | Operator 2 asks, through a contact we had before setup | Before confirming |
| Two of our people (ADR-027 D7) | Alert `AdminRestoreConfirmed` (warning) | At the confirmation |
| Everyone by email | **Not in this version:** mail to staff isn't built. Added when it is | Trigger: the first mail to a tenant's staff ships |

| Log | Entries, each in the same transaction as the change |
|---|---|
| The tenant's `audit_log`, new subject `admin_restore` | Filed, confirmed, agreed (by whom), stopped (by whom and why), placed, became administrator. Operators by name |
| Our `platform_audit_log`, same subject | Filed, confirmed, stopped by an operator. `nava-groupsync` gets no right on this log; operators see the outcome on the row |

The candidate's address is personal data: it is in the notice, in no log, and in the row only until D17 erases it. Both logs hold the restore's id.

## 6. Interfaces and amendments

| Route | Who | Answers |
|---|---|---|
| `POST /api/v1/operator/tenants/{tenant}/admin-restores` `{email, reason}`; the `Idempotency-Key` is a UUID and becomes the id | Operator | 201; repeat 200; 404; 409 `admin_restore_open`, `admin_group_missing`, `tenant_not_active`, `operator_profile_incomplete`; 422 address; 503 |
| `POST …/admin-restores/{id}/confirm` `{contact_reference, handover_reference}` | Another operator | 200, repeat by the same operator 200; 404; 409 `second_operator_required`, `admin_restore_closed`; 422; 503 |
| `POST …/admin-restores/{id}/stop` | Operator | 200, repeat 200; 404; 409 `admin_restore_closed`; 503 |
| `GET …/admin-restores` | Operator | 200; 404 |
| `POST /api/v1/admin-restores/{id}/stop` | Tenant's staff, own console | 200, repeat 200; 403 `client_not_allowed`; 404; 409 `admin_restore_closed` |
| `POST /api/v1/admin-restores/{id}/agree` | A colleague, own console | 200, repeat 200; 403 `client_not_allowed`, `not_a_colleague`; 404; 409 `admin_restore_closed` |
| `GET /api/v1/me` | As today | Gains the optional `admin_restore`, with whether the caller may agree |
| Approve a support request (S100), or an access change request | Administrator | New: 409 `admin_restore_wait` |

**Amends ADR-016-A1**

| Place | Change |
|---|---|
| "What `nava-directory` accepts" | Three calls for `active` tenants: file, confirm and stop a restore. **None of them changes Keycloak** |
| "Database", I1 and I3 | `nava_directory` is no longer read-only: it writes `admin_restore` and its log entries, nothing else |
| AR-030 text | "no write access to the database" becomes "it can write only restore requests and their log entries" |
| AR-TICK-1479-01 text | Add: with two operators' copied sessions it can start a restore, which the customer sees and can stop |
| A1-8, CI-A4, CI-A6 | The new alert `AdminRestoreConfirmed`; the new calls in every tenant state; `nava_onboard` can't write the table |

**Amends ADR-029:** D3 and D10 gain the waiting period; D13 points here. **ADR-012-A1** A1-8 gains the waiting period and A1-12 gains D13. **ADR-004-A3** A3-6 and A3-7: `nava_directory` becomes a second role that may write `platform_audit_log`, for this subject only. **ADR-022:** the table is exported and deleted with the tenant, without the two references and the operators' addresses.

**Order:** after S95 (`nava-directory`) and S100 (`support_grant`). Neither has started.

## 7. Invariants (ADR-001)

| Invariant | Effect |
|---|---|
| I1 tenant wall, I3 least rights | Hold. Own-tenant policies only (rev 0: R2, R17; P22). `nava_directory` gains one table to write |
| I2 tenant from a verified source | Holds. Operator routes name the tenant after the token check (ADR-018 D11); staff routes use their own |
| I4 one write path, I7 safe to repeat | Hold. Log entry in the same transaction; every call and the Keycloak step can be repeated |
| I5 one authorization layer, I8 contracts | Hold |
| I6 workflows, I9 chains | Not touched. A timer in the row, not a workflow, because the 5-minute sync already runs |

## 8. Options considered

| Option | Why not |
|---|---|
| Silence for the whole notice counts as consent (rev 0) | The restore went through when nobody had looked (SEC S1) |
| A colleague must agree, always | A tenant with nobody else could never be helped |
| No restore at all if an administrator is listed and there is no colleague (runner-up to the 30 days) | The customer first needs a second person to sign in. That may be impossible for a one-person customer |
| `nava-onboard` writes the request | A taken-over service would only need to invent two operator names |
| `nava-directory` changes Keycloak itself | A second way to make administrators, next to `PlaceInvitee`. It would have to repeat those checks and keep time |
| `nava-directory` stays read-only and signs a statement | Needs a new key, and a program that checks it |
| Reopen the setup invitation (`pending_invite`) for running tenants | It has no notice and no second operator, and `nava_onboard` writes it |
| One operator | One stolen session would start it. ADR-022 also needs two for a final export |
| Stop on `GET /me` by an administrator (rev 0) | Widgets, the SDK and direct API callers needn't call it (TA V1), and it would make a GET write |
| Only a wait after the person is administrator | They could read tickets from the first minute |
| The wait counted from the support request | A new request gets around it |
| The wait only for the restored person | They add a second administrator, who approves at once |
| The two operators may never get approval from this administrator | A team of two could then never support that customer |
| A call to Keycloak to see disabled accounts | `principals.enabled` already has it |

## 9. Risks

| # | Risk | Rating | Owner | Revisit |
|---|---|---|---|---|
| R-1 | Two operators with two accounts at the customer, or one and a fooled colleague, succeed | Medium (Security) | Security & Multi-Tenancy Reviewer | Mail to staff ships, or a first objection by a customer |
| R-2 | Where there is no colleague, nobody has to agree and perhaps nobody sees the notice | Medium (Security) | Security & Multi-Tenancy Reviewer | Mail to staff ships |
| R-3 | An administrator away longer than the notice gets a second one beside them. A colleague agreed, or 30 days passed | Low | Solution Architect | First case |
| R-4 | One person can stop every restore | Low (Security) | Technical Lead | A second stop at one tenant |
| R-5 | A suspension after the person is placed hides the notice, and the wait runs on | Low | Security & Multi-Tenancy Reviewer | With R-1 |
| R-6 | With one operator, no restore is possible | Low | CTO | Such an installation goes live |
| R-7 | All of it rests on the company sign-in being the customer's, so on the handover check | As in ADR-007-A4 | Security & Multi-Tenancy Reviewer | That check changes |
| R-8 | Former employees whose account is still enabled count as colleagues. A customer with one real person left must get a second one to sign in and agree | Low | Technical Lead | First case |
| R-9 | A visit shorter than a sync cycle, or during a stalled sync, isn't noticed as a working administrator | Low | Solution Architect | First case |
| R-10 | For the 7 days, a tenant whose listed administrators are all gone can't widen its own access rules: the two-person rule counts as on and nobody may approve | Low | Solution Architect | First case |

## 10. Tests

| # | Test |
|---|---|
| **CI-R1** | Every role, old state and new state: only the moves of section 3 pass. Another tenant's row: not visible, 404 |
| **CI-R2** | With every credential in `nava-onboard`'s configuration and no operator token: no restore can be filed or confirmed |
| **CI-R3** | Same operator twice, foreign domain, either operator's own address, no address in the token, a missing reference: refused, nothing written |
| **CI-R4** | Each period, one second before and after, as the real roles with the real policies. **A colleague exists and nobody agrees: never placed.** Who may agree: P2. The one who agreed is disabled: not placed. A stop after an agreement: stopped |
| **CI-R5** | Each `PlaceInvitee` condition false in turn, no session since the notice, another Keycloak account with that address: not placed |
| **CI-R6** | An administrator uses only the widget: stopped in the next cycle. A disabled one is enabled again, **also during a sync stall: the first cycle after recovery doesn't place anyone** |
| **CI-R7** | Suspend and reactivate during the notice: not placed |
| **CI-R8** | In the wait, straight in the database and through the API: the new administrator and one they add are refused, for an old and a new request, for support and for wider access. A listed administrator can approve. 7 days after `admin_since` the new one can |
| **CI-R9** | A crash before and after each commit and the Keycloak change. **The Keycloak change fails for 8 days, and separately the sync stalls for 8 days after it: the wait still lasts 7 days from `admin_since`.** The person is disabled between `placed` and the Keycloak change: not added. `not_added` closes only without a membership |
| **CI-R10** | The two-person rule switched off before filing: in effect until the wait ends, at every place that asks for it |
| **CI-R11** | Every route of section 6 with every status; invalid input writes nothing; a repeat writes once |
| **CI-R12** | Take each new row policy away in turn: the move fails, never passes. Both roles can't log another subject. **Stop this** works |
| **CI-R13** | The production realm file has `permanentLockout: false` (test text: TA C6), and no client of the realm `nava` may ask for `offline_access` |

## 11. What was checked, and what wasn't

**Read in the code on `main`:** `PlaceInvitee` and its checks (`internal/identity/keycloak/invitee.go`), the copy of `enabled` and the tombstones (`internal/groupsync/apply.go`), `group_members.added_at` (`20261214103000_access_change_request.sql`), `tenants.state_version` (`20261220020000_tenant_suspension.sql`), invitations only during setup (`00006_pending_invite.sql`).

**Tried, rev 1:** 23 cases of the rules above, with the column rights of the table in section 3, PostgreSQL **16.10**, simplified tables, shifted clock (`rfc064_rev1.txt`). All as described. The Postgres specialist ran rev 0's rules and their own fixes on the real schema, with competing transactions; **rev 1's functions haven't run there.**

**Tried, SP-064-1:** on Keycloak 26.8.1, with `nava-groupsync`'s five roles and a user signed in through a stand-in company login, `GET /users/{id}/sessions` answers 200. `lastAccess` followed each refresh within a second. `view-users` is the right that allows it. After sign-out the list is empty. **Sessions made with `offline_access` don't appear in it,** hence CI-R13.

**Confirmed by the Technical Architect:** V3 (the check and the group change can be separated), V4 (a login disabled at the customer stays enabled in Keycloak), V5 (no lock without a password).

**Not verified**
- The new functions on the real schema, and two transactions meeting at the agreement or at `admin_since`.
- `support_grant` and `nava_directory` don't exist yet (S100, S95). The rule on `access_change_request` and the change to `twoPersonOn` aren't built.
- Whether a client in the realm `nava` can ask for `offline_access` today. Our production realm file doesn't name it.
- The cost of the extra session calls: one per enabled administrator per cycle, only for tenants with an open restore.

## 12. Question for the CTO

**Do you agree to 30 days instead of 14 if an administrator is still listed and there is no colleague to agree?** Security gave the failing scenario you asked for: a customer has two people, the only administrator is on leave for three weeks, and the other one works with the attackers. I recommend yes. If no, such a restore isn't offered until a second colleague has signed in.

## Response: round 1

### Blocking

| Point | Answer | Change |
|---|---|---|
| **SEC B1:** silence counts as consent | **Adopted,** all three rows of your table. The 30 days wait for the CTO | D9, D16, trigger; P1 to P8 |
| **SEC B2 and PG B2:** the wait can end before it starts | **Adopted, and moved one step later.** Both proposed `written_at`, set after the Keycloak change. The same gap opens if the sync stalls after that change, so the wait counts from `admin_since`: the membership is in our database. Each repeat checks the person and the tenant again | D12, section 2 "order", P10, P11 |
| **PG B2, way out** | **Adopted:** `not_added` after 7 days, under the sync lock, if Keycloak confirms. The wait lasts 7 more days | P12, P13 |
| **PG B1:** rights don't fit, trigger fails open | **Adopted.** Unseen rows are errors; the rights table lists every role and table | Section 3, P22, CI-R12 |
| **PG B3:** two-person rule switched off before filing | **Adopted.** Counts as on; rev 0's trigger on `tenants` is gone | D13, P18 |

### Non-blocking

| Point | Answer |
|---|---|
| TA C1 (order), C2 (any enabled administrator), C6 (pin the lock setting) | Adopted: section 2, D5, CI-R13. In C2 I don't exempt the candidate: while the row is `open`, nobody has added them, so if they are in the group they already are an administrator. For C1, the Keycloak change runs under the sync lock, so that it can't cross `not_added` |
| TA C3 (candidate must have signed in), C4 (sessions instead of `GET /me`) | Adopted, because SP-064-1 passed |
| TA C5, PG 2 (expired rows block new ones) | Adopted once, in `nava-groupsync` (`lapsed`), not also at filing. A new filing may wait one cycle |
| SEC N1 to N5, N7 | Adopted: D9 and D17, section 3, D8, D6 |
| SEC N6, PG "For Security" (two new administrators) | Adopted now: the same rule on `access_change_request`. The price is R-10: no wider access rules in that week |
| PG 1 (`listed_admins`, not `added_at`), 3, 4, 5 | Adopted: section 3. In 4, `admin_present` now comes from `nava-groupsync`, so it names no person |
| CTO: keep 7, 14 and 7 days | Kept, as constants |

Nothing was rejected.
