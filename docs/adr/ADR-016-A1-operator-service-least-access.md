---
type: adr-amendment
id: ADR-016-A1
title: "Amendment A1 to ADR-016: the operator service no longer holds access to every customer's data"
status: ACCEPTED
date: 2026-12-27
accepted: 2026-12-27 (Solution Architect verdict, TICK-1733)
issue: TICK-1733
rfc: "RFC-056, final text (docs/adr/ADR-016/A1/rfc/RFC-056-operator-service-least-access.md; rev 0 and rev 1 beside it)"
supersedes: none
amends: "[[ADR-016-operator-tenant-management]] R1, D11, D12; [[ADR-010-A1-sp2-caps-size-cap-app-only-publish]] A1-3 (one more role publishes access rules); [[ADR-029-support-access]] (runbook for a removed operator); AR-TICK-1479-01, AR-030, AR-TICK-40-01"
evidence: "docs/adr/ADR-016/A1/spikes/ (Keycloak 26.8.1, PostgreSQL 16.10); docs/adr/ADR-016/A1/critique/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (round 1 CHANGES; re-check: Postgres APPROVE, the other two approve with their texts included); CTO (rulings on nava-directory, the drift check, key order and the token limit; checked the text)"
---

# ADR-016 amendment A1: the operator service no longer holds access to every customer's data

**Status: ACCEPTED, 2026-12-27**, by the Solution Architect, after the comprehension check. Postgres approved. The Technical Architect and Security approved on condition that their texts go in; they are in, and the CTO checked them. No tie-break was needed. Nothing is built yet.

> **Corrected by [ADR-016-E1](ADR-016-E1-a1-delete-the-retired-account.md)** (ACCEPTED, 2026-12-27). A1-6 and A1-9: step 6 of the upgrade also deletes `nava-platform`, or the drift check never passes. A1-7: `reconcile-auditors` uses Keycloak's administrator, typed in. The drift check covers only the realm `nava`. How a new installation is rated. Which account ADR-022's delete job uses. New tests CI-A12 to CI-A14, and one more risk.

> **Amended by [ADR-007-A3](ADR-007-A3-operators-create-no-ticket-sign-in.md)** (ACCEPTED, 2026-12-27). `nava-directory` never gets "create an integration client" or "bind an integration account", and A1-8 loses the alert `IntegrationAccountBound`. R1 (AR-TICK-1733-01) closes on each installation once the migration has run there; from then on, the last two sentences of AR-TICK-1479-01's text below, about integration accounts, no longer apply.

> **Amended by [ADR-007-A4](ADR-007-A4-customer-approves-sign-in-addresses.md)** (ACCEPTED, 2026-12-28; not built yet). A1-10: `nava_app` may read its own tenant's `tenant_idp_settings`. The drift check also compares host clients with the registry, and looks for device login and CIBA on every client.

> **Proposed amendment [ADR-016-A2](ADR-016-A2-restores-through-nava-directory.md) (PROPOSED 2027-01-01, not in force).** `nava-directory` also records requests to give a tenant an administrator again. It may write those and their log entries, and nothing else. A1-8 gains the alert `AdminRestoreConfirmed`.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: I1 (customers walled off) and I3 (least rights) get stronger, the others hold ("Invariants", below).

**What changes:** the internal service our staff use to manage customers gives up its master database password and both of its passwords for our sign-in system. A new, smaller program with no web page keeps the one sign-in password still needed, and does only a short list of things with it.
**Why:** someone who broke into the staff service today could read and change every customer's data.
**What you'll see when it's done:** staff work as before. A test takes every password the staff service holds, tries to read a ticket, forge a sign-in and reset a customer's password, and is refused each time. (While a customer has approved support access, the approved tickets stay readable.) A second test hides an account and other things an attacker could leave behind, and a new check, which compares the sign-in system with what we shipped, finds them.

