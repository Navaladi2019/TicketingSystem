---
type: adr
id: ADR-025
title: "An installed app gets its own account and its own limited key; one key format serves apps, customer functions and AI agents"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-703)
issue: TICK-703
rfc: RFC-048 rev 1 (docs/adr/ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-001-A8-app-key-as-tenant-source]] (I2, A.3); [[ADR-005-A1-app-principal-contract]] (C11, C12); [[ADR-012-E3-run-token-carries-tenant]] (D6); [[ADR-012-A2-app-keys-need-second-admin]] (A1-6, A1-8, A1-12)"
evidence: "docs/adr/ADR-025/spikes/ (PostgreSQL 16.10, PgBouncer, and today's classifier and planner); docs/adr/ADR-025/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES; re-check APPROVE, on the condition of D16 and CI-P15, which the CTO confirmed); CTO (put D16 in, accepted the departure from ADR-005 C11, signed off two purge policies)"
---

# ADR-025: App principal and scoped tokens

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check. The Technical Architect, the Postgres & Data Modeling Specialist and Security approve; Security's one condition, D16 and CI-P15, was checked by the CTO. Nothing is built yet.

> **Corrected by [ADR-012-E7](ADR-012-E7-approve-from-our-own-application.md)** (ACCEPTED, 2026-12-26). D2 and D15: install, issue, rotate, adding a scope and re-enabling are refused through a host application. Revoke, disable, uninstall and removing a scope stay open.

> **Amended by [ADR-026](ADR-026-apps-platform.md)** (ACCEPTED, 2026-12-26). D2: an installation can also hold an app's code version and settings, and records whether it ever had a `records:*` scope. D16: new code or changed settings of such an app need a second admin too. R3 is settled as bounded, not detected: at most 20 runs an hour of one handler on one record. No event goes to an app that runs elsewhere.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: all hold, with one gap in I9 (causation depth, R3).

> **Amended by [ADR-029](ADR-029-support-access.md)** (2026-12-26). D3: the token format gains the audience `support`, prefix `nava_sup_`, with its own table.

> **Amended by [ADR-007-A3](ADR-007-A3-operators-create-no-ticket-sign-in.md)** (ACCEPTED, 2026-12-27). D2: installed apps are the only way a tenant's own program signs in, and AI agents and webhook addresses act as installations too. D3: an agent's installation never has an app key. S92 flags live keys whose issuer is no longer an enabled administrator.

> **To be amended by [ADR-007-E4](ADR-007-E4-agents-before-app-keys.md)** (PROPOSED, 2026-12-31). D2, D3 and the tables of RFC-048 §6: an installation is marked `app` or `agent`, and the database refuses a key for an agent. The agent part ships before the keys.

## In plain words

- **What changes:** an app that a customer installs gets its own account in that customer's workspace, with its own limited permissions and its own key.
- **Why:** today only people, and server accounts that our operators register, can call us. An installed app has no identity, so it can't be limited, named in the history, or switched off on its own.
- **What you'll see when it's done:** an admin installs an app, ticks what it may do and gets a key, shown once. What the app does appears in the audit log under the app's name. The app sees no tickets until an access rule names it. By default, naming it needs a second admin, and so does any later key that can read tickets. Switching the app off stops its key on the next request.
- **Codes used below:**
  - **Principal** = the account a request runs as. **Installation** = one app installed for one customer. **Tenant** = one customer. **ACL** = the tenant's access rules; `member_of` is the condition in a rule that lists groups and users, and a `ref` is a named condition that rules share.
  - **Scope** = one permission on a key. **`records:*`** = `records:read` and `records:write`. **Config route** = an API call that changes settings, such as number formats, not records.
  - **RLS** = the database's own tenant filter. **Two-person rule** = the tenant setting under which a change that widens access needs a second admin (on by default); its **classifier** decides whether a change widens or narrows access.
  - **Run token** = the key [ADR-012](ADR-012-ai-in-workflows.md) gives an AI agent for one run. **Epic 13** (TICK-16) = customers' own functions calling us. **Host backend** = a server account that our operators register in Keycloak, our login server. **Group sync** = the job that copies accounts from Keycloak.
  - **Audience** = which of our interfaces a key works on. **Causation chain** = the record of which event led to which write; I9 uses its depth to stop loops. **Planner** = the code that turns access rules into a database filter. **Field masks** = rules that hide single fields. **Staff code path** = the checks used for a customer's own employees, unlike `external` people (the customer's customers). **`integration`** = the account kind of a host backend. **Worker** = our service that runs background steps. **Address label** = a random name per tenant, used to route a call to the right copy of the platform ([ADR-011-A1](ADR-011-A1-customer-labels-in-addresses.md)). **Policy allow-list** = the database rules allowed to look across tenants.
  - **S20** = the story for apps that make number formats. **TICK-705** = the choice of an engine for customers' code ("guest code"). **TICK-706** = the design of the apps platform.
  - **C11, C12** = conditions for plugins in [ADR-005](ADR-005-record-numbering.md). **A1-*n*** = decisions of [ADR-012-A1](ADR-012-A1-ai-drafted-access-two-person.md). **CI-P*n*** = acceptance tests. "App" and "plugin" mean the same thing.

