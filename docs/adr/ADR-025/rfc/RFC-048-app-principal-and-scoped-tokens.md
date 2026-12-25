---
type: rfc
id: RFC-048
title: App principal and one scoped token for apps, functions and AI agents
status: DRAFT (rev 1, answers critique round 1)
date: 2026-12-25
issue: TICK-703
answers: ADR-005 §3.7 C11 and C12
would-amend: ADR-001 (I2 sources, A.3 allow-list), ADR-005 (C11 points 1, 3 and 4, C12), ADR-012 (D6 run token format and lookup policy), ADR-012-A1 (A1-6 change classifier)
---

# RFC-048: App principal and scoped tokens

> **Invariants source.** The project description defines no invariants, and this issue has no project. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9, instead. The Technical Architect completed that check in round 1; it is the last table of §9.
>
> **Rev 1.** The answers to every review item are at the end, in "Response — round 1". Rev 0 facts were read at `main` `e705243`; the reviewers read later commits.

**What changes:** an app that a customer installs gets its own account in that customer's workspace, with its own limited permissions and its own key.
**Why:** today only people, and server accounts that our operators register, can call us. An installed app has no identity, so it cannot be limited, named in the history, or switched off on its own.
**What you'll see when it's done:** an admin installs an app, ticks what it may do and gets a key, shown once. What the app does appears in the audit log under the app's name. Uninstalling it, or suspending the customer, makes the key fail on the next request.

**Codes used below:** *Principal* = the account a request runs as. *Scope* = one permission on a key, such as `records:read`. *ACL* = the customer's access rules. *RLS* = the database's own tenant filter. *C11, C12* = ADR-005's conditions for plugins. *Run token* = the key ADR-012 gives an outside AI agent for one run. *Epic 13* (TICK-16) = the SDK that lets customer code call us. *Host backend* = a server account our operators register in Keycloak, our login server (ADR-007 D4). "App" and "plugin" mean the same thing.

## 1. Summary

- **Decide:** apps, Epic 13 invocations and ADR-012 run tokens share **one token format, one resolver and one scope gate**. The token is random, we store only its hash, and we check it in the database on every call. **v1 builds the app token only.** Each later story keeps its own table.
- **Stays separate:** people and host backends keep Keycloak tokens. Reason: Keycloak owns their credentials and group membership, and that path has shipped. Moving host backends gains nothing.
- **An app reaches no records until an access rule names it.** Naming it needs a second approver wherever the tenant requires two people for access changes, which is the default.
- **Revocation takes effect on the next request.** Nothing is cached.
- **Main trade-off:** this departs from C11 point 1 (one Keycloak client per plugin and tenant) and from this issue's "through `tenant_identity_binding`". Security judged in round 1 that C11's purpose is kept (§3). The gain is that install, rotate and uninstall are each one database transaction, with no Keycloak admin right in the customer-facing API.
- **What we accept:** an app key is a bearer secret that lives up to 90 days. Whoever holds it is that app, in that one tenant, until it is revoked.

## 2. What exists today

The issue says `identity.Principal` has no kind. That is no longer true.

