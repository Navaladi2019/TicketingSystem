---
type: adr-erratum
id: ADR-012-E9
title: "Erratum E9 to ADR-012-A3: the AI run view hides a retried run's AI step from readers from whom a choice is hidden"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1357, PR #1682)
issue: TICK-1357
rfc: "none (a gap the Technical Lead found while planning step 2 of TICK-1357)"
supersedes: none
amends: "[[ADR-012-A3-one-exit-from-an-ai-step]] P11 (the three levels), CI-9 and CI-10; PLAN-013 D-13-20 and contract C1"
evidence: "docs/adr/ADR-012/E9/spikes/README.md; docs/adr/ADR-012/E9/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 APPROVE, with three texts, all in); Security & Multi-Tenancy Reviewer (round 1 APPROVE, with two texts, both in)"
---

# ADR-012 erratum E9: the AI run of a retried run

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after the Technical Architect and the Security & Multi-Tenancy Reviewer approved and the comprehension check.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I5 (one place decides who may see what) holds, because the run page and the AI run view ask the same function. Tenants stay apart; all of this happens within one customer.

**What changes:** a workflow is a series of automatic steps on a ticket, and in some of them an AI works. If a workflow fails and somebody starts it again, a person from whom some of the ticket's information is hidden no longer finds the second attempt's AI work in the AI view, the screen that shows what the AI did. For a workflow that failed and wasn't started again, nothing changes.
**Why:** the second attempt starts where the first one failed. If the AI view shows that it came to the AI step, this can tell the person where the first one failed, and so something about the information that is hidden from them, such as a salary.
**What you'll see when it's done:** an administrator who may not see "salary" opens the AI work of a workflow that was started again and gets "not found". A colleague who may see every field gets all of it.

**Codes used below:**
- **[ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md)** = the amendment on AI steps. Its **P11** sets the three levels of the AI run view: **level 1** = 404, as if it didn't exist, for example if the AI step is a hidden step; **level 2** = that the AI step was reached, when, and by which agent, but not how it went; **level 3** = everything. **CI-9**, **CI-10** = its tests of the levels.
- **[ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md)** = the erratum on failed and retried runs. **E4-7** = a retried run's page shows no steps to anyone from whom any choice in the definition is hidden. **E4-R1** = its accepted risk that some signs of where a run went remain, such as the ticket's history. **E4-R2** = its accepted risk that such readers get less help with a failed run.
- **PLAN-013** = [the plan for ADR-012](../delivery/plan-adr-012.md). **D-13-20** = its rule that the AI run view decides from a copy on `agent_run`, never from `workflow_ref`. **C1** = its contract for the AI tables. **TICK-1354** = the task that writes `agent_run` (story S38); **TICK-1357** = the task that builds the AI run view (S39); **S40** = the first AI step that customers can publish; **TICK-1360** = its task for suggestions. **E9-*n*** = a decision here.
- **Run** = one execution of a workflow for one ticket, a row in `workflow_ref`, deleted 30 days after it closes. **Retried run** = a new run that goes on where a failed one stopped; `retry_of` names the failed one. **First run** = one that isn't a retry. **`agent_run`** = one row per AI step that a run reached; it is never deleted. Its **parent** is the run that the step belongs to. **Chain of starters** = the stored list of the runs that led to a run, if a workflow started it. **`decisions`** = the API list of the actions that ran on a ticket; it leaves out what the AI did if the reader isn't at level 3. **Definition** = the workflow as drawn.
- **Mask** = the fields that a reader may not see. **Hidden choice** = a step whose outcome depends on a field hidden from the reader, or a step that our code can't resolve, for example because it doesn't know its type. An AI step reads every field, so it is one for anybody with a hidden field. **Hidden step** = a step that some path from the start reaches through a hidden choice. **`StepHidden`**, **`AnyHiddenChoice`** = the answers of our one function (`internal/workflow/visibility`) to "is this step hidden?" and "does the definition have a hidden choice?".

## The problem

P11 tests whether the AI step is a hidden step. It was written before E4, and doesn't ask whether the run is a retry. Take this workflow, and a reader who may not see the salary:

