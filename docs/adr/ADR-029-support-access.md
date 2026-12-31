---
type: adr
id: ADR-029
title: "Support staff read a customer's data only with that customer's approval, for a limited time, and every read is logged"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-40)
issue: TICK-40
rfc: RFC-054 rev 1 (docs/adr/ADR-029/rfc/RFC-054-support-access.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "ADR-001 I2 (one more tenant source); ADR-004 R2 and R12 (audit words, nava_onboard policies on audit_log); ADR-004-A3 A3-4 and A3-12 (one more platform subject); ADR-016 D12 (operators' realm: name and email in the token, locked profile, account console closed); ADR-025 D3 (one more kind of key)"
evidence: "docs/adr/ADR-029/spikes/ (PostgreSQL 16.10); docs/adr/ADR-029/critique/ (with the Keycloak 26.8.1 spike)"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE; Security's two conditions, that the name is locked too and that the lock is proven or replaced by the fallback, are in D3a); CTO (rulings on locks, times, rights, routes and D11)"
---

# ADR-029: Human support access to tenant data

**Status: ACCEPTED, 2026-12-26**, by the Solution Architect, after the comprehension check. The Technical Architect, the Postgres & Data Modeling Specialist and Security approve; Security also confirmed the risk ratings below. No tie-break was needed. Nothing is built yet.

> **Amended by [ADR-016-A1](ADR-016-A1-operator-service-least-access.md)** (ACCEPTED, 2026-12-27). The runbook for a removed operator also restarts `nava-directory`.

> **See also [ADR-007-A3](ADR-007-A3-operators-create-no-ticket-sign-in.md)** (ACCEPTED, 2026-12-27). A3-6: support access is the only approved way for an operator to get a credential that reads a tenant's tickets. Its test CI-N4 joins S101's kit. This decision is unchanged.

> **Proposed amendment [ADR-031](ADR-031-restore-an-administrator.md) (PROPOSED 2027-01-01, not in force).** D13: how a tenant gets an administrator again. D3 and D10: until 7 days after that, only administrators from before can approve support access.

> **Invariants source.** The project description defines no invariants. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9, which the CTO ruled is the right source. I2 is amended; the others hold (table below).

## In plain words

- **What changes:** a member of our team can look at a customer's tickets, but only after an administrator of that customer approves the request. Access ends by itself within hours, and the customer can end it at any moment.
- **Why:** today our team has no approved way to see what a customer sees, so support means screenshots and guesses. The shortcut, a database login that ignores the walls between customers, is forbidden.
- **What you'll see when it's done:** in our team's console, a support person asks for access and gives a reason. The customer's administrator sees who is asking, why and for how long, picks the ticket types, and approves. The support person can then look but not change anything, with a countdown to the end of the access. The customer has a list of every page they opened. Once **End access** has gone through, no further page is sent.

**Terms used below, for engineers.** The rest of this record is written for them; the [explainer](ADR-029-explained.html) covers the same decision without these terms.

- **Tenant** = one customer. Its **state** is `provisioning` (being set up), `active` or `suspended` (switched off by us, data kept). **Entity type** = what the console calls a ticket type. **Operator** = a member of our team, signed in through a separate login area, the **operators' realm** `nava-operators`, in Keycloak, our login server ([ADR-016](ADR-016-operator-tenant-management.md) D12). **Approver** = the tenant administrator who approves. **Customers' realm** = `nava`, where tenants' people sign in.
- **Grant** = one request and its approval. **Session** = one sign-in under a grant; a grant can have more than one. **Release** = the last check before an answer leaves the server (D7). **Entry check** = the checks at the start of every request (D6).
- **`nava-core`** = the API customers use; **`nava_app`** = its database role. **`nava-onboard`** = the service operators use; **`nava_onboard`** = its database role. **`NAVA_OPERATORS`** = its setting that lists who is an operator.
- **ACL** = the tenant's access rules. **Mask** = a rule that hides one field. **Scope** = a group of read operations the operator asks for ("What is open in v1"); the approver accepts or refuses the request as a whole and picks the entity types. **Planner** = the code that turns the ACL into a database filter. **RLS** = the database's own tenant filter. **Principal** = the account a request runs as; its **kind** says what sort: `user` (a person at the tenant), an app, an outside user and so on. **Outside user** = someone who isn't the tenant's staff, for example the tenant's own customer ([ADR-017](ADR-017-outside-users.md)). **`authz.decide`** = the code that answers "is this an administrator?".
- **`InTenantTx`** = the Go function through which all tenant data is read and written; it sets the tenant for the database's filter. **`AllocTx`** = its variant that hands out ticket numbers, so it always writes. **Tenant source** = something we trust to say which tenant a request belongs to.
- **Our own console** = the web page we serve to customers, as opposed to a **host application** = another company's web page that embeds our widget. **Client gate** = the check of which application a token was issued to.
- **Audit log** = the tenant's own tamper-evident log ([ADR-004](ADR-004-audit-log.md)). **Platform log** = our team's log, which tenants can't read ([ADR-004-A3](ADR-004-A3-platform-audit-sink.md)). A log entry's **subject** = the kind of thing it is about.
- **I1–I9** = the ground rules in ADR-001. **CI-S*n*** = tests. **V*n*, W*n*** = cases from our trial runs on a real database ([spikes](ADR-029/spikes/README.md)). **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md). **TICK-1731** = the story that limits what a takeover of `nava-onboard` can reach.