| Need | State on `main` |
|---|---|
| Principal kind | **Exists:** `user`, `integration`, `external`, and in-memory `system` (`internal/identity/identity.go`) |
| Scopes | Missing. `Resolve` reads no `scope` claim |
| Per-tenant machine account | Exists as `integration`, but only an operator can register one, and its `principals` row is written by group sync, whose cycle is up to 5 minutes |
| A principal without a Keycloak id | Exists for `external` only (`principals_external_keycloak_check`) |
| Refusing routes by default | Exists: `externalGate` refuses any kind it does not know |
| `source = 'plugin'` | In the audit vocabulary, but nothing writes it. Config routes hard-code `SourceUser`, for example `internal/numberformats/numberformats.go:285` |
| Run token | Decided (ADR-012 D6), **not built**: no migration or code. Its story S41 is parked |

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · kind** | New principal kind **`app`**, not a reuse of `integration`. One principal per installation. It has no Keycloak id and **no groups**: the membership policies refuse the kind, so it can never be a tenant admin. Elsewhere **an app takes the staff code path, governed by the ACL and field masks**. | An app gaining rights through a group. A second writer of group membership |
| **D2 · installation** | New table `app_installation`: the app's key and name, its principal, the granted scopes, its state (`enabled`, `disabled`, `uninstalled`) and `version`. The install and token routes require a tenant admin **and `kind = 'user'`, as two explicit checks**: today's admin check looks at groups only, so a host backend in the admin group would pass it. **Reinstalling makes a new installation and a new principal.** Installation rows are never deleted while the tenant exists. | Old access rules that name the previous principal coming back to life. An audit entry whose app has no name |
| **D3 · one token** | `scoped_token` holds the SHA-256 of a random token, plus tenant, principal, scopes and expiry. **It holds app tokens only** (`CHECK (audience = 'api')`). Later audiences, `capability` (Epic 13) and `agent_tools` (ADR-012), use the same format, resolver and gate with their own tables; the prefix tells the resolver which one to read. **Each surface accepts exactly one audience.** | Three token kinds with three revocation paths. A worker needing INSERT on the table that holds 90-day keys |
| **D4 · tenant (I2)** | The token carries the tenant id. That id only says **whose rows to look in**. **The tenant is the one on the row found there**, by the hash of a secret we issued. The resolver looks in its own read transaction and hands on no tenant until every check has passed. Headers, body and path are never read for tenancy. ADR-017 D5 does the same for portal sessions. | A tenant chosen by the caller: a token relabelled with another tenant's id finds no row |
| **D5 · lookup** (replaced) | One statement in one tenant transaction joins the token, installation, principal and tenant rows by `(tenant_id, token_hash)`. It runs under the normal tenant policy, so **no lookup policy is added**. | Any read of the token table outside the tenant rule |
| **D6 · rights (C11.4)** | On record routes, the effective right is token scopes ∩ installation scopes ∩ the entity type's ACL and field masks. **Config routes are a change to C11.4, not a match:** they have no tenant rule today, only "tenant admin", so there the scope an admin grants on the installation **is** the right. | A scope that grants more records than the tenant's rules do |
| **D7 · scope gate** | Each API operation open to apps carries `x-nava-app-scope: <scope>` in the OpenAPI file, like `x-nava-external`. **No marker means 403 `app_not_allowed`**; a missing scope means 403 `insufficient_scope`. The gate applies to every scoped token, whatever kind of principal it runs as. | A new route being open to apps by accident |
| **D8 · scopes in v1** | `entity_type:read`, `records:read`, `records:write`, `number_format:read`, `number_format:write`. None implies another. Publishing a definition, re-publishing linked types, access rules, installations and tokens have **no** scope (C11.5). | A format app changing a ticket type |
| **D9 · attribution (C12)** | `Principal` carries the credential it came in with: type, audience and installation. One function derives `source` and `source_ref` from **the credential, not the kind**. An `api` token gives `source = 'plugin'` and `source_ref = <installation id>`. An architecture test forbids API handlers from setting `audit.SourceUser` or `pipeline.SourceUser` directly. `actor_principal_id` is the app's real `principals` row. | A forged or missing app name in the audit log. A later function that runs as a person being logged as that person |
| **D10 · token shown once** | The plaintext is in the 201 response only, with `Cache-Control: no-store`. **The idempotency store must not keep it:** today it stores the response body for replay. These handlers pass `CompleteInTx` a second rendering of the response with `token: null`, and that is what is stored. A replay returns it with the same token id, and the admin rotates. | A live key sitting in `idempotency_keys` |
| **D11 · token format** | `nava_app_<address label>_<tenant id>_<secret>_<checksum>`, with a 256-bit secret. The label is ADR-011-A1's random per-tenant label, and only ADR-021's router uses it. The hash covers everything before the checksum, so a changed label or tenant id matches nothing. | Tokens that break when customers are spread over pods |
| **D12 · limits** | A request with an app token and an `Origin` header gets 403, because keys do not belong in browsers. Requests are rate-limited per installation inside the tenant's budget (default 50 %, as for embedding clients). Failed lookups have a per-network ceiling. At most 50 live installations per tenant (proposed). | One app using the tenant's whole budget. A flood of made-up tokens reaching the database |
| **D13 · an app must be named** (new) | For kind `app`, a policy counts only if a `member_of.users` entry **outside any `not`** names that app's principal. The planner enforces it for every op, in the one function all reads and writes go through, as the `external` floor is. Naming an app in a policy admits it to that whole policy. | An admin reading records hidden from them through an app they installed (B1) |
| **D14 · naming an app always counts as widening** (new) | ADR-012-A1's change classifier treats a policy that names an app as covered only by an old policy that already named **that** app. Publish passes it the tenant's app principal ids; if they are unknown, every user id is treated as an app. | The way round B1 found while writing rev 1 (below) |
| **D15 · every key change locks and is audited** (new) | Issue, rotate and revoke first run `UPDATE app_installation SET version = version + 1` in the same transaction, then count live tokens. Install takes a per-tenant advisory lock before it counts installations. | Three live keys from two requests at once. A key change with no audit entry (DM-1) |

