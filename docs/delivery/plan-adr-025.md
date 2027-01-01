---
type: plan
id: PLAN-025
title: Implementing ADR-025 (an installed app gets its own account and its own limited key)
adr: "[[ADR-025-app-principal-and-scoped-tokens]] (ACCEPTED 2026-12-25, TICK-703; PR #1457), with [[ADR-001-A8-app-key-as-tenant-source]], [[ADR-005-A1-app-principal-contract]], [[ADR-012-A2-app-keys-need-second-admin]] and [[ADR-012-E3-run-token-carries-tenant]] (same PR)"
issue: TICK-1681
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1681, three edits folded in)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-025: app accounts and keys

> **Changed on 2026-12-28 by [PLAN-007-A3](plan-adr-007-a3.md):** S20 starts after S85 and S81, S91 after S20 and S88, and both come before S40 (replaces D-25-5). S20 also returns whether a key's issuer is still an administrator, and S92 shows it.

> **Changed on 2026-12-31 by [ADR-007-E4](../adr/ADR-007-E4-agents-before-app-keys.md) ([decision](decisions/2026-12-31-agent-part-before-s40.md)):** the part that the AI triage agent needs comes first, in two merges and a small PR between them, before S40; the rest of S20 and S91 comes after. The task texts say which part is which. What changes here:
> - **D-25-2:** merge 2 lifts the block on naming apps for AI agents only. For ordinary apps all three doors stay closed until the rest of S91.
> - **P25-19 is new** (TICK-1980, `backend-dev`): while an AI agent is installed, one administrator can't change the AI model (ADR-007-E4, E4-6). It ships before merge 2, in an earlier release.
> - **P25-01** gains `kind`, `agent_key` and `records_ever` (from P25-07), and a read right on seven columns for `nava_worker`. The purge of expired keys moves to P25-03, the first task that issues keys.
> - **P25-02** has a part 1: kind `app` in the code, and the block on app ids in rules (from P25-04).

## Summary

**Decided: number formats first, tickets second, screens third.** The first story gives apps an account, a key and one job that reaches no ticket. Everything that decides who sees a ticket comes in the second story, in one merge.

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | **S20**, unparked and grown | TICK-684 | Install an app by API. It creates number formats under its own name | S85 (TICK-1661) |
| 2 | **S91** | TICK-1682 | An app reads and writes the tickets that a rule names it for, once a second administrator agrees | S20; Stitch for the approval screens |
| 3 | **S92** | TICK-1683 | An **Apps** page for administrators | S91; Stitch |

**The one risk that matters most: a rule that names an app before the two-administrator check exists.** Today a rule may contain any account id of the tenant, and today's classifier calls some ways of naming an app "narrowing", so nobody would be asked. If S20 allowed it, such a rule would already be there when S91 opens the tickets. So S20 refuses app ids in rules, and one PR in S91 lifts that together with D13 and D14 (D-25-2).

**Nothing starts now.** S20 needs S85, which waits for S71 and S80.

