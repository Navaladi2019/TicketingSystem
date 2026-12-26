---
type: rfc
id: RFC-054
title: "Support staff read a customer's data only with that customer's approval, for a limited time, and every read is logged"
status: DRAFT (rev 0, for critique round 1)
date: 2026-12-26
issue: TICK-40 (D28b)
became: ADR-029
would-amend: "ADR-001 I2 (one more platform-written tenant source); ADR-004 R1/R2 (vocabulary, nava_onboard policies on audit_log); ADR-004-A3 A3-4 and A3-12 (one more platform subject type); ADR-025 D3 (one more key audience)"
---

# RFC-054: Human support access to tenant data

> **Archived.** Posted on TICK-40 as RFC-053; renumbered to RFC-054 because TICK-39 keeps RFC-053. Superseded by rev 1.
>
> **Invariants source.** The project description is empty, so the invariant check is **incomplete**. Checked against [[ADR-001-platform-blueprint]] I1–I9 instead (§7). Repository facts were read at `main` `b094b13`.

**What changes:** a member of our team can look at a customer's tickets and settings, but only after an administrator of that customer approves the request. Access ends by itself within hours, and the customer can end it at any moment.
**Why:** today our team has no approved way to see what a customer sees, so support means screenshots and guesses. The shortcut, a database login that ignores the walls between customers, is forbidden.
**What you'll see when it's done:** an operator asks for access and gives a reason. The customer's administrator sees who is asking, why and for how long, picks the ticket types, and approves. The operator gets a read-only view with a banner and a countdown. The customer's audit log lists every page the operator opened. Pressing **End access** stops it at once.

**Codes used below:**
- **Tenant** = one customer. **Operator** = a member of our team, signed in through a separate login realm with a one-time code (ADR-016 D12). **Approver** = the tenant administrator who approves.
- **`nava-onboard`** = the service operators use; **`nava_onboard`** = its database role. **`nava-core`** = the API customers use; **`nava_app`** = its database role. **RLS** = the database's own tenant filter.
- **Grant** = one approved request. **Session** = one sign-in under a grant. **Release** = the last check before an answer leaves the server (D7).
- **ACL** = the tenant's access rules; **mask** = a rule that hides one field. **Planner** = the code that turns the ACL into a database filter (`internal/authz/plan.go`).
- **Audit log** = the tenant's own hash-chained log (ADR-004). **Platform log** = our team's log, which tenants cannot read (ADR-004-A3). **Fence** = the check that keeps background jobs out of a closing tenant (ADR-022).
- **I1–I9** = ADR-001's invariants. **CI-S*n*** = tests in §8. **S*n*** and **R1/R2** in the evidence = spike cases.

## 1. Summary

- **Decide:** support access is a **grant** the tenant approves. The operator then sees **what the approver sees, narrowed to the approved ticket types, read-only**. No new database role, no `BYPASSRLS`, no cross-tenant policy.
- **The operator is always the one named in the log.** The approver's rights set the limit of what is visible. The approver is never recorded as the reader.
- **Every answer is logged before it is sent.** If the log entry can't be written, or the grant has just ended, nothing is sent.
- **Main trade-off:** support can't fix anything in the tenant, and can't see anything the approver can't. Both are deliberate in v1.
- **For the owner:** what to do when no administrator can approve. Recommendation: no approval, no access; restore an administrator instead. The options are in `owner-decision-no-consent.md`. The rest of this RFC does not depend on the answer.
- **Found on the way (F1):** `nava-onboard` holds the `nava_app` database password, so a break-in there could read every tenant today, with or without this RFC. The risk register doesn't say so (§6).

## 2. The five questions

