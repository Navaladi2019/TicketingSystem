---
type: adr-erratum
id: ADR-019-E3
title: "Erratum E3 to ADR-019 and ADR-024: which way a workflow goes when its action is refused, and what the action and rules steps count as reading"
status: ACCEPTED
date: 2026-12-31
accepted: 2026-12-31 (Solution Architect verdict, TICK-1570)
issue: TICK-1570
rfc: "none (two points left open by ADR-019-E2 and by the ORDER VERDICT on TICK-1680)"
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D9 (E3-2); [[ADR-019-A1-assignment-fairness-and-link-cap]] A1-11 (E3-4); ADR-019 D12 (E3-4); [[ADR-019-E2-limits-version-check-switched-off-null]] E2-1 (E3-2 answers its open point); [[ADR-024-workflow-builder-and-run-view]] D8 and the table 'Who sees what' in RFC-050 (E3-1, E3-3); [[ADR-012-A3-one-exit-from-an-ai-step]] CI-8 (E3-3)"
evidence: "Read, not run: main at 3c243855b06 (internal/workflow/recordports, internal/records/actionrun, internal/entityactions) and S89's branch at f96e4f4550b (internal/workflow/visibility). Neither step is built."
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1 CHANGES on E3-R2, re-check APPROVE; accepts E3-R1 and E3-R2); Technical Lead (E3-3 without `on_rejected`); Technical Architect (round 1 APPROVE, with text changes N1 to N4, taken in; N4 changed). Texts: docs/adr/ADR-019/E3/critique/"
---

# ADR-019 erratum E3: when a workflow's action is refused, and who may see it

**Status: ACCEPTED, 2026-12-31,** by the Solution Architect, after both reviewers' approval and the comprehension check. It is for S81, which builds both steps, and S82, which lets administrators use them. In what is built today it changes only who sees which entries in `decisions`, and until S81 no workflow writes such an entry.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead; see [below](#invariant-check-adr-001).

**What changes:** a workflow is a series of automatic steps on a ticket. Soon a step can run a named action, such as "Assign to person", or pick one from a table of rules. We settle two things: where the workflow goes when that action is refused, for example because the account of the person it names was removed; and that administrators who may not see all of the ticket's fields don't see what follows such a step, nor which actions a workflow ran.
**Why:** the design named only one kind of refusal, "the action's conditions don't hold". Developers would have to guess about the others, and a wrong guess ends the whole workflow or shows something about a hidden field.
**What you'll see when it's done:** a workflow assigns tickets to someone whose account was removed. The ticket stays as it was, and the workflow goes on along the path "if the action is refused". If its author drew no such path, the workflow fails.

**Codes used below:**
- **[ADR-019](ADR-019-tenant-ontology.md)** = the design for named actions and routing rules; **D9** = its two workflow steps, **D12** = who sees why a ticket changed. **[A1](ADR-019-A1-assignment-fairness-and-link-cap.md)**, **[A3](ADR-019-A3-actions-on-the-record-type.md)** = amendments; **A1-11** = what is recorded when nothing ran. **[E2](ADR-019-E2-limits-version-check-switched-off-null.md)** = the erratum before this one. **E3-*n*** = a decision here, **E3-T*n*** a test, **E3-R*n*** a risk.
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D8** = who sees which steps, **D9** = Retry, **D14** = the way out of a refused `update_record`. **[ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md)** = failed and retried runs; **E4-R1** = its risk that a failure hints at a hidden field. **[RFC-050](ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md)** = its archived proposal. **[ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md)** = the amendment that says a step is a **hidden choice** if it reads a field hidden from the reader; **R9** = its accepted risk about `update_record`; **CI-8** = the tests of hiding.
- **A1-1** = who can be assigned, **A1-5** = the order in which a step takes its locks. **A3-7** = the checks on an action that AI proposes, **A3-9** = the condition "is in the chosen team". **E2-1** = limits, **E2-2** = a workflow step locks the record and checks no rights, **E2-3** = an action whose workflow is switched off still saves.
- **Round robin** = a rule gives tickets to the people of a team in turn; the **cursor** is the stored turn. An action can **start a workflow** as a side effect; the start is **claimed**, which means booked once, and that ends loops. **Run** = one execution of a workflow. **Closed run** = one that has ended or was stopped. **Board** = the screen that counts a workflow's runs per step. **`draft:check`** = the check of an unpublished workflow.
- **S81**, **S82** = the two releases of the steps: the engine learns them, then administrators can publish them. **P19-19** = the task in S81 that builds them. **S89** = the run page.
- **`action` step** = runs one action, in the version of the type's actions that the workflow was published with (the **pin**). **`rules` step** = takes the first matching rule of a table and runs the action it names, always in the **current** version.
- **Way out** = the path a step leaves by: **`next`** (saved), **`on_rejected`** (refused), **`on_no_match`** (no rule gave it anything to do). It is stored with the step's **write key**, the unique value that stops a step from acting twice.
- **Inputs** = the values given to an action. **Criteria** = the conditions it needs. **`Reads`** = the fields that a step type declares its outcome depends on; **`AllFields`** = its value "any field". **Mask** = the fields a reader may not see.
- **`update_record`** = today's step that writes fields. **`refusedChange`** = the function in `internal/workflow/recordports` that names the refusals for which it takes `on_rejected`. **`action_run`** = the audit entry of an action, with outcome `ran` or `not_run`. **`decisions`** = the API that shows these entries for one ticket. **TICK-1357** = the task that hides AI entries there. **`criterion_field_masked`** = an existing warning that a criterion names a field hidden from someone.