**What is normative.** This file and its four amendments ([ADR-001-A8](ADR-001-A8-app-key-as-tenant-source.md), [ADR-005-A1](ADR-005-A1-app-principal-contract.md), [ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md), [ADR-012-E3](ADR-012-E3-run-token-carries-tenant.md)), plus [RFC-048](ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md) §3 (operations per scope), §5 (lifecycle), §6 (tables, grants, policies) and §10 (tests CI-P1 to CI-P13). Where they differ, this file wins.

## Decision

| # | Decision |
|---|---|
| **D1 · kind** | New principal kind **`app`**, one principal per installation. No Keycloak id and **no groups**: the database refuses membership, so an app can never be an admin. Elsewhere it takes the staff code path, under the ACL and field masks. |
| **D2 · installation** | Table `app_installation`: app key, name, principal, scopes, state (`enabled`, `disabled`, `uninstalled`), `version`, `installed_by`. Install and key routes check for a tenant admin **and** `kind = 'user'`. Reinstalling makes a new installation and a new principal, so old rules don't revive. |
| **D3 · one token format** | Apps, Epic 13 and agent runs share the format, the resolver and the scope gate. Each has its own table; `scoped_token` holds app keys only, each with **`issued_by`**: the person who issued it, or the installer for the install key. Each surface accepts exactly one audience. People and host backends keep Keycloak tokens. |
| **D4 · tenant** | The token carries a tenant id that only says **whose rows to look in**. The tenant is the one on the row found there by the hash of a secret we issued. Headers, body and path are never read for it. |
| **D5 · lookup** | One statement, in one tenant transaction, joins token, installation, principal and tenant. It runs under the normal tenant policy; no lookup policy is added. Nothing is cached. |
| **D6 · rights** | On record routes: key scopes ∩ installation scopes ∩ ACL and masks. On config routes there is no tenant rule to intersect, so key scopes ∩ installation scopes **is** the right. |
| **D7 · scope gate** | An API operation is open to apps only if it carries `x-nava-app-scope` in the OpenAPI file. No marker: `403 app_not_allowed`. Scope missing: `403 insufficient_scope`. |
| **D8 · scopes in v1** | `entity_type:read`, `records:read`, `records:write`, `number_format:read`, `number_format:write`. None implies another. Publishing definitions, access rules, installations and keys have no scope. |
| **D9 · attribution** | The server derives `source = 'plugin'` and `source_ref = <installation id>` from the credential, never from the request or the kind. The actor is the app's real `principals` row. |
| **D10 · shown once** | The key is in the 201 response only. The idempotency store keeps a copy with `token: null`, so a replay never returns the key. |
| **D11 · format** | `nava_app_<address label>_<tenant id>_<secret>_<checksum>`, with a 256-bit secret. The hash covers everything before the checksum. |
| **D12 · limits** | An app token with an `Origin` header gets 403. Each installation is rate-limited inside the tenant's budget (default 50 %). Failed lookups have a per-network ceiling. At most 50 live installations per tenant. |
| **D13 · an app must be named** | For kind `app`, an access policy counts only if it **names** that app: a `member_of.users` entry with the app's principal, **outside any `not`, after `ref`s are expanded**. The planner enforces it for every op. |
| **D14 · naming an app is widening** | The classifier treats a policy that names an app as covered only by an old policy that already named **that** app. **"Names" has exactly D13's meaning**, and one function answers it for both. If the tenant's app ids are unknown, every user id is treated as an app. |
| **D15 · every key change locks and is audited** | Issue, rotate and revoke go through **one shared function**. It first runs `UPDATE app_installation SET version = version + 1`, then counts live keys (at most 2), then writes one audit entry. Install takes a per-tenant advisory lock before it counts installations. **Limit:** the database demands the audit entry only because of that `UPDATE`. Code that skipped both would commit, so CI-P14 tests the real routes. |
| **D16 · a records key needs two people** | Security's text, word for word, below. |