| Question | Answer |
|---|---|
| **Who may grant?** | Any one active administrator of that tenant: a person, who was an administrator before the request was filed. Never an operator, auditor, app, host backend or outside user (D3). |
| **Who may revoke?** | Any administrator of that tenant, and any operator. No second person, no reason needed (D3). |
| **What happens at expiry or revocation?** | New requests are refused at once. A request already running is refused at release, so **no answer starts leaving after the revocation commits**. Bytes already being sent can't be recalled. Nothing is cached (D6, D7). |
| **Read-only or write?** | Read-only, enforced twice: only marked routes open, and the database transaction itself refuses writes (D5). Reasons and the trigger for write access are in §5. |
| **What does the tenant see?** | The request, the decision, each session and **every read**: who, when, which operation, which records. Never lost to a later edit, and included in the tenant's audit export (D8). |
| **Nobody can consent?** | No access. See §4. |

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · grant** | New tenant table **`support_grant`**: the operator (issuer, subject, display name), `reason_code`, `reason` (≤ 500 characters, shown to the approver), `reference`, `scopes`, `window_minutes`, `state`, approver, times, and the entity types the approver chose. States: `pending` → `approved`, `rejected` or `withdrawn`; `approved` → `ended`. Nothing leaves a final state. Expiry is computed from the clock, never a stored state. | A standing permission nobody remembers |
| **D2 · one named operator** | A grant names one operator, and only that person can open a session under it. A colleague files a new request. | "Support" as an anonymous group in the customer's log |
| **D3 · who decides** | Approve needs `RequireTenantAdminTx`, `kind = 'user'`, and an admin membership older than the request (`group_members.added_at`, as ADR-012-A1 A1-8). **One administrator is enough, even with the two-person rule on**, because of D4: nobody gains sight of anything the approver can't already open. Any administrator, and any operator, may end a grant. | An operator adding an administrator to approve a request already filed. A one-administrator tenant that can never get help |
| **D4 · what is visible** | The planner runs with the **approver's** principal and groups, read fresh on each request, then keeps only the approved entity types and the read operations. Field masks apply as for the approver. If the approver is disabled, removed or no longer an administrator, the session stops. In code this is a new in-memory kind, `support`, like `system`: no `principals` row. `externalGate` and `mayPlan` already refuse kinds they don't know, so a place we forget refuses. | An administrator opening HR cases to support that they are themselves barred from. A second set of access rules to maintain |
| **D5 · read-only, twice** | (a) A route is open only if it carries **`x-nava-support: <scope>`** in the OpenAPI file; no marker is `403 support_not_allowed`. (b) `tenancy.InTenantTx` opens `BEGIN READ ONLY` whenever the context carries a support session, on **both** of its begin paths. The one exception is the release transaction (D7), limited by an architecture test to one package. | One forgotten check becoming a write under the approver's rights |
| **D6 · session and key** | New tenant table **`support_session`**. `nava-onboard` creates it for a signed-in operator and returns a link to the console with a **one-time code** in the URL fragment, valid 60 seconds. `nava-core` swaps the code for a key in ADR-025's format, prefix `nava_sup_`, audience `support`. We store only hashes; the console keeps the key in memory only. A session lasts at most **60 minutes** and never past the grant. As in ADR-025 D4, the tenant id in the key only says whose rows to search; **the tenant is the one on the row found**. Each request rechecks session, grant, approver and tenant state (`active` only), uncached. Any failure is `401 support_session_ended`. | `nava-core` having to trust the operators' login realm. A key that outlives its approval |
| **D7 · release** | The handler's answer is held in memory. Then one short read-write transaction locks the grant row (`FOR SHARE`), checks again that grant and session are live by `clock_timestamp()`, writes the audit entry, and commits. **Only then are bytes sent.** Otherwise the answer is dropped: `401 support_session_ended`, or `503 retry_later` if the entry can't be written. Streaming routes are not marked. | A read with no log entry. An answer that leaves after **End access** |
| **D8 · what the tenant sees** | In the tenant's `audit_log`: `create` and `state_change` on subject `support_grant`; `create` and `state_change` on `support_session`; and one **`read`** per answer, with operation, entity type, **ids of the records returned**, names of the filters used (not their values) and status. New `source = 'support'`; `actor_system = 'support:<operator subject>'`, with the operator's display name in the entry. Administrators and auditors read them (ADR-004 R8), filtered by source. The console gets a **Support access** page: pending requests, live access with **End access**, and history. | "Trust us" as the only evidence |
| **D9 · our own log** | `platform_audit_log` gains subject `support_grant`: request, session opened (with approver id and approval time) and end by an operator. Each is written by `nava_onboard` in the same transaction as the change. Reads and customer decisions are only in the tenant's log, because `nava_app` may not write the platform log. | Losing the record of who had access when a tenant is deleted |
| **D10 · the database enforces consent** | `nava_onboard` may insert only a `pending` grant, and may insert a session only if an **approved, unexpired grant for the same operator** exists; both rules sit in RLS policies. A trigger lets only `nava_app` set `approved`. A CHECK caps `expires_at`. All policies are tenant-scoped, and those of `nava_onboard` also require `state = 'active'` (ADR-022 D17). **The allow-list of cross-tenant policies does not grow.** | A bug in the operator service opening a session nobody approved. F1 limits this claim |
| **D11 · limits** (proposed) | Window: 1, 4, 8 or 24 hours, default 4; the approver may shorten it. A pending request dies after 72 hours. At most 5 pending per tenant. No renewal: a longer case needs a new request. Each session has its own rate limit inside the tenant's budget. | Access that drifts into being permanent |
| **D12 · tenant states** | Only an `active` tenant can have a request, approval or session. Suspending a tenant stops support as it stops users. A tenant must be suspended before closing, so offboarding never meets a live session. Both tables are `export: rows`, `delete: rows` in ADR-022's `db/tenant-tables.yaml`. | A path around the offboarding fence |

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
  H --> L{"Release: lock grant, still live?"}
  L -- no --> X
  L -- yes --> W["Write audit entry, commit"]
  W --> B["Send the answer"]
