---
type: rfc
id: RFC-062
title: "When a workflow leaves an AI step, by which path, and who may see it"
status: APPROVED (rev 2, round 2), recorded as ADR-012-A3
date: 2026-12-28
issue: TICK-1876
becomes: ADR-012-A3
amends: "RFC-030 D1, D5, D18, D21 (first agent only), D29, §5.1; ADR-012 D4, D10 and its scenario for the run view; ADR-012-E5 E5-1 (one cap); ADR-019 D12 (who sees AI entries in `decisions`); ADR-019-A3 A3-10; ADR-024 D8 (§6) and D9 (§7); ADR-024-A1 A1-10b (§7); ADR-024-E1, table of the hourly check (§4); PLAN-013 C4 and D-13-16"
author: Solution Architect
---

# RFC-062: when a workflow leaves an AI step, and by which path

> **Archived.** This is the text that the reviewers approved in round 2, unchanged below. [ADR-012-A3](../../../ADR-012-A3-one-exit-from-an-ai-step.md) is the decision and wins where they differ. It differs in four places: what counts as a hidden choice and which story builds what (§6), `applied` after a Retry (§4), `applied: null` for a stopped run (§4, §5), and CI-2, CI-9 and CI-14 (§9). The files named `rfc062-…` are in [spikes](../spikes/README.md).

