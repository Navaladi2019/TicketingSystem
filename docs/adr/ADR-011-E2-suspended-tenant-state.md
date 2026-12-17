---
type: adr-erratum
id: ADR-011-E2
title: "Erratum E2 to ADR-011-A1: nava_inbound may read the state of its own tenant, so that a suspended tenant gets 403"
status: ACCEPTED
date: 2026-12-17
accepted: 2026-12-17 (Solution Architect verdict, TICK-1591)
issue: TICK-1591
rfc: "none (found by the Technical Lead while updating PLAN-012)"
supersedes: none
amends: "[[ADR-011-A1-customer-labels-in-addresses]] A1-3, check 7 and CI-D3; [[ADR-011-inbound-caller-identity]] D1 and D6"
evidence: "docs/adr/ADR-011/E2/critique/ (both reviews; each tested the grant on PostgreSQL 16)"
deciders: "Technical Lead (found the gap, proposed the grant); Solution Architect (author; verdict); Security & Multi-Tenancy Reviewer (APPROVE); Technical Architect (APPROVE); CTO (no tie-break needed)"
---

# ADR-011 erratum E2: the receiving service can see that a customer is suspended

**Status: ACCEPTED, 2026-12-17** by the Solution Architect, after both reviewers approved and the comprehension check.

**What changes:** the service that receives webhooks and email may look up one more fact about the customer a message is for: whether that customer is switched on.
**Why:** a suspended customer's messages must be refused. The design says so, but it also forbids the service to read where this is stored. As written, it can't be built.
**What you'll see when it's done:** nothing yet, because the service isn't built. Once it and suspension exist, a correctly signed message for a suspended customer gets "access is suspended", and nothing is stored.

**Codes used below:**
- **Tenant** = one customer. Its **`state`**, in the table `tenants`, is `active` when it may work. **[ADR-016](ADR-016-operator-tenant-management.md)** = suspending a tenant, which adds the state `suspended`.
- **[ADR-011](ADR-011-inbound-caller-identity.md)** = how outside systems reach us. Its **D1** lists what the service may do, and its **D6** has two transactions: **tx1** reads the credential, and **tx2** stores the message after the sender is verified. **[A1](ADR-011-A1-customer-labels-in-addresses.md)** = its amendment: **A1-3** has the database rights, **check 7** is the `403` for a suspended tenant, and **A1-5** is the later check for tenants that are moving.
- **`nava-inbound`** = the receiving service, and **`nava_inbound`** = its database role. **Binding** = the database row that says which tenant an address belongs to. **The uniform `401`** = the one answer, always the same bytes, for every failed check, so that it doesn't show the reason. **Mail gateway** = our mail-receiving component. **A1-10** = the rule that a mail sender never learns whether a mailbox exists. **CI-D***n* = ADR-011's tests. **S34**, **S35**, **S67** = the stories for webhooks, email and suspension. **TICK-1317**, **TICK-1319** = S34's tasks for the database and the service.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: E2 touches I1 (tenants can't see each other) and I2 (the tenant comes only from a verified source), and changes neither.

## What was wrong

A1's check 7 and ADR-016 ask for a `403` after verification. A1-3 and CI-D3 say that `nava_inbound` can't read `tenants`, where the state is.

## Decision

| # | Decision |
|---|---|
| **E2-1 · right** | `nava_inbound` gets `SELECT (id, state)` on `tenants`, through the existing policy `tenants_tenant`, which shows a role only the tenant set for its transaction. `nava-inbound` sets that tenant from the address's binding, as D6 says. The worker role `nava_worker` was added to this policy in the same way, to read its tenant's time zone. `nava_inbound` can't read the label, the name or any other column. TICK-1317 builds it. |
| **E2-2 · check in tx2, closed by default** | tx2 starts by reading `state`, before it looks for a duplicate. **Only `active` continues. Any other state, or no row, stores nothing and gets the uniform `401`.** S34 builds this in TICK-1319, because `state` already exists. So a suspended tenant is refused whichever story ships first. |
| **E2-3 · the `403`** | For `suspended`, the answer is ADR-016's `403 tenant_suspended` instead of the `401`. The second of S34 and S67 to ship adds it. It is sent only from tx2, so only a verified sender learns of the suspension. tx1 doesn't read the state. |
| **E2-4 · mail** (S35) | The verified caller is our mail gateway, not the sender. One request can have recipients of several tenants, and each recipient has its own tx2. So mail for a tenant in **any state other than `active`, or with no row,** is **dropped and counted, like mail to an unknown mailbox**. For the gateway it counts as handled: the answer is the same as without that recipient. If no recipient is left, it is the same success as for mail to unknown mailboxes only. A suspension never causes `403` or `503`, because a suspension can last longer than the gateway's retries. The sender learns nothing (A1-10). |

A message whose tx2 read `active` just before the suspension is still stored. ADR-016 accepts this for all running requests.

## Tests

| Test | Must show | Story |
|---|---|---|
| **CI-D3**, changed | `nava_inbound` reads `id` and `state` of its own tenant, and 0 rows of any other or with no tenant set. Every other column of `tenants`, and every write to it, gives `42501` | S34 |
| **CI-D1**, extended | A correctly signed message for a tenant in state `provisioning` (setup not finished) gets the same `401` bytes and stores nothing | S34 |
| **CI-D19**, new | Suspended tenant: a correct signature gets `403`, also for a repeated message; a wrong one gets the `401`. Nothing is stored. After reactivation the same `webhook-id`, signed again with a new timestamp, gets 202 | The second of S34 and S67 |
| **CI-D6**, extended | Mail to a suspended tenant and to an active one in one request: one event, in the active tenant only. The answer is the same as for the active recipient alone. **Mail whose only recipient is suspended** gets the same answer as mail to an unknown mailbox | S35 |

## Residual

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E2-R1** | Mail that arrives while a customer is suspended is lost, and neither the sender nor the customer is told. The customer sees only that the mail isn't there. Low | Solution Architect | S35 is planned, or a customer needs this mail after reactivation |

## Rejected options

| Option | Why |
|---|---|
| Read the state in tx1 | Refusing there would tell unverified callers that a tenant is suspended |
| Add the right only when S67 ships | If S67 came first, S34 could ship without the check and accept messages for suspended tenants |
| Copy the state into the binding, or switch the endpoints off | A second copy that can differ from the first. Reactivating would have to know which endpoints the customer had switched off itself |
| Wait for the check for moving tenants (A1-5) | It isn't planned yet, and it answers another question |

**Dissent:** none. All optional points of both reviews are included.

## Competitive Gate (ADR-008)

**Result:** N/A. It closes a gap in a design that isn't built, and moves no product axis. I1–I9 are unchanged.
