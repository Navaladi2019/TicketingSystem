---
type: rfc
id: RFC-048
title: App principal and one scoped token for apps, functions and AI agents
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-25
issue: TICK-703
answers: ADR-005 §3.7 C11 and C12
would-amend: ADR-001 (I2 sources, A.3 allow-list), ADR-005 (C11 points 1 and 3, C12), ADR-012 (D6 table name)
---

# RFC-048: App principal and scoped tokens

> **Invariants source: incomplete check.** The project description defines no invariants, and this issue has no project. Checked against [[ADR-001-platform-blueprint]] §1, I1–I9, instead.
>
> Repo facts were read at `main` `e705243` (2026-12-25). Nothing here has been run. Unverified claims are listed in §9.

**What changes:** an app that a customer installs gets its own account in that customer's workspace, with its own limited permissions and its own key.
**Why:** today only people, and server accounts that our operators register, can call us. An installed app has no identity, so it cannot be limited, named in the history, or switched off on its own.
**What you'll see when it's done:** an admin installs an app, ticks what it may do and gets a key, shown once. What the app does appears in the audit log under the app's name. Uninstalling it, or suspending the customer, makes the key fail on the next request.

**Codes used below:** *Principal* = the account a request runs as. *Scope* = one permission on a key, such as `records:read`. *ACL* = the customer's access rules. *RLS* = the database's own tenant filter. *C11, C12* = ADR-005's conditions for plugins. *Run token* = the key ADR-012 gives an outside AI agent for one run. *Epic 13* (TICK-16) = the SDK that lets customer code call us. *Host backend* = a server account our operators register in Keycloak, our login server (ADR-007 D4). "App" and "plugin" mean the same thing.

## 1. Summary

- **Decide:** apps, Epic 13 invocations and ADR-012 run tokens share **one mechanism**: a random token that we mint, store only as a hash, and check in the database on every call. One table (`scoped_token`), one resolver, one scope gate.
- **Stays separate:** people and host backends keep Keycloak tokens. Reason: Keycloak owns their credentials and group membership, and that path has shipped. Moving host backends gains nothing.
- **Revocation takes effect on the next request.** Nothing is cached.
- **Main trade-off:** this departs from C11 point 1 (one Keycloak client per plugin and tenant) and from this issue's "through `tenant_identity_binding`". C11's guarantees are kept (§3). The gain is that install, rotate and uninstall are each one database transaction, with no Keycloak admin right in the customer-facing API.
- **What we accept:** an app key is a bearer secret that lives up to 90 days. Whoever holds it is that app, in that one tenant, until it is revoked.
- **Data model changes:** two new tenant tables and changes to `principals`. **The Postgres & Data Modeling Specialist should join round 1.**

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
| Run token | Decided (ADR-012 D6), **not built**: no migration or code. Its story S41 is parked, so sharing costs no migration |

