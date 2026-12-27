---
type: plan
id: PLAN-023-A1
title: Implementing ADR-023-A1 (an installed app calls outside systems only through connections that an admin sets up)
adr: "[[ADR-023-A1-connections]] (ACCEPTED 2026-12-26, TICK-704; PR #1463, `main` at `e307cd40`); RFC-051 §3, §4, §9 and §10 are normative with it"
issue: TICK-1704
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1704, edits folded in)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-023-A1: connections

## Summary

**Decided: two stories. First an administrator sets a connection up, then an app calls through it. Neither starts now.**

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | **S93** | TICK-1705 | An admin gives an app a connection, on screen or by API; a second admin agrees if the app can reach tickets | TICK-706 accepted; S85, S92 (with S20 and S91) and TICK-1703 merged |
| 2 | **S94** | TICK-1706 | An app makes calls; a lost answer never leads to a second issue | S93; S86; the first apps-platform story that runs an app's code |

**The one risk that matters most: an approval that covers less than what happens.** A second admin agrees that an app may read tickets, while the first one points its connection at their own server. The lock and the approval's exact content prevent that. An older server that is still running during a rollout knows neither, so the database checks too (D-23A1-3).

```mermaid
flowchart LR
  R["TICK-706 accepted"]:::ext --> S93
  M["S85, S20, S91, S92<br/>TICK-1703 merged"]:::ext --> S93
  R --> ST["12 Stitch"]
  subgraph S93["S93 set up"]
    A1["01 tables"] --> A3["03 API,<br/>second admin, lock"]
    A2["02 address rules"] --> A3
    A3 --> A4["04 screens"]
    A4 --> A5["05, 06<br/>kit, handbook"]
  end
  ST --> A4
  S93 --> S94
  X["S86 merged"]:::ext --> S94
  H["First story that<br/>runs app code"]:::ext --> S94
  subgraph S94["S94 call"]
    B1["07 call table"] --> B2["08 call, search,<br/>suspension"]
    B2 --> B3["09 once"]
    B3 --> B4["10, 11<br/>kit, handbook"]
  end
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

All are in `backlog`. Issue numbers run from TICK-1707 (P23A1-01) to TICK-1718 (P23A1-12).

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P23A1-01 | TICK-1707 | S93 | `postgres-dev` | `app_connection`, the approval's columns, kind `connection`, two checks against older servers | story start |
| P23A1-02 | TICK-1708 | S93 | `core-dev` | Rules for addresses, paths and headers; the URL builder; fuzz test | story start |
| P23A1-03 | TICK-1709 | S93 | `backend-dev` | Routes, second admin, approval content, lock, uninstall | 01, 02 |
| P23A1-04 | TICK-1710 | S93 | `frontend-dev` | Connection screens, approval screen | 03, 12 |
| P23A1-05, 06 | TICK-1711, 1712 | S93 | `qa`, Technical Lead | Kit with the upgrade test; handbook | 03, 04 |
| P23A1-07 | TICK-1713 | S94 | `postgres-dev` | `app_connection_call`, the worker's rights, two purge policies | story start |
| P23A1-08 | TICK-1714 | S94 | `core-dev` | The call, limits, search for the key, suspension | 07 |
| P23A1-09 | TICK-1715 | S94 | `core-dev` | `once`, all its rules | 08 |
| P23A1-10, 11 | TICK-1716, 1717 | S94 | `qa`, Technical Lead | Kit; handbook | 09 |
| P23A1-12 | TICK-1718 | — | UX Design Lead | Stitch screens for S93 | TICK-706 accepted; TICK-1700 |

**Critical path:** TICK-706 and its first story that runs app code, then S93 (01, 03, 04, 05, 06) and S94 (07 to 11). **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 14 to 24 in all, plus reviews. P23A1-03 and P23A1-09 are the least certain. No dates and no gantt: the start depends on TICK-706. No step needs a CPU slot.

**Reviewers:** the Security & Multi-Tenancy Reviewer on every task PR; the Postgres & Data Modeling Specialist on 01, 07 and the lock in 03; the Technical Architect on 09.

**Changed by [PLAN-026](plan-adr-026.md) (2026-12-26, ADR-026 accepted):** S94 waits for S97 (TICK-1745), the first story that runs app code. P23A1-09 also stores a `once` answer until the execution ends. S94 gains P26-16 (TICK-1763): connections in an app's manifest, and an admin's test call. `execution_id` is `uuid`.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-23A1-1** | **Two stories.** Setting up can be tried without any app code; calling can't. S93 rests on TICK-706's accepted design, S94 on its first running code as well. |
| **D-23A1-2** | **Screens are in S93,** not a later story. ADR-023-A1 needs the approver to see the definition and the warning about whose account a key belongs to (C4). That is why S93 waits for S92's Apps page. |
| **D-23A1-3** | **The database checks two things itself,** because an S92 or older `nava-core` still runs during the rollout, or again after a rollback. (1) An `add_scope` approval can't be used if the app's connections differ from those it lists; an empty list from before S93 counts as "none". The check locks the installation itself, because it can't rely on older code. (2) An uninstalled app can't keep a connection. Stricter than the ADR, which needs no amendment; this row is the record (Q1). |
| **D-23A1-4** | **Rights come with the code that needs them** (as D-23-12): the worker's in S94, so S93 leaves no service able to use a connection's key. |
| **D-23A1-5** | **The connection code runs its own retry loop** and calls `adapter.Invoke` once per attempt. `Invoke` retries only with an idempotency key, which a `repeatable` call doesn't have, and its own retries would skip the checks that A1-1 wants before every attempt. **See Q2.** |
| **D-23A1-6** | **Task texts name what TICK-706 may still change** (type of the execution id, how the engine's request arrives) and leave it open. Before each release the Technical Lead rereads the story against TICK-706's design and runs the readiness check on its tasks. Fresh readers checked both stories now. |
| **D-23A1-7** | **No grooming meeting** (as D-23-14, D-25-9): three reviewers checked the design twice and the CTO ruled on it. |

## Confirmed by the Solution Architect

| # | Question | Answer |
|---|---|---|
| **Q1** | May the database enforce the two checks of D-23A1-3? The ADR puts both in `nava-core` only | Yes. During the rollout, an uninstall through an old server then fails while the app has a connection, instead of leaving the key behind; one admin can still disable the app |
| **Q2** | ADR-023 D18 says "retry only with an idempotency key", A1-6 lets `repeatable` calls retry without one. Is D-23A1-5 the right reading? | Yes: `Invoke` stays as it is, and the loop belongs to connections. `keyed` sends the same header value every time. The limit of 3 attempts applies to one run of the handler activity, and every attempt counts toward the rate and in-flight limits |

## Contracts between the tasks

1. **`internal/connection/spec`** (02 builds; 03 and 08 use): `Definition`, `Validate`, `NeedsCredential`, `BuildURL`. Nothing else decides what an address, path or header may be.
2. **The entry point of `internal/connection`** (08 builds, 09 extends, the apps platform calls): takes the execution (tenant, installation, id, trigger time) from the worker's record, and connection, operation, values and `call_key` from the app. How it is connected is in TICK-1714.
3. **Tables and grants:** RFC-051 §3, split between 01 and 07.

## Files, and who else changes them

| Files | Story | Also |
|---|---|---|
| `db/migrations`, `db/grants.yaml`, `internal/db`, `internal/tenancy/isolation` | S93, S94 | nearly every story with a table |
| `api`, `internal/server`, `sdk/ts`, `internal/appinstall` | S93 | nearly every story; S20, S91 |
| `console/src/admin` | S93 | S74, S87, S88, S92 |
| `internal/connection` (new), `internal/platform/telemetry`, `cmd/nava-worker`, `internal/purge` | S94 (`spec` in S93) | S86; TICK-706's stories |

No two open stories change the same file, so S94 follows S93, and neither runs beside a story listed here. S64 (removing a customer) and these two: whichever is second lists the two tables for deletion, connections before secrets.

## Upgrade

1. **S93:** migrations first, with the checks of D-23A1-3, then `nava-core`. **While an older `nava-core` runs, it can't uninstall an app that has a connection;** one admin can still disable the app. After a rollback to S92 this lasts until S93 is back, because S92 has no route to delete a connection.
2. **S94:** migrations, then `nava-worker`. `connection.http` is off until a customer's admin switches it on.
3. **Neither is released while AR-033 is open.** TICK-1703 is a dependency of S93.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| OAuth 2 | First customer system that offers nothing else | Solution Architect |
| File downloads | An app needs one | Solution Architect |
| "Test connection" button; the body of a replayed `once` answer | Decided by ADR-026: the test call is P26-16, its button is in S99; the body is in P23A1-09 | Technical Lead |

No isolation, approval or at-most-once work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-C1, C2, C8 | 08 |
| CI-C3 | 02 |
| CI-C4 | 03 (storage), 08 (calls), 10 (whole stack) |
| CI-C5a, C5b, C5d | 09; C5a again in 10 |
| CI-C5c | 08 (`repeatable`, `keyed`), 09 (`once`) |
| CI-C6 | 08 |
| CI-C7 | 08; its replay in 09 |
| CI-C9 | 03, 05 (two servers) |
| CI-C10 | 03 (uninstall, limit), 08 (calls) |
| CI-C11 | 03 |
| CI-C12 | 08 (`keyed`), 09 (`once`) |
| CI-C13 | 07 (purge, grants), 09 (`request_hash`) |
| API scenarios | 03 |

## Carried from TICK-1704

| Condition | Where |
|---|---|
| Nothing released before TICK-706 is accepted, nor while AR-033 is open | Dependencies of S93 |
| Second admin, approval content and lock with the first write | 03, one PR |
| The `once` rules together | 09, one PR |
| Search for the key, with suspension, with the first call | 08, one PR |
| TICK-706 meets RFC-051 §10 | The eight requirements are linked in its description |
| Limits in `docs/budgets.md`, unverified, no CPU slot | 03 (sizes), 08 (calls) |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 01, 07: forced row security; only two purge policies look across tenants |
| I2 tenant from a verified source | 08: from the worker's record, never from app code |
| I3 least privilege | 01, 07: grants by column |
| I4 a write commits with its audit entry | 01, 03; 08 for a suspension |
| I5 no leak by reading | 08: one answer for other tenants', other apps' and unknown names |
| I6 only references in workflow history | 08: CI-C4 on the history |
| I7 nothing twice | 09; 08 for `keyed`. Limit: risk C2 |
| I8 contracts | 08: app code has no address, key or network |
| I9 loops | Not solved here; TICK-706 (RFC-051 §10, 8) |
