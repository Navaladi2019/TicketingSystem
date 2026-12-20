---
type: adr-amendment
id: ADR-022-A1
title: "Amendment A1 to ADR-022: the fence covers background jobs only; user requests are refused by the resolver and drained by a time limit"
status: PROPOSED
date: 2026-12-20
issue: TICK-1617
rfc: "none (owner's decision on TICK-1604, 2026-12-20)"
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D2, Consequences (build order), CI-3 and CI-9; [[ADR-021-customer-pods]] D7, Consequences and P5; [[ADR-016-operator-tenant-management]] D5 (three more states)"
evidence: "docs/adr/ADR-022/A1/spikes/older-transactions.sh and older-transactions-output.txt (PostgreSQL 16.10)"
deciders: "vknavaladi (the fence covers background jobs only); Solution Architect (author of the rest); Technical Architect and Security & Multi-Tenancy Reviewer (critique pending)"
---

# ADR-022 amendment A1: the fence covers background jobs only

**Status: PROPOSED, 2026-12-20.** The owner decided A1-1. The other points follow from it and await review.

**What changes:** when a customer's account is being closed, a database check stops our background jobs from touching it. People using the product no longer go through that check. They are refused earlier, when we check who they are.
**Why:** the check would have run on every click of every customer, although only a few customers ever leave.
**What you'll see when it's done:** creating a ticket costs nothing extra. Users of a customer being closed are refused on their next click, and the final copy of its data starts only after every request that was already running has ended.
**Codes used below:**
- **Tenant** = one customer. **States** of a tenant: `active`, `suspended` (switched off), then `closing`, `deleting`, `deleted` ([ADR-022](ADR-022-tenant-offboarding.md)). **Closed states** = the last three.
- **Fence** = the function `tenant_fence`, called at the start of a tenant's database transaction: it takes a shared lock for the tenant and refuses if the tenant is in a closed state. **Pool** = a service's set of database connections. **Resolver** = the code in `nava-core` that turns a sign-in token into a tenant and a user.
- **`nava-core`** = the API people use. **`nava-onboard`** = the service for our own staff. **`nava-offboard`** = the command that exports and deletes a tenant. **`nava-inbound`** = receives webhooks and mail. **`nava-portal`** = serves a customer's own customers. Names with an underscore (`nava_app`, `nava_worker`, …) are the database roles these services log in with; `nava_app` is `nava-core`'s.
- **Move** = moving a tenant to another copy of the platform ([ADR-021](ADR-021-customer-pods.md)). **`move_phase`** = how far a move is; empty means none. **D2**, **D3**, **D7**, **D13**, **D17** = decisions of ADR-022, or of ADR-021 where said.
- **I1–I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md). **S64** = the story that builds removal, **P22-*nn*** its tasks. **S67** = suspension.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001: I1 (tenants walled off) and I2 (tenant only from a verified source) are unchanged, because row-level security applies to every role as before. I3: no role gains a right, except A1-5's `move_phase`, when moves are built.

## Decision

| # | Decision |
|---|---|
| **A1-1 · who is fenced** | **Owner's decision.** Background jobs are fenced; user requests are not. The table below settles every role. |
| **A1-2 · fenced unless declared** | The fence belongs to the **pool**, not the role, because `nava_app` is used by both `nava-core` and `nava-onboard`. `internal/tenancy` fences every tenant transaction unless its pool was declared a user-request pool. Only `cmd/nava-core` may declare one, and later `cmd/nava-portal`; lint fails anywhere else. So a new service is fenced without doing anything. `nava_onboard` and `nava_offboard` stay exempt, as in D2. |
| **A1-3 · users are refused by the resolver** | The resolver already reads `tenants.state` on every request, without a cache, and accepts only `active`. That stays. In a closed state a real member gets **`403 tenant_closed`**, at the same point where S67 answers `403 tenant_suspended`; a token that fails any other check still gets 401. **There is therefore no gap until the API gateway exists.** The gateway may refuse earlier, but doesn't replace this check. |
| **A1-4 · running requests are drained** | Three rules together. **(a) Time limit:** every `nava-core` request gets a context deadline, `NAVA_HTTP_REQUEST_MAX`, default 60 s. The audit export route gets 16 minutes, around its existing 15-minute cap. Work that outlives a request's cancellation keeps its own limit of at most 10 s. Anything longer must use a fenced pool. **(b) Suspension first:** D3's hour is longer than 16 minutes and 10 s, so no request from before the suspension can still start a transaction. `offboard.min_suspended` must be at least 17 minutes in production. **(c) Wait:** before reading or deleting, `nava-offboard` still waits for the fence's lock holders. It also lists, once, every open transaction of `nava_app`, `nava_audit_reader`, `nava_portal` and `nava_onboard`, and waits until each of those has ended. It prints both lists each minute and has no timeout. |
| **A1-5 · moves fence only the moving tenant** | Amends ADR-021 D7. When moves are built, the resolver also reads `move_phase` in the same query. If it isn't empty, that request's transactions are fenced. The job may pause a tenant only after it has been in `copying` for 17 minutes and the list in A1-4 (c), taken then, has emptied. From then on every transaction of that tenant is fenced, and D7's pause works as written. Other tenants pay nothing. |
| **A1-6 · no speed test** | The fence-overhead spike (TICK-1604) is dropped from S64's build order, and P5's 5% gate from ADR-021. Neither was measured. |

