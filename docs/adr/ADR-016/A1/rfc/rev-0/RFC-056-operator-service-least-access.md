---
type: rfc
id: RFC-056
title: "The operator service no longer holds access to every customer's data"
status: DRAFT (rev 0, for critique)
date: 2026-12-26
issue: TICK-1733
story: TICK-1731
becomes: ADR-016-A1
base: main at f2096884
---

# RFC-056: The operator service no longer holds access to every customer's data

> **Invariants: check incomplete.** The project description defines none. I checked against ADR-001 I1-I9 instead, as ADR-016 and ADR-029 did (§8).

**What changes:** the internal service our staff use to manage customers gives up its master database password and both of its sign-in system passwords. A new, smaller program with no web page keeps the one sign-in password still needed, and does only a short list of things with it.
**Why:** someone who broke into the staff service today could read and change every customer's data.
**What you'll see when it's done:** staff work exactly as before. A test takes every password the staff service holds, tries to read a ticket, add a signing key and reset a customer's password, and is refused each time.

**Codes used below**

- **Tenant** = one customer. **Operator** = one of our staff. **IdP** = a tenant's own company login. **Organization** = Keycloak's record of a tenant. **Realm** = a separate set of accounts in Keycloak, our sign-in system: `nava` for customers, `nava-operators` for staff.
- **`nava-onboard`** = the service operators use; **`nava_onboard`** = its narrow database role. **`nava_app`** = the broad database role of `nava-core`, the API customers use. **`nava-directory`** = the new program; **`nava_directory`** = its database role.
- **`nava-onboarding`**, **`nava-platform`** = the two Keycloak accounts whose secrets `nava-onboard` holds today. **`nava-groupsync`** = the job that copies users from Keycloak, with its own account.
- **RLS** = PostgreSQL row-level security. **Own tenant** = a policy that shows only the tenant named in `app.tenant_id`. **`provisioning`** = a tenant still being set up.
- **FGAP** = Keycloak's fine-grained admin permissions. **D*n*** = decisions here. **U*n*** = unverified claims (§6). **CI-A*n*** = tests (§7). **AR-…** = rows in `docs/security/accepted-risks.md`.

## 1. Summary

- **Database: drop `nava_app` from `nava-onboard`.** Six of the seven uses move to `nava_onboard` with own-tenant grants. Sign-in needs no database at all. No role gains a way to read tickets.
- **`manage-realm`: remove it.** AR-030 says Keycloak 26.8.1 needs it to add an organization member. The 26.8.1 source says otherwise: `manage-organizations` is enough. No detection is needed for signing keys.
- **That isn't enough by itself.** Two other rights also make a false sign-in: `manage-users` (reset a password) and `manage-identity-providers` (point a tenant's company login at the attacker's server). Keycloak can't limit the second to one tenant.
- **So the Keycloak calls leave the service.** `nava-directory` holds the only secret. It checks the operator's own token and the tenant's state before each call. `nava-platform` is retired.
- **Main cost:** one more program to run. If it stops, tenant setup, cancel and host-application registration return 503; everything else works.
- **What stays possible:** while an operator is signed in, a takeover can do what that operator can. That includes registering an integration account for a live tenant, which may reach its tickets (R1). We alert on it.

## 2. What a takeover reaches today

| Held by `nava-onboard` | What it opens |
|---|---|
| `nava_app` password | Every tenant's rows. RLS trusts the tenant id that the connection sets |
| `nava-onboarding`: `manage-realm` | Add a signing key, then sign valid tokens for any tenant |
| `nava-onboarding`: `manage-identity-providers` | Rewrite a live tenant's IdP addresses and keys, then sign in as any of its users |
| `nava-onboarding` and `nava-platform`: `manage-users` | Reset a user's password; move users between a tenant's groups |