### Why D13 needs D14

Security's fix rests on two-person approval when a rule names an app. I ran today's `ClassifyChange` and planner on a type whose only rule is `not member_of(admins)`. The admin has no access in any case below.

| Change that names the app | Classified as | Second approver? |
|---|---|---|
| Add a policy that only names the app | widening | Yes |
| Add a policy: old rule **and** names the app | **narrowing** | **No** |
| Change the rule to: old rule **and** (names the app **or** state is open) | **narrowing** | **No** |

The classifier, planner and idempotency code are unchanged at `main` `33d20d2`. The classifier is right for people, because the new policy admits nobody the old one did not. With D13 it is wrong for an app: the app went from nothing to those records. One admin could still do B1 alone. D14 closes it. The probe is attached.

Two cases stay as they are for people today: a type's **first** access version needs no second approver, and a tenant may turn two-person approval off.

### Operations each scope opens

| Scope | Operations |
|---|---|
| `entity_type:read` | `listEntityTypes`, `getEntityType`, `getEntityTypeVersion`, `getEntityTypeCapabilities` |
| `records:read` | `listRecords`, `getRecord`, `listRecordComments`, `listRecordTransitions`, `listRecordLinks` |
| `records:write` | `createRecord`, `patchRecord`, `transitionRecord`, `addRecordComment`, `addRecordLink` |
| `number_format:read` | `listNumberFormats`, `getNumberFormat` |
| `number_format:write` | `createNumberFormat`, `publishNumberFormatVersion` |

Everything else is closed, including `getRecordHistory` and `republishLinkedTypes`. Internal comments need a policy that names the app and grants the `internal` op.

### How this meets C11

| C11 point | Status |
|---|---|
| 1. One Keycloak client per (plugin, tenant), never shared | **Changed:** one *installation* per (app, tenant), with its own tokens. The purpose holds: no credential spans tenants or picks one |
| 2. Tenant from a binding, never from the request | **Met** by D4: a row written only by the admin's install, under forced RLS |
| 3. The account is a `principals` row, a real foreign key for audit | **Met**, but install writes the row, not group sync |
| 4. Scope narrows, never grants | **Met for records** by D6 and D13. **Changed for config routes:** the installation's scope is the grant |
| 5. `number_format:write` does not imply definition publish | **Met** by D8 |

## 4. One token model

