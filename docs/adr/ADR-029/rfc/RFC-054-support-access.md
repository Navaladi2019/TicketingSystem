---
type: rfc
id: RFC-054
title: "Support staff read a customer's data only with that customer's approval, for a limited time, and every read is logged"
status: ARCHIVED (rev 1, approved in the re-check on 2026-12-26)
date: 2026-12-26
issue: TICK-40 (D28b)
became: ADR-029
would-amend: "ADR-001 I2 (one more platform-written tenant source); ADR-004 R1/R2 (vocabulary, nava_onboard policies on audit_log); ADR-004-A3 A3-4 and A3-12 (one more platform subject type); ADR-025 D3 (one more key audience)"
---

# RFC-054: Human support access to tenant data

> **Archived.** Posted on TICK-40 as RFC-053; renumbered to RFC-054 because TICK-39 keeps RFC-053. **Where this text and [ADR-029](../../ADR-029-support-access.md) differ, the ADR wins.** It adds to D3a, drops two routes from v1, and adds R9.
>
> **Invariants source.** The project description defines no invariants. Checked against [[ADR-001-platform-blueprint]] I1–I9 (§7), which the CTO ruled is the right source. Repository facts were read at `main` `b094b13`; the reviewers read `2c37d06`.
>
> **Rev 1.** Every review item is answered in "Response — round 1" at the end.

**What changes:** a member of our team can look at a customer's tickets and settings, but only after an administrator of that customer approves the request. Access ends by itself within hours, and the customer can end it at any moment.
**Why:** today our team has no approved way to see what a customer sees, so support means screenshots and guesses. The shortcut, a database login that ignores the walls between customers, is forbidden.
**What you'll see when it's done:** an operator asks for access and gives a reason. The customer's administrator sees who is asking, why and for how long, picks the ticket types, and approves. The operator gets a read-only view with a banner and a countdown. The customer's audit log lists every page the operator opened. Pressing **End access** stops it at once.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team, signed in through a separate login realm with a one-time code (ADR-016 D12). **Approver** = the tenant administrator who approves.
- **`nava-onboard`** = the service operators use; **`nava_onboard`** = its database role. **`nava-core`** = the API customers use; **`nava_app`** = its database role. **RLS** = the database's own tenant filter.
- **Grant** = one approved request. **Session** = one sign-in under a grant. **Release** = the last check before an answer leaves the server (D7).
- **ACL** = the tenant's access rules; **mask** = a rule that hides one field. **Planner** = the code that turns the ACL into a database filter (`internal/authz/plan.go`).
- **Audit log** = the tenant's own hash-chained log (ADR-004). **Platform log** = our team's log, which tenants cannot read (ADR-004-A3). **Fence** = the check that keeps background jobs out of a closing tenant (ADR-022).
- **I1–I9** = ADR-001's invariants. **CI-S*n*** = tests in §8. **V*n*, W*n*** = spike cases in §9. **Host application** = another company's web page that embeds our widget.

## 1. Summary

- **Decide:** support access is a **grant** the tenant approves. The operator then sees **what the approver sees, narrowed to the approved ticket types, read-only**. No new database role, no `BYPASSRLS`, no cross-tenant policy.
- **The operator is always the one named in the log.** The approver's rights set the limit of what is visible. The approver is never recorded as the reader.
- **Every answer is logged before it is sent.** If the log entry can't be written, or the grant has just ended, nothing is sent.
- **Main trade-off:** support can't fix anything in the tenant, and can't see anything the approver can't. Both are deliberate in v1.
- **For the owner:** what to do when no administrator can approve. Recommendation: no approval, no access; restore an administrator instead. The options are in [`owner-decision-no-consent.md`](owner-decision-no-consent.md). The rest of this RFC does not depend on the answer.
- **Found on the way (F1):** a takeover of the `nava-onboard` process can read and change every tenant today, with or without this RFC. Security ruled that this is a wrongly rated risk, not an isolation gap. It gets its own story (§6).