**What is normative.** This file, plus [RFC-054](ADR-029/rfc/RFC-054-support-access.md) §8 (tests CI-S1 to CI-S12 and API scenarios). Where they differ, this file wins. Decision numbers match the RFC, so the reviews can be followed.

## Decision

| # | Decision |
|---|---|
| **D1 · grant** | Tenant table **`support_grant`**. *Request:* operator (issuer, subject, name, email), `reason_code`, `reason` (≤ 500 characters, shown to the approver), `reference`, `scopes`, `window_minutes`, `created_at`. *Decision:* `state`, `decided_by`, `decided_at`, `approved_minutes`, `entity_definition_ids`, `expires_at`. *End:* `ended_by` or `ended_by_operator`, `ended_at`. `version` serves `If-Match`. A CHECK ties the filled columns to the state. Expiry is computed, never a stored state. |
| **D2 · one named operator** | Only the operator named on the grant can open a session under it. |
| **D3 · who decides** | Approving needs all of: a tenant administrator; `kind = 'user'`; an admin membership older than the request; an email different from the operator's, where a missing email on either side counts as a match; and **our own console**. Every tenant route for grants refuses a token issued to a host application (`403 client_not_allowed`). One administrator is enough, because of D4. That holds even where a second administrator must confirm any change that widens access (the two-person rule, [ADR-012-A1](ADR-012-A1-ai-drafted-access-two-person.md)). Any administrator, and any operator, may end a grant. |
| **D3a · the operator's name and email** | Below. |
| **D4 · what is visible** | What the **approver** may read, with the same masks, narrowed to the approved entity types. The planner uses the approver's id and groups, read from our database on each request. The principal has a new in-memory kind, `support`, and carries the operator in a separate field. The planner admits `support` for reads only. **`authz.decide` refuses it**, so it never passes an administrator check. The client gate accepts the reserved id `nava-support` only with this kind, and the reverse. |
| **D5 · read-only, twice** | (a) A route is open only if marked **`x-nava-support: <scope>`** in the OpenAPI file; otherwise `403 support_not_allowed`, before any handler runs. (b) With a support session, all three places where `InTenantTx` opens a transaction (`BeginTx`, `lazyTx.begin` and the first batch) open it `READ ONLY`, through one constructor. `AllocTx` returns an error. Only release may write, held to one package by an architecture test. |
| **D6 · session and key** | Tenant table **`support_session`** (`issued` → `live` → `ended`). `nava-onboard` creates it and returns a link that opens our own console, with a one-time code valid for 60 seconds. The operator reads the tenant's data there. `nava-core` swaps the code for a key in the format of [ADR-025](ADR-025-app-principal-and-scoped-tokens.md) D3, prefix `nava_sup_`, kept only in the browser's memory. We store hashes only. A session lasts at most 60 minutes and never past the grant. The tenant id inside the key only says whose rows to search for the key's hash; **the tenant is the one on the row found**, so a changed id finds nothing. The **entry check** runs on every request, uncached: session, grant, approver (a person, enabled, still an administrator) and tenant state `active`. Any failure is `401 support_session_ended`. |
| **D7 · release** | The answer is held in memory. One `READ COMMITTED` transaction then (1) locks the grant row, then the session row, both `FOR NO KEY UPDATE`; (2) **in a new statement**, repeats the entry check against `clock_timestamp()`; (3) writes the audit entry; (4) commits. **Only then are bytes sent.** Check failed, or `40001`: `401 support_session_ended`. Entry not written: `503 retry_later`. Over the size cap: `422 support_answer_too_large`; 4 MiB is a starting value, not measured. Every 200 and 404 from a handler goes this way. |
| **D8 · what the tenant sees** | In its own audit log, `domain = 'audit'`, `source = 'support'`: each change to a grant or session, and one **`read`** per released answer with operation, entity type, ids returned (at most 200, today's largest page; if the entry would be too large to store whole, the answer is refused), names of the filters used but not their values, status and `released_at`. The actor is `support:<operator subject>`, with the operator's name. `released_at` and `ended_at` are taken after the lock, and the console shows those. A **Support access** page shows pending requests, live access with **End access**, and history. |
| **D8a · our server logs** | For a support request, a log line carries the session id and the operator, never the approver as `principal_id`. |
| **D9 · our own log** | The platform log gains the subject `support_grant`: request, session opened (with who approved and when), and an end by an operator. |
| **D10 · the database enforces consent** | **Rights by column.** `nava_onboard` inserts the request columns except `created_at`, and updates only `state` and `ended_by_operator`. `nava_app` updates only `state`, `decided_by`, `approved_minutes`, `entity_definition_ids` and `ended_by`. On sessions, `nava_onboard` only inserts, without a key hash; `nava_app` updates `state` and `key_hash`.<br>**Triggers on every UPDATE.** Five moves pass: `nava_app` `pending→approved`, `pending→rejected`, `approved→ended`; `nava_onboard` `pending→withdrawn`, `approved→ended`. Every other role is refused, the owner included. The request never changes. The trigger sets `decided_at`, `expires_at`, `ended_at` and `version`; no caller can. No approval after 72 hours.<br>**Policies.** A session needs an approved, unexpired grant for the same operator. Inserting needs tenant state `active`; reading and ending also work while `provisioning` or `suspended`. An update of 0 rows is an error. No policy reaches across tenants: every operator call names one tenant, and there is no list of grants across all of them. |
| **D11 · limits** | Window 1, 4, 8 or 24 hours, default 4; the approver may shorten it. Pending requests lapse after 72 hours, and a tenant has at most 5, counted under an advisory lock. No renewal. Each session has its own request limit, and its requests also count against the tenant's limit, so support can't exceed what the tenant may use. The number is not set yet; it is measured when this is built. |
| **D12 · tenant states** | Filing, approving, opening and using access need an `active` tenant. A suspension stops access but doesn't end the grant. When a tenant leaves, the rows of both tables are exported, without hashes or the operator's email, and then deleted (`export: rows`, `delete: rows` in `db/tenant-tables.yaml`, [ADR-022](ADR-022-tenant-offboarding.md)). |
| **D13 · no administrator can approve** | **No approval, no access.** There is no emergency path. The customer first needs an administrator again, who then decides. How that is done is a separate story; no route does it today. See "When nobody can approve". |

### D3a: the operator's name and email

Operator tokens carry neither today, so D3's email check would refuse everyone, and the approver would see no name.

| Part | Rule |
|---|---|
| **In the token** | A client scope with mappers for email and full name, in the `defaultClientScopes` of **`nava-operator-cli` and `nava-operator-web` only**, never in the realm's defaults |
| **Locked** | The realm's user profile settings make **`email`, `firstName` and `lastName`** editable by administrators only (`edit: ["admin"]`), in both `deploy/keycloak/realm-nava-operators.production.json` and `deploy/compose/keycloak/import/realm-nava-operators.json`. Without the lock an operator can change their own email today, and could pose as a colleague |
| **Account console** | Closed on purpose: the realm's default role loses `manage-account` and `view-profile`, and `account-console` is disabled. Today it is closed only because a scope happens to be missing |
| **Installed realms** | An import doesn't change a realm that already exists. `tools/realm-upgrade` gains a step that applies all of the above, including to operators who already hold the default role. It is safe to repeat |
| **Missing name or email** | The operator can't file a request: `409 operator_profile_incomplete` |
| **Privacy** | The email is used only for D3. It is in no response, log, audit entry or tenant export |

**Tests that must pass before anyone relies on this** (they extend CI-S10):
1. An operator can change **none of the three** fields, through the account API, "update profile" or "update email". Only `email` has been tested so far.
2. A first sign-in with an empty email doesn't let the operator choose one. **Not tried yet.**
3. The account console and its API refuse an operator.
4. After the upgrade step, an existing realm gives the same results as a fresh import.

**Fallback, already accepted by Security:** if test 1 or 2 fails, each operator's name and email go into `NAVA_OPERATORS`, next to their id. Only whoever deploys can edit that.

### What is open in v1

| Scope | Operations |
|---|---|
| `config:read` | `listEntityTypes`, `getEntityType`, `getEntityTypeVersion`, `getEntityTypeCapabilities`, `listNumberFormats`, `getNumberFormat` |
| `records:read`, for the chosen types | `listRecords`, `getRecord`, `getRecordHistory`, `listRecordComments`, `listRecordTransitions`, `listRecordLinks` |
| Either | `GET /me` (adds a `support` object), `listPrincipals` (names for given ids, no search) |

**Closed:** everything else, and every write. The RFC also listed **`getEntityTypeAccess` and `getWorkflowDefinition`. They are out of v1** (CTO ruling): both need an administrator, and `authz.decide` stays strict. So support can't read a tenant's access rules or workflow definitions; the administrator can share them. Revisit at the first support case that can't be solved without one of them.

### One request

```mermaid
flowchart TD
  R["Request with a support key"] --> S{"Entry check: session, grant,<br/>approver and tenant all live?"}
  S -- no --> X["401 support_session_ended"]
  S -- yes --> G{"Route marked, scope granted?"}
  G -- no --> F["403 support_not_allowed"]
  G -- yes --> Q["Read in a READ ONLY transaction,<br/>as the approver, chosen types only"]
  Q --> L{"Release: lock grant and session,<br/>repeat the entry check. Still live?"}
  L -- no --> X
  L -- yes --> W["Write the audit entry, commit"]
  W --> B["Send the answer"]
```

Ending a grant or session updates a row that release locks, so the database puts the two in order: either the read is logged first, or access ends first and the answer is dropped.

## When nobody can approve

D13 is **option A** of the [note to the owner](ADR-029/rfc/owner-decision-no-consent.md). The owner is the person who decides cost and business trade-offs for the product; they haven't answered yet. The ADR doesn't wait: A grants nothing extra, and B (emergency access by two of our staff) or C (approval given in advance) could be added later by amendment.

Restoring an administrator is a separate story. No route does it for a live tenant today. Security's conditions for it: a Security review, a notice to the customer, and a waiting period before a restored administrator can approve support access. Otherwise two dishonest operators could restore an administrator they control.

## Context it rests on

- **PostgreSQL 16.10, simplified tables:** D10's rights, policies and triggers and D7's locks were tested together, 18 rule cases and 4 lock orders (V1–V18, W1–W4). The Postgres specialist re-ran them with the same results.
- **The database lock at release (D7):** with `FOR SHARE`, **End access** waited 13.1 s behind six overlapping releases held 4 s each. With `FOR NO KEY UPDATE` it waited 3.0 s.
- **Keycloak 26.8.1, the profile lock (D3a):** with it, all three self-service routes left the email unchanged. Without it, "update profile" changes it in the realm exactly as we ship it.
- **Not checked:** the real schema, PgBouncer, the 60-minute session CHECK on its own, the size cap, and D3a's tests 1 (names), 2, 3 and 4.

## Consequences

- Two tenant tables, no new database role, and no new cross-tenant policy. The checks on `audit_log` that list the allowed subjects and sources gain the new words. They go in `NOT VALID` and are validated in a second migration.
- **Support can't fix anything in a tenant.** The administrator makes the change in their own console, and the operator reloads the record under the grant to see the result. Write access would need its own principal and an approval per change. Revisit at the first case that couldn't be closed for this reason.
- **The runbook for removing an operator** is one task for whoever removes them. It disables their Keycloak account, restarts `nava-onboard` (it reads `NAVA_OPERATORS` only at start), finds their sessions in the platform log and ends those grants. Until the last step, R4 applies.
- **The support runbook** says that staff remove their own accounts at a customer after setup work (R9).
- **TICK-1731:** until it ships, D10 stops bugs in `nava-onboard`, not a takeover of it. That process also holds the `nava_app` password and a Keycloak secret, and can reach every tenant today, with or without this ADR (AR-TICK-1479-01).
- **Handbook** (Technical Lead): roles and grants, audit, Keycloak, operator pages, API reference, and a page for this ADR.

## API test scenarios

The operations and their scenarios are the second table in RFC-054 §8. They cover each documented status, invalid input writes nothing, a repeat writes once, and another tenant's id gives 404. **Added here:** `getEntityTypeAccess` and `getWorkflowDefinition` with a support key are `403 support_not_allowed`.

## Invariants

| Invariant | Effect |
|---|---|
| I1 (tenant wall in the database), I3 (least-privilege roles) | Hold. Forced RLS, tenant-leading keys, no new role. `nava_onboard` gains D10's rights, and rights on `audit_log` for the subjects `support_grant` and `support_session` only |
| **I2** (the tenant comes only from a source we verified) | **Amended:** the `support_session` row is one more tenant source that we write ourselves, as [ADR-001-A8](ADR-001-A8-app-key-as-tenant-source.md) did for app keys: the key finds the row, and the row names the tenant |
| I4 (one write path), I5 (one authorization layer), I7 (safe to repeat), I8 (contracts are the boundary) | Hold, in that order: changes commit with their audit entry; the one planner decides; a repeat changes nothing; only the public API is used |
| I6 (workflows start only from a committed row), I9 (chains of automatic changes are bounded) | Not touched. A read-only session changes no record, so it starts nothing |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Whoever runs the servers can still reach data outside this path. Already AR-003 | Solution Architect | A customer asks for proof against the host |
| R2 (AR-TICK-40-01) | Whoever can manage users in the customers' realm, three service accounts included (`nava-platform`, `nava-onboarding` and `nava-groupsync`; AR-030), can create an administrator, wait, then file and approve. Every administrator can see the grant | Security & Multi-Tenancy Reviewer | TICK-1731 ships (review what remains for `nava-groupsync`), or that right gets another holder |
| R3 (AR-TICK-40-02) | An operator can photograph what they see. The log shows which records, not what was kept | CTO | First misuse |
| R4 (AR-TICK-40-03) | A removed operator keeps an open session for up to 60 minutes. Accepted by Security on condition of the runbook above | Security & Multi-Tenancy Reviewer | A dismissal for cause |
| R5 (AR-TICK-40-04) | Support sees the approver's own private tickets of the chosen types. The approval screen says so | Solution Architect | A customer objects |
| R6 | The log may list an answer that never arrived. It never misses one that did | Solution Architect | None |
| R7 (AR-TICK-40-05) | A suspension, or a change to the approver, that commits after release's check doesn't stop that one answer | Solution Architect | A security suspension must be instant |
| R8 (AR-TICK-40-06) | About 20 checks ask only "is this an outside user?" and so treat `support` like one of the tenant's own staff. Safe because the approver is one, and support sees no more than the approver. CI-S11 lists every place in the code that compares the kind, and fails on one with no recorded verdict | Solution Architect | A person who isn't staff may approve |
| **R9** (AR-TICK-40-07) | The email check catches the same address, not the same person. An operator with an account at the customer under another address could approve. Low: the approval shows no more than that account can already open, and every administrator there sees it | Security & Multi-Tenancy Reviewer | First such approval found |

## Rejected options

| Option | Why |
|---|---|
| A separate read-only database role (runner-up) | Every readable table needs another policy, and the ticket list's tuned plans need checking again. It adds nothing against a compromised `nava-core` |
| Invite the operator as a user of the tenant | No enforced end, no read log, no second sign-in factor for the operator, and leftover accounts |
| Full impersonation of a user | The log would name the customer's employee as the reader, and that person never agreed |
| Name support in the access rules, like an app | Every case would mean publishing rules, then undoing them |
| `nava-onboard` reads the data | Puts every tenant's data behind the process that already has cross-tenant power |
| `nava-core` accepts operator tokens | ADR-016 D12: only `nava-onboard` trusts that realm |
| A role with `BYPASSRLS` | Breaks I3 |
| Log reads afterwards, or in batches | A crash or an ending leaves reads with no entry |
| `FOR SHARE` at release | New releases overtake a waiting **End access** |

**Dissent:** none.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) makes every decision record answer: does this make us measurably better than Salesforce, ServiceNow or Freshworks on one of four measures (its "axes": time to set up, cost of change, speed, cost to run), and does it repeat one of their known problems (its register of "pain points")? "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none. This makes us no faster, cheaper, or quicker to set up or change.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** security and isolation are not traded away. I1 and I3–I9 are unchanged; I2 gains one tenant source that we write ourselves.
