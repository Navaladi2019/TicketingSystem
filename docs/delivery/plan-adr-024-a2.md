---
type: plan
id: PLAN-024-A2
title: Implementing ADR-024-A2 (one page with all workflow activity on a ticket, and the workflow's name in the ticket's history)
adr: "[[ADR-024-A2-all-workflow-activity-on-a-ticket]] (ACCEPTED 2027-01-01, TICK-1994; PR #1676, `main` at `7147b40ef9`)"
issue: TICK-2006
status: APPROVED (2027-01-01, PLAN VERDICT by the Solution Architect on TICK-2006, two corrections folded into the tasks)
date: 2027-01-01
owner: Technical Lead
---

# PLAN-024-A2: all workflow activity on a ticket

## Summary

**Decided: one story, S121 (TICK-1993), with five tasks, and two more outside it. The first code task merges into `main` on its own, ahead of the rest.** The page can only show what a run changed from the day that task ships.

**It waits for S39 as well as S38.** The ADR names only S38. But S39 (the AI run view, in progress) changes `internal/workflow/visibility/mask.go` and `internal/workflowruns`, the same code. Only the Stitch design can start now.

**The one risk that matters most: a name, or a missing name, that tells someone what a hidden field says.** One point of the rule has never been tested: a change of only hidden fields stays unnamed. Its test (A2-T7) is written first in P24A2-03, and must fail before the code exists. If the rule can't be kept, the task stops and the Solution Architect decides.

