---
type: adr-erratum
id: ADR-019-E3
title: "Erratum E3 to ADR-019 and ADR-024: which way a workflow goes when its action is refused, and what the action and rules steps count as reading"
status: PROPOSED
date: 2026-12-31
issue: TICK-1570
rfc: "none (two points left open by ADR-019-E2 and by the ORDER VERDICT on TICK-1680)"
supersedes: none
amends: "[[ADR-019-tenant-ontology]] D9 (E3-2); [[ADR-019-A1-assignment-fairness-and-link-cap]] A1-11 (E3-4); ADR-019 D12 (E3-4); [[ADR-019-E2-limits-version-check-switched-off-null]] E2-1 (E3-2 answers its open point); [[ADR-024-workflow-builder-and-run-view]] D8 and the table 'Who sees what' in RFC-050 (E3-1, E3-3); [[ADR-012-A3-one-exit-from-an-ai-step]] CI-8 (E3-3)"
evidence: "Read, not run: main at 3c243855b06 (internal/workflow/recordports, internal/records/actionrun, internal/entityactions) and S89's branch at f96e4f4550b (internal/workflow/visibility). Neither step is built."
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1: E3-R1 accepted, CHANGES on E3-R2, taken in); critique by the Technical Architect pending. Texts: docs/adr/ADR-019/E3/critique/"
---

# ADR-019 erratum E3: when a workflow's action is refused, and who may see it

