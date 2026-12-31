---
type: adr-amendment
id: ADR-016-A2
title: "Amendment A2 to ADR-016: nava-directory also records requests to give a customer an administrator again"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1790, PR #1663)
issue: TICK-1790
rfc: "RFC-064 rev 1, section 6 (docs/adr/ADR-031/rfc/RFC-064-restore-an-administrator.md)"
supersedes: none
amends: "ADR-016-A1: \"What nava-directory accepts\", \"Database\", A1-8, CI-A4, CI-A6, the I1 and I3 row, and the texts for AR-030 and AR-TICK-1479-01"
evidence: "docs/adr/ADR-031/spikes/ (PostgreSQL 16.10, also on the real schema)"
deciders: "Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer, Postgres & Data Modeling Specialist (approved as part of RFC-064); CTO"
---

# ADR-016 amendment A2: restores go through `nava-directory`

**Status: ACCEPTED, 2027-01-01**, by the Solution Architect, together with [ADR-031](ADR-031-restore-an-administrator.md), which decides the procedure. This file only says what that changes in [ADR-016-A1](ADR-016-A1-operator-service-least-access.md). Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9.

**What changes:** we plan a small internal service that checks our staff's sign-ins. It gets three more tasks: it records when one of our staff asks to give a customer an administrator again, when a second one confirms it, and when one of them stops it. For that it may write to the database for the first time.
**Why:** the service our staff use directly must not be able to record this on its own. Someone who broke into it could then name an administrator for any customer.
**What you'll see when it's done:** a test takes every password of the service our staff use, tries to start such a request without a signed-in staff member, and is refused. With two staff members signed in, the request appears in the customer's ticket system, and an alert for two of our people is raised.

**Codes used below**
- **Tenant** = one customer. **Operator** = one of our staff. **Restore** = one run of ADR-031's procedure, one row in the table **`admin_restore`**: filed by one operator, confirmed by another, then shown to the tenant's staff for 7 to 30 days before the person becomes administrator.
- **`nava-onboard`** = the service operators use. **`nava-directory`** = the small service, decided in ADR-016-A1 and not built yet, that checks their sign-ins and makes calls to Keycloak, our sign-in system; its database role is **`nava_directory`**. **`nava-groupsync`** = the job that copies users from Keycloak, and that makes the person administrator.
- **Subject** of a log entry = the kind of thing it is about. **Commit check** = the database's test, when a transaction ends, that each change has its log entry. **Catalogue check** = our CI test that the database's rights and policies are exactly the listed ones. **Policy generator** = our tool that writes the usual log policies.
- **A1-8**, **CI-A4**, **CI-A6** = the alerts and two tests of ADR-016-A1. **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md). **CI-R*n*** = tests of ADR-031. **P*n***, **R*n***, **G*n*** = cases of its [trials](ADR-031/spikes/README.md).

## Decision

| # | Decision |
|---|---|
| **A2-1 · three calls** | `nava-directory` also accepts **file, confirm and stop a restore**, for `active` tenants only. It checks the operator's token as for every call, and takes the operator's name and address from that token, never from the request. **None of the three changes Keycloak.** `nava-groupsync` does that later. |
| **A2-2 · it can write, two things only** | `nava_directory` is no longer read-only. It inserts and updates `admin_restore`, and adds entries with the subject `admin_restore` to the tenant's `audit_log` and to our `platform_audit_log`. Every other table stays read-only for it. A trigger lets it file a restore, confirm one that another operator filed, and stop one before the person is placed. Any other change is refused. |
| **A2-3 · what it can read in addition** | Only for the one tenant that the call names and the service sets for the transaction, as today: `tenants (id, state, state_version)`, `tenant_admin_group`, `group_members`, and `principals (tenant_id, id, kind, enabled, deleted_at, email, keycloak_user_id)`. For the commit check, and only for that subject: `audit_log (tenant_id, occurred_at, txid, subject_type, subject_id, version_after)` and `platform_audit_log (txid, subject_type, subject_key)`. It could already read `tenant_email_domain`. |
| **A2-4 · policies by hand** | One row policy per table, each limited to that tenant. The platform log has no tenant, so its policies name only the subject; those on `audit_log` name both. Our policy generator would allow every subject, so these are written by hand. The catalogue check pins these. |
| **A2-5 · alert** | `AdminRestoreConfirmed` (warning), at the second operator's confirmation, to the two people of [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md) D7. As with the other alerts, it reaches a person only once alert mails are built. |

