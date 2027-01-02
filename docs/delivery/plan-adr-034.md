---
type: plan
id: PLAN-034
title: Implementing ADR-034 (one main workflow per kind of ticket)
adr: "[[ADR-034-one-main-workflow-per-record-type]] (ACCEPTED 2027-01-01, TICK-2007; PR #1684, `main` at `51eb6e1c1c`); RFC-070 rev 1 is normative with it"
issue: TICK-2041
status: APPROVED (2027-01-01, PLAN VERDICT by the Solution Architect on TICK-2041, three notes folded into S126 and S127)
date: 2027-01-01
owner: Technical Lead
---

# PLAN-034: one main workflow per kind of ticket

## Summary

**Decided: three stories. S125 is part 1 of the ADR and ships alone. S126 and S127 are the two releases of part 2.** The Stitch design starts when this plan is approved.

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P34-01, no story | TICK-2045 | The screens, designed: part 1 first, then part 2 | plan approved |
| 1 | **S125** | TICK-2042 | States and moves as a drawing and a list, on the record type and on a ticket; forms to add both | part 1 of P34-01; S72 in `main`; a free place |
| 2 | **S126** | TICK-2043 | Nothing visible: every process respects limits, publishing them is refused | ADR-032's gate and S82 in `main` |
| 3 | **S127** | TICK-2044 | Limit and close moves, approvals on the drawing, start on arrival | S125; S126 rolled out; ADR-032's second release; part 2 of P34-01 |

**The one risk that matters most: the gap between part 1 and part 2 will be long** (R7). In front of part 2 stand S38, S40, S81, S82 and the approvals, one after the other, because the workflow engine takes one story at a time and the owner put AI first. Until S127, a move added by mistake is open to everyone who may edit the ticket. Today no customer is live, so nobody is exposed. D-34-3 says what happens if that changes.