**Codes used below:**
- **Tenant** = one customer. **Operator** = one of our staff. **Keycloak** = our sign-in system. **Realm** = a separate set of accounts in it: `nava` for customers, `nava-operators` for staff. **IdP** = a tenant's own company login. **Organization** = Keycloak's record of a tenant.
- **`nava-onboard`** = the service operators use; **`nava_onboard`** = its narrow database role. **`nava_app`** = the broad database role of **`nava-core`**, the API customers use. **`nava_tenant_list`** = the role that only lists tenants. **`nava-groupsync`** = the job that copies users from Keycloak.
- **`nava-directory`** = the new program; **`nava_directory`** = its database role. **`nava_drift`** = the database role of the drift check. **Drift check** = a command that compares Keycloak with what we shipped and recorded.
- **`nava-onboarding`**, **`nava-platform`** = the two Keycloak accounts `nava-onboard` uses today. **`manage-realm`**, **`manage-users`**, **`manage-identity-providers`**, **`manage-organizations`** = Keycloak admin rights.
- **Registration token** = a credential Keycloak hands out with each new client; it can change that client and never expires. **Host application** = a customer's web page that shows our widget; its **host client** is its entry in Keycloak. **Integration account** = a sign-in for a customer's own software. Both are listed in the table `embedding_client_registry`. A tenant's administrator must **enable** one before it can reach that tenant; that writes a row in `embedding_client`. **Bind** = to give such an account its tenant and groups. **Binding row** = the row in `tenant_identity_binding` that ties a tenant to its organization. **`NAVA_OPERATORS`** = the setting that lists who is an operator. **Resolver** = our code that turns a sign-in token into a tenant and a user.
- **Tenant states:** `provisioning` (being set up), `active`, `suspended`, `abandoned` (setup cancelled). [ADR-022](ADR-022-tenant-offboarding.md) adds states for a tenant that is leaving; its **D17** keeps `nava_onboard` out of those. **Slot** = one of a limited number of fast columns for a field; **promote** and **demote** move a field in and out of one.
- **RLS** = PostgreSQL row-level security. **FGAP** = Keycloak's fine-grained admin permissions. **Support grant** = a tenant's approval for our staff to read tickets ([ADR-029](ADR-029-support-access.md)). **CI-A*n*** = tests (below). **AR-…** = rows in the [accepted risks register](../security/accepted-risks.md). **TICK-1731** = the story that builds this. **TICK-1835** = the separate work on integration accounts that operators register. **Two-person rule** = a tenant's setting that a second administrator must confirm wider access. **Expected-items file** = a reviewed file in the installation's configuration that lists deliberate exceptions for the drift check.

## What a takeover of `nava-onboard` reaches today

| It holds | That opens |
|---|---|
| The `nava_app` password | Every tenant's rows: RLS trusts the tenant id that the connection sets |
| `manage-realm` | A signing key of the attacker's own, and so a valid sign-in for anyone |
| `manage-identity-providers` | A tenant's company login pointed at the attacker's server, and so a sign-in as its users (tested up to the token) |
| `manage-users` | Any customer user's password reset |

**It can also leave things behind that survive a new password:** hidden accounts, registration tokens, and a sign-in token valid for 10 years. All three were shown on Keycloak 26.8.1.

## Decision