## 2. The five questions

| Question | Answer |
|---|---|
| **Who may grant?** | Any one active administrator of that tenant: a person, who was an administrator before the request was filed, using our own console. Never an operator, auditor, app, host backend or outside user, and never from inside a host application (D3). |
| **Who may revoke?** | Any administrator of that tenant, and any operator. No second person, no reason needed (D3). |
| **What happens at expiry or revocation?** | New requests are refused at once. A request already running is refused at release, so **no answer starts leaving after the revocation commits**. Bytes already being sent can't be recalled. Nothing is cached (D6, D7). |
| **Read-only or write?** | Read-only, enforced twice: only marked routes open, and the database transaction itself refuses writes (D5). Reasons and the trigger for write access are in §5. |
| **What does the tenant see?** | The request, the decision, each session and **every read**: who, when, which operation, which records. Never lost to a later edit, and included in the tenant's audit export (D8). |
| **Nobody can consent?** | No access. See §4. |

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · grant** | New tenant table **`support_grant`**. *Request:* operator (issuer, subject, display name, email), `reason_code`, `reason` (≤ 500 characters, shown to the approver), `reference`, `scopes`, `window_minutes`, `created_at`. *Decision:* `state`, `decided_by`, `decided_at`, `approved_minutes`, `entity_definition_ids`, `expires_at`. *End:* `ended_by` or `ended_by_operator`, `ended_at`. `version` serves `If-Match`. States: `pending` → `approved`, `rejected` or `withdrawn`; `approved` → `ended`. A CHECK ties the filled columns to the state. Expiry is computed from the clock, never a stored state. | A standing permission nobody remembers |
| **D2 · one named operator** | A grant names one operator, and only that person can open a session under it. A colleague files a new request. | "Support" as an anonymous group in the customer's log |
| **D3 · who decides** | Approve needs all of: `RequireTenantAdminTx`; `kind = 'user'`; an admin membership older than the request (`group_members.added_at`, as ADR-012-A1 A1-8); an email that differs from the operator's, where **a missing email on either side counts as a match** (the rule of `sharedEmail`); and a **first-party client**. Every tenant route in §8 refuses a request for which the client gate has set an embedding client: `403 client_not_allowed`. **One administrator is enough, even with the two-person rule on**, because of D4. Any administrator, and any operator, may end a grant. | A script on a host application's page approving with the administrator's token. An operator approving through their own account at the customer. A one-administrator tenant that can never get help |
| **D3a · operator's name and email** (new) | The operators' realm sends neither today: its clients get only the scopes `basic`, `roles` and the audience (`realm-nava-operators.production.json`). It gains mappers for both, on the operator clients only, and **operators can't edit their own email**. A token without either can't file a request: `409 operator_profile_incomplete`. The email is used only for D3. It is not in any response, log, audit entry or tenant export. | D3's email check refusing everyone, or being dodged by editing a profile |
| **D4 · what is visible** | The planner runs with the **approver's** principal id and groups, read fresh on each request, then keeps only the approved entity types and the read operations. Field masks apply as for the approver. The request's principal has a new in-memory kind, `support`, with the approver's id and groups, and **the operator in a separate field**. `mayPlan` admits `support` for read operations only. `externalGate` passes it on to D5's gate. `clientgate` accepts the reserved client id `nava-support` only with this kind, and the reverse. **`authz.decide` refuses `support`, so it never passes an administrator check.** Each request rechecks that the approver is a person (`kind = 'user'`), enabled and still an administrator. | An administrator opening HR cases to support that they are barred from themselves. The approver's groups opening admin routes |
| **D5 · read-only, twice** | (a) A route is open only if it carries **`x-nava-support: <scope>`** in the OpenAPI file; no marker is `403 support_not_allowed`. This gate runs before any handler. (b) With a support session in the context, the transaction is `READ ONLY` at **all three places where `InTenantTx` opens one** (`BeginTx`, `lazyTx.begin`, the first batch), through one constructor. `AllocTx` returns an error. `BeginTenant` and `FirstBatchTenant` recognise the new forms. The one exception is the release transaction (D7), limited by an architecture test to one package. | One forgotten check becoming a write under the approver's rights |
| **D6 · session and key** | New tenant table **`support_session`** (`issued` → `live` → `ended`). `nava-onboard` creates it for a signed-in operator and returns a link to the console with a **one-time code** in the URL fragment, valid 60 seconds. `nava-core` swaps the code for a key in ADR-025's format, prefix `nava_sup_`, audience `support`. We store only hashes, each unique per tenant, and the key hash can be set once. The console keeps the key in memory only. A session lasts at most **60 minutes** (a CHECK against `created_at`) and never past the grant. As in ADR-025 D4, the tenant id in the key only says whose rows to search; **the tenant is the one on the row found**. Each request makes the **entry check**, uncached: session, grant, approver (D4) and tenant state (`active` only). Any failure is `401 support_session_ended`. | `nava-core` having to trust the operators' login realm. A key that outlives its approval |
| **D7 · release** | The handler's answer is held in memory. Then one short read-write transaction, always `READ COMMITTED`: (1) lock the grant row, then the session row, both `FOR NO KEY UPDATE`, always in that order; (2) **in a new statement**, repeat the whole entry check against `clock_timestamp()`; (3) write the audit entry; (4) commit. **Only then are bytes sent.** If the check fails, the answer is dropped with `401 support_session_ended`; a serialization error (`40001`) gives the same. If the entry can't be written: `503 retry_later`. An answer over a fixed cap is refused with `422 support_answer_too_large` ("ask for fewer rows"); **4 MiB is a starting value, not measured**. Every 200 and 404 from a handler is released this way. Streaming routes are not marked. | A read with no log entry. An answer that leaves after **End access**. A grant that expires while release waits for the lock |
| **D8 · what the tenant sees** | In the tenant's `audit_log`, all with `domain = 'audit'` (a `config` entry would need a `content_sha256`): `create` and `state_change` on `support_grant` and on `support_session`, and one **`read`** per released answer, with operation, entity type, **ids of the records returned**, names of the filters used (not their values), status and `released_at`. At most 200 ids, today's largest page. If the entry would be cut at 64 KB, release refuses the answer. **`released_at` and `ended_at` come from `clock_timestamp()` after the lock**, and the console shows those: `occurred_at` is when the transaction began, and could show a read after the end. New `source = 'support'`; `actor_system = 'support:<operator subject>'`, with the operator's display name in the entry. Administrators and auditors read them (ADR-004 R8). The console gets a **Support access** page: pending requests, live access with **End access**, and history. | "Trust us" as the only evidence |
| **D8a · our server logs** (new) | `internal/platform/logging` writes `principal_id` on every line, which under D4 would be the approver. For a support request it writes the session id and the operator subject instead. | Our own logs naming the customer's administrator as the reader |
| **D9 · our own log** | `platform_audit_log` gains subject `support_grant`: request, session opened (with approver id and approval time) and end by an operator. Each is written by `nava_onboard` in the same transaction as the change. Reads and customer decisions are only in the tenant's log, because `nava_app` may not write the platform log. | Losing the record of who had access when a tenant is deleted |
| **D10 · the database enforces consent** | **Rights.** `nava_onboard`: INSERT on the request columns except `created_at`, and UPDATE on `state` and `ended_by_operator` only. `nava_app`: UPDATE on `state`, `decided_by`, `approved_minutes`, `entity_definition_ids` and `ended_by`. On sessions, `nava_onboard` only inserts, without a key hash; `nava_app` updates `state` and `key_hash`. **Trigger on every UPDATE of a grant.** Only five moves pass: `nava_app` `pending→approved`, `pending→rejected`, `approved→ended`; `nava_onboard` `pending→withdrawn`, `approved→ended`. Any other role is refused, the owner included. Request columns never change, and decision columns only in the decision. **It sets `decided_at`, `expires_at`, `ended_at` and `version` itself, from `clock_timestamp()`; no caller may write them.** It refuses to approve a request older than 72 hours. A session has a trigger of the same kind. **Policies.** `nava_onboard` may insert a session only under an **approved, unexpired grant for the same operator**. Inserting needs tenant state `active`; its SELECT and UPDATE use ADR-022 D17's list (`provisioning`, `active`, `suspended`), so an operator can end access while a tenant is suspended. An update that changes 0 rows is an error, never a silent success. **The allow-list of cross-tenant policies does not grow.** | A bug widening, renewing or moving an approved grant to another operator. **End access** silently doing nothing |
| **D11 · limits** (accepted by the CTO) | Window: 1, 4, 8 or 24 hours, default 4; the approver may shorten it. A pending request dies after 72 hours. At most 5 pending per tenant, counted under a per-tenant advisory lock, ignoring those older than 72 hours. No renewal: a longer case needs a new request. Each session has its own rate limit inside the tenant's budget. | Access that drifts into being permanent |
| **D12 · tenant states** | Only an `active` tenant can file, approve, open or use access. Suspending a tenant stops support as it stops users. It does not end the grant: if the tenant is reactivated within the window, access works again, unless someone ended it. A tenant must be suspended before closing, so offboarding never meets a live session. Both tables are `export: rows`, `delete: rows` in ADR-022's `db/tenant-tables.yaml`, with the hashes and the operator's email in `export_exclude`. | A path around the offboarding fence |