```mermaid
flowchart LR
  S72["S72<br/>guest tickets"]:::ext --> A2
  A1["01<br/>Stitch"]
  subgraph S125["S125 see and build (part 1)"]
    A2["02<br/>two read calls"] --> A3["03<br/>drawing, list"] --> A4["04<br/>forms"] --> A5["05, 06<br/>kit, handbook"]
  end
  A1 --> A3
  S82["S82<br/>routing rules"]:::ext --> G1["ADR-032<br/>release 1: gate"]:::ext
  G1 --> A7
  subgraph S126["S126 first release"]
    A7["07<br/>table, column,<br/>trigger"] --> A8["08<br/>check in the save,<br/>timed"] --> A9["09<br/>start on arrival"] --> A10["10, 11<br/>kit, handbook"]
  end
  G1 --> G2["ADR-032<br/>release 2: publish"]:::ext
  subgraph S127["S127 second release"]
    A12["12<br/>publish rules"] --> A14["14<br/>rules in the drawing"] --> A15["15<br/>builder, run page"] --> A16["16, 17<br/>kit, handbook"]
    A13["13<br/>publish start<br/>on arrival"] --> A15
  end
  A10 --> A12
  A10 --> A13
  G2 --> A12
  A5 --> A14
  A1 --> A14
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P34-01 | TICK-2045 | — | UX Design Lead | Every screen of parts 1 and 2 | none |
| P34-02 | TICK-2046 | S125 | `backend-dev` | `GET /entity-types/{key}/flow`, `GET /records/{entity}/{id}/flow` | story start |
| P34-03 | TICK-2047 | S125 | `frontend-dev` | Drawing, list, lines that go back, "See all states" | 01 (part 1), 02 |
| P34-04 | TICK-2048 | S125 | `frontend-dev` | "Add a state", "Add a move" | 01 (part 1), 03 |
| P34-05 | TICK-2049 | S125 | `qa` | Kit | 04 |
| P34-06 | TICK-2050 | S125 | Technical Lead | Handbook | all of S125 |
| P34-07 | in S126 | S126 | `postgres-dev` | `move_guard`, `records.move_checked_version`, the trigger function | story start |
| P34-08 | in S126 | S126 | `core-dev` | The check on every path; a state change timed before and after, in a CPU slot | 07 |
| P34-09 | in S126 | S126 | `core-dev` | Start on arrival, publish refuses it | 08 |
| P34-10, 11 | in S126 | S126 | `qa`, Technical Lead | Kit; handbook with the rollback instructions | 09 |
| P34-12 | in S127 | S127 | `backend-dev` | Publish `moves`, refusals through a host application, rules in both flow calls | story start |
| P34-13 | in S127 | S127 | `backend-dev` | Publish start on arrival; approvals in the run page's answer | 12 |
| P34-14 | in S127 | S127 | `frontend-dev` | Rules in drawing and list, "Who can make this move?", the ticket's state menu | 01 (part 2), 12 |
| P34-15 | in S127 | S127 | `frontend-dev` | Builder: start on arrival, approval step; run page | 13, 14 |
| P34-16, 17 | in S127 | S127 | `qa`, Technical Lead | Kit with the owner's sample; handbook | 15 |

**Critical path to the first version:** S38, S40, S81, S82, ADR-032's two releases, then S127. S125 isn't on it. **Size, a guess from tasks of similar shape (S87, S89):** 1 to 3 agent runs per task, so 6 to 15 for S125 and 15 to 30 for S126 and S127 together, plus reviews. The widest are 03, 08 and 12. No dates and no gantt, because the stories in front haven't started.

**Reviewers:** the Security & Multi-Tenancy Reviewer on 02, 07, 08, 12 and 13; the Postgres & Data Modeling Specialist on 08, 09 and 12; the Technical Architect on 08 and 09; the UX Design Lead on 03, 04, 14 and 15; the Technical Lead on all of S125. The CTO signs off the isolation lists in 07.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-34-1** | **Three stories, and S125 ships without the others.** It adds two read calls and screens: no table, and no change to how tickets are saved. |
| **D-34-2** | **S125 doesn't wait for S40, but never takes a person from AI.** The AI path has no work for the Frontend Engineer. 02 needs the Senior Software Engineer, so it is released only when no AI task waits for that agent (the owner's rule on TICK-2003). S125 waits for S72, because both change `Ticket.tsx`. |
| **D-34-3** | **R7 counts from the first live customer.** While no installation exists, a mistaken move harms nobody. If a go-live date is set before S127 is in `main`, the two forms come out of the console before the go-live, in one small change; the drawing and the list stay. The Technical Lead owns this and tells the Solution Architect. |
| **D-34-4** | **Nothing may stand between the approvals and part 2.** S126 is next on the workflow engine after ADR-032's first release, before S116. It can go before or after ADR-032's second release; `Plan ADR-032` decides that. S127 is next after both. |
| **D-34-5** | **The tasks of S126 and S127 are tables in the stories for now,** and become issues just before each story starts, as for S82 (D-19-4). Both change code that S81, S82 and ADR-032 change first. Their tasks get the check by fresh readers then. |
| **D-34-6** | **The time added to a state change is measured inside P34-08,** before S126 merges. The task asks the owner for the CPU slot when its code is reviewed. A miss is fixed in that task. It can't change a table or a route (ADR, "Not measured"), so it isn't a `Design spike`. |
| **D-34-7** | **The ticket's state menu, Resolve and Undo change in S127, not in S125.** The ADR ships this with the first rule. Until then no move is limited. |
| **D-34-8** | **The states may form loops; they aren't an acyclic graph.** The owner suggested one on TICK-2041. A ticket must be able to go back: "Not approved" to "Being checked", or "Reopen". Workflows, the automatic steps, already are acyclic (the builder refuses a loop), and each starts at most once per ticket and chain of causes, so nothing runs forever by itself. |
| **D-34-9** | **Checks by fresh readers instead of a grooming meeting** (as D-31-8): four reviewers went through the design, two rounds where needed. Fresh readers checked the three stories and tasks 01 to 04. They found no blocker in the stories and two in 03: the API's answer wasn't in its text, and the screens have no ids yet. The first is fixed; the ids are copied in before 03 is released. The other gaps are closed in the texts. 05 and 06 follow S121's tasks. |

## Confirmed by the Solution Architect

PLAN VERDICT: APPROVED on 2027-01-01 (TICK-2041). The ADR or RFC leaves these open. The answers interpret the ADR and change no decision in it, so there is no erratum.

| # | Question | Answer |
|---|---|---|
| **Q1** | May S125 ship long before part 2, with D-34-3 as the safeguard for R7? The ADR's trigger, "later than one release after part 1", will otherwise be met. | Yes. The Solution Architect owns R7 and accepts D-34-3: R7 counts from the first live customer, and the forms come out before a go-live that precedes S127 |
| **Q2** | D11 says the ticket's flow is for "staff who can read the ticket". Does an employee get it who can read the ticket only as its requester? | Yes, 200. Only outside users (customers, partners, guests) are refused. Any employee can already read the type's states and moves, and `allowed` comes from the same check as `GET …/transitions`. The portal gets no button |
| **Q3** | Do staff see which workflows can make a move? The RFC lists workflow names only for administrators and auditors. | No names and no hint |
| **Q4** | Auditors may read the type's flow, but the console opens record types only to administrators. Do auditors get a page? | Not in S125. D11 promises them the route, not a page |
| **Q5** | When does an arrow say "Can move by itself"? | An enabled workflow's published version has an `update_record` step that sets exactly that state. It stands on every arrow into it. A workflow can only set fixed values, so this misses no such step. S127 narrows it by the limits, and adds the `action` step of S81 and AI steps that list a named action which sets the state. Until then such a workflow is under "Other workflows for this ticket" |
| **Q6** | The RFC's row "needs" says that approvals appear in part 1 once ADR-032 is built. S125 will be finished first. | They come with S127 |
| **Q7** | May ADR-032's first release, the gate, be a story of its own, so that S126 can follow it directly? | Yes; carried into `Plan ADR-032` |

**Added with the verdict:**

- **P34-08 tests the "not checked" answer over HTTP:** the existing 503 `retry_later`, and a repeat with the same `Idempotency-Key` that gets the right answer. No second API code.
- **For `Plan ADR-032`:** if S126 merges before ADR-032's second release, that release builds on S126's version of `records_state_guard`. An older text would silently end the limits in the database. If it touches the function, it runs CI-3 again.

## Contracts between the tasks

1. **Both flow calls:** the JSON in TICK-2046. 03, 04 and 05 use it. S127 only adds members, so clients ignore unknown ones.
2. **Screens:** the two comments on TICK-2045, with names and ids. 03, 04, 14 and 15 build only from them.
3. **Publishing a state or move:** the existing `POST /entity-types/{key}/versions` with `If-Match`; no new call (TICK-2048).
4. **`move_guard`, the column and the order of the trigger's checks:** RFC-070 "The table", and ADR-032 D11. 07 builds them; 08 and 12 use them.
5. **With ADR-032:** it creates `records_state_guard` and `approval_guard`; 07 replaces the function and runs ADR-032's CI-10 again.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/server/flow.go`, `internal/workflowdefs/flow.go`, `console/src/flow` (new) | 02, 03, 04 | nobody |
| `console/src/workspace/ticket/Ticket.tsx` | 03, 14 | **S72**, S121, S123 |
| `console/src/admin/TypeView.tsx` | 03, 04, 14 | nobody found |
| `console/src/admin/workflows` | 03 (`lines.ts`), 15 | S82, S117, TICK-1871 |
| `internal/records/pipeline`, `internal/workflow/recordports` | 08 | S40, S81, S121, ADR-032, S116 |
| `internal/outbox` (`eventsink.go`) | 09 | **S38**, S121, ADR-032 |
| `internal/entityactions`, `internal/server/entityactions.go` | 08, 12 | S81, S82, ADR-032 |
| `internal/workflowdefs`, `internal/server/workflowpublish.go` | 09, 12, 13 | **S38**, S40, S81, S82 |
| `internal/workflowruns`, `console/src/runs` | 13, 15 | **S39**, S121, S117 |
| Migrations, permission and isolation lists, API definitions | 02, 07, 12, 13 | nearly every story; shared only as `branching-strategy.md` allows |