```

Ending access updates the row that release locks, so the database puts them in order. Either the read is logged and committed first, or access ends first and the answer is dropped. The spike shows both orders (§9).

## 4. When no administrator can consent

| Case | v1 answer |
|---|---|
| Administrators are slow to respond | Wait. Any administrator can approve, not just the usual contact |
| The only administrator left or is locked out | Restore an administrator, who then decides. **No route does this for a live tenant today**; it is a small separate story (two operators, an address in the tenant's verified email domain, both logs) |
| The tenant is suspended | No access. Reactivate first, or use ADR-022's export and closing |
| Fault or incident on our side | Work from telemetry, which holds no record data. If the data itself is needed, ask |
| Court or regulator | Not a support case. It goes to the owner, not through this feature |

Whether to add an emergency path is a **business tradeoff**, set out in `owner-decision-no-consent.md`.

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

**F1, needs a decision from Security (it exists today).** `nava-onboard` connects as `nava_app` as well as `nava_onboard` (`cmd/nava-onboard/main.go:192`, `compose.yaml:597`). RLS trusts the tenant id that the connection sets, so whoever controls that process can read and write **any** tenant, and could approve a grant. Accepted risk AR-TICK-1479-01 says a compromised `nava-onboard` reads names, domains and state "and nothing else". That understates it. D10 therefore protects against bugs in the operator service, **not** against a full break-in there. **Recommendation:** correct the register now, and move that service's `nava_app` uses (token check, invite registry, index promotion, administrator count) to a narrow role in its own story. This RFC should not wait for it, because it doesn't widen the exposure.

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Whoever runs the servers (database owner, superuser, backups; ADR-001 R2) can still reach data outside this path. This RFC governs support staff, not infrastructure access | Solution Architect | A customer asks for proof against the host |
| R2 | Someone with admin rights in the customers' Keycloak realm can make an administrator, wait, then file and approve a request (compare AR-030). The grant stays visible to every administrator | Security & Multi-Tenancy Reviewer | More than one person holds that right |
| R3 | An operator can photograph or copy what they see. The log shows which records, not what was kept | CTO | First misuse |
| R4 | An operator removed from `NAVA_OPERATORS` keeps an open session for up to 60 minutes, unless someone ends the grant. The removal runbook must say so | Security & Multi-Tenancy Reviewer | A dismissal for cause |
| R5 | Support sees what the approver sees, including the approver's own private tickets of the chosen types. The approval screen says so | Solution Architect | A customer objects |
| R6 | The log may list a read that never arrived, if the connection dropped after commit. It never misses one that did | Solution Architect | None |

## 7. Invariants

| Invariant | Effect |
|---|---|
| I1 | Holds. Two tables with forced RLS and tenant-leading keys; no cross-tenant policy |
| **I2** | **Amended:** one more platform-written source, the `support_session` row, on the same rule as ADR-001-A8 |
| I3 | Holds. No new role; `nava_onboard` gains narrow grants on two tables, and on `audit_log` for these two subjects only (precedent: `audit_log_limits_onboard_insert`) |
| I4 | Holds. Grant changes commit with their audit entry; support writes no records |
| I5 | Holds. Same planner; an unreadable record gets the same 404 |
| I6, I9 | Not touched. A read-only session writes no outbox row |
| I7 | Holds. Approve, reject and end are state changes under a row lock; a repeat changes nothing |
| I8 | Holds. Reached only through the public API with a scoped key |

## 8. Tests

| # | Test | Catches |
|---|---|---|
| CI-S1 | As `nava_onboard`: insert an approved grant; approve one; open a session with no, expired, rejected, another operator's or another tenant's grant. All refused by the database | D10 |
| CI-S2 | Tenant A's key relabelled with B's id: 401 and 0 rows, also through PgBouncer on a connection that just served B | I2 |
| CI-S3 | Over generated rules: records visible to support = visible to the approver ∩ chosen types. Masked fields stay masked | D4 |
| CI-S4 | Every operation in the OpenAPI file: unmarked gives 403. A test-only marked route that writes fails with `25006`, on both begin paths | D5 |
| CI-S5 | End access while a request is held before release: no body byte leaves. The same at expiry, with the clock and no revocation | D7 |
| CI-S6 | Make the audit insert fail: 503, no data. Every 200 has exactly one `read` entry with the right ids | D7, D8 |
| CI-S7 | Approver disabled, removed from admins, or tenant suspended: next request 401 | D4, D12 |
| CI-S8 | Administrator added after the request, auditor, host backend, app: approve is 403 | D3 |
| CI-S9 | Support entries appear in the tenant's audit list and verify in its export; tenant B sees none; no `platform_audit_log` row is reachable by a tenant | D8, D9 |
| CI-S10 | A code used twice or after 60 s: 401. No key or code in logs, spans, audit or the idempotency store | D6 |

**API test scenarios.** Every row also has 401 with no token, and a cross-tenant id answered 404. Operator routes refuse tenant tokens with 403. Invalid input writes nothing.

| Operation | Scenarios |
|---|---|
| `POST /operator/tenants/{tenant}/support-grants` | 201 and one entry in each log; replay writes once; 409 tenant not active, or 5 pending; 422 bad reason, scope or window; 404 |
| `GET` the same path | 200, that tenant only; 404 |
| `POST …/{grant}:withdraw`, `:end` | 200; a repeat writes nothing more; 409 wrong state; 404 |
| `POST …/{grant}/sessions` | 201, code shown once, a replay returns none; 409 pending, ended or expired; 403 another operator |
| `GET /support-grants`, `/{id}` | 200; 403 for a non-administrator; 404 |
| `POST /support-grants/{id}:approve` | 200; 403 (CI-S8); 409 decided or expired; 412 stale; 422 longer window, or `records:read` with no type; two approvals at once: one wins |
| `POST /support-grants/{id}:reject`, `:end` | 200; a repeat writes nothing more; 403; 409 |
| `POST /support-sessions:redeem` | 200 once; 401 used, expired or unknown code; 429 |
| `DELETE /support-sessions/current` | 204; next request 401 |

## 9. Evidence, and what is not verified

**Checked** on PostgreSQL 16.10 in a throwaway container, with simplified tables (`tick-40-spike.txt`, functional only, no load):

| Result | Cases |
|---|---|
| `nava_onboard` can't file an approved grant, approve one, or open a session before approval, for another operator, past the grant's end or in another tenant. The named operator can | S1–S4, S7, S8 |
| An approval longer than its window is refused | S5 |
| In a read-only transaction whose first statement is `set_config`, an insert fails, and neither `SET TRANSACTION READ WRITE` nor `set_config('transaction_read_only', …)` turns writes back on | S9, S10 |
| `FOR SHARE` fails in a read-only transaction, so release needs its own transaction | S11 |
| Revoke first: release waits, then finds 0 rows. Release first: the revoke waits until the entry has committed | R1, R2 |

**Not verified, for the critique:**
1. The D1/D10 state trigger, including `nava_onboard` withdrawing or ending a grant.
2. `READ ONLY` on the first-batch begin path (`internal/tenancy/firstbatch.go`). Today's `ReadOnlySnapshot` refuses that combination.
3. That no marked route writes today. CI-S4 would show it.
4. Every place that reads `Principal.Kind` or `PrincipalID` against D4. I checked only `externalGate`, `mayPlan` and `RequireTenantAdminTx`; the last looks at groups only, so D5's gate must run first.
5. Cost of release: one extra transaction per support request. Human-paced and off the customer path, so I propose no budget.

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

## 11. Questions for reviewers

1. **Security:** is F1 a tenant-isolation gap that must go to the owner, or a register correction plus a story? Is one approver enough (D3)?
2. **Technical Architect:** items 1, 2 and 4 of §9.
3. **CTO:** the no-consent decision, and the numbers in D11.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register. Risks repeating none.
3. **Measured by:** not applicable.
4. **Parity:** I1 and I3–I9 unchanged. I2 gains one source that we write ourselves.
