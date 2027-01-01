---
type: adr-erratum
id: ADR-019-E2
title: "Erratum E2 to ADR-019 and ADR-024: all limits of named actions, where the version check goes, an action whose workflow is switched off, and no null in conditions"
status: ACCEPTED
date: 2026-12-30
accepted: 2026-12-30 (Solution Architect verdict, TICK-1964)
issue: TICK-1964
rfc: "none (records what S80 built and what was decided on TICK-1646, TICK-1647, TICK-1649 and TICK-1950)"
supersedes: none
amends: "[[ADR-019-A3-actions-on-the-record-type]] A3-14 (E2-1), 'Order of checks' (E2-2), A3-4 and 'Publishing, and what it reports' (E2-4); [[ADR-019-tenant-ontology]] D5 (E2-2, E2-3) and D7 (E2-4, workflow conditions); [[ADR-024-workflow-builder-and-run-view]] D5 (E2-3, E2-4)"
evidence: "Read from main at 931f3275 (S80, PR #1617, CI green). Tests are named under 'Evidence'. Timings: TICK-1646, TICK-1950 and docs/architecture/entity-actions.md. Critique: docs/adr/ADR-019/E2/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 ACCEPT WITH CHANGES, all three changes taken in)"
---

# ADR-019 erratum E2: four rules of named actions that the design left out

**Status: ACCEPTED, 2026-12-30,** by the Solution Architect, after the Technical Architect's three changes to the text ([critique](ADR-019/E2/critique/technical-architect-round1.md)) and the comprehension check. Changes no code: for people who run an action, all of it is in `main`. What it says about workflows and AI is for the stories that build them. **Updated 2026-12-31:** the `null` rule for workflows is built (TICK-1966, PR #1639); no decision changed.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead; see [below](#invariant-check-adr-001).

**What changes:** nothing visible; this writes down what the program already does. A named action is a change with a name, such as "Assign to person", that an administrator defines once and people run on a ticket. There is no screen for it yet, so today other programs send the request for them. Four rules that the program already follows are now written into the design, and we say how they apply to actions run by workflows (automatic steps on a ticket) and by AI.
**Why:** developers are about to build workflows that run actions. Without these rules in the design, they would have to guess what happens, for example when an action should start a workflow that an administrator has switched off.
**What you'll see when it's done:** the same as today. Run an action that should start a switched-off workflow: the ticket changes and the workflow doesn't start. Put an action into use with the condition "assignee is not `null`" (`null` = no value): it is refused, and the error message says which condition is wrong.

**Codes used below:**
- **[ADR-019](ADR-019-tenant-ontology.md)** = the design for named actions, routing rules and date starts. **D5** = running an action, **D7** = its condition language, **D14** = every new step ships in two releases. **[A1](ADR-019-A1-assignment-fairness-and-link-cap.md)** = its first amendment; **A1-5** = the order in which a workflow step locks rows. **[A3](ADR-019-A3-actions-on-the-record-type.md)** = its third, which gives each record type a **document** of actions; **A3-4** = the checks when a document is published, **A3-7** = the checks on an action that AI proposes, **A3-10** = a person approves every AI action that starts a workflow, **A3-14** = the limits. **[ADR-024](ADR-024-workflow-builder-and-run-view.md) D5** = drafts, checks, and switching a workflow off. **E2-*n*** = a decision here.
- **S80** = the story that built named actions for people. **S81**, **S82** = the two releases of the workflow steps `action` (run one action) and `rules` (use a table of routing rules, a **rule set**, to pick one). **S40** = the first AI step. **TICK-1966** = the task that built E2-4 for workflows.
- **Input** = a value given when an action runs; `params` describes the inputs. **Criteria** = the conditions of an action, which must hold or it is refused; a **`field`** condition compares a field of the record with a fixed value, a **`param`** condition compares an input with one. **Suggestion** = an AI's proposal that waits for a person, the **accepter**. **Signal** = the message that tells the waiting workflow that it was accepted. **Path** = the JSON pointer to a value (RFC 6901), such as `/properties/team/type`.
- **`Parse`**, **`Check`** = the two Go functions in `internal/entityactions` that read a document. `Parse` reads it at publish and again whenever a stored one runs. `Check` runs only at publish.
- **`If-Match`** = the request header with the record version the person was looking at. **`action_run`** = the audit entry of an action; its **`refused`** lists workflows that didn't start. **Cause** = the change that began a chain of automatic steps. A workflow start is **claimed** once per record and cause, and a second claim is refused and leaves a **`cascade_cycle`** entry: this is what ends loops.
- **`on_rejected`**, **`next`** = the ways out of an `action` step when the criteria failed, and when the action was saved.
- **`rule_sets`**, **`finished_states`**, **`paused_states`** = parts of a document that S82 switches on: the rule sets, and the lists of states in which work is over or on hold. Until then they must be empty, or publish answers **`not_available`**.
- **Pipeline** = the one piece of code that saves every change to a record (`internal/records/pipeline`). **`ExpectedVersion`** = the version a save is based on; if the record has another one, the save is refused as a conflict. **`actionrun.Runner`** = the code that runs an action for a person.