In bold: open now. Checked at `51eb6e1c1c` and on the open story branches. The Technical Lead compares the lists again before each story branch is created.

**Impact on existing code (TICK-2003 asks for it):** S125 adds no work to saving a ticket. S126 adds one table to ADR-032's read, one lookup in the trigger, and one more lookup for a workflow on a limited arrow, all only when the state changes. Creates and other saves get nothing.

## Upgrade and rollback

- **S125:** nothing special. Going back removes the screens; states and moves that were added stay.
- **S126, then S127:** S126 must run in every API and worker process before S127 is installed.
- **Rollback of S127 to S126:** limits stay in force; they can't be changed until S127 is back.
- **Rollback to before S126:** the database still refuses limited and closed moves. Workflows that start on arrival don't start, and nothing is logged. Old workers repeat refused steps until their retries run out (R8). P34-11 writes this into the instructions.
- **Undoing the migration** is refused while `move_guard` has rows.

## The cut

Nothing of parts 1 and 2 is cut. Part 3 isn't planned. Its ideas, and the drawing for customers, are in `docs/future-enhancements/README.md` with their triggers; none has been met. R9 (a save that read the old rule) must be closed before conditions on moves ship.

## Where each test is

| Test | Task | Test | Task |
|---|---|---|---|
| CI-1, CI-2, CI-8, CI-9 | 08 | CI-10 | 07 (database), 12 (API) |
| CI-3, migration | 07 | CI-11 | 12 |
| CI-4 | 16 | CI-12 | 12 (the refusal), 08 (changing the requester) |
| CI-5 | 09, 13 (publish) | CI-13 | 12 (API), 14 (console) |
| CI-6 | 08 (a rule appears during a save, over HTTP), 12, 13 (workflows) | CI-14 | 14, and for adding states and moves 04 |
| CI-7 | 02 (no rules yet), 12 | Lines cross no box (UX) | 03 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 02: tenant B gets the same 404; 07: tenant in every key, forced row security; 12: another tenant's team or workflow is 422 like an unknown one |
| I2 | Not touched |
| I3 least rights | 07: the API role can't update `move_guard`, the worker only reads it |
| I4 one write path | 08: the check is in the pipeline; 12: rules and `move_guard` in one transaction |
| I5 one authorization layer | 02 and 08: `DecideTransition` decides for the offered moves and for every save |
| I6, I9 workflows, chains | 09: the start event goes through the outbox, at most one start per arrival and chain |
| I7 nothing twice | 04: one version per submit; 08: a repeated save moves the ticket once |
| I8 contracts, AI | 12: AI can't publish rules; 08: AI acting alone is refused on a limited arrow |