### Every role (A1-1)

| Role | Used for | Fenced? |
|---|---|---|
| `nava_app` in `nava-core` | User requests, record numbers, list counts | **No** (A1-3, A1-4) |
| `nava_app` in `nava-onboard` | Staff commands that change a tenant's indexes or access rules | **Yes** |
| `nava_audit_reader` | Audit pages and exports a user asks for; only reads | **No** |
| `nava_portal` (not built) | A customer's own customers | **No**, on condition: its session check accepts only `active`, on every request, and A1-4 (a) applies |
| `nava_worker`, `nava_groupsync` | Workflow steps, sealing, backfills; copying users from Keycloak | **Yes** |
| `nava_inbound` (not built) | Webhooks and mail: other systems, not people | **Yes**, besides its own state check ([ADR-011-E2](ADR-011-E2-suspended-tenant-state.md)) |
| `nava_erasure` (not built) | Background erasure of one person | **Yes** |
| `nava_relay`, `nava_purge` | Work across tenants | Unchanged: D2's filters |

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
| A deadline stops a handler from opening a new transaction | pgx's documented use of the context; **to be proved by CI-A1-3** |

## Tests

| Test | Must show | Task |
|---|---|---|
| **CI-3, changed** | In each closed state, every fenced pool gets `42501 tenant_closed` and writes nothing, `nava-onboard`'s `nava_app` pool included. Creating a ticket sends no `tenant_fence` call | P22-01 |
| **CI-A1-1** | A pool that declares nothing is fenced. A declaration outside the allowed commands fails lint | P22-01 |
| **CI-A1-2** | One token: 200 when active; `403 tenant_closed` in `closing`, `deleting` and `deleted`; nothing written. A disabled user still gets 401. Tenant B unaffected | P22-01 |
| **CI-A1-3** | A handler held past the limit can't open or commit a transaction. An audit export longer than 60 s still completes | P22-01 |
| **CI-A1-4** | A `nava_app` transaction opened before `closing`, with nothing written yet, delays the export until it ends, and its row is in the export. A later transaction of B doesn't extend the wait | P22-04 |
| **CI-9, changed** | A write to A by any **fenced** role during the export is refused. A user's write gets 403 | P22-04 |
| **CI-A1-5** | A request that began before `copying` can't write after the pause. Tenants that aren't moving send no fence call | Moves |

**API scenarios.** No operation is added. Every tenant route gains `403 tenant_closed` (CI-A1-2). Staff routes treat such a token as any tenant token: 403 `forbidden`.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A1-R1** | For user requests the database no longer has the last word. A `nava-core` process frozen for over an hour between its state check and its transaction (a paused virtual machine) could write after the wait. The recounts after the export and before `deleted` (D4, D13) catch it, unless it wakes after the last count. Low | Solution Architect | A frozen process seen in production, or the next row |
| **A1-R2** | If the gateway ever **replaces** the resolver's state check, A1-3 no longer holds | Solution Architect | The gateway's design starts |
| **A1-R3** | A move can't pause a tenant in its first 17 minutes | Technical Lead | Moves are planned |

## Rejected options

| Option | Why |
|---|---|
| Fence every request (D2 as accepted) | Owner's decision: every request pays for a rare event |
| No fence at all, gateway only | Background jobs never pass through a gateway |
| Decide by database role | `nava-onboard` also logs in as `nava_app`, and would lose the fence |
| Rely on the one-hour suspension alone | Nothing limits a request today, so the hour proves nothing |
| Wait for older transactions of every role, and drop the lock | The wait would include other tenants' long index builds. Moves need the lock anyway |
| Fence all of `nava_app` once moves exist | Every tenant would pay for one tenant's move |

## Consequences

- **P22-01** (TICK-1605) loses its dependency on the spike and gains A1-2, A1-3 and A1-4 (a). **P22-04** (TICK-1608) gains the second list in A1-4 (c). The Technical Lead updates both, PLAN-022, and PLAN-021 where it names P5.
- **The acceptance stack** may keep `offboard.min_suspended` at 2 minutes: that is longer than 60 s plus 10 s. It must not run an audit export across the closing.
- **Accepted risk AR-TICK-1479-02** (work running at suspension has no limit) now has one for API requests. Workflow steps are unchanged.
- **Handbook:** `system/core-tenancy.md`, `adr/adr-021.md`, `adr/adr-022.md`, and a page for this amendment.

## Competitive Gate (ADR-008)

**Result:** N/A. Operator lifecycle only. Parity: I1–I9 held.