## 3. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · kind** | New principal kind **`app`**, not a reuse of `integration`. One principal per installation. It has no Keycloak id and **no groups**: the membership policies refuse the kind, so it can never be a tenant admin. | An app gaining rights through a group. A second writer of group membership |
| **D2 · installation** | New table `app_installation`: the app's key and name, its principal, the granted scopes, its state (`enabled`, `disabled`, `uninstalled`) and `version`. Only a tenant admin of kind `user` may write it. **Reinstalling makes a new installation and a new principal.** | Old access rules that name the previous principal coming back to life |
| **D3 · one token** | `scoped_token` holds SHA-256 of a 256-bit random token, plus tenant, principal, `audience`, scopes and expiry. The audience is `api` (apps), `capability` (Epic 13) or `agent_tools` (ADR-012). **Each surface accepts exactly one audience.** v1 creates `api` only; the other two are added by their own stories. | Three token kinds with three revocation paths. A run token used on `/api/v1/records` |
| **D4 · tenant (I2)** | The tenant is the one on the token row whose hash matches. We wrote that row under RLS while its installer was signed in. Headers, body and path are never read for tenancy. This follows ADR-011 D2's reading of I2 and adds one named source, as ADR-017 did. | A tenant chosen by the caller |
| **D5 · lookup** | One new allow-listed policy: `scoped_token_lookup FOR SELECT TO nava_app USING (token_hash = <transaction-local setting app.token_hash>)`. It shows **only the row whose token the caller holds**, never the table. Everything after it runs under `app.tenant_id`. | A cross-tenant read of the token table, which `USING (true)` would allow |
| **D6 · rights (C11.4)** | Effective right = token scopes ∩ installation scopes ∩ tenant rules. On record routes the tenant rules are the entity type's ACL and field masks, which can name the app's principal. Config routes have no ACL today, only "tenant admin"; there the admin's grant on the installation **is** the rule. `RequireTenantAdminTx` stays unchanged and always refuses an app. | A scope that grants more than the tenant did |
| **D7 · scope gate** | Each API operation open to apps carries `x-nava-app-scope: <scope>` in the OpenAPI file, like `x-nava-external`. **No marker means 403 `app_not_allowed`**; a missing scope means 403 `insufficient_scope`. The gate applies to every scoped token, whatever kind of principal it runs as. | A new route being open to apps by accident |
| **D8 · scopes in v1** | `entity_type:read`, `records:read`, `records:write`, `number_format:read`, `number_format:write`. None implies another. Publishing a definition, re-publishing linked types, access rules, installations and tokens have **no** scope (C11.5). | A format app changing a ticket type |
| **D9 · attribution (C12)** | One function derives `source` and `source_ref` from the resolved principal: kind `app` gives `source = 'plugin'` and `source_ref = <installation id>`. An architecture test forbids API handlers from setting `SourceUser` directly. `actor_principal_id` is the app's real `principals` row. | A forged or missing app name in the audit log |
| **D10 · token shown once** | The plaintext is in the 201 response only, with `Cache-Control: no-store`. **The idempotency store must not keep it:** today it stores response bodies for replay. A replay returns the same token id with `token: null`, and the admin rotates. | A live key sitting in `idempotency_keys` |
| **D11 · token format** | `nava_app_<tenant address label>_<secret>_<checksum>`. The label is ADR-011-A1's random per-tenant label. ADR-021's router needs it, because this token names no organization. The hash covers the whole string, so a changed label matches nothing. The label routes and never selects the tenant. | Tokens that break when customers are spread over pods |
| **D12 · limits** | A request with an app token and an `Origin` header gets 403, because keys do not belong in browsers. Requests are rate-limited per installation inside the tenant's budget (default 50 %, as for embedding clients). Failed lookups have a per-network ceiling. At most 50 live installations per tenant (proposed). | One app using the tenant's whole budget. A flood of made-up tokens reaching the database |

### How this meets C11

| C11 point | Status |
|---|---|
| 1. One Keycloak client per (plugin, tenant), never shared | **Changed:** one *installation* per (app, tenant), with its own tokens. The purpose holds: no credential spans tenants or picks one |
| 2. Tenant from a binding, never from the request | **Met** by D4: a platform binding written only by the admin's install, under forced RLS |
| 3. The account is a `principals` row, a real foreign key for audit | **Met**, but install writes the row, not group sync |
| 4. Scope narrows, never grants | **Met** by D6 |
| 5. `number_format:write` does not imply definition publish | **Met** by D8 |

## 4. One token model

| | People, host backends | App | Epic 13 invocation | AI agent run |
|---|---|---|---|---|
| **Mechanism** | Keycloak JWT | `scoped_token` | `scoped_token` | `scoped_token` |
| **Audience** | `nava-api` | `api` | `capability` | `agent_tools` |
| **Runs as** | The person or service account | The app's principal | Open: Epic 13's D18. The row holds any principal of the tenant | The agent principal (ADR-012 D24) |
| **Lives** | 5 minutes, renewable | At most 90 days, rotated | Until the call's deadline | Until the run or attempt ends, at most 30 days |
| **Also checked per call** | Principal, tenant | Installation, principal, tenant | The same, plus the deadline | The same, plus run open, attempt current, tool and subject |
| **Minted by** | Keycloak | `nava-core`, on an admin's request | The worker, for that call | The worker, for that run |

