---
type: adr-amendment
id: ADR-001-A8
title: "Amendment A8 to ADR-001: the row behind an app key is a verified source of the tenant, and two purge policies join the allow-list"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-703)
issue: TICK-703
rfc: RFC-048 rev 1 (docs/adr/ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md)
supersedes: none
amends: "[[ADR-001-platform-blueprint]] I2 and Annex A.3"
evidence: "docs/adr/ADR-025/spikes/security/recheck/rfc048_d4_attack.sql; docs/adr/ADR-025/spikes/postgres/"
deciders: "Solution Architect (author); Technical Architect, Postgres & Data Modeling Specialist, Security & Multi-Tenancy Reviewer (approved these points in RFC-048's re-check); CTO (signed off the two policies)"
---

# ADR-001 amendment A8: an app key's row names the tenant

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check, with [ADR-025](ADR-025-app-principal-and-scoped-tokens.md).

**What changes:** when an installed app calls us with its key, we learn which customer it belongs to from our own record of that key. The clean-up job may also delete expired keys of all customers.
**Why:** the ground rules list every trusted way to learn the customer, and every database rule that reaches across customers. Apps add to both lists.
**What you'll see when it's done:** an app's key works for one customer only. Changing the customer id inside a key makes it useless.
**Codes used below:** **I1**, **I2**, **I3** = ground rules of [ADR-001](ADR-001-platform-blueprint.md): customers are walled off in the database; the tenant comes only from a source we verified; each database role has the fewest rights it needs. **Tenant** = one customer. **Annex A.3** = its list of database roles and of the policies allowed to reach across tenants. **RLS** = the database's own tenant filter. **`scoped_token`** = the table of app keys, which stores only a hash of each. **`principals`** = the table of accounts. **`nava_app`**, **`nava_groupsync`**, **`nava_purge`** = the database roles of the API, of the job that copies accounts from our login server, and of the clean-up job. **DM-6** = the CTO's sign-off on the two policies, given on 2026-12-25. **Resolver** = the code in our API that turns a key or sign-in into a tenant and an account. **Kinds** of account: `user` (staff), `integration` (a server account that our operators register), `external` (a customer's customer, also called outside user) and the new `app`.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. This file changes ADR-001's own text; I1 and I3 hold, and I4 to I9 aren't touched.

## Decision

| # | Decision |
|---|---|
| **A8-1 · I2 gains one source** | The **`scoped_token` row**, which we write when a tenant admin installs an app or issues a key. The key carries a tenant id, but that id only says whose rows to search. The lookup sets that id as the RLS tenant for its own read only. The tenant is the one on the row found there by the hash of a 256-bit secret. The resolver hands on no tenant until every check has passed: the key isn't revoked or expired, the installation is enabled, the account isn't deleted and the tenant is active. This is [ADR-017](ADR-017-outside-users.md)'s rule for portal sessions, applied to apps. |
| **A8-2 · A.3 allow-list** | Two entries, for `nava_purge` only: `scoped_token_purge_select` (`FOR SELECT`) and `scoped_token_purge` (`FOR DELETE`), both `USING (expires_at < now() - interval '24 hours')`. Column grant: `tenant_id, id, expires_at`. **No lookup policy is added.** Any other entry needs a new sign-off (DM-6). |
| **A8-3 · grants** | `nava_app` gains INSERT on `principals` for kind `app` only (by policy), and UPDATE on `deleted_at`, which uninstalling sets. PostgreSQL grants a column for the whole table, so this column also becomes writable on outside-user rows, which `nava_app` may already update in other columns. The migration's review must note it. `nava_groupsync`'s policies narrow from `kind <> 'external'` to `kind IN ('user', 'integration')`, so it no longer sees app rows. No role is added. |

## Tests

| Test (ADR-025) | Must show |
|---|---|
| CI-P1, CI-P4 | A forged tenant header or body changes nothing. A key relabelled with another tenant's id gets 401 and 0 rows, also through PgBouncer on a connection that has just served that tenant |
| CI-P7 | `nava_groupsync` sees 0 app rows |
| The catalogue gate (the check after each migration that roles, grants and policies are exactly as listed) | The two policies are listed exactly as in A8-2, and no other new one exists |

## Residual

The holder of a key can read the tenant's id from it (ADR-025 R6). The id grants nothing. Owner: Security & Multi-Tenancy Reviewer. Revisit if a tenant id becomes secret anywhere.

## Rejected options

| Option | Why |
|---|---|
| Find the row by hash alone, through a policy outside the tenant rule | A wider allow-list, and a unique key without `tenant_id` |
| Take the tenant from the id in the key | The caller would choose the tenant, which I2 forbids |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It records a source and two clean-up policies; ADR-025 carries the tenant-visible effect. Parity: I2 gains one source that we write ourselves, and I1 and I3 to I9 are unchanged.