```mermaid
flowchart LR
  W["Wait an hour"] --> U{"Urgent?<br/>(visible)"}
  U -- yes --> A["AI step"]
  U -- no --> S{"Salary high?<br/>(hidden)"}
  S -- yes --> C["Change the ticket"]
```

The ticket isn't urgent, and the run fails. Somebody marks the ticket as urgent and retries the run.

| The first run failed | Its page, and its AI runs | The retry starts at | What the AI view answers for the retry, by P11 as it stands |
|---|---|---|---|
| while deciding on the salary | the page is the same in both cases; there is no AI run | "Urgent?", and now goes to the AI step | **level 2** |
| after the salary decision | the page is the same in both cases; there is no AI run | "Change the ticket" | **404**, because there is no AI run |

So the reader learns whether the first run got past the salary decision, which is what E4-7 hides on the page. A test with today's visibility function and run page confirms it; the level itself was worked out in the test, because the AI view isn't built.

## Decision

| # | Decision | Why |
|---|---|---|
| **E9-1 · retried run** | The AI run of a retried run is **level 1** for everyone from whom any choice in the definition is hidden (`AnyHiddenChoice`), wherever the run started. This is asked before levels 2 and 3. It holds for `GET /ai/runs/{id}`, the list and the filter on `decisions`. A reader with a hidden field therefore never gets level 2 for a retried run, because the AI step itself is a hidden choice for them. | The same rule as E4-7, so the page and the AI view can't differ |
| **E9-2 · first run, also if it failed** | P11 stays. Level 1 if the AI step is a hidden step. Otherwise a reader with a hidden field gets **level 2**, whether the run is open, stopped, finished or failed. | [Below](#why-a-failed-first-run-keeps-level-2) |
| **E9-3 · how the view knows** | New column `agent_run.is_retry boolean NULL`. The insert sets it from the parent's `workflow_ref` row `p`: `p.retry_of IS NOT NULL`. No role may update it. **NULL means "not recorded" and is level 1 for everyone,** like the other copies of D-13-20. | `workflow_ref` is deleted after 30 days, and the answer must stay the same |
| **E9-4 · one rule in code** | "A retry, and a choice is hidden" becomes one exported method: `func (r Result) HiddenRetry(retried bool) bool { return retried && r.AnyHiddenChoice }`. The run page (`hiddenRetry` in `internal/workflowruns/view.go`) passes `retryOf != nil`. The level function in `internal/ai/runview` treats a NULL `is_retry` as an empty copy, like a NULL `definition_version_id` or a NULL chain of starters. It never calls `HiddenRetry` with a guessed value. | Two copies would drift apart, and NULL is handled in one place |

### Why a failed first run keeps level 2

**Level 2 can't give a hidden field away here.** A first run begins at the definition's start. If the AI step isn't a hidden step, no path from the start to it passes a hidden choice. So whether the run reached it was settled before anything hidden was looked at. How it left the AI step isn't in level 2, which is the same for every outcome. Workflows can't contain loops: publish and the workers refuse them.

**When to look again.** The argument assumes that a run is at one step at a time. A step type that runs branches in parallel reopens E9-2: a first run could then fail at a hidden choice on another branch before it reaches the AI step.

A retried run begins in the middle, at a place that depends on the first run's failure. That is why the same argument fails there, and why the two get different rules.

**The page shows less, and that is fine.** The page is built from the log of saved steps. A run that fails while it decides a hidden choice saves no log row, and one that fails later does. So the page has to end before any hidden choice, and for these readers the AI step is one (E4). An `agent_run` row is written when the AI starts, before anything after it can fail, so it is there in both cases.

**Level 1 would also cost more.** `agent_run` would need to learn that its workflow failed later, so a row that is written once would have to change after the AI has finished. And an entry that a reader could open while the run was going would vanish when it failed.

## Consequences

- **Nothing to migrate.** `agent_run` has no rows: nothing writes to it in `main`. Adding a nullable column rewrites no table.
- **No change of rights.** `nava_app` and `nava_worker` may already read every column of `agent_run`, and the worker may insert every column. Its list of columns for UPDATE doesn't get this one.
- **TICK-1357 adds the column, and TICK-1354 has to write it before S40 lets customers publish an AI step.** S40 already waits for S38, so the order holds. A row without it stays hidden from everyone for good. That is the safe side, and a test catches it (E9-T3).
- **`ai_run_id` on the run page needs nothing new.** It is given only for steps that the page shows, and a retried run shows none to such a reader. For a failed first run, such a reader finds the AI run through the list, not through the page. The screen then has no name for the step.

## Tests

| Test | Must show | Where |
|---|---|---|
| **E9-T1** (CI-10 gains) | For a reader with a hidden field, a retried run that reached the AI step: `GET /ai/runs/{id}` gives the same 404 as an unknown id, and the list leaves it out without a count. Started before the AI step and at it, and a retry of a retry; open, failed, stopped and finished. Also with the hidden field on another step than the AI step. A reader without a hidden choice gets level 3. **An AI run of a workflow that was started because a retried run changed the ticket at a visible step is judged as a first run: level 2 or 3, not 404** | TICK-1357 |
| **E9-T2** (CI-9 gains) | For a first run that failed on leaving the AI step, and one that failed later: level 2, with answers that differ only in ids and `created_at` from those of an open run | TICK-1357 |
| **E9-T3** | The real insert sets `is_retry` to true for a retried parent and to false for another, never NULL. A row with NULL is level 1 for every reader | The insert: TICK-1354. The level: TICK-1357 |
| **E9-T4** | The answers are the same before and after the `workflow_ref` row is deleted, for a retried run too | TICK-1357 |
| **E9-T5** | `decisions`: a retried run's AI entry is left out for a reader without a mask on the ticket's type who still has a hidden choice, for example a step that can't be resolved | TICK-1357 |

**API test scenarios.** No operation and no status is added. The cases above come under 200 and 404 of `GET /ai/runs/{id}`, and 200 of the list and of `decisions`.

**Evidence** ([spike](ADR-012/E9/spikes/README.md), on `ae2926c698`): without E9-1, the two retries in the table can be told apart; with it they can't. First runs give level 2 in all five states tried: open, stopped, finished, failed on leaving the AI step, and failed later. **Not tested:** the API, the database and the column, which aren't built.

## Risks and residuals

No new kind of risk. Two accepted ones ([register](../security/accepted-risks.md)) get a wider text:

| Residual | Owner | Revisit trigger |
|---|---|---|
| **Runs started by a retried run** (AR-TICK-1963-01). A workflow started by a write at a visible step of a retried run is not hidden by E9-1, and neither is its AI run. The chain of starters doesn't record retries. This is the channel that E4-R1 accepts ("a workflow that this change starts"), and the child's AI run adds nothing to it, because the child is a first run (E9-2). **But it lasts longer:** the child's page is deleted after 30 days, and its AI run stays. Low | Security & Multi-Tenancy Reviewer | As E4-R1 |
| **A failed run with an AI run** (AR-TICK-1876-08). The reader knows that the AI had finished before the run failed, but not how. Low | Security & Multi-Tenancy Reviewer | As AR-TICK-1563-01, or a step type that runs branches in parallel |

**Not covered here: the list of waiting AI suggestions** (`GET /ai/suggestions`). It doesn't ask yet whether the AI step is hidden from the reader. TICK-1360 builds that list, and isn't released before the Solution Architect has decided it.

**E4-R2** also covers the AI view: an administrator with a hidden field sees nothing of a retried run's AI work, and may need a colleague who sees every field.

## Rejected options

| Option | Why |
|---|---|
| Level 1 for failed first runs too | It hides nothing that depends on a hidden field, and costs a second write to `agent_run` |
| Leave P11 as it is | The leak above |
| Ask `workflow_ref.retry_of` | The row is deleted after 30 days. The answer would change |
| Store the failed run's id instead of yes or no | That run is deleted too, and the rule doesn't need it. Yes or no holds less |
| `NOT NULL` | It would be stricter, but the other two copies use NULL for "not recorded", and every test that inserts a row by hand would break. E9-T3 covers the same mistake |
| Judge a retried run by the step where it started | Fails for a retry of a retry, as in E4 |

**Dissent:** none.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. This corrects who sees part of a view that isn't built yet. It adds no feature, and I1–I9 stay as they are.
