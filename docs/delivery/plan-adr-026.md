---
type: plan
id: PLAN-026
title: Implementing ADR-026 (a customer's own code reacts to tickets and schedules, in a sandbox that can only ask our worker for things)
adr: "[[ADR-026-apps-platform]] (ACCEPTED 2026-12-26, TICK-706; PR #1473, merged through PR #1491, `main` at `f2096884`); RFC-052 rev 1 §3, §4, §5, §8 and §10 are normative with it"
issue: TICK-1741
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1741, seven edits folded in)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-026: apps platform

## Summary

**Decided: two spikes now, then four new stories. The first one runs no handler: it uploads code, checks it in the sandbox and brings the second administrator.**

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | Spikes SP-1, SP-2 | TICK-1748, TICK-1749 | Numbers: what apps add to a ticket save; whether the engine stops in time | Now; the measurements need one CPU slot from the owner |
| 1a | **S96** | TICK-1744 | An admin uploads app code. We check it. New code needs a second admin | S91, SP-2 |
| 1b | **S97** | TICK-1745 | App code reacts to tickets | S96, SP-1 |
| 2 | S93, S94 (exist) | TICK-1705, TICK-1706 | Apps call outside systems | S93: S92, not this plan. **S94: S93, S97, S86** |
| 3 | **S98** | TICK-1746 | Schedules, small notes, start by hand | S97 |
| 4 | **S99** | TICK-1747 | All of it on screens | S92, S94, S98; Stitch |

**The one risk that matters most: code that nobody approved, or that gets out.** So the sandbox, the engine slots and the second admin all ship in S96, before any handler runs. S97 adds the first access to a ticket, together with the rules on who may see a run.

**Priority is low.** Only the two spikes can start now. No higher-priority story waits for this plan or gives up people for it.