**Status: PROPOSED, 2026-12-31.** Changes no code that exists. It is for S81, which builds both steps, and S82, which lets administrators use them.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead; see [below](#invariant-check-adr-001).

**What changes:** a workflow is a series of automatic steps on a ticket. Soon a step can run a named action, such as "Assign to person", or pick one from a table of rules. We settle two things: where the workflow goes when that action is refused, for example because the person it names has left; and that administrators who may not see all of the ticket's fields don't see what follows a step that uses a table of rules, nor which actions a workflow ran.
**Why:** the design named only one kind of refusal, "the action's conditions don't hold". Developers would have to guess about the others, and a wrong guess ends the whole workflow or shows something about a hidden field.
**What you'll see when it's done:** a workflow assigns tickets to someone whose account was removed. The ticket stays as it was, and the workflow goes on along the path "if the action is refused". If its author drew no such path, the workflow fails.

**Codes used below:**
- **[ADR-019](ADR-019-tenant-ontology.md)** = the design for named actions and routing rules; **D9** = its two workflow steps, **D12** = who sees why a ticket changed. **[A1](ADR-019-A1-assignment-fairness-and-link-cap.md)**, **[A3](ADR-019-A3-actions-on-the-record-type.md)** = amendments; **A1-11** = what is recorded when nothing ran. **[E2](ADR-019-E2-limits-version-check-switched-off-null.md)** = the erratum before this one. **E3-*n*** = a decision here, **E3-T*n*** a test, **E3-R*n*** a risk.
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D8** = who sees which steps, **D9** = Retry, **D14** = the way out of a refused `update_record`. **[ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md)** = failed and retried runs; **E4-R1** = its risk that a failure hints at a hidden field. **[RFC-050](ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md)** = its archived proposal. **[ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md)** = the amendment that says a step is a **hidden choice** if it reads a field hidden from the reader; **R9** = its accepted risk about `update_record`; **CI-8** = the tests of hiding.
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
| **E3-3 · what an `action` step reads** (amends ADR-024 D8) | **With `on_rejected`:** `AllFields`, as `update_record` has it, because checking the change reads the whole record. **Without:** the fields its pinned criteria name. If they can't be worked out, the step is hidden. If a later story lets a step fill an input from a field, that field counts too. |
| **E3-4 · what is recorded, and who sees it** (amends A1-11 and ADR-019 D12) | A step that takes `on_rejected` writes one `not_run` entry, with the write key, in one transaction. Its reason is `inputs_invalid`, `criteria_failed` or `change_refused`. A step without `on_rejected` stores neither entry nor key, so Retry judges the action again. **`decisions` leaves out every entry of a workflow, `ran` and `not_run` alike, for a reader from whom any field is hidden.** [Details](#the-entry-e3-4). |

### What counts as refused (E3-2)

| What happened | With `on_rejected` | Without |
|---|---|---|
| **Inputs invalid:** they don't fit the action's schema or exceed a limit of a run; they name a team or person that is unknown or removed; or they hold a value that the audit log takes for a secret | `on_rejected`, `inputs_invalid` | Run fails |
| **Criteria don't hold** | `on_rejected`, `criteria_failed` | Run fails |
| **The record's own rules refuse the change:** exactly the errors in `refusedChange`, such as a failed validation or a state change that isn't allowed | `on_rejected`, `change_refused` | Run fails |
| The action's workflow is switched off (E2-3) | `next` | `next` |
| No pin, a loop that was stopped, a refused right, a closed run | Run fails, or ends as closed | The same |
| Version conflict, deadlock, database down | Tried again | The same |

- **Order:** inputs, then criteria, then the save. The first refusal decides.
- **How the save is refused:** inside a savepoint that is rolled back, as `recordports.Writer.apply` does. A refusal can come after the row was changed, a workflow start was claimed or the round-robin turn moved. All of it must be gone.
- **For a `rules` step, two things are not refusals.** Nobody can be assigned: the rule's fallback applies (D8, A1-1). `finished_states` is missing: the run fails (S81).
- **People and AI:** no change. A person gets 422, an AI step follows A3-7.

**Why invalid inputs aren't a failure of the run:**
1. **They happen in normal use.** The inputs were valid when the workflow was published. Then someone left, a team was removed, or we lowered a limit.
2. **Retry can't repair them.** A run keeps its version of the workflow and its pin, so the same inputs come back. Only a removed person who is restored helps.
3. **The author has already said what to do** when the action can't run. The step can't know that they meant only one of the reasons.

**The cost:** a workflow with a wrong input looks as if it works, but always goes the other way. `inputs_invalid` in the entry tells an administrator. The repair is to publish the workflow again with a valid input. Lowering a limit still takes two releases (E2-1).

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

- **For P19-19:** with `on_rejected`, `Reads` needs nothing but the step. Without it, `Reads` needs the pinned criteria. If the task can't pass them in at reasonable cost, it declares `AllFields` there too. That hides more, never less.
- **RFC-050's row for the `action` step** ("its pinned criteria name a hidden field") now holds only without `on_rejected`.
- **CI-8's case "criteria on visible fields only: the started run is visible"** now holds only without `on_rejected`. With it, that run is hidden from a reader from whom any field is hidden.

### The entry (E3-4)

- **It holds** the action's key, the document version, the outcome and the reason. For `inputs_invalid` it also holds the fixed code of the first problem, such as `unknown_reference`, and the name of the input if the action declares it.
- **It never holds the inputs.** Refused ones can be a secret or too large.
- **`decisions` leaves out every entry with the source `workflow` for a reader from whom any field is hidden,** without a count or a note. Otherwise a tenant admin could read an action's criteria with `GET /entity-types/{key}/actions` and see in `ran` or `not_run` whether they held, although the run page hides the step.
  - **One filter for AI and workflows.** ADR-012-A3 already has this rule for AI entries, with the same test: no mask, computed category masks included, hides anything from the reader. P19-19 or TICK-1357 builds it, whichever comes first; the other adds its source.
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
| **`on_rejected` is required** when the action has criteria | It would remove E3-R1 for criteria. But `update_record` leaves the choice to the author, and ADR-012-A3 expects published `action` steps without it. Security accepts E3-R1 without it |
| **`decisions` shows `not_run` to everyone** (this text's first version) | It gave the answer to a criterion on a hidden field, not just a hint |
| **`rules`: read the stored rule version on the run page** (RFC-050) | See E3-1 |
| **`rules`: list the fields that the current rules name** | The list changes with each edit of the table, so an old run's page would change too |

## Tests

| # | Proves | Story |
|---|---|---|
| E3-T1 | An `action` step with `on_rejected`, once per kind of refusal: it goes to `on_rejected`, the record's version doesn't change, no workflow start is claimed, and there is one `not_run` entry with the right reason. A repeat of the step gives the same way out and no second entry, also after the cause was repaired. For invalid inputs: a removed person, a removed team, and a value over a limit of a run | S81 |
| E3-T2 | The same without `on_rejected`: the run fails after one attempt, and no write key and no entry are stored. After the person is restored, Retry saves the change once | S81 |
| E3-T3 | A `rules` step whose matched rule names an action that is refused: `on_rejected`, not `on_no_match`, and the round-robin cursor hasn't moved | S81 |
| E3-T4 | A version conflict, a deadlock and a missing pin never take `on_rejected` | S81 |
| E3-T5 | **The entry** holds no input value, also when the input is a secret. **Who sees it:** the criteria name a hidden field, once met and once not, with and without `on_rejected`. For an admin and for other staff with that mask, `decisions` has no entry in any of the four cases. With more entries than one page holds, the pages are full and the last has no cursor. A reader who sees every field gets `ran` or `not_run`, and only an admin among them the reason | S81 |
| E3-T6 | CI-8 with both real steps: for a reader with one hidden field that no rule and no criterion names, what follows a `rules` step, and an `action` step with `on_rejected`, is hidden, and so is a run that either started. An `action` step without `on_rejected` stays visible. A reader with nothing hidden sees all of it. The page and the board agree | S81 |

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
| **E3-R2** | **Three hints remain** for a reader with a hidden field. (1) An action run by a **person** still shows `ran` in `decisions`, so its criteria held. That is so on `main` today. (2) The change that a workflow's action made shows in the ticket's history (as AR-TICK-1563-02). (3) The **audit list and export** show tenant admins and auditors that an `action_run` entry exists, with its content withheld. If no change to the ticket goes with it, nothing ran. ADR-012-A3 accepted the same for AI (AR-TICK-1876-06) | Low | Security & Multi-Tenancy Reviewer | A customer treats one of these as confidential |

Both go into the [register](../security/accepted-risks.md) as `AR-TICK-1570-01` and `-02` when this erratum is accepted.

## Competitive Gate (ADR-008)

**Result:** N/A. It settles two details of steps that ADR-019 already decided, and adds no capability that a customer compares.