| | People, host backends | App (v1) | Epic 13 invocation | AI agent run |
|---|---|---|---|---|
| **Token** | Keycloak JWT | Our format | Our format | Our format |
| **Audience** | `nava-api` | `api` | `capability` | `agent_tools` |
| **Table** | – | `scoped_token` | Its own, designed after U3 | `agent_run_token`, as in ADR-012 |
| **Runs as** | The person or service account | The app's principal | Open: Epic 13's D18 | The agent principal (ADR-012 D24) |
| **Lives** | 5 minutes, renewable | At most 90 days, rotated | Until the call's deadline | Until the run or attempt ends, at most 30 days |
| **Also checked per call** | Principal, tenant | Installation, principal, tenant | The same, plus the deadline | Principal, tenant, run open, attempt current, tool and subject |
| **Minted by** | Keycloak | `nava-core`, on an admin's request | The worker, for that call | The worker, for that run |

**What changes in ADR-012:** the run token takes this format. It then carries the tenant id, so ADR-012's planned lookup policy for `agent_run_token` is **no longer needed**, and the router can route it. Its table, name and rules stay. That is a short erratum.

**Two rules the later stories inherit:**
- **A worker mints only short-lived tokens.** It gets no grant on `scoped_token`, so a compromised worker cannot create a lasting app key.
- **A token minted for an event carries that event's causation id and depth**, and writes made with it inherit them (I9). Otherwise an app that reacts to its own writes loops forever.

## 5. Lifecycle

```mermaid
sequenceDiagram
  participant A as Tenant admin
  participant C as nava-core
  participant D as PostgreSQL
  participant P as App
  A->>C: POST /app-installations (name, scopes)
  C->>D: One transaction - lock, principal, installation, token hash, audit
  C-->>A: 201 with the token, shown once
  A->>P: Admin puts the token in the app
  P->>C: API call with the token
  C->>D: One statement - token, installation, principal, tenant
  C-->>P: Result, limited by scope and access rules
  A->>C: DELETE /app-installations/{id}
  C->>D: One transaction - state uninstalled, principal off, audit
  P->>C: Next API call
  C-->>P: 401 invalid_token
```

| Event | What happens | When the token stops |
|---|---|---|
| **Issue** | On install, or `POST …/{id}/tokens`. At most 2 live tokens per installation. Expiry is mandatory: at most 90 days, which is also the default | – |
| **Rotate** | A new token is issued. The old one's `expires_at` is shortened to the end of an overlap of 0 to 7 days (default 24 hours), and is never lengthened. Use 0 for a leak | End of the overlap |
| **Revoke one token** | `DELETE …/{id}/tokens/{token_id}` sets `revoked_at` | Next request |
| **Reduce scopes** | `PUT …/{id}`. The installation's scopes are read on every call | Next request, for that scope |
| **Disable or uninstall** | One transaction sets the installation's state. **Every token of the installation fails**, because each check reads that state. Uninstall also sets the principal's `deleted_at`, so its name still shows in history and no new rule can name it | Next request: 401 |
| **Tenant suspended** (ADR-016) | The resolver reads `tenants.state`. Tokens are kept and work again on reactivation, unless expired | Next request: 403 `tenant_suspended`. An unknown, expired or revoked token still gets 401 |
| **Tenant offboarded** (ADR-022) | Both tables are `delete: rows`; tokens are excluded from the export. There is nothing in Keycloak to clean up | From `closing`: 401 |

**How quick is "next request"?** A request that has already passed the check finishes, so the delay is one request's running time. A long platform-run handler is checked again on every call it makes to us. By comparison, a Keycloak token would also stop on the next request for API calls, because we check the database there too, but its client would remain in Keycloak to be cleaned up.

## 6. Data model (for Postgres review)

Both tables have `ENABLE` and `FORCE` RLS, one policy per command, and `tenant_id` leading **every** unique key and foreign key.