```mermaid
flowchart LR
  S38["S38<br/>AI steps in the engine"]:::ext --> A2
  S39["S39<br/>AI run view"]:::ext --> A2
  A2["02, alone into main<br/>stricter rule,<br/>then saved links"] --> A3
  A2 --> S40["S40: TICK-1360<br/>AI changes"]:::ext
  A1["01<br/>Stitch"] --> A4
  subgraph S121["S121 story branch"]
    A3["03<br/>who sees a link,<br/>both API calls"] --> A4["04<br/>page, history,<br/>card"]
    A4 --> A5["05<br/>kit"] --> A6["06<br/>handbook"]
  end
  A5 -.-> A7["07<br/>timed run,<br/>needs a CPU slot"]
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P24A2-01 | TICK-2008 | UX Design Lead | Stitch: the page, the history entry, the link on the card | none |
| P24A2-02 | TICK-2009 | `backend-dev` | **First A2-3b,** then four migrations and both links (A2-1, A2-2). A2-T1, T1b, T2, T9, the stored part of T8 and the unit part of T3 | S38, S39 in `main` |
| P24A2-03 | TICK-2010 | `backend-dev` | The rule (A2-3) and both API calls (A2-4 to A2-6). A2-T3 to T8b, the read part of T9 | 02 |
| P24A2-04 | TICK-2011 | `frontend-dev` | The page, the named history entry, the link on the card (A2-8, A2-9). A2-T10 | 01, 03 |
| P24A2-05 | TICK-2012 | `qa` | Acceptance kit, and the harness for the timed run | 04 |
| P24A2-06 | TICK-2013 | Technical Lead | Handbook | all of 01 to 05 |
| P24A2-07 | TICK-2014 | `qa`, `Performance pending` | Timed run: 150 ms and 200 ms | 05, and a CPU slot from the owner |

01 and 07 aren't children of the story: 01 can then run while the story is parked, and 07 can't hold up its acceptance.

**Critical path:** S38 and S39, then 02, 03, 04, 05, 06. **Size, a guess from tasks of similar shape (S89):** 1 to 3 agent runs per task, 8 to 16 in all, plus reviews. 03 is the least certain. No dates and no gantt, because neither S38 nor S39 is finished.

**Reviewers:** the Security & Multi-Tenancy Reviewer on 02 and 03; the Postgres & Data Modeling Specialist on 02, 03 and 07; the UX Design Lead on 04; the Technical Lead on 02, 03 and 05. The CTO signs off the isolation lists if 02 adds entries.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-24A2-1** | **02 merges into `main` alone, before the story branch exists.** Each week earlier is a week more that the page can show. It also closes A2-R7 earlier. Nothing is half-built by it: it changes no API, and the new columns are only written. |
| **D-24A2-2** | **02 waits for S39 too.** Two open stories never change the same hand-written code (`branching-strategy.md`), and S39 lists both places as its own. Splitting 02 so that the links go first would break the CTO's condition that A2-3b comes first. |
| **D-24A2-3** | **A2-3b is the first commits of 02.** If the owner says that a customer is live, or sets a go-live date before 02 has merged, it becomes a bug of its own and ships at once, also beside S38 and S39: about ten lines and five test cases. They then take `main` first. The question is on TICK-1994 and isn't answered yet. |
| **D-24A2-4** | **S40's TICK-1360 starts after 02.** AI changes fill the columns that 02 adds. If it came first, they would stay unnamed for good. S40 also waits for S38, S39 and parts of S20 and S91, so this should cost it little: 02 is one task. |
| **D-24A2-5** | **The timed run is an issue of its own,** not part of the kit task as in the ADR's table. Otherwise the story would wait for a CPU slot. A miss can't change a table or an API (ADR, "What it costs"), so it isn't a design spike. The harness is built with the kit, and a miss is fixed inside 07. |
| **D-24A2-6** | **04 waits for 03, not only for its contract.** The page needs the SDK that 03 generates, and there is one Frontend Engineer. Working beside 03 would save about one run and risk a second one. |
| **D-24A2-7** | **No grooming meeting** (as D-31-8): three reviewers checked the design twice, and the CTO ruled on it. Fresh readers checked the story and tasks 01 to 04 and found no blocker; the gaps that change what is built are closed in the texts. 03, 04 and 05 are compared with the code again before the story leaves `backlog`. |

## Confirmed by the Solution Architect

PLAN VERDICT: APPROVED on 2027-01-01 (TICK-2006). The ADR leaves these open; all seven answers are confirmed. Two corrections are in the tasks: "Runs it started" leaves out retries (TICK-2008, TICK-2011), and a page of runs is read without a query per run (TICK-2010).

| # | Question | Answer |
|---|---|---|
| **Q1** | May 02 wait for S39 too, which delays the first saved links? | Yes, for the reason in D-24A2-2 |
| **Q2** | What does `started_by_run` say for a retry? | The run that started the first try, because A2-2 copies it. `started_by` stays `retry`, and the page shows both. The starter's card lists only the first try |
| **Q3** | Which shape has `workflow.step` in the history? | `{key, label}`, as in `started_by_run` |
| **Q4** | Which answers do Stop and Retry give? They return the same run object. | They gain `started_by_run` too |
| **Q5** | Which codes do wrong parameters get? | 400 `validation_failed` for `detail`, `limit` and `source`; 400 `invalid_cursor` for a cursor of another query |
| **Q6** | The page should first answer "is something failed or open?", but sorts by start. Is a summary above the list allowed? | No. It would count runs. Such a run stands out on its own card |
| **Q7** | A change whose run began between the page's two reads: what happens? | The page loads both once more, and otherwise waits for the next refresh. It is never shown as a change without a name |

## Contracts between the tasks

1. **Columns, `CHECK` and insert:** the SQL in the ADR. 02 builds; 03 reads; TICK-1360 fills them for AI changes.
2. **`pipeline.Command.WorkflowStep`** beside `WorkflowRef`: 02 builds. S81's `action` step (TICK-1570) passes its run and step in the same way.
3. **`visibility.LinkShown`:** 03 builds; the history and both run calls use it, and no other code judges a link.
4. **API:** the two contract tables in TICK-2010. 04 and 05 use them.
5. **Screens:** names, ids and final texts in the last comment on TICK-2008. 04 builds only from them.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/workflow/visibility` | 02, 03 | **S39** (`mask.go`), S38 (a test) |
| `internal/outbox`, `internal/records/cascade/retrystart.go` | 02 | **S38** |
| `internal/records/pipeline`, `internal/records/store`, `internal/workflow/recordports` | 02 | S40, S81, S116 |
| `internal/workflowruns`, `internal/server/workflowruns.go` | 03 | **S39**, S38, S116 |
| `internal/server/records_patch.go`, `history_outside.go` | 03 | S119 |
| `console/src/runs`, `console/src/workspace/ticket` | 04 | S117, TICK-1873, and the console stories of AI |
| Migrations, permission and isolation lists, API definitions | 02, 03 | nearly every story; shared only as `branching-strategy.md` allows |

In bold: open now. The others are in `backlog`. The Technical Lead compares the lists again before 02 starts and before the story branch is created.

## Approvals and the main workflow (ADR-032, ADR-034)

The owner asked on 2027-01-01 whether approvals on tickets (TICK-1997, ADR-032) matter here. Checked against ADR-032 at `f1ee8b10a91` (PROPOSED) and ADR-034 at `dc5cdc03b80` (ACCEPTED, not merged). **Nothing in S121 changes, and it doesn't wait for them.**

| Point | What it means |
|---|---|
| The step `request_approval` | It appears on the page as one more step with its way out, because the page shows steps with the run page's code. Who decided, shown on the run page, comes with part 2 of ADR-034 |
| The last approval moves the ticket (ADR-032 D3) | A person makes that change, not the workflow. The history names the person, and the page doesn't list the change under the run |
| Who may see the step | The story that builds the step must declare what it reads (`steptype.Type.Reads`). Without that, `visibility` hides the steps after it, and the workflow's links, from everyone |
| Same code | `internal/records/pipeline`, `internal/outbox` and the ticket page. Building the approval step starts after S82. Their plans list TICK-2009 as a neighbour, and no story that changes these files is open beside it |

## The cut

Nothing of the ADR is cut. Names for AI changes come with S40, as the ADR says. Until 07 has run, both budgets are unproven, and the story can be accepted without them.