### D16

> Where the tenant requires two people for access changes, these need an approved change request:
> 1. issuing or rotating a key that carries any `records:*` scope, except the key made at install;
> 2. adding a `records:*` scope to an installation.
>
> They use ADR-012-A1's change requests and its approver checks (A1-8), with a new request kind. An approval names the installation, scopes and requester, expires, and works once. A key's scopes are fixed when it is issued and never exceed the installation's.

- **Why:** D13 and D14 make a second admin agree that *the app* may read HR cases. Without D16, an admin who is hidden from those cases could then issue themselves a key for that app and read them, alone.
- **Why the install key is exempt:** no rule can name the app yet, so that key reads no records. Its holder is known: **the approval screen for a rule that names an app must show `installed_by`**. By the CTO's addition, it also lists who issued each live key with a `records:*` scope, and any approved but unused request for a key, with its requester.
- **Why it applies before any rule names the app:** otherwise an admin could take a key while the naming request is pending, and the approver wouldn't know.
- **Still one person:** revoke, disable, uninstall, removing scopes, and keys with no `records:*` scope. The number-format app of S20 is unaffected.
- **Cost:** replacing a leaked records key needs a second admin. Revoking it doesn't, so the leak stops at once and the app waits. In a planned rotation the old key can stay valid for up to 7 days, so the app needn't wait. For a tenant with one admin, an operator can turn the setting off.

[ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md) holds the mechanism and shows how each clause is met.

```mermaid
sequenceDiagram
  participant R as Admin 1
  participant C as nava-core
  participant B as Admin 2
  R->>C: Issue a key with records:read
  C-->>R: 409 second_approval_required, nothing written
  R->>C: File a change request
  B->>C: Approve it (no key is made or shown)
  R->>C: Issue the key, citing the request
  C-->>R: 201, key shown once, request used up
```

## Context it rests on

- **C11 is changed openly.** ADR-005 asked for one Keycloak client per plugin and tenant. We use one *installation* per app and tenant, with our own key. Its purpose holds: no credential spans tenants or picks one. The CTO accepted this after Security approved D4 and D5.
- **Today's classifier isn't enough for apps.** Adding "old rule **and** names the app" counts as narrowing today, though the app goes from nothing to those records. In Security's model of 1,500 random rule changes, today's classifier let an app gain access in 180 changes it called narrowing. With D14 it was 0. The model covers reads on state rules, not masks or org units.
- **The lookup held up under attack,** directly and through PgBouncer: a relabelled token, a reused connection, and another tenant's exact hash each gave 0 rows. It uses an index scan, 12 buffers for the whole check.

## Consequences

