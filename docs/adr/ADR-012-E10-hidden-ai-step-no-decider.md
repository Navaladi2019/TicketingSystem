---
type: adr-erratum
id: ADR-012-E10
title: "Erratum E10 to ADR-012-A3: nobody gets or decides an AI suggestion whose AI step is hidden from them"
status: PROPOSED
date: 2027-01-01
issue: TICK-1360
rfc: "none (finding S2 of the Security & Multi-Tenancy Reviewer on ADR-012-E9, TICK-1357)"
supersedes: none
amends: "[[ADR-012-A3-one-exit-from-an-ai-step]] P10 (order of checks) and P11 (who is a decider, the list of suggestions, the warning at publish), CI-11"
evidence: "docs/adr/ADR-012/E10/spikes/README.md"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (proposed the rule; review pending); Technical Architect (pending)"
---

# ADR-012 erratum E10: no suggestion from a hidden AI step

**Status: PROPOSED, 2027-01-01.** Waits for the Security & Multi-Tenancy Reviewer and the Technical Architect.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I5 (one place decides who may see what) holds, because the suggestions ask the same function as the AI run view. Tenants stay apart; all of this happens within one customer.

**What changes:** a workflow is a series of automatic steps on a ticket. In some of them an AI suggests a change, and a person accepts or rejects it. If the workflow asks the AI only because of information that a person may not see, that person no longer gets the suggestion and can't decide on it.
**Why:** the suggestion itself gives the information away. If the AI is asked only when a salary is high, anyone who sees its suggestion on the ticket knows that the salary is high.
**What you'll see when it's done:** two colleagues may both set the category of a ticket, but only one may see "salary". On such a ticket, only that one finds the AI's suggestion. If nobody who may decide can see it, it times out, and the workflow's author was warned about that when publishing.

**Codes used below:**
- **[ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md)** = the amendment on AI steps. **P10** = its order of checks when somebody decides; **P11** = who may see and decide. **CI-11** = its test of deciders. **[ADR-012-E9](ADR-012-E9-ai-run-of-a-retried-run.md)** = the erratum on retried runs; **E9-1** hides their AI runs from everybody with a hidden field. **E10-*n*** = a decision here. **S40** = the story that builds suggestions; **TICK-1360** = its task for the API, **TICK-1362** = its task for publishing.
- **Suggestion** = a change that the AI proposes, a row in `ai_suggestion` that waits for a person. **Decider** = a person who may accept or reject it: they can read the ticket, have the right to make the change, and pass A3's test of the action's inputs. With **closed choices** (yes/no or a fixed list, such as a category), everyone with the rights passes. With any other input, such as a text, only people from whom nothing is hidden do.
- **Run** = one execution of a workflow for one ticket. **Retried run** = a new run that goes on where a failed one stopped. **`agent_run`** = one row per AI step that a run reached. It holds copies of what we need to judge the run later: the workflow's version, the **chain of starters** (the runs that led to this one), and whether it is a retry.
- **Level 1, 2, 3** = how much of an AI run a reader may see: nothing (404), only that the step was reached, or everything. **Hidden choice** = a step whose outcome depends on a field hidden from the reader. An AI step reads every field, so it is one for anybody with a hidden field. **Hidden step** = a step that some path from the start reaches through a hidden choice. **Hidden run** = a run whose start depends on a hidden field, or that such a step started. **`StepHidden`**, **`RunHidden`** = the answers of our one function, `internal/workflow/visibility`.
- **AR-…** = a row in the [accepted-risks register](../security/accepted-risks.md).

## The problem

A3 says who is a decider without asking whether the AI step is hidden from them. Example: a workflow checks the salary, and only if it is high does the AI suggest a category. A member of staff may set categories, but may not see the salary.

| They call | Answer by A3 |
|---|---|
| `GET /api/v1/ai/runs/{id}` (if they have the right to it) | 404: the AI step is hidden from them |
| `GET /api/v1/ai/suggestions?record_id=` | **The waiting suggestion.** So the salary is high |

Nothing is built yet, so nobody is affected.

## Decision