```mermaid
flowchart LR
  S85["S85<br/>secrets never stored<br/>in replies"]:::ext --> S20
  subgraph S20["S20 number formats"]
    P1["P25-01<br/>tables"] --> P2["P25-02<br/>key, gates"]
    P2 --> P3["P25-03<br/>install, keys"]
    P2 --> P4["P25-04<br/>formats, audit"]
    P3 --> P5["P25-05, 06<br/>kit, handbook"]
    P4 --> P5
  end
  S20 --> S91
  subgraph S91["S91 tickets"]
    P7["P25-07<br/>requests"] --> P8["P25-08<br/>planner and<br/>classifier"]
    P8 --> P9["P25-09<br/>second admin<br/>for keys"]
    P9 --> P10["P25-10<br/>open tickets"]
    P9 --> P11["P25-11<br/>approval screens"]
    P10 --> P12["P25-12, 13<br/>kit, handbook"]
    P11 --> P12
  end
  S91 --> S92["S92 screens<br/>P25-14 to 16"]
  ST["P25-17<br/>Stitch"] --> P11
  ST --> S92
  S20 -.-> PF["P25-18<br/>cost of the check"]
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P25-01 | TICK-1684 | S20 | `postgres-dev` | Two tables, kind `app`, group sync's narrower policies, purge, `address_label` | S85 |
| P25-02 | TICK-1685 | S20 | `core-dev` | Key format, sign-in with a key, scope gate, limits | P25-01 |
| P25-03 | TICK-1686 | S20 | `backend-dev` | Install, change, uninstall; issue, rotate, revoke | P25-01, P25-02 |
| P25-04 | TICK-1687 | S20 | `backend-dev` | Number formats open to apps; the audit log names the app; rules refuse app ids | P25-02 |
| P25-05, 06 | TICK-1688, 1689 | S20 | `qa`, Technical Lead | Kit, handbook | all of S20 |
| P25-07 | TICK-1690 | S91 | `postgres-dev` | Request kind `app_access`; the trigger allows `used_at` once; the database accepts app ids in rules again; `records_ever` (ADR-026 D4a, added by PLAN-026) | S20 |
| P25-08 | TICK-1691 | S91 | `core-dev` | D13 and D14 in one PR | P25-07 |
| P25-09 | TICK-1692 | S91 | `backend-dev` | D16; apps may hold ticket scopes; data for the approval screen | P25-07, P25-08 |
| P25-10 | TICK-1693 | S91 | `core-dev` | Ticket operations open to apps; the 21 places by hand | P25-08, P25-09 |
| P25-11 | TICK-1694 | S91 | `frontend-dev` | Approval screens | P25-09, P25-17 |
| P25-12, 13 | TICK-1695, 1696 | S91 | `qa`, Technical Lead | Kit, handbook | all of S91 |
| P25-14 | TICK-1697 | S92 | `frontend-dev` | Apps screens | S91, P25-17 |
| P25-15, 16 | TICK-1698, 1699 | S92 | `qa`, Technical Lead | Kit, handbook | P25-14 |
| P25-17 | TICK-1700 | — | UX Design Lead | Stitch screens, S91's first | released when S20 starts |
| P25-18 | TICK-1701 | — | `qa`, `Performance pending` | Cost of the key check, 3.2 ms p95 | S20 merged; a CPU slot from the owner |

**Critical path to apps that reach tickets:** S85, P25-01, 02, 03, 05, 06, then P25-07, 08, 09, 10, 12, 13. P25-02 and P25-08 are the least certain. No dates: the start depends on the queue in front of S85.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-25-1** | **S20 (TICK-684) is unparked and becomes the first story** instead of a new one beside it. Its goal, a plugin that writes number formats, is exactly what can be tried without any ticket scope. |
| **D-25-2** | **S20 closes three doors that S91 opens.** Ticket scopes are refused by the API and by a CHECK in the database. App ids are refused in access rules, on every route that takes one **and by the database** (`acl2_tenant_ids()`), because an old `nava-core` would still accept them during a rollout or after a rollback. The access planner gives kind `app` nothing. S91 opens them in this order: the database's block on app ids (P25-07), D13 with D14 (P25-08), D16 (P25-09), the ticket operations (P25-10); all reach `main` in one merge. |
| **D-25-3** | **`entity_type:read` moves to S91.** It reaches no ticket, but its capabilities route asks the access planner, which learns about apps only there. Number formats don't need it. |
| **D-25-4** | **S20 waits for S85.** The rule "a reply with a secret is never stored for replay" (D10) is what TICK-1666 builds, with a CI check. Building it twice would leave two mechanisms. |
| **D-25-5** | **After S85, S20 keeps its place in the queue by board priority.** It is medium and planned last, so S89, S81, S82, S90, S87, S88 and S86, which are medium and planned earlier, go first unless one of them is blocked. The stories marked high go before all of them. S91 must be merged before S41 (a customer's own agent), which uses the same key format and sign-in. **The owner can move S20 forward by raising its priority; no task changes.** |
| **D-25-6** | **The Apps page is its own story.** It changes only the console, so it doesn't hold up S91. The approval screens can't wait: ADR-025 D16 makes it a condition that the approver sees who holds the keys, so they are in S91. |
| **D-25-7** | **The key check is measured in an issue of its own** (P25-18), as TICK-1681 asks: no story waits for its CPU slot. A miss is fixed there. |
| **D-25-8** | **Details the ADR leaves open:** the secret is 64 hex digits and the checksum a CRC-32, so that `_` can separate the parts. Failed lookups have two limits: 120 different failing keys a minute per network, and 10 failures a minute per key and network. Both are guesses, held in constants. |
| **D-25-9** | **No grooming meeting** (as D-23-14, D-24-11): three reviewers checked the design twice and the CTO ruled on it. Fresh readers checked the three stories (no blocker) and S20's four build tasks (twelve blockers, all answered in the texts). S91's and S92's tasks get that check just before their story is released. |

## Confirmed by the Solution Architect

| # | Question | Answer |
|---|---|---|
| **C1** | Two live keys, one has leaked, and the admin rotates it with an overlap of 0. The ADR says "409 with two live keys" | Allowed: the old key is ended first, then live keys are counted. Any longer overlap gets 409. For a key that reaches tickets, rotating still needs the approved request; revoking stops a leak at once |
| **C2** | Above the ceiling of failed lookups, does a **valid** key from the same network get through? | No: 429. Telling them apart needs the lookup that the ceiling avoids. The same key failing again within the minute counts once, and above 10 failures only that key gets 429, so one broken app doesn't lock out the others behind its address. A wrong checksum isn't counted. **Accepted for v1:** someone who floods from the same network can block its apps while the flood lasts |
| **C3** | What does an app with `entity_type:read` learn if no rule names it? | The ticket types and their fields, as staff do, and no right in the capabilities. This follows from D1 (staff path) and D8 |
| **C4** | D-25-2 and D-25-3: S20 refuses app ids in rules, and `entity_type:read` comes later than the ADR's list "scopes in v1" | Both are only an order; at the end of S91 everything is as decided |

## Contracts between the tasks

1. **`identity.Principal.Credential`** (P25-02 sets; 03, 04, 09, 10 read): audience, installation id, effective scopes, share. The zero value means a person, a host backend or an outside user.
2. **`internal/scopedtoken`** (P25-02 builds; 03 uses; S41 and Epic 13 later): `Mint(label, tenant)`, `Parse(raw)`, the scope names.
3. **`x-nava-app-scope`** in the OpenAPI file (P25-02 enforces; 04 and 10 set it). No marker, no access.
4. **One function changes keys** (P25-03 builds; 09 extends): raise `version`, change, count, one audit entry.
5. **`namedApps`** (P25-08 builds; the planner, the classifier and 09's approval data use it). Nothing else decides whether a rule names an app.
6. **Approval data** (P25-09 builds, 11 shows): `apps[]` with `installed_by`, `live_record_keys[]`, `unused_key_requests[]`; for `app_access` the app, action, scopes and `used_at`.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `db/migrations`, `db/grants.yaml`, `internal/db`, `internal/tenancy/isolation` | S20, S91 | S85, S86, S89, S81, S90, S88, S34, S37, S64 and others |
| `api`, `internal/server`, `sdk/ts` | S20, S91 | nearly every story |
| `internal/identity`, `internal/platform/{auth,clientgate,ratelimit}` | S20 | S71 to S73 |
| `internal/authz` | S20 (one query), S91 | S81, S89 |
| `internal/records/pipeline` | S91 | S36, S81 |
| `internal/scopedtoken`, `internal/platform/appauth`, `internal/appinstall` (new) | S20, S91 | S41 later |
| `console/src/admin` | S91, S92 | S74, S87, S88 |

No two open stories change the same file, so these three run one after another, and never beside a story listed here. `tenants.address_label` comes with S20 or S34, whichever is first. S64 and S20: whichever is second lists the two tables for deletion.

## Upgrade

1. **S20:** migrations first; group sync's narrower policies are among them, so they are there before the first app row can be. An old `nava-core` answers a key with 401, and the database stops it from storing a rule that names an app. **Before the first install,** `nava-core` needs `NAVA_INBOUND_FINGERPRINT_PEPPER_FILE` (from S85); without it, installing an app and issuing a key get 422 `secret_store_not_available`.
2. **S91:** migrations, then `nava-core`. An S20 replica still running refuses ticket scopes on install and app ids in rules, and has no ticket operation open, so a mixed fleet gives an app too little, never too much.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| A reminder before a key expires (R4, A2-R2) | First outage from an expired key | Technical Lead |
| Events to outside apps (R3) | TICK-706 settles the loop risk first | Solution Architect |
| Keys for customer functions, agent runs | Epic 13; S41 | Technical Lead |
| Ticket history for apps (`getRecordHistory`) | A tenant asks | Solution Architect |

No isolation, audit or exactly-once work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-P1, P3 | P25-04 (formats), P25-10 (tickets) |
| CI-P2 | P25-04 |
| CI-P4, P6, P10 | P25-02; P6 again in P25-10 |
| CI-P5 | P25-02 (sign-in), P25-03 (routes), P25-05 and P25-12 (two replicas) |
| CI-P7 | P25-01, P25-05 (full sync) |
| CI-P8 | P25-04, P25-10 |
| CI-P9 | P25-03 (database), P25-05 (logs, traces) |
| CI-P11, P14 | P25-03 |
| CI-P12 | P25-08 |
| CI-P13 | P25-01 |
| CI-P15 | P25-09, P25-12 (whole path) |
| ADR-012-A2's scenarios | P25-07 (database), P25-09 (API) |
| Catalogue gate (A8) | P25-01 |

## Carried from TICK-1681

| Condition | Where |
|---|---|
| Group sync's policies no later than the first app row | P25-01, same migrations |
| D13 and D14 together | P25-08, one PR |
| D16 before any app can hold a ticket scope | D-25-2; P25-09 |
| Postgres specialist reviews the trigger and `issued_by` | P25-07; `issued_by` in P25-01 |
| 21 places by hand | P25-10, as a table in the PR |
| Cost of the key check | P25-18 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P25-01, P25-07: forced row security, `tenant_id` in every key; only two purge policies look across tenants |
| I2 tenant from a verified source | P25-02: from the key's row, never from the request |
| I3 least privilege | P25-01: column grants; `nava_worker` gets nothing |
| I4 a write commits with its audit entry | P25-01 (commit check), P25-03 (one function), P25-07 (`used_at`) |
| I5 no leak by reading | P25-08 (planner), P25-10 (the 21 places) |
| I7 nothing twice | P25-03 (replays), P25-07 (an approval works once) |
| I8 contracts | P25-02 (closed unless marked) |
| I6, I9 | Not touched. No event reaches an outside app (TICK-706) |
