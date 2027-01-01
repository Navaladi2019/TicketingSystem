---
type: adr-amendment
id: ADR-012-A3
title: "Amendment A3 to ADR-012: a workflow waits at an AI step and leaves it once, and only people who may see every field learn by which path"
status: ACCEPTED
date: 2026-12-28
accepted: 2026-12-28 (Solution Architect verdict, TICK-1876, PR #1559)
issue: TICK-1876
rfc: "RFC-062 rev 2 (docs/adr/ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md; rev 0 in rfc/rev-0/)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D4, D10 and its scenario for the run view; RFC-030 D1, D5, D18, D21 (first agent only), D29 and §5.1; [[ADR-012-E5-deadlines-and-retry-spacing]] E5-1 (one cap); [[ADR-019-tenant-ontology]] D12 (AI entries in `decisions`); [[ADR-019-A3-actions-on-the-record-type]] A3-10; [[ADR-024-workflow-builder-and-run-view]] D8 and D9; [[ADR-024-A1-workflow-step-calls-an-app]] A1-10b; [[ADR-024-E1-stop-ends-agent-run]], table of the hourly check; PLAN-013 C4 and D-13-16"
evidence: "docs/adr/ADR-012/A3/spikes/README.md; docs/adr/ADR-012/A3/critique/"
deciders: "Solution Architect (author); Technical Architect (round 2 APPROVE, on condition of P16); Security & Multi-Tenancy Reviewer (round 2 APPROVE, with three corrections; PR review APPROVE, with R9; all in); Postgres & Data Modeling Specialist (round 2 APPROVE); CTO (rulings after both rounds)"
---

# ADR-012 amendment A3: one exit from an AI step

**Status: ACCEPTED, 2026-12-28,** by the Solution Architect, after the comprehension check. All three reviewers approved RFC-062 rev 2. Their conditions, the Security reviewer's texts on this record and the CTO's rulings are written in below.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead, which the CTO ruled is enough: [all hold](#invariants-adr-001).

**What changes:** a workflow (a series of automatic steps on a ticket) stays at an AI step (one in which an AI may propose a change) until the AI has finished and a person has decided on what it proposed. Then it leaves once, by one of four paths that the administrator has drawn. Only people who may see every field of the ticket can see which path it took.
**Why:** our accepted designs contradict each other. Some let the workflow move on as soon as the AI has made a proposal, others make it wait for a person. Nobody can build the step or draw its paths until one of them holds.
**What you'll see when it's done:** nothing yet, because the step isn't built. Once it is: you reject the AI's proposal, and the workflow follows the path you drew for "rejected". If nobody answers in time, it follows the path for "nobody decided".
**Codes used below:**
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows; **RFC-030** = [its detailed text](ADR-012/rfc/RFC-030-ai-in-workflows.md) (**RFC D*n***); **[E5](ADR-012-E5-deadlines-and-retry-spacing.md)** = its erratum on deadlines (**E5-1**: a wait ends at a stored moment); **[E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)** = its erratum on how the agent's run is started (**E4-3**: never under a closed run) and read (**E4-4**: the workflow learns the outcome from the database). **[ADR-019](ADR-019-tenant-ontology.md)** = named actions; **[ADR-019-A3](ADR-019-A3-actions-on-the-record-type.md)** = its amendment (**A3-7**: an action must pass two versions of its definition; **A3-10**: a person approves some AI actions). **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view: **D6** = its rule for saving (the **fence**), **D8** = who sees which steps, **D9** = Retry, **D13** = how a step type is registered; **RFC-050** = [its proposal](ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md), whose tables for D8 and Retry still apply. **[ADR-024-E1](ADR-024-E1-stop-ends-agent-run.md)** = how an agent's run ends, with the **hourly check**: a job that asks Temporal, our workflow engine, about rows that are still open and closes those whose work has ended. **[ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md)** = a repeated step keeps the path it saved first (**E3-*n***). **[ADR-024-A1](ADR-024-A1-workflow-step-calls-an-app.md)** = steps that call an app (`run_app`); **A1-10b** = the app must be allowed to know which path was taken. **RFC-062** = [the proposal for this amendment](ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md).
- **P*n*** = a decision here; **D8-a**, **D8-b** = the two rules it adds to ADR-024 D8; **R*n*** = a risk; **CI-*n*** = a test here. **S38** = the engine runs an AI step; **S39** = the API that shows what the AI did; **S40** = the first AI step customers can publish; **S41**, **S43** = customers' own agents; **S81** = `action` steps; **S88** = the board of all runs; **S89** = the run page. **TICK-*n***, **P24-*n***, **P19-*n*** = tasks. **[PLAN-013](../delivery/plan-adr-012.md)** = the plan for ADR-012 (**C4** = its contract for S39; **D-13-16** = its decision to refuse `on_needs_input`). **D-24-5** = [PLAN-024](../delivery/plan-adr-024.md)'s rule: where two stories meet, the second one joins them up, and until then S89 hides every step type it doesn't know.
- **Agent** = the AI program of a step; **`triage`** = the first one, which suggests category and priority. **Turn** = one call to the AI model. **Proposal** = one named action that the agent asks for. It runs at once if the step's settings allow it (`apply`); otherwise (`suggest`) it becomes a **suggestion**, stored in `ai_suggestion`, that waits for a person. **Criteria** = conditions that must hold before an action runs. **`approval_timeout`** = how long a suggestion may wait; **`expires_at`** = the stored moment when that ends. **ADK** = the library that runs the agent's turns; the **host** is our code around it.
- **Run** = one execution of a workflow for one ticket, one row in `workflow_ref`. **`agent_run`** = one row per agent run, with a workflow of its own whose **parent** is the run; **`agent_action`** = one row per proposal, numbered within the run by **`call_no`**. **Definition** = the workflow as drawn; **publish** makes it usable. **Path** = the edge by which a run leaves a step. **Walk** = one call of `NextStep`, the activity that saves the next step. **Continue-as-new** = a long run starting again with a short history. **Release N**, **N+1** = the release that teaches our workers a new step, and the one that lets customers publish it. **`nava_app`**, **`nava_worker`** = the database roles of the API and the workers. **Outbox** = the table from which signals are sent.
- **Reader** = the person asking the API. **Mask** = the fields that a reader may not see. **Level 1, 2, 3** = how much a reader may see of an AI run ([table](#who-sees-what-p11)). **Decider** = a person who may accept or reject a suggestion. **`Reads`** = the fields that a step type says its outcome depends on. **Chain of starters** = for a run that another workflow started, the version and step of every run above it. **`decisions`** = the API list of actions that ran on a ticket. **`applied`** = new: whether an action of an AI step ran.

## Decision

| # | Decision | Why |
|---|---|---|
| **P1 · waits, leaves once** | The run stays at the AI step until the agent's run has ended. `on_suggested` is removed. No published format or code on `main` contains it. | A run has one saved position. It can't be on a path and also wait for a decision |
| **P2 · four required paths** | `next`, `on_rejected`, `on_timeout`, `on_error`. Publish refuses a step that lacks one and names the field. Several may lead to the same step. The same for `suggest` and `apply`, because a step set to act can still end up asking. | A run that fails once its agent has been created can't be retried from that step, so a missing path would be a dead end |
| **P3 · one table decides** | [The table below](#which-path). | Two people building two answers |
| **P4 · a rejection goes back to the agent** | It gets "rejected" as the tool's result, and the action never runs. A rejection **never picks a path by itself**. | Keeps the accepted behaviour that the AI is told |
| **P5 · how often an agent may propose** | Each agent version states `max_proposals`, 1 to 10, default 1; `triage` has 1. Every stored proposal counts, also one that ran. **When the last allowed one has run or been rejected, the step ends without another turn.** The count comes from the session's events, never from a workflow variable. | A person asked again and again; a model outage turning "rejected" into `on_error` |
| **P6 · one proposal at a time** | Only the first proposal in a model's reply counts. Any other gets `one_at_a_time`, isn't stored and doesn't count. **The host must set `WithSequentialToolFanout`,** so that calls run in the order of the reply. At most one suggestion of a run is open; a partial unique index enforces it. **Customers' own agents (S41, S43) are different:** they hand over several actions together. None is dropped: they are checked in `call_no` order, each to its end before the next, so here too only one suggestion waits. | One suggestion expiring while another was just accepted |
| **P7 · a timeout or a failure ends the step at once** | No further turn. Actions that ran stay done. RFC D5's option "or counts as a rejection if the step says so" is dropped. | Two meanings of "nobody answered" |
| **P8 · 30 days for the whole step** | `expires_at` = the earlier of database time + `approval_timeout` and `agent_run.created_at` + 30 days. | Ten proposals waiting 30 days each |
| **P9 · the path is stored** | `agent_run.exit`, written once by whoever ends the agent's run, in that transaction. An agent's run that ends while its workflow is open **always** has a path. `NextStep` never works out a path from the suggestions. [Storage](#storing-the-path-p9-p15) | A repeat that finds other rows and takes another path |
| **P10 · late decisions are refused** | Accept and reject need the agent's run open, the suggestion `pending` and `expires_at > now()`. Otherwise 409 `suggestion_closed`: one code and one text for every reason, without the decision, its maker or the path. Nothing is written and no signal is sent. **Order of checks:** can't read the ticket: 404. Not a decider: 403. No longer open: 409. Only then, for accept, ADR-019-A3's `action_changed` and criteria. | Someone who thinks they approved something that never runs; a 409 telling a stranger that it was decided |
| **P11 · who sees the path** | The AI step is a choice that depends on **every** field of the record type. [Three levels](#who-sees-what-p11) replace RFC D29's rule. | The AI run API showing what the run page hides |
| **P12 · a closed list of tools** | An agent may have exactly `get_subject`, `list_categories` and the `propose_<action>` tools of its step. `get_subject` returns the **fields** of the step's own ticket: no comments, work notes or links. The model's context holds nothing else. Publish refuses any other tool and any declared relation: 422 `agent_tool_not_available`. If an agent may ever read work notes, level 3 must need the right to them too. | A path that depends on a ticket the reader can't open |
| **P13 · only `agent` can be published** | `ai_classify`, `ai_decide` and `ai_draft` stay refused until each has a design. | Paths for steps nobody has designed |
| **P14 · `on_needs_input`** | Refused at publish. **It doesn't fit P1:** a run that has left can't come back with the answer. S43's design must settle it first. | S43 building a path that can't return |
| **P15 · did an action run?** | `agent_run.applied_count` is written with `exit`. A `condition` step can test it: `{"type": "condition", "applied": "triage", "then": …, "else": …}` is true if at least one action of the step `triage` ran. Publish answers 422 if the name isn't an `agent` step of this definition. The condition depends on every field, like the AI step. Workers learn it in release N, publish accepts it in N+1. | A fallback after `on_error` repeating what the AI already did |
| **P16 · `applied` after a Retry** | The counts are copied at the Retry and never change. [Rule](#after-a-retry-p16) | A retried run that fails days later, because the run it came from has been deleted |

## Which path

Proposals come one after another (P6). Each one **ran** (by itself, or after a person accepted), was **rejected**, or ended the step. The first match wins, from right to left:

| Any that ran? | Any rejected? | Agent finished, or no proposals left | Last suggestion timed out | Something failed |
|---|---|---|---|---|
| No | No | `next` | `on_timeout` | `on_error` |
| No | Yes | **`on_rejected`** | `on_timeout` | `on_error` |
| Yes | No | `next` | `on_timeout` | `on_error` |
| Yes | Yes, in either order | **`next`** | `on_timeout` | `on_error` |

- **"Something failed":** the model, a tool or a check failed; a limit of the step's `budget` was reached (not `max_proposals`: that ends the step normally); an administrator has since changed or removed every action that the step may offer (A3-7); or an accepted action could no longer run.
- **One rejected and one ran is `next`,** because `on_rejected` means "the AI changed nothing, a person has to do it".
- **These end nothing:** a refused accept (403, 422, 409 `action_changed`), and a second proposal in one turn.
- **An administrator's stop takes no path:** `agent_run` is `cancelled`, `exit` and `applied_count` stay empty.
- **An action may have run before `on_timeout` or `on_error`,** with `triage` before `on_error` too: the action is saved, and the worker is lost before the agent's run is closed. `applied` is for that.

```mermaid
flowchart TD
  T["Turn: the model answers"] --> P{"Proposes an action?"}
  T -- "model or tool fails" --> E
  P -- "no, it is finished" --> X["End the agent's run,<br/>store the path"]
  P -- yes --> G{"Checks pass?"}
  G -- no --> E["on_error"]
  G -- "yes, may act by itself" --> R["Action runs"]
  G -- "yes, needs a person" --> W["Suggestion waits"]
  W -- accepted --> R
  W -- rejected --> J["Agent is told: rejected"]
  W -- "nobody in time" --> O["on_timeout"]
  R --> M{"Proposals left?"}
  J --> M
  M -- yes --> T
  M -- no --> X
```

## Storing the path (P9, P15)

```sql
-- agent_run (TICK-1348 creates the table; not built yet)
exit          text     NULL,
applied_count smallint NULL,
CONSTRAINT agent_run_exit CHECK (CASE status
  WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN ('next', 'on_rejected', 'on_timeout')
  WHEN 'failed'    THEN exit IS NOT NULL AND exit = 'on_error'
  ELSE exit IS NULL END),
CONSTRAINT agent_run_applied CHECK ((applied_count IS NULL) = (exit IS NULL)
  AND applied_count >= 0 AND (exit <> 'on_rejected' OR applied_count = 0))
-- the trigger on ended runs also refuses a change of exit, applied_count or closed_at

-- ai_suggestion: UNIQUE (tenant_id, run_id, call_no) is already in TICK-1348
INSERT … ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING   -- always name the columns
CREATE UNIQUE INDEX ai_suggestion_one_open
  ON ai_suggestion (tenant_id, run_id) WHERE status = 'pending';

GRANT UPDATE (status, decided_by, decided_at) ON ai_suggestion TO nava_app;
CREATE POLICY ai_suggestion_app_decide ON ai_suggestion FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND status = 'pending' AND expires_at > now())
  WITH CHECK (tenant_id = <tenant setting> AND status IN ('accepted', 'rejected')
    AND decided_by IS NOT NULL AND decided_at = now());
```

- **`applied_count` is empty for a stopped run,** never 0: an action may have run, and the stop doesn't count. **The API then answers `applied: null`, which means "not recorded", never `false`.** The list of actions in the same answer shows what ran.
- **Why the insert names its columns:** without them, PostgreSQL would also silently drop a second open suggestion, which must fail.
- **One lock order:** accept, reject, expiry and finish lock the agent's `workflow_ref`, then `agent_run`, check that it is open, and only then touch `ai_suggestion`. For a customer's own agent, which has no such `workflow_ref` row, it starts at `agent_run`.
- **The finish locks first and reads after,** in a **new statement**, at Read Committed. It refuses to end the run while a suggestion is open, or while an accepted action hasn't run, unless the run failed.
- **How the parent follows it:** the activity that reads the outcome (E4-4) returns two ids: the next step's, and the path's from the fixed table in `internal/workerguard/position.go`, to which `on_rejected` (TICK-1881) and `on_error` must be added. Workflow code gets ids only. Release N.

| Who ends the agent's run | Writes |
|---|---|
| Its own finish | The path from the table above |
| The parent, if the agent can't be started, or its workflow ended without closing its rows (E4-3, RFC D37 (6)) | `failed`, `on_error` |
| The hourly check, if neither did, and Temporal says **terminated or cancelled while the parent is open** | **`workflow_ref.outcome` `failed`; `agent_run` `failed`, `on_error`, alert.** Until now `stopped` and `cancelled`, so the run would have had no path |
| The same, with the parent closed | `stopped` and `cancelled`, as in ADR-024-E1 |
| The stop | `cancelled`, no path |

Wherever ADR-024-E1's table writes `failed`, it now writes `on_error` and the count too.

**Checked against ADR-024-E3:** a repeated end of the agent's run finds it closed and returns the stored path; a repeated walk returns the step it saved first; `applied_count` doesn't change once the run is closed. A decision and the end at the same moment are put in order by the row locks. A decision made in time counts, even if the timer fires before the workflow has seen it. All cases: [RFC-062 §4](ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md#checked-against-adr-024-e3). `NextStep` called at the AI step itself returns that step and evaluates nothing. S41 and S43, whose loop does call it there, store the path first and only then move on.

### After a Retry (P16)

- **At the Retry,** `ClaimRetryStart`, the function that creates the new run, copies under its record lock the `applied_count` of every AI step that the failed run has an answer for. The value comes from that run's own `agent_run` row, or from the copy that the failed run got at its own Retry. **The copy never changes afterwards.**
- **If an AI step that the failed run passed has neither,** Retry answers 409 `applied_unknown`, and nothing starts. *(If the page hides from the caller where the run failed, the code is `not_retryable` instead: [ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md).)*
- **`NextStep` answers a `condition` on `applied`** from the run's own `agent_run` for that step if there is one (a Retry that starts before the AI step runs the agent again), otherwise from the copy, otherwise "no": the run didn't pass that step.
- **Nothing looks along `retry_of`,** the reference to the failed run. Runs are deleted 30 days after they close and Retry has no time limit, so the reference can point at nothing.

This amendment states the rule only. It names no table or column for the copy; TICK-1348 decides that (CTO).

**Retry at an AI step** (ADR-024 D9). RFC-050 refuses Retry if the **failed** step is an AI step. Since ADR-024-E3, Retry can start at another step than the one that failed. **New test:** 409 `not_retryable` if the step where Retry **starts** (E3-5) has an `agent_run` for the failed run, in any status, `starting` and `failed` included. Without such a row no agent was ever created, and Retry may start there. No lock is needed, because no agent can be created under a closed run (E4-3). `nava_app` may read `agent_run`, under row security. As before, a refusal gives no reason if the failed step is hidden from the administrator.

## Who sees what (P11)

| Level | Reader | `GET /api/v1/ai/runs/{id}` |
|---|---|---|
| **1** | Can't open the ticket; or the workflow run is hidden from them; or the AI step comes after a choice hidden from them; or another tenant | **404,** as for an unknown id |
| **2** | Can see that the step was reached, but a mask hides something from them | 200 with `id`, `workflow_id`, `step_id`, agent and version, `created_at`, and `outcome_hidden: true`. **Nothing else** |
| **3** | **No mask hides anything from them** | Everything in C4, plus `exit` and `applied` (`true`, `false`, or `null` for a stopped run) |

- **Retried runs: [ADR-012-E9](ADR-012-E9-ai-run-of-a-retried-run.md) (ACCEPTED 2027-01-01).** The AI run of a retried run is level 1 for everyone from whom any choice in the definition is hidden.
- **"No mask hides anything"** is the reader's policy with the masks computed for hidden categories (`internal/authz/category.go`), not a comparison with the type's current fields. That would open an old AI text once a hidden field is removed from the type.
- **One function.** S39 calls ADR-024 D8's function (TICK-1677, P24-05). TICK-1357 therefore depends on TICK-1677.
- **The list** `GET /api/v1/ai/runs?workflow_id=` applies the same per run. Level 1 rows are missing, without a count.
- **`ai.runs.read`** is still needed first (403). It opens no ticket. Our operators get 404, where RFC D29 gave them metadata and hashes; they keep metrics and traces, which carry no text.
- **`GET /records/{entity}/{id}/decisions`** leaves out every entry that belongs to an AI run for readers below level 3, without a count. That includes an accepted action, whose source is the person who accepted.

**Changed by [ADR-012-E10](ADR-012-E10-hidden-ai-step-no-decider.md) (ACCEPTED 2027-01-01):** nobody from whom the AI step or its run is hidden is a decider, and they get 404.

**Who is a decider:** a person (`principals.kind = 'user'`) who can read the ticket, has the right to make every edit of the action's pinned version, and passes this test:

| Inputs of the action, in the pinned version | Who can be a decider |
|---|---|
| **Closed choices only:** every input is yes/no or has a fixed list of values | Everyone with the rights above. `triage` is here |
| **Anything else:** a text, number, date, reference to a person or team, list or object | Only those of them at level 3 |

- **Why:** the agent can read more than the person. Text on the ticket can make the model copy a hidden value into an open input.
- **One function** decides, for the list, `:accept` and `:reject`. It looks at the action's inputs, not at what the model sent, so publish uses it too, for the warning `suggestion_hidden_for_some`: "Some people who could run this action won't be able to decide on the AI's suggestion."

| `GET /api/v1/ai/suggestions?record_id=` | Who gets it |
|---|---|
| Waiting | Deciders |
| Its reason and its confidence | Of those, only level 3. A number can carry a hidden value too |
| Decided, expired, or its run has ended | Level 3 |
| Anyone else | Left out, without a count |

## The change to ADR-024 D8

It applies to every step type and doesn't need the AI step.

**A step is a hidden choice if its `Reads` names a field hidden from the reader, or can't be resolved, however many ways out it has.** For example, an `action` step without `on_rejected` whose criteria name a hidden field: if the workflow that it starts exists, the hidden criteria passed.

**One exception:** `update_record` without `on_rejected` declares nothing, although its write validates the whole record. That is accepted as R9. With `on_rejected` it still declares every field.

| # | Rule |
|---|---|
| **D8-a · a run started by a hidden choice** | A run is hidden from a reader if any step in its chain of starters is hidden from them, **or is itself a hidden choice.** Until now, only the first half held |
| **D8-b · at a hidden choice** | Leaving it must not show. **From the moment the step is reached,** the run page shows that step and "Further steps hidden", and the board counts the run under "hidden step". Neither changes when the run goes on. **This holds for every step that is a hidden choice. Its failure code is hidden too.** *Changed for failed and retried runs by [ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md) (ACCEPTED 2026-12-30)* |

- **"Every field of the record type"** is a value of its own in `Reads`, never a list made at publish: a field added later would be missing from it. It reads as "hidden if any mask hides anything from this reader". That is the AI step's `Reads`, and that of a `condition` on `applied`.
- **Not affected:** the agent's own child run. It is never listed as a run; the levels above govern it.

**Which story builds which part:**

| Part | Where | Why |
|---|---|---|
| The function with D8-a and D8-b, and the run page | S89, P24-05 | It needs only `Reads` and the stored chain of starters. Test it with inserted rows and a step type made for the test |
| D8-a with a real `action` step that starts another workflow | S81, P19-19 | That step, and the chain it writes, don't exist before |
| D8-b on the board | S88, P24-22 | The board is built there |
| Both rules with a real AI step | S39 and S40, CI-9 | The AI step doesn't exist before |

Until S81, S89 hides every step type it doesn't know (D-24-5), so this order opens no gap.

**ADR-024-A1, A1-10b gains:** an AI step on any path from the start counts as a branch that looks at every field, so it is hidden from the app if any field is. The same goes for a `condition` on `applied`. D8-a applies to the workflows that started this one.

## Tests

| Test | Where |
|---|---|
| **CI-1** Publish without each of the four paths: 422, the field is named. With `on_suggested` or `on_needs_input`: 422 | TICK-1354, TICK-1362 |
| **CI-2** Every row and column of [the table](#which-path), through the real interpreter. An action ran, then the agent dies: `on_error`, and a `condition` on `applied` is true. The same after Retry from a later step, and: **(a)** after the Retry, the failed run is purged: the condition still answers from the copy; **(b)** a chain of two Retries with the first run purged: the same; **(c)** a failed run whose `agent_run` row is missing: Retry answers 409 `applied_unknown` and starts nothing | TICK-1354 |
| **CI-3** `max_proposals` 1: after a reject, and after an accept, the model gets no further request. With 2: after a reject exactly one more, which contains "rejected", and the agent can propose again; also with a continue-as-new in between | TICK-1354 |
| **CI-4** One reply with two proposals: one stored, the other gets `one_at_a_time`. The history replays, also after a continue-as-new. **It must fail without `WithSequentialToolFanout`** | TICK-1354 |
| **CI-5** The answer of the activity that ends the run is lost, then repeated; the same for the walk that leaves: the same path both times | TICK-1354 |
| **CI-6** Accept and reject after each of the four paths, and after a stop: 409, no `outbox` row, `exit` unchanged. Accept against end, and against expiry, both orders, no deadlock. An accept that begins before `expires_at` and commits after it counts. The insert repeated after the accept: one row | TICK-1360 |
| **CI-7** The checks, keys and policy above, as `nava_worker` and `nava_app`. A closed run's `exit`, `applied_count` and `closed_at` can't change. `nava_app` can't set them, nor `timed_out`, nor decide without a name or for another tenant | TICK-1348 |
| **CI-8** `agent_run` is 29 days old, `approval_timeout` is 5 days: `expires_at` is one day away | TICK-1354 |
| **CI-9** Each level, and the list. Level 2: **for a rejected, an accepted and a waiting run, the answers of the AI run, `decisions`, the runs list and the run page differ only in ids and `created_at`;** the accepted action starts another workflow. A hidden field removed from the type while its mask remains: still level 2. **Level 3, a run stopped after an action ran: `applied` is `null`, not `false`, and the list of actions shows it** | TICK-1357 |
| **CI-10** The AI step after a hidden condition; a hidden trigger; a ticket that can't be opened; another tenant: the same 404 | TICK-1357 |
| **CI-11** Closed inputs: a decider at level 2 gets the suggestion without reason and confidence. **A text input into which the fake model copies a hidden value: that person's list is empty, `:accept` and `:reject` give 403, and the value is in no answer** | TICK-1360 |
| **CI-12** An agent version that lists `get_related`, any other tool or a relation: publish answers 422. `get_subject` returns no comment or work note | TICK-1361, TICK-1362 |
| **CI-13** The agent is ended by hand in Temporal while the workflow is open: `failed`, `on_error`, and the workflow goes on. With the workflow stopped: `cancelled`, no path | TICK-1677 or TICK-1354, whichever is second |
| **CI-14** Retry that would start at an AI step: allowed without an `agent_run`, 409 with one, also in `starting`. **And (c) of CI-2** | TICK-1844 |
| **CI-8 of ADR-024 gains:** A starts B from an `action` step whose criteria name a hidden field, **with and without `on_rejected`:** B is missing from the ticket's list, and `GET /workflow-runs/{B}` and `:stop` answer 404; the same one level further down. A starts B from a step whose `Reads` is empty: B is visible. D8-b: the page and the board's counts are the same while the run is at the step and after it left. If it failed there, no failure code is shown; only the run's state may differ (R8) | As in the table of stories |

**API scenarios** (no operation is added):

| Operation | Scenarios |
|---|---|
| `GET /ai/runs/{id}` and the list | 200 at levels 2 and 3; 401; 403 without `ai.runs.read`; one 404 for all of level 1 |
| `POST /ai/suggestions/{id}:accept`, `:reject` | 200 and one signal. 403 for each: no right to the edits, an app account, the agent, an open input below level 3. 409 `suggestion_closed` after any end, one body. After a refusal nothing is written. A replay with the same key writes once. Another tenant's: 404 |
| `GET /records/{entity}/{id}/decisions` | 200 with AI entries at level 3, without them and without a count below; 404 for an unreadable ticket and another tenant |
| `POST /workflow-runs/{id}:retry` | Gains 409 `applied_unknown`, and 409 `not_retryable` for an AI step where Retry would start. Nothing starts and nothing is written |
| Publishing a workflow | 422: a missing path, `on_suggested`, `on_needs_input`, a refused tool, `applied` with a wrong step. Nothing is written |

## For the task texts

The Technical Lead works from this list after acceptance. What changes in S38 to S40 is in [RFC-062 §13](ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md#13-what-the-amendment-changes-elsewhere), the conditions for the ADK host in [§14](ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md#14-conditions-for-tick-1354).

| Task | Add |
|---|---|
| **TICK-1357** | Build the `decisions` filter here. It must be in `main` before TICK-1360 writes the first AI entry. It leaves out an entry that has the source `AI` **or** an AI run's id, so that a missing id doesn't show it. Depends on TICK-1677 |
| **TICK-1360** | A workflow started by an accepted action has the AI step in its chain of starters, not only the agent's own run. An empty chain counts as "not recorded" and stays hidden |
| **TICK-1360** | A decider below level 3 gets only the suggestion's id, step, action, inputs, `created_at` and `expires_at`: a fixed list, so that a later field can't slip through |
| **TICK-1348** | Say when `agent_run` rows themselves are purged. **Not before the run's own `workflow_ref` row:** a missing row means "no agent was ever created" to the Retry test above, so an earlier purge would let Retry start the agent a second time (confirmed by the CTO). The copy of P16 starts from one nullable `jsonb` column on the new run's `workflow_ref` row (CTO). The Technical Lead may choose a table if the column fails in the build |
| **S81** (P19-19, TICK-1570) | An `action` step's `Reads` names the fields of its criteria, **also without `on_rejected`**. TICK-1881 says that a step whose way out doesn't depend on the record returns an empty list. Read literally, that would bring back the gap that the rule on ways out closes |
| **The task that builds `ClaimRetryStart`** (P24-21), or TICK-1354 if that comes second | Write the copy, and answer 409 `applied_unknown` |

## Invariants (ADR-001)

| Rule | Effect |
|---|---|
| I1, I2 tenant wall | Kept. No new role or source of the tenant. The new keys lead with `tenant_id`, and the new policy tests the tenant before and after the change |
| I3 least rights | `nava_app` gains three columns of a suggestion, on waiting ones only, and may read `agent_run` |
| I5 one authorization layer | One function for who sees a run, one for who decides |
| I6 deterministic path | Kept. Workflow code gets ids only |
| I7 nothing twice | Kept. A fallback can also ask whether the AI already acted |
| I8 AI within set limits | Kept; `max_proposals` limits it further |
| I4, I9 | Not touched |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | The workflow can't remind anyone while a suggestion waits. A short `approval_timeout` with a reminder on `on_timeout` helps only partly: the suggestion is closed by then | Solution Architect | The first customer who asks, or more than 20 % of suggestions timing out |
| **R2** | `applied` says that an action ran, not which one | Solution Architect | The first agent with `max_proposals` above 1 |
| **R3** | If the agent's run fails between an accept and the action, the person got 200 and nothing ran. The run records it, but a decider below level 3 isn't told | Technical Lead | It happens once |
| **R4** | A customer who hides one field from most staff has few people who can decide on open inputs, and administrators who see little of an AI run. Suggestions then time out. Publish warns | Security & Multi-Tenancy Reviewer | Customers report it |
| **R5** | A decider learns from the 409 that the suggestion no longer waits, and can guess "timed out" if that is at `expires_at` | Security & Multi-Tenancy Reviewer | A customer treats that as confidential |
| **R6** | The audit list shows administrators and auditors that an `action_run` entry exists, with its content withheld | Security & Multi-Tenancy Reviewer | A customer treats that as confidential |
| **R7** | A closed choice can still hint at a hidden value: "priority 1" because the salary is high | Security & Multi-Tenancy Reviewer | An action offers a list so long that it can spell out a value |
| **R8** | The ticket's history shows a visible field changed by the AI or the accepter. The run's own state, such as "Finished", can show that the step was left | Security & Multi-Tenancy Reviewer | As AR-TICK-1563-01 |
| **R9** | If a run goes on after an `update_record` step without `on_rejected`, the whole ticket passed validation. With a schema rule across fields, or a hidden state, that can hint at a hidden value | Security & Multi-Tenancy Reviewer | A customer has a schema rule on a hidden field and treats that hint as confidential, or the step may set values that aren't fixed in the workflow |

They are in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-1876-01 to -09.

## Rejected options

| Option | Why |
|---|---|
| Leave by `on_suggested` when the suggestion is stored, with or without also waiting | The run would be elsewhere when the person accepts; two branches at once don't fit one saved position |
| A rejection always ends the step | Contradicts ADR-012 D3 and S38. An agent with several proposals couldn't try another |
| The agent always gets another turn | A model call that decides nothing, and an outage would turn "rejected" into `on_error` |
| `on_rejected` as soon as anything was rejected; a fifth path for "some ran, some rejected" | The first would say "nothing changed" when something did. The second must be drawn in every workflow, and the first agent can't reach it |
| Show every suggestion to whoever has the right to the edits | An open input can carry a hidden value |
| Look along `retry_of` for `applied` (rev 2) | Fails days into a retried run, which then can't be retried either |
| Optional paths; several open suggestions; working the path out again when needed; counts and hashes without text in S39 | [RFC-062 §12](ADR-012/A3/rfc/RFC-062-when-a-workflow-leaves-an-ai-step.md#12-options-considered) |

**Evidence** ([spikes](ADR-012/A3/spikes/README.md)): the table and the storage rules were tested on PostgreSQL 16.10 with simplified tables and row security on: 120 sequences of proposals, none with a wrong path or count, and 10 overlaps of expiry and accept without a deadlock. The Postgres specialist repeated it. **ADK's behaviour was only read in its source** (`googleadk` v1.0.0, ADK v2.8.0); CI-3 and CI-4 prove it in TICK-1354, and a failure there changes how that task is built, not this design. **Not tested:** `applied` in a `condition`, the copy at Retry, D8-a and D8-b, and the changed row of the hourly check. The limit of 10 proposals is chosen, not measured.

**Dissent:** none.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. It settles contradictions in a feature that isn't built and moves no product axis. Parity: I1–I9 unchanged.
