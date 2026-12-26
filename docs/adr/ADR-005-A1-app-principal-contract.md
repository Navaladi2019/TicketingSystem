---
type: adr-amendment
id: ADR-005-A1
title: "Amendment A1 to ADR-005: the plugin contract C11 is met by an installation with our own key, not by a Keycloak client"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-703)
issue: TICK-703
rfc: RFC-048 rev 1 (docs/adr/ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md)
supersedes: none
amends: "[[ADR-005-record-numbering]] §3.7 C11 (points 1, 3, 4) and C12"
evidence: "docs/adr/ADR-025/critique/security-round1.md and security-recheck.md"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (C11's purpose is kept; D4 and D5 approved); CTO (accepted the departure from C11)"
---

# ADR-005 amendment A1: how an app may write number formats

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check, with [ADR-025](ADR-025-app-principal-and-scoped-tokens.md).

**What changes:** the conditions under which an installed app may create ticket-number formats. The app gets an account and key from us, instead of an account in our login server.
**Why:** the old text asked for one login-server account per app and customer. Installing would then span two systems and could fail halfway.
**What you'll see when it's done:** an admin installs a number-format app and it can publish formats. It can't change a ticket type, and the history shows the app as the author.
**Codes used below:** **C11**, **C12** = [ADR-005](ADR-005-record-numbering.md)'s conditions for plugins (apps): C11 is a five-point contract, C12 is about who the history names. **Keycloak** = our login server; a **client** is an account in it for a program. **Tenant** = one customer. **Installation** = one app installed for one tenant. **Principal** = the account a request runs as; **`principals`** is the table. **Group sync** = the job that copies accounts from Keycloak. **Scope** = one permission on a key. **ACL** = the tenant's access rules. **Config route** = an API call that changes settings, not records. **Second admin** = by default, a change that gives more access needs approval from another admin ([ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md)). **Publishing a definition** = releasing a new version of a ticket type. **Linking a format** = making a ticket type use it; **re-publishing linked types** = moving those types to a format's new version. **`source`**, **`source_ref`** = the columns of the audit log that say what kind of caller made a change, and which one. **S20** = the story for app-made number formats. **D-numbers** = decisions of ADR-025.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 through ADR-025.

## Decision

| Condition | New text | Status |
|---|---|---|
| **C11 (1)** | One **installation** per (app, tenant), with its own keys. Never a credential shared by tenants | **Changed.** It was one Keycloak client. The purpose holds: no credential spans tenants or picks one |
| **C11 (2)** | The tenant comes from the key's row, written only by the admin's install or key routes, under forced row-level security (D4) | **Met** |
| **C11 (3)** | The app is a `principals` row, and `audit_log.actor_principal_id` is a real foreign key. **The install writes that row**, not group sync | **Changed** in who writes it |
| **C11 (4)** | On record routes: key scopes ∩ installation scopes ∩ ACL, and the ACL counts only where it names the app (D6, D13). **On config routes, key scopes ∩ installation scopes is the right**, because the only rule there today is "tenant admin" | **Met for records. Changed for config routes** |
| **C11 (5)** | `number_format:write` doesn't allow publishing a definition, linking a format or re-publishing linked types (D8) | **Met** |
| **C12** | `source = 'plugin'` and **`source_ref = <installation id>`**, not a client id. The server derives both from the credential, never from the request (D9) | **Changed** in what `source_ref` holds |

So the condition "plugin writes stay off until the plugin principal is specified" is met once ADR-025 is accepted **and** the story that builds ADR-025 has shipped. S20 needs no access rule and no second admin, because D16 asks for one only for scopes that reach records.

## Tests

ADR-005 §5's two plugin tests stay, as ADR-025 CI-P1 (forged tenant) and CI-P2 (a format-only key can't change a ticket type). CI-P8 covers C12: a `source` in the request body changes nothing.

## Residual

A `number_format:write` key can publish formats without a second admin. It is limited to formats, and linking one to a ticket type still needs a person. Owner: Solution Architect. Revisit when a config scope can change who has access.

## Rejected options

| Option | Why |
|---|---|
| Keep C11 (1) as written | Two systems per install, and the customer-facing API would need rights to manage Keycloak clients |
| Say that C11 (4) is met everywhere | Not true for config routes: there is no tenant rule to intersect with |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It restates conditions; ADR-025 carries the tenant-visible effect. Parity: I1–I9 unchanged by this file.