| # | Decision |
|---|---|
| **A1-1 · two passwords only** | `nava-onboard` holds the database passwords of `nava_onboard` and `nava_tenant_list`, and nothing else. It refuses to start if `NAVA_DATABASE_URL` or any Keycloak client secret is set. |
| **A1-2 · database** | What used `nava_app` moves to `nava_onboard`, with the grants in "Database" below. Every policy names its own tenant **and** the tenant states it allows. |
| **A1-3 · `manage-realm` goes** | `nava-onboarding` gets `manage-organizations` instead. AR-030 said Keycloak needs `manage-realm` to add an organization member; it doesn't (42 of 42 calls work without it). |
| **A1-4 · `nava-directory`** | A new program runs the existing Keycloak adapter and alone holds the `nava-onboarding` secret. `nava-onboard` calls it over an internal HTTPS API. It has no published port and its own network, `directory`, so of our services only `nava-onboard` can connect to it. The certificate rules of [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md) D2 and D4 apply. |
| **A1-5 · checked on every call** | `nava-directory` verifies the operator's token itself: audience `nava-directory`, the operator role, its own `NAVA_OPERATORS`. It reads the tenant's state from the database and refuses anything outside the list below. It doesn't start if `NAVA_OPERATORS` names the customers' realm. |
| **A1-6 · one account less** | `nava-platform` is retired. `nava-onboarding` does its work. Step 5 of the upgrade disables it and step 6 deletes it ([E1](ADR-016-E1-a1-delete-the-retired-account.md)). |
| **A1-7 · upgrade jobs** | `reconcile-default-acl` and `reconcile-auditors`, which bring older tenants' access rules and auditors group up to date, run as one-shot containers with their own credentials, never the service's. |
| **A1-8 · alerts** | `DirectoryCallRefused` (critical) and `IntegrationAccountBound` (warning) go to the two people of ADR-027 D7. Until its mail alerting is built, they show in Prometheus and reach nobody. |
| **A1-9 · upgrade ends with a check** | Step 6, in this order: new secrets and passwords, `nava-platform` deleted ([E1](ADR-016-E1-a1-delete-the-retired-account.md)), a 5-minute wait, new registration tokens, new realm keys, all sessions ended. Steps 7 and 8: the drift check until it passes, then existing tenants' IdPs are recorded and it runs once more. The wait comes first, or a token from the old secret could still get one signed with the new key. The limit of A1-11 is live before the keys are replaced. Steps, check and takeover runbook: [upgrade-and-takeover-runbook.md](ADR-016/A1/upgrade-and-takeover-runbook.md). |
| **A1-10 · recorded IdP settings** | Setup writes each tenant's IdP settings, without the client secret, to the append-only table `tenant_idp_settings`. Today nothing records them, so nobody could prove a rewrite. |
| **A1-11 · 15-minute token limit** | The resolver refuses, with 401, any token whose `exp - iat` is over **15 minutes**, or that has no `iat`. The realms issue 5-minute tokens. It is a constant in `verify` (`internal/identity/keycloak/keycloak.go`), not a setting, so configuration can't widen it. It covers customer and operator tokens in `nava-core`, `nava-onboard` and `nava-directory`. |

```mermaid
flowchart LR
  O["Operator's browser"] -->|operator token| N["nava-onboard<br/>no Keycloak secret, no nava_app"]
  N -->|"nava_onboard, nava_tenant_list"| P[("PostgreSQL")]
  N -->|"operator token, fixed list of calls"| G["nava-directory<br/>holds the one Keycloak secret"]
  G -->|"nava_directory: read only"| P
  G -->|"admin API, no manage-realm"| K["Keycloak"]
```

## Database

| Purpose | `nava_onboard` gains | Tenant states |
|---|---|---|
| Sign-in | Nothing: operator tokens need no database. A valid customer token gets 403, anything else 401 | |
| First access rules | `acl_versions` read, insert (only version 1, with no publisher). `groups (path)`, `tenant_admin_group (group_id)`. `EXECUTE` on the check functions `acl_*` and `acl2_*` that `nava_app` has | `provisioning` |
| First field indexes | `record_index_fields` insert; `outbox` insert for `field_index.backfill` | `provisioning` |
| Lock while publishing | `entity_definitions`: `UPDATE (updated_at)` | `provisioning` |
| Recording the IdP | `tenant_idp_settings` insert; the policy itself also requires `version = 1` | `provisioning` |
| Promote, demote | `record_index_fields`: `UPDATE (state, slot, updated_at)`; `outbox` insert for `field_index.promote`, `field_index.demote` | `active`, `suspended` |
| Counting administrators | A second read policy on `tenant_admin_group` | `active`, `suspended` |
| Shared reads | `entity_definitions`, `entity_definition_versions`, `record_index_fields`; `outbox (tenant_id, id, dedupe_key)` for the three kinds; `group_members` of the administrators group; `principals (tenant_id, id, kind)`, people only; `tenant_identity_binding (issuer, org_id)`, whose policy exists | `provisioning`, `active`, `suspended` |
| Retry records | New table `operator_idempotency_keys`, select, insert, update and delete. Expired rows are deleted **before** a key is claimed | The same three |

- **`idempotency_keys` is never granted.** The public API keeps answers with ticket fields in it.
- **Slot guard.** The trigger on `record_index_fields` fires on `UPDATE OF slot, state`, and always for `nava_onboard`. That role gets two moves; everything else is `42501`. `nava_app`'s rules don't change.

  | From | To |
  |---|---|
  | `ready`, storage `side`, no slot | `promoting`, with a slot |
  | `ready`, storage `slot` | `demoting`, same slot |