| Table | Columns and keys |
|---|---|
| **`app_installation`** | PK `(tenant_id, id)`. `app_key`, `display_name`, `scopes text[]`, `state`, `rate_limit_share`, `version`, `installed_by`, timestamps. `principal_id` with a constant `principal_kind = 'app'` and FK to `principals (tenant_id, id, kind)`. **`UNIQUE (tenant_id, id, principal_id)`**, for the token's foreign key. Unique `(tenant_id, app_key)` where not uninstalled. Audit commit check, new subject type `app_installation`. No DELETE grant for `nava_app` |
| **`scoped_token`** | PK `(tenant_id, id)`. **`UNIQUE (tenant_id, token_hash)`**. `audience` with `CHECK (audience = 'api')`. `installation_id NOT NULL` and `principal_id NOT NULL`, with **one FK `(tenant_id, installation_id, principal_id)`** to `app_installation`. `scopes text[]`, `created_at`, `expires_at NOT NULL`, `revoked_at`, `last_used_at`. `CHECK (octet_length(token_hash) = 32)` and `CHECK (expires_at <= created_at + interval '2160 hours')`. Indexes `(tenant_id, installation_id)` and `(expires_at)` |

- `created_at` is left out of the INSERT grant, so the database's clock sets it and the 90-day limit holds.
- `last_used_at` is written at most once an hour, only after every check has passed, and is not indexed.
- `scoped_token` is listed as `exempt` from the audit commit check, because purge deletes its rows without an entry. D15 puts the check on `app_installation` instead. A side effect: issuing a key changes the installation's `ETag`.

**Changes to existing objects**
- `principals_kind_check` admits `app`. `keycloak_user_id` is NULL exactly for `external` and `app`. Both checks are added `NOT VALID` and validated in a second migration.
- `nava_app` gains INSERT on `principals (tenant_id, id, kind, enabled, display_name, synced_at)`, with INSERT and UPDATE policies for `kind = 'app'`, and UPDATE on `deleted_at`. That column grant also covers outside-user rows, which `nava_app` may already update. The migration's review must note it.
- **Group sync's policies become `kind IN ('user', 'integration')`** instead of `kind <> 'external'`. Sync would not disable apps today, because it reads only rows with a Keycloak id. The reason is least privilege: it has no need to see them. This ships no later than the first app row.
- `group_members` and `org_unit_members` refuse kind `app`.
- `nava_purge` deletes tokens 24 hours after `expires_at`. The audit log refers to the installation, so no history is lost.
- `tenants.address_label` (ADR-011-A1) is not in the schema yet. Whichever story lands first adds it, exactly as A1-1 specifies.

### New policy allow-list entries, for the CTO's sign-off (DM-6)

| Policy | Definition | Why it is outside the tenant rule |
|---|---|---|
| `scoped_token_purge_select` | `FOR SELECT TO nava_purge USING (expires_at < now() - interval '24 hours')` | Purge runs over all tenants. Column grant: `tenant_id, id, expires_at` only |
| `scoped_token_purge` | `FOR DELETE TO nava_purge USING (expires_at < now() - interval '24 hours')` | The same |

**There are no others.** The lookup policy of rev 0 is gone. When ADR-022's story lands, both gain its tenant-state clause, like every purge policy.