## Decision

| # | Decision |
|---|---|
| **E3-1 · a `rules` step reads every field** (amends ADR-024 D8) | Its `Reads` is `AllFields`, on the run page, on the board, for results and for the runs it starts. So it is a hidden choice for every reader from whom any field is hidden. This replaces RFC-050's rule for the run page, which looked at the rules stored for that run. |
| **E3-2 · a refused action takes `on_rejected`** (amends D9) | This holds for [three kinds of refusal](#what-counts-as-refused-e3-2): **invalid inputs**, criteria that don't hold, and a change that the record's own rules refuse. Nothing is saved. **If the step has no `on_rejected`, the run fails without a retry,** as with `update_record`. The same holds for the action that a `rules` step picked. It never takes `on_no_match` then, because a rule did match. |
| **E3-3 · an `action` step reads every field too** (amends ADR-024 D8) | Its `Reads` is always `AllFields`. **With `on_rejected`** nothing less is correct, because checking the change reads the whole record, as in `update_record`. **Without it,** the fields of its pinned criteria would be enough, but the Technical Lead chose `AllFields` there too, as this erratum allowed ([why](#what-follows-from-e3-3)). |
| **E3-4 · what is recorded, and who sees it** (amends A1-11 and ADR-019 D12) | A step that takes `on_rejected` writes one `not_run` entry, with the write key, in one transaction. Its reason is `inputs_invalid`, `criteria_failed` or `change_refused`. A step without `on_rejected` stores neither entry nor key, so Retry judges the action again. **`decisions` leaves out every entry of a workflow, `ran` and `not_run` alike, for a reader from whom any field is hidden.** [Details](#the-entry-e3-4). |

### What counts as refused (E3-2)

| What happened | With `on_rejected` | Without |
|---|---|---|
| **Inputs invalid:** they don't fit the action's schema or exceed a limit of a run; they name a team or person that is unknown or removed (a disabled person is still valid, see below); or they hold a value that the audit log takes for a secret | `on_rejected`, `inputs_invalid` | Run fails |
| **Criteria don't hold** | `on_rejected`, `criteria_failed` | Run fails |
| **The record's own rules refuse the change:** exactly the errors in `refusedChange`, such as a failed validation or a state change that isn't allowed | `on_rejected`, `change_refused` | Run fails |
| Not a refusal: the workflow that the action should start is switched off (E2-3) | `next` | `next` |
| No pin, a loop that was stopped, a right that the save refuses, or the action should start a workflow that doesn't exist (a defect, because nothing removes one) | Run fails | The same |
| The run was stopped meanwhile | Nothing is written, and the run stays stopped | The same |
| Version conflict, deadlock, database down | Tried again | The same |

- **Order:** inputs, then criteria, then the save. The first refusal decides. A person's rights are checked before the inputs, but a workflow step has no such check (E2-2).
- **No retry:** `actionrun.InputsError` and `actionrun.ErrCriteria` must be mapped to errors that aren't retried. Today `mapError` in `recordports` doesn't know them, and it treats every unknown error as one to try again.
- **What is undone:** the change is tried inside a savepoint that is rolled back, as `recordports.Writer.apply` does. **For a `rules` step the savepoint must open earlier than there:** after the key lookup and before the round-robin turn moves on. Otherwise a refused change would use up a person's turn. The turn's lock may be taken before the savepoint, so A1-5's order of locks stays.
- **For a `rules` step, two things are not refusals.** Nobody can be assigned: the rule's **fallback** applies, which says what to do then, such as giving the ticket to the team with no person ([ADR-019](ADR-019-tenant-ontology.md) D8, A1-1). The type's list `finished_states` is missing, so nobody's open tickets can be counted: the run fails.
- **A disabled person is still a valid input,** as when a person runs the action, so the ticket is assigned to them. An author who doesn't want that uses the condition "is in the chosen team" (A3-9), which a disabled person never meets. The ready-made `assign_to_person` has it.
- **People and AI:** no change. A person gets 422, an AI step follows A3-7.

**Why invalid inputs aren't a failure of the run:**
1. **They happen in normal use.** The inputs were valid when the workflow was published. Then someone's account or a team was removed, or we lowered a limit.
2. **Retry alone rarely helps.** A run keeps its version of the workflow and its pin, so the same inputs come back. It helps only if the person or team was restored first.
3. **The author has already said what to do** when the action can't run. The step can't know that they meant only one of the reasons.

**The cost:** a workflow with a wrong input looks as if it works, but always goes the other way. `inputs_invalid` in the entry tells an administrator who sees every field. The repair is to publish the workflow again with a valid input. Lowering a limit still takes two releases (E2-1).

```mermaid
flowchart LR
  A["Lock the record"] --> I{"Inputs valid?"}
  I -->|yes| C{"Criteria hold?"}
  C -->|yes| S{"Change allowed?"}
  S -->|yes| N["next"]
  I -->|no| R{"on_rejected set?"}
  C -->|no| R
  S -->|no| R
  R -->|yes| O["on_rejected<br/>nothing saved, not_run entry"]
  R -->|no| F["run fails"]
```

### Why a `rules` step reads every field (E3-1)

- **A retried run may not have a stored rule version,** and ADR-024-E4 decides from the reader and the definition only.
- **The table can change while the run is open.** The rules that apply when the page is opened aren't the ones that applied when the step ran.
- **One answer everywhere.** RFC-050 already used "any field" for the board. The page and the board can no longer disagree.
- **The cost:** an administrator from whom one field is hidden sees no steps behind a `rules` step, even if no rule reads that field.

### What follows from E3-3

- **Why also without `on_rejected`:** `Reads` gets only the step. To name the criteria's fields, the run page, the board and the AI run view would each have to load the pinned document of a run and of every run above it. The gain is small: only steps without `on_rejected` would show more. *Look again when* a customer needs those readers to see such steps. Nothing about hiding is stored, so a later change needs no migration.
- **RFC-050's row for the `action` step** ("its pinned criteria name a hidden field") no longer holds. Neither does ADR-012-A3's text that its `Reads` names the fields of its criteria.
- **CI-8's case "criteria on visible fields only: the started run is visible"** now holds only for a reader from whom nothing is hidden.

### The entry (E3-4)

- **It holds** the action's key, the document version, the outcome and the reason. For `inputs_invalid` it also holds the fixed code of the first problem, such as `unknown_reference`, and the name of the input if the action declares it.
- **It never holds the inputs.** Refused ones can be a secret or too large.
- **`decisions` leaves out every entry with the source `workflow` for a reader from whom any field is hidden,** without a count or a note. Otherwise a tenant admin could read an action's criteria with `GET /entity-types/{key}/actions` and see in `ran` or `not_run` whether they held, although the run page hides the step.
  - **One filter for AI and workflows, not built yet.** ADR-012-A3 decided the same rule for AI entries, with the same test: no mask, computed category masks included, hides anything from the reader. P19-19 or TICK-1357 builds it, whichever comes first; the other adds its source.
  - **The filter is in the query, before the page limit.** If it ran on the finished page, a short page or a cursor would show that something was left out.
  - **The API text of `listRecordDecisions`** says "An empty list means that no action ran". Whoever builds the filter corrects it: some entries may be left out.
- **The reason, code and input name** go only to tenant admins, as A1-11 says. Other staff who see every field get `not_run` alone.
- **The cost:** a reader with a hidden field also misses entries whose criteria name only visible fields. The change itself stays in the ticket's history.

### A warning when publishing (S82)

Publishing a workflow, and `draft:check`, warn if an `action` step has no `on_rejected` and its criteria name a field that the type's access rules hide from someone. `criterion_field_masked` already makes that check for a document of actions. It is a warning, never a refusal (E3-R1).

## Rejected options

| Option | Why |
|---|---|
| **Invalid inputs always fail the run** | One removed person would end every run of the workflow at that step, and Retry would fail again |
| **A fourth way out, `on_invalid`** | One more path to draw in every workflow, for a case the author can't foresee. The reason in the entry tells the cases apart |
| **Invalid inputs go on by `next`** | The workflow would act as if the ticket had been assigned |
| **A change refused by the record's rules fails the run, so that `Reads` stays small** | The same change would go on in an `update_record` step and end the run in an `action` step |
| **`on_rejected` is required** when the action has criteria | It would remove E3-R1 for criteria. But `update_record` leaves the choice to the author, and ADR-012-A3 expects published `action` steps without it. Security accepts E3-R1 without it ([review](ADR-019/E3/critique/security-round1.md)) |
| **`decisions` shows `not_run` to everyone** (this text's first version) | It gave the answer to a criterion on a hidden field, not just a hint |
| **`rules`: read the stored rule version on the run page** (RFC-050) | See E3-1 |
| **`rules`: list the fields that the current rules name** | The list changes with each edit of the table, so an old run's page would change too |

## Tests

| # | Proves | Story |
|---|---|---|
| E3-T1 | An `action` step with `on_rejected`, once per kind of refusal: it goes to `on_rejected`, the record's version doesn't change, no workflow start is claimed, and there is one `not_run` entry with the right reason. A repeat of the step gives the same way out and no second entry, also after the cause was repaired. For invalid inputs: a removed person and a removed team, both named in an input, and a value over a limit of a run. A removed team that is fixed in the action's edits gives `change_refused` | S81 |
| E3-T2 | The same without `on_rejected`: the run fails after one attempt, and no write key and no entry are stored. After the person is restored, Retry saves the change once | S81 |
| E3-T3 | A `rules` step whose matched rule names an action that is refused: `on_rejected`, not `on_no_match`, and the round-robin cursor hasn't moved | S81 |
| E3-T4 | A version conflict (also `actionrun.StaleError`), a deadlock and a missing pin never take `on_rejected`. The first two are tried again | S81 |
| E3-T5 | **The entry** holds no input value, also when the input is a secret. **Who sees it:** the criteria name a hidden field, once met and once not, with and without `on_rejected`. For an admin and for other staff with that mask, `decisions` has no entry in any of the four cases. (Not met and without `on_rejected`, there is none for anyone.) With more entries than one page holds, the pages are full and the last has no cursor. A reader who sees every field gets `ran` or `not_run`, and only an admin among them the reason | S81 |
| E3-T6 | CI-8 with both real steps: for a reader with one hidden field that no rule and no criterion names, what follows a `rules` step or an `action` step, with and without `on_rejected`, is hidden, and so is a run that either started. A reader with nothing hidden sees all of it. The page and the board agree | S81 |

**API test scenarios.** No operation and no status is added. `GET /api/v1/records/{entity}/{id}/decisions` keeps A3's scenarios, with E3-T5 under 200. The run page, the board and the ticket's list of runs keep ADR-024's, with E3-T6 under 200 and 404.

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 · tenants apart | Holds. An id of another tenant is `unknown_reference`, the same as one that doesn't exist |
| I4 · one write pipeline | Holds. A refused change is rolled back to a savepoint |
| I5 · one access check | Holds. E3-1 and E3-3 only hide more, through the one function that S89 built, and E3-4 closes a way around it |
| I6 · only ids in the engine's history | Holds. The step returns the next step's id and the way out's fixed id. The reason stays in PostgreSQL |
| I7 · nothing twice | Holds. The way out is stored with the key |
| I9 · loops end | Holds. A stopped loop never takes `on_rejected` |
| I2, I3, I8 | Not touched |

## Risks

| # | Residual | Rating | Owner | Look again when |
|---|---|---|---|---|
| **E3-R1** | **The answer to the check that E4-R1 asks of S81: yes, these steps can fail because of a hidden field's value.** Without `on_rejected`, criteria on a hidden field that don't hold fail the run. The author can avoid it by setting `on_rejected`. All staff who can open the ticket see "Failed" and can guess why. The page gives no step or reason. Stays within one customer. It widens E4-R1 and R9 | Low | Security & Multi-Tenancy Reviewer | A customer treats a run's state as confidential |
| **E3-R2** | **Three hints remain** for a reader with a hidden field. (1) An action run by a **person** still shows `ran` in `decisions`, so its criteria held. That is so on `main` today. (2) The change that a workflow's action made shows in the ticket's history (as AR-TICK-1563-02). (3) The **audit list and export** show tenant admins and auditors each `action_run` entry with its source and the ticket's version before and after, but not its content. Equal versions mean that nothing ran. ADR-012-A3 accepted the same for AI (AR-TICK-1876-06) | Low | Security & Multi-Tenancy Reviewer | A customer treats one of these as confidential |

Both go into the [register](../security/accepted-risks.md) as `AR-TICK-1570-01` and `-02`.

## Competitive Gate (ADR-008)

**Result:** N/A. It settles two details of steps that ADR-019 already decided, and adds no capability that a customer compares.