### What is open in v1

| Scope | Operations |
|---|---|
| `config:read` | `listEntityTypes`, `getEntityType`, `getEntityTypeVersion`, `getEntityTypeCapabilities`, `getEntityTypeAccess`, `listNumberFormats`, `getNumberFormat`, `getWorkflowDefinition` |
| `records:read`, for the chosen types | `listRecords`, `getRecord`, `getRecordHistory`, `listRecordComments`, `listRecordTransitions`, `listRecordLinks` |
| Either | `GET /me` (adds a `support` object with operator, scopes and expiry), `listPrincipals` (names for given ids, no search) |

**Closed:** audit log and export, access explain and evaluate, change requests, groups, outside users, embedding clients, tenant settings, and every write. A linked record of a type that was not chosen is treated as unreadable.

### One support case

```mermaid
sequenceDiagram
  participant O as Operator
  participant N as nava-onboard
  participant A as Tenant administrator
  participant C as nava-core
  O->>N: Request access (reason, scopes, 4 h)
  N-->>O: 201 pending
  A->>C: Approve, choosing entity types
  C-->>A: 200, live until 16:00
  O->>N: Open session
  N-->>O: Link with a one-time code (60 s)
  O->>C: Swap code for key
  C-->>O: Key, at most 60 min
  O->>C: GET a record
  C-->>O: Answer, sent after the log entry commits
  A->>C: End access
  O->>C: GET another record
  C-->>O: 401 support_session_ended
```