- **`tenant_idp_settings`:** `tenant_id`, `version`, `alias`, `provider_id`, `settings`, `recorded_at`, `recorded_by`, `reference`; key `(tenant_id, version)`. No role may update or delete, except the later delete job of ADR-022. Version 1 is written with the binding, and **also when the binding already exists**, using `ON CONFLICT DO NOTHING`, so a setup half done at the upgrade gets its row.
- **`nava_directory`** (login, read only, 2 connections), own tenant in `provisioning`, `active`, `suspended`, `abandoned`: `tenants (id, state, created_at)`, `tenant_identity_binding (tenant_id, issuer, org_id)`, `tenant_email_domain (tenant_id, domain)`, `embedding_client (tenant_id, client_id)`. Also `embedding_client_registry (client_id, kind, state)`, which holds no tenant data.
- **`nava_drift`** (login, held by no service, not on PgBouncer), own tenant in any state: `tenants (id, state)`, `tenant_identity_binding (tenant_id, org_id)`, `tenant_email_domain (tenant_id, domain)`, and read and insert on `tenant_idp_settings`. The check only reads; the insert is for the separate option `--record-idp`, which a person runs after confirming a tenant's IdP. The same registry columns.
- **Audit:** `acl_versions` gains `nava_onboard` as a writer in `db/audited-tables.yaml`. The two new tables need entries there.
- **Connections:** 245 + 2 (`nava_directory`) + 1 (drift check) = 248. **`max_connections` goes from 250 to 300**, a limit of 297, which also fits a second `nava-core` (280). The memory effect isn't measured.
- No new policy reaches across tenants. No `BYPASSRLS`, no `SECURITY DEFINER`.

## What `nava-directory` accepts

| Call | Tenant state | It checks for itself |
|---|---|---|
| Create or find the organization and IdP | `provisioning` | Domains come from the database. An existing IdP is never edited |
| Delete the organization of an interrupted setup | `provisioning`, `abandoned` | The alias is exactly `t-<tenant id>` |
| Find organizations by email domain | `provisioning` | The tenant owns the domain |
| Ensure the administrators or auditors group | `provisioning` | The path is built from the tenant id |
| Invite the first administrator | `provisioning` | As today |
| Check or run a removal ([ADR-018](ADR-018-abandon-failed-onboarding.md)) | Check `provisioning`, run `abandoned` | Domains and creation time come from the database |
| Create a host or integration client | Any | Fixed settings. Our own and reserved client ids are refused |
| Bind an integration account | `active` | The client is an active integration in the registry, the account belongs to it and to no other tenant, and the groups are the tenant's own. **Once the tenant has an `embedding_client` row for it, enabled or not, no group can be added** |

- **A live tenant's IdP can't be changed this way,** because a tenant never returns to `provisioning`.
- **The binding row isn't trusted.** `nava_onboard` writes it. The organization and IdP are found by the names derived from the tenant id; a mismatch is refused.
- **Registration tokens.** `nava-directory` drops `registrationAccessToken` from Keycloak's answer before replying to `nava-onboard`, and never stores it.
- **Errors:** 401 for the token, 409 `directory_refused`, 503 if Keycloak is down. `nava-onboard` maps them to today's public codes. Every call is safe to repeat.
- **Never offered:** passwords, credentials, roles, keys, or raw Keycloak calls.
- **Audience:** a new scope in the operators' realm, given only to `nava-operator-web` and `nava-operator-cli`.

## Tests