- Two new tenant tables. `principals` accepts kind `app`, and group sync's policies narrow to `user` and `integration`, no later than the first app row.
- `scoped_token.issued_by` is added to the RFC's table: required, set by the server from the caller, a foreign key to `principals` with `tenant_id`, and no UPDATE grant.
- Two new entries on the policy allow-list, signed off by the CTO: `scoped_token_purge_select` and `scoped_token_purge`. Any other needs a new sign-off.
- S20 is unblocked: `number_format:write` needs neither an access rule nor D16. TICK-705 must keep the key out of guest code. TICK-706 must settle R3 before it delivers events to outside apps.
- **Workers mint only short-lived tokens** and get no grant on `scoped_token`. A token minted for an event carries that event's causation id and depth (I9).
- The story checks by hand 21 places that send any kind but `external` down the staff path ([Technical Architect's list, TA-7](ADR-025/critique/technical-architect-round1.md)) against D1's rule, and measures the check's cost (budget 3.2 ms p95; label `Performance pending`).
- `tenants.address_label` (ADR-011-A1) isn't in the schema yet. The first story that needs it adds it.

## Acceptance tests

CI-P1 to CI-P13 are in RFC-048 §10. Changed or new here:

| # | Test |
|---|---|
| **CI-P12**, added case | A rule that names the app only inside a `not`, or through a `ref`, gets the same answer from the planner and the classifier |
| **CI-P14**, changed | Through the **real routes**, each issue, rotate and revoke raises `version` by exactly one and writes exactly one audit entry. Two issues at once with one live key: one succeeds, one gets 409. The same for the installation limit. With D15's `UPDATE` but no audit entry, COMMIT fails |
| **CI-P15**, new | An admin hidden from the records issues a key, rotates one, and adds `records:read`, alone, on a named app. Each returns `409 second_approval_required` and writes nothing. An approval used twice is refused. Revoke works alone. **CTO's added case:** the request for a rule that names an app lists who issued each live records key, and each approved but unused key request with its requester. A revoked or expired key, and a used or expired request, are not listed |

## API test scenarios

Under `/api/v1/app-installations`. Every operation also has 401, 403 for a non-admin, a host backend in the admin group and an app, and 404 for another tenant's id.

| Operation | Scenarios |
|---|---|
| `POST /` | 201 with the key once, with or without `records:*`. 422 unknown scope. 409 already installed, or over the limit. Invalid input writes nothing. A replay writes once and returns `token: null` |
| `GET /`, `GET /{id}` | 200, never a key or hash |
| `PUT /{id}` | 200. Changes scopes, or `state` to disable or enable. 412 stale and 428 missing `If-Match`. 422. Removing a scope: one person. Adding `records:*`: `409 second_approval_required`, nothing written; 200 with an approved request. One audit entry |
| `DELETE /{id}` | 204, one person. A replay changes nothing |
| `POST /{id}/tokens` (issue, rotate) | 201 once. 409 with two live keys. 422 above 90 days, or a scope the installation lacks. With `records:*`: `409 second_approval_required`; 201 with an approved request; 409 if that request is used, expired, or for another installation, scope set or requester |
| `DELETE /{id}/tokens/{token_id}` | 204, one person. A replay changes nothing |

Change-request operations: see ADR-012-A2.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | A leaked key works until revoked, at most 90 days, in one tenant and within its scopes | Security & Multi-Tenancy Reviewer | First leaked key, or a scope that can change access |
| **R3** | An outside app that reacts to our events starts a new causation chain, so I9 can't stop its loop; only its rate limit does. No event reaches an outside app today | Solution Architect | TICK-706, before it delivers any event |
| **R4** | An app stops when its key expires unnoticed. With D16, renewing a records key also waits for a second admin. The API shows `expires_at`; there is no reminder in v1 | Technical Lead | First outage from an expired key |
| **R5** | A key keeps working after the admin who installed the app leaves. The list shows `installed_by`, and `issued_by` and `last_used_at` per key | Security & Multi-Tenancy Reviewer | A tenant asks for keys to end with their installer |
| **R6** | Whoever holds a key can read the tenant's id from it. The id grants nothing | Security & Multi-Tenancy Reviewer | A tenant id becomes secret anywhere |

R2 is closed by D13. Two cases stay as they are for people: a ticket type's **first** access version needs no second admin, even if it names an app, and a tenant may turn the two-person rule off.

## Rejected options

| Option | Why |
|---|---|
| Keycloak client per installation (C11 as written; runner-up) | Install would span two systems and could fail halfway. The customer-facing API would need rights to manage Keycloak clients. A new app would wait up to 5 minutes for group sync |
| Keycloak for all three, by token exchange | No per-run claims and no revocation (ADR-012) |
| Signed tokens with no database row | We would run signing keys, and revocation still needs a database read |
| Reuse kind `integration` | It can join groups, the admin group included, and audit couldn't tell the two apart |
| A key used only to fetch a 15-minute token | A long-lived key still exists to steal. Trigger: the first leaked key |
| Look up by hash alone, through an extra policy (rev 0) | A policy outside the tenant rule, and a unique key without `tenant_id` |
| One table for all three audiences (rev 0) | Workers would need INSERT on the table of 90-day keys |
| Accept as a risk that one admin can take a records key | It walks around D13 and D14 (Security; CTO ruling) |

**What would change the choice:** apps must sign in through the customer's own identity provider, or the first leaked key.

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost): an admin can install, limit and remove an app. Today each machine account needs one of our operators.
2. **Pain points:** avoids CP-SF-06 (permissions broadened unnoticed): installing an app opens no records, and naming it or taking a records key needs a second person. Risks repeating none.
3. **Measured by:** CI-P5, CI-P12 and CI-P15 (planned).
4. **Parity:** I1–I9 unchanged, except that I2 names one more tenant source that we write ourselves ([ADR-001-A8](ADR-001-A8-app-key-as-tenant-source.md)).
