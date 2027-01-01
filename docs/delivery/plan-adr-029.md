---
type: plan
id: PLAN-029
title: Implementing ADR-029 (support staff read a customer's data only with that customer's approval, for a limited time, and every read is logged)
adr: "[[ADR-029-support-access]] (ACCEPTED 2026-12-26, TICK-40; PR #1491, `main` at `f20968840`); RFC-054 §8 is normative with it"
issue: TICK-1740
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1740, seven corrections folded into the tasks)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-029: support access

> **Changed on 2026-12-28 by [PLAN-007-A4](plan-adr-007-a4.md):** S101 is accepted only after S118 (TICK-1905), TICK-1914 and TICK-1915 are in `main`. S118 goes before S100 and is never open beside S100 or S101.

## Summary

**Decided: asking and agreeing first, reading second.** Before both, one standalone task makes sure that an operator can't change the name and email the customer will see.

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P29-01, no story | TICK-1776 | Operators' tokens carry a name and email they can't edit | plan approved |
| 1 | **S100** | TICK-1773 | Support asks; the customer's administrator approves, refuses or ends. Nothing can be read yet | P29-01; Stitch; a free place among the open stories |
| 2 | **S101** | TICK-1774 | Support reads the approved tickets; the customer sees every read | S100; PR #1489 |
| apart | **S102** | TICK-1775 | A customer without an administrator gets one again | its own design, TICK-1790 |

**The one risk that matters most: an answer that leaves without a log entry, or after access has ended.** So the PR that opens the routes is the same one that brings the check and the log entry before sending (P29-11). Until it merges, a support key gets 403 on every data route.