**What changes:** a workflow stays at an AI step until the AI has finished and a person has decided on what it proposed. Then it leaves once, by one of four paths that the administrator has drawn. Only people who may see every field of the ticket can see which path it took.
**Why:** our accepted designs contradict each other. Some let the workflow move on as soon as the AI has made a proposal, others make it wait for a person. Nobody can build the step or draw its paths until one of them holds.
**What you'll see when it's done:** nothing yet, because the step isn't built. Once it is: you reject the AI's proposal, and the workflow follows the path you drew for "rejected". If nobody answers in time, it follows "nobody decided".
**Codes used below:**
- **ADR-012** = AI in workflows; **RFC-030** = its detailed text (**RFC D*n***); **E5** = its erratum on deadlines (**E5-1**: a wait ends at a stored moment). **ADR-019-A3** = named actions of a record type; **A3-10** = its rule that a person approves some AI actions. **ADR-024** = the workflow builder and run view: **D8** = who sees which steps, **D9** = Retry, **D13** = how a step type is registered. **ADR-024-E1** = how an agent's run ends; **ADR-024-E3** = a repeated step keeps the path it saved first (**E3-*n***); **ADR-024-A1** = steps that call an app.
- **P*n*** = a decision of this RFC. **S38** = the engine runs an AI step; **S39** = the API that shows what the AI did; **S40** = the first AI step customers can publish; **S41**, **S43** = customers' own agents. **TICK-*n*** = tasks. **CI-*n*** = tests here.
- **Agent** = the AI program of a step. **Turn** = one call to the AI model. **Proposal** = one named action the agent asks for. It runs at once if the step's settings allow it, otherwise it becomes a **suggestion**, stored in `ai_suggestion`, that waits for a person. **Rejected**, **timed out** = a person said no; nobody decided before `expires_at`.
- **Run** = one execution of a workflow for one ticket, one row in `workflow_ref`. **`agent_run`** = one row per agent run; **`agent_action`** = one row per proposal. **Path** = the edge by which a run leaves a step. **Walk** = one call of `NextStep`, the activity that saves the next step. **ADK** = the library that runs the agent's turns.
- **Reader** = the person asking the API. **Mask** = the fields a reader may not see. **Level 1, 2, 3** = how much a reader may see of an AI run ([§5](#5-who-sees-what)). **Decider** = a person who may accept or reject a suggestion.
- **Chain of starters** = for a run that another workflow started, the version and step of every run above it. **`applied`** = new: whether an action of the AI step ran. **B*n***, **N*n*** = the reviewers' findings ([§15](#15-response-round-1)).

> **Invariants source.** The project description is **empty**, so the check against its invariants is **incomplete**. I checked ADR-001's I1–I9 instead ([§10](#10-invariants)).

## 1. Summary

- **The run waits, and leaves once.** `on_suggested` goes; `on_rejected` comes. Four paths, all of them required.
- **Conflict 1, ADR-019-A3:** A3-10 changes. The gate stores a suggestion and the step waits; no path is taken then.
- **Conflict 2, what a rejection does:** both texts were right about different things. A rejection is told to the agent, and **never picks a path by itself**. If the agent may still propose something, it gets another turn. If not, the step ends there. The first `triage` agent may propose once, so for it a rejection ends the step at once.
- **The path is worked out once,** from stored rows, in the transaction that ends the agent's run. A decision that comes later is refused.
- **Readers from whom any field is hidden** see that the AI step was reached, and nothing about how it went.
- **Main trade-off:** while a suggestion waits, the workflow can't do anything else, such as send a reminder.
- **The next step can ask whether the AI changed anything,** also after a failure: a `condition` can test `applied`.
- **ADR-024 D8 gains two rules,** for every step type: runs started by a hidden choice, and waiting at one. S89 builds them, before the AI stories ([§6](#6-the-change-to-adr-024-d8)).

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **P1 · waits, leaves once** | The run stays at the AI step until the agent's run has ended. `on_suggested` is removed from RFC-030 D1 and D18 and from A3-10. No published format or code on `main` contains it. | A run has one saved position. It can't be on a path and also wait for a decision. |
| **P2 · four required paths** | `next`, `on_rejected`, `on_timeout`, `on_error`. Publish refuses a step that lacks one and names the field, for example `/steps/3/on_rejected`. Several may lead to the same step. This holds for `suggest` and `apply` alike, because a step set to act by itself can still end up asking: low confidence, an action left out (A3-7), or an action that starts a workflow (A3-10). | A run that fails at an AI step can't be retried (ADR-024 D9), so a missing path would be a dead end. |
| **P3 · one table decides** | The path follows from [the table in §3](#3-every-mix-and-its-path). The first match wins: failed, timed out, something ran, something was rejected, nothing proposed. | Two people building two different answers |
| **P4 · a rejection goes back to the agent** | The agent gets "rejected" as the tool's result (RFC D5, S38 check 2). The action never runs. Whether another turn follows depends on P5. | Losing the accepted behaviour that the AI is told and carries on without the action |
| **P5 · how often an agent may propose** | Each agent version states `max_proposals` in its `spec`, 1 to 10, default 1. Every stored proposal counts, also one that ran. **When the last allowed one has run or been rejected, the step ends without another turn.** `triage` v1 has 1. The host gets the count from the session's events, never from a workflow variable: that would start at 0 again after a continue-as-new. | (a) A person asked again and again. (b) A turn whose only purpose is to say "done": if the model were down then, a rejected or completed action would end as `on_error`. |
| **P6 · one proposal at a time** | Within one turn, only the first proposal in the model's reply counts. **The host must set `WithSequentialToolFanout`,** so that tool calls run in that order. Any further one gets the result `one_at_a_time`, is not stored and does not count. The next turn may propose again. At most one suggestion of a run is open; a partial unique index enforces it. For S41 and S43, whose agents hand over several actions together, the same holds: they are checked in `call_no` order, each to its end. | One suggestion expiring while another was just accepted. ADK would also call the model again while the second one still waits (§8). |
| **P7 · a timeout or a failure ends the step at once** | No further turn. Actions that ran stay done. RFC D5's option "or counts as a rejection if the step says so" is dropped: no field for it was ever defined. | Several waits adding up, and two meanings of "nobody answered" |
| **P8 · 30 days for the whole step** | `expires_at` = the earlier of database time + `approval_timeout` and `agent_run.created_at` + 30 days. It changes one line of E5-1. | Ten proposals waiting 30 days each. Old ADK versions are kept for 30 days only (ADR-012 D1a). |
| **P9 · the path is stored** | New column `agent_run.exit`, written once by whoever ends the agent's run, in that transaction ([§4](#4-storing-the-path)). An agent's run that ends while its workflow is open **always** has a path. The run then follows it. `NextStep` never works out a path from the suggestions. | A repeat that finds other rows and takes another path |
| **P10 · late decisions are refused** | Accepting and rejecting both need the agent's run open, the suggestion `pending`, and `expires_at > now()`. Otherwise 409 `suggestion_closed`: one code and one text for decided, expired, failed and stopped, without the decision, its maker or the path. Nothing is written, no signal is sent. **Checks in this order:** can't read the ticket: 404. Isn't a decider (§5): 403. No longer open: 409. Only then, for accept, ADR-019-A3's `action_changed` and criteria. | A person who thinks they approved something that never runs. Someone without the right learning from a 409 that it was decided |
| **P11 · who sees the path** | The AI step is a choice that depends on **every** field of the record type. [Three levels in §5](#5-who-sees-what). It replaces RFC D29's rule. | The AI run API showing what the run page hides |
| **P12 · a closed list of tools** | An agent may have exactly `get_subject`, `list_categories` and the `propose_<action>` tools of its step. `get_subject` returns the **fields** of the step's own ticket: no comments, no work notes, no links. The model's context holds nothing else. Publish refuses any other tool and any declared relation: 422 `agent_tool_not_available`. If an agent may ever read work notes, level 3 must need the right to them too. | A path that depends on a ticket the reader can't open. ADR-024 D8 has no rule for that, so read strictly the step would be hidden from everyone. |
| **P13 · only `agent` can be published** | `ai_classify`, `ai_decide` and `ai_draft` stay refused. No agent exists for them. `ai_decide` picks its own edges, so it needs a decision of its own. | Paths drawn for steps nobody has designed |
| **P14 · `on_needs_input`** | Refused at publish, as PLAN-013 D-13-16 says. **It doesn't fit P1:** a run that has left can't come back to give the agent the answer. S43's design must settle it first. My expectation: the step waits for the answer inside, and the path is never needed. | S43 building a path that can't return |
| **P15 · did an action run?** | New column `agent_run.applied_count`, written with `exit`. A `condition` step can test it: `{"type": "condition", "applied": "triage", "then": …, "else": …}` is true if at least one action of the step `triage` ran. [Details in §4](#what-the-next-step-can-ask). | After `on_error`, a fallback that repeats what the AI already did, such as a second notification |

## 3. Every mix and its path

An agent's proposals come one after another (P6). Each one **ran** (by itself, or after a person accepted), was **rejected**, or ended the step. So the mix and the way the step ended give one path:

| Any that ran? | Any rejected? | Agent finished, or no proposals left | Last suggestion timed out | Something failed |
|---|---|---|---|---|
| No | No | `next` | `on_timeout` | `on_error` |
| No | Yes | **`on_rejected`** | `on_timeout` | `on_error` |
| Yes | No | `next` | `on_timeout` | `on_error` |
| Yes | Yes, in either order | **`next`** | `on_timeout` | `on_error` |

**"Something failed"** means: the model, a tool or a check failed; a limit was reached; no action was left to offer; or an accepted action could no longer run (ADR-019-A3, "Running", step 3).

**These don't end anything:**

| Event | What happens |
|---|---|
| Accept is refused: 403, 422, or 409 `action_changed` | The suggestion stays open. It is not a decision |
| A second proposal in one turn | `one_at_a_time`, not counted |
| An administrator stops the run | No path at all. `agent_run` is `cancelled`, `exit` stays empty (ADR-024-E1) |

**Why one rejected and one ran is `next`:** `on_rejected` should mean "the AI changed nothing, a person has to do it". If something ran, that is false.

**An action may have run before `on_timeout` or `on_error`.** Before `on_timeout` only if the agent may propose more than once. **Before `on_error` with `triage` too:** the action is saved, and the worker is lost before the agent's run is closed. That is what `applied` (P15) is for.

```mermaid
flowchart TD
  T["Turn: the model answers"] --> P{"Proposes an action?"}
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

## 4. Storing the path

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

- **`applied_count` is empty for a stopped run,** not 0 as the Technical Architect proposed: the stop runs as `nava_app`, which doesn't count, and a 0 could be false. Nobody reads it there.
- **Why the insert names its columns:** without them, PostgreSQL would also silently drop a second open suggestion, which must fail.
- **One lock order.** Accept, reject, expiry and finish all lock the agent's `workflow_ref`, then `agent_run`, check that it is open, and only then touch `ai_suggestion`. For an outside agent, which has no such row, it starts at `agent_run`.
- **The finish locks first and reads after,** in a **new statement**, at PostgreSQL's level Read Committed. Under Repeatable Read it would miss a decision that was saved while it waited. It refuses to end the run while a suggestion is open, or while an accepted action hasn't run, unless the run failed.
- **How the parent follows it:** the activity that reads the outcome (E4-4) returns two ids: the next step's, looked up in the run's own definition version, and the path's, from the fixed table in `internal/workerguard/position.go`. That table needs `on_rejected` (TICK-1881 adds it) and `on_error`. Workflow code doesn't branch on what the AI said. This ships in release N.

### Who ends an agent's run

| Who | Writes |
|---|---|
| Its own finish | The path from §3 |
| The parent, if the agent can't be started, or if its workflow ended without closing its rows (E4-3, RFC D37 (6)) | `failed`, `on_error` |
| The hourly check, if neither of them did | See below |
| The stop | `cancelled`, no path |

**The row "Terminated or cancelled" in ADR-024-E1's table changes.** Today it always writes `stopped` and `cancelled`, so a run whose agent alone was ended by hand in Temporal would have no path:

| Temporal says about the agent | The workflow (parent) is | `workflow_ref.outcome` | `agent_run` |
|---|---|---|---|
| Terminated or cancelled | **open** | **`failed`** | **`failed`, `on_error`, alert** |
| Terminated or cancelled | closed | `stopped`, as today | `cancelled`, as today |

Wherever E1's table writes `failed`, it now writes `on_error` and the count too. The check reads the parent's state without a lock. If an administrator stops the workflow at that moment, the path is stored but nobody follows it.

### What the next step can ask

- **Publish** refuses `applied` with the name of a step that isn't an `agent` step of this definition: 422.
- **`NextStep` reads `applied_count`** in its activity, so workflow code still gets ids only. If the run didn't pass that step, the answer is no.
- **After Retry,** the new run looks along `retry_of`, because the agent's run belongs to the failed one. **If a run in that chain is already purged, the new run fails with the code `applied_unknown`.** It never assumes "no".
- **Who sees it:** the condition is a choice that depends on every field, like the AI step itself.
- **Rollout:** workers learn it in release N. Publish accepts it in N+1, with the AI step.

### Checked against ADR-024-E3

| What is repeated | What happens |
|---|---|
| The walk that reaches the AI step | E3-1: it returns the saved step. The agent isn't started twice, because that is a later activity with its own key |
| Creating the agent's run | Insert-or-get on `run_key`: the same run. If it was stopped meanwhile: `nava.RunClosed`, as before |
| Ending the agent's run | It finds the run closed and returns the stored path, also if it would now choose another |
| Reading the outcome | The same stored path; a closed row doesn't change |
| The walk that leaves | E3-2 recognises it: it returns the step it saved first |
| **A decision arrives after the path was stored** | **409, nothing written, no signal (P10). The path doesn't change** |
| A decision and the end at the same moment | The row locks put them in order. Decision first: the end sees it. End first: the decision gets the 409 |
| A `condition` on `applied` | The number doesn't change once the run is closed, so a repeat gets the same answer |
| Storing a suggestion, after the person has decided | The key finds the first row. Nobody is asked twice |
| A person accepted in time, but the timer fires before the workflow has seen it | The accept counts. Expiring needs `pending`, finds nothing, and the action runs |

`NextStep` called at the AI step itself returns that step and evaluates nothing. ADR-024's fence relies on that, and S41 and S43, whose loop does call it there, must keep to it: they store the path first, and only then move on.

## 5. Who sees what

ADR-024 D8 hides a choice if it depends on a field hidden from the reader. The agent reads the whole ticket, and saving its action validates the whole ticket. So the AI step depends on every field of the type, as `update_record` with `on_rejected` already does.

| Level | Reader | `GET /api/v1/ai/runs/{id}` |
|---|---|---|
| **1** | Can't open the ticket; or the workflow run is hidden from them; or the AI step comes after a choice hidden from them; or another tenant | **404,** as for an unknown id |
| **2** | Can see that the step was reached, but a mask hides something from them | 200 with `id`, `workflow_id`, `step_id`, agent and version, `created_at`, and `outcome_hidden: true`. **Nothing else** |
| **3** | **No mask hides anything from them** | Everything, as planned in C4, plus `exit` and `applied` |

- **"No mask hides anything"** means the reader's policy with the masks computed for hidden categories (`internal/authz/category.go`). It isn't a comparison with the type's current fields: that would open an old AI text once a hidden field is removed from the type.
- **What level 2 leaves out:** status, end time, path, `applied`, turns, tool calls, actions, suggestions, approvals, confidence, usage, cost, hashes, `chain_head` and `chain_verified`. The number of turns, the cost or an end time is enough to guess the outcome: a rejection adds a turn.
- **The rule for text gets simpler and stricter.** Today it is "reader's fields ⊇ the agent's fields". Between that and "every field" lies a reader who can read all the agent read, but not a field that validation read. The text would show them the outcome. So there is one test, the one above.
- **One function.** S39 calls the function of ADR-024 D8 (TICK-1677, P24-05) and doesn't write its own. TICK-1357 therefore depends on TICK-1677.
- **The list** `GET /api/v1/ai/runs?workflow_id=` applies the same per run. Level 1 rows are missing, without a count.
- **Permission:** `ai.runs.read` is still needed first (403). It opens no ticket. Our operators have no tickets of their own to open, so they get 404, where RFC D29 gave them metadata and hashes. They keep metrics and traces, which carry no text. A support session that the customer approved (ADR-029) doesn't open this route, because it isn't marked for support.
- **On the run page and the board:** see [§6](#6-the-change-to-adr-024-d8).

### `decisions`

`GET /records/{entity}/{id}/decisions` shows an entry for each action that ran (ADR-019 D12). **It leaves out every entry that carries an AI run's id, for readers below level 3,** without a count. That includes an accepted action, whose source is the person who accepted. Changes to fields that the reader can see stay in the ticket's history.

### Who may decide on a suggestion

A **decider** is a person (`principals.kind = 'user'`) who can read the ticket, has the right to make every edit of the action's pinned version, and passes this test:

| Inputs of the action, in the pinned version | Who can be a decider |
|---|---|
| **Closed choices only:** every input is yes/no or has a fixed list of values | Everyone with the rights above. `triage` with category and priority is here |
| **Anything else:** a text, number, date, reference to a person or team, list or object | Only those of them at level 3 |

- **Why:** the agent can read more than the person. Text on the ticket can make the model copy a hidden value into an open input, and the person would read it there.
- **One function** decides, for the list, for `:accept` and for `:reject`: 403 otherwise. It looks at the action's inputs, not at what the model sent, so publishing can use it too: it warns `suggestion_hidden_for_some`, "Some people who could run this action won't be able to decide on the AI's suggestion."
- **It doesn't include** the action's criteria or `action_changed`. ADR-019-A3 lets a person reject after those refusals.
- **The ready-made actions** `assign_to_team` and `assign_to_person` have references as inputs, so only level 3 decides on them.

| `GET /api/v1/ai/suggestions?record_id=` | Who gets it |
|---|---|
| Waiting | Deciders. That they learn there is one is intended (RFC-050 rule 11) |
| Its reason (`rationale`) and its confidence | Of those, only level 3. The reason is free text, and a number can carry a hidden value too |
| Decided, expired, or its run has ended | Level 3 |
| Anyone else | Left out, without a count |

## 6. The change to ADR-024 D8

**For S89 (TICK-1677, P24-05). It applies to every step type and doesn't need the AI step.**

| # | Rule |
|---|---|
| **D8-a · a run started by a hidden choice** | A run is hidden from a reader if any step in its chain of starters is hidden from them, **or is itself a choice hidden from them.** Until now, only the first half held |
| **D8-b · waiting at a hidden choice** | If a run can wait at a step that is a choice hidden from the reader, leaving it must not show. **From the moment the step is reached,** the run page shows that step and "Further steps hidden", and the board counts the run under "hidden step". Neither changes when the run goes on |

- **Why D8-a:** the step that hides what comes after it is itself visible. If workflow B exists only because an action of that step ran, seeing B shows the outcome.
- **Which steps are such a choice:** any step with more than one way out whose `Reads` (TICK-1881) names a field hidden from the reader. For example an `action` step whose pinned criteria name a hidden field, `rules`, `update_record` with `on_rejected`, and the AI step. A type that the function doesn't know counts as hidden. A step with one way out isn't a choice: a run it started stays visible.
- **"Every field of the record type"** is a value of its own in `Reads`, never a list made at publish: a field added later would be missing from the list. The function reads it as "hidden if any mask hides anything from this reader".
- **D8-b concerns** the AI step and `run_app` today.
- **Not affected:** the agent's own child run (RFC-050, rule 3). It is never listed as a run; §5 governs it.
- **Cost:** an administrator with a hidden field finds fewer runs, and can't stop those (AR-TICK-1563-06 already accepts that).
- **Tests, in CI-8 of ADR-024:** A starts B from an `action` step whose criteria name a hidden field: B is missing from the ticket's list, and `GET /workflow-runs/{B}` and `:stop` answer 404; the same one level further down. A starts B from a step with one way out: B is visible. For D8-b: the page and the board's counts are identical while the run waits and after it left.

## 7. Other changes to accepted workflow texts

1. **The AI step's `Reads` is "every field of the record type"** (ADR-024 D13). RFC-050's table for D8 gets that row; without it, "can't be resolved" would hide everything after an AI step from everyone.
2. **ADR-024 D9, Retry.** RFC-050 refuses it if the **failed** step is an AI step. Since ADR-024-E3, Retry can start at another step than the one that failed. **New test:** refuse with 409 `not_retryable` if the step where Retry **starts** (E3-5) has an `agent_run` for the failed run, in any status, `starting` and `failed` included. Without such a row no agent was ever created, and Retry may start there. No lock is needed: once the failed run is closed, no agent can be created under it (E4-3). `nava_app` needs to read `agent_run`, under row security.
3. **ADR-024-A1, A1-10b** checks only a branch before an app is called. **It gains: an AI step on any path from the start counts too,** as hidden if any field is hidden from the app. The same goes for a `condition` on `applied`. D8-a applies to the workflows that started this one.

## 8. Evidence, and what isn't verified

| Claim | Status |
|---|---|
| §3's table is complete; §4's rules hold | **Tested again for rev 2** on PostgreSQL 16.10, simplified tables, row security on: 120 sequences with path and count; a repeated insert after an accept; changes to a closed run; the rights of `nava_app`; expiry against accept, 10 overlaps without a deadlock; an accept that begins before `expires_at` and commits after it; an action being saved while the run is closed as failed, which is counted (`rfc062-rev2-output.txt`). The Postgres specialist's tests cover plans and index sizes |
| `applied` in a `condition`, also after Retry; D8-a and D8-b; the changed row of the hourly check | **Not tested.** Read from the designs |
| ADK runs the tool calls of one turn at the same time by default; `WithSequentialToolFanout` runs them in the order of the reply | **Read** in `googleadk` v1.0.0, `context.go` |
| With two confirmations open and one answered, ADK calls the model again while the other waits | **Read** in ADK v2.8.0's own test, `TestParallelFunctionCallsWithPartialHITL`. I didn't run it |
| ADK can end after a confirmed tool without another model call (`SkipSummarization`) | **Read** in its test `TestConfirmedToolWithSkipSummarizationEndsTheTurn`. For a rejection the host uses the same shape: a normal result, not ADK's error (§14) |
| P5 and P6 on our host, with replay and continue-as-new | **Not verified.** CI-3 and CI-4 prove it in TICK-1354. A failure there changes how that task is built, not this design |
| 10 as the upper limit for `max_proposals` | Chosen, not measured |

## 9. Tests

| Test | Catches | Where |
|---|---|---|
| **CI-1** Publish without each of the four paths: 422, the field is named. With `on_suggested` or `on_needs_input`: 422 | A dead end | TICK-1354, TICK-1362 |
| **CI-2** Every row and column of §3, through the real interpreter: the run goes to the right step. **An action ran, then the agent dies: `on_error`, and a `condition` on `applied` is true.** The same after Retry from a later step; with the failed run purged: `applied_unknown` | A wrong path | TICK-1354 |
| **CI-3** `max_proposals` 1: after a reject, and after an accept, the model gets no further request. With 2: after a reject exactly one more request, which contains "rejected", and the agent can propose again; also if a continue-as-new lies in between | Conflict 2 coming back | TICK-1354 |
| **CI-4** One reply with two proposals: one stored, the other gets `one_at_a_time`. The history replays, also after a continue-as-new. **It must fail without `WithSequentialToolFanout`** | Two open suggestions | TICK-1354 |
| **CI-5** The answer of the activity that ends the run is lost, then repeated; the same for the walk that leaves: the same path both times | E3 broken for AI steps | TICK-1354 |
| **CI-6** Accept and reject after each of the four paths, and after a stop: 409, no `outbox` row, `exit` unchanged. Accept against end, and against expiry, both orders, no deadlock. An accept that begins before `expires_at` and commits after it counts. The insert repeated after the accept: one row | A late decision that counts | TICK-1360 |
| **CI-7** The checks, keys and policy of §4, as `nava_worker` and `nava_app`. A closed run's `exit`, `applied_count` and `closed_at` can't change. `nava_app` can't set them, nor `timed_out`, nor decide without a name or for another tenant | A run closed without a path | TICK-1348 |
| **CI-8** `agent_run` is 29 days old, `approval_timeout` is 5 days: `expires_at` is one day away | A step of more than 30 days | TICK-1354 |
| **CI-9** Each level of §5, and the list. Level 2: **for a rejected, an accepted and a waiting run, the answers of the AI run, `decisions`, the runs list and the run page differ only in ids and `created_at`;** the accepted action starts another workflow. A hidden field removed from the type while its mask remains: still level 2 | The outcome leaking | TICK-1357 |
| **CI-10** The AI step after a hidden condition; a hidden trigger; a ticket that can't be opened; another tenant: the same 404 | The run's existence showing a branch | TICK-1357 |
| **CI-11** Closed inputs: a decider at level 2 gets the suggestion without reason and confidence. **A text input into which the fake model copies a hidden value: that person's list is empty, `:accept` and `:reject` give 403, and the value is in no answer** | A hidden value reaching the person who decides | TICK-1360 |
| **CI-12** An agent version that lists `get_related`, any other tool or a relation: publish answers 422. `get_subject` returns no comment or work note | A path that depends on another ticket | TICK-1361, TICK-1362 |
| **CI-13** The agent is ended by hand in Temporal while the workflow is open: `failed`, `on_error`, and the workflow goes on. With the workflow stopped: `cancelled`, no path | A run without a path | TICK-1677 or TICK-1354, whichever is second |
| **CI-14** Retry that would start at an AI step: allowed without an `agent_run`, 409 with one, also in `starting` | An agent started twice | TICK-1844 |

**API scenarios** (no operation is added):

| Operation | Scenarios |
|---|---|
| `GET /ai/runs/{id}` and the list | 200 at levels 2 and 3; 401; 403 without `ai.runs.read`; one 404 for all of level 1 |
| `:accept`, `:reject` | 200 and one signal. 403 for each: no right to the edits, an app account, the agent, an open input below level 3. 409 `suggestion_closed` after any end, one body. After a refusal nothing is written. A replay with the same key writes once. Another tenant's: 404 |
| `GET /records/{entity}/{id}/decisions` | 200 with AI entries at level 3, without them and without a count below; 404 for an unreadable ticket and another tenant |
| Publishing a workflow | 422: a missing path, `on_suggested`, `on_needs_input`, a refused tool, `applied` with a wrong step. Nothing is written |

## 10. Invariants

| Rule (ADR-001) | Effect |
|---|---|
| I1, I2 tenant wall | Kept. No new table, role or source of the tenant. The new keys lead with `tenant_id`, and the new policy tests the tenant before and after the change |
| I5 one authorization layer | Strengthened: S39 uses ADR-024 D8's function, and one function names the deciders |
| I6 deterministic path | Kept. Workflow code gets ids only |
| I7 nothing twice | Kept (§4) |
| I8 AI within set limits | Kept: `max_proposals` limits it further |
| I3 least rights | `nava_app` gains the three columns of a suggestion, on waiting ones only, and may read `agent_run` |
| I4, I9 | Not touched |

## 11. Risks and accepted residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | The workflow can't remind anyone while a suggestion waits. A short `approval_timeout` with a reminder on `on_timeout` helps only partly: the suggestion is closed by then | Solution Architect | The first customer who asks, or more than 20 % of suggestions timing out |
| **R2** | `applied` says that an action ran, not which one | Solution Architect | The first agent with `max_proposals` above 1 |
| **R3** | If the agent's run fails between an accept and the action, the person got 200 and nothing ran. The run records it, but a decider below level 3 isn't told | Technical Lead | It happens once |
| **R4** | A customer who hides one field from most staff has few people who can decide on open inputs, and administrators who see little of an AI run. Suggestions then time out. Publishing warns | Security & Multi-Tenancy Reviewer | Customers report it |
| **R5** | A decider learns from the 409 that the suggestion no longer waits, and can guess "timed out" if that is at `expires_at` | Security & Multi-Tenancy Reviewer | A customer treats that as confidential |
| **R6** | The audit list shows administrators and auditors that an `action_run` entry exists, with its content withheld | Security & Multi-Tenancy Reviewer | As R5 |
| **R7** | A closed choice can still hint at a hidden value: "priority 1" because the salary is high | Security & Multi-Tenancy Reviewer | An action offers a list so long that it can spell out a value |
| **R8** | The ticket's history shows a visible field changed by the AI or the accepter. The run's own state, such as "Finished", can show that the step was left | Security & Multi-Tenancy Reviewer | As AR-TICK-1563-01 |

Those that stand go into the accepted-risks register with the amendment.

## 12. Options considered

| Option | Why it lost |
|---|---|
| Leave by `on_suggested` when the suggestion is stored | The run would be elsewhere when the person accepts. Nothing would then run the action or take a path for the decision |
| Leave by `on_suggested` and also wait, as two branches at once | A run has one saved position; the fence, Retry, the board and ADR-024 D8 are built on that |
| **A rejection always ends the step** | Contradicts ADR-012 D3 and S38. An agent with several proposals couldn't try another. For `triage` the result is the same as here |
| **The agent always gets another turn** (S38 as written) | Costs a model call that decides nothing, and a model outage would turn "rejected" into `on_error` |
| `on_rejected` as soon as anything was rejected | The path would say "nothing changed" when something did |
| A fifth path for "some ran, some rejected" | Every workflow would have to draw it, and the first agent can't reach it. It can be added later as an optional path |
| Say in the builder that an action may have run before `on_error`, instead of `applied` | An administrator can't act on that: an action such as a notification leaves no field to test (CTO ruling) |
| Show every suggestion to whoever has the right to the edits, and withhold only the reason (rev 0) | An open input can carry the same hidden text |
| The parent treats a closed run without a path as `on_error` | Two places would decide the path. The stored one stays the only one (CTO ruling) |
| Optional paths; without one the run fails | Such a run can't be retried |
| Several suggestions open at once | Needs rules for each pair of accepted, running and expired. Nobody has asked for it |
| Work the path out again from the rows whenever it is needed | Every reader would need the same rule, and a late row could change the answer |
| S39 keeps counts and hashes, without text (today's C4) | The counts show the outcome |

## 13. What the amendment changes elsewhere

| Text | Change |
|---|---|
| **RFC-030** D1 | Paths: `next`, `on_rejected`, `on_timeout`, `on_error`; `on_needs_input` open until S43 |
| D5 | "or counts as a rejection if the step says so" goes; P5 to P8 here are added |
| D18 | "→ `ai_suggestion` and `on_suggested`" becomes "→ `ai_suggestion`, and the step waits" |
| D21 | The first agent reads its own ticket only |
| D29 | §5 replaces "full text … everyone else, operators included, sees metadata and hashes" |
| §5.1, diagram | After the rejection it ends in `on_rejected`, not `next` |
| **ADR-012** D4, D10, scenario for the run view | `on_needs_input` open; the three levels |
| **ADR-012-E5** E5-1 | The 30-day cap (P8) |
| **ADR-019-A3** A3-10 and its list of codes | "stores a suggestion and takes `on_suggested`" becomes "stores a suggestion, and the step waits for a person", with a note at the top |
| **ADR-019** D12 | `decisions` leaves out AI entries below level 3 |
| **ADR-024** D8 | §6, for every step type. **S89, before the AI stories** |
| **ADR-024** D9 (RFC-050, table for Retry) | The test on the step where Retry starts (§7) |
| **ADR-024-A1** A1-10b | An AI step before an app counts as a choice (§7) |
| **ADR-024-E1**, table of the hourly check | "Terminated or cancelled" splits by the parent's state; `failed` also writes `on_error` and the count (§4) |
| **PLAN-013** C4, D-13-16 | The three levels; `on_needs_input` |
| **S38** check 2 | Adds: the path after accept is `next`, after reject `on_rejected`. "The next turn's tool result says rejected" holds for an agent with proposals left; add a run with `max_proposals` 1 |
| **S39** header, checks 1 and 2 | Check 1 adds `exit` and `applied`. Check 2: no hashes, turns or status, only `outcome_hidden`. New check: a reader who can't open the ticket gets 404 |
| **S40** header, checks 2, 3, 4 | 2: the step leaves a suggestion and **waits**. 3: accept leads to `next`, reject to `on_rejected`. 4: at 0.9 the action runs and the run takes `next`; a `branch` step after it picks P1/P2. New check: an action with a text input isn't shown to the manager who can't read `customer_ssn` |
| **Tasks** | TICK-1354, 1357 (now depends on TICK-1677), 1360, 1361 ("declared relations" goes), 1362, 1364. **TICK-1348:** both columns, their checks, the trigger, the open-only index, the policy. **TICK-1677:** §6 and the hourly check. One sentence each in TICK-1843 and TICK-1844. **S41:** before a customer's own agent is called, A1-10b's check runs for it as for an app |

## 14. Conditions for TICK-1354

From the Technical Architect. No ADK experiment is needed before acceptance.

- **How a rejection returns:** the tool's wrapper returns a normal result, `{"status": "rejected"}`, and no error. If no proposals are left, it also sets `SkipSummarization`, as after an action that ran. With proposals left it doesn't, so the next turn sees "rejected". ADK's `ErrConfirmationRejected` isn't used.
- **Second safeguard:** once ADK returns and nothing waits, the host ends the run itself.
- **The count** is the number of proposal calls in the session's events whose result isn't `one_at_a_time`. Shortening the session (compaction) stays off, because it could drop them.
- **CI-3 is written first, and red.** It counts the scheduled model activities in Temporal's history.
- **The histories of CI-3 and CI-4 are replayed** with `worker.NewWorkflowReplayer`, one of them with a continue-as-new while a suggestion is open.
- **CI-3 joins the checks for a new ADK version.**
- **Pass:** no model call after the last allowed proposal, and an identical replay. **Fail:** the host stops its own loop, or uses `loophost`. Neither needs a new revision here.

## 15. Response, round 1

I have no evidence against any of the CTO's four rulings. All are followed.

| Finding | What I did | Section |
|---|---|---|
| **Security B1** open inputs | **Accepted.** Deciders defined; open inputs need level 3; one function for list, `:accept`, `:reject`; warning at publish. Extended to the confidence, because it is a number | §5, CI-11 |
| **Security B2** other routes | **Accepted.** `decisions` leaves out AI entries, accepted ones included. New rule D8-a for every step type | §5, §6, CI-9 |
| **Postgres B1** one row per proposal | **Accepted.** The key of TICK-1348 is used, and the insert names its columns. My first test had hidden the gap | §4, CI-6 |
| **Postgres B2** `cancelled` with an open workflow | **Accepted, as ruled:** the hourly check writes `failed` and `on_error`. The changed row of ADR-024-E1 is named | §4, CI-13 |
| **Technical Architect 1** reading of D13 | **Accepted,** with the ruling's definition instead of "current schema" | §5, §6, §7 |
| **Technical Architect 2** Retry | **Accepted.** The step where Retry starts, any status, the right to read | §7, CI-14 |
| **Technical Architect 3** rejection and count | **Accepted** | P5, §14, CI-3 |
| **Technical Architect 4** false claim about `triage` | **Accepted and corrected.** `applied_count` stored, `applied` can be tested. Two differences: empty instead of 0 for a stopped run, and it follows a Retry, which would otherwise answer "no" wrongly | P15, §3, §4, R2, CI-2 |
| **Technical Architect 5** order of tool calls | **Accepted** | P6, CI-4 |
| Postgres N1 locks | Taken in | §4 |
| Postgres N2 closed rows don't change | Taken in, `applied_count` too | §4, CI-7 |
| Postgres N3 the API's rights | Taken in, with Security's two additions | §4, CI-7 |
| Security N1 "every field" | Taken in | §5 |
| Security N2 closed list of tools | Taken in | P12, CI-12 |
| Security N3 "could accept" | Taken in | §5 |
| Security N4 ADR-024-A1 | Taken in | §7, §13 |
| Security N5 leaving can be seen | Taken in as D8-b, for `run_app` too. **It is a second change to ADR-024 D8, beyond ruling 4.** Without it, the run page would show at level 2 when the step was left | §6 |
| Security N6 interim rule | Dropped; TICK-1357 depends on TICK-1677 | §5 |
| Security, order and text of the 409; two residuals | Taken in | P10, R5, R6 |
| Security Q6, Q7 | Later; with S41 | P12, §13 |

**Left out:** nothing.
