---
type: adr-amendment
id: ADR-022-A1
title: "Amendment A1 to ADR-022: the fence covers background jobs only; user requests are refused by the resolver and drained by a time limit"
status: ACCEPTED
date: 2026-12-20
issue: TICK-1617
rfc: "none (owner's decision on TICK-1604, 2026-12-20)"
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D2, Consequences (build order), CI-3 and CI-9; [[ADR-021-customer-pods]] D7, Consequences and P5; [[ADR-016-operator-tenant-management]] D5 (three more states)"
evidence: "docs/adr/ADR-022/A1/spikes/: older-transactions.sh and its output (PostgreSQL 16.10); deadline-critique.md, the Technical Architect's spike S1 to S5 (PgBouncer 1.24.1, pgx 5.11.0)"
deciders: "vknavaladi (the fence covers background jobs only); Solution Architect (author of the rest); Security & Multi-Tenancy Reviewer (APPROVE with three fixes, included); Technical Architect (CHANGES, then APPROVE on revision 1)"
---

# ADR-022 amendment A1: the fence covers background jobs only

**Status: ACCEPTED, 2026-12-20**, by the Solution Architect, after the comprehension check. The owner decided A1-1; the other points follow from it. Security approved with three fixes. The Technical Architect asked for three changes and approved revision 1. Everything is included ("Review", below).

**What changes:** when a customer's account is being closed, a database check asks "is this customer closed?" and stops our background jobs (work our servers do on their own) from touching it. People using the product will not go through that check, as first planned. They are refused earlier, when we check who they are.
**Why:** the check would have run on every click of every customer, although only a few customers ever leave.
**What you'll see when it's done:** creating a ticket costs nothing extra. Users of that customer are refused from the moment it is switched off, at least an hour before closing, and stay refused. The last copy of its data, which we hand to the customer, starts only after every request that was already running has ended.
**Codes used below:**
- **Tenant** = one customer. **States** of a tenant: `active`, `suspended` (switched off), then `closing`, `deleting`, `deleted` ([ADR-022](ADR-022-tenant-offboarding.md)). **Closed states** = the last three.
- **Fence** = the function `tenant_fence`, called at the start of a tenant's database transaction: it takes a shared lock for the tenant and refuses if the tenant is in a closed state. **Pool** = a service's set of database connections. **Resolver** = the code in `nava-core` that turns a sign-in token into a tenant and a user.
- **`nava-core`** = the API people use. **`nava-onboard`** = the service for our own staff. **`nava-offboard`** = the command that exports and deletes a tenant. **`nava-inbound`** = receives webhooks and mail. **`nava-portal`** = serves a customer's own customers. Names with an underscore (`nava_app`, `nava_worker`, …) are the database roles these services log in with; `nava_app` is `nava-core`'s, and `nava-onboard` uses it for some staff commands.
- **Request end** = the latest moment at which work for one API request may start a database transaction (A1-4). **Detached work** = work that a request leaves behind after its handler has returned, such as releasing a lock. **Binding** = the row that links a customer's sign-in organisation to its tenant.
- **Move** = moving a tenant to another copy of the platform ([ADR-021](ADR-021-customer-pods.md)). **`move_phase`** = how far a move is: empty (none), `copying` (data is copied while the customer works), then `paused` (all its writes are refused for the final switch). **D-numbers** = decisions of ADR-022, or of ADR-021 where said. D2 = the fence. D3 = how closing starts. D4 = the final export and its recount. D8, D9 = what the delete job removes. D13 = the last count before `deleted`. ADR-021 D7 = the pause of a move. **P5** = ADR-021's speed test of the fence, with a 5% limit.
- **I1–I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md). **S64** = the story that builds removal, **P22-*nn*** its tasks. **S67** = suspension. **AR-** numbers = rows of the [accepted risks register](../security/accepted-risks.md). **CI-** numbers = automated tests. `tenant_fence`, `nava-offboard`, `closing` and later states, and suspension are designed, not built.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001: I1 (tenants walled off) and I2 (tenant only from a verified source) are unchanged, because row-level security applies to every role as before. I3 (least rights): `nava_audit_reader` gains `EXECUTE` on `tenant_fence` (A1-2), and so does `nava_portal` when it is built. With moves, `nava_app` also reads `move_phase`. I4 to I9 aren't touched.

## Decision

