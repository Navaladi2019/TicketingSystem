---
type: adr-erratum
id: ADR-024-E4
title: "Erratum E4 to ADR-024: the page of a failed run leaves out the choice that the reader may not see, and a retry doesn't give it away"
status: ACCEPTED
date: 2026-12-30
accepted: 2026-12-30 (Solution Architect verdict, TICK-1963)
issue: TICK-1963
rfc: "none (a leak found in the reviews of PR #1606, TICK-1958)"
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D8 and D9 (run page, board, Retry), CI-7 and CI-8; [[ADR-012-A3-one-exit-from-an-ai-step]] D8-b and P16 (the answer `applied_unknown`)"
evidence: "docs/adr/ADR-024/E4/spikes/README.md; docs/adr/ADR-024/E4/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (E4-1 to E4-4 confirmed on TICK-1958; E4-5 to E4-8 round 1 CHANGES, re-check APPROVE)"
---

# ADR-024 erratum E4: a failed run hides the choice

**Status: ACCEPTED, 2026-12-30,** by the Solution Architect, after one revision, both reviewers' approval and the comprehension check.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I5 (one place decides who may see what) holds, because the page, the board and Retry all use the same function. Tenants stay apart; everything here happens within one customer.

**What changes:** a workflow is a series of automatic steps on a ticket. If one fails, its page now ends before the first decision that depends on information the reader may not see. If somebody retries it, the page of the second attempt shows that reader no steps and no result.
**Why:** the page showed that decision only if the workflow had got past it. That told the reader something about the hidden information, for example whether a salary was above a limit.
**What you'll see when it's done:** an administrator who may not see "salary" opens two failed workflows. One failed while it was deciding on the salary, the other one later. Apart from the ticket and the times shown, both pages look the same.