ADR-012 keeps all its rules. Only the table changes: `agent_run_token` becomes `scoped_token` with `audience = 'agent_tools'` and its run columns, added by S41.

**Two rules the later stories inherit:**
- **A worker may mint only short-lived audiences.** Its INSERT policy excludes `api`, so a compromised worker cannot create a lasting app key.
- **A token minted for an event carries that event's causation id and depth**, and writes made with it inherit them (I9). Otherwise an app that reacts to its own writes loops forever.

## 5. Lifecycle

```mermaid
sequenceDiagram
  participant A as Tenant admin
  participant C as nava-core
  participant D as PostgreSQL
  participant P as App
  A->>C: POST /app-installations (name, scopes)
  C->>D: One transaction - principal, installation, token hash, audit
  C-->>A: 201 with the token, shown once
  A->>P: Admin puts the token in the app
  P->>C: API call with the token
  C->>D: Find the row by hash, then check it under the tenant
  C-->>P: Result, limited by scope and access rules
  A->>C: DELETE /app-installations/{id}
  C->>D: One transaction - state uninstalled, principal off, audit
  P->>C: Next API call
  C-->>P: 401 invalid_token
```

| Event | What happens | When the token stops |
|---|---|---|
| **Issue** | On install, or `POST …/{id}/tokens`. At most 2 live tokens per installation. Expiry is mandatory: at most 90 days, which is also the default | – |
| **Rotate** | A new token is issued. The old one ends after an overlap of 0 to 7 days (default 24 hours). Use 0 for a leak | End of the overlap |
| **Revoke one token** | `DELETE …/{id}/tokens/{token_id}` | Next request |
| **Reduce scopes** | `PUT …/{id}`. The installation's scopes are read on every call | Next request, for that scope |
| **Disable or uninstall** | One transaction sets the installation's state. **Every token of the installation fails, invocation tokens included**, because each check reads that state. No token rows need updating | Next request: 401 |
| **Tenant suspended** (ADR-016) | The resolver reads `tenants.state`. Tokens are kept and work again on reactivation, unless expired | Next request: 403 `tenant_suspended`. An unknown, expired or revoked token still gets 401 |
| **Tenant offboarded** (ADR-022) | Both tables are `delete: rows`; tokens are excluded from the export. There is nothing in Keycloak to clean up | From `closing`: 401 |

**How quick is "next request"?** A request that has already passed the check finishes, so the delay is one request's running time. A long platform-run handler is checked again on every call it makes to us. By comparison, a Keycloak token would also stop on the next request for API calls, because we check the database there too, but its client would remain in Keycloak to be cleaned up.

## 6. Data model (for Postgres review)

Both tables have `ENABLE` and `FORCE` RLS, one policy per command, and `tenant_id` leading every key except the token hash.

| Table | Columns and keys |
|---|---|
| **`app_installation`** | PK `(tenant_id, id)`. `app_key`, `display_name`, `scopes text[]`, `state`, `rate_limit_share`, `version`, `installed_by`, timestamps. `principal_id` with a constant `principal_kind = 'app'` and FK to `principals (tenant_id, id, kind)`, as `external_identity` does. Unique `(tenant_id, app_key)` where not uninstalled. Audit commit check, new subject type `app_installation` |
| **`scoped_token`** | PK `(tenant_id, id)`. **`UNIQUE (token_hash)`**, 32 bytes. `audience`, `principal_id` (FK), `installation_id` (nullable FK), `scopes text[]`, `created_at`, `expires_at NOT NULL`, `revoked_at`. CHECKs: `api` requires an installation; `expires_at` within 90 days of `created_at`. Index `(expires_at)` for purge |

**Changes to existing objects**
- `principals_kind_check` admits `app`. `keycloak_user_id` is NULL exactly for `external` and `app`.
- `nava_app` may insert and update `principals` rows of kind `app` only.
- **Group sync must not see app rows.** Its policies say `kind <> 'external'` today. They become `kind IN ('user', 'integration')`; otherwise sync treats every app as a missing person and disables it within one cycle.
- `group_members` and `org_unit_members` refuse kind `app`.
- `nava_purge` deletes tokens 24 hours after `expires_at`. The audit log refers to the installation, so no history is lost.
- `tenants.address_label` (ADR-011-A1) is not in the schema yet. Whichever story lands first adds it, exactly as A1-1 specifies.

