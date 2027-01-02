---
type: plan
id: PLAN-032
title: Implementing ADR-032 (approvals on tickets)
adr: "[[ADR-032-approvals-on-tickets]] (ACCEPTED 2027-01-01, TICK-1997; PR #1675); RFC-066 rev 5 is normative with it"
issue: TICK-2052
status: APPROVED (2027-01-02, PLAN VERDICT by the Solution Architect on TICK-2052, three corrections folded in)
date: 2027-01-02
owner: Technical Lead
---

# PLAN-032: approvals on tickets

## Summary

**Decided: two stories, one per release of the ADR, after S82 and before the limits on moves.**

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P32-01, no story | TICK-2055 | The screens, designed | plan approved; part 2 of TICK-2045 posted |
| 1 | **S128** | TICK-2053 | Almost nothing visible: every process refuses a move that needs approval, but nobody can set a rule. "Wait for an event" accepts only what is really sent | S82 (TICK-1571) in `main` |
| 2 | **S129** | TICK-2054 | Ask, approve, refuse; the list with its count; the card on the ticket; the workflow step | S128 in `main` and rolled out; the screens |

**The one risk that matters most: the last approval (P32-09).** It stores a decision, closes the request, moves the ticket and wakes a run in one transaction, against saves and workers that lock the same rows. The reviewers' models found deadlocks in two earlier orders. The final order is tested only on simplified tables. So S128 builds the locks of a save first, and P32-09 and P32-11 each run CI-12 against the real code.