### One request, and why revocation is exact

```mermaid
flowchart TD
  R["Request with nava_sup_ key"] --> S{"Session, grant, approver, tenant all live?"}
  S -- no --> X["401 support_session_ended"]
  S -- yes --> G{"Route marked, scope granted?"}
  G -- no --> F["403 support_not_allowed"]
  G -- yes --> Q["Handler reads in a READ ONLY transaction<br/>as the approver, chosen types only"]
  Q --> H["Answer held in memory"]
  H --> L{"Release: lock grant and session,<br/>then repeat every check. Still live?"}
  L -- no --> X
  L -- yes --> W["Write audit entry, commit"]
  W --> B["Send the answer"]
```

Ending a grant or a session updates a row that release locks, so the database puts them in order. Either the read is logged and committed first, or access ends first and the answer is dropped. The spike shows both (§9, W1–W3). Suspending the tenant or demoting the approver doesn't touch those rows, which leaves the small race in R7.

## 4. When no administrator can consent

| Case | v1 answer |
|---|---|
| Administrators are slow to respond | Wait. Any administrator can approve, not just the usual contact |
| The only administrator left or is locked out | Restore an administrator, who then decides. **No route does this for a live tenant today**; it is a separate story, outside this RFC, with the conditions below |
| The tenant is suspended | No access. Reactivate first, or use ADR-022's export and closing |
| Fault or incident on our side | Work from telemetry, which holds no record data. If the data itself is needed, ask |
| Court or regulator | Not a support case. It goes to the owner, not through this feature |

