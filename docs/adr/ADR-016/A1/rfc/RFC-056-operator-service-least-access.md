---
type: rfc
id: RFC-056
title: "The operator service no longer holds access to every customer's data"
status: FINAL (rev 1 plus the re-check fixes)
date: 2026-12-27
issue: TICK-1733
story: TICK-1731
becomes: ADR-016-A1 (docs/adr/ADR-016-A1-operator-service-least-access.md)
base: main at f2096884
---

# RFC-056: The operator service no longer holds access to every customer's data

> **Invariants: check incomplete.** The project description defines none. I checked against ADR-001 I1-I9 instead, as ADR-016 and ADR-029 did (§8).

**What changes:** the internal service our staff use to manage customers gives up its master database password and both of its sign-in system passwords. A new, smaller program with no web page keeps the one sign-in password still needed, and does only a short list of things with it.
**Why:** someone who broke into the staff service today could read and change every customer's data.
**What you'll see when it's done:** staff work exactly as before. A test takes every password the staff service holds, tries to read a ticket, add a signing key and reset a customer's password, and is refused each time. A second test plants what an attacker could leave behind, such as a hidden account, and a new check finds it.

**Codes used below**

- **Tenant** = one customer. **Operator** = one of our staff. **IdP** = a tenant's own company login. **Organization** = Keycloak's record of a tenant. **Realm** = a separate set of accounts in Keycloak, our sign-in system: `nava` for customers, `nava-operators` for staff.
- **`nava-onboard`** = the service operators use; **`nava_onboard`** = its narrow database role. **`nava_app`** = the broad database role of `nava-core`, the API customers use. **`nava-directory`** = the new program; **`nava_directory`** = its database role.
- **`nava-onboarding`**, **`nava-platform`** = the two Keycloak accounts whose secrets `nava-onboard` holds today. **`nava-groupsync`** = the job that copies users from Keycloak, with its own account.
- **RLS** = PostgreSQL row-level security. **Own tenant** = a policy that shows only the tenant named in `app.tenant_id`. **`provisioning`** = a tenant still being set up.
- **FGAP** = Keycloak's fine-grained admin permissions. **D*n*** = decisions here. **U*n***, **P*n*** = claims the reviewers tested (§6). **V*n*** = claims still open (§6). **CI-A*n*** = tests (§7). **PG-B*n***, **SEC-B*n***, **TA-B1** = the blocking review items. **Drift check** = a command that compares Keycloak with what we shipped and recorded (§9). **R*n*** = residual risks (§11). **AR-…** = rows in `docs/security/accepted-risks.md`.

## Response — round 1 (rev 1)

| Item | Answer | What changed |
|---|---|---|
| **PG-B1** slot guard misses state changes | **Accepted** | The guard fires on `slot` **or** `state`, and on every such update by `nava_onboard`. That role gets exactly two moves (§4, trap 2). Three cases added to CI-A6 |
| **PG-B2** state limit from ADR-022 D17 | **Accepted** | Every new `nava_onboard` policy names the tenant states it allows, never wider than D17 (§4, state table). CI-A6 tests a tenant that is leaving |
| **SEC-B1** support sessions | **Accepted** | New sentence in the AR-TICK-1479-01 text (§11). CI-A1 claims "no tickets" only for tenants without a live support grant, and tests what happens with one |
| **SEC-B2** groups added after the tenant enabled the client | **Accepted** | `nava_directory` reads `embedding_client (tenant_id, client_id)`. Once a row exists, enabled or disabled, bind only confirms groups the account already has (§5). Added to CI-A4 |
| **TA-B1** new secrets don't remove what was planted | **Accepted, and widened** | A drift check is required after step 6 and in the takeover runbook (§9). It also looks for planted passwords, rights given through groups or combined roles, and unregistered clients, which the proposed list didn't name |

**CTO rulings.** (1) `nava-directory` stays, and option D has the new reason (§10). (2) The pass that counts is the one after the new secrets (now steps 7 and 8). The scheduled run is residual R5, whose trigger the final ruling moved to before the first production customer. (3) The credential and the comparison source are settled in §9. **Setup records no IdP address today**: `tenant_identity_binding` and the platform log hold only our own issuer, the organization id and the alias. A new table records them.

**Non-blocking items: all accepted, two with a change.**

| Item | Where |
|---|---|
| Operator token must name `nava-directory` as audience (TA) | D5, §5, CI-A5 |
| Name the migration that takes `UPDATE (slot)` from `nava_app` (TA) | §9 step 9 |
| Move the `internal/identitystack` account tests with the realm change (TA) | §7 |
| **Changed:** the drift check as a `realm-upgrade` option (TA) | It is a command of the `nava-directory` program instead, because it also reads our database and must share the adapter's constants (§9) |
| **Changed:** a scheduled drift check (TA) | Deferred by the CTO's ruling: R5 |
| Drop `idp_aliases` (PG) | §4 |
| Raise `max_connections` (PG) | 250 → **300**, §4 |
| Role before policies, stop the old service first, `INSERT`-only limit, one migration per busy table, catalogue pins, delete expired keys first (PG) | §4, §9 |
| N1 don't trust the binding row; N2 move the remaining checks (Security) | §5 |
| N3 a stolen session lasts up to 10 hours; N4 R1; N5 AR-TICK-40-01 (Security) | §11, takeover runbook in §9 |
| Only `nava-onboard` can reach `nava-directory`; ratings stay until the upgrade is done (Security) | §5, §11 |
| Integration account in the administrators group (Security) | Own issue: TICK-1835 |

## Fixes after the re-check

