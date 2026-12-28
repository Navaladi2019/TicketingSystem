---
type: rfc
id: RFC-062
title: "When a workflow leaves an AI step, by which path, and who may see it"
status: SUPERSEDED by rev 2 (this is rev 0, as reviewed in round 1)
date: 2026-12-28
issue: TICK-1876
becomes: ADR-012-A3
amends: "RFC-030 D1, D5, D18, D29, D21 (first agent only), §5.1; ADR-012 D4, D10 and its scenario for the run view; ADR-012-E5 E5-1 (one cap); ADR-019-A3 A3-10; PLAN-013 C4 and D-13-16"
author: Solution Architect
---

# RFC-062: when a workflow leaves an AI step, and by which path

> **Archived.** Rev 0, unchanged below. [Rev 2](../RFC-062-when-a-workflow-leaves-an-ai-step.md) replaces it.

**What changes:** a workflow stays at an AI step until the AI has finished and a person has decided on what it proposed. Then it leaves once, by one of four paths that the administrator has drawn. Only people who may see every field of the ticket can see which path it took.
**Why:** our accepted designs contradict each other. Some let the workflow move on as soon as the AI has made a proposal, others make it wait for a person. Nobody can build the step or draw its paths until one of them holds.
**What you'll see when it's done:** nothing yet, because the step isn't built. Once it is: you reject the AI's proposal, and the workflow follows the path you drew for "rejected". If nobody answers in time, it follows "nobody decided".
**Codes used below:**
- **ADR-012** = AI in workflows; **RFC-030** = its detailed text (**RFC D*n***); **E5** = its erratum on deadlines (**E5-1**: a wait ends at a stored moment). **ADR-019-A3** = named actions of a record type; **A3-10** = its rule that a person approves some AI actions. **ADR-024** = the workflow builder and run view: **D8** = who sees which steps, **D9** = Retry, **D13** = how a step type is registered. **ADR-024-E1** = how an agent's run ends; **ADR-024-E3** = a repeated step keeps the path it saved first (**E3-*n***); **ADR-024-A1** = steps that call an app.
- **P*n*** = a decision of this RFC. **S38** = the engine runs an AI step; **S39** = the API that shows what the AI did; **S40** = the first AI step customers can publish; **S41**, **S43** = customers' own agents. **TICK-*n*** = tasks. **CI-*n*** = tests here.
- **Agent** = the AI program of a step. **Turn** = one call to the AI model. **Proposal** = one named action the agent asks for. It runs at once if the step's settings allow it, otherwise it becomes a **suggestion**, stored in `ai_suggestion`, that waits for a person. **Rejected**, **timed out** = a person said no; nobody decided before `expires_at`.
- **Run** = one execution of a workflow for one ticket, one row in `workflow_ref`. **`agent_run`** = one row per agent run; **`agent_action`** = one row per proposal. **Path** = the edge by which a run leaves a step. **Walk** = one call of `NextStep`, the activity that saves the next step. **ADK** = the library that runs the agent's turns.
- **Reader** = the person asking the API. **Mask** = the fields a reader may not see.

> **Invariants source.** The project description is **empty**, so the check against its invariants is **incomplete**. I checked ADR-001's I1–I9 instead ([§9](#9-invariants)).

## 1. Summary

- **The run waits, and leaves once.** `on_suggested` goes; `on_rejected` comes. Four paths, all of them required.
- **Conflict 1, ADR-019-A3:** A3-10 changes. The gate stores a suggestion and the step waits; no path is taken then.
- **Conflict 2, what a rejection does:** both texts were right about different things. A rejection is told to the agent, and **never picks a path by itself**. If the agent may still propose something, it gets another turn. If not, the step ends there. The first `triage` agent may propose once, so for it a rejection ends the step at once.
- **The path is worked out once,** from stored rows, in the transaction that ends the agent's run. A decision that comes later is refused.
- **Readers from whom any field is hidden** see that the AI step was reached, and nothing about how it went.
- **Main trade-off:** while a suggestion waits, the workflow can't do anything else, such as send a reminder.
- **ADR-024 needs no change.** Two readings of it need the reviewers' agreement ([§6](#6-does-this-change-adr-024)).

