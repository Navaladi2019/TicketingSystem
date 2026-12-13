---
type: adr-amendment
id: ADR-013-A2
title: "Amendment A2 to ADR-013 D8: a 'No group' queue so a ticket with no assignment group can be found; onboarding routes nothing by default"
status: ACCEPTED
accepted: 2026-12-11 (Solution Architect verdict, TICK-1529, PR #1263)
date: 2026-12-11
issue: TICK-1529
rfc: none (one screen and two small API reads; see docs/adr/ADR-013/A2/README.md)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D8 (workspace queue; 'Move to one of my groups' for tenant admins). Decision D-3-28 (2026-11-09) stands."
source: "TICK-1529, found by the S48 acceptance kit: a portal ticket is in nobody's queue."
evidence: "Code read at `main` 641dd019a and S48 branch 61f8d5f8a; files cited below. Query-plan spike by the Technical Architect (docs/adr/ADR-013/A2/critique/technical-architect-round1.md)."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 CHANGES, the one blocking item applied); Security & Multi-Tenancy Reviewer (round 1 APPROVE, conditions applied); CTO (no tie-break needed)"
---

# ADR-013 amendment A2: the "No group" queue

> **Status: ACCEPTED** on 2026-12-11 by the Solution Architect (TICK-1529, PR #1263). The Security & Multi-Tenancy Reviewer approved. The Technical Architect asked for one blocking change, the sort order in A2-2, which is applied; nothing was contested.
>
> **Invariants source.** The project description lists no invariants, so this is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1.

## In plain words

- **What changes:** the support staff's ticket queue gets a second view, **No group**, listing tickets that no team has been given yet. Administrators can hand such a ticket to any team.
- **Why:** a ticket raised in the portal, the customer's self-service pages, isn't given to a team, and the queue shows only tickets that belong to your teams. So on a new customer's system nobody sees it.
- **What you'll see when it's done:** raise a ticket in the portal, sign in as that customer's administrator, and the ticket is listed under **No group**, with a count. Give it to a team and it moves to that team's queue.
- **What doesn't change:** tickets aren't given to a team automatically unless the customer sets that up.
- **Codes used below:** *A2-n* = this amendment's rules. *D8* = ADR-013's list of screens. *D-3-28* = the decision that administrators sort tickets with no team. *S48* = the story that builds the queue. *I1–I9* = the platform's fixed rules.

## Terms

| Term | Meaning |
|---|---|
| **Group** | A team, managed in the customer's sign-in system (Keycloak) and copied in by `nava-groupsync`. |
| **Assignment group** | The group a ticket is given to: column `records.assignment_group_id`, `NULL` when there is none. |
| **Access policy** | A ticket type's published rules for who may read and write which tickets. |
| **Fulfiller** | Someone who works tickets: they hold the policy's `internal` right on the type. |
| **Tenant admin** | A member of the tenant's `admins` group. |
| **`incident`, `request`, `change`** | The ticket types every tenant starts with. |
| **Policy predicate** | The access policy compiled to an SQL condition, so a list returns only rows the caller may read. A list query may be split into several parts, or **arms**. |
| **Masked property** | A field the access policy hides from the caller. |
| **`/records` client gate** | The check that the calling app is one the tenant has enabled; otherwise 403 `client_not_enabled`. |
| **Agreement fixtures** | Test data that checks the policy gives the same answer in SQL and in the Go function `authz.Allows`. |
| **Isolation registry** | The list in `internal/tenancy/isolation` of paths that cross-tenant attack tests run against. |

## Decision

| # | Rule |
|---|---|
| **A2-1** | **Queue view.** The workspace queue has two views: **My groups** (as today, the default) and **No group**: tickets of the chosen type whose assignment group is empty, with the same state filter, sort and paging. Every fulfiller gets it, for every type that has an assignment group; the access policy decides which rows. The tab shows the list's `total`, refreshed as the queue is. Someone in no group can still open it. |
| **A2-2** | **List filter.** `GET /api/v1/records/{entity}` accepts `filter[<property>][empty]=true` on a property mapped to `assignment_group_id`, `assignee_id` or `requester_id`. It adds `r.<column> IS NULL`, ANDed with the policy predicate and other filters. A masked property is 400 `masked_field`; any other property, or any value but `true`, is 400 `validation_failed`. **Sort order:** with no data-field filter, a page sorted by `updated_at` puts `r.<column>` first in each arm's `ORDER BY`, in the sort's direction (`DESC NULLS FIRST` or `ASC NULLS LAST`). A page sorted by `state` does the same for the assignment group only. The column is `NULL` in every row, so row order and cursors don't change. If several columns have the filter, the assignment group is used. |
| **A2-3** | **Handing over.** For a tenant admin, the ticket page's group picker lists every live group of the tenant, not only their own. New read `GET /api/v1/groups`, tenant admins only: `200 {items:[{id, path}], truncated}`, tenant-relative paths, sorted, at most 1,000. The tenant-admin check (`authz.RequireTenantAdminTx`) is the first statement of the tenant transaction. A path outside the tenant's prefix is dropped and logged, as `GET /api/v1/principals` (ADR-013) does. It has the `/records` client gate. Everyone else keeps "Move to one of my groups". The picker still makes [[ADR-013-E5-blank-fields-on-the-ticket-page]]'s check before saving: that the user may still change the field, and that nobody has changed it meanwhile. |
| **A2-4** | **No default routing.** Onboarding publishes no routing workflow and sets no default group. A tenant that wants routing publishes a workflow, as today. This work adds to `docs/operator/onboarding.md` a section saying so, and that onboarding creates no `service-desk` group: the tenant creates one, then publishes a policy that names it. |
| **A2-5** | **Bad routing fails fast.** In `recordports.mapError`, `ErrAssignmentGroupRemoved` becomes a validation rejection. Today it falls through as retryable, so a workflow naming a removed group is tried 10 times over about four minutes before it fails. |

**Which tenants and types.** A2-1 is a view over existing data, so it covers every tenant, old tickets included, with no migration. `request` and `change` have no policy until an admin publishes one, and until then nobody can raise them. Once one is published, the view covers them too. A tenant whose incident policy predates 2026-12-01 may lack the `internal` right; its admin must publish a policy that grants it before the workspace lists the type.

```mermaid
flowchart LR
  P[Portal ticket, no group] --> N[No group view<br/>tenant admins by default]
  N -->|admin picks a group| G[That group's queue]
  P -->|tenant's own routing workflow, if any| G
```

**Why the sort order matters.** PostgreSQL treats `column = value` as fixing a column for sorting, but not `column IS NULL`. Without the prefix it walks the newest-first index `records_list_updated` and discards every ticket that has a group. In the spike (200,000 tickets, the oldest 2% with no group) one page read 16,049 buffers without the prefix and 7 with it. Sorting by `created_at` keeps today's order: no index would serve the prefix.

## Why not route automatically

- **There's nowhere to route to.** Onboarding creates only `admins` and `auditors` (`internal/onboard/onboard.go`). The default policy is published then, so it has no service-desk rule, and it is never republished (`PublishIfNone`).
- **A workflow can't tell that the group is missing.** A record with no group has no such key (`store.Record.Payload`). For a missing key `eq` and `in` are false and `ne` is true (`def.Condition.Holds`), just as for a group with another id. So a default workflow would overwrite a group someone chose. On existing tenants it would also run alongside their own routing.

## Options considered

| Option | Verdict |
|---|---|
| **C. "No group" view** | **Chosen**, with A2-3 so an admin can pass the ticket on. The existing index `records_list_group` serves it, given A2-2's sort order. |
| A. Onboarding publishes a routing workflow (Technical Lead's default) | Rejected for now, for the two reasons above. It would also need a new workflow condition, and a ticket still disappears if the run fails. |
| B. Default group in the ticket type's schema | Rejected. A removed group blocks every new ticket. Reads apply the default to old tickets, but the column stays `NULL`, so the page and the queue disagree. |
| D. Default group as a per-type setting, applied in the same save | **Deferred; the shape to build when routing is needed.** A create with no group takes the setting's group if it is live, else stays empty and shows in the view. Like the requester default (D-3-28 A4). Needs a setting, its API and a screen. **Trigger:** a tenant asks for it, or admins find sorting by hand too slow. |
| E. Let the service desk read tickets with no group | Still deferred (D-3-28). It changes the access-rule language in Go, SQL and the database check. |
| F. Put them in the `admins` group | Rejected. Nobody could tell "not sorted yet" from "an admin's job". |

## Tests

| # | Case | Expected |
|---|---|---|
| 1 | Fresh tenant: a requester raises an incident in the portal; the admin opens the queue | In **No group**, counted; not in **My groups** |
| 2 | The admin gives it to a group they aren't in | One `PATCH`. It leaves the view and is in that group's queue |
| 3 | A service-desk member who isn't an admin opens **No group** | Only tickets the policy lets them read; under the default policy, at most ones they raised |
| 4 | Filter plus policy, across the Go/SQL agreement fixtures | Exactly the rows `Allows` lets the caller read whose column is empty |
| 5 | Cursor paging over more than one page, sorted by `updated_at` both ways | No row twice or missed |
| 6 | `EXPLAIN` of the view's page and count for an all-rows reader, with the tickets that have no group being the oldest; with and without the state filter; sorted by `updated_at` and by `state` | An index scan whose name is `records_list_group` or `records_list_group_state`, and no `Sort` |
| 7 | Workflow sets a removed group; then another tenant's group | The same for both: one attempt, run fails, ticket unchanged |
| 8 | Fulfiller in no group; assignment group masked | View opens; tab absent |

### API test scenarios

| Operation | Scenarios |
|---|---|
| `GET /api/v1/records/{entity}` with `[empty]` | 200 on each of the three columns, alone and with a state filter; 400 `masked_field` on each column, identical whether or not a ticket matches and with no total (extend `s10MaskOracle`); 400 `validation_failed` for state, a data field, an unknown field, `=false`, and the key repeated; 401; 404 unknown type; tenant B's token never sees or counts tenant A's tickets; a cursor from the unfiltered list is 400 `invalid_cursor`; writes nothing. |
| `GET /api/v1/groups` | 200 for a tenant admin: own live groups only, no removed group, relative paths; 1,001 groups gives 1,000 and `truncated: true`; 401; 403 `forbidden` for a non-admin, a member of a subgroup of `admins`, and any caller in a tenant with no admins group; 403 `client_not_enabled`; 429; tenant A's admin never sees B's groups; forged `X-Tenant-Id` ignored; isolation-registry entry; writes nothing. |

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant wall, I2 tenant from the token | Hold. Both reads run in `InTenantTx` under row-level security, with an explicit `tenant_id`. |
| I4 one write pipeline | Holds. Handing over is the existing `PATCH` with `If-Match`. |
| I5 one authorization layer, masks | Holds. The filter only narrows the policy predicate and is refused on a masked field. No access rule changes. |
| I6 durable path | Holds. A2-5 is activity code; no workflow code changes. |
| I8 configuration, not code | Holds. Routing stays the tenant's workflow. |
| I3, I7, I9 | Not engaged. |

## Competitive Gate (ADR-008)

**Result:** N/A. It closes a gap in a screen and moves no product axis.

## Residual risks

| Id | Risk | Rating | Owner | Revisit when |
|---|---|---|---|---|
| `AR-TICK-1529-01` | Nobody is notified: a ticket waits until an admin looks at the queue. | Low | Technical Lead | A tenant asks for routing (option D) or for notifications |
| `AR-TICK-1529-02` | Not covered: a ticket whose group was removed or has no members, and custom types with no assignment group. They are in no queue. The removed-group part is already accepted as `AR-TICK-529-01`. | Low | Solution Architect | A tenant reports a stranded ticket |
| `AR-TICK-1529-03` | If a tenant's own policy lets nobody read tickets with no group, the view is empty for everyone. | Low | Technical Lead | It is seen once |

All three are in `docs/security/accepted-risks.md`.