```mermaid
flowchart LR
  S82["S82<br/>routing rules"]:::ext --> A2
  S82 --> A3
  subgraph S128["S128 first release"]
    A2["02<br/>tables, trigger"] --> A4["04<br/>gate in the save,<br/>timed"]
    A3["03<br/>a repeated step<br/>keeps its choice"] --> A5["05<br/>people behind a run,<br/>wait, D9"]
    A2 --> A5
    A4 --> A6["06, 07<br/>kit, handbook"]
    A5 --> A6
  end
  A1["01<br/>Stitch"] --> A5
  A6 --> A8
  A6 --> A9
  subgraph S129["S129 second release"]
    A8["08<br/>publish rules"] --> A12
    A9["09<br/>ask, decide,<br/>move"] --> A10["10<br/>who is asked,<br/>lists"] --> A12["12<br/>screens"]
    A9 --> A11["11<br/>workflow step"] --> A12
    A12 --> A13["13, 14<br/>kit, handbook"]
  end
  A1 --> A12
  A13 --> S126["S126<br/>limits on moves,<br/>first release"]:::ext --> S127["S127<br/>set rules on<br/>the drawing"]:::ext
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Story | Role | What | Depends on |
|---|---|---|---|---|
| P32-01 (TICK-2055) | — | UX Design Lead | All screens for approvers and for asking, the two step forms | TICK-2045, part 2 |
| P32-02 | S128 | `postgres-dev` | Six tables, `records_state_guard`, `workflow_cause.people`, rights, audit subject | story start |
| P32-03 | S128 | `core-dev` | A repeated step keeps its first choice (ADR-024-E3: E3-1, E3-2, E3-4) | story start |
| P32-04 | S128 | `core-dev` | The gate on every path, the proof, `moved_away`; a state change timed before and after, in a CPU slot | 02 |
| P32-05 | S128 | `core-dev` | The people behind a run; the wait; "Wait for an event" accepts only `record_changed` (D9) | 02, 03; its form state from 01 |
| P32-06, 07 | S128 | `qa`, Technical Lead | Kit; handbook with the rollback text | 04, 05 |
| P32-08 | S129 | `backend-dev` | Publish rules, the report and the warnings | story start |
| P32-09 | S129 | `core-dev` | Ask, ask again, approve, refuse, withdraw, read; the last approval moves the ticket; `:approve` timed in a CPU slot | story start |
| P32-10 | S129 | `backend-dev` | Who gets asked; the list, its count, "My teams" | 09 |
| P32-11 | S129 | `core-dev` | The step `request_approval`; a repeated ask answers from the stored request | 09 |
| P32-12 | S129 | `frontend-dev` | List, count, card, "Ask for approval", the step's form | 01, 08, 10; the form also 11 |
| P32-13, 14 | S129 | `qa`, Technical Lead | Kit; handbook | 12 |

**Critical path:** S40, S81, S82, then 02, 04, 05, 09, 10, 12. **Size, a guess from tasks of similar shape (S80, S87):** 1 to 3 agent runs per task, so 6 to 14 for S128 and 7 to 18 for S129, plus reviews. The widest are 05 and 09. No dates and no gantt, because the stories in front haven't started.

**Reviewers:** the Security & Multi-Tenancy Reviewer on 02 to 05 and 08 to 11; the Postgres & Data Modeling Specialist on 03, 04, 05, 09, 10 and 11; the Technical Architect on 03, 04, 05, 09 and 11; the UX Design Lead on 12 and the form in 05. The CTO signs off the isolation lists in 02.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-32-1** | **Two stories, one per release.** S128 is a story of its own (answer to Q7 of PLAN-034), so the limits on moves can build on it. |
| **D-32-2** | **The rule for a repeated step (ADR-024-E3) moves into S128** as P32-03. Until now TICK-1843 (S116) was to build it, but S116 comes after the approvals and also waits for the apps. TICK-1843 keeps E3-3 and the tests that need a booked app call (CI-W10). Its text and PLAN-024-A1 say so. |
| **D-32-3** | **Order on the engine: S82, S128, S129, S126, S127, S116.** S129 goes before S126: S126 makes the last approval also check the move's limit, and that code doesn't exist before S129. It also means S129 never meets S126's version of `records_state_guard`. S127 needs both, so it isn't delayed. This settles what D-34-4 left open. |
| **D-32-4** | **D9 ships in S128 (P32-05), not alone.** It could, but it changes the workflow engine and the publish check, which S38, S40, S81 and S82 change first. A PR of its own would cost a review and a CI round. No customer is live, so nobody meets the gap meanwhile. |
| **D-32-5** | **No screen for setting rules.** S129 uses `PUT /entity-types/{key}/actions`. The screen is S127's. |
| **D-32-6** | **The step can be added in the builder from S129 on,** with its two states and four ways out. That the step shows the rule, and links to the move, comes with S127. |
| **D-32-7** | **The tasks are tables in the stories for now,** and become issues just before each story starts, as for S82 and S126. S40, S81 and S82 change the same code first. Their texts get the check by fresh readers then. |
| **D-32-8** | **Two timings, each in the task that builds the code:** a state change in P32-04, `:approve` and `:refuse` in P32-09. Each task asks the owner for a CPU slot once its code is reviewed. A miss is fixed there. Neither is a `Design spike`; the list already passed in TICK-2005. |
| **D-32-9** | **Checks by fresh readers instead of a grooming meeting** (as D-34-9). No blocker in the two stories. Two in the design task: whether a refusal takes a reason (it doesn't), and whether it can start before part 2 of TICK-2045 (it can't). Both are answered in its text. |

## Confirmed by the Solution Architect

PLAN VERDICT: APPROVED on 2027-01-02 (TICK-2052). None of the answers needs an erratum.

| # | Question | Answer |
|---|---|---|
| **Q1** | ADR-024-E3 (E3-6) names TICK-1843 as the place for E3-1 to E3-4. May P32-03 take E3-1, E3-2 and E3-4 without an erratum? | Yes. E3-6 requires the rule before the first real booking, and this is earlier. E3-3 stays in TICK-1843 and E3-5 in TICK-1844. P32-03 notes the fix at E2-R1 in ADR-024-E2 |
| **Q2** | Does S129 go before S126 (D-32-3)? | Yes. S126 must keep the approval check when it replaces `records_state_guard`; CI-10 proves it |
| **Q3** | May the builder offer the approval step in S129, before it can show the rule (D-32-6)? | Yes. The rule still decides. A state without one makes the run leave by `on_error` |
| **Q4** | Neither text gives an error code for D9. Is 422 with `unknown_event` at the step's `/name` right? | Yes |
| **Q5** | There is no limit for the time of a state change. Is it right that P32-04 proposes one from its baseline, for `docs/budgets.md`? | Yes, in its PR; the Solution Architect confirms it there. Limits for creating a ticket stay as they are |

**Corrections, also in the stories:**

- **The oldest worker allowed before the step may be published is S129's release, not S128's** (P32-11). A worker parses the whole workflow each time, and S128 doesn't know the step. It would fail every run of such a workflow, also runs that never reach the step.
- **P32-11 answers a repeated ask from the stored request.** E3-2 doesn't recognise a repeat that begins and ends at the same step, such as a run's first step or one after a timer.
- **The Security & Multi-Tenancy Reviewer also reviews P32-03.**

## Contracts between the tasks

1. **Tables and the trigger's errors:** RFC-066 section 7 and D11. 02 builds them; all others use them.
2. **The proof:** the request's id on the pipeline's command. 04 defines it; only 09's package may set it, and a test enforces that.
3. **The wait:** `approval_wait` with `step`, `signal` and `due_at`; `ApprovalWaitState` answers `closed` with the outcome, `due`, or `wait` with the new end. 05 builds it; 11 uses it.
4. **The port `Picker`:** RFC-066 section 18. 09 calls it with `anyone`; 10 adds the other two.
5. **Routes:** RFC-066 section 10. 08, 09 and 10 write them into `api/` first; 12 builds against them.
6. **With ADR-034:** S126 replaces `records_state_guard` and runs CI-10 again. S127 shows the rule and the decisions.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/records/pipeline` | 04, 09 | S40, S81, S121, S126 |
| `internal/outbox`, `eventsink`, `internal/datesweep` | 05 | **S38**, S121, S126 |
| `internal/workflow`, `internal/workerguard` | 03, 05, 11 | **S38**, S40, S81, S82, S116, S126 |
| `internal/workflowdefs` | 05, 11 | **S38**, S40, S81, S82, S126, S127 |
| `internal/entityactions`, `internal/server/entityactions.go` | 04, 08 | S81, S82, S126, S127 |
| `internal/authz` (new file), the approvals package (new) | 09, 10 | S91 changes other files of `internal/authz` |
| `console/src/workspace/ticket/Ticket.tsx` | 12 | **S72**, S121, S123, S125, S127 |
| `console/src/shell`, `console/src/admin/workflows` | 12 | S82, S117, S127 |
| Migrations, permission and isolation lists, API definitions | 02, 08 to 10 | nearly every story; shared only as `branching-strategy.md` allows |

