---
type: adr-erratum
id: ADR-012-E3
title: "Erratum E3 to ADR-012: the agent run token carries its tenant id, so its lookup policy isn't needed"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-703)
issue: TICK-703
rfc: RFC-048 rev 1, §4 (docs/adr/ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md)
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D6 and Consequences (the allow-listed lookup policy)"
evidence: "docs/adr/ADR-025/spikes/security/recheck/rfc048_d4_attack.sql (the same lookup, on app keys)"
deciders: "Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist (approved RFC-048 rev 1, which contains this change)"
---

# ADR-012 erratum E3: the run token says whose rows to search

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check, with [ADR-025](ADR-025-app-principal-and-scoped-tokens.md).

**What changes:** the short-lived key that a customer's own AI agent gets for one run (one piece of work on one ticket) now has the same format as an app's key, with the customer's id inside.
**Why:** with a fully random key, the database must search all customers' keys to find the right one. With the id inside, it searches only that customer's.
**What you'll see when it's done:** nothing. It isn't built yet; it will be built this way from the start.
**Codes used below:** **Run token** = that key. **Tenant** = one customer. **`agent_run_token`** = its table. **Lookup policy** = a database rule that lets one query look across tenants; each needs an entry on [ADR-001](ADR-001-platform-blueprint.md)'s allow-list. **D6** = [ADR-012](ADR-012-ai-in-workflows.md)'s decision on run tokens. **Attempt** = one try of a run; a retry starts a new one. **Address label** = a random name per tenant that tells the router which copy of the platform to use. **Audience** = which of our interfaces a key works on; **`agent_tools`** = the tools an agent may call. **S41** = the story that builds outside agents.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001: I1 (tenants walled off) is stronger, with one exception fewer. I2 (tenant only from a verified source) holds, because the id only says where to look and the row gives the tenant.

## What was wrong

ADR-012 calls the run token *opaque* and plans "one new allow-listed lookup policy (`agent_run_token`)". That policy is avoidable. A token without a tenant id also can't be routed once tenants are spread over several copies of the platform ([ADR-021](ADR-021-customer-pods.md)).

## Decision

| # | Decision |
|---|---|
| **E3-1 · format** | The run token uses ADR-025 D11's format with its own prefix: address label, tenant id, 256-bit secret, checksum. The hash covers everything before the checksum. Its audience is `agent_tools`, and no other interface accepts it: each one reads only its own token table and checks the prefix. |
| **E3-2 · no lookup policy** | It is looked up by `(tenant_id, token_hash)`, under the normal tenant policy; the id in the token sets the tenant for that read only. The planned allow-list entry is dropped. |
| **E3-3 · unchanged** | The table and its name, and every rule of D6: bound to tenant, run, attempt, record and tools; checked on every call; no renewal; dies with the run or the attempt. |

## Tests

In S41: a run token relabelled with another tenant's id gets 401 and 0 rows. A run token on `/api/v1`, or an app key on the agent tools, gets 401 (ADR-025 CI-P10). The catalogue gate (the check after each migration that policies are exactly as listed) shows no policy on `agent_run_token` outside the tenant rule.

## Residual

Whoever holds a run token can read the tenant's id from it, as with app keys (ADR-025 R6). The id grants nothing.

## Rejected options

| Option | Why |
|---|---|
| Keep run tokens fully random | One more policy that looks across tenants, and no way to route |
| Move run tokens into the app-key table | Workers would need to write to the table of 90-day keys |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. Internal mechanics of a feature that isn't built. Parity: I1–I9 unchanged.