**Conditions for the "restore an administrator" story** (Security, adopted by the CTO). Two dishonest operators could otherwise restore an administrator they control, who then approves.
1. The Security & Multi-Tenancy Reviewer reviews it.
2. The customer is notified.
3. A restored administrator can't approve support access until a waiting period has passed.

Whether to add an emergency path is a **business tradeoff**, set out in [`owner-decision-no-consent.md`](owner-decision-no-consent.md). The owner has been asked and hasn't answered yet. This RFC is written for option A.

## 5. The gap note, item by item

| Item | In v1? |
|---|---|
| No `BYPASSRLS` | **Yes.** `nava_app` under the normal tenant policy |
| Time-boxed | **Yes.** D6, D11 |
| Through the normal authorization layer | **Yes.** Same planner, same masks (D4) |
| Tenant consent | **Yes.** D3, D10 |
| Audit | **Yes, reads included.** D7, D8 |
| "Impersonation" | **Partly, on purpose.** We borrow the approver's *visibility*, not their *identity*. Full impersonation would log the customer's administrator as the reader. **Viewing as any other user is left out:** that person hasn't consented, and may see things the approver can't |

**Also left out:**

| Left out | Reason | Trigger to revisit |
|---|---|---|
| **Write access** | A write under the approver's rights would record the wrong author. It would also start workflows and mail under a consent that was about looking. The administrator can make the change while support watches; operators keep their existing audited routes for limits and indexes | The first case that couldn't be closed because the administrator couldn't apply the fix. It would need its own principal and approval per change |
| Standing consent | Turns a decision into a default | The owner picks option C |
| Email to administrators about a request | The mail port exists for outside users (ADR-017 D15); use for staff is **unverified**. v1 shows a console banner, and the operator sends the link in the support case | First request that expires unseen |

## 6. Risks and residuals

**F1, ruled by Security: a wrong entry in the risk register plus a story, not an isolation gap.** No customer token reaches it; an attacker must first take over the `nava-onboard` process. That process holds two secrets that each reach every tenant:
- **the `nava_app` database password** (`cmd/nava-onboard/main.go:192`). RLS trusts the tenant id the connection sets. It is used for the token check, invite registry, index promotion, administrator count, default access rules (`onboard.ACLStore`) and first field indexes (`onboard.IndexStore`);
- **the `nava-onboarding` Keycloak secret**, which can add a signing key and so make valid tokens for any tenant (AR-030).