| # | Decision |
|---|---|
| **A1-1 · who is fenced** | **Owner's decision.** Background jobs are fenced; user requests are not. The table below settles every role. |
| **A1-2 · fenced unless declared** | The fence belongs to the **pool**, not the role, because `nava_app` is used by both `nava-core` and `nava-onboard`. `internal/tenancy` fences every tenant transaction unless **both** hold: its pool was declared a user-request pool, and its context carries a request end (A1-4). So a goroutine in `nava-core` that belongs to no request is fenced too. Only `cmd/nava-core` may declare a pool; lint fails anywhere else. `cmd/nava-portal` joins that list only together with a passing test of its state check. A new service is fenced without doing anything. `nava_audit_reader` gains `EXECUTE` on `tenant_fence` in P22-01, because its pool takes the fence when a context has no request end. `nava_onboard` and `nava_offboard` stay exempt, as in D2: they must work on a tenant in a closed state. |
| **A1-3 · users are refused by the resolver** | The resolver already reads `tenants.state` on every request, without a cache, and accepts only `active`. That stays. In a closed state it finishes its other checks first. A token that passes them all gets **`403 tenant_closed`**, where S67 answers `403 tenant_suspended`; any other token gets 401, so a non-member never learns that a tenant was closed. The delete job removes the users and the binding (ADR-022 D8, D9). **From then on, and always in `deleted`, every token gets 401 `tenant_unresolved`.** Both answers refuse. **So users are refused without the API gateway**, the single entry point the owner plans for later. The gateway may refuse earlier, but doesn't replace this check. |
| **A1-4 · running requests are drained** | Three rules together; the limits are in the next table. **(a) Time limit:** `nava-core` sets each request's deadline before the resolver reads the state. It also puts the **request end**, the deadline plus 10 s, in the context, where detached work inherits it. `internal/tenancy` checks it each time it is about to send a `BEGIN` or a `COMMIT` on an unfenced pool, and refuses once it has passed. So no unfenced transaction starts or commits after the request end, however late the handler returns. The audit export's write limit becomes the request's deadline, instead of 16 minutes from its first byte. **(b) Suspension first:** a tenant must be suspended for `offboard.min_suspended` before `closing`. That is longer than any request end, so no request from before the suspension can still start a transaction (one exception: A1-R1). **(c) Wait:** before reading or deleting, `nava-offboard` still waits for the fence's lock holders. It also lists, once, every open transaction of `nava_app`, `nava_audit_reader`, `nava_portal` and `nava_onboard`, and waits until each of those has ended. It prints both lists each minute and has no timeout; the operator may cancel a transaction that hangs, as in D2. |
| **A1-5 · moves fence only the moving tenant** | Amends ADR-021 D7. When moves are built, the resolver also reads `move_phase` in the same query and puts "not moving" in the context if it is empty. A transaction on a user-request pool is then unfenced only if it carries that mark too; without it, it is fenced. The resolver's own reads are the one exception. This holds for every `nava-core` pool: main, record numbers, list count and audit reader. The job may pause a tenant only 17 minutes after `move_phase` last went from empty to `copying`, on the database's clock, and once the list in A1-4 (c), taken then, has emptied. Going back from `paused` to `copying` doesn't restart the 17 minutes. From then on every transaction of that tenant is fenced, and D7's pause works as written. Other tenants pay nothing. |
| **A1-6 · no speed test** | The fence-overhead spike (TICK-1604) is dropped from S64's build order, and P5's 5% gate from ADR-021. Neither was measured. |

### Limits (A1-4)

The fixed values are constants in one Go package. A test there fails unless 16 minutes plus 10 s is less than 17 minutes.

| Limit | Value | Enforced by |
|---|---|---|
| A request's deadline, `NAVA_HTTP_REQUEST_MAX` | Default 25 s | `nava-core` refuses to start if it is above 60 s, or not below `NAVA_HTTP_WRITE_TIMEOUT`, after which no answer can be sent. That is 30 s today, so going above it means raising both |
| The audit export's deadline | 16 minutes, fixed, around its existing 15-minute cap | Constant |
| Request end | The deadline plus 10 s, fixed | `internal/tenancy` |
| `offboard.min_suspended` | Default 1 hour, at least 17 minutes | `nava-onboard`, which serves the closing, refuses to start below 17 minutes. Only with `NAVA_ENV=dev`, the existing switch where any other value means production, may it go down to 2 minutes. Only `nava-core` reads `NAVA_ENV` today, so P22-03 adds it to `nava-onboard` |
| Wait before a move's pause | 17 minutes, fixed | The move job |

**A request that reaches its deadline** gets a new error code, **`503 request_timeout`**: "The request could not finish in time. Retry with the same Idempotency-Key." It doesn't use `retry_later`, whose text in `api/errors.yaml` promises that nothing was changed. Here, the write may still have been saved just before. A retry with the same `Idempotency-Key` gets the stored answer if the handler saved it in the same transaction as the write (`CompleteInTx`), and runs again if nothing was saved. While the first attempt's claim is open, it gets the existing 409 `idempotency_in_flight`.

**If detached work is refused,** the effect is the same as after a crash today. The audit export's lock and an idempotency key's claim expire by themselves. A handler that doesn't use `CompleteInTx` may then run twice on a retry, the gap `idempotency.go` already documents in `complete`.