**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D7** = its rules for how a run ends, with an **hourly check** that closes runs that died without telling us. **D8** = who sees which steps, reasons and results; it hides the result of an `end` step that is a hidden step. **D9** = Retry; "if the failed step is hidden from the admin, a refusal gives no reason". **CI-7**, **CI-8** = its tests of Retry and of hiding. **[ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md)**, **E3-5** = where a retry starts. **[ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md)** = the amendment that added **D8-b**: once a run reaches a hidden choice, the page shows that step and "Further steps hidden", and nothing changes when the run goes on. **E4-*n*** = a decision here, **E4-R*n*** = a risk.
- **Run** = one execution of a workflow for one record, such as a ticket. A failed run is retried by a **new run**, which starts where the first one failed; `retry_of` names the first one. **Definition** = the workflow as it was drawn.
- **Reader** = a tenant admin (a customer's administrator) or an auditor (may read, not change). Only they can open a run's page. Other staff see its state and result on the ticket.
- **Hidden choice** = a step whose way out, or whose action, depends on a field hidden from the reader. **Hidden step** = a step that at least one path from the definition's start reaches through a hidden choice, even if another path reaches it without one.
- **Walk** = one call of the engine that decides the next steps. It passes conditions until it reaches a step that waits, writes or ends. It then saves that step as the run's **position** (`step_id`) and writes one row to the **log** (`workflow_walk_log`), both or neither. The row lists every step the walk passed, so visible steps can share a row with a hidden choice. **A walk that fails writes no row.**
- **`failure`**, **`exit`**, **`further_steps_hidden`**, **`steps`** = fields of the answer of `GET /workflow-runs/{id}`: where and why it failed, the way out a step took, the row "Further steps hidden", the steps. The engine stores the **failed step** (`failed_step_id`, where the failed work began) and a fixed failure code when it closes a failed run. A run that the hourly check closed has no failed step. A failure is **exact** if the run's position is the failed step. Otherwise it failed at that step or later in the same walk.
- **Stopped** = ended by an administrator. **Result** = the business result that a finished run can carry, such as "approved". **AI step** = a step where an AI agent works on the ticket. It reads every field, so it is a hidden choice for anyone with a hidden field.
- **`retry.reason`** = a field that S88 adds to the page's answer: why the run can't be retried. The refusals of Retry, all 409: **`not_retryable`** = this run can't be retried, for example at an AI step that had already begun; **`applied_unknown`** = we can't tell what an AI step of the failed run did; **`already_retried`**; **`workflow_off`** = the workflow is switched off.
- **Board** = the screen that counts a workflow's runs per step. It has one entry for all steps hidden from the reader, called "hidden step". **S88** = the story that builds the board and Retry (TICK-1680); **P24-21** and **P24-22** are its tasks for Retry and for the board. **S89** = the run page (TICK-1677); **PR #1606** is its API. **S81**, **S82** = the stories that add steps for actions and rule tables. **AR-…** = a row in the [accepted-risks register](../security/accepted-risks.md).

## The problem

Take a timer, then a hidden choice, then a change to the ticket. Under D8-b, PR #1606 showed:

| The run failed | Timer's `exit` | Hidden choice |
|---|---|---|
| while deciding the hidden choice | empty | shown with the run's start time, because the log has no row for it |
| later | `next` | shown with its real time |

If one way out fails at once and the other one later, the page tells which way the run went. The Principal Software Engineer found this and Security reproduced it, also for runs closed by the hourly check.

## Decision

**For failed runs (built in S89):**

| # | Decision |
|---|---|
| **E4-1 · the cut** | The page leaves out the first log row that contains a hidden choice or a hidden step, and everything after it. A run that failed while deciding the hidden choice has no such row; its log already ends there. |
| **E4-2 · the step before** | It has no `exit`, and `further_steps_hidden` is true. If the cut is at the first row, `steps` is empty. |
| **E4-3 · no stand-in** | The hidden choice isn't added as a step. The log has no time for it, and the run's start time gave the difference away. |
| **E4-4 · the reason** | `failure` is null, and `further_steps_hidden` is true, in the [cases below](#when-failure-is-null-e4-4). |

#### When `failure` is null (E4-4)

"Can meet" = a walk that begins there can come to a hidden choice or a hidden step before it stops. The step where it begins counts too.

| Stored | Null if |
|---|---|
| A failed step, exact | That step is a hidden choice or a hidden step |
| A failed step, not exact | A walk from that step can meet one |
| No failed step, but a position | The position is a hidden choice or a hidden step, or a walk from one of its ways out can meet one |
| Neither | A walk from the step where the run started can meet one |

**For everything else:**

| # | Decision |
|---|---|
| **E4-5 · open, stopped and finished runs** | Except for retried runs (E4-7), D8-b stays: the hidden choice is shown once it is reached. What this gives away is accepted as [E4-R1](#risks-and-residuals). |
| **E4-6 · a failed run on the board (S88)** | It counts once, under **Failed**, wherever it failed. It never counts under a step or under "hidden step". Its card names a step or a reason only if `failure` isn't null for this reader. Otherwise the card has neither, and no note that something is missing. **Open runs** count as D8-b says. |
| **E4-7 · a retried run (S88)** | It concerns everyone from whom **any** choice in the definition is hidden, wherever the run started. [Details](#a-retried-run-e4-7) |
| **E4-8 · what "the failed step is hidden" means for Retry (S88)** | It means that `failure` is null for this reader. Then the dialog names no step. A run that would be refused as `applied_unknown` is refused as `not_retryable` instead. The answer has the same body in both cases, and `retry.reason` on the page is null in both. The code alone would say that the run passed an AI step. `already_retried` and `workflow_off` stay as they are, because they don't depend on the step. This replaces a test on the failed step alone, which would miss the cases that E4-4 adds. |

`GET /workflow-runs/{id}` keeps its fields. The page shows the same text for every null `failure`.

### A retried run (E4-7)

For a run with `retry_of`, everyone from whom any choice in the definition is hidden gets this, whatever the run's state:

| Where | What they get |
|---|---|
| The run's page (admins and auditors) | Its state. No steps, `failure` null, no result, `further_steps_hidden` true |
| The ticket's list (**all staff**) | Its state. No result |
| The board, while the run is open (admins and auditors) | It counts under "hidden step", **and its card is listed only there**, never under the step it is at. The card shows neither the step nor when the run reached it |

Everyone else sees the run as usual.

**Why it needs its own rule.** A new run starts where the first one failed, so its first step says where that was. With E4-1 to E4-4 alone, one click on **Retry** brought the leak back:

| The first run failed | The new run's page |
|---|---|
| while deciding the hidden choice | the hidden choice, then "Further steps hidden" |
| later | only "Further steps hidden" |

**The result has to go too.** A run that started behind the hidden choice can only end at a hidden step, so D8 hides its result. If a result showed, the first run had not got past the choice.

E4-7 looks at the reader and the definition, never at where the run started. So it can't differ between the two. D8 already does the same with end times and "waiting", which it leaves out if any choice in the definition is hidden.

### Why the open page stays as it is (E4-5)

The Technical Lead suspected a difference here, and a test confirms it. While a walk keeps failing, the open page still shows the step before it. Once a walk has succeeded, the page shows the hidden choice. Somebody who looked before the run failed knows which it was. A run that is stopped in that state keeps the difference for good.

I accept this, for three reasons:

1. **The state gives nearly the same away.** Everybody who can open the ticket sees "Running" turn into "Failed". A walk is tried ten times, for about six minutes; only a suspension (our operators pause the customer's work) makes it longer. A run that is still "Running" well after that has got past. With the state alone, a reader has to know roughly when the walk began; the page spares them that, and nothing more. The hint of the state is already accepted (AR-TICK-1563-01), and changing the page wouldn't remove it.
2. **It takes a rare fault.** "Failed while deciding" means that the walk failed, hardly ever the decision itself. Today a condition or branch returns a step for every value and never an error. Testing an access policy fails only if the database does, or if the record is gone. So one way out has to fail for another reason, for example because the engine can't build the instruction for the step it leads to.
3. **Closing it costs too much.** The page would never show a hidden choice, and would show the step before it as current for as long as the run is open. AI steps read every field, so an administrator with one hidden field could no longer see that a run is at an AI step.

## Consequences

- **PR #1606 needs nothing beyond what the reviewers asked for.** E4-1 to E4-4 are their rules, unchanged. E4-6 to E4-8 belong to S88, because no run can be retried before it. Nothing is live, so nothing is migrated.
- **For S88:**
  - **The start of a retried run.** For readers with nothing hidden, a failed retry without a stored step or position must name its own `start_step_id`, not the definition's start, which PR #1606 uses. That is about a correct page, not about hiding: E4-7 answers before E4-4 is asked.
  - **The board's counts.** For a reader with a hidden choice, retried open runs leave the counts and card lists of their steps and go to "hidden step". The capped count already reads each run's row, so it can split by `retry_of` without another read ([query](ADR-024/E4/critique/technical-architect-round1.md)). That is by reading, not measured. P24-22, the board's task, compares the plan with SP-3's, the speed test of the board (345 of 350 ms). If it is too slow, the query changes, not the rule.
  - **The counting limit.** For such a reader, "hidden step" says "Not all counted" whenever **any** step reached the limit of 1,000 runs. Otherwise a retried run that isn't counted would show that it is at a busy step.
  - **Cards under "hidden step".** If the board lists them, P24-22 adds a small index of open retried runs: `(tenant_id, definition_id, outbox_id) WHERE closed_at IS NULL AND retry_of IS NOT NULL`.
  - **Cards under "Failed".** Whether `failure` is null follows from the run's row, the definition and the reader's mask. The board works it out without reading the log.
- **A failed run shows such a reader less than D8-b promised:** not even that it reached the hidden choice (E4-R2).

## Tests

| Test | Must show | Where |
|---|---|---|
| **CI-8, failed runs** | The whole answer is the same for a run that failed while deciding a hidden condition, one that failed after it, and one closed by the hourly check on either side. Once with a step before the choice, and once with the choice as the first step. The rows are those the engine really writes. **One exception since S88: `retry.allowed`** *(clarified 2027-01-01, TICK-1972)*. It is false if the run itself can't be retried: the hourly check closed it, so no failed step is stored, or the loop limit ended it. `retry.reason` is then null. This hint is accepted (AR-TICK-1563-01) | S89, PR #1606; the exception: S88, PR #1636 |
| **CI-8, the code** | A failure that can be that of a hidden step has no code. A failure at a visible step still has one | S89, PR #1606 |
| **CI-8, retried runs** | For a reader with a hidden choice, new runs that started before the choice, at it and after it give the same answer: open, stopped, failed, and finished with a result. The same for a retry of a retry. In the ticket's list, a member of staff and an administrator with the same mask both get no result. A reader without a hidden choice sees steps and result | S88, P24-21 ([test to start from](ADR-024/E4/spikes/security_e4_7_test.go.txt)) |
| **CI-8, board** | A failed run adds one to **Failed** and nothing to a step or "hidden step". Its card and its page agree. For a reader with a hidden choice, a retried open run is counted and listed only under "hidden step", wherever it started. If one step is over the limit, "hidden step" says "Not all counted" | S88, P24-22 |
| **CI-7, Retry** | With a null `failure`, the dialog names no step, `retry.reason` is null, and a run that can't be retried because of an AI step gives the same 409 body as one that would be `applied_unknown`. Also if the stored failed step is visible | S88, P24-21 |

**API test scenarios.** No operation and no status is added. `GET /workflow-runs/{id}`, `GET /records/{entity}/{id}/runs`, the board and `:retry` keep the scenarios of ADR-024, with the cases above under 200 and 409. `applied_unknown` (ADR-012-A3) is now only sent if `failure` isn't null.

**Evidence** ([spike](ADR-024/E4/spikes/README.md), on PR #1606's code at `85a5430b2c9`): the leaks in failed and retried runs appear without the rules, and are gone with a trial version of E4-1 to E4-4 and E4-7. The open page differs in both, as accepted. **Not tested:** the board and Retry, which aren't built, and the whole way from a real failing engine to the page. That a failing walk writes no row is read from the code (`internal/workerguard/position.go`, `SavePosition`, on TICK-1946's branch).

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E4-R1** | While a run is open, or if it was stopped, its page and the board show whether it got past a hidden choice or is stuck deciding it. Together with a later "Failed", that can hint at a hidden field. It needs a way out that fails for another reason, and stays within one customer. **Also:** if a retried run changes the ticket at a visible step, the ticket's history shows it, and so does a workflow that this change starts. That can tell where the retry went, if a visible decision turns out differently the second time. Low | Security & Multi-Tenancy Reviewer | A step type is added whose decision can fail because of a field's value (S81 and S82 check this for theirs); the engine may repeat a failing walk for longer than 10 minutes; or a customer treats a run's state as confidential (as AR-TICK-1563-01) |
| **E4-R2** | An administrator with a hidden field sees less of failed and retried runs, and may need a colleague who sees every field to find the cause. Info | Solution Architect | A customer reports it |

They are in the [register](../security/accepted-risks.md) as AR-TICK-1963-01 and -02.

## Rejected options

| Option | Why |
|---|---|
| Show the hidden choice on failed runs, with the run's start time or without a time | The run's start time was the leak. Without a time, a run that got past still has to lose its real one, and a run that failed before the choice, in the same walk, would have to show it although it was never reached |
| Write a log row when a walk fails | The engine would have to save what it couldn't decide, in a transaction that is being undone. The step would then show for one of the two cases with other times |
| Hide the choice on open runs too | See E4-5 |
| Judge a retried run by its start step, instead of E4-7 | Fails for a retry of a retry: the second run may take a visible path, and the third run's start then says so |
| Judge it by the run it retries, and so on back to the first | Those runs are deleted 30 days after they close. The answer would change over time |
| Refuse Retry if `failure` is null | An administrator with one hidden field couldn't repair such a run at all |
| Count a failed run under "hidden step" as well | A run that failed before the choice would have to be counted there too, and the number would mean nothing |

**Dissent:** none. The Technical Architect first wanted to drop "no result" from E4-7, and withdrew that: a visible result says that the first run did not get past the choice.

## Competitive Gate (ADR-008)

**Result:** N/A. This erratum corrects who sees which part of a run's page. It adds no feature, changes no measured path that exists today, and leaves I1–I9 as they are. ADR-024's own result stands.