| # | Test |
|---|---|
| **CI-A1** | With every database password in `nava-onboard`'s real configuration: no ticket, comment, history entry or stored API answer can be read or changed, for a tenant without a live support grant. Once ADR-029 is built, also with one: only the approved ticket types, each read in the tenant's log |
| **CI-A2** | `nava-onboard` holds no Keycloak secret and doesn't start with an old setting |
| **CI-A3** | With `nava-directory`'s secret, adding a key or changing a registration policy is 403. The account's five rights are pinned |
| **CI-A4** | Every call above, in every tenant state, with another tenant's group, account, domain or organization, our own client ids, a retired client, and a group added after enabling. A refusal leaves Keycloak unchanged |
| **CI-A5** | Refused: no token, an expired one, a customer's, an operator not on the list, one without the audience. No service on the shared network can connect |
| **CI-A6** | As `nava_onboard`: every forbidden slot move, access rules version 2, other `outbox` kinds, a tenant outside each policy's states, and any second row or change in `tenant_idp_settings` are refused |
| **CI-A7** | Every operator action works as today, also when interrupted and repeated |
| **CI-A8** | An old installation with a half-done setup is upgraded; that setup finishes with its original key and has its `tenant_idp_settings` row |
| **CI-A9** | Both alerts fire in the rule tests |
| **CI-A10** | The drift check finds each planted item, passes on a fresh installation, only reads, and says "not complete" when a read fails or its token expires. **After step 6: a client's old registration token is refused (401), and so is a 10-year token made with the old rights, with the reason `kid`: its key is gone. The reason `lifetime` fails this test, because then the key wasn't replaced** |
| **CI-A11** | A token of 15 minutes passes; 15 minutes and 1 second, or no `iat`, is refused, for customers and operators |

**The test kit must not claim that a password reset is refused with `nava-directory`'s secret.** Keycloak allows it.

**API test scenarios.** No public operation is added or changed in shape.

| Operation | Scenario | Test |
|---|---|---|
| Every operator route | A valid customer token gets 403, also a disabled user's (401 today); any other bad token 401 | CI-A5, CI-A7 |
| Setup, cancel, invite, register a client | `nava-directory` or Keycloak down: 503. The same key repeated: one tenant, one client | CI-A7 |
| Register an integration for a tenant | Groups of another tenant, or a new group after enabling: 409, nothing written in Keycloak | CI-A4 |
| Promote, demote | Same key repeated: one change. A key used before the upgrade: 409 `field_index_busy`, unless the field was changed back | CI-A7, CI-A8 |
| Every `nava-core` route | A token that lasts too long: 401 | CI-A11 |

## Consequences

- **One more program and two more database roles to run.** If `nava-directory` stops, setup, cancel and client registration answer 503. Sign-in, suspension and all customer traffic continue.
- **The upgrade interrupts customers:** one PostgreSQL restart, `nava-core` restarts in steps 4 and 6, and a new sign-in for everyone when the realm keys are replaced. No production installation exists yet.
- **An installation with access tokens longer than 15 minutes** must shorten them first in Keycloak, or nobody can sign in. Step 0 of the upgrade checks this.
- **Registering a host application gains a step:** its redirect addresses go into the installation's expected-items file, or the drift check reports them.
- **Existing tenants' IdP settings must be confirmed with each customer once,** by an operator, in step 8 of the upgrade. Nothing trustworthy records them today.
- **ADR-029's runbook** for a removed operator must also restart `nava-directory`.
- **ADR-022's delete job** removes a tenant from Keycloak too, and `nava-directory` refuses tenants that are leaving. That job uses Keycloak's administrator, typed in ([E1](ADR-016-E1-a1-delete-the-retired-account.md)).

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall, I3 least rights | Stronger. Own-tenant policies with states; `nava_directory` can't write; no service holds `nava_drift` |
| I2 tenant from a verified source | Holds. The tenant id comes with a verified operator token ([ADR-018](ADR-018-abandon-failed-onboarding.md) D11) |
| I4 one write path | Holds. Each change commits with its audit entry; `tenant_idp_settings` is append-only and names who and why |
| I5 one authorization layer, I8 contracts | Hold. The internal API is versioned (`/v1`) |
| I7 safe to repeat | Holds |
| I6 workflows, I9 chains | Not touched |

## Risks and residuals

**The register keeps today's ratings until step 8 of the upgrade, the last run of the drift check, has passed on the installation.** Accepting this ADR lowers nothing. AR-TICK-1479-01 is High today and the owner hasn't accepted it.

**New text for AR-TICK-1479-01** (Medium after step 8, agreed by Security):