```mermaid
flowchart LR
  O["Two operators, each signed in"] --> N["nava-onboard<br/>can only read restores"]
  N -->|"operator's token"| D["nava-directory<br/>checks it, writes the restore"]
  D --> P[("PostgreSQL<br/>admin_restore")]
  P --> G["nava-groupsync<br/>waits, checks again"]
  G --> K["Keycloak<br/>administrators group"]
```

## Texts that change in ADR-016-A1

| Place | Change |
|---|---|
| "What `nava-directory` accepts" | Gains A2-1 |
| "Database", `nava_directory` | "read only" becomes A2-2 and A2-3. Its 2 connections stay |
| Invariants, I1 and I3 | "`nava_directory` can't write" becomes "can write only restores and their log entries" |
| A1-8 | Gains A2-5 |
| Text for AR-030 | "no write access to the database" becomes "it can write only restore requests and their log entries" |
| Text for AR-TICK-1479-01 | Added at the end: "With the copied sessions of two operators, it can file and confirm a restore. The tenant's staff see it for at least 7 days and can stop it, and an alert is raised (`AdminRestoreConfirmed`)." |

**The ratings stay as they are.** Whoever takes over `nava-directory` holds its Keycloak secret, and with that can already reset a password and sign in as any customer's administrator (AR-030). A false restore gives less, and later.

## Tests

| # | Test |
|---|---|
| **CI-A4** | Gains the three calls, in every tenant state, with another tenant's restore. All three leave Keycloak unchanged |
| **CI-A6** | Gains: `nava_onboard` can't insert, change or delete a restore |
| **CI-R2, CI-R12** (ADR-031) | Without an operator's token nothing can be filed or confirmed. `nava_directory` can't log another subject. Each role is tested on its own connection |

**Tried:** `nava_onboard` is refused (P20). `nava_directory` files and confirms on the real tables with exactly these rights (R1), and can't log another subject (G3). **Not tried:** the service itself, which doesn't exist yet. The role was made for the test.

**API test scenarios:** the public routes and their answers are in ADR-031. If `nava-directory` is down, file, confirm and an operator's stop answer 503. Staff of the tenant can still stop a restore, because that goes through `nava-core`, the API customers use.

## Invariants

| Invariant (ADR-001) | Effect |
|---|---|
| I1 tenant wall, I3 least rights | Hold. Own-tenant policies only. No role beyond those ADR-016-A1 decided |
| I4 one write path, I7 safe to repeat | Hold. The log entries commit with the change. `nava-core` and `nava-groupsync` also change a restore, but the same trigger checks all of them. A repeated call is found by the restore's id and writes nothing |
| I2, I5, I6, I8, I9 | Unchanged |

## Risks and residuals

None beyond ADR-031 and the changed texts above. **Owner of those texts:** Security & Multi-Tenancy Reviewer. **Revisit:** `nava-directory` is to write anything but restores and their log entries.

## Rejected options

| Option | Why |
|---|---|
| `nava-onboard` writes the restore | A taken-over service would only have to invent two names |
| `nava-directory` stays read-only and signs a statement for another service (runner-up) | Needs a new key, and a program that checks it |
| `nava-directory` also makes the person administrator | It would have to keep time and repeat the checks of `nava-groupsync` |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. An internal service gains a right; the effect for customers is in ADR-031. Parity: I1 to I9 unchanged.