## Decision

| # | Decision |
|---|---|
| **E2-1 · limits** (amends A3-14) | A3-14 keeps its numbers. [`docs/architecture/entity-actions.md`](../architecture/entity-actions.md) is the full list, and the [table below](#the-limits-a3-14-leaves-out-e2-1) gives what A3-14 leaves out, as of 2026-12-30. If they ever differ, the page wins. Limits of the **format** can be raised but not lowered in `Parse`. Limits of a **run** aren't part of a stored document, but lowering one can break a published workflow. |
| **E2-2 · the version check** (amends A3 "Order of checks", ADR-019 D5) | For a person, `If-Match` is checked after "may read the record" (step 1, 404) and before "may write it" (step 2, 403): 428 if it is missing, 412 if it is out of date. Workflow steps, AI steps and accepters send none; [they work on the record as it is](#who-is-checked-on-which-version-e2-2). |
| **E2-3 · a switched-off workflow** (amends ADR-024 D5 and ADR-019 D5) | An action that starts a workflow which is switched off **still saves and answers 200**. That workflow doesn't start, no start is claimed, there is no `cascade_cycle` entry, and its key is in `refused`. The action's other workflows start as usual. **The same holds whoever runs the action:** an `action` or `rules` step goes on by `next`, not `on_rejected`, and an AI step or an accepter isn't refused for it. A3-10 still applies: a person approves the action even while the workflow is off, because it may be on again when the action runs. |
| **E2-4 · no `null` in a condition** (amends A3-4, A3 "Publishing", D7) | Publishing refuses `null` as the `value` of a `field` or `param` condition, and as an element of an `in` list: 422 `invalid_actions`, rule `null_comparison`, pointing at the `null`. `Check` refuses it, never `Parse`, so a stored document stays readable. S82 does the same for the conditions of rule sets. [Workflow conditions](#null-in-workflow-conditions-e2-4) get the rule too. |

### The limits A3-14 leaves out (E2-1)

| What | At most | Part of | Why |
|---|---|---|---|
| Criteria of one action | 64 single conditions, 8 levels, 16 in one `all` or `any` | Format | Shared with a workflow's `when`. Chosen, not measured |
| Values in one `in` list; ids in one `member_of` | 100 | Format | As above |
| Path in a `field` condition | 512 bytes | Format | As above |
| `enum` of an input | 25 values, only strings, numbers, booleans and `null` | Format | A list or object is compared again at each level of nesting: 2.0 to 2.6 s for one run |
| A number in `enum`, `minimum` or `maximum` | 32 characters, exponent from -32 to 32 | Format | The schema library reads both numbers again as exact fractions for each comparison: 57 s for one run |
| Paths of all values in one action's `params`, together | 65,536 bytes | Format | 105 s and 188 MB to parse one document of allowed size. An ordinary action has 4,000 to 6,000 bytes |
| The document | 64 levels of nesting, 128 bytes per member name | Format | Chosen, not measured |
| `title`, `description` of an action | 120 and 1,000 characters | Format | Chosen, not measured |
| Paths of all inputs of one run, together | 65,536 bytes | Run | 140 s for 1 MB of inputs. Leaves room for a list of about 4,700 values |
| A number in the inputs of a run | 32 characters, exponent from -32 to 32 | Run | As for `enum` |

The times are single runs without the limit, on developers' machines, so read them as orders of magnitude. With all limits, the slowest check of a run's inputs that I found took 0.8 to 1.4 s.

- **Why a format limit can't be lowered in `Parse`:** `Parse` also reads stored documents. One that no longer fits would make each of its actions answer 500. If new documents need a lower limit, it goes into `Check`.
- **Raising one takes two releases, as D14 does for new steps:** first `Parse` accepts more while `Check` still refuses it, then `Check` accepts it too. Otherwise a rollback would meet documents that the older program can't read. **This also covers parts that aren't built yet:** S81 moves the `not_available` refusal of `rule_sets`, `finished_states` and `paused_states` from `Parse` to `Check`, and S82 then removes it from `Check`. Each release is fully rolled out to the API and the workers before the next one.
- **The limits of a run** apply to every run, also from a workflow step or AI. Lowering one can refuse inputs that pass today, but every document stays readable. **For a workflow,** lowering one can make an `action` step whose inputs are fixed fail on every run, until the workflow is published again. S81 says which way out that step takes *([ADR-019-E3](ADR-019-E3-refused-action-and-rules-reads.md): `on_rejected`)*, and a lower limit follows D14's two releases.

### Who is checked on which version (E2-2)

| Who | Version check | What protects them from a change in between |
|---|---|---|
| **A person** running an action | 404, then **428 or 412**, then 403, inputs, criteria | `If-Match`. The save uses the version that the criteria were checked on, so a save in between gives 412 too |
| **A workflow step** (S81), **an AI step** when it runs its action (S40) | None. Nobody was looking at an older version | It locks the record first (A1-5), then checks, then saves that same version. A save in between has to wait. [**S81 must build this lock**](#the-lock-that-s81-must-build-e2-2) |
| **An accepter** (S40) | None. Accepting doesn't write the record | A3-7 checks the record as it is now, once on accepting and again when the step runs. If the ticket has changed so that the criteria fail, nothing is written |

#### The lock that S81 must build (E2-2)

Today's `update_record` step doesn't lock first: it reads the version, and if another save comes in between, it gets a version conflict and is tried again. That is safe, but it doesn't wait. The new steps do this instead:

1. Before the record is read for the criteria, lock it with `SELECT version FROM records WHERE tenant_id = $1 AND id = $2 FOR NO KEY UPDATE`, without a version in the condition. The pipeline's own lock (`lockRecordSQL`) names a version, so it would give a conflict and not a wait.
2. Check the criteria on that version, and save it as `ExpectedVersion`.
3. A version conflict that happens anyway stays retryable and never takes `on_rejected`.

`actionrun.Runner` can't be called for this as it is: it accepts only runs by a person and requires a version.

#### Notes on the order

- **428 and 412 before 403 give nothing away.** The person has passed step 1, so they can read the record, and its version with it.
- **Before step 1** come only, in this order, the `Idempotency-Key` (a used key gives the stored answer or 409) and the form of the body (400, 422). Neither depends on the record.

```mermaid
flowchart LR
  A["1. Readable?<br/>404"] --> V["Version, only for a person<br/>428, 412"] --> W["2. May write?<br/>403"] --> I["3. Inputs valid?<br/>422"] --> C["4. Criteria hold?<br/>422"] --> S["Save"]
```

**Rights (steps 1 and 2) stay as ADR-019 says.** An AI step is checked with its own account's rights, and an accepter with theirs. A workflow step skips both, because D5 checks no access rights for it; its criteria are its only gate.

### What a switched-off workflow means for a chain (E2-3)

- **The start isn't made up for.** Switching the workflow on again starts nothing by itself. Because nothing was claimed, a later action with the same cause can start it.
- **A repeated step doesn't start it either.** If a workflow step has saved and is tried again, it returns its stored way out and evaluates nothing (A3, "Which version runs").
- **At the same instant:** an action that read the switch just before it was turned off still starts the workflow. No lock is added.
- **`refused` holds two cases,** a loop that was stopped and a workflow that was off. Only the first has a `cascade_cycle` entry.

### `null` in workflow conditions (E2-4)

The comparison is shared, so workflows have the same trap in a trigger's `when`, a `condition` step and a `branch` step.

- **Built, in `main` since 2026-12-31 (TICK-1966, PR #1639):** publishing a workflow, its trial run (`dry_run`) and `draft:check` (the check of an unpublished one) refuse `null` there too, as the compared value or as an element of an `in` list. The rule is the same, `null_comparison`; publishing answers it with 422 `workflow_definition_invalid`.
- **Only publish and `draft:check` refuse it, never the parsing that the worker runs.** So versions published before keep running unchanged, but publishing such a workflow again is refused. A draft can still be saved with `null`.

**Why `null` is a trap:** an empty field, or an input that wasn't given, is missing from what a condition reads. A missing value equals nothing, not even `null`. So "assignee is not `null`" is true for a ticket without an assignee too: it looks like a safeguard and protects nothing. "Assignee is `null`" doesn't find such a ticket.

**Not affected:** `null` as the value of an edit still clears the field. `null` in an input's `enum`, or deeper inside a list or object value, is allowed.

## Rejected options

| Option | Why |
|---|---|
| **E2-1:** make A3-14 the full list | Each new limit would need an ADR change, and the two would drift apart. The page is next to the code and changes with it |
| **E2-2:** check 403 before 428 and 412 | It protects nothing, as the person can read the version anyway |
| **E2-2:** an accepter sends the version they saw | Any unrelated edit to the ticket would block accepting. The criteria say what must still be true |
| **E2-3:** refuse the action while its workflow is off | Switching a workflow off would then block changes to the ticket |
| **E2-3:** a workflow step takes `on_rejected` | That means "the criteria failed, nothing was saved". Here the record was saved |
| **E2-4:** treat a missing value as `null` | Workflows share the comparison, so workflows already published would behave differently |
| **E2-4:** refuse `null` in `Parse` | A stored document with `null` could no longer be read |

## Consequences

- **No code changes from this erratum.** S81 builds E2-2, with its lock, and E2-3 for the `action` step, and moves the `not_available` refusals (E2-1), and S82 lets administrators publish it. S82 builds E2-4 for rule sets, S40 builds E2-2 and E2-3 for AI, and TICK-1966 has built E2-4 for workflows.
- **An action can't yet require "someone is assigned" or "nobody is assigned".** A condition "is empty" can be added later without breaking a stored document. *Look again when* a customer needs it.

## Tests

**Evidence for what is built** (green in CI: S80 on PR #1617, TICK-1966 on PR #1639):

| Rule | Tests |
|---|---|
| E2-1 | `TestParseLimits`, `TestParseLimitsPointersOfParams`, `TestComparedNumbersAreSmall`, `TestEnumsHoldScalarsOnly`, `TestValidateInputsLimitsPointers` (`internal/entityactions`), `TestParseAcceptsLimits` (`internal/condition`), `TestPutActionsLimits` |
| E2-2 | `TestActionRefusalsWriteNothing`, `TestActionNeedsEveryWriteRight`, `TestActionLosingARaceIsStale` |
| E2-3 | `TestActionSkipsAWorkflowThatIsSwitchedOff`: 200, no claim, no `cascade_cycle` entry, the other workflow starts, and after switching on it starts for the same cause |
| E2-4 | `TestPutActionsChecksTheDocument`; the `null` cases in `internal/entityactions/run_test.go` |
| E2-4, workflows | `TestCheckNullComparison`; `TestWorkflowCheckAndPublishSayTheSame`: publish and `draft:check` give the same answer and write nothing; `TestWorkflowStoredVersionThatComparesWithNull`: a stored version still loads, starts and chooses its steps as before (tested without Temporal), and publishing it again is refused |

**To add in the stories that build the rest:**

| # | Proves | Story |
|---|---|---|
| E2-T1 | An `action` step whose action starts a switched-off workflow saves, goes on by `next`, claims nothing and leaves no `cascade_cycle` entry. After a crash and a retry with the workflow switched on, it is still not started | S81 |
| E2-T2 | Another save commits while an `action` step waits for the record's lock: the step checks its criteria on the new version. If they hold, both changes are kept; if not, it takes `on_rejected` and writes nothing | S81 |
| E2-T3 | A person accepts after an unrelated edit to the ticket: accepted. After an edit that makes the criteria fail: 422 and no signal | S40 |
| E2-T4 | An accepted action whose workflow is off: the record is saved, and nothing starts. Proposed while the workflow is off: it still becomes a suggestion, although it would start nothing | S40 |
| E2-T5 | A person who may read a record but not write it gets 428 without `If-Match` and 412 with an old one, and 403 only with the current one. **The order is built but no test holds it:** with the two checks swapped, today's tests would still pass | S81, whose `action` step changes the same function |
| E2-T6 | A rule set with `null` in a condition: 422 `invalid_actions`, `null_comparison`, nothing written | S82 |

### API test scenarios

No new operation. Two get cases beyond A3's list. All are built, and tested except the first (E2-T5):

| Operation | Scenarios |
|---|---|
| `POST /api/v1/records/{entity}/{id}/actions/{key}` | 428 without `If-Match` and 412 stale, also for a caller who may read but not write; 404, not 428, for a record the caller can't read; 200 with a switched-off workflow. Replay writes once and another tenant's record is 404, as in A3 |
| `PUT /api/v1/entity-types/{key}/actions` | 422 `null_comparison` for `field` and `param`, with `eq`, `ne` and `in`, also under `not`; the same with `dry_run=true`; nothing written |

## Invariant check (ADR-001)

| Inv. | Result |
|---|---|
| I1 · tenants apart | Holds. No rule reads across tenants. E2-1 limits what one tenant's document costs the others on the same server |
| I5 · one access check | Holds. E2-2 moves no right, and 404 still comes first |
| I7 · nothing twice | Holds. The idempotency key is checked before everything else |
| I9 · loops end | Holds. A workflow that is off isn't claimed because it doesn't run. Every start that happens is still claimed |
| I4 · one write pipeline | Holds. Every save still names the version its checks were made on. For a person that is the version they sent; for a step it is the one read under the lock |
| I2, I3, I6, I8 | Not touched |

## Competitive Gate (ADR-008)

**Result:** N/A. It records built behaviour and adds no capability that a customer compares. A3's result stands.

## Residual risk

| Id | Risk | Rating | Owner | Look again when |
|---|---|---|---|---|
| `AR-TICK-1964-01` | Nobody is told that a workflow was skipped because it is off. The answer doesn't say so, and no API route shows `refused`. An administrator can see only that the workflow is off | Low | Technical Lead | The first screen that runs actions is designed, or a customer reports a workflow that "didn't run" |