> A takeover of `nava-onboard` can't read or write tickets with the passwords it holds, with one exception: **for a tenant with a live support grant, it can open a session and read the approved ticket types until the grant ends; the tenant sees each read in its log.** No operator needs to be signed in for that. For any tenant it can read names, domains, state, entity types, first access rules during setup, administrator ids and the operators' log; suspend, reactivate, change limits and field indexes, and turn off the two-person rule. It can file support requests, which need the tenant's approval, and add false entries to the operators' log. It controls any tenant set up during the takeover. **If an operator signs in during the takeover,** it can copy that session and act as the operator for up to 10 hours, even after the page is closed, unless the session is ended in Keycloak. That includes registering an integration account for a live tenant (alerted: `IntegrationAccountBound`). The account reaches tickets only once the tenant's administrator enables it, and gets no more groups after that.

**New text for AR-030** (Medium after step 8, agreed by Security):

> `nava-directory` alone holds the `nava-onboarding` secret: `manage-organizations`, `manage-identity-providers`, `manage-users`, `create-client`, `view-clients`. No service account holds `manage-realm`, so none can add a signing key (Keycloak's own administrator still can). A takeover of `nava-directory`, or its secret, can still make a false sign-in, by resetting a password or rewriting an IdP, **and can create accounts holding the same rights, which outlive a replaced secret; the drift check detects them.** It has no published port, no web page and no write access to the database. Only `nava-onboard` can reach it, and it accepts only a fixed list of calls with an operator's token. `nava-groupsync` keeps `manage-users`. **Before the first production customer,** the alerts must reach a person.

**AR-TICK-40-01:** the holders become `nava-onboarding`, inside `nava-directory`, and `nava-groupsync`. It stays Medium.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** (AR-TICK-1733-01) | An operator, or a copied session, can register an integration account for a live tenant and keep its secret. Once the tenant enables it, it reads tickets without a support approval. Possible today | Security & Multi-Tenancy Reviewer | TICK-1835 ships |
| **R2** (AR-030) | `nava-directory` itself can forge sign-ins | Security & Multi-Tenancy Reviewer | Keycloak gains rights per IdP, or the program gains another caller |
| **R3** (AR-TICK-40-01) | `nava-groupsync` can reset passwords. Unchanged | Security & Multi-Tenancy Reviewer | First production customer |
| **R4** (AR-TICK-1733-02) | `nava-directory` down: setup, cancel and registration stop | Technical Lead | A second outage in a quarter |
| **R5** (AR-TICK-1733-03) | The drift check runs only in an upgrade or after a suspected takeover, so something planted in between stays unnoticed. A schedule needs a standing credential, chosen then | Solution Architect | **Before** the first production customer goes live |
| **R6** (AR-TICK-1733-04) | The drift check doesn't see changed group memberships, links within one company IdP, or rows in our own database | Security & Multi-Tenancy Reviewer | **Before** the first production customer goes live, or a confirmed takeover |

**Not verified:** how long the drift check takes (about 20,200 calls at 20,000 users); that replacing the other three realm keys ends refresh tokens and emailed links (only the RS256 key was tested, so the upgrade also ends all sessions); a forged sign-in run through `nava-core` as a whole; the closing states of ADR-022, which don't exist yet.

## Rejected options

| Option | Why |
|---|---|
| Keep everything in `nava-onboard` without `manage-realm` | It could still reset passwords and rewrite IdPs. Each alone forges a sign-in, and no Keycloak setting removes both |
| The same, with FGAP | It has no setting for IdPs, and binding an integration account reopens password resets (tested) |
| Keep the rights and raise an alert | The alert comes after the attacker is in |
| Put the calls into `nava-groupsync` (runner-up) | It would gain little in Keycloak, because it can already reset passwords. But a new listener would open the process that writes every tenant's users and groups, and one takeover would reach both |
| Put them into `nava-core` | It reads every tenant's input, and ADR-001 A.4 keeps these secrets out |
| A shared secret instead of the operator's token | A takeover would hold it at all hours |
| New secrets without a check | Planted accounts, registration tokens and long-lived tokens survive them (tested) |
| Replace the realm keys at once, before the 5-minute wait | A token from the old secret still works then, and could get a long-lived one signed with the new key |
| The token limit as a setting | A changed configuration could widen it |

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** security isn't traded away; I1 and I3 get stronger.
