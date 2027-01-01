---
title: "AI run view: what an AI step read, said, did and cost"
section: system
status: in-progress
sources: [docs/data/ai-run-view.md, api/paths/ai.yaml, api/paths/workflow-runs.yaml, api/paths/records.yaml, internal/ai/runview/level.go, internal/ai/runview/runview.go, internal/ai/runview/content.go, internal/ai/runview/chain.go, internal/server/ai_runs.go, internal/server/records_decisions.go, internal/audit/read/actionruns.go, internal/authz/airuns.go, internal/workflow/visibility/visibility.go, internal/workflowruns/workflowruns.go, docs/acceptance/S39/README.md]
adrs: [ADR-012, ADR-012-A3, ADR-012-E6, ADR-012-E9, ADR-019-E3]
stories: [S39]
operations: [getAIRun, listAIRuns, getWorkflowRun, listRecordDecisions]
tables: [agent_run, agent_turn, agent_action, ai_suggestion, audit_log]
packages: [internal/ai/runview, internal/workflow/visibility, internal/workflowruns, internal/audit/read, internal/authz]
invariants: [I1, I5]
tests: [TestLevelOf, TestVerify, TestTurnRead, TestAIRunInFull, TestAIRunCost, TestAIRunWithItsOutcomeHidden, TestAIRunOfAFailedRun, TestAIRunOfARetriedRun, TestAIRunWithAMaskOfARemovedField, TestAIRunStoppedAfterAnAction, TestAIRunNotFoundIsOneAnswer, TestAIRunsOfAWorkflowRun, TestAIRunChain, TestWorkflowRunNamesItsAIRuns, TestDecisionsOfWorkflowsAndAI, TestDecisionsOfAnAIRunStartedFromAnotherType, TestDecisionsOfARetriedRunsAIRun, TestAIRunsOutliveTheirWorkflowRun, TestAIRunsWithAFailedRead]
---