## 2. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **P1 · waits, leaves once** | The run stays at the AI step until the agent's run has ended. `on_suggested` is removed from RFC-030 D1 and D18 and from A3-10. No published format or code on `main` contains it. | A run has one saved position. It can't be on a path and also wait for a decision. |
| **P2 · four required paths** | `next`, `on_rejected`, `on_timeout`, `on_error`. Publish refuses a step that lacks one and names the field, for example `/steps/3/on_rejected`. Several may lead to the same step. This holds for `suggest` and `apply` alike, because a step set to act by itself can still end up asking: low confidence, an action left out (A3-7), or an action that starts a workflow (A3-10). | A run that fails at an AI step can't be retried (ADR-024 D9), so a missing path would be a dead end. |
| **P3 · one table decides** | The path follows from [the table in §3](#3-every-mix-and-its-path). The first match wins: failed, timed out, something ran, something was rejected, nothing proposed. | Two people building two different answers |
| **P4 · a rejection goes back to the agent** | The agent gets "rejected" as the tool's result (RFC D5, S38 check 2). The action never runs. Whether another turn follows depends on P5. | Losing the accepted behaviour that the AI is told and carries on without the action |
| **P5 · how often an agent may propose** | Each agent version states `max_proposals` in its `spec`, 1 to 10, default 1. Every stored proposal counts, also one that ran. **When the last allowed one has run or been rejected, the step ends without another turn.** `triage` v1 has 1. | (a) A person asked again and again. (b) A turn whose only purpose is to say "done": if the model were down then, a rejected or completed action would end as `on_error`. |
| **P6 · one proposal at a time** | Within one turn, only the first proposal counts. Any further one gets the result `one_at_a_time`, is not stored and does not count. The next turn may propose again. At most one suggestion of a run is open; a partial unique index enforces it. For S41 and S43, whose agents hand over several actions together, the same holds: they are checked in `call_no` order, each to its end. | One suggestion expiring while another was just accepted. ADK would also call the model again while the second one still waits (§7). |
| **P7 · a timeout or a failure ends the step at once** | No further turn. Actions that ran stay done. RFC D5's option "or counts as a rejection if the step says so" is dropped: no field for it was ever defined. | Several waits adding up, and two meanings of "nobody answered" |
| **P8 · 30 days for the whole step** | `expires_at` = the earlier of database time + `approval_timeout` and `agent_run.created_at` + 30 days. It changes one line of E5-1. | Ten proposals waiting 30 days each. Old ADK versions are kept for 30 days only (ADR-012 D1a). |
| **P9 · the path is stored** | New column `agent_run.exit`, written once, in the transaction that ends the run ([§4](#4-storing-the-path)). The run then follows it. `NextStep` never works out a path from the suggestions. | A repeat that finds other rows and takes another path |
| **P10 · late decisions are refused** | Accepting and rejecting both need the agent's run open, the suggestion `pending`, and `expires_at > now()`. Otherwise: 409, the same answer as for a suggestion already decided. Nothing is written, no signal is sent, the path stays. | A person who thinks they approved something that never runs |
| **P11 · who sees the path** | The AI step is a choice that depends on **every** field of the record type. [Three levels in §5](#5-who-sees-what). It replaces RFC D29's rule. | The AI run API showing what the run page hides |
| **P12 · no linked records** | The tool `get_related` isn't offered in S40, and the model's context is the step's own ticket only. Publish refuses an agent whose version lists a tool that reads other tickets: 422 `agent_tool_not_available`. | A path that depends on a ticket the reader can't open. ADR-024 D8 has no rule for that, so read strictly the step would be hidden from everyone. |
| **P13 · only `agent` can be published** | `ai_classify`, `ai_decide` and `ai_draft` stay refused. No agent exists for them. `ai_decide` picks its own edges, so it needs a decision of its own. | Paths drawn for steps nobody has designed |
| **P14 · `on_needs_input`** | Refused at publish, as PLAN-013 D-13-16 says. **It doesn't fit P1:** a run that has left can't come back to give the agent the answer. S43's design must settle it first. My expectation: the step waits for the answer inside, and the path is never needed. | S43 building a path that can't return |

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

**Why one rejected and one ran is `next`:** `on_rejected` should mean "the AI changed nothing, a person has to do it". If something ran, that is false. An administrator who needs to know exactly puts a `condition` on the field after `next`, or lists one action in the step.

**What `on_timeout` and `on_error` don't say:** whether an earlier action ran. With `triage` it can't have: it has one proposal, and that one timed out or failed.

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
exit text NULL,
CONSTRAINT agent_run_exit CHECK (CASE status
  WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN ('next', 'on_rejected', 'on_timeout')
  WHEN 'failed'    THEN exit IS NOT NULL AND exit = 'on_error'
  ELSE exit IS NULL END)

CREATE UNIQUE INDEX ai_suggestion_one_open
  ON ai_suggestion (tenant_id, run_id) WHERE status = 'pending';
```

- **Who writes it:** whatever ends an agent's run (ADR-024-E1 names the places): its own finish, a start that failed, and the hourly check. The stop leaves it empty. `nava_app` gets **no** right on the column.
- **The finish locks first and reads after.** Lock `workflow_ref`, then `agent_run`; if the run is closed, return what is stored. In a **new statement**, read the rows and apply §3. It refuses to end the run while a suggestion is open, or while an accepted action hasn't run, unless the run failed.
- **How the parent follows it:** the activity that reads the outcome (E4-4) returns two ids: the next step's, looked up in the run's own definition version, and the path's, from the fixed table in `internal/workerguard/position.go`. That table gains `on_rejected` and `on_error`. Workflow code doesn't branch on what the AI said. This ships in release N.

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
| A person accepted in time, but the timer fires before the workflow has seen it | The accept counts. Expiring needs `pending`, finds nothing, and the action runs |

`NextStep` called at the AI step itself returns that step and evaluates nothing. ADR-024's fence relies on that, and S41 and S43, whose loop does call it there, must keep to it: they store the path first, and only then move on.

## 5. Who sees what

ADR-024 D8 hides a choice if it depends on a field hidden from the reader. The agent reads the whole ticket, and saving its action validates the whole ticket. So the AI step depends on every field of the type, as `update_record` with `on_rejected` already does.

| Level | Reader | `GET /api/v1/ai/runs/{id}` |
|---|---|---|
| **1** | Can't open the ticket; or the workflow run is hidden from them; or the AI step comes after a choice hidden from them; or another tenant | **404,** as for an unknown id |
| **2** | Can see that the step was reached, but any field of the type is hidden from them | 200 with `id`, `workflow_id`, `step_id`, agent and version, `created_at`, and `outcome_hidden: true`. **Nothing else** |
| **3** | Can read every field of the type | Everything, as planned in C4, plus `exit` |

- **What level 2 leaves out:** status, end time, path, turns, tool calls, actions, suggestions, approvals, confidence, usage, cost, hashes, `chain_head` and `chain_verified`. The number of turns, the cost or an end time is enough to guess the outcome: a rejection adds a turn.
- **The rule for text gets simpler and stricter.** Today it is "reader's fields ⊇ the agent's fields". Between that and "every field" lies a reader who can read all the agent read, but not a field that validation read. The text would show them the outcome. So there is one test: every field.
- **One function.** S39 calls the function of ADR-024 D8 (TICK-1677, P24-05) and doesn't write its own. Whichever merges second joins them up. Until then S39 answers 404 to anyone from whom any field is hidden.
- **The list** `GET /api/v1/ai/runs?workflow_id=` applies the same per run. Level 1 rows are missing, without a count.
- **Permission:** `ai.runs.read` is still needed first (403). It opens no ticket. Our operators have no tickets of their own to open, so they get 404, where RFC D29 gave them metadata and hashes. They keep metrics and traces, which carry no text. A support session that the customer approved (ADR-029) doesn't open this route, because it isn't marked for support.
- **On the run page:** the step shows as reached, then "Further steps hidden", as for an app's step (ADR-024-A1, A1-10a).
- **Steps after it:** a `run_app` step after an AI step treats it as a choice too. An app from which a field is hidden isn't called (A1-10b). TICK-1843 needs a sentence.

**Suggestions on the ticket** (`GET /api/v1/ai/suggestions?record_id=`, S40):

| Suggestion | Who gets it |
|---|---|
| Waiting | Only those who could accept it, as RFC-050 rule 11 says. That they learn there is one is intended |
| The AI's reason (`rationale`) | Of those, only level 3 readers. It is free text and can quote a hidden field |
| Decided, expired, or its run has ended | Level 3 readers |
| Anyone else | Left out, without a count |

**Still visible, and accepted:** a change made by the AI shows in the ticket's own history to whoever can read that field. That is the ticket's data, not the run's path.

## 6. Does this change ADR-024?

**No decision changes.** Two readings go into ADR-012-A3, with a pointer in ADR-024:

1. **ADR-024 D8's table has no row for an AI step.** Its last row, "anything that can't be resolved: always hidden", would hide everything after an AI step from everyone. ADR-024 D13 lets each step type register the fields its decision reads, and the AI step registers "all fields of the type".
2. **ADR-024 D9 refuses Retry for "an AI step", and E3-5 moved where Retry starts.** A walk can begin at a condition, save the AI step, and then fail. Retry would start at the AI step. **I read this as allowed:** the workflow never got the answer, so no agent was created. The refusal applies if an `agent_run` exists for that run and step. TICK-1844 needs a sentence and a test.

## 7. Evidence, and what isn't verified

| Claim | Status |
|---|---|
| §3's table is complete, and §4 stores one path | **Tested** on PostgreSQL 16.10 with simplified tables, without row security: 120 sequences of up to three proposals; a repeated end; late decisions; three pairs of transactions held open; 60 rounds of accept against expiry, with exactly one winner each time (`rfc062-output.txt`; scripts `rfc062-schema.sql`, `rfc062-cases.sh`) |
| ADK runs the tool calls of one turn at the same time by default; `WithSequentialToolFanout` runs them in the order of the reply | **Read** in `googleadk` v1.0.0, `context.go` |
| With two confirmations open and one answered, ADK calls the model again while the other waits | **Read** in ADK v2.8.0's own test, `TestParallelFunctionCallsWithPartialHITL`. I didn't run it |
| ADK can end after a confirmed tool without another model call (`SkipSummarization`) | **Read** in its test `TestConfirmedToolWithSkipSummarizationEndsTheTurn`. **Not verified for a rejection** |
| P5 and P6 on our host, with replay and continue-as-new | **Not verified.** CI-3 and CI-4 prove it in TICK-1354. If ADK can't end after a rejection, the host stops its own loop instead, because it holds the count |
| 10 as the upper limit for `max_proposals` | Chosen, not measured |

## 8. Tests

| Test | Catches | Where |
|---|---|---|
| **CI-1** Publish without each of the four paths: 422, the field is named. With `on_suggested` or `on_needs_input`: 422 | A dead end | TICK-1354, TICK-1362 |
| **CI-2** Every row and column of §3, through the real interpreter: the run goes to the right step | A wrong path | TICK-1354 |
| **CI-3** `max_proposals` 1: after a reject, and after an accept, the model gets no further request. With 2: after a reject the next request contains "rejected", and the agent can propose again | Conflict 2 coming back | TICK-1354 |
| **CI-4** One reply with two proposals: one stored, the other gets `one_at_a_time`. The history replays, also after a continue-as-new | Two open suggestions | TICK-1354 |
| **CI-5** The answer of the activity that ends the run is lost, then repeated; the same for the walk that leaves: the same path both times | E3 broken for AI steps | TICK-1354 |
| **CI-6** Accept and reject after each of the four paths, and after a stop: 409, no `outbox` row, `exit` unchanged. Accept against end, both orders | A late decision that counts | TICK-1360 |
| **CI-7** The table's check and index, as `nava_worker` and `nava_app`; `nava_app` can't set `exit` | A run closed without a path | TICK-1348 |
| **CI-8** `agent_run` is 29 days old, `approval_timeout` is 5 days: `expires_at` is one day away | A step of more than 30 days | TICK-1354 |
| **CI-9** Each level of §5, and the list. Level 2: **the bodies for a rejected, an accepted and a waiting run differ only in ids and `created_at`** | The outcome leaking | TICK-1357 |
| **CI-10** The AI step after a hidden condition; a hidden trigger; a ticket that can't be opened; another tenant: the same 404 | The run's existence showing a branch | TICK-1357 |
| **CI-11** A person who could accept but can't read one field gets the suggestion without the reason. One who couldn't accept gets an empty list | Hidden text in the reason | TICK-1360 |
| **CI-12** An agent version that lists `get_related`: publish answers 422; the tool isn't offered | A path that depends on another ticket | TICK-1361, TICK-1362 |

**API scenarios:** no operation is added. `GET /ai/runs/{id}`: 200 at levels 2 and 3, 401, 403 without `ai.runs.read`, and one 404 for all of level 1. `:accept` and `:reject`: 409 after any end, nothing written; a replay with the same key writes once; another tenant's is 404.

## 9. Invariants

| Rule (ADR-001) | Effect |
|---|---|
| I1, I2 tenant wall | Kept. No new table, role or source of the tenant. The two new constraints lead with `tenant_id` or concern one row |
| I5 one authorization layer | Strengthened: S39 uses ADR-024 D8's function instead of a rule of its own |
| I6 deterministic path | Kept. Workflow code gets ids only |
| I7 nothing twice | Kept (§4) |
| I8 AI within set limits | Kept: `max_proposals` limits it further |
| I3, I4, I9 | Not touched |

## 10. Risks and accepted residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | The workflow can't remind anyone while a suggestion waits. A short `approval_timeout` with a reminder on `on_timeout` helps only partly: the suggestion is closed by then | Solution Architect | The first customer who asks, or more than 20 % of suggestions timing out |
| **R2** | `on_timeout` and `on_error` don't say whether an earlier action ran, for agents with more than one proposal | Solution Architect | The first agent with `max_proposals` above 1 |
| **R3** | If the agent's run fails between an accept and the action, the person got 200 and nothing ran. The run records it, and S40 shows it only to those allowed to see it | Technical Lead | It happens once |
| **R4** | An administrator with one hidden field sees almost nothing of an AI run | Security & Multi-Tenancy Reviewer | Customers report it |

## 11. Options considered

| Option | Why it lost |
|---|---|
| Leave by `on_suggested` when the suggestion is stored | The run would be elsewhere when the person accepts. Nothing would then run the action or take a path for the decision |
| Leave by `on_suggested` and also wait, as two branches at once | A run has one saved position; the fence, Retry, the board and ADR-024 D8 are built on that |
| **A rejection always ends the step** | Contradicts ADR-012 D3 and S38. An agent with several proposals couldn't try another. For `triage` the result is the same as here |
| **The agent always gets another turn** (S38 as written) | Costs a model call that decides nothing, and a model outage would turn "rejected" into `on_error` |
| `on_rejected` as soon as anything was rejected | The path would say "nothing changed" when something did |
| A fifth path for "some ran, some rejected" | Every workflow would have to draw it, and the first agent can't reach it. It can be added later as an optional path |
| Optional paths; without one the run fails | Such a run can't be retried |
| Several suggestions open at once | Needs rules for each pair of accepted, running and expired. Nobody has asked for it |
| Work the path out again from the rows whenever it is needed | Every reader would need the same rule, and a late row could change the answer |
| S39 keeps counts and hashes, without text (today's C4) | The counts show the outcome |

## 12. What the amendment changes elsewhere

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
| **ADR-024** | A pointer at D8 and D9 (§6). No decision changes |
| **PLAN-013** C4, D-13-16 | The three levels; `on_needs_input` |
| **S38** check 2 | Adds: the path after accept is `next`, after reject `on_rejected`. "The next turn's tool result says rejected" holds for an agent with proposals left; add a run with `max_proposals` 1 |
| **S39** header, checks 1 and 2 | Check 1 adds `exit`. Check 2: no hashes, turns or status, only `outcome_hidden`. New check: a reader who can't open the ticket gets 404 |
| **S40** header, checks 2, 3, 4 | 2: the step leaves a suggestion and **waits**. 3: accept leads to `next`, reject to `on_rejected`. 4: at 0.9 the action runs and the run takes `next`; a `branch` step after it picks P1/P2 |
| **Tasks** | TICK-1354, 1357, 1360, 1361, 1362, 1364, and **TICK-1348** (column and index), which doesn't depend on this issue today. One sentence each in TICK-1843 and TICK-1844 |

## 13. Questions for the reviewers

| # | For | Question | My position |
|---|---|---|---|
| **Q1** | Technical Architect | Are the two readings in §6 right? | Yes |
| **Q2** | Technical Architect | Can the host end after a rejected proposal without another model call, replay-safe? | Yes; CI-3 proves it |
| **Q3** | Security | Is "every field of the type" the right test for level 3, and is level 2's list of fields safe? | Yes |
| **Q4** | Security | May the accepter see the action's inputs if the agent could read more than they can? An input can be free text | Yes: nobody should approve what they can't see. Only the reason is withheld |
| **Q5** | Security | May someone who couldn't accept a suggestion reject it? (Open on TICK-1333) | No. To reject it they must see it, and a rejection picks the path |
| **Q6** | Security | A rule for agents that read linked tickets | Later, before the first agent that needs it. Until then P12 |
| **Q7** | Security | A customer's own agent (S41) learns from being called that the run took this branch. Should ADR-024-A1's check of the path (A1-10b) apply to it, as to an app? | Yes, decided with S41. Our own agent stays inside the platform and is told nothing of the path |
