---
type: adr-erratum
id: ADR-012-E8
title: "Erratum E8 to ADR-012: whether AI is on, and its region, are checked before every model call, not once per run"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-2004, PR #1678)
issue: TICK-2004
rfc: docs/adr/ADR-012/E8/rfc/RFC-069-ai-off-stops-running-agents.md
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D7 (last sentence) and RFC-030 D17; D-13-21 in docs/delivery/plan-adr-012.md"
evidence: "docs/adr/ADR-012/E8/spikes/request-cancelled/README.md; docs/adr/ADR-012/E8/critique/"
deciders: "Solution Architect (author); Technical Architect (APPROVE, with the spike on the time limit); Security & Multi-Tenancy Reviewer (APPROVE); CTO (accepted option A for both settings)"
---

# ADR-012 erratum E8: AI settings are checked before every model call

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after the Technical Architect and Security approved, the CTO accepted option A, and the comprehension check. Built in TICK-1354, with story S38.

**What changes:** when an administrator switches AI off, or changes the region where AI may run, AI agents that are already working send no new request to the AI model.
**Why:** today both settings are checked only when an agent starts. An agent can wait up to 30 days for a person and then send ticket text to the model again, although AI has been switched off.
**What you'll see when it's done:** switch AI off while an agent works, and it starts no new request. The ticket's workflow (its automatic series of steps) goes on by the path that the administrator drew for errors. A suggestion that already waits for a person can still be accepted.
**Codes used below:** **[ADR-012](ADR-012-ai-in-workflows.md)** = the decision on AI in workflows; its **D7** is about models. **D-13-21** = the delivery plan's decision on regions. **RFC-030** = the proposal behind ADR-012. **Tenant** = one customer. **Run** = one agent at work on one ticket. **Turn** = one request to the model and its reply, one row in `agent_turn`. **Job** = what a model is used for, such as triage; a customer chooses one **active** model per job, and a run keeps the model version that was active when it started. **Temporal** = the engine that runs workflows; it starts each piece of work (an **activity**) on a worker and repeats it after a failure. **`opt_in`** = AI on or off. **`residency`** = the one region where AI may run, empty = any. **`next`, `on_rejected`, `on_error`** = paths out of an AI step: done, rejected, failed. **`applied`** = a condition that tells whether an action of the AI step ran ([A3](ADR-012-A3-one-exit-from-an-ai-step.md)). **`max_proposals`** = how many actions an agent may suggest, 1 for triage, the first AI feature. **S40, S41, S43, S45** = the stories for triage, customers' own agents (two) and AI that acts by itself. **[A1](ADR-012-A1-ai-drafted-access-two-person.md)** = the design assistant.

> **Invariants source.** The project description defines none. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9, which ADR-012 names as the source: none changes.

## What was wrong

D7 says "Opt-in and residency are checked per run", and the code does that. Security set `opt_in` to false while an agent worked, and its next turn still went to the model. No customer is affected: no agent can call a model before S40.

## Decision