### Every role (A1-1)

| Role | Used for | Fenced? |
|---|---|---|
| `nava_app` in `nava-core` | User requests, record numbers, list counts | **No** (A1-3, A1-4) |
| `nava_app` in `nava-onboard` | Staff commands that change a tenant's indexes or access rules | **Yes** |
| `nava_audit_reader` | Audit pages and exports a user asks for; only reads | **No** |
| `nava_portal` (not built) | A customer's own customers | **No**, on condition: its session check accepts only `active`, on every request, with a passing test (A1-2), and A1-4 (a) applies |
| `nava_worker`, `nava_groupsync` | Workflow steps, sealing, backfills; copying users from Keycloak | **Yes** |
| `nava_inbound` (not built) | Webhooks and mail: other systems, not people | **Yes**, besides its own state check ([ADR-011-E2](ADR-011-E2-suspended-tenant-state.md)) |
| `nava_erasure` (not built) | Background erasure of one person | **Yes** |
| `nava_relay`, `nava_purge` | Sending queued events; deleting expired rows. Both work across tenants | Unchanged: D2's filters hide the rows of a tenant in a closed state from them |
| `nava_onboard`, `nava_offboard` | Staff commands on the tenant itself; export and delete | **Exempt**, as in D2 |

```mermaid
sequenceDiagram
  participant U as User request
  participant C as nava-core
  participant DB as PostgreSQL
  participant J as nava-offboard
  Note over DB: state = suspended, at least 1 hour
  U->>C: new request
  C->>DB: read state
  C-->>U: 403, nothing else is run
  Note over DB: state = closing
  J->>DB: list open transactions and fence holders
  J->>DB: wait until every listed one has ended
  J->>DB: export, then count again
```

## Evidence

| Claim | Basis |
|---|---|
| The resolver accepts only `active`, uncached | `internal/identity/keycloak/keycloak.go:224`, `internal/identity/pgstore/pgstore.go:99` |
| `nava-core` has no request time limit today | `internal/server/server.go:113` sets only socket timeouts, which don't stop a handler |
| A role with no extra rights can list another role's open transactions and wait for exactly those, even before their first write | Spike on PostgreSQL 16.10, from `pg_locks` (`virtualxid`) and `pg_stat_activity.usename`. Start time and query text are hidden, so the job uses neither |
| The deadline stops new transactions and late commits, directly, through PgBouncer, in a batch already sent, and in PgBouncer's queue | Technical Architect's spike S1 to S4: 0 rows written. CI-A1-3 must still prove it for the new request limit |
| **Without a request end, detached work can start too late** | Spike S5: a detached write began 1.0 s after the deadline and could run until 11.0 s after it. Its time counted from the handler's return. This is why A1-4 (a) has the request end |
| Only three detached paths in `nava-core` open a tenant transaction | `internal/server/records.go:211`, `internal/platform/idempotency/idempotency.go:480`, `internal/audit/export/lease.go:144`; searched by both the author and the Technical Architect |
| Some transactions send their `BEGIN` later than they are opened | `internal/tenancy/firstbatch.go:103` and `:121`. So the request end is checked when `BEGIN` is sent |

## Tests

| Test | Must show | Task |
|---|---|---|
| **CI-3, changed** | In each closed state, every fenced pool gets `42501 tenant_closed` and writes nothing, `nava-onboard`'s `nava_app` pool included. Creating a ticket, reading a list and opening an audit page send no `tenant_fence` call | P22-01 |
| **CI-A1-1** | A pool that declares nothing is fenced. On a declared pool, a context without a request end is fenced, for each way a transaction starts: `InTenantTx`, `BeginInFirstBatch`, the read-only snapshot and `AllocTx`. A declaration outside the allowed commands fails lint | P22-01 |
| **CI-A1-2** | One member's token: 200 when active; `403 tenant_closed` in `closing`, and in `deleting` before any row is deleted; nothing written. A non-member and a disabled user get 401 in every closed state. Tenant B unaffected. **After a real delete** (P22-04): 401 | P22-01, P22-04 |
| **CI-A1-3** | A handler held past its deadline can't open or commit a transaction, and the caller gets `503 request_timeout`. A handler that returns more than 10 s after its deadline can't open a detached one. An audit export longer than `NAVA_HTTP_REQUEST_MAX` still completes; one whose client stops reading ends at its deadline | P22-01 |
| **CI-A1-4** | A `nava_app` transaction opened before `closing`, with nothing written yet, delays the export until it ends, and its row is in the export. A later transaction of B doesn't extend the wait | P22-04 |
| **CI-9, changed** | A write to A by any **fenced** role during the export is refused. A user's write gets 403 | P22-04 |
| **CI-A1-5** | A request that began before `copying` can't write after the pause. Tenants that aren't moving send no fence call. Without the "not moving" mark, each of the four `nava-core` pools is fenced | Moves |
| **CI-A1-6** | `nava-core` refuses to start with a request limit of 61 s, or one not below the write timeout. `nava-onboard` refuses to start with `min_suspended` at 16 minutes, and accepts 2 minutes only with `NAVA_ENV=dev` | P22-01; `min_suspended`: P22-03 |