| Source | Fix | Where |
|---|---|---|
| Technical Architect | Registration access tokens: dropped by `nava-directory`, replaced in the upgrade and in the runbook, tested | §5, §9 step 6, runbook step 3, CI-A10 |
| Technical Architect | V1 list, V2 wording, V3 count, token renewal for the check | §6, §9, CI-A10 |
| Security | Texts 1 to 4, and the 10-year token | §9, runbook step 6, §11, CI-A10 |
| Postgres | Slot-guard wording, `version = 1` in the policy, a settings row for half-done setups | §4, CI-A8 |
| CTO ruling 1 | The realm keys are replaced last in step 6 | §9 |
| CTO ruling 2 | The check compares token and session lifetimes. A changed one, or a planted client, means new keys and another run | §9 |
| CTO ruling 3 | The resolver refuses a token made to last more than 15 minutes | D11, CI-A11 |
| Solution Architect, new | Step 6 also replaces the passwords of `nava_onboard` and `nava_tenant_list`. The old service held them too, and `nava_onboard` can write the client registry the check relies on | §9 step 6 |
| Solution Architect, new | The takeover runbook always replaces the realm keys. Whoever holds the directory secret can register a client with a long token lifetime, take a token and delete the client again | Runbook step 3 |
| CTO check of PR #1504 | The 5-minute wait moves to right after the secrets; the 15-minute limit goes live in step 4; `logout-all` joins step 6; CI-A10 proves that the key is gone | §9, CI-A10 |
| Solution Architect, from that check | Recording existing tenants' IdPs only after step 7 has passed would block step 7 itself, which reports a missing record. So step 7 lists them apart, and the new step 8 records them and runs the check again | §9 |

## 1. Summary

- **Database: drop `nava_app` from `nava-onboard`.** Six of the seven uses move to `nava_onboard` with own-tenant grants. Sign-in needs no database at all. No role gains a way to read tickets.
- **`manage-realm`: remove it.** AR-030 says Keycloak 26.8.1 needs it to add an organization member. That is wrong: `manage-organizations` is enough, tested on 26.8.1 (U1).
- **That isn't enough by itself.** Two other rights also make a false sign-in: `manage-users` (reset a password) and `manage-identity-providers` (point a tenant's company login at the attacker's server). Keycloak can't limit the second to one tenant.
- **So the Keycloak calls leave the service.** `nava-directory` holds the only secret. It checks the operator's own token and the tenant's state before each call. `nava-platform` is retired.
- **New secrets alone don't end an earlier takeover.** It could have left accounts, keys or passwords behind. The upgrade therefore ends with a drift check.
- **Main cost:** one more program to run, one PostgreSQL restart during the upgrade. If it stops, tenant setup, cancel and host-application registration return 503; everything else works.
- **What stays possible:** while an operator is signed in, a takeover can do what that operator can. That includes registering an integration account for a live tenant, which reaches its tickets once the tenant enables it (R1). We alert on it.

## 2. What a takeover reaches today

| Held by `nava-onboard` | What it opens |
|---|---|
| `nava_app` password | Every tenant's rows. RLS trusts the tenant id that the connection sets |
| `nava-onboarding`: `manage-realm` | Add a signing key, then sign valid tokens for any tenant |
| `nava-onboarding`: `manage-identity-providers` | Rewrite a live tenant's IdP addresses and keys, then sign in as its users |
| `nava-onboarding` and `nava-platform`: `manage-users` | Reset a user's password; move users between a tenant's groups |

**The third row is new.** Neither AR-030 nor the story names it. The Technical Architect ran it on 26.8.1: Keycloak issued a token with the victim's user id, organization and IdP alias (U6). `Resolve` in `internal/identity/keycloak/keycloak.go` would accept it. That last part is read from code.

**A takeover can also leave things behind.** An account made with today's secret still reset passwords after that secret was replaced (TA-B1, tested).

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1** | `nava-onboard` holds two database passwords: `nava_onboard` and `nava_tenant_list`. It **refuses to start** if `NAVA_DATABASE_URL` or any Keycloak client secret is set | A leftover setting quietly keeping the old access |
| **D2** | Grants and policies as in §4. All are own-tenant; writes are also limited by tenant state | Reading tickets, or changing a live tenant's access rules |
| **D3** | `nava-onboarding` swaps `manage-realm` for `manage-organizations` | Signing keys, sign-in flows and registration policies being changed |
| **D4** | New program `nava-directory` runs the existing Keycloak adapter. `nava-onboard` calls it over an internal API (§5) | A takeover of `nava-onboard` using Keycloak rights directly |
| **D5** | `nava-directory` requires the operator's access token on every call and verifies it itself: audience `nava-directory`, the operator role, and its own `NAVA_OPERATORS`. It then reads the tenant's state from the database and refuses anything outside §5's table | Use without a signed-in operator; changing a live tenant's organization or IdP |
| **D6** | `nava-platform` is retired. Its calls run as `nava-onboarding`, inside `nava-directory` | A second secret that can reset passwords |
| **D7** | The upgrade jobs `reconcile-default-acl` and `reconcile-auditors` run as one-shot containers with their own credentials, never with the service's | The broad password returning "for the upgrade" |
| **D8** | `nava-directory` counts what it does and what it refuses, with two alerts (§5) | A takeover using an operator's session unnoticed |
| **D9** | Upgrade in the order of §9: new secrets, a 5-minute wait, new registration tokens and realm keys, then a clean drift check | Old passwords, and anything planted with them, staying valid |
| **D10** | Setup records each tenant's IdP settings in the append-only table `tenant_idp_settings` | A rewritten IdP that nobody can prove was rewritten |
| **D11** | The resolver refuses any token whose `exp - iat` is over **15 minutes**, or that has no `iat` | A token made to last for years, which no later check in Keycloak can see |

**D11 in detail.** One constant in `verify` (`internal/identity/keycloak/keycloak.go`), so it covers customer and operator tokens in `nava-core`, `nava-onboard` and `nava-directory`. The realms issue tokens for 5 minutes; 15 is three times that. It is a constant and not a setting, so that a changed configuration can't widen it. An installation that raised its token lifetime above 15 minutes must lower it before the upgrade, or nobody can sign in. The refusal is 401 with the reason `lifetime`.