| # | Decision |
|---|---|
| **E8-1 · `opt_in`** | It is read before every model call, retries included. If it is off, or the customer has no settings row, no call is made and the step takes `on_error`, with the reason `not_opted_in` |
| **E8-2 · `residency`** | It is read in the same statement. If it is set and isn't exactly the region of the model version that the run **started with**, no call is made: `on_error`, reason `no_model`. A model without a region is refused too. The run never moves to another model, also if the customer has already set one up in the new region |
| **E8-3 · waiting suggestions** | They stay open. People can still accept or reject, and an accepted action runs. Neither sends text to a model |
| **E8-4 · a switch during a call** | [What we promise](#what-we-promise-e8-4) |
| **E8-5 · off, then on again** | Only the value at the moment of a call counts. A run that tried no call while AI was off **continues**. One that tried has ended and **doesn't come back**. The same holds for `residency`. To end a run for good, an administrator stops the ticket's workflow ([ADR-024-E1](ADR-024-E1-stop-ends-agent-run.md)) |
| **E8-6 · tell the administrator** | The settings page (before saving), the API description of `putAISettings` and the handbook say that running agents will stop at their next request, and: "A request that is already on its way can still finish, for up to about two minutes." |
| **E8-7 · one way to the model** | Only `internal/ai/agent` may call the model (`model.Provider.Chat`). Only it and `cmd/` may import the adapters `openaicompat` and `a2a`. A lint rule or a test enforces both, in the same task as the check. The design assistant (A1) is not built yet. Its story must send its calls through that package, with the same check before each; when refused, it answers `409 ai_disabled` (A1-3) |
| **E8-8 · customers' own agents** | In S41 and S43 the same rule covers everything sent to such an agent, answers to its tool calls included. Cancelling its task stays allowed. Those stories must also decide how such an agent gets its region |

### What we promise (E8-4)

> Once the save has answered 200, no check that starts after it lets a call through. A call whose check ran before the save can still go out, and its HTTP request ends after at most **120 s** (`http.Client.Timeout` in `openaicompat`). The activity's limit of 130 s is the backstop. Each retry is checked again.

- **It is a time limit, not "one call".** If Temporal loses contact with the worker during a call, it starts a second attempt, so a run can have more than one call open at the switch.
- **A late reply is stored and used,** also a final answer, so the step can still take `next` after the switch. A suggestion in it may wait for a person. Nothing leaves by that.
- **Exception:** if a second attempt was refused meanwhile, the run has ended. Then only the cost of the first reply is stored.
- **We can't recall text.** The provider may finish its work and bill it after we close the connection.
- **Reading the log:** `agent_turn.created_at` is when the reply was stored. The request was sent at about `created_at` minus `latency_ms`. A turn stored 55 s after "off" is therefore not a breach by itself.

### After a person decides while AI is off (E8-3)

| The agent | Accepted | Rejected |
|---|---|---|
| Has no suggestions left (always so for triage) | Action runs, `next` | `on_rejected`, or `next` if an earlier action ran |
| May suggest again, so a model call is due | Action runs, then `on_error`; `applied` is true | `on_error` |

So the switch stops triage only in the turns before its suggestion.

## How to build it

- `planSQL` (`internal/ai/agent/turns.go`, on the branch `TICK-1331/s38-agent-step`) gets a `LEFT JOIN tenant_ai_settings` on `tenant_id`. A missing `opt_in` counts as false. `build`, which makes the request and checks the limits, compares both values first. If the call isn't allowed, it returns the reason instead of a request, as it does today with `model_gone` (the operator removed the model).
- **`readPlan`, which runs `planSQL`, only hands the two values on.** It must not fail on them: `record` (stores a reply) and `Answer` (checks the final answer) use it too, and must still work for a late reply.
- A turn that is already stored is returned without the check, as today.
- No change to tables, grants or workflow code. The refusal is an activity's result, so replays aren't affected.

## Tests

On real PostgreSQL, counting requests at the fake model. Tests 1 and 3 must fail on today's code.

| # | Case | Must show |
|---|---|---|
| 1 | Between two turns: off; settings row missing; `residency` set to another region; `residency` set while the model has none | 1 request, `on_error`, the reason in E8-1 or E8-2 |
| 2 | `residency` set to the model's region; emptied | The run goes on |
| 3 | Off after a failed attempt, before its retry | No second request |
| 3b | Off during a call that the model never answers | 1 request, none from the next attempt, `on_error` |
| 4 | Off during a call whose reply has a suggestion | Reply and cost stored, the suggestion waits |
| 5 | Off during a call whose reply is the final answer | Reply stored, `next` |
| 6 | Off during a wait, for each cell of the table above | As in the table. An accepted action runs once |
| 7 | Off and on again during a wait, `max_proposals` 2 | The next call is made |
| 8 | Tenant B switches off, tenant A is on | A's agent goes on |
| 9 | Tenant A is off, or has no settings row; tenant B is on | A makes no call |
| 10 | `residency` changes, and the job's **active** model is in the new region, but the run's own isn't | No call, `no_model` |
| 11 | A package outside `internal/ai/agent` calls `Provider.Chat`, or one outside it and `cmd/` imports an adapter | The guard of E8-7 fails |

**API test scenarios:** no operation or status changes. `putAISettings` keeps its tests; only its description changes.

## Residual

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E8-R1** | A request checked before the save can still reach the model, and with a changed region the old one, for up to 120 s. Low | Security & Multi-Tenancy Reviewer | A customer needs a hard cut-off |
| **E8-R2** | A region change ends every run whose model is elsewhere, at its next call. Nothing restarts it | Solution Architect | Customers report lost work |
| **E8-R3** | A host application (another company's page or program that a customer has allowed) may already switch AI off. It now stops running agents with it. It can't switch AI on | Security & Multi-Tenancy Reviewer | Misuse is seen |

**Open, to settle before S45 opens:** may an action run **without** a person while AI is off? E8-3 covers accepted actions only, and nothing acts by itself before S45.

## Rejected options

| Option | Why |
|---|---|
| Running agents finish as they started | Text can leave up to 30 days after "off". With a changed region it would go where the customer has just ruled it out |
| End all runs and suggestions at the switch | Needs a job across all runs and discards pending decisions, but keeps no more text back |
| Pause the run until AI is on again | The ticket's workflow could hang with no end |
| Lock the settings during a call | The text would leave just the same, and switching off would wait up to two minutes |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects when an existing rule is checked and moves no product axis.