**API scenarios.** No operation is added. Every tenant route gains `403 tenant_closed` (CI-A1-2) and `503 request_timeout` (CI-A1-3). On staff routes, a closed tenant's user gets 401 `invalid_token`, not the 403 `forbidden` an active tenant's user gets, because `nava-onboard` can't resolve the token.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A1-R1** | For user requests the database no longer has the last word. A `nava-core` process frozen for over an hour just before it sends its `BEGIN` (a paused virtual machine) could write after the wait. The recounts after the export and before `deleted` (D4, D13) catch it: a table's row count differs from the export, or isn't 0, and the job stops. **If it wakes after the last count, nobody notices:** a stray row stays in the deleted tenant, and the deletion report is wrong. It can't reach another tenant. Low; Security accepts it. Register: AR-TICK-1617-01 | Solution Architect | A frozen process seen in production, or the next row |
| **A1-R2** | If the gateway ever **replaces** the resolver's state check, A1-3 no longer holds | Solution Architect | The gateway's design starts |
| **A1-R3** | A move can't pause a tenant in its first 17 minutes | Technical Lead | Moves are planned |
| **A1-R4** | In a move, a process frozen for over 17 minutes could write to the old copy after the pause. No recount catches that, so the write is lost. **To be settled before moves are built, not accepted for them.** One option: each unfenced `BEGIN` carries the database time the resolver read, and fails if that is over 17 minutes old. Its cost isn't measured. Register: AR-TICK-1617-02 | Solution Architect | Moves are planned |

## Rejected options

| Option | Why |
|---|---|
| Fence every request (D2 as accepted) | Owner's decision: every request pays for a rare event |
| No fence at all, gateway only | Background jobs never pass through a gateway |
| Decide by database role | `nava-onboard` also logs in as `nava_app`, and would lose the fence |
| Give each piece of detached work its own time limit | Spike S5: the limit counts from a late return. The request end covers future detached work too |
| Rely on the one-hour suspension alone | Nothing limits a request today, so the hour proves nothing |
| Wait for older transactions of every role, and drop the lock | The wait would include other tenants' background work, which has no time limit (AR-TICK-1479-02). Moves need the lock anyway |
| Fence all of `nava_app` once moves exist | Every tenant would pay for one tenant's move |

## Consequences

- **P22-01** (TICK-1605) loses its dependency on the spike and gains A1-2, A1-3, A1-4 (a) and the limits. **P22-03** gains the `min_suspended` minimum, and `NAVA_ENV` in `nava-onboard`'s configuration and the acceptance stack. **P22-04** (TICK-1608) gains the second list in A1-4 (c). The Technical Lead updates all three, PLAN-022, and PLAN-021 where it names P5.
- **The acceptance stack** may keep `offboard.min_suspended` at 2 minutes, with `NAVA_ENV=dev` on `nava-onboard`, which no compose file sets today (P22-03): that is longer than 60 s plus 10 s. Its script must not start an audit export before the closing; nothing else enforces that.
- **Accepted risk AR-TICK-1479-02** (work running at suspension has no limit) gets one for API requests once P22-01 is built; its row changes then. Workflow steps are unchanged.
- **Handbook:** this PR adds a page for the amendment and corrects `adr/adr-021.md` and `adr/adr-022.md`. P22-01 updates `system/core-tenancy.md` when the code exists.

## Review

| Finding | Answer |
|---|---|
| Technical Architect B1, Security 3: detached work can start late, or without any limit | Accepted: the request end, checked in `internal/tenancy` (A1-2, A1-4) |
| Technical Architect B2, Security 2: nothing enforces the limits | Accepted: the Limits table and CI-A1-6. Security asked that closing be refused below 17 minutes; the service refusing to start is stricter |
| Technical Architect B3, Security 1: 403 can't be sent once the rows are gone | Accepted: A1-3, CI-A1-2 |
| Technical Architect N1 to N5 | Accepted: A1-R4, A1-5, the Limits table |
| Technical Architect, on revision 1: `retry_later` promises too much; `nava-onboard` doesn't read `NAVA_ENV` | Accepted: `503 request_timeout`; P22-03 |
| Security, smaller points: staff routes, `nava_portal`, every pool in a move, the wording of A1-R1 | Accepted: API scenarios, A1-2, A1-5, A1-R1 |

## Competitive Gate (ADR-008)

**Result:** N/A. Operator lifecycle only. Parity: I1–I9 held.