An **AI run** is one pass of an AI agent through one step of a workflow. This API shows a tenant administrator what happened in it. Built by [S39](../stories/s39.md) ([ADR-012-A3](../adr/adr-012-a3.md) P11, [ADR-012-E9](../adr/adr-012-e9.md); PR #1689).

**There is nothing to see yet.** No workflow can contain an AI step before S40, so a customer's list is always empty. There is no screen either (TICK-1872).

## Three levels

A run's outcome can tell what a hidden field holds: "rejected because the salary is too high". So how much a reader gets depends on what is hidden from them.

```mermaid
flowchart TD
  P{"Tenant administrator?"} -- no --> F["403"]
  P -- yes --> R{"Can they open the ticket, and see<br/>the workflow run and the AI step?"}
  R -- no --> N["Level 1: 404,<br/>as for an unknown id"]
  R -- yes --> T{"Is it a retried run, and is any choice<br/>in the workflow hidden from them?"}
  T -- "yes, or not recorded" --> N
  T -- no --> M{"Does a mask hide any field<br/>of the ticket's type from them?"}
  M -- yes --> O["Level 2: the step was reached,<br/>by which AI and when"]
  M -- no --> A["Level 3: everything"]
```

| Level | What they get | Proving test |
|---|---|---|
| 1, `Hidden` | One 404 for every reason, also for another tenant's run. In the list the run is missing, and nothing says so | `TestAIRunNotFoundIsOneAnswer`, `TestAIRunsOfAWorkflowRun` |
| 2, `OutcomeHidden` | `id`, `workflow_id`, `step_id`, `agent`, `created_at` and `outcome_hidden: true`. An accepted, a rejected and a waiting run look the same | `TestAIRunWithItsOutcomeHidden` |
| 3, `Full` | The table below | `TestAIRunInFull` |

- **The permission is `ai.runs.read`.** Only tenant administrators have it, auditors don't. It is checked first. It opens no ticket and lifts no mask.
- **A mask counts even if its field was removed** from the type (`TestAIRunWithAMaskOfARemovedField`).
- **Anything not recorded hides the run from everyone:** the workflow's version, what started the run, or whether it is a retry.
- **The answer doesn't change after 30 days,** when the workflow run's own row is deleted. The levels are decided from copies on `agent_run` (`TestAIRunsOutliveTheirWorkflowRun`).
- **A failed read is a 500** for the whole answer. No run is skipped because of it (`TestAIRunsWithAFailedRead`).

## Level 3

| Part | Fields | Good to know |
|---|---|---|
| How it ended | `status`, `closed_at`, `exit`, `applied` | `exit` is the path the workflow took. `applied` says whether an action ran; `null` means "not recorded", as for a stopped run (`TestAIRunStoppedAfterAnAction`) |
| How much it may do alone | `autonomy` | `suggest`, `apply` or `act`, as set when the run started |
| Model and cost | `model_version`, `model` or `installation_model`, `usage`, `cost_micros`, `currency` | An unknown cost is `null`, never 0 (`TestAIRunCost`). For one of the installation's models, only our name for it is shown |
| `turns[]` | `messages`, `reply`, tool calls with their arguments, tokens, time, cost; `finish` (why the model stopped), `failure` (why the run failed with this turn), `reported` (an outside agent reported the turn about itself) | After the customer's retention the texts are gone: `text_expired` is true, and `messages`, `reply`, `finish` and `failure` are `null` |
| `actions[]` | name, title, state, which rule or gate decided | `title` is `null` if the type no longer has the action |
| `suggestions[]` | state, when it expires, who decided and when | What was suggested is in the turn's tool call |
| The record's own check | `chain_head`, `chain_verified` | [The hash chain](../security/10-audit-chain.md#the-turns-of-an-ai-run-s39) |

**Nobody gets** the model server's own data (`provider_data`), which server answered (`model_source`), an action's `target` and key, a suggestion's stored content, or the engine's own counters. The reader names each part it shows, so a part added to the stored text later stays out (`TestTurnRead`, `TestAIRunInFull`). A word from a provider that isn't one of ours is shown as `other`.

## Where else an AI run shows

- **On the workflow run's page** (`GET /workflow-runs/{id}`), each step has `ai_run_id`. It is `null` for a step without an AI run and for a reader without `ai.runs.read`, such as an auditor (`TestWorkflowRunNamesItsAIRuns`).
- **In a ticket's `decisions`,** the list of actions that ran, entries are left out for some readers:

| Reader | What is missing |
|---|---|
| A mask hides any field of the ticket's type from them | Everything that a workflow or an AI did, and every erased entry |
| No mask on this type, but they don't see one of the ticket's AI runs in full, for example because of another type's mask | That run's entries, and every erased entry, since an erased one no longer says whose it was |
| Everyone else | Nothing |

The query leaves them out before the page limit, so no short page shows that something is missing (`TestDecisionsOfWorkflowsAndAI`, `TestDecisionsOfAnAIRunStartedFromAnotherType`). `decisions` doesn't need `ai.runs.read`.

## For code that needs the same rule

`runview.LevelOf` is the one place that decides the level, and its zero value hides. It asks `internal/workflow/visibility`, as the run's page and the board do. The suggestions API of S40 (TICK-1360) will use it too. Don't write a second rule.

## Operations

<!-- gen:operations ids=getAIRun,listAIRuns -->

Refusals: [API errors](api-errors.md#ai-run-answers-s39). Tables and rights: [AI tables](../database/ai.md#what-the-api-reads-s39). Full reference: [`docs/data/ai-run-view.md`](../../../data/ai-run-view.md).

## Known limits

- **A changed text alone goes unnoticed** (AR-TICK-1348-02).
- **Not timed at volume.** `agent_run` is never purged. Two indexes serve the reads.
- **Before S81 lets workflows run actions,** the filter on `decisions` needs one more rule: an entry of a workflow that was itself started behind a choice on another type's hidden field. Nothing writes such entries today. It is a condition of S81 (TICK-1570).

[Back to the system map](index.md)
