---
type: adr-amendment
id: ADR-007-A3
title: "Amendment A3 to ADR-007: staff can no longer create a program's sign-in that reads a customer's tickets"
status: ACCEPTED
date: 2026-12-27
issue: TICK-1835
rfc: "RFC-058 rev 1 (docs/adr/ADR-007/A3/rfc/RFC-058-integration-accounts-operators-register.md; rev 0 in rfc/rev-0/)"
supersedes: "[[ADR-007-embedding-widget-and-sdk]] D4 (integration accounts, shipped as S24)"
amends: "[[ADR-007-embedding-widget-and-sdk]] D13, RR2; [[ADR-011-inbound-caller-identity]] D5, IR6; [[ADR-012-ai-in-workflows]] D9; [[ADR-016-A1-operator-service-least-access]] A1-8, its table of nava-directory calls, R1; [[ADR-025-app-principal-and-scoped-tokens]] D2, D3"
evidence: "docs/adr/ADR-007/A3/spikes/ (PostgreSQL 16.10); docs/adr/ADR-007/A3/critique/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); CTO (rulings on CI-E5, on keys of staff who leave, on a separate issue for sign-in addresses, on S34 and S40 waiting, on S20 and S91 going before S40, and on removing S24)"
---

# ADR-007 amendment A3: staff can no longer create a program's sign-in that reads a customer's tickets

**Status: ACCEPTED, 2026-12-27**, by the Solution Architect, after the comprehension check. The Technical Architect, the Postgres & Data Modeling Specialist and Security approve. Nothing is built yet.

> **Amended by [ADR-007-A4](ADR-007-A4-customer-approves-sign-in-addresses.md)** (ACCEPTED, 2026-12-28; not built yet). It closes the two open routes of A3-6 and rates them; `PUT /operator/external-connections/{id}` is open today too. It changes the marks of A3-7 and CI-N6, and the handover check of A3-11 compares every setting of the staff sign-in server.

> **To be corrected by [ADR-007-E4](ADR-007-E4-agents-before-app-keys.md)** (PROPOSED, 2026-12-31). "Order of work" and CTO decision 1: S40 waits only for the agent part of S20 and S91. S34 still waits for both. E4 also settles how an installation is marked as an agent.

**What changes:** our staff can no longer create a sign-in with which a program reads a customer's tickets. A customer connects its own software by installing an "app", and its own administrator creates the app's key (its password). The sign-ins our staff created earlier stop working.
**Why:** whoever creates such a sign-in sees its password. Once the customer switches it on, that person can read the customer's tickets without approval, end time or log.
**What you'll see when it's done:** a staff member who tries to create one is refused. A password from an old one is refused too, even if the customer had switched it on.

> **This removes something we shipped.** Story S24, accepted, lets a customer's own server sign in and work with tickets today. That stops when this is built, and works again, through apps, when S91 ships.
>
> **Two planned stories must now wait for S20 and S91:** S34 (incoming webhooks) and S40 (the first AI agent on a ticket). Both were designed on the sign-ins that end here. S20, S91, S34 and S40 are all in `backlog`.
>
> **Decided by the CTO on 2026-12-27, after the owner left both questions to the CTO:**
> 1. **S20, then S91, go into the order of work before S40.** The [order set that day](../delivery/decisions/2026-12-27-workflows-ai-connectors-first.md) paused them. The [change to it later that day](../delivery/decisions/2026-12-27-workflow-builder-first.md) puts the workflow builder ahead of AI and doesn't name them either. `Plan ADR-007-A3` updates that order and the plans for S34 and S40.
> 2. **S24 is removed.** Nobody named a customer, pilot or demo that needs it. If one turns up before the removal is built, the CTO looks at it again.