**Code changes that fail closed until made:** `externalGate`, `clientgate` and `authz.mayPlan` all refuse an unknown kind. Each gains an explicit `app` case. **Risk:** other code tests `Kind != external` and so treats an app as staff. The implementing story reviews every such test; there are about 30 uses of the constant outside the tests.

## 7. Interfaces to other work

| Work | Interface | Not decided here |
|---|---|---|
| **TICK-1325** · secrets port | Our tokens are *inbound*: only a hash is kept, so they need no secrets port and no encryption key. Outbound secrets may reference `app_installation (tenant_id, id)`. **Resolving one for an app must first check that the installation is enabled** | Storage, keys, rotation, and deletion of an app's outbound secrets on uninstall |
| **TICK-705** · sandbox | **The token never enters guest code.** The host attaches it to each host call | Engine, limits |
| **TICK-706** · Apps platform | An installation carries `app_key` and scopes. A later manifest supplies them, and the admin still approves | Manifest, catalogue, events |
| **TICK-16** · Epic 13 | Uses audience `capability`, the same resolver and the same scope gate | D18 (who a function runs as), quotas, SDK |
| **TICK-684** · S20 | Unblocked once the ADR is accepted. Its `source_ref` becomes the installation id, not a client id | – |

## 8. Options considered

| Option | Result | Why |
|---|---|---|
| **A. `scoped_token` for all three** | **Recommended** | One transaction per lifecycle step. One place to revoke. ADR-012 already chose this kind of token for runs |
| **B. Keycloak client per installation, own tokens for runs** (C11 as written) | Runner-up | Needs least new authentication code, and the long-lived secret goes only to the login server. It loses because a self-service install would span two systems and can fail halfway. The API, or a new service, would need the right to manage Keycloak clients, which in Keycloak is not limited to one tenant's clients (**unverified**). A new app would wait up to 5 minutes for group sync. ADR-007 also put self-service clients out of scope. It still leaves two mechanisms |
| **C. Keycloak for all three, by token exchange** | Rejected | ADR-012 already rejected it for runs: no per-run claims and no revocation |
| **D. Tokens we sign ourselves, no database row** | Rejected | We would have to run signing keys, and revocation still needs a database read on every call |
| **E. Reuse kind `integration`** | Rejected | Host backends can belong to groups, including the admin group. Audit could not tell an app from a host backend by kind |
| **F. App key used only to fetch a 15-minute token** | Deferred | Keeps the long-lived key out of normal traffic, but adds an endpoint and a second token per app. Revocation is equally quick. Trigger: Q1, or the first leaked key |

**What would change my mind on A over B:** a requirement that apps sign in through the customer's own identity provider, or a Security finding that a 90-day bearer key is unacceptable even with option F.

## 9. Risks and unverified assumptions

| # | Accepted risk | Owner | Revisit when |
|---|---|---|---|
| **R1** | A leaked app key works until revoked, for at most 90 days, in one tenant and within its scopes. Same class as AR-TICK-792-02 | Security reviewer | First leak, or a scope that can change access |
| **R2** | An access policy open to everyone in the tenant also admits an app that holds the matching scope. Host backends behave this way today | Security reviewer | Q2 |
| **R3** | An *external* app that reacts to our events starts a new causation chain, so I9 cannot stop its loop. Only its rate limit does | Solution Architect | TICK-706 delivers events to outside apps |
| **R4** | An app stops when its key expires unnoticed. The API shows `expires_at`; there is no reminder in v1 | Technical Lead | First outage from an expired key |