In bold: open now. The list comes from the plans and the stories, not from a comparison of branches. The Technical Lead compares the branches before each story branch is created.

**Impact on existing code (TICK-2003 asks for it):** creates, and saves that keep the state, get no statement. A state change gets one read and the trigger's lookup, and one more read if the type has an approval rule. Every start and wake-up of a run stores the people behind it, in the insert that exists. Each `NextStep` gets one more read (ADR-024-E3).

## Upgrade and rollback

- **S128, then S129:** S128 must run in every API and worker process before S129 is installed. While no installation exists, merged is enough (as D-19-1).
- **Rollback of S129 to S128:** rules stay in force and can't be changed. Nobody can ask or approve, so tickets can't enter those states until S129 is back. Any run of a workflow with this step fails at its next move, visibly. A waiting run fails when its request is decided or ended, or when time is up.
- **Rollback to before S128:** the database still refuses the moves, and the person gets a 500. Named actions of a type with a rule fail, because the old program can't read the document.
- **Undoing the migration** is refused while `approval_guard` has rows.
- **Runs started before S128** don't know who is behind them. If one reaches the approval step, it leaves by `on_error`, and a person asks on the ticket.

P32-07 and P32-14 write this into the handbook.

## The cut

Nothing of the ADR's two releases is cut. Left for S127: the screen for setting rules, the rule in the builder's step, and approvals on the run page (D15). The tenant's own logic for who gets asked is in [the list of future enhancements](../future-enhancements/README.md); its trigger hasn't been met. Look at R10 again before conditions on moves ship, or before a workflow or an app orders or pays from an approved ticket.

## Where each test is

| Test | Task | Test | Task |
|---|---|---|---|
| CI-1, CI-8 | 04 | CI-12 | 09 (API), 11 (runs) |
| CI-2, CI-3, CI-11, CI-14 | 09 | CI-13 | 04 (pipeline), 09 |
| CI-4 | 02 (trigger), 04 (gate), 09 (whole) | CI-15 | 09 (decision, enough approvers), 10 (list, count, pick) |
| CI-5 | 05 (`people`), 09, 11 (runs) | CI-16 | 10 |
| CI-6 | 05 (the wait), 11 (whole) | CI-17 | 08 |
| CI-7 | 05, 11 | CI-18 | 04 (`moved_away`), 09 |
| CI-9 | 02 (rights), 09, 10 (API) | CI-19 | 11 |
| CI-10 | 02; again in S126 | CI-20 | 08 (access rules), 09 |
| D9 | 05 | ADR-024-E3's table, without CI-W10 and Retry | 03 |

## Invariants check (ADR-001)

The project description lists no invariants, so this is checked against ADR-001 only.

| # | Where it is enforced |
|---|---|
| I1, I2 tenants apart | 02: tenant in every key, forced row security, the trigger checks the tenant first; 08 to 10: tenant B gets the same 404, and 422 for a foreign team |
| I3 least rights | 02: both roles insert only `pending`; the worker can never approve |
| I4 one write path | 04 and 09: the move goes through the pipeline, which reads the proof itself |
| I5 one authorization layer | 09: one SQL condition for "same person", used in five places; 10 reuses it |
| I6, I9 workflows, chains | 05: signals go through the outbox and only wake; an approval starts a new chain |
| I7 nothing twice | 03: a repeated step keeps its choice; 11: a run asks once per step; 09: one decision per person, one use per approval, a repeated key writes once |
| I8 contracts, AI | 09: only people approve; 08: a host application can't change the rule |