```mermaid
flowchart LR
  SP1["01 SP-1<br/>ticket save"] --> S97
  SP2["02 SP-2<br/>engine"] --> S96
  S91["S91<br/>apps reach tickets,<br/>records_ever"]:::ext --> S96
  ST["08 Stitch"] --> S96
  subgraph S96["S96 upload, check, approve"]
    A3["03 tables"] --> A5["05 worker side"]
    A4["04 engine"] --> A5
    A5 --> A6["06 API,<br/>second admin"]
    A6 --> A7["07 approval<br/>screen"]
    A7 --> A9["09, 10<br/>kit, handbook"]
  end
  S96 --> S97
  subgraph S97["S97 react to tickets"]
    B1["11 save<br/>books runs"] --> B2["12 the run"]
    B1 --> B3["13 list of runs"]
    B2 --> B4["14, 15<br/>kit, handbook"]
    B3 --> B4
  end
  S92["S92"]:::ext --> S93["S93"]:::ext
  S86["S86"]:::ext --> S94
  S93 --> S94["S94 calls<br/>+ 16 test call"]
  S97 --> S94
  S97 --> S98["S98 schedules, notes<br/>17 to 22"]
  S94 --> S99["S99 screens<br/>23 to 25"]
  S98 --> S99
  ST --> S99
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

All are in `backlog`. Issue numbers run without a gap from TICK-1748 (P26-01) to TICK-1772 (P26-25).

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P26-01 | TICK-1748 | — | `postgres-dev`, `Design spike` | SP-1 | none; CPU slot for its last step |
| P26-02 | TICK-1749 | — | `core-dev`, `Design spike` | SP-2, the import check first | none; CPU slot for its last step |
| P26-03 | TICK-1750 | S96 | `postgres-dev` | Tables, rights, four purge policies, approval columns | story start |
| P26-04 | TICK-1751 | S96 | `core-dev` | `nava-engine`, its container and certificates | 02 |
| P26-05 | TICK-1752 | S96 | `core-dev` | Queue, channel, slots, start of an attempt, the check of a version | 03, 04 |
| P26-06 | TICK-1753 | S96 | `backend-dev` | Publish, install, change; the second admin | 05 |
| P26-07 | TICK-1754 | S96 | `frontend-dev` | Approval screen with the code | 06, 08 |
| P26-08 | TICK-1755 | — | UX Design Lead | Stitch: S96's screens first, then S99's | released when S91 starts |
| P26-09, 10 | TICK-1756, 1757 | S96 | `qa`, Technical Lead | Kit; handbook | 06, 07 |
| P26-11 | TICK-1758 | S97 | `core-dev` | The ticket save books runs | S96, 01 |
| P26-12 | TICK-1759 | S97 | `core-dev` | Stored input, masks, `records.*`, retries, loops | 11 |
| P26-13 | TICK-1760 | S97 | `backend-dev` | List of runs | 11 |
| P26-14, 15 | TICK-1761, 1762 | S97 | `qa`, Technical Lead | Kit; handbook | 12, 13 |
| P26-16 | TICK-1763 | S94 | `backend-dev` | Connections in the manifest; test call | P23A1-09 (TICK-1715) |
| P26-17 | TICK-1764 | S98 | `postgres-dev` | Four tables | S97 |
| P26-18 | TICK-1765 | S98 | `core-dev` | `app.clock`, schedules | 17 |
| P26-19 | TICK-1766 | S98 | `core-dev` | `kv`, log, uninstall lock | 17 |
| P26-20 | TICK-1767 | S98 | `backend-dev` | Run now; schedules and logs in the API | 18, 19 |
| P26-21, 22 | TICK-1768, 1769 | S98 | `qa`, Technical Lead | Kit; handbook | 20 |
| P26-23 | TICK-1770 | S99 | `frontend-dev` | Screens | S92, S94, S98, 08 |
| P26-24, 25 | TICK-1771, 1772 | S99 | `qa`, Technical Lead | Kit; handbook | 23 |

**Critical path to the first app that reacts to a ticket:** S85, S20, S91, then 03 and 04, 05, 06, 07, 09, 10, then 11, 12, 14, 15. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 30 to 55 in all, plus reviews. P26-04, 05 and 12 are the least certain. No dates and no gantt: the start depends on the queue in front of S91.

**Reviewers:** the Security & Multi-Tenancy Reviewer on every story task but the S99 kit; the Postgres & Data Modeling Specialist on 03, 11, 17, 19, the slot claim in 05 and the locks in 12; the Technical Architect on both spikes, 04, 05, 12 and 18.

## Changes to issues that existed already

| Issue | Change |
|---|---|
| TICK-1690, 1692 (S91) | `records_ever`: the database sets it and refuses to set it back; tested over the API |
| TICK-1706 (S94) | Waits for **S97**. A second try gets the saved answer. New task P26-16 |
| TICK-1713 | `execution_id` is `uuid`, without a foreign key |
| TICK-1714 | How the engine's request reaches the call; the check on the attempt |
| TICK-1715 | The answer is stored with `done` and deleted when the execution closes. CI-A4, CI-A4c |
| TICK-1716, 1717 | The test app; CI-A4 on the whole stack |
| TICK-1709 (S93) | Its open question about `records_ever` is answered. ADR-026 changes nothing else in S93 |

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-26-1** | **Slice 1 becomes two stories.** One story would have ten tasks and only one thing to try at the end. S96 can be tried alone, and it puts the sandbox and the approval on `main` before any code sees a ticket. **"Slice 1" in the ADR is S97** wherever something waits for it. |
| **D-26-2** | **Apps installed in S96 start to react when S97 arrives.** S96 already writes the triggers, and the approval covers the manifest that names them. The API text says it. |
| **D-26-3** | **The approval screen for code moves from slice 4 to S96.** ADR-012-A2 wants the approver to see what they approve. Without a screen, Ben would approve code he has never seen. |
| **D-26-4** | **`app_execution` gets `app_id`,** and a check of a new version has neither an installation nor a handler, because nothing is installed yet. RFC-052 §4 doesn't say how that row looks. For a connection test, `app_id` may be empty (C2). `nava_worker` may also read triggers and insert executions, because workflows save tickets there. A connection test stores its HTTP status in a column of its own (P26-16). |
| **D-26-5** | **The worker reserves an engine before it starts an attempt.** A tenant's slot says that it may use an engine, not that one is free: with two engines and three tenants, the third has a slot and no engine. Reserving first keeps that wait uncounted (R8). Before that, a look without a lock turns away runs that are closed or have no free slot, so they touch no engine (C3). The start of an attempt itself stays exactly as in the ADR. |
| **D-26-6** | **What isn't built yet is refused when an app is published,** with 422 `not_available_yet`: schedules until S98, connections until S94. Otherwise an app would be "ready" and never do its work. |
| **D-26-7** | **`log` ships with `kv` in S98.** The ADR's slices don't name it. It needs the same uninstall lock, and the clock run deletes old logs. |
| **D-26-8** | **Schedules at a clock change:** for `daily` and `weekly`, a time that doesn't exist runs at the next valid minute, and one that comes twice runs the first time only. `every_minutes` counts elapsed time and ignores clock changes. |
| **D-26-9** | **One screens story, last.** The ADR lets screens start after S92 and slice 1. S99 also waits for S94 and S98, so the pages are designed and built once. Until then the API does everything. |
| **D-26-10** | **One request for a CPU slot.** Each spike reports "harness ready" and stops. The Technical Lead then asks the owner once, for both. |
| **D-26-11** | **Room for a workflow step that calls an app** (corrected 2026-12-27: RFC-056 is accepted as [[ADR-024-A1-workflow-step-calls-an-app]]). P26-03 creates its three columns `acted`, `unanswered` and `pool` from the first migration on, and P26-01 measures them. P26-03 also uses text columns with one named CHECK per rule, a partial claim index, and no UPDATE right for `nava_app`. Then the later trigger adds columns and replaces a CHECK, and rebuilds nothing. The rest is in [PLAN-024-A1](plan-adr-024-a1.md), which also lists its small changes to P26-05, 06, 12 and 19. |
| **D-26-12** | **No grooming meeting** (as D-23A1-7, D-25-9): three reviewers checked the design twice and the CTO ruled on it. Fresh readers checked the four stories (no blocker) and the two spikes (one blocker: C7). The other tasks get that check just before their story is released, with the spikes' results in. |

## Confirmed by the Solution Architect

PLAN VERDICT: APPROVED on 2026-12-26 (TICK-1741), with seven edits, all folded in. None needs an erratum: they settle details or follow what ADR-026 and RFC-052 already say.

| # | Question | Answer |
|---|---|---|
| **C1** | Does `records_ever` start as false for installations from S20? | Yes. S20's API and database refuse ticket scopes, so none can have had one |
| **C2** | `app_id` on an execution, and no installation for a check (D-26-4)? | Yes. For a connection test, `app_id` and `app_version` may be empty too: an app that runs elsewhere has connections but no code here |
| **C3** | Reserve an engine before an attempt starts (D-26-5)? | Yes, after a look without a lock, so that waiting runs don't reserve engines they may not use |
| **C4** | Refuse schedules and connections with `not_available_yet` until they are built (D-26-6)? | Yes. A manifest doesn't name `kv` and `log`, so the API text says that they don't answer until S98 |
| **C5** | One screen earlier than the ADR's slice 4, the others later (D-26-3, D-26-9)? | Yes to both. The second admin has to see the code |
| **C6** | `log` in S98, and the rule for clock changes (D-26-7, D-26-8)? | Yes. The clock rule is for `daily` and `weekly`; `every_minutes` counts elapsed time |
| **C7** | How soon after a turn's limit must the child be dead? D22 and SP-2's pass line disagreed | **At most 20 ms after the limit** (was 10 ms; changed after SP-2, TICK-1749). The supervisor's clock starts when it hands over the turn; the child's own report is only for diagnosis |
| **C8** | What is a miss for 10 handlers in SP-1? | p95 above 50 ms for a create, `gaps`. If "today" is itself above 50 ms in the session: more than 2.8 ms over "today", for 1, 3, 5 and 10 handlers; the run is flagged, not voided |

**Also settled:** installing an app checks scopes only. A connection belongs to an installation, so none can exist when the app is installed; the reply lists what is missing, and switching versions keeps its 409 (P26-16).

## Contracts between the tasks

1. **`outbox.EnqueueAppExecution`** (05 builds; 06, 11, 16, 18, 20 use): the only way to book a run. Execution id = outbox id.
2. **`internal/enginewire`** (04 builds; 05 uses): the messages of the channel. None names a tenant, an installation or an execution.
3. **`internal/apphost`** (05 builds; 12, TICK-1714 and 19 add requests): one function checks every request and counts the limits.
4. **The start and the close of an attempt** (05 builds; 12 extends the close): the only code that takes a slot, raises `attempt` or closes an execution.
5. **`app_trigger`** (06 writes; 11 reads) and **`app_schedule`** (20 writes; 18 reads and moves).
6. **Approval data** for `version` (06 builds; 07 shows): `current` and `requested`.
7. **The entry point of `internal/connection`** (TICK-1714 builds; 16 uses it without an engine).

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `db/migrations`, `db/grants.yaml`, `internal/purge`, `internal/tenancy/isolation` | S96, S98; one column in S94 | nearly every story with a table |
| `api`, `internal/server`, `sdk/ts`, `internal/appinstall` | S96, S97, S94, S98 | nearly every story; S91, S93 |
| `internal/records/pipeline/eventsink` | S97 | S81, S36 |
| `internal/outbox`, `internal/relay`, `temporal-server/authz`, `cmd/nava-worker`, `deploy/compose` | S96, S98; S94 | S36, S86 |
| `internal/engine`, `internal/enginewire`, `internal/apphost`, `cmd/nava-engine` (new) | S96; `apphost` also S97, S94, S98 | none |
| `console/src/admin` | S96, S99 | S74, S87, S88, S92, S93 |

No two open stories change the same file, so these stories run one after another. **S93 and S96 don't need each other, but share files:** whichever is ready first goes first, the other waits. S64 (removing a customer): whichever is second lists the new tables for deletion.

## Upgrade

1. **S96:** `temporal-server` (new type and queue), migrations, `nava-engine`, both `nava-worker` deployments, `nava-relay`, then `nava-core`. An older `nava-core` can't use an `add_scope` approval once the app's version changed: the database refuses it.
2. **S97:** `nava-worker`, then `nava-core`. While an old `nava-core` still runs, tickets saved through it start no app.
3. **S94:** migrations, `nava-worker`, then `nava-core`.
4. **S98:** `temporal-server`, migrations, `nava-worker`, then `nava-core`.
5. **Two engines need about 1 GiB of memory per deployment,** more if SP-2 chooses the 768 MiB fallback.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Containers for apps (TICK-707) | A tenant needs an npm library or a longer run | Solution Architect |
| The agent for databases without a public address (D27, own RFC) | First signed customer who has one | Solution Architect |
| `records.create` | First customer need, with a limit per origin | Solution Architect |
| CEL, Starlark | A condition that must compute a value | Solution Architect |
| Workflow steps that call an app | Accepted as ADR-024-A1; planned in [PLAN-024-A1](plan-adr-024-a1.md) (S116, S117) | Technical Lead |
| Logs of apps that reach tickets | ADR-012's rule for AI run text is built | Solution Architect |

No isolation, approval or exactly-once work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-A1 | 03 (database), 05 (engine), 09 and 14 (whole stack), 12, 19 |
| CI-A2 | 04; 09 on the whole stack |
| CI-A3 | 06 (no trigger without `records:read`), 12, 13 (list) |
| CI-A4, A4c | TICK-1715; TICK-1716 on the whole stack |
| CI-A5 | 03 (purge, rights), 05 (timeouts, closed is final), 12 (content), 13 (`expired`) |
| CI-A6 | 12 (tickets), TICK-1715 (calls), 19 (`kv`) |
| CI-A7 | 04; 05 (`engine_lost`) |
| CI-A8 | TICK-1690 (`records_ever`), 06 (version, settings), TICK-1709 (connections), 20 (logs) |
| CI-A9 | 12; 14 on the whole stack |
| CI-A10 | 05; 14 on the whole stack |
| CI-A11 | 18; 21 on the whole stack |
| CI-A12 | 19; 21 on the whole stack |
| API scenarios of RFC-052 §4 | 06, 13, 16, 20 |

## Carried from TICK-1741

| Condition | Where |
|---|---|
| Both spikes labelled; harnesses first; one slot; import check first | P26-01, P26-02, D-26-10 |
| S93 and S94 not created again; TICK-1706 names slice 1's story | S97; "Changes to issues that existed already" |
| `records_ever` in the same release as the first `records:*` scopes | TICK-1690, in S91 |
| Second admin with the first version switch | P26-06, one PR |
| D7 and D7a with the first event and the list | P26-12 and P26-13, one story merge |
| Check on every request, engine isolation, engine slots with the first handler | P26-12; P26-04 and P26-05, one story earlier |
| The CTO's conditions for the purge | P26-03: `created_at` in no INSERT right; another cross-tenant policy needs a new sign-off |
| `engine_losses` checked by the Postgres specialist | P26-03 |
| Room for RFC-056 | D-26-11, P26-03 |
| No change of code version or settings through a host application (ADR-012-E7, E7-R2) | P26-06, with tests for both kinds of host application |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 03, 17: forced row security; only the four purge policies look across tenants. 04: a new child process per run |
| I2 tenant from a verified source | 05: from the worker's own row, never from the engine |
| I3 least privilege | 03, 17: rights by column; 04: the engine has no key, network or database |
| I4 stale writes refused, each with its audit entry | 12: `version` is required, same pipeline |
| I5 no leak by reading | 12 (masks), 13 (list), 20 (logs) |
| I6 only the relay starts workflows, only ids in history | 05, 18; no Temporal Schedules |
| I7 nothing twice | 05 (attempts), 12 (tickets), TICK-1715 (calls), 19 (`kv`), 18 (schedules). Limit: R7 |
| I8 tenant code only through our interfaces | 04, 05: the channel, as the CTO clarified |
| I9 loops end | 11 (once per origin, depth), 12 (20 an hour) |