| # | Unverified | How to settle it |
|---|---|---|
| **U1** | The D5 policy shows exactly one row, uses the unique index, and behaves the same through PgBouncer in transaction mode | Functional spike, no CPU slot. **Before the ADR** |
| **U2** | The check costs about as much as the client gate (3.2 ms p95 budget) | `Performance pending`, inside the story; needs a CPU slot. A miss would not change the tables |
| **U3** | Inserting one row per Epic 13 invocation is affordable | `Design spike` before Epic 13 is planned: a miss would change that audience's storage. It does not affect apps |
| **U4** | `member_of` in an access policy accepts an app's principal id. The document format takes user ids; whether publish checks the kind was not read | Read the publish check; one test |
| **U5** | Keycloak cannot limit client management to one tenant's clients (used against option B) | Keycloak 26.8 docs |

## 10. Acceptance tests

| # | Test | Catches |
|---|---|---|
| **CI-P1** | Tenant A's app token with a forged tenant header, and with B's id in the body → `StoredUnderA` *(ADR-005 §5)* | I2 broken |
| **CI-P2** | A token with only `number_format:write` tries to bump a type's pinned version, link a format or re-publish linked types → 403, nothing written *(ADR-005 §5)* | C11.5 |
| **CI-P3** | A's token on B's record, format or installation id → the same 404, byte for byte, as an unknown id | Existence leak |
| **CI-P4** | As `nava_app` with no tenant set: no hash setting → 0 rows; one hash → exactly that row. As tenant A: none of B's token rows | D5 too wide |
| **CI-P5** | Revoke, disable, uninstall, reduce scopes, suspend: the **next** request is refused on a second replica too. Reactivating restores; reinstalling does not | A cache. Old rights revived |
| **CI-P6** | Every operation without a marker refuses an app token, generated from the OpenAPI file. Each marked one refuses a token without its scope | A route opened by accident |
| **CI-P7** | Group sync runs a full cycle: the app's principal stays enabled. Adding an app to a group is refused by the database | Sync disabling apps. Admin rights through a group |
| **CI-P8** | An app write has `source = 'plugin'`, `source_ref` = the installation and a real `actor_principal_id`. `source` in the body changes nothing | C12 |
| **CI-P9** | After install and rotate, the plaintext token is in no table (`idempotency_keys` included), log or trace. A replay returns `token: null` and creates nothing | D10 |
| **CI-P10** | A changed label, a wrong checksum, an expired token and an unknown one → the same 401. An `agent_tools` token on `/api/v1` and an `api` token on another surface → 401 | Audience confusion |
| **CI-P11** | An app, a host backend and a non-admin each try to install an app or mint a token → 403 | An app extending itself |

**API scenarios**

| Operation (under `/api/v1/app-installations`) | Scenarios besides 401 and 403 |
|---|---|
| `POST /` | 201. 422 for an unknown scope. 409 if already installed, or over the limit. Invalid input writes nothing. A replay writes once |
| `GET /`, `GET /{id}` | 200, never a token or hash. 404 for another tenant's id |
| `PUT /{id}` | 200. 412 stale and 428 missing `If-Match`. 422. 404. One audit row |
| `DELETE /{id}` | 204. 404. A replay changes nothing |
| `POST /{id}/tokens` | 201 once. 409 if two tokens are already live. 422 above 90 days. 404 |
| `DELETE /{id}/tokens/{token_id}` | 204. 404. A replay changes nothing |

## 11. Questions for reviewers

| # | Question | For | My default |
|---|---|---|---|
| **Q1** | Is a 90-day bearer key acceptable for v1, or is option F required now? | Security & Multi-Tenancy Reviewer | Acceptable |
| **Q2** | Should an app get only policies that name it, rather than also those open to everyone (R2)? | Security & Multi-Tenancy Reviewer | Same as host backends, and say so on the install screen |
| **Q3** | When a tenant requires two people for access changes (ADR-012-A1), should installing an app or widening its scopes need two as well? | Security & Multi-Tenancy Reviewer | Not in v1; it is audited |
| **Q4** | Can you break D5, or settle U1 by spike? | Technical Architect | – |
| **Q5** | One `scoped_token` table for rare long-lived rows and frequent short-lived ones, or two tables behind one resolver? | Postgres & Data Modeling Specialist | One table; decide again on U3's result |

Nothing here needs the owner: no new vendor, cost or service.