| # | Decision | Why |
|---|---|---|
| **E10-1 · hidden step or run** | A person isn't a decider if the AI step or its run is hidden from them (`StepHidden` or `RunHidden`). It is decided from the copies on `agent_run`, as for the AI run view. If a copy is empty, nobody is a decider. The list leaves the suggestion out, without a count. `:accept` and `:reject` answer **404, the same as for an unknown id,** and write nothing. | The suggestion would tell what the AI run view hides |
| **E10-2 · retried runs** | **E9-1 doesn't apply to deciders.** In a retried run, a person with a hidden field stays a decider, unless E10-1 or A3's test of the inputs excludes them. They get the same fixed fields as any decider below level 3. | [Below](#why-retried-runs-are-an-exception) |
| **E10-3 · order of checks** | 1. Can't read the ticket: 404. **2. AI step or run hidden: 404.** 3. Not a decider for another reason: 403. 4. No longer open: 409 `suggestion_closed`. 5. Only for accept: `action_changed` and the criteria. | A 403 or 409 before step 2 would confirm that the suggestion exists |
| **E10-4 · warning at publish** | The existing warning `suggestion_hidden_for_some` also appears if the AI step, or the start of the workflow, depends on a field that is hidden from anybody. Its text stays. Publishing asks `visibility.OfDefinition` with `MaskOfAnyone`, as the check of a draft already does. | The author learns before going live that a suggestion may find few deciders |
| **E10-5 · everything that announces a suggestion** | Any count, badge or notification about waiting suggestions uses the same function as the list. | A "1 waiting" would tell the same |

**When it is checked:** when somebody lists, accepts or rejects. It isn't checked again when the workflow then runs the accepted action. Their rights are, as A3 says.

### Why retried runs are an exception

E9-1 hides every AI run of a retried run from everybody with any hidden field. If the same held for deciders, **nobody with a hidden field could decide on any suggestion of a retried run.** At a customer who hides one field from most staff, those suggestions would time out.

What the exception gives away is small: that the retried run reached the AI step. This can hint at where the first run failed. Once somebody accepts, the ticket's history shows the change anyway. I accept that as [E10-R1](#risks-and-residuals).

E10-1 is different. There, the suggestion tells the hidden value directly, on every such ticket, without a failure or a retry.

## Consequences

- **For TICK-1360:** the function for deciders also takes the judged result of `workflowruns.Reader.Judge`, which TICK-1357 builds. There is no new table, right or error code.
- **For TICK-1362:** one more condition for an existing warning.
- **A suggestion can have no decider at all,** if everybody with the rights has the field hidden. It then times out, and the run takes `on_timeout`. The author can avoid it by not placing the AI step behind a check of a hidden field.
- **Nothing to migrate,** because no suggestion exists yet.

## Tests

| Test | Must show | Where |
|---|---|---|
| **E10-T1** (CI-11 gains) | A person with the rights, from whom only the salary is hidden. The AI step is behind a check of the salary; the workflow starts only if the salary is high; a hidden step started the workflow. Each time the list is empty, and `:accept` and `:reject` give the same 404 body as an unknown id. No `outbox` row, and the suggestion still waits. A colleague with another hidden field gets it and can decide | TICK-1360 |
| **E10-T2** | The same 404 if that suggestion is already decided or expired, and if the person also lacks the right to the change: never 403 or 409 | TICK-1360 |
| **E10-T3** | A retried run whose AI step isn't a hidden step: a person with a hidden field gets the suggestion, with the fixed fields only, and can accept it. With an open input they get 403, as in any run | TICK-1360 |
| **E10-T4** | A row with an empty version, chain or `is_retry`: nobody gets the suggestion, and both calls give 404 | TICK-1360 |
| **E10-T5** | Publishing warns if the AI step is behind a check of a field hidden from anybody, and if the workflow's start depends on one. It doesn't warn if the check is on another path, for an action with closed choices | TICK-1362 |

**API test scenarios**

| Operation | Gains |
|---|---|
| `GET /ai/suggestions?record_id=` | 200 without the suggestion, and without a count, for E10-T1 and E10-T4 |
| `POST /ai/suggestions/{id}:accept`, `:reject` | 404 for E10-T1, E10-T2 and E10-T4, nothing written; 200 for E10-T3 |

**Evidence** ([spike](ADR-012/E10/spikes/README.md)): with today's visibility function, A3's rules let a person decide in all six cases tried. With E10-1, they can't in the three where the step or run is hidden. **Not tested:** the API and the publish check, which aren't built.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E10-R1** (AR-TICK-1360-01) | In a retried run, staff with a hidden field see the waiting suggestion, although the AI run view hides that run from them. This can hint at where the first run failed, and so at a hidden field. It needs a failure, a retry, and a visible decision that turns out differently the second time. Low | Security & Multi-Tenancy Reviewer | A customer treats a run's state as confidential (as AR-TICK-1563-01), or a retry can start by itself, without an administrator |
| **AR-TICK-1876-04**, now wider | Fewer people can decide if the AI step depends on a hidden field. Suggestions then time out. Publishing warns. Low | Security & Multi-Tenancy Reviewer | Customers report it |

## Rejected options

| Option | Why |
|---|---|
| Leave A3 as it is | It gives the hidden value to everybody who may make the change |
| Hide retried runs too, as E9-1 does | Nobody with a hidden field could decide in them |
| Show the suggestion, but not which workflow or step it is from | That it exists is what tells |
| Answer 403 instead of 404 | It confirms that the suggestion exists |
| Refuse to publish an AI step behind a check of a hidden field | It is a sensible workflow where enough people see the field. A warning is enough |

**Dissent:** none so far.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. This corrects who sees part of a feature that isn't built. It adds nothing to it, and I1–I9 stay as they are.