**Codes used below:**
- **Tenant** = one customer. **Operator** = one of our staff. **Integration account** = a program's sign-in that an operator registers for one tenant (`kind: integration`). **Secret** = its password.
- **App** = a program that a tenant's administrator installs, with its own account and **key** ([ADR-025](ADR-025-app-principal-and-scoped-tokens.md)). **Installation** = one app installed for one tenant. **Two-person rule** = a second administrator must agree to wider access.
- **S20** (TICK-684) builds app keys, **S91** (TICK-1682) lets apps reach tickets, **S92** (TICK-1683) adds the screens. **S95** (TICK-1731) builds [ADR-016-A1](ADR-016-A1-operator-service-least-access.md). **S101** (TICK-1774) = staff access that the customer approves and sees in a log ([ADR-029](ADR-029-support-access.md)).
- **`nava-core`** = the API customers use; **`nava_app`** = its database role. **`nava-onboard`** = the service operators use; **`nava_onboard`** = its role. **`nava_migrator`** = the role that owns the tables and runs migrations. **`nava-directory`** = the planned program that alone holds the password for Keycloak.
- **Keycloak** = our sign-in system. **Registry** = table `embedding_client_registry`, one row per registered client. **Enable** = the administrator's row in `embedding_client`. **Client gate** = the check of both on every request. **Group sync** = the job that copies accounts from Keycloak into the table `principals`. **Host application** = a customer's web page that shows our screens (`kind: browser`).
- **Access rule** = an administrator's rule about who sees or changes which tickets; a **mask** hides single fields. **`records:*`** = an app's permissions for tickets. **Kit** = the test material with which a story is accepted. **TICK-1733** = the review in which Security read tickets with such an account; **AR-TICK-1733-01** is that risk, and **AR-TICK-792-02** the risk of a leaked secret.
- **TICK-1874** = separate design work on sign-in addresses that operators set up. **CI-…** = tests. **AR-…** = rows in the [accepted risks register](../security/accepted-risks.md).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 ("Invariants", below).

## Decision

| # | Decision |
|---|---|
| **A3-1 · who creates the secret** | A tenant's program signs in only as an installed app. The tenant's administrator creates the key in our own console, and it is shown once, to them. They replace or revoke it themselves. |
| **A3-2 · registration ends** | `POST /api/v1/operator/embedding-clients` with `kind: integration` answers `422 invalid_embedding_client`, pointer `/kind`, and writes nothing. `kind: browser` is unchanged. The code behind it is deleted in the same PR. |
| **A3-3 · the database enforces it** | The registry gets `CHECK (kind <> 'integration' OR state = 'retired')`. It binds every role, so neither a bug in `nava-onboard` nor a takeover of it can add or revive one. |
| **A3-4 · access** | An app can't join a group, the admins group included. It sees only tickets whose access rule names it. Naming it, giving it more `records:*` permission, or making another key for tickets needs a second administrator while the two-person rule is on (ADR-025 D13, D14, D16). No operator route touches apps or keys. |
| **A3-5 · existing accounts** | **All are retired in one migration,** enabled or not. An operator may have kept any of those secrets, and nothing we store can show otherwise. |
| **A3-6 · general rule** | For a tenant that is `active` or `suspended`, no operator route may return, set or reset a credential that can read that tenant's tickets, or widen what one reaches. Support access is the one approved exception. **Two routes break this rule today and stay open** (below). |
| **A3-7 · checked by a machine** | Every operator operation in the OpenAPI file carries `x-nava-operator-credential`: `none`, `approved` (support access only) or `open:TICK-1874`. A test fails when it is missing, when a new operation is marked `open`, or when an answer has a secret-like field. |
| **A3-8 · `nava-directory`** | It never gets the calls "create an integration client" and "bind an integration account", nor the alert `IntegrationAccountBound`. |
| **A3-9 · webhooks** | A webhook address acts as an enabled installed app of its tenant, not as an integration account. **Rights:** the installation's permissions ∩ access rules and masks. **Alive:** the installation is `enabled` and its account isn't closed, checked at the four points of [ADR-011](ADR-011-inbound-caller-identity.md) D5: when the address is saved, in both transactions that take in an event, and when the ticket is written; otherwise the event ends as `rejected_principal`. **Audit log:** `source = 'inbound'`, a word S34 adds, with the installation id as `source_ref`. **Limits:** only the address's own rate limits (ADR-011 D12); the app's share counts API calls, and a webhook makes none. |
| **A3-10 · AI agents** | Each agent is an installed app with an account of kind `app` and **never an app key**. `nava-core` makes the account when an administrator installs the agent. Our agents run in our worker; a customer's agent uses its run token, which is valid for one run only ([ADR-012](ADR-012-ai-in-workflows.md) D6). **Rights:** the installation's permissions ∩ the step's tools and its one ticket ∩ access rules and masks. A rule must name the agent. The audit source stays `ai`. |
| **A3-11 · when staff leave a customer** | S92's app list flags every live key whose issuer is no longer an enabled administrator. The key keeps working (ADR-025 R5). The customer's own administrator confirms the handover check (below). |

**A3-6: the two open routes** (owner: Architecture squad, TICK-1874)