**The third row is new.** Neither AR-030 nor the story names it. The IdP keeps its alias, so the binding check in `internal/identity/keycloak/keycloak.go` (`Resolve`) still passes. I read this from code and haven't run it (U6).

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1** | `nava-onboard` holds two database passwords: `nava_onboard` and `nava_tenant_list`. It **refuses to start** if `NAVA_DATABASE_URL` or any Keycloak client secret is set | A leftover setting quietly keeping the old access |
| **D2** | Grants and policies as in §4. All are own-tenant; writes are also limited by tenant state | Reading tickets, or changing a live tenant's access rules |
| **D3** | `nava-onboarding` swaps `manage-realm` for `manage-organizations` | Signing keys, sign-in flows and registration policies being changed |
| **D4** | New program `nava-directory` runs the existing Keycloak adapter. `nava-onboard` calls it over an internal API (§5) | A takeover of `nava-onboard` using Keycloak rights directly |
| **D5** | `nava-directory` requires the operator's access token on every call and verifies it itself against its own `NAVA_OPERATORS`. It then reads the tenant's state from the database and refuses anything outside §5's table | Use without a signed-in operator; changing a live tenant's organization or IdP |
| **D6** | `nava-platform` is retired. Its calls run as `nava-onboarding`, inside `nava-directory` | A second secret that can reset passwords |
| **D7** | The upgrade jobs `reconcile-default-acl` and `reconcile-auditors` run as one-shot containers with their own credentials, never with the service's | The broad password returning "for the upgrade" |
| **D8** | `nava-directory` counts what it does and what it refuses, with two alerts (§5) | A takeover using an operator's session unnoticed |
| **D9** | Upgrade in the order of §9, ending with new secrets | Old copies of the passwords staying valid |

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
| Default access rules (`ACLStore`) | `nava_onboard`, only while `provisioning` | `acl_versions`: `SELECT`, `INSERT` by column. Insert policy also requires `version = 1`, `published_by IS NULL`, `change_request_id IS NULL`. `groups`: add `SELECT (path)`. `tenant_admin_group`: add `SELECT (group_id)`. `EXECUTE` on the `acl2_*` and `acl_*` check functions that `nava_app` has |
| First field indexes (`IndexStore`) | `nava_onboard`, only while `provisioning` | `record_index_fields`: `SELECT`, `INSERT` on the same eight columns as `nava_app`. `outbox`: insert policy for `kind = 'field_index.backfill'` |
| Promote and demote | `nava_onboard`, tenant `active` or `suspended` | `record_index_fields`: `UPDATE (state, slot, updated_at)`. `outbox`: insert policy for `field_index.promote` and `field_index.demote`. New table for retries, below |
| Counting administrators | `nava_onboard` | `tenant_admin_group`: a second select policy for live tenants (today's shows it only while `provisioning`). `group_members`: `SELECT (tenant_id, group_id, principal_id)`, rows of the admin group only. `principals`: `SELECT (tenant_id, id, kind)`, `kind = 'user'` only. No names or emails |
| Health check | `nava_onboard` | Ping that pool |

**Shared by the rows above:** `entity_definitions` and `entity_definition_versions` get `SELECT`, own tenant. `outbox` gets `SELECT (tenant_id, id, dedupe_key)`, limited to the three `field_index` kinds; never the payload.

**`nava_directory`:** login, member of nothing, no writes, PgBouncer pool of 2. `SELECT` on `tenants (id, state, created_at)`, `tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases)` and `tenant_email_domain (tenant_id, domain)`, own tenant. `SELECT` on `embedding_client_registry (client_id, kind, state)`, a platform table without tenant data.

**No new cross-tenant policy, no `BYPASSRLS`, no `SECURITY DEFINER`.**

Four traps found in the code:

1. **`idempotency_keys` must not be granted.** Promote stores its retry record there, and so does the public API, whose stored answers can contain ticket fields. New tenant table `operator_idempotency_keys`, same columns, forced RLS, only `nava_onboard`. Each use deletes its own tenant's expired rows, so `nava_purge` needs no new cross-tenant policy.
2. **The slot guard names only `nava_app`.** `record_index_fields_slot_guard()` tests `current_user = 'nava_app'`, so `nava_onboard` would skip it. The migration extends it to `nava_onboard`, and limits that role's state changes to `ready→promoting` and `ready→demoting`. `nava_app` then loses `UPDATE (slot)`.
3. **`FOR UPDATE` needs an update right.** Publishing locks the `entity_definitions` row. `nava_onboard` gets `UPDATE (updated_at)` with a `provisioning`-only policy, so the shared publish code doesn't fork.
4. **Audit.** The generated `audit_log_onboard_*` policies already cover writes while `provisioning`, and `audit_log_limits_onboard_*` cover promote, whose entries use the subject `tenant_limits`. `acl_versions` in `db/audited-tables.yaml` gains `nava_onboard` as a writer. This amends ADR-010-A1 A1-3, which made `nava_app` the only role that publishes access rules.

**Fit with ADR-029:** its rights on `support_grant` and `support_session` are separate tables and subjects, so nothing here overlaps. With `nava_app` gone, ADR-029 D10 also holds against a takeover of `nava-onboard`, not only against its bugs.

## 5. Keycloak (items 2 and 3)

### Why `manage-realm` can go

Read in the source at tag `26.8.1`:

| Call | Right checked | File |
|---|---|---|
| Create, change, delete an organization | `MANAGE_ORGANIZATIONS` **or** `MANAGE_REALM` | `OrganizationPermissions.canManage` |
| Add an organization member | The same, plus manage on that user | `OrganizationMemberResource.addMember` |
| Link an IdP to an organization | The same, plus `MANAGE_IDENTITY_PROVIDERS` | `OrganizationIdentityProvidersResource` |
| Add a key provider or change a registration policy | `MANAGE_REALM` only | `ComponentResource` |

### Why narrowing the rights in place isn't enough

- **IdPs:** FGAP covers clients, groups, roles, users and organizations (`AdminPermissionsSchema`). It has no IdP type, so `manage-identity-providers` always means every tenant's IdP.
- **Users:** FGAP can grant group changes without password resets. But adding an integration account to an organization needs *manage* on that user, and the password check falls back to *manage*. Limiting it to a group doesn't help, because the same account can put any user into that group.

### What `nava-directory` accepts

HTTPS with JSON, on the internal network, no published port. Each call carries the operator's token. Paths start `/v1`.

| Call | Allowed when | Checked by `nava-directory` itself |
|---|---|---|
| Create or find the tenant's organization and IdP | `provisioning` | Domains come from the database, not the request. An IdP that exists is never edited. Today's IdP address rules apply |
| Delete the organization of an interrupted setup | `provisioning`, `abandoned` | Alias is exactly `t-<tenant id>` |
| Look up organizations by email domain | `provisioning` | The tenant owns the domain |
| Ensure the admins or auditors group | `provisioning` | Path built from the tenant id |
| Invite the first administrator | `provisioning` | Same rules as today. For an unknown email it answers `record_invite`, and `nava-onboard` writes `pending_invite` |
| Check or run a removal (ADR-018) | Check: `provisioning`. Run: `abandoned` | Domains and creation time come from the database |
| Create a host or integration client | Any operator | Today's fixed client settings |
| Bind an integration account | Tenant `active` | The registry row exists; the account belongs to that client; no other tenant's membership; groups under `/t/<tenant id>/` |

A tenant never returns to `provisioning` (trigger of ADR-016 D3), so a live tenant's IdP and organization can't be changed through this API.

- **Not in the API:** password, credential, role, key and raw Keycloak calls. They stay absent from the port.
- **Errors:** no or bad token 401; wrong state or ownership 409 `directory_refused`; Keycloak down 503. `nava-onboard` maps these to today's public codes. No public operation changes.
- **Retries:** every call is already safe to repeat in the adapter. Setup resumes with the same request key, as today.
- **TLS:** the certificate and refusal rules of ADR-027 D2 and D4 apply. The operator's token travels on this hop.
- **Code:** `keycloak.Directory` moves behind the new listener. `nava-onboard` gets a client that implements the interfaces it already uses (`onboard.Directory`, `OrgFinder`, `TenantRemover`, `identity.HostClientAdmin`, `identity.IntegrationClientAdmin`). `BindServiceAccount` gains the tenant id and client id, so that `nava-directory` can look up the account, organization and groups itself. The Keycloak adapter stays the only code that talks to Keycloak (ADR-001 A.4).
- **ADR-029:** the name and email it adds to operator tokens are ignored here. Its runbook for removing an operator must also restart `nava-directory`, which reads `NAVA_OPERATORS` at start.

### Alerts (D8)

| Alert | Fires when | Severity |
|---|---|---|
| `DirectoryCallRefused` | Any 409 `directory_refused`. Normal use never causes one, so it means a bug or a takeover | Critical |
| `IntegrationAccountBound` | An integration account is bound to a tenant. The log line names tenant, client, groups and operator | Warning |

They go to the two people of ADR-027 D7. Expected delay: 15 s scrape, rule evaluation, then about 2 minutes for email (ADR-027's estimate). **Until ADR-027's Alertmanager is built, they show in Prometheus and reach nobody.**

## 6. Claims about Keycloak 26.8.1 not verified (Technical Architect)

§5's first table is read from source. **I ran nothing.** Please test these on 26.8.1:

| # | Claim | Test | If it fails |
|---|---|---|---|
| **U1** | With `manage-organizations` in place of `manage-realm`, every adapter call works: organization, IdP, IdP mapper, client registration, member add, removal | Swap the role, run the `internal/identitystack` suite | Name the failing call. D4 still stands, and `manage-realm` stays inside `nava-directory` with a check for unknown keys |
| **U2** | Without `manage-realm`, adding a key provider, changing a registration policy, a sign-in flow or the realm answers 403 | Direct calls with the new account | The design needs that key check |
| **U3** | `nava-onboarding` can make every call `nava-platform` makes today (groups, membership, user search) | Remove `nava-platform`, run the same suite | Keep `nava-platform`, but only in `nava-directory` |
| **U4** | `manage-organizations` exists in a realm imported by an older version and upgraded | Import the pre-S23 test realm, look for the role | `tools/realm-upgrade` creates or reports it |
| **U5** | Removing the role takes effect at once, or at the latest when the 5-minute token expires | Get a token, remove the role, add a key with the old token | §9 step 5 waits 5 minutes, or restarts |
| **U6** | With `manage-identity-providers` alone, changing a live IdP's addresses and keys lets an attacker sign in as an existing linked user, and `Resolve` accepts the token | Rewrite `idp-<tenant>` to a second stand-in login, sign in with a known subject | The password reset still justifies D4, and R2 shrinks |
| **U7** | FGAP: putting a user into a group lets an account with manage-members on it reset that user's password | Two calls with FGAP on, in a scratch realm | Option B (§10) covers users, but still not IdPs |
| **U8** | Replacing the client secret ends the old one at once; tokens already issued live up to 5 minutes | Replace, retry old secret and old token | The runbook states the real delay |
| **U9** | `manage-users` can't map admin roles or impersonate | Repeat AR-030's probe after the swap | Add to R2's text |

**For the Postgres specialist:** (P1) `INSERT … ON CONFLICT DO NOTHING RETURNING` on `outbox` works with the kind-limited select policy when the conflicting row is visible, and fails safely when it isn't. (P2) `PublishIfNone` and the trigger `acl2_tenant_ids` need no read on `principals` or `org_units` for the default rules. (P3) the pool of 8 is enough when the four `nava_app` connections go, given that each setup holds one for its lock.

## 7. Tests

| # | Test | Catches |
|---|---|---|
| **CI-A1** | Reads `nava-onboard`'s real configuration. With **every** database password in it, reading or changing a ticket, comment, history entry or stored API answer of a tenant is refused | A new password or a wider grant |
| **CI-A2** | The configuration holds no Keycloak secret, and `nava-onboard` doesn't start when one, or `NAVA_DATABASE_URL`, is set | Old settings left in place |
| **CI-A3** | With `nava-directory`'s own secret: adding a key provider, or changing a registration policy, is 403. `TestOnboardingAccountFloor` pins the five new roles | `manage-realm` coming back |
| **CI-A4** | Each row of §5's table in each tenant state, with another tenant's group, account and domain. Every refusal leaves Keycloak unchanged | A takeover steering `nava-directory` |
| **CI-A5** | `nava-directory` refuses: no token, an expired one, a customer-realm token, an operator not on its list | Use without an operator |
| **CI-A6** | As `nava_onboard`: access rules version 2, or version 1 on an active tenant, are refused; so are a slot set outside promote, and other outbox kinds | §4's policies being loosened |
| **CI-A7** | Setup, invite, suspend, reactivate, cancel, promote, demote, two-person-off and host-application registration work as today, each also when interrupted and repeated | Regressions |
| **CI-A8** | Upgrade: an old realm and database, with one setup half done, go through §9; that setup finishes with its original key | Setup breaking for existing installations |
| **CI-A9** | Both alerts fire in the Prometheus rule tests | Silent misuse |

CI-A1 covers acceptance point 2 of TICK-1731, CI-A2 and CI-A3 point 3. All run in CI (point 4). For point 3 the kit shows that `nava-onboard` has no secret to try, then tries the key with `nava-directory`'s.

**The kit must not claim that a password reset is refused with `nava-directory`'s secret.** Keycloak allows it (R2).

**API test scenarios.** No public operation is added. For operator routes, one row changes: any validly signed customer-realm token gets 403. The internal API is covered by CI-A4 and CI-A5.

## 8. Invariants (ADR-001 I1-I9)

| Invariant | Effect |
|---|---|
| I1 tenant wall, I3 least privilege | Strengthened. One new role that can't write; all new policies are own-tenant |
| I2 tenant only from a verified source | Holds. `nava-directory` takes the tenant id from an operator call after checking the token, which ADR-018 D11 allows |
| I4 one write path | Holds. Each change commits with its audit entry |
| I5 one authorization layer, I8 contracts are the boundary | Hold. The internal API is a versioned contract (`/v1`) |
| I7 safe to repeat | Holds. Old promote keys aren't copied; a promote repeated across the upgrade gets 409 `field_index_busy`, unless someone changed the field back in between |
| I6 workflows, I9 chains | Not touched |

## 9. Upgrade (item 5)

Existing realms don't change on import, so `tools/realm-upgrade` gains two steps, both safe to repeat.

| Step | What | If you stop here |
|---|---|---|
| 1 | Run the migration, and create the role `nava_directory` with its PgBouncer entry. This only adds rights; `nava_app` keeps `UPDATE (slot)` until a later migration | The old release works |
| 2 | `realm-upgrade --directory-account`: **add** `manage-organizations` | The old release works |
| 3 | Start `nava-directory` | Nothing calls it yet |
| 4 | Deploy the new `nava-onboard` without the three old settings | Setups interrupted by the restart resume with their original key |
| 5 | `realm-upgrade --retire-manage-realm`: remove `manage-realm`, disable `nava-platform`. Refuses unless step 2 is done | Rolling back to the old release now needs both restored first |
| 6 | Replace the `nava-onboarding` secret and the `nava_app` password, because the old service held both | **Until this is done, a copy taken earlier still works** |

- Setup is unavailable only while `nava-onboard` restarts, and while `nava-directory` restarts in step 6. Operators see 503 and repeat the request.
- **Step 6 also touches customers:** `nava-core` uses `nava_app`, so it must restart with the new password in the same step. No production installation exists yet, so today this affects development only.
- The realm files in `deploy/keycloak` and `deploy/compose/keycloak/import` get the final state, for new installations.

## 10. Options considered

| Option | Why not |
|---|---|
| **A. Swap the role, keep everything in `nava-onboard`** | Closes signing keys only. The same process could still reset passwords and rewrite IdPs |
| **B. A, plus FGAP** | No IdP type, and the integration call reopens password resets (§5). A test also forbids FGAP today, because it opens another way to delegate rights |
| **C. Keep the rights, detect and alert** | Unnecessary for `manage-realm`, which can be removed. For IdPs and passwords an alert comes after the attacker is in |
| **D. Put the calls into `nava-groupsync`** (runner-up) | No new program. But it writes every tenant's users and groups in the database; adding IdP rights and a listener would make it the next service that reaches everything |
| **E. Put them into `nava-core`** | It parses every tenant's input. ADR-001 A.4 and its own configuration keep these secrets out |
| **F. `nava-directory` trusts a shared secret instead of the operator's token** | A takeover would hold that secret at all hours |
| **G. A new database role per use** | One process would hold all the passwords, so a takeover reaches the same rows |
| **H. Database functions with their owner's rights** | ADR-001 CI-1 forbids `SECURITY DEFINER` |

ADR-016 rejected "a new service" for the operator pages because it added no isolation. Here the isolation is the reason.

## 11. What is left (item 4)

**New text for AR-TICK-1479-01** (proposed Medium; Security rates it):

> A takeover of `nava-onboard` can't read or write tickets with the passwords it holds. It can, for any tenant: read names, domains, state, entity types, first access rules during setup, administrator ids and the operators' log; suspend, reactivate, change limits and field indexes, and turn off the two-person rule. It can file support requests, which still need the tenant's approval, and add false entries to the operators' log. It controls any tenant set up during the takeover. **While an operator is signed in,** it can also use that operator's token (5 minutes each, renewed as long as the page it serves stays open), including to register an integration account for a live tenant and so possibly reach its tickets (alerted: `IntegrationAccountBound`).

**New text for AR-030** (proposed Medium; Security rates it):

> `nava-directory` alone holds the `nava-onboarding` secret: `manage-organizations`, `manage-identity-providers`, `manage-users`, `create-client`, `view-clients`. No service account holds `manage-realm`, so none can add a signing key (Keycloak's own administrator still can). A takeover of `nava-directory`, or its secret, can still make a false sign-in, by resetting a password or rewriting an IdP. It has no published port, no web page and no write access to the database, and accepts only a fixed list of calls with an operator's token. `nava-groupsync` keeps `manage-users`.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | An operator's session, borrowed or misused, can register an integration account for a live tenant | Security & Multi-Tenancy Reviewer | Question 1 is answered |
| **R2** | `nava-directory` itself can make false sign-ins | Security & Multi-Tenancy Reviewer | Keycloak gains per-IdP rights, or the program gains another caller |
| **R3** | `nava-groupsync` can reset passwords (AR-TICK-40-01). Unchanged | Security & Multi-Tenancy Reviewer | First production customer |
| **R4** | `nava-directory` down: setup, cancel and registration stop. Sign-in, suspend and all customer traffic continue | Technical Lead | A second outage in a quarter |

## 12. Open questions

1. **Security: does integration registration get round ADR-029?** One operator, alone, can create an integration account with a secret and put it in any group of a live tenant. The path check accepts `/t/<tenant id>/admins`. ADR-029 requires the tenant's approval before staff read tickets, and doesn't mention this route. I haven't tested how much such an account can read. "What operators can do doesn't change" keeps the fix out of this amendment. **If confirmed, I recommend a separate issue under ADR-029,** for example approval by the tenant's administrator.
2. **Security:** are both proposed ratings right, and is R2 acceptable before the first production customer?
3. **Technical Lead:** is a separate `nava-directory` image acceptable, or should it be a second command in an existing one? It must be a separate container with its own settings either way.
