---
type: plan
id: PLAN-017-A1
title: Implementing ADR-017-A1 (groups at a customer company see, answer, or reopen and cancel their colleagues' tickets)
adr: "[[ADR-017-A1-company-ticket-sharing]] (ACCEPTED 2026-12-28, TICK-1877; PR #1532, `main` at `5e67511e`); RFC-059 §2, §4, §6, §7 and §11 are normative with it"
issue: TICK-1916
status: PROPOSED (first PLAN VERDICT by the Solution Architect on TICK-1916, 2026-12-28: CHANGES, three fixes, all folded in; the second verdict is given there)
date: 2026-12-28
owner: Technical Lead
---

# PLAN-017-A1: colleagues at one customer company share tickets

## Summary

**Decided: a fix and a speed test now, on their own. Then two stories after S74: S119 (sharing through the API, and the notices that tell customers) and S120 (the other screens and the email).**

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| Now | P17A1-01, no story | TICK-1918 | Removing a domain from a company also ends its people's link to that company | approval of this plan |
| Now | P17A1-02, `Design spike`, no story | TICK-1919 | We know whether the design is fast enough on 2 million tickets | approval; the full run needs a CPU slot from the owner |
| 1 | **S119** | TICK-1920 | Groups at a customer company see, answer, or reopen and cancel colleagues' tickets, set up through the API. Customers read on the support page that colleagues can see what they raise | S72, S73, S74; 01 live; 02 passed |
| 2 | **S120** | TICK-1921 | The same on screens, and an email when a colleague acts | S119 |

**The one risk that matters most: P17A1-04.** It changes who may read, answer and move a ticket, in one PR, in the code every request uses. A mistake shows one company's tickets to another. So requests from staff and from customers without a company keep byte-identical SQL, every mutant the ADR names must fail, and three specialists review it.

**The second risk is time.** S72 is paused and S73 is on hold until vknavaladi resumes it, so nothing says when S119 starts. The speed test can still run: a bad answer is cheaper to learn now.

```mermaid
flowchart LR
  A1["01<br/>removed domains"] --> A3
  A2["02<br/>speed test"] --> A3
  D0["10, part 1<br/>Stitch: two notices"] --> A15
  A2 --> D10["10, part 2<br/>Stitch: the rest"]
  R["S72, S73, S74"]:::ext --> A3
  subgraph S119["S119"]
    A3["03<br/>tables"] --> A4["04<br/>stamp and rights<br/>ONE PR"]
    A4 --> A5["05<br/>names, notices,<br/>limit on moves"]
    A4 --> A6["06<br/>admin API"]
    A6 --> A7["07<br/>unsharing"]
    A5 --> A15["15<br/>the two notices"]
    A15 --> A8["08, 09<br/>kit, handbook"]
    A7 --> A8
  end
  D10 --> A11
  subgraph S120["S120"]
    A11["11<br/>console"] --> A13["13, 14<br/>support page, kit,<br/>handbook"]
    A12["12<br/>email"] --> A13
  end
  A8 --> A11
  A8 --> A12
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | ADR-017-A1 |
|---|---|---|---|---|
| P17A1-01 | TICK-1918 | `core-dev` | The fix, its right, and the migration for people already affected. Standalone PR into `main` | Order of work; RFC §4 |
| P17A1-02 | TICK-1919 | `postgres-dev` | Harness, then the six cases of RFC §7 | Order of work |
| P17A1-03 | TICK-1922 | `postgres-dev` | Four tables, two unique keys, rights, the relay's narrow read | A1-5, A1-13 |
| P17A1-04 | TICK-1923 | `core-dev` | Column, triggers, stamp, lock, all three conditions, the check on replies, sorting and counting | A1-1 to A1-4, A1-7 |
| P17A1-05 | TICK-1924 | `backend-dev` | `GET /me`, names, `shared_with`, `can_reply`, history, explainer, the limit on moves | A1-8, A1-9, A1-11, A1-15 |
| P17A1-06 | TICK-1925 | `backend-dev` | Switches, groups, rights, members | A1-5, A1-6, A1-10, A1-11 |
| P17A1-07 | TICK-1926 | `core-dev` | Changing a company, the pause, the job, the scheduled check, the alert, unsharing one ticket | A1-14 |
| P17A1-15 | TICK-1935 | `frontend-dev` | The two notices on the support page: on the form and on a shared ticket. In S119, built before 08 | A1-9 |
| P17A1-08 | TICK-1927 | `qa` | Kit, upgrade, rollback | Consequences |
| P17A1-09 | TICK-1928 | Technical Lead | Handbook (S119) | |
| P17A1-10 | TICK-1929 | UX Design Lead | Stitch screens. Part 1, the two notices, first, for 15; then console and support page | A1-6 to A1-10, A1-14 |
| P17A1-11 | TICK-1930 | `frontend-dev` | Console screens | A1-6, A1-10, A1-14 |
| P17A1-12 | TICK-1931 | `backend-dev` | Email to the requester when a colleague acts | A1-9 |
| P17A1-13 | TICK-1932 | `frontend-dev` | Support page, and the kit of S120 | A1-7 to A1-9 |
| P17A1-14 | TICK-1933 | Technical Lead | Handbook (S120) | |

**Critical path:** S72, S73, S74, then 03, 04, 06, 07, 08, 09, 11, 13, 14. 05 and 15 run beside 06 and 07; 12 beside 11.

**Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 16 to 32 in all, plus reviews. 04 and 07 are the least certain. No dates and no gantt, because the start depends on S72 to S74.

**Reviewers:** the Security & Multi-Tenancy Reviewer on every task but the speed test and the console screens; the Postgres & Data Modeling Specialist on 01, 04, 06 and 07; the Technical Architect on 02 and 04; the UX Design Lead on 11, 13 and 15. The CTO signs off the isolation lists in 03.

## What the plan had to settle

| Question | Answer |
|---|---|
| **How often does the scheduled check run?** | **Every 5 minutes,** in `nava-relay` (D-17A1-4). A stopped job is started again 15 to 20 minutes after the change |
| **Who gets the alert at 15 minutes?** | **The two people who get our operator alerts** (D-17A1-5). Their names are still open, in the go-live gate TICK-1814 |
| **Which story takes the mail when a colleague acts?** | **S120, as P17A1-12** (D-17A1-6), with the code S73 builds |
| **How does the erasure job get its note?** | **It is written into Epic 30** (TICK-33) with this plan, and P17A1-07 builds the function the job will ask (D-17A1-7) |

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-17A1-1** | **The fix and the speed test are not stories.** A customer sees nothing new, and they take none of the three story places. No open story branch changes `customers.go`. |
| **D-17A1-2** | **The fix comes without the choice "keep".** Groups and stamps don't exist yet, so there is nothing to keep. P17A1-07 adds the choice to the same function. Until S119, nobody can give a cleared person their company back; only the company's off switch reads it, and that also works by domain. |
| **D-17A1-3** | **All of sharing's API is one story.** Sharing without unsharing would leave a wrong company's people reading tickets, so neither may reach `main` alone. **The two notices ship with it,** because a ticket may be shared only if the person who raised it was told (A1-9, RFC-059 N3). Eight tasks, handbook included. |
| **D-17A1-4** | **The check runs in `nava-relay`.** It already reads across tenants and may start workflows; no other service may do both. It gets one narrow right: five columns of `external_unshare`, only rows older than 15 minutes. **Each row has its own job,** named after the row's own `id`, so Temporal refuses a second run while one is open, and a person who is corrected twice gets two jobs. **A round ends after 100 jobs really started,** not after 100 rows read, and the next round goes on where the last one stopped. So neither 100 long-running jobs nor 100 that keep failing can hold up the ones behind them. It reads no outbox message, so a dead or purged one doesn't matter. |
| **D-17A1-5** | **The alert is `ExternalUnshareLate`, a warning:** one email at once, then one a day. Nothing is exposed while it is on; one company can't see its colleagues' tickets. The age is read every 60 seconds and exported by the relay, not by the job. If the relay itself is gone, the existing alert `RelayCheckDown` fires. |
| **D-17A1-6** | **The mail is a task of S120, not of S73.** S73 comes first and knows no colleagues. If S73 is still on hold when the rest of S120 is ready, the mail moves behind S73 and S120 goes on, because the ADR asks for it only once S73 is built. |
| **D-17A1-7** | **The note for the erasure job is in Epic 30's own issue,** so whoever designs it finds it: "waiting for unshare" means try again later, and report who is still waiting and for how long. |
| **D-17A1-8** | **S119 and S120 go behind S74** in the queue of [the workflow builder order](decisions/2026-12-27-workflow-builder-first.md). They move no other story. |
| **D-17A1-9** | **Tasks 03 to 15 are written now and checked again before their story starts.** S72 to S74 and the speed test come in between. The readiness check runs on each then. It has run on 01 and 02, and the comprehension check on both stories. |
| **D-17A1-10** | **No grooming meeting** (as D-7A3-7): three reviewers checked the design three times. |

## Confirmed by the Solution Architect

The ADR left these open. Confirmed on TICK-1916, 2026-12-28. None changes a decision of the ADR.

| # | Question | Answer |
|---|---|---|
| **Q1** | RFC-059 §6 gives `external_unshare` to `nava_app`, `nava_worker` and nobody else. Who runs the scheduled check? No role listed there can see more than one tenant | `nava_relay`, with the narrow read of D-17A1-4. The CTO signs off the entry in the isolation allow-list, in 03 |
| **Q2** | A1-11 says every change of company writes one entry. A removed domain can change thousands of people | One entry on the company, with a count; it names the removed domains already. From 07 on, also one entry for each group that loses members. A change of one person's company writes its own entry. The migration in 01 writes none, because nobody took the action; it prints the count |
| **Q3** | A1-11 and RFC-059 §4 speak of "an outbox message" for a change. A domain removal has many people | One message and one job **per person**, because a job may delete only the row of the person it has finished |
| **Q4** | What names a job? The person alone isn't enough: the relay's normal start refuses an id that Temporal still remembers, so a person's second job would wait for the check | **An addition to RFC-059 §6:** `external_unshare` gets its own `id uuid`, unique in the tenant. The primary key stays |

## Contracts between the tasks

1. **Tables and rights** (03 builds; 04, 06, 07 use): RFC-059 §6.
2. **`identity.Principal.Company`** (04 builds; 05 to 07 use): company id and name, the types with *see* and *reply*, the target states per type, and `Access` (`none`, `yes`, `code_needed`, `paused`). Only the session check fills it.
3. **`authz.CanReply`** (04 builds; 05 uses it for `can_reply`), so that the answer and the display can't differ.
4. **The lock** `external_sharing:<tenant>` (04 builds; 07 takes it alone).
5. **Settings members** `company_sharing` and `company_shared` (04 reads; 06 writes; 05 shows).
6. **`external.unshare`** (03 builds the column, 07 the rest): target key `external.unshare:<external_unshare.id>`, for both the outbox and the check. The outbox start keeps `REJECT_DUPLICATE`; the check starts with `ALLOW_DUPLICATE`, so that it can start a closed run again.
7. **What the notices read** (05 builds; 15 uses): `company_shared` on the ticket type, `shared_with` on the ticket.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `internal/externalaccess` | 01, 04, 06, 07 | S72, S74 |
| `internal/authz`, `internal/records/pipeline` | 04 | S72, S80, S81, S89, S91 |
| `internal/platform/portalsession`, `internal/identity` | 04 | S72 |
| `internal/relay`, `temporal-server/authz` | 07 | S36, S73, S90 |
| `internal/server` (records, comments, transitions, `me`) | 05, 07 | S80, S91 |
| `internal/notify` | 12 | S73, S113 |
| `console/src` | 11, 13, 15 | S74, S87, S88, S92, S114 |
| Migrations, permission and isolation lists, API definitions | 01, 03, 04 to 07 | nearly every story; shared only as `branching-strategy.md` allows |

The Technical Lead compares the lists again before each story branch is created. S119 is never open together with another story that changes `internal/authz` or the record pipeline.

## Upgrade

1. 01's release, everywhere. Its migration corrects people already affected.
2. S119's release: migrations, then the code. Every switch is off, so nothing changes.
3. An administrator switches sharing on. **Tickets raised before that are never shared.**
4. **Going back** to the release before S119 shows less, never more. A domain removed while the older code ran unshared nothing, so an administrator removes it again afterwards. P17A1-08 tests this and writes the steps down.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Sharing one ticket with a person (A1-12) | A tenant asks for partners | Solution Architect |
| The customer's own administrator manages groups | A tenant has too many companies to manage | Solution Architect |
| An exact count of moves across copies of the API (RR31) | More than 3 copies run, or a report of misuse | Security & Multi-Tenancy Reviewer |
| How long a pause lasts: not measured, as the ADR says (RR25) | The alert fires, or a tenant complains | Technical Lead |

**No isolation work is cut.** The conditions, both triggers and the mutants are in 04, the keys in 03, the pause and its check in 07. **The notices aren't cut or moved later either:** S119 isn't accepted without them.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-C1, C2 | 04; the explainer's part in 05 |
| CI-C3, C7, C9, C12 | 04 |
| CI-C4 | 07; group changes against publishing and company edits in 06 |
| CI-C5 | 04; unsharing one ticket in 07 |
| CI-C6 | 04; the limit on moves in 05 |
| CI-C8 | 01; groups and unsharing in 07 |
| CI-C10 | 03 (groups), 04 (tickets) |
| CI-C11 | 05 |
| CI-C13 | 05; again in 12, with the new mail |
| CI-C14 | 04; the staff group list in 06 |
| API scenarios of the ADR | in the task that builds each operation; 08 checks that none is missing |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 03, 04: `tenant_id` first in every key, two tenants in every test. Between two companies of one tenant the wall is the access condition: CI-C1, C2 |
| I2 tenant from a verified source | 04: the session row, unchanged |
| I3 least privilege | 03: rights as in RFC-059 §6; the relay reads five columns of old rows; `nava_portal` gets nothing |
| I4 one write path | 04, 07: stamping and clearing in the pipeline, each with its audit entry |
| I5 one authorization layer, in the query | 04: one planner; SQL and Go answers compared for each row |
| I6 replay | 07: a new workflow type; no recorded history changes |
| I7 nothing twice | 06, 07, 12: replays write, start or send once |
| I8, I9 | Not touched |