Security is correcting AR-TICK-1479-01 from Low to High, and the CTO has asked for a story that covers **both** secrets. Until it ships, D10 protects against bugs in the operator service, **not** against a takeover of it. RFC-054 doesn't widen the exposure and doesn't wait.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Whoever runs the servers (database owner, superuser, backups; ADR-001 R2) can still reach data outside this path. This RFC governs support staff, not infrastructure access | Solution Architect | A customer asks for proof against the host |
| R2 | Whoever can manage users in the customers' Keycloak realm can make an administrator, wait, then file and approve a request. That means people with admin rights there **and the service accounts `nava-platform` and `nava-onboarding`** (AR-030). The grant stays visible to every administrator | Security & Multi-Tenancy Reviewer | The F1 story ships, or another holder of that right appears |
| R3 | An operator can photograph or copy what they see. The log shows which records, not what was kept | CTO | First misuse |
| R4 | An operator removed from `NAVA_OPERATORS` keeps an open session for up to 60 minutes. Accepted by Security as Low, **on condition that the removal runbook** disables their Keycloak account, restarts `nava-onboard` (it reads the list only at start), finds their sessions in the platform log and ends those grants | Security & Multi-Tenancy Reviewer | A dismissal for cause |
| R5 | Support sees what the approver sees, including the approver's own private tickets of the chosen types. The approval screen says so | Solution Architect | A customer objects |
| R6 | The log may list a read that never arrived, if the connection dropped after commit. It never misses one that did | Solution Architect | None |
| R7 | A suspension, or a change to the approver, that commits **after release's check** doesn't stop that one answer. The next request is refused. Closing it would mean locking the tenant and membership rows | Solution Architect | A security suspension must be instant (same trigger as ADR-016 R2) |
| R8 | `support` passes as staff at about 20 places that only ask "is this an outside user?" (Technical Architect's count). Safe because the approver is staff. CI-S11 catches new ones | Solution Architect | A person who isn't staff may approve |

## 7. Invariants

| Invariant | Effect |
|---|---|
| I1 | Holds. Two tables with forced RLS and tenant-leading keys; no cross-tenant policy |
| **I2** | **Amended:** one more platform-written source, the `support_session` row, on the same rule as ADR-001-A8 |
| I3 | Holds. No new role; `nava_onboard` gains the narrow rights of D10, and rights on `audit_log` for these two subjects only (precedent: `audit_log_limits_onboard_insert`) |
| I4 | Holds. Grant changes commit with their audit entry; support writes no records |
| I5 | Holds. Same planner; an unreadable record gets the same 404 |
| I6, I9 | Not touched. A read-only session writes no outbox row |
| I7 | Holds. Approve, reject and end are state changes under a row lock; a repeat changes nothing |
| I8 | Holds. Reached only through the public API with a scoped key |

## 8. Tests

| # | Test | Catches |
|---|---|---|
| CI-S1 | Every combination of role, old state and new state: only D10's five pass. As `nava_onboard`: change scopes or operator before and after approval; open a session with no, expired, rejected, another operator's or another tenant's grant; over 60 minutes. As `nava_app`: renew, re-date, add an entity type later, approve after 72 hours, write any time column. All refused. With the tenant suspended, an operator can end a grant and can't file one | D10 |
| CI-S2 | Tenant A's key relabelled with B's id: 401 and 0 rows, also through PgBouncer on a connection that just served B | I2 |
| CI-S3 | Over generated rules: records visible to support = visible to the approver ∩ chosen types. Masked fields stay masked. `RequireTenantAdminTx` refuses `support` with the approver's groups | D4 |
| CI-S4 | Every operation in the OpenAPI file: unmarked gives 403. A test-only marked route that writes fails with `25006` at each of the three begin places, with `Exec` as the first call as one case. `AllocTx` errors | D5 |
| CI-S5 | With a request held before release, no body byte leaves after: the grant ends, the session ends, the approver is demoted, or the tenant is suspended. The same when the grant **expires while release waits for its lock**. `ended_at` is later than every `released_at` | D7, D8 |
| CI-S6 | Make the audit insert fail: 503, no data. Over the cap: 422, no data. Every released answer has exactly one `read` entry with the right ids, also for a page of 200 | D7, D8 |
| CI-S7 | Approver disabled, removed from admins, or tenant suspended: next request 401 | D4, D12 |
| CI-S8 | Approve is 403 and writes nothing for: an administrator added after the request, an auditor, a host backend, an app, **an administrator's token from an enabled host application**, an administrator with the operator's email in another case, or one with no email | D3 |
| CI-S9 | Support entries appear in the tenant's audit list and verify in its export; tenant B sees none; no `platform_audit_log` row is reachable by a tenant | D8, D9 |
| CI-S10 | A code used twice or after 60 s: 401. No key, code or operator email in logs, spans, audit, responses or the idempotency store. Server log lines name the operator, not the approver | D3a, D6, D8a |
| CI-S11 | An architecture test lists every non-test comparison of `Principal.Kind` and fails when a new one has no recorded verdict | D4 |
| CI-S12 | Two requests at once with four pending: one succeeds | D11 |

**API test scenarios.** Every row also has 401 with no token, and a cross-tenant id answered 404. Operator routes refuse tenant tokens with 403. Invalid input writes nothing.

| Operation | Scenarios |
|---|---|
| `POST /operator/tenants/{tenant}/support-grants` | 201 and one entry in each log; replay writes once; 409 tenant not active, 5 pending, or `operator_profile_incomplete`; 422 bad reason, scope or window; 404 |
| `GET` the same path | 200, that tenant only; 404 |
| `POST …/{grant}:withdraw`, `:end` | 200, also while suspended; a repeat writes nothing more; 409 wrong state, or tenant closing; 404 |
| `POST …/{grant}/sessions` | 201, code shown once, a replay returns none; 409 pending, ended or expired; 403 another operator |
| `GET /support-grants`, `/{id}` | 200, never the operator's email; 403 for a non-administrator or a host application's token; 404 |
| `POST /support-grants/{id}:approve` | 200; 403 (CI-S8); 409 decided or expired; 412 stale; 422 longer window, or `records:read` with no type; two approvals at once: one wins |
| `POST /support-grants/{id}:reject`, `:end` | 200; a repeat writes nothing more; 403, a host application's token included; 409 |
| `POST /support-sessions:redeem` | 200 once; 401 used, expired or unknown code; 429 |
| `DELETE /support-sessions/current` | 204; next request 401 |
| Any marked route, with a support key | 200 with one entry; 401 after any end; 403 unmarked or missing scope; 404 with one entry; 422 `support_answer_too_large`; 503 with no data |

## 9. Evidence, and what is not verified

**Checked for rev 1** on PostgreSQL 16.10 in a throwaway container, with simplified tables: D10's rights, policies and triggers, and D7's locks, **all together as ruled** (`tick-40-spike-rev1.txt`, functional only, no load).

| Result | Cases |
|---|---|
| `nava_onboard` can't backdate or approve a request, edit its scopes, open a session before approval, or set a key | V2–V5, V13 |
| `nava_app` can't approve past the window, without entity types, or after 73 hours; can't write `expires_at`; can't renew or widen an approved grant; can't redeem twice | V6–V9, V11, V14 |
| Approving for 60 of 240 minutes gives exactly 60 minutes and raises `version` | V10 |
| While suspended, an operator can end a grant and can't file one. An end that names nobody is refused | V15, V16 |
| Nobody revives an ended grant, a superuser included (while the trigger is on) | V17, V18 |
| Release first: **End access** waits, and `ended_at` is later than `released_at` | W1 |
| Grant ended first, session ended first, or grant expired during the lock wait: release finds nothing | W2–W4 |

**Settled by the reviewers:** `READ ONLY` holds on the first-batch path (Technical Architect, pgx v5.11.0, P1–P5). `FOR SHARE` made **End access** wait 13.1 s with six overlapping releases held 4 s each, against 3.0 s with the stronger lock (Postgres specialist). My rev 0 case S3 proved less than I claimed: it was refused for lack of any UPDATE right, not by a trigger.

**Not verified:**
1. The real schema and migrations, and PgBouncer. The story's integration tests cover them.
2. The 60-minute session CHECK on its own. In V12 the policy refused first.
3. That no marked route writes today. CI-S4 would show it.
4. That Keycloak 26.8.1 can stop operators editing their email (D3a) while keeping the rest of the profile. Check it in the story, before the email rule is relied on.
5. The 4 MiB cap. Measure it before it goes into `docs/budgets.md`.

**For the migration** (Postgres specialist): two primary keys, plus unique `(tenant_id, code_hash)` and `(tenant_id, key_hash)`; no index for the grant list until a tenant nears about 1,000 grants (an estimate). The wider `audit_log` checks go in `NOT VALID` and are validated in a second migration.

## 10. Options considered

| Option | Why it lost |
|---|---|
| **Separate read-only role `nava_support`** (runner-up) | Writes would be refused by grant instead of by transaction mode. But every readable table needs another policy, and the ticket list's tuned query plans would need checking again under it. It adds nothing against a compromised `nava-core`, which holds `nava_app` anyway. **Security may prefer it; what would change my mind is a write that gets past D5** |
| Invite the operator as a user in the tenant | Works today with no code. But no enforced end, no operator one-time code, no read log, and the operator looks like the customer's own staff. Leftover accounts |
| Full impersonation of a user | Logs the wrong person as reader. An operator could pick whoever sees the most |
| Support account named in the tenant's access rules, like an app | Every support case would mean publishing access rules, usually with a second approver, and undoing them after |
| `nava-onboard` reads the data for the operator | Puts all tenants' data behind the process that already holds cross-tenant power |
| `nava-core` accepts operator tokens directly | Breaks ADR-016 D12: only `nava-onboard` trusts that realm |
| Role with `BYPASSRLS` | Breaks I3 |
| Log reads afterwards, or in batches | A crash or a revocation leaves reads with no entry |

## 11. Open question

**Owner:** what happens when no administrator can consent (§4). Options B or C would add a decision to this RFC. Neither would change D1–D12 for the normal case.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register. Risks repeating none.
3. **Measured by:** not applicable.
4. **Parity:** I1 and I3–I9 unchanged. I2 gains one source that we write ourselves.

## Response — round 1

**Blocking: all accepted.**

| Item | Resolution |
|---|---|
| Technical Architect 1, Postgres B1: an approval can be renewed | D10: a trigger on every UPDATE, five moves only, times set by the trigger. V8, V11 |
| Postgres B2: an operator can't end access during a suspension | D10: only inserting needs `active`. 0 rows is an error. V15, V16 |
| Postgres B3: release can pass an expired grant | D7: lock first, check in the next statement. W4 |
| Security B1: an approved grant can be widened | D10: named columns only, and the request is frozen. V4, V11 |
| Security B2: a host application's page can approve | D3: first-party client only, on every tenant route. CI-S8 |

**CTO rulings: all adopted.** One detail goes further. Because the trigger now sets `decided_at`, it must also compute `expires_at`. The approver's choice is therefore stored as `approved_minutes`, and no caller writes any time.

**Non-blocking: all adopted.**

| Item | Where |
|---|---|
| Technical Architect 2a (three begin places, `AllocTx`, tracer parsers) | D5(b), CI-S4 |
| 3, 3a (kind `support`, administrator check) | D4, R8, CI-S3, CI-S11. Rev 0 said a forgotten place refuses. That is true at 3 of 23 places, and the claim is gone |
| 4, 4a (`READ COMMITTED`, session row, approver, tenant) | D7, R7, CI-S5 |
| 5 (size cap) | D7, §9 |
| Postgres 1, 2 (lock, full recheck) | D7 |
| Postgres 3, 6 (times shown, `domain`, id cap) | D8 |
| Postgres 4, 5 (columns, CHECKs, limit of 5) | D1, D6, D10, D11, CI-S12 |
| Security 1 (server logs) | D8a |
| Security 2 (service accounts) | R2 |
| Security 3 (operator's own account at the customer) | D3, D3a |
| Security 4 (restored administrator) | §4 |
| Security 5 (60-minute CHECK) | D6 |
| Security on R4 and F1 | R4, §6 |

**New in rev 1, not raised in review: D3a.** The ruled email check can't work today, because operator tokens carry neither an email nor a name.