```mermaid
flowchart LR
  P1["P29-01<br/>locked name, email"] --> S100
  ST["P29-02<br/>Stitch"] --> A5
  ST --> B12
  subgraph S100["S100 ask and agree"]
    A3["P29-03<br/>grant table"] --> A4["P29-04<br/>API"]
    A4 --> A5["P29-05<br/>screens"]
    A5 --> A6["P29-06, 07<br/>kit, handbook"]
  end
  S100 --> S101
  K["PR #1489<br/>key format"]:::ext --> S101
  subgraph S101["S101 read"]
    B8["P29-08<br/>session table"] --> B10["P29-10<br/>session, key,<br/>entry check"]
    B9["P29-09<br/>what is visible,<br/>read-only"] --> B10
    B10 --> B11["P29-11<br/>release, log,<br/>open routes"]
    B11 --> B12["P29-12<br/>screens"]
    B12 --> B13["P29-13, 14<br/>kit, runbooks,<br/>handbook"]
  end
  A1["TICK-1733<br/>ADR-016-A1"]:::ext --> D["TICK-1790<br/>design"] --> S102["S102 restore an<br/>administrator"]
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P29-01 | TICK-1776 | — | `core-dev` | D3a: token, lock, closed account console, upgrade step, or the fallback. Standalone PR into `main` | none |
| P29-02 | TICK-1777 | — | UX Design Lead | Stitch screens, S100's first | none |
| P29-03 | TICK-1778 | S100 | `postgres-dev` | `support_grant`, D10 for grants, the new log words | story start |
| P29-04 | TICK-1779 | S100 | `backend-dev` | Routes for operators and administrators | 01, 03 |
| P29-05 | TICK-1780 | S100 | `frontend-dev` | Screens in both consoles | 02, 04 |
| P29-06, 07 | TICK-1781, 1782 | S100 | `qa`, Technical Lead | Kit with the upgrade test; handbook | 05 |
| P29-08 | TICK-1783 | S101 | `postgres-dev` | `support_session`, D10 for sessions | story start |
| P29-09 | TICK-1784 | S101 | `core-dev` | D4, D5: kind `support`, route gate, `READ ONLY` | story start |
| P29-10 | TICK-1785 | S101 | `core-dev` | D6, D8a: open, redeem, end; entry check; limits | 08, 09 |
| P29-11 | TICK-1786 | S101 | `core-dev` | D7, D8: release and the log of reads; marks the routes | 10 |
| P29-12 | TICK-1787 | S101 | `frontend-dev` | Support view; the customer's list of reads | 02, 11 |
| P29-13, 14 | TICK-1788, 1789 | S101 | `qa`, Technical Lead | Kit, two runbooks; handbook | 12 |
| — | TICK-1790 | S102 | Architecture squad | Design for restoring an administrator | TICK-1733 |

**Critical path:** P29-01, 03, 04, 05, 06, 07, then 09, 10, 11, 12, 13, 14. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 16 to 28 in all, plus reviews. P29-01 and P29-11 are the least certain. No dates and no gantt: S100 waits for a free place among the open stories. **No step needs a CPU slot.**

**Reviewers:** the Security & Multi-Tenancy Reviewer on every task PR except Stitch; the Postgres & Data Modeling Specialist on 03, 08 and the locks in 11; the Technical Architect on 01; the UX Design Lead on 05 and 12.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-29-1** | **Two stories.** Asking and agreeing can be tried without any reading, and it puts the database rules of D10 on `main` before any code can read. An approval in S100 opens nothing. |
| **D-29-2** | **P29-01 goes first, as a standalone PR.** It is the only untested part of the design, and its result decides between the token and the `NAVA_OPERATORS` fallback. The fallback is built in the same task if test 1 or 2 fails. Nothing else in the plan changes then, because both ways fill the same `identity.Operator`. |
| **D-29-3** | **Fit with TICK-1733 and S95:** support code in `nava-onboard` uses only the `nava_onboard` account. S95 then has no eighth use of `nava_app` to remove, and ADR-016-A1 only has to keep D10's rights. S95 and these stories are never open together. **If both can start, S95 goes first,** because it closes a High risk. Neither waits for the other's design. |
| **D-29-4** | **Rights come with the code that needs them** (as D-23-12): `support_session` and its rights are in S101. The new words in the log's checks all go in with S100, so `audit_log` is locked once, not twice. |
| **D-29-5** | **The marks and the release step are one PR** (P29-11). The gate, the read-only transactions and the entry check are merged before it. |
| **D-29-6** | **S101 doesn't wait for S20.** It needs only the key format from PR #1489. Both change the sign-in and access checks, so they are never open together, and the second builds on the first. |
| **D-29-7** | **S102 has a design first.** ADR-029 gives three conditions, but not who restores, who is told when nobody is left to tell, or how long the waiting period is. The design waits for ADR-016-A1, which decides what `nava-onboard` may still do. |
| **D-29-8** | **Two numbers are set by counting, not by a load test:** the answer cap (4 MiB, which the count may only lower) from the largest page a test can build, and the session's request limit (120 a minute until then) from what opening a list and ten tickets sends. Both go into `docs/budgets.md`. |
| **D-29-9** | **No grooming meeting** (as D-23-14, D-25-9): three reviewers checked the design twice and the CTO ruled on it. Fresh readers checked both stories (no blocker) and four tasks, P29-01 and S100's three build tasks (eight blockers, all answered in the texts). S101's tasks get that check before their story is released. |
| **D-29-10** | **Priority medium** for all of it. The owner can move it forward by raising S100; no task changes. |

## Confirmed by the Solution Architect

The ADR left these open. All six are confirmed as written; no amendment is needed.

| # | Question | Answer |
|---|---|---|
| **Q1** | Operator routes keep no replies for repeats. How does a repeated request write once? | The caller's `Idempotency-Key` is a UUID and becomes the id of the grant or session. A repeat finds the row. For a session it returns no link |
| **Q2** | Which tenant's rows does `nava-core` search for a one-time code? | The code carries the tenant id, as the key does, with prefix `nava_supc_`. The tenant is still the one on the row found |
| **Q3** | How are a lapsed request and an expired approval shown? | As computed states `lapsed` and `expired`, never stored (D1) |
| **Q4** | Which `reason_code` values? | `customer_report`, `setup_help`, `incident`, `other`, as a CHECK |
| **Q5** | Is approving twice a success? | No: 409, because the second administrator may have chosen other types. Ending, refusing and withdrawing twice are 200 |
| **Q6** | How does the customer's page list the reads? | One more tenant route, `GET /support-grants/{id}/reads`, for administrators, from the log. RFC-054 §8 doesn't list it. Our own console only, and never marked for support |

**Corrections, all in the task texts:**

| # | What | Task |
|---|---|---|
| 1 | Support asks for "Settings" or "Tickets and settings", never tickets alone: the ticket page needs `config:read` | 02, 05 |
| 2 | If types were approved, `config:read` shows only those types. Settings alone covers all the approver can read, and the screen says so. No types stored: no record visible | 02, 05, 09 |
| 3 | Redeeming a code also checks grant, approver and tenant | 10 |
| 4 | The same `Idempotency-Key` for another grant or operator is 409 | 10 |
| 5 | `nava_app`'s policies on `support_session` are written down; at release, a lock that finds no row is a failed check | 08, 11 |
| 6 | The measurement may lower the 4 MiB cap; raising it goes back to the Solution Architect | 11 |
| 7 | Action `read` is already in `audit_log`; an app joins the CI-S8 cases if S91 merges first | 03, 04 |

## Contracts between the tasks

1. **`identity.Operator`** (01 builds; 04 and 10 use): `PrincipalID`, `Issuer`, `Name`, `Email`; the last two may be empty.
2. **`SupportGrant`** in the OpenAPI file (04 builds; 05 and 12 use): fields and computed states as in TICK-1779. The operator's email is never in it.
3. **Tables, rights and refusal codes:** TICK-1778 and TICK-1783.
4. **The `support` principal** (09 defines, 10 fills, 11 reads): approver's id and groups, and a separate `Support` part with session, grant, operator, scopes, types and expiry.
5. **The entry check** (10 builds; 11 calls it again at release): one function, so both checks are the same.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `deploy/keycloak`, `deploy/compose/keycloak`, `tools/realm-upgrade`, `internal/identity` | P29-01 | S95, S20 |
| `cmd/nava-onboard`, `internal/server/operator*.go`, `operator-console/src` | S100, S101 | S95, S64 |
| `console/src/admin` | S100, S101 | S74, S87, S88, S92, S93, S56 |
| `internal/supportgrant`, `internal/supportrelease` (new) | S100, S101 | nobody |
| `internal/authz`, `internal/tenancy`, `internal/platform/{auth,clientgate,logging,ratelimit}`, the checks in `internal/server` | S101 | S20, S91, S81 |
| Migrations, permission, isolation and registration lists, API definitions | S100, S101 | nearly every story; shared only as `branching-strategy.md` allows |

The Technical Lead compares the lists again before each story branch is created. S64 (removing a customer) and these two: whichever is second lists the tables for export and deletion, sessions before grants.

## Upgrade

1. **P29-01:** run `realm-upgrade --lock-operator-profile`, then roll out `nava-onboard`. A token from before has no name; only filing a request needs one.
2. **S100:** migrations, then both services. An older `nava-core` has no approval route, so requests wait.
3. **S101:** migrations, then `nava-core`, then `nava-onboard` with `NAVA_SUPPORT_CONSOLE_URL`. An older `nava-core` answers a support key with 401. After a rollback of `nava-core` nobody can read; the approvals run out by themselves.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Write access | First case that couldn't be closed without it (ADR-029) | Solution Architect |
| Emergency access, approval in advance | The owner picks B or C on TICK-40 | Solution Architect |
| `getEntityTypeAccess`, `getWorkflowDefinition` | First support case that can't be solved without one | Solution Architect |
| Mail to administrators about a request; they see a notice in the console | First request that lapses unseen | Technical Lead |
| A command in `nava-operator` for support requests | An operator can't use the web console | Technical Lead |

No isolation, consent or audit work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-S1 | P29-03 (grants), P29-08 (sessions), both on the real schema |
| CI-S2 | P29-10, through PgBouncer |
| CI-S3, S11 | P29-09 |
| CI-S4 | P29-09 (gate, transactions), P29-11 (the real marks) |
| CI-S5, S6 | P29-11, on the real schema |
| CI-S7, S10 | P29-10; the operator's email also in P29-04 |
| CI-S8, S12 | P29-04 |
| CI-S9 | P29-04 (grants), P29-11 (reads) |
| D3a, tests 1 to 4 | P29-01 |
| API scenarios (RFC-054 §8) | P29-04, P29-10, P29-11 |

## Carried from TICK-1740

| Condition | Where |
|---|---|
| D10, D5 and D7 before any support route opens | D-29-1, D-29-5 |
| CI-S1 to S12 with the code they cover | table above |
| Operators' sign-in first, with the fallback | P29-01, D-29-2 |
| Restoring an administrator, with Security's three conditions | S102, TICK-1790 |
| Neither this nor TICK-1733 undoes the other | D-29-3 |
| The approval screen says what support will see (R5) | P29-02, P29-05 |
| Runbooks: removing an operator (R4), own accounts at a customer (R9) | P29-13 |
| Answer cap | P29-11, D-29-8 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 03, 08: forced row security, no policy across tenants; CI-S2 |
| I2 tenant from a verified source | 10: from the session's row, never from the key's text |
| I3 least privilege | 03, 08: rights by column, no new role |
| I4 a write commits with its audit entry | 03 (commit check), 04, 10; for reads 11, before sending |
| I5 one authorization layer, no leak by reading | 09: the approver's plan, narrowed; same 404 for hidden and missing |
| I7 nothing twice | 04, 10: a repeat finds the row |
| I8 contracts | 09: a route is closed unless marked |
| I6, I9 | Not touched. Support writes no record, so it starts nothing |