| Route | What an operator could do | Rating |
|---|---|---|
| `POST /operator/embedding-clients`, `kind: browser` | Add a redirect address of their own, which the administrator isn't shown, and collect a user's sign-in there | Medium, exploitable today |
| `POST /operator/external-connections` | Connect a sign-in server they control for the support page. Once someone has signed in through it, sign in as them and read their own tickets | Low |

**A3-11: the handover check.** The customer's administrator confirms in writing, through a contact we already had and not one taken from the platform:
1. Every administrator is one of theirs.
2. The sign-in server of their own staff is theirs. They send us its address, read from their own system, and we compare it with the one we stored; no customer screen shows that one yet.
3. Every enabled host application and company connection is one they asked for.
4. Every app and live key was issued by one of their administrators. All others are revoked.

## The upgrade

1. **List the accounts,** as database superuser; no service role can read both tables. For accounts never enabled, the tenant is in the platform log. Tell each administrator who uses one the date, and that an app replaces it.
   ```sql
   SELECT r.client_id, r.display_name, r.created_by, r.created_at, c.tenant_id, c.state
   FROM embedding_client_registry r LEFT JOIN embedding_client c USING (client_id)
   WHERE r.kind = 'integration';
   ```
2. **Stop the old `nava-onboard`,** migrate, then start the new one. The old one would create a Keycloak client before the database refuses it.
3. **Migrate, in one transaction and exactly this order.** Other orders fail (tested):

   | Step | What |
   |---|---|
   | 1 | `SET LOCAL lock_timeout = '5s'`; add A3-3's check as `NOT VALID` |
   | 2 | Create temporary SELECT and INSERT policies for `nava_migrator` on `platform_audit_log`, both with the condition below |
   | 3 | Retire the active integration rows, and write one log entry for each |
   | 4 | `SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE` |
   | 5 | Drop both policies, then `VALIDATE` the check |

   ```sql
   subject_type = 'embedding_client_registry' AND action = 'state_change'
   AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id()
   ```
   > **The log entries must use exactly `migration:adr-007-a3` as the actor and `state_change` as the action.** Anything else is refused with `42501`, and the whole migration rolls back.
4. **An old secret stops working on the next request:** the client gate reads the registry every time. The next group sync also closes the account.
5. **Delete the old clients in Keycloak by hand,** as Keycloak's own administrator. `tools/realm-upgrade` lists any that are left and fails while there is one. Once S95 is built, its drift check does this.
6. **Never delete a retired registry row.** Without it, group sync would treat a leftover account as a person.

**Rolling back** leaves the rows retired but **reopens registration** for an older `nava-onboard`.

**We can't tell whether a secret was already misused.** Reads by integration accounts aren't logged; changes are. If a real customer's account was enabled, we tell that customer.

## Order of work

- **A3-2, A3-3 and the changes on `main` are one PR.** [RFC-058](ADR-007/A3/rfc/RFC-058-integration-accounts-operators-register.md) §13 lists the files; without them the isolation suite doesn't load. S24's kit is withdrawn there, marked "superseded by ADR-007-A3; replaced by S91".
- **CI-E5 keeps running.** It proves that an account that isn't a person can't reach another tenant. Its client is registered as `browser` instead; the account under test stays `integration`. **That PR must show all five of its tests passing.**
- **In `main` before S101 is accepted,** and best before TICK-1861 and TICK-1862 (S95) start.
- **S34 and S40 start after S20 and S91.** S20 already has to allow accounts of kind `app` without a Keycloak id.

## Tests

| # | Test |
|---|---|
| **CI-N1** | Registering `kind: integration` is 422, with no Keycloak client, registry row or log entry. The same key again gives the same answer |
| **CI-N2** | Inserting an active integration row: `23514` as `nava_onboard` and as the owner, `42501` as `nava_app`. Setting a retired row to active: `42501` as `nava_onboard` and `nava_app`, `23514` as the owner |
| **CI-N3** | Upgrade with an enabled, a disabled and a never-enabled account: all retired, one log entry each, no migrator policy left. A token issued before gets `403 client_not_enabled`, then 401 after group sync, which never records the account as a person. The upgrade step fails while an old client is left in Keycloak |
| **CI-N4** | Security's test from TICK-1733, turned round: the account can't read a ticket, also after the administrator tries to enable it. Also in S101's kit |
| **CI-N5** | Registering a retired id as `browser` is 409. Every host client has service accounts off |
| **CI-N6** | A3-7's checks. The two known routes are reported as open, never as passed |
| **CI-N7** | `nava_onboard` has no right on `app_installation` or `scoped_token` (from S20) |
| **CI-N8** | S34: a webhook address accepts only an enabled app of its own tenant. Switching the app off ends the event as `rejected_principal` |
| **CI-N9** | S40: an agent has no app key, issuing one is refused, it can't join a group, and it sees no ticket until a rule names it. Group sync leaves it alone |
| **CI-N10** | S92: a live key is flagged once its issuer is disabled, deleted or no longer an administrator, and still works |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `POST /api/v1/operator/embedding-clients` | `kind: integration`: 422, nothing written, also when repeated. `kind: browser`: every scenario it has today |
| `PUT` and `GET /api/v1/embedding-clients/{client_id}` | A retired account: 404, nothing written. Another tenant: unchanged |