```mermaid
flowchart LR
  O["Operator's browser"] -->|operator token| N["nava-onboard<br/>no Keycloak secret, no nava_app"]
  N -->|"nava_onboard, nava_tenant_list"| P[("PostgreSQL")]
  N -->|"operator token, fixed list of calls"| G["nava-directory<br/>holds the one Keycloak secret"]
  G -->|"nava_directory: read state, binding, domains"| P
  G -->|"admin API, no manage-realm"| K["Keycloak"]
```

## 4. Database (item 1; Postgres & Data Modeling Specialist)

| Use today | Serves it now | Exact change |
|---|---|---|
| Sign-in lookup | **Nothing** | Operator tokens never needed the database (`ResolveOperator`). It was used only to choose 403 over 401 for a tenant's token. New rule: a token validly signed for the customers' realm gets 403, anything else 401. **Visible change:** a disabled user's token now gets 403 instead of 401 |
| Tenant's organization (`NewRegistry`) | `nava_onboard` | `tenant_identity_binding`: add `SELECT (issuer, org_id)`. Policy `binding_onboard_select` exists |
| *(new)* Recording the IdP | `nava_onboard`, only while `provisioning` | `tenant_idp_settings`: `INSERT` of version 1, in the transaction that writes the binding. **Also written when the binding already exists,** with `ON CONFLICT DO NOTHING`, so a setup that was half done at the upgrade gets its row. No read, change or delete |
| Default access rules (`ACLStore`) | `nava_onboard`, only while `provisioning` | `acl_versions`: `SELECT`, `INSERT` by column. Insert policy also requires `version = 1`, `published_by IS NULL`, `change_request_id IS NULL`. `groups`: add `SELECT (path)`. `tenant_admin_group`: add `SELECT (group_id)`. `EXECUTE` on the `acl2_*` and `acl_*` check functions that `nava_app` has |
| First field indexes (`IndexStore`) | `nava_onboard`; writes only while `provisioning` | `record_index_fields`: `SELECT`, and `INSERT` on the same eight columns as `nava_app`. `outbox`: insert policy for `kind = 'field_index.backfill'` |
| Promote and demote | `nava_onboard`, tenant `active` or `suspended` | `record_index_fields`: `UPDATE (state, slot, updated_at)`. `outbox`: insert policy for `field_index.promote` and `field_index.demote`. New table for retries, below |
| Counting administrators | `nava_onboard` | `tenant_admin_group`: a second select policy for live tenants (today's shows it only while `provisioning`). `group_members`: `SELECT (tenant_id, group_id, principal_id)`, rows of the admin group only. `principals`: `SELECT (tenant_id, id, kind)`, `kind = 'user'` only. No names or emails |
| Health check | `nava_onboard` | Ping that pool |

**Shared by the rows above:** `entity_definitions` and `entity_definition_versions` get `SELECT`. `outbox` gets `SELECT (tenant_id, id, dedupe_key)`, limited to the three `field_index` kinds; never the payload.

**Tenant states in each new policy (PG-B2).** "Own tenant" alone is never enough. Each policy also tests the state of the tenant's row:

| Policy | States allowed |
|---|---|
| `SELECT` on `entity_definitions`, `entity_definition_versions`, `record_index_fields`, `outbox` (three kinds), `group_members`, `principals` | `provisioning`, `active`, `suspended` (D17's clause) |
| All four on `operator_idempotency_keys` | The same |
| `acl_versions` read and insert; `record_index_fields` insert; `outbox` insert of `backfill`; the `FOR UPDATE` right; `tenant_idp_settings` insert, whose policy itself also requires `version = 1` | `provisioning` |
| `record_index_fields` update; `outbox` insert of `promote`, `demote`; the second `tenant_admin_group` select | `active`, `suspended` |

A tenant that is being exported or deleted is in none of them.

**`nava_directory`:** login, member of nothing, no writes, PgBouncer pool of 2. Own tenant, in the states `provisioning`, `active`, `suspended` and `abandoned` (a cancelled setup must still be cleaned up):

- `SELECT` on `tenants (id, state, created_at)`, `tenant_identity_binding (tenant_id, issuer, org_id)`, `tenant_email_domain (tenant_id, domain)` and `embedding_client (tenant_id, client_id)`. `idp_aliases` is not granted, because `nava_onboard` writes it. The alias is always derived with `TenantIdPAlias(tenant id)`.
- `SELECT` on `embedding_client_registry (client_id, kind, state)`, a platform table without tenant data.

**`nava_drift`:** used only by the one-shot drift check, never by a service. Login, not on PgBouncer, like `nava_erasure`. Own tenant: `SELECT` on `tenants (id, state)`, `tenant_identity_binding (tenant_id, org_id)`, `tenant_email_domain (tenant_id, domain)` and `tenant_idp_settings`, and `INSERT` on the last. `SELECT` on the registry columns above. Its policies don't limit the tenant's state, because a tenant that is closing still has an IdP. It reads no tickets, users or access rules. It gets the list of tenants through the existing role `nava_tenant_list`.

**`tenant_idp_settings`:** `tenant_id`, `version`, `alias`, `provider_id`, `settings` (JSON), `recorded_at`, `recorded_by`, `reference`. Key `(tenant_id, version)`, forced RLS, no role may update. `settings` holds every value setup sent except `clientSecret`. In `db/tenant-tables.yaml`: `export: rows`, `delete: rows`.

**Connections.** Today 245 of 247. `nava_directory` adds 2 and the one-shot drift check 1: **248**. So `max_connections` goes from 250 to **300**, a limit of 297. That also leaves room for a second `nava-core` replica (+32 = 280). `compose.yaml`, `compose.ci.yaml`, `docs/budgets.md` and `connbudget_test.go` change together. PostgreSQL must restart for this. I haven't measured the memory effect.

**No new cross-tenant policy, no `BYPASSRLS`, no `SECURITY DEFINER`.**

Four traps found in the code:

1. **`idempotency_keys` must not be granted.** Promote stores its retry record there, and so does the public API, whose stored answers can contain ticket fields. New tenant table `operator_idempotency_keys`, same columns, forced RLS, only `nava_onboard`. Each use deletes its own tenant's expired rows **before** it claims a key, or an expired key would replay its old answer. `nava_purge` needs no new cross-tenant policy.
2. **The slot guard names only `nava_app`, and fires only when `slot` changes (PG-B1).** Extended to `nava_onboard` as it stands, it would let that role mark a half-built index ready. The trigger becomes `BEFORE UPDATE OF slot, state`, and also runs whenever `current_user = 'nava_onboard'`. For `nava_onboard` only two moves pass, everything else is `42501`:

   | From | To |
   |---|---|
   | `ready`, storage `side`, no slot | `promoting`, with a slot |
   | `ready`, storage `slot` | `demoting`, same slot |

   "Storage `slot`" and not "with a slot": during a demotion's clean-up a field is briefly `ready` on `side` and still holds its slot. Moving it back then would leave it stuck.

   `nava_app`'s rules stay exactly as they are, because publishing also changes `state`.
3. **`FOR UPDATE` needs an update right.** Publishing locks the `entity_definitions` row. `nava_onboard` gets `UPDATE (updated_at)` with a `provisioning`-only policy, so the shared publish code doesn't fork. On an active tenant the lock finds no row.
4. **Audit.** The generated `audit_log_onboard_*` policies already cover writes while `provisioning`, and `audit_log_limits_onboard_*` cover promote, whose entries use the subject `tenant_limits`. `acl_versions` in `db/audited-tables.yaml` gains `nava_onboard` as a writer. This amends ADR-010-A1 A1-3, which made `nava_app` the only role that publishes access rules. `operator_idempotency_keys` and `tenant_idp_settings` also need entries there.

**Migrations.** `CREATE POLICY` briefly blocks its table. Busy tables such as `outbox` and `principals` get one migration each, with the usual 5 s `lock_timeout`. New policies are pinned in `internal/db/catalog`. No new index is needed: counting administrators took 4.5 ms with about 20,000 users in one tenant.

**Fit with ADR-029:** its rights on `support_grant` and `support_session` are separate tables and subjects, so nothing here overlaps. With `nava_app` gone, ADR-029 D10 also holds against a takeover of `nava-onboard`, not only against its bugs.

## 5. Keycloak (items 2 and 3)

### Why `manage-realm` can go

Read in the source at tag `26.8.1`, then confirmed by test (U1, U2):

| Call | Right checked | File |
|---|---|---|
| Create, change, delete an organization | `MANAGE_ORGANIZATIONS` **or** `MANAGE_REALM` | `OrganizationPermissions.canManage` |
| Add an organization member | The same, plus manage on that user | `OrganizationMemberResource.addMember` |
| Link an IdP to an organization | The same, plus `MANAGE_IDENTITY_PROVIDERS` | `OrganizationIdentityProvidersResource` |
| Add a key provider or change a registration policy | `MANAGE_REALM` only | `ComponentResource` |

### Why narrowing the rights in place isn't enough

- **IdPs:** FGAP covers clients, groups, roles, users and organizations (`AdminPermissionsSchema`). It has no IdP type, so `manage-identity-providers` always means every tenant's IdP.
- **Users:** FGAP can grant group changes without password resets. But adding an integration account to an organization needs *manage* on that user, and the password check falls back to *manage*. Limiting it to a group doesn't help, because the same account can put any user into that group (tested, U7).

### What `nava-directory` accepts

HTTPS with JSON, no published port. Each call carries the operator's token. Paths start `/v1`.

**Network.** A new internal network, `directory`, joins `nava-onboard`, `nava-directory`, PgBouncer, Keycloak and the telemetry collector. `nava-directory` isn't on `internal`, where every other service runs, so none of them can open a connection to it.

| Call | Allowed when | Checked by `nava-directory` itself |
|---|---|---|
| Create or find the tenant's organization and IdP | `provisioning` | Domains come from the database, not the request. An IdP that exists is never edited. Today's IdP address rules apply |
| Delete the organization of an interrupted setup | `provisioning`, `abandoned` | Alias is exactly `t-<tenant id>` |
| Look up organizations by email domain | `provisioning` | The tenant owns the domain |
| Ensure the admins or auditors group | `provisioning` | Path built from the tenant id |
| Invite the first administrator | `provisioning` | Same rules as today. For an unknown email it answers `record_invite`, and `nava-onboard` writes `pending_invite` |
| Check or run a removal (ADR-018) | Check: `provisioning`. Run: `abandoned` | Domains and creation time come from the database |
| Create a host or integration client | Any operator | Today's fixed client settings. Refuses our own client ids and the reserved portal id |
| Bind an integration account | Tenant `active` | Registry row has `kind = integration` and `state = active`; the account belongs to that client; no other tenant's membership; groups under `/t/<tenant id>/`. **If the tenant has an `embedding_client` row for the client, no group is added:** the call succeeds only if the account already has every group asked for, else 409 |

A tenant never returns to `provisioning` (trigger of ADR-016 D3), so a live tenant's IdP and organization can't be changed through this API.

- **The binding row is not trusted (N1).** `nava_onboard` writes it, so a takeover could point its own new tenant at another tenant's organization. `nava-directory` finds the organization by the alias `t-<tenant id>` and the IdP by its derived alias. If a binding row exists and names another organization or issuer, it answers 409.
- **Bind and enable at the same moment.** If the tenant enables the client between the check and the group change, the result is the same as a bind just before enabling. The tenant isn't shown the groups in either case; TICK-1835 fixes that.
- **A bind interrupted, then enabled by the tenant,** can't be completed. The operator registers a new client id.
- **Audience.** The operators' realm gains the client `nava-directory` (no sign-in of its own) and a scope that adds this audience. Only `nava-operator-web` and `nava-operator-cli` get the scope, never the realm's defaults. A token issued to any other client there is refused.
- **Start.** It refuses to start if `NAVA_OPERATORS` names the customers' issuer, as `nava-onboard` does today.

- **Registration tokens.** `nava-directory` drops `registrationAccessToken` from Keycloak's answer before replying to `nava-onboard`, and never stores it.
- **Not in the API:** password, credential, role, key and raw Keycloak calls. They stay absent from the port.
- **Errors:** no or bad token 401; wrong state or ownership 409 `directory_refused`; Keycloak down 503. `nava-onboard` maps these to today's public codes. No public operation changes.
- **Retries:** every call is already safe to repeat in the adapter. Setup resumes with the same request key, as today.
- **TLS:** the certificate and refusal rules of ADR-027 D2 and D4 apply. The operator's token travels on this hop.
- **Code:** `keycloak.Directory` moves behind the new listener. `nava-onboard` gets a client that implements the interfaces it already uses (`onboard.Directory`, `OrgFinder`, `TenantRemover`, `identity.HostClientAdmin`, `identity.IntegrationClientAdmin`). `BindServiceAccount` gains the tenant id and client id, so that `nava-directory` can look up the account, organization and groups itself. The Keycloak adapter stays the only code that talks to Keycloak (ADR-001 A.4).
- **ADR-029:** the name and email it adds to operator tokens are ignored here. Its runbook for removing an operator must also restart `nava-directory`, which reads `NAVA_OPERATORS` at start.

### Alerts (D8)

| Alert | Fires when | Severity |
|---|---|---|
| `DirectoryCallRefused` | Any 409 `directory_refused`. In normal use only the interrupted bind above causes one; otherwise it means a bug or a takeover | Critical |
| `IntegrationAccountBound` | An integration account is bound to a tenant. The log line names tenant, client, groups and operator | Warning |

They go to the two people of ADR-027 D7. Expected delay: 15 s scrape, rule evaluation, then about 2 minutes for email (ADR-027's estimate). **Until ADR-027's Alertmanager is built, they show in Prometheus and reach nobody.**

## 6. What the reviewers tested

| # | Claim on Keycloak 26.8.1 | Result |
|---|---|---|
| **U1** | Every adapter call works without `manage-realm` | Holds: 42 of 42 admin routes |
| **U2** | Without it, keys, sign-in flows, registration policies and realm settings are refused | Holds: 403 each |
| **U3** | `nava-onboarding` can make every call of `nava-platform` | Holds |
| **U4** | `manage-organizations` exists in an upgraded realm | Holds, from 26.1.3. The upgrade still refuses if it is missing |
| **U5** | Removing a role works at once | Holds, with a token issued before |
| **U6** | `manage-identity-providers` alone makes a false sign-in | Holds: a working token for another user. Not run through `nava-core` |
| **U7** | FGAP: managing a group's members allows password resets | Holds, so option B fails |
| **U8** | A replaced secret ends at once, its tokens within 5 minutes | Holds: 300 s. Disabling an account ends its tokens at once |
| **U9** | `manage-users` can't give admin roles | **Holds in part.** It can't give a role it lacks. It **can** give the roles it has, to any account |

| # | Claim on PostgreSQL 16.10 | Result |
|---|---|---|
| **P1** | `outbox` insert with a kind-limited select policy | Holds. With a hidden conflict the call fails and rolls back |
| **P2** | First access rules need no read of `principals.deleted_at` or `org_units` | Holds |
| **P3** | A pool of 8 is enough | Holds: 40 setups at once, 0 failed. Keycloak was faked and PgBouncer wasn't in the path |

U1 to U9 replayed the adapter's calls over HTTP; the Go code paths are proven by CI-A3, CI-A7 and CI-A8. Scripts and outputs are attached to the reviews.

**Settled in the re-check (26.8.1):**

| # | Question | Result |
|---|---|---|
| **V1** | Does Keycloak return an IdP's settings as sent? | Yes. The accepted-defaults list is: ignore `internalId` and `types`, and compare `clientSecret` with neither side |
| **V2** | Does `logout-all` end every session? | Yes, and the old refresh token is refused. No client is given `offline_access`, so none can hold an offline session. Access tokens already issued still work in `nava-core` for up to 300 s |
| **V3** | How many calls does reading stored credentials take? | One per user, no bulk read: about 20,200 calls at 20,000 users, plus fewer than 100 fixed ones. **Not timed** |
| **V4** | Does a client's registration access token survive a new secret? | Yes, and it never expires. It changed a redirect address and read a client's current secret. An administrator's replacement ends it at once |
| **V5** | Can a token outlive the whole upgrade? | Yes: with today's rights, one valid for 10 years was made, and the resolver accepted it after every other step. Replacing the signing key ended it. Only the RS256 key was tested |

## 7. Tests

| # | Test | Catches |
|---|---|---|
| **CI-A1** | Reads `nava-onboard`'s real configuration. With **every** database password in it, reading or changing a ticket, comment, history entry or stored API answer is refused, for a tenant **without a live support grant**. Once ADR-029 is built, a second case has a live grant: a session can be opened, only the approved ticket types can be read, and each read is in the tenant's log | A new password or a wider grant |
| **CI-A2** | The configuration holds no Keycloak secret, and `nava-onboard` doesn't start when one, or `NAVA_DATABASE_URL`, is set | Old settings left in place |
| **CI-A3** | With `nava-directory`'s own secret: adding a key provider, or changing a registration policy, is 403. `TestOnboardingAccountFloor` pins the five new roles | `manage-realm` coming back |
| **CI-A4** | Each row of §5's table in each tenant state, with another tenant's group, account and domain. Every refusal leaves Keycloak unchanged. Includes: adding the administrators group after the tenant enabled the client (409); a binding row that names another tenant's organization; our own client ids; a `browser` or `retired` registry row | A takeover steering `nava-directory` |
| **CI-A5** | `nava-directory` refuses: no token, an expired one, a customer-realm token, an operator not on its list, an operator token without the `nava-directory` audience. A service on `internal` can't connect to it | Use without an operator |
| **CI-A6** | As `nava_onboard`: access rules version 2, or version 1 on an active tenant, are refused; so are other outbox kinds, and these moves on `record_index_fields`: `backfilling→ready`, `ready→promoting` without a slot, `ready→removing`, demoting a field that was never promoted. Every new policy is tested against a tenant in a state outside its list. `tenant_idp_settings` refuses an insert on an active tenant, and any update | §4's policies being loosened |
| **CI-A7** | Setup, invite, suspend, reactivate, cancel, promote, demote, two-person-off and host-application registration work as today, each also when interrupted and repeated | Regressions |
| **CI-A8** | Upgrade: an old realm and database, with one setup half done, go through §9; that setup finishes with its original key, and has its row in `tenant_idp_settings` | Setup breaking for existing installations |
| **CI-A9** | Both alerts fire in the Prometheus rule tests | Silent misuse |
| **CI-A10** | The drift check finds each planted item of §9's table, one at a time, after the secret was replaced; passes on a fresh installation; sends Keycloak only reads. A failed read, an expired administrator token included, is reported as "not complete", never as drift or a pass. **A client registered with the old secret, then step 6: its old registration token is refused (401). A 10-year token made with the old rights is refused after step 6 with the reason `kid`: its key is gone. The reason `lifetime` fails this test, because then the key wasn't replaced** | A check that passes too easily |
| **CI-A11** | The resolver refuses a token with `exp - iat` of 15 minutes and 1 second, and one without `iat`; it accepts 15 minutes. Same for operator tokens | A long-lived token |

**Existing tests to move in the same task:** `runtimeCreds` and `TestRuntimeAccountHasNoRealmOrIdPReach` in `internal/identitystack` name `nava-platform` and fail once it is retired. `TestPortalPoolSizing` pins 245.

CI-A1 covers acceptance point 2 of TICK-1731, CI-A2 and CI-A3 point 3. All run in CI (point 4). For point 3 the kit shows that `nava-onboard` has no secret to try, then tries the key with `nava-directory`'s.

**The kit must not claim that a password reset is refused with `nava-directory`'s secret.** Keycloak allows it (R2).

**API test scenarios.** No public operation is added. For operator routes, one row changes: any validly signed customer-realm token gets 403. The internal API is covered by CI-A4 and CI-A5.

## 8. Invariants (ADR-001 I1-I9)

| Invariant | Effect |
|---|---|
| I1 tenant wall, I3 least privilege | Strengthened. Two new roles: `nava_directory` can't write, `nava_drift` is held by no service. All new policies are own-tenant and name the tenant states |
| I2 tenant only from a verified source | Holds. `nava-directory` takes the tenant id from an operator call after checking the token, which ADR-018 D11 allows |
| I4 one write path | Holds. Each change commits with its audit entry. `tenant_idp_settings` is append-only: version 1 is covered by the setup entry, later versions carry who and why |
| I5 one authorization layer, I8 contracts are the boundary | Hold. The internal API is a versioned contract (`/v1`) |
| I7 safe to repeat | Holds. Old promote keys aren't copied; a promote repeated across the upgrade gets 409 `field_index_busy`, unless someone changed the field back in between |
| I6 workflows, I9 chains | Not touched |

## 9. Upgrade (item 5)

Existing realms don't change on import, so `tools/realm-upgrade` gains the options named below. The options of steps 2 and 5 are safe to repeat. Repeating those of step 6 is safe too, but everyone has to sign in again.

| Step | What | If you stop here |
|---|---|---|
| 0 | Check that no access-token lifetime is above 15 minutes, in either realm or on a single client | Nothing changed |
| 1 | Set `max_connections` to 300 and restart PostgreSQL. Create the roles `nava_directory` and `nava_drift` and the PgBouncer entry, **then** run the migrations, because a policy can't name a missing role. This only adds rights | The old release works |
| 2 | `realm-upgrade --directory-account`: **add** `manage-organizations`, and the `nava-directory` audience in the operators' realm. Refuses if the role is missing | The old release works |
| 3 | Start `nava-directory` | Nothing calls it yet |
| 4 | Deploy the new release. **Stop** the old `nava-onboard`, then start the new one without the three old settings: two at once could fill the 8 database connections and leave every setup waiting. Restart `nava-core` on the new release. **From here the 15-minute token limit is live** in all three services that check tokens (`nava-directory` has it from step 3). It must be live before the realm keys are replaced in step 6 | Interrupted setups resume with their original key |
| 5 | `realm-upgrade --retire-manage-realm`: remove `manage-realm`, disable `nava-platform`. Both work at once. Refuses unless step 2 is done | Rolling back to the old release now needs both restored first |
| 6 | Replace everything the old service held or could have made, in the order of "Step 6 in detail" below | **Until step 8 has passed, the installation counts as not upgraded** |
| 7 | **Run the drift check until it passes.** Tenants whose IdP isn't recorded yet are listed as "not recorded"; at this step alone they don't count as findings | An earlier takeover may still have a way in |
| 8 | Record the IdP of each tenant that existed before the upgrade, then **run the check once more, with no exception.** This pass ends the upgrade. With no such tenant, step 7 is already that pass | A rewritten IdP may still be in place |
| 9 | Next release: migration `record_index_fields_slot_revoke` takes `UPDATE (slot)` from `nava_app` | `nava_app` keeps a right it no longer uses |

An earlier run of the check, after step 5, is useful for finding problems but doesn't count.

### Step 6 in detail

The order matters. An access token made with the old secret works for up to 5 more minutes. In that time its holder could register a client with a long token lifetime, get a token signed with a **new** key, and delete the client again. The check would find nothing. So the wait comes first, and the keys after it.

1. **Secret and passwords.** Replace the `nava-onboarding` secret and the passwords of `nava_app`, `nava_onboard` and `nava_tenant_list`, because the old service held all four. Restart `nava-directory`, `nava-onboard` and `nava-core` with the new values.
2. **Wait 5 minutes,** until every token made with the old secret has expired.
3. **Registration tokens.** Replace the registration access token of every client: `POST /clients/{id}/registration-access-token` as Keycloak's administrator, then discard the answer. A token from an earlier registration otherwise keeps changing its client after every secret is replaced.
4. **Realm keys.** Replace all four generated keys of the realm `nava` and delete the old ones. Then restart `nava-core` and every other service that checks `nava` tokens, because they cache the old key. Everyone signs in again. A token signed before this step stops working, whatever its lifetime.
5. **End all sessions:** `POST /admin/realms/nava/logout-all`. A test showed that this ends them. That replacing the other three keys does so too is not tested.

Today two services check `nava` tokens: `nava-core` and `nava-onboard`. `realm-upgrade` does parts 3 to 5 as `--replace-registration-tokens`, `--replace-realm-keys` and `--end-sessions`.

**If the check finds a changed lifetime, or a planted client, account, password or IdP:** clean up, repeat parts 3 to 5, then rerun the check. Whoever used it may have made tokens or sessions with the new keys.

### What it interrupts

- The PostgreSQL restart in step 1 interrupts all customers for its duration. Do it in a maintenance window.
- Setup is unavailable only while `nava-onboard` restarts (steps 4 and 6) and while `nava-directory` restarts in step 6. Operators see 503 and repeat the request.
- **Steps 4 and 6 also touch customers:** `nava-core` restarts, and in step 6 everyone signs in again. No production installation exists yet, so today this affects development only.
- The realm files in `deploy/keycloak` and `deploy/compose/keycloak/import` get the final state, for new installations.

### The drift check (steps 7 and 8)

`nava-directory check-drift` is a one-shot command in its own container. It **only reads** Keycloak and never repairs. It prints each finding and exits 1. If the only thing missing is IdP records, it lists those tenants and exits 3. If any read fails it says "not complete" and exits 2, never a pass.

**Credentials: Keycloak's administrator, typed in by the person who runs it.** That is the same password `tools/realm-upgrade` already uses.

- It lives in Keycloak's `master` realm, where neither service account can reach it. A checking account inside `nava` could itself have been changed by the takeover.
- No running service gets a new right, and no new standing secret exists.
- The administrator's token lasts 60 s and the check can take much longer. The command renews it with the refresh token of its sign-in.
- For the database it uses `nava_drift` and `nava_tenant_list` (§4). Both passwords stay on the operator host, not in the `nava-directory` service.

| Compared in Keycloak | With | A finding is |
|---|---|---|
| Holders of every admin role, **directly, through a group, or through another role** | The realm file | Any other holder |
| Signing-key providers | Keycloak's four generated defaults (`rsa-generated`, `rsa-enc-generated`, `hmac-generated`, `aes-generated`), one of each | Any other type or number. An installation with its own keys lists them in the expected-items file below |
| Sign-in flows, realm settings, registration policies, required actions, client scopes, user profile | The realm file | Any difference |
| **Token and session lifetimes of the realm:** every `*Lifespan` and `*Timeout` setting for tokens, sessions, offline sessions and codes | The realm file; those it doesn't name, with a fresh import's values | Any difference |
| **Lifetimes set on a single client:** `access.token.lifespan` and the four `client.*session*` attributes | Not set, unless the realm file sets them | Any |
| Clients | The realm file and `embedding_client_registry` | One in neither; one whose settings differ from what the adapter creates, the password grant included; **a host client's redirect address that isn't in the expected-items file**; one with claim mappers of its own; any initial access token. `nava_onboard` can write the registry, so a listed client still has to pass the settings and admin-role checks |
| Each tenant's IdP: settings, on/off, first sign-in flow, its one mapper, its organization | The newest row in `tenant_idp_settings`, and the adapter's fixed values | Any difference, or a live tenant with no row. Ignored: `internalId`, `types` and `clientSecret` |
| IdPs and organizations | `tenants` | One that belongs to no tenant, or to an abandoned one |
| Stored passwords and one-time codes of users in `nava` | None expected. Setup creates none; people sign in through their company | Any, unless listed |

**Expected-items file:** a reviewed file in the installation's configuration for deliberate exceptions, such as local test users, and for the redirect addresses of each host application. The shipped file is empty, so an operator who registers a host application also adds its addresses there.

**What each tenant's IdP is compared with:**

- **New tenants:** setup writes the settings (D10). `nava_onboard` can write that row only while the tenant is `provisioning`, and nobody can change it. A later takeover therefore can't adjust the record to match a rewritten IdP. The platform log was not usable for this: `nava_onboard` can add false entries to it for live tenants.
- **Tenants that exist before the upgrade:** nothing trustworthy exists to compare with, so a person confirms the settings once. The command prints the settings with a fingerprint. `--record-idp` requires that fingerprint, reads the IdP again, and refuses if it differs. The first record is made only after step 7 has passed. The customer reads the client ID, issuer, addresses and certificates **from their own login system**, through a contact we already had, not one taken from the platform. The operator compares them with ours. The same applies when a customer changes its IdP later.
- **The command:** `check-drift --record-idp <tenant> --fingerprint <value> --reference <ticket>`. It never stores anything without being asked. No production installation exists, so today this affects development only.
- **The client secret isn't compared.** Keycloak hides it. Changing only that breaks the tenant's sign-in; it can't forge one.

**What it can't see:** a real user moved into another group, or linked to another person's account at the same company IdP; and rows changed in our own database with the old passwords (R6).

### Takeover runbook

For a suspected takeover of `nava-onboard` or `nava-directory`:

1. Stop both. Setup, cancel and registration stop; customers are not affected.
2. End all operator sessions in `nava-operators`. A copied session otherwise renews for up to 10 hours.
3. Replace the secrets and database passwords the process held. **Wait 5 minutes.** Then do parts 3 to 5 of the upgrade's step 6: replace the registration access token of every client, replace the realm keys, end all sessions.
4. Run the drift check, remove each finding by hand, and repeat until it passes. If a finding was a changed lifetime, or a planted client, account, password or IdP, repeat parts 3 to 5 first.
5. End all customer sessions in `nava` once more, because one started with a planted password or a rewritten IdP can also last 10 hours. `POST /admin/realms/nava/logout-all` does it; access tokens already issued work for up to 5 more minutes.
6. Ask each tenant's administrator to confirm the members of its administrators group, its integration accounts and any support session in its log. For every tenant set up, or whose IdP was recorded, during the suspected period, confirm the IdP settings with the customer again. That record may be the attacker's own.
7. Start both again.

A normal upgrade doesn't need this runbook, unless its drift check finds something.

## 10. Options considered

| Option | Why not |
|---|---|
| **A. Swap the role, keep everything in `nava-onboard`** | Closes signing keys only. The same process could still reset passwords and rewrite IdPs, and each alone forges a sign-in (U6, U9). No Keycloak setting removes both |
| **B. A, plus FGAP** | No IdP type, and the integration call reopens password resets (§5). A test also forbids FGAP today, because it opens another way to delegate rights |
| **C. Keep the rights, detect and alert** | Unnecessary for `manage-realm`, which can be removed. For IdPs and passwords an alert comes after the attacker is in |
| **D. Put the calls into `nava-groupsync`** (runner-up) | No new program, and in Keycloak it would gain little: it can already forge a sign-in with a password reset (R3). The cost is a new way in. A listener and a token check would open the process that writes every tenant's users and groups in our database, so one takeover would reach both |
| **E. Put them into `nava-core`** | It parses every tenant's input. ADR-001 A.4 and its own configuration keep these secrets out |
| **F. `nava-directory` trusts a shared secret instead of the operator's token** | A takeover would hold that secret at all hours |
| **G. A new database role per use** | One process would hold all the passwords, so a takeover reaches the same rows |
| **H. Database functions with their owner's rights** | ADR-001 CI-1 forbids `SECURITY DEFINER` |

ADR-016 rejected "a new service" for the operator pages because it added no isolation. Here the isolation is the reason.

## 11. What is left (item 4)

**The register keeps today's ratings until step 8 has passed on the installation.** Accepting this ADR lowers nothing. AR-TICK-1479-01 is High today and the owner hasn't accepted it.

**New text for AR-TICK-1479-01** (Medium after step 8, agreed by Security with these texts):

> A takeover of `nava-onboard` can't read or write tickets with the passwords it holds, with one exception: **for a tenant with a live support grant, it can open a session and read the approved ticket types until the grant ends; the tenant sees each read in its log.** No operator needs to be signed in for that. For any tenant it can read names, domains, state, entity types, first access rules during setup, administrator ids and the operators' log; suspend, reactivate, change limits and field indexes, and turn off the two-person rule. It can file support requests, which need the tenant's approval, and add false entries to the operators' log. It controls any tenant set up during the takeover. **If an operator signs in during the takeover,** it can copy that session and act as the operator for up to 10 hours, even after the page is closed, unless the session is ended in Keycloak. That includes registering an integration account for a live tenant (alerted: `IntegrationAccountBound`). The account reaches tickets only once the tenant's administrator enables it, and gets no more groups after that.

**New text for AR-030** (Medium after step 8, agreed by Security):

> `nava-directory` alone holds the `nava-onboarding` secret: `manage-organizations`, `manage-identity-providers`, `manage-users`, `create-client`, `view-clients`. No service account holds `manage-realm`, so none can add a signing key (Keycloak's own administrator still can). A takeover of `nava-directory`, or its secret, can still make a false sign-in, by resetting a password or rewriting an IdP, **and can create accounts holding the same rights, which outlive a replaced secret; the drift check detects them.** It has no published port, no web page and no write access to the database. Only `nava-onboard` can reach it, and it accepts only a fixed list of calls with an operator's token. `nava-groupsync` keeps `manage-users`. **Before the first production customer,** the alerts must reach a person.

**AR-TICK-40-01:** the holders become `nava-onboarding` (inside `nava-directory`) and `nava-groupsync`. `nava-platform` is retired. The rating stays Medium.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | An operator, or a copied session, can register an integration account for a live tenant and keep its secret. It reads tickets once the tenant enables it, without a support approval | Security & Multi-Tenancy Reviewer | TICK-1835 ships |
| **R2** | `nava-directory` itself can make false sign-ins | Security & Multi-Tenancy Reviewer | Keycloak gains per-IdP rights, or the program gains another caller |
| **R3** | `nava-groupsync` can reset passwords (AR-TICK-40-01). Unchanged | Security & Multi-Tenancy Reviewer | First production customer |
| **R4** | `nava-directory` down: setup, cancel and registration stop. Sign-in, suspend and all customer traffic continue | Technical Lead | A second outage in a quarter |
| **R5** | The drift check runs only in an upgrade or after a suspected takeover. Something planted between runs stays unnoticed. A schedule needs a standing credential, to be chosen then | Solution Architect | **Before** the first production customer goes live |
| **R6** | The drift check doesn't cover changed group memberships, links within one company IdP, or rows in our own database | Security & Multi-Tenancy Reviewer | **Before** the first production customer goes live, or a confirmed takeover |

## 12. Open questions

1. **Technical Lead, in the plan:** is `nava-directory` its own image or a command in an existing one? It is a separate container with its own settings either way.
2. **For ADR-022, when it is built:** its delete job also removes a tenant from Keycloak, and `nava-directory` refuses tenants that are leaving. That job needs its own decision on which account it uses. Nothing in this RFC blocks it.

Security's two questions are answered: the integration account is TICK-1835, and both ratings are Medium with the texts of §11.