**Code changes**
- **Refuse an app until changed:** `externalGate`, `clientgate` and `authz.mayPlan` refuse an unknown kind. Each gains an explicit `app` case. The record pipeline has no `plugin` source, and comments and transitions accept only `SourceUser`.
- **Must be checked by hand:** 21 places outside the tests send any kind but `external` down the staff path (the Technical Architect's list, TA-7). The implementing story checks each against D1's rule.
- **`RequireTenantAdminTx`** also refuses any kind but `user` and `integration`, as a second barrier.
- **Display:** `GET /principals` labels apps `app`. The access dry run evaluates an app as an app, so its result shows D13. Impact counts include apps.

## 7. Interfaces to other work

| Work | Interface | Not decided here |
|---|---|---|
| **TICK-1325** · secrets port | Our tokens are *inbound*: only a hash is kept, so they need no secrets port and no encryption key. Outbound secrets may reference `app_installation (tenant_id, id)`. **Resolving one for an app must first check that the installation is enabled** | Storage, keys, rotation, and deletion of an app's outbound secrets on uninstall |
| **TICK-705** · sandbox | **The token never enters guest code.** The host attaches it to each host call | Engine, limits |
| **TICK-706** · Apps platform | An installation carries `app_key` and scopes. A later manifest supplies them, and the admin still approves. **It must not deliver events to outside apps until it has settled R3** | Manifest, catalogue, events |
| **TICK-16** · Epic 13 | Audience `capability`, with the same format, resolver and scope gate, and its own table | D18 (who a function runs as), storage (U3), quotas, SDK |
| **TICK-684** · S20 | Unblocked once the ADR is accepted. Its `source_ref` becomes the installation id, not a client id. It needs no record rule, because number formats are a config route | – |

## 8. Options considered

| Option | Result | Why |
|---|---|---|
| **A. Our own token for all three** | **Recommended** | One transaction per lifecycle step. One resolver and one place to look for every check. ADR-012 already chose this kind of token for runs |
| **B. Keycloak client per installation, own tokens for runs** (C11 as written) | Runner-up | Needs least new authentication code, and the long-lived secret goes only to the login server. It loses because a self-service install would span two systems and can fail halfway. The API, or a new service, would need the right to manage Keycloak clients, which in Keycloak is not limited to one tenant's clients (**unverified**). A new app would wait up to 5 minutes for group sync. ADR-007 also put self-service clients out of scope. It still leaves two mechanisms |
| **C. Keycloak for all three, by token exchange** | Rejected | ADR-012 already rejected it for runs: no per-run claims and no revocation |
| **D. Tokens we sign ourselves, no database row** | Rejected | We would have to run signing keys, and revocation still needs a database read on every call |
| **E. Reuse kind `integration`** | Rejected | Host backends can belong to groups, including the admin group. Audit could not tell an app from a host backend by kind |
| **F. App key used only to fetch a 15-minute token** | Rejected for v1 | Security: it still leaves a long-lived key to steal. Trigger: the first leaked key |
| **G. Look the token up by hash alone, through an extra policy** (rev 0's D5) | Rejected | Safe across tenants in both reviewers' tests, once an empty hash is ruled out. But it needs a policy outside the tenant rule, a unique key without `tenant_id`, and two transactions per request |
| **H. One table for all three audiences** (rev 0) | Rejected | Frequent short-lived rows could only be cleaned up one by one beside 90-day keys, and the worker would need INSERT on that table |

**What would change my mind on A over B:** a requirement that apps sign in through the customer's own identity provider, or the first leaked app key.

## 9. Risks and unverified assumptions

| # | Accepted risk | Owner | Revisit when |
|---|---|---|---|
| **R1** | A leaked app key works until revoked, for at most 90 days, in one tenant and within its scopes. Same class as AR-TICK-792-02 | Security reviewer | First leak, or a scope that can change access |
| **R2** | *Closed by D13.* | – | – |
| **R3** | An *external* app that reacts to our events starts a new causation chain, so I9 cannot stop its loop. Only its rate limit does. **No event reaches an outside app today** | Solution Architect | **TICK-706**, before it delivers any event to an outside app |
| **R4** | An app stops when its key expires unnoticed. The API shows `expires_at`; there is no reminder in v1 | Technical Lead | First outage from an expired key |
| **R5** | An app key keeps working after the admin who installed it leaves. The list shows `installed_by` and `last_used_at` | Security reviewer | A tenant asks for keys to end with their installer |
| **R6** | Whoever holds the key can read the tenant's id from it, as in the portal cookie. The id grants nothing | Security reviewer | A tenant id becomes secret anywhere |

| # | Unverified | How to settle it |
|---|---|---|
| **U1** | *Settled, then no longer needed.* The Technical Architect's spike held with one fix, and D4 replaced that lookup. Postgres ran the new one: an index scan, 12 buffers for the whole check, and 0 rows for a relabelled token. **Not run through PgBouncer**; portal sessions use the same pattern there | – |
| **U2** | The check costs about as much as the client gate (3.2 ms p95 budget) | `Performance pending`, inside the story; needs a CPU slot. A miss would not change the tables |
| **U3** | How Epic 13 stores its tokens at volume | `Design spike` before Epic 13 is planned. It does not affect apps |
| **U4** | *Settled:* a policy accepts an app's principal id (Technical Architect, from the code) | – |
| **U5** | Keycloak cannot limit client creation to one tenant (used against option B). The Technical Architect inferred this from the docs | A spike, only if option B comes back |
| **U6** | D13 and D14 are designed, not built. The probe ran today's planner and classifier, with an `integration` principal standing in for the app | CI-P12, written first |

| Invariant | Result |
|---|---|
| **I1** | Holds. Every key and foreign key has `tenant_id`. Two purge entries join the allow-list |
| **I2** | Holds, by D4. ADR-001 names the row as one more source |
| **I3** | Holds. New grants are in §6; the worker gets none |
| **I4, I7** | Hold with D9, D10 and D15 |
| **I5** | Holds. An app goes through the same planner, with D13 added there |
| **I6** | Not touched |
| **I8** | Holds. The token never enters guest code |
| **I9** | Holds for platform-run tokens. R3 is the gap, and TICK-706 is its gate |

## 10. Acceptance tests

| # | Test | Catches |
|---|---|---|
| **CI-P1** | Tenant A's app token with a forged tenant header, and with B's id in the body → `StoredUnderA` *(ADR-005 §5)* | I2 broken |
| **CI-P2** | A token with only `number_format:write` tries to bump a type's pinned version, link a format or re-publish linked types → 403, nothing written *(ADR-005 §5)* | C11.5 |
| **CI-P3** | A's token on B's record, format or installation id → the same 404, byte for byte, as an unknown id | Existence leak |
| **CI-P4** | A's token relabelled with B's tenant id → 401 and 0 rows. The same through PgBouncer, on a connection that has just served B. A hash that is not 32 bytes → refused (`23514`) | D4 reading the tenant from the request |
| **CI-P5** | Revoke, disable, uninstall, reduce scopes, suspend: the **next** request is refused on a second replica too. Reactivating restores; reinstalling does not | A cache. Old rights revived |
| **CI-P6** | Every operation without a marker refuses an app token, generated from the OpenAPI file. Each marked one refuses a token without its scope | A route opened by accident |
| **CI-P7** | `nava_groupsync` sees 0 app rows, and a full sync cycle leaves the app enabled. Adding an app to a group is refused by the database | Admin rights through a group |
| **CI-P8** | An app write has `source = 'plugin'`, `source_ref` = the installation and a real `actor_principal_id`. `source` in the body changes nothing | C12 |
| **CI-P9** | After install and rotate, the plaintext token is in no table (`idempotency_keys` included), log or trace. A replay returns `token: null` and creates nothing | D10 |
| **CI-P10** | A changed label, a wrong checksum, an expired token and an unknown one → the same 401. An `agent_tools` token on `/api/v1` and an `api` token on another surface → 401 | Audience confusion |
| **CI-P11** | An app, **a host backend in the admin group** and a non-admin each try to install an app or mint a token → 403 | An app extending itself |
| **CI-P12** | A new app with every `records:*` scope gets nothing under a rule open to all, or `not member_of(admins)`, or a `not` that names the app. **Each of the three changes in "Why D13 needs D14" returns `409 second_approval_required`** | B1, and the way round it |
| **CI-P13** | The database refuses a token whose principal is not its installation's | N2 |
| **CI-P14** | Two issues at once with one live token → one succeeds, one gets 409. The same for the installation limit. Issue, rotate or revoke without an audit entry fails at COMMIT | DM-1 |

**API scenarios**

| Operation (under `/api/v1/app-installations`) | Scenarios besides 401 and 403 |
|---|---|
| `POST /` | 201. 422 for an unknown scope. 409 if already installed, or over the limit. Invalid input writes nothing. A replay writes once |
| `GET /`, `GET /{id}` | 200, never a token or hash. 404 for another tenant's id |
| `PUT /{id}` | 200. 412 stale and 428 missing `If-Match`. 422. 404. One audit row |
| `DELETE /{id}` | 204. 404. A replay changes nothing |
| `POST /{id}/tokens` | 201 once. 409 if two tokens are already live. 422 above 90 days. 404 |
| `DELETE /{id}/tokens/{token_id}` | 204. 404. A replay changes nothing |

## 11. Questions, all answered in round 1

| # | Question | Answer |
|---|---|---|
| **Q1** | Is a 90-day bearer key acceptable for v1? | Yes (Security), with N2 and N3, both taken |
| **Q2** | Should an app get only policies that name it? | Yes (Security): D13 |
| **Q3** | Should installing an app need two people? | No (Security), because naming it in a rule does: D13 **and D14** |
| **Q4** | Does the D5 lookup hold? | Yes with a fix (Technical Architect), then replaced by D4 |
| **Q5** | One table or two? | `scoped_token` for `api` only (Postgres, CTO) |

Nothing here needs the owner: no new vendor, cost or service.

## Response — round 1

All three blocking items are accepted. Nothing is rejected outright except N4, which cannot be combined with DM-2.

### Blocking

| Item | Answer | Where |
|---|---|---|
| **B1** (Security) | **Accepted, and extended.** Security's planner rule is D13 as proposed. On its own it can be bypassed: some ways of naming the app are classified as narrowing, so no second approver is asked. D14 closes that | D13, D14, CI-P12 |
| **DM-1** (Postgres) | **Accepted** as proposed, with the advisory lock for the installation limit | D15, §6, CI-P14 |
| **TA-1** (Technical Architect) | **Accepted. The policy it concerns is gone.** The 32-byte CHECK stays | D4, D5, §6, CI-P4 |

### The two choices

- **DM-2, tenant id in the token: adopted.** I2 holds because the id only picks where to look, and the row we wrote gives the tenant. I1 is stronger than in rev 0, with no global unique key and no lookup policy.
- **N4 or DM-2: DM-2.** `nava_app` keeps SELECT on `token_hash`, as it has on `external_session`. What remains is small: the hash of a 256-bit random secret cannot be turned back into the token, and no API returns it (CI-P9).

### Non-blocking

| Item | Answer |
|---|---|
| **N1** | No longer applies: the policy is gone (DM-2) |
| **N2** | Accepted: one three-column foreign key, CI-P13 |
| **N3** | Accepted: `created_at` not insertable; `last_used_at` added |
| **N4** | Rejected: DM-2 needs the column (above) |
| **N5** | Accepted: D9 derives from the credential, not the kind |
| **N6** | Accepted: operations per scope listed in §3 |
| **N7** | Accepted: added to §6 |
| **N8** | Accepted as risk R5 |
| **TA-3** | No longer applies: there is no `app.token_hash` setting |
| **TA-4** | No longer applies, for the same reason |
| **TA-5, DM-3** | Accepted: rev 0's reason was wrong and is corrected; CI-P7 now asserts 0 visible rows |
| **TA-6** | Accepted: explicit kind check on the routes, and in `RequireTenantAdminTx` |
| **TA-7** | Accepted: the rule is stated in D1; the 21 places are checked in the story |
| **TA-8** | Accepted: the test covers both constants |
| **TA-9** | Accepted: D10 names the mechanism |
| **TA-11** | No longer applies: the key is `(tenant_id, token_hash)` |
| **TA on U4** (impact counts) | Accepted: §6, Display |
| **TA on R3** | Accepted: TICK-706 is the named trigger and gate |
| **DM-4, DM-5** | Accepted: §6 and §5 |
| **DM-6** | Accepted: two entries, listed in §6 |
| **Table details** | Accepted: the index, `2160 hours`, shortening `expires_at`, and the hourly `last_used_at` |
| **C11.4 wording** (Security) | Accepted: config routes are "changed", not "met" |