## Consequences

- **No program has its own sign-in to tickets until S91.** No production installation exists, and nobody named a customer, pilot or demo that needs S24 (CTO decision 2, above).
- **Apps can do less than integration accounts could:** no access through groups, no `getRecordHistory`, no publishing of ticket types or access rules. Keys last at most 90 days.
- **Agents count towards the 50 installations per tenant.** How a row is marked as an agent is settled in TICK-1361.

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall | Unchanged. The finding never crossed tenants |
| I2 tenant from a verified source | One token source fewer |
| I3 least rights | Stronger: one operator path to ticket credentials closes |
| I4 one write path, I5 one authorization layer | Hold. Each retirement commits with its log entry; apps pass the same rules |
| I8 contracts | One operation refuses a value it accepted, with a 422 it already documents |
| I6, I7, I9 | Not touched |

## Risks and residuals

**AR-TICK-1733-01 stays open on each installation until the migration has run there.** Accepting this ADR closes nothing. The same holds for AR-TICK-792-02. After the migration, the last two sentences of AR-TICK-1479-01's text in ADR-016-A1, about integration accounts, no longer apply.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** (AR-TICK-1835-01) | **Staff who set up a customer can keep a way in.** An operator enters the first administrator's address, the email domains and the staff sign-in server. (a) As that administrator they could install an app and keep its key for up to 90 days: Medium once S91 ships, not possible today. (b) If they control the sign-in server, they could sign in as staff long after every key is revoked: rated in TICK-1874. (c) With two administrators of their own, they meet the two-person rule alone. A3-11 shows this to the customer; it doesn't prevent it | Security & Multi-Tenancy Reviewer | S92 ships, TICK-1874 is accepted, or the first such key is found |
| **R2** (AR-TICK-1835-02) | **A customer hands its key to our staff: Medium,** not possible until S91 ships. Whoever holds the key reads what the app may read, and changes it if the app has `records:write`, for up to 90 days. Reads aren't logged, and changes appear under the app's name, so the customer can't tell it was our staff. The customer can revoke it alone. **Accepted by Security on two conditions:** (1) before S91 ships, the support runbook says never to ask for or accept an app key, and if one arrives, not to use it, to delete it and to ask the customer to revoke it; (2) S92's screen that shows a new key says "Don't share this key with anyone, including our support staff" | Security & Multi-Tenancy Reviewer | The first case, or S91 is about to ship without the runbook rule |
| **R3** (AR-TICK-1835-03) | The two open routes of A3-6 | Architecture squad | TICK-1874, built before S101 is accepted |

**Not verified:** the migration against the full schema (tested on the real registry and log tables, with stubs around them); CI-E5 with its changed client; that deleting a Keycloak client ends group sync's warnings about it; and that Keycloak returns a code to an extra redirect address without asking the user (R3).

## Rejected options

| Option | Why |
|---|---|
| Keep the accounts, and give the secret to the customer's administrator (runner-up) | It connects the customer-facing `nava-core` to the program that can reset any password, and leaves two ways to do one job. It is the fallback if someone needs S24 before S91, after its own Security review |
| The customer supplies a public key | An operator can register their own key, and only a person comparing fingerprints would notice |
| Only show the groups and refuse the admins group | The operator keeps a working secret |
| Keep the accounts and log every read | The log would show the customer's program, not our staff. Still no approval and no end |
| A separate account kind for AI agents | It needs its own copy of the protections S91 builds, so it saves no time |
| Stop a key when its issuer leaves | It would stop customers' apps whenever an employee leaves |

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems.

**Result:** PASS
1. **Axis moved:** none by itself. It removes a step that needs our staff, which ADR-025 already counts.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** security isn't traded away; I3 gets stronger.
