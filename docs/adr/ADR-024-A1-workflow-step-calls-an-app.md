---
type: adr-amendment
id: ADR-024-A1
title: "Amendment A1 to ADR-024: a workflow step can call an installed app, waits for it, and never repeats a call that may have gone out"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1738)
issue: TICK-1738
rfc: RFC-056 rev 1 (docs/adr/ADR-024/A1/rfc/RFC-056-workflow-step-calls-an-app.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D6 (one more fence rule), D9 (retry), D11 (stop), D15 (a fourth port); [[ADR-024-E1-stop-ends-agent-run]] E1-1 to E1-4 (closing a run also closes its app execution); [[ADR-026-apps-platform]] D2, D7a, D14, D16, D17, D24, its rights and the lock order of every place that closes an execution"
evidence: "docs/adr/ADR-024/A1/spikes/ (PostgreSQL 16.10; a model of the fence); docs/adr/ADR-024/A1/critique/"
deciders: "Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer and Postgres & Data Modeling Specialist (round 1 CHANGES, re-check APPROVE). Nothing was left for the CTO to rule on"
---

# ADR-024 amendment A1: a workflow step that calls an app

**Status: ACCEPTED, 2026-12-26**, by the Solution Architect, after the comprehension check. Nothing is built yet. The Technical Architect, the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist approved RFC-056 rev 1. Their last points are written in below.

> **Erratum [ADR-024-E2](ADR-024-E2-late-attempts-the-fence-accepts.md) (ACCEPTED 2026-12-28).** A walk that books the call always saves the `run_app` step, also when the app can't start, and the condition that accepts it is corrected. A1-4, A1-10b, "The fence and the locks", "When the app changes" and CI-W10 are changed below.

> **Erratum [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) (ACCEPTED 2026-12-28).** A repeated walk returns the step that it saved first, so a booked call always belongs to the branch the run took. A1-4, A1-9, "The fence and the locks" and CI-W10 are changed below.

**What changes:** an administrator can add a step to a workflow (a series of automatic steps for a ticket) that uses an installed app (a small program that a customer adds to our product), for example "Create a Jira issue" (Jira is a tool for tracking work). The workflow waits for the app and goes on by how it ended: done, failed, no answer in time, or "we can't tell whether it happened".
**Why:** as designed so far, a workflow can only change our own records. An administrator can't say "after approval, create the Jira issue, then wait two days".
**What you'll see when it's done:** "Create a Jira issue" is in the workflow builder's list of steps. After an approval the issue appears in Jira once, the app writes its number to a field of the ticket, and the next step can use it. That needs an app that a customer's administrator has installed, with permission to change tickets and with its access to Jira set up. If the line to Jira breaks at the wrong moment, the ticket takes the path that you drew for "unknown", and we don't send the request again.
**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view; **[E1](ADR-024-E1-stop-ends-agent-run.md)** = its erratum: a stop also ends AI agents. **[ADR-026](ADR-026-apps-platform.md)** = the apps platform; **RFC-052** = its proposal. **[ADR-023-A1](ADR-023-A1-connections.md)** = connections. **[ADR-025](ADR-025-app-principal-and-scoped-tokens.md)** = accounts of apps. **[ADR-012](ADR-012-ai-in-workflows.md)** = AI steps; its erratum **[E5](ADR-012-E5-deadlines-and-retry-spacing.md)** = deadlines, and the check of our workers before a new step may be published. **[ADR-001](ADR-001-platform-blueprint.md)** = the ground rules **I1 to I9**; its amendment **[A5](ADR-001-A5-i9-cycle-suppress-start.md)** = loops. D*n* with a document's name is that document's decision; without a name it is ADR-024's. **A1-*n*** = a decision here; it is S1 to S12 in the proposal, **[RFC-056](ADR-024/A1/rfc/RFC-056-workflow-step-calls-an-app.md)**. **CI-W*n*** = its tests. **SP-1** = ADR-026's measurement of what apps add to a ticket save. Two stories: **S87** = the builder's screens, **S94** = apps use connections. None of this is built yet: not the builder, not apps, not connections. **Stitch** = our screen design tool.
- **Tenant** = one customer. **Run** = one execution of a workflow for one record. **Interpreter** = our workflow in **Temporal**, the workflow engine, that executes it. **`NextStep`** = its activity that reads the database and says what comes next; one such call is a **walk**, and its answer a **directive**. **Position** = the step a run is on, saved in **`workflow_ref`**, one row per run. **Fence** = the check that refuses a late write of the position. **Way out** = the edge by which a run leaves a step. **Continue-as-new** = Temporal's restart of a long run with a short history. **Guard** = our check of what may enter that history. **Port** = an interface through which code reaches something outside itself. The interpreter has three: read records, write records, load definitions. The **connector port** is the one to outside systems.
- **Manifest** = an app's description of what it needs. **Installation** = an app switched on for a tenant, with its own account. **Handler** = one function of an app; the manifest lists the **results** it can end with, such as `created`. **Execution** = one run of a handler, retries included: one row in **`app_execution`**. **Engine** = the separate program that runs app code. **Slot** = the right to run one execution; it has a **lease** of 45 s that must be renewed. **`nava-worker`** = our service that does the work.
- **Connection** = an outside system set up for an app, with its allowed **operations**: `repeatable`, `keyed` (the outside system recognises a repeat) or `once` (sent at most once). **Call row** = our note that a `once` call is about to be sent: `started`, `not_sent` or `done`; kept 7 days. **`kv`** = an app's small private store.
- **Outbox** = the table that books follow-up work. **Relay** = the process that hands it to Temporal, as a start or as a **signal** that wakes a run. **Origin**, **depth** = the change that began a chain of automatic changes, and the chain's length. **`loop_held`** = ADR-026's stop after 20 executions of one handler on one record in an hour.
- **Mask** = the fields an account may not see. **`records:read`**, **`records:write`** = an app's permissions on tickets. **Two-person rule** = the tenant setting under which wider access needs a second admin. **`nava_app`**, **`nava_worker`** = the database roles of our API and of our worker. **`draft:check`** = the builder's check before publishing.

> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** A1-10b: an AI step on any path from the start counts as a branch that looks at every field, and so does a condition on `applied`.

> **Invariants source.** The project description is empty, so it defines no invariants and a check against them is **incomplete**. The check against ADR-001 I1 to I9 was done instead: all hold. Limits on I7 (nothing happens twice): an operation wrongly declared `keyed` or `repeatable` can still act twice, as before.

**What is normative.** This file, plus RFC-056 §3 (the decisions in full, the `request` handler's example and requirements, S9's and "When the app changes" tables), §4 (tables, rights, lock order, API scenarios) and §9 (tests). Where they differ, this file wins. **Points added after rev 1 are marked ▲.**

## Decision

| # | Decision |
|---|---|
| **A1-1 · one step type, `run_app`** | The step names an app, one of its handlers, inputs, a time limit and its ways out. It never names a connection. The manifest must offer the handler to workflows (`on.workflow`), for the workflow's own record type, and the app must have `records:read`. |
| **A1-2 · a handler without code** | New runtime `request`: a form in the manifest with one operation, a template for the body, and which parts of the answer go into which record fields. `nava-worker` runs it as the app's account. It has no branches, loops or expressions, so it isn't tenant code (ADR-023 D9) and needs no engine. It takes a lease from a second pool of slots, `form`, with 5 places per tenant (a proposal, not measured). If all are taken, the execution waits; its time limit keeps running. |
| **A1-3 · the interpreter calls nothing** | It gets a fourth port, `AppCalls`, which only books, reads and closes executions. The app's execution makes the call, through the connector port, as D15 demands. |
| **A1-4 · booked once** | `NextStep` inserts the execution and its outbox row in the transaction that **moves** the position to this step. `UNIQUE (tenant_id, run_id, step_id)`. If the position is already here and the row is gone, it was purged: the run fails with `app_result_expired`, and nothing is sent. Whether the transaction moves the position is read from the `workflow_ref` row, locked `FOR UPDATE` in that same transaction, before the update *(ADR-024-E2)*. A repeat of a walk that has saved this step gets its answer from the stored execution: that row's signal id and `due_at`, never new ones. If the row is gone, the same holds: `app_result_expired`, and nothing is booked *(ADR-024-E3)*. |
| **A1-5 · signals wake, rows decide** | Every transaction that closes the execution books a signal. On the signal, or at `due_at`, the interpreter asks the read-only activity `AppWaitState`: `closed`, `due` (time is up), `missing` (purged) or `wait`. Only on the first three does it call `NextStep`, and that walk leaves the step or fails the run. The time limit is 1 minute to 2 days, 24 hours if not set. |
| **A1-6 · ways out** | The first that applies: `loop_held` fails the run; **`on_unknown`**, if a `once` call was started and no answer was saved (a `keyed` or `repeatable` call without an answer is simply sent again, up to ADR-026's five attempts); the result's own edge or `next`; `on_timeout`; `on_failed`. **Publish refuses a step without `on_unknown`.** Without `on_timeout` or `on_failed`, the run fails there. The worker decides this, not the app. |
| **A1-7 · no execution outlives its step** | When time is up, `NextStep` closes the execution while it moves the run on. ADR-026 D14 then refuses every further request. |
| **A1-8 · stop** | Whatever closes a run closes its execution, in one transaction. No new request starts. One already sent can't be taken back, and one `keyed` or `repeatable` call that had passed its check can still go out. The run page and the stop dialog say so. |
| **A1-9 · retry** | Never repeats what may have happened: [table below](#retry-a1-9). |
| **A1-10 · what may be sent** | The step hands over the record's id and inputs, no field values. The app reads the record as its own account, so what an admin allowed that account is the limit: its permissions, the access rules that name it, and its mask. An app without such a rule reads nothing. Each input is a choice from a closed list in the approved manifest, never free text. A second admin approved that manifest if the two-person rule is on. So publishing the workflow needs none. |
| **A1-10a · who sees the result** | A reader from whom any field of the record type is hidden sees that the step was reached, then "Further steps hidden": not the way out, the failure code, `may_have_sent` or why Retry is refused. The app's list of executions leaves such rows out too. |
| **A1-10b · the app is a reader of the path** | Before booking, `NextStep` checks as the app's account that it can read the record, and that no **branch** on any path from the start to this step looks at a field hidden from it. The workflow's trigger counts too, and so do the workflows that started this one. An AI step on such a path, or a condition on `applied`, counts as a branch that looks at every field *(ADR-012-A3)*. ▲ **"Can read" includes that the installation still has `records:read` at that moment.** Otherwise the execution is stored closed with the code `choice_hidden_from_app`, nothing is sent, and the run leaves by `on_failed` *(ADR-024-E2)*. |
| **A1-11 · the answer** | What later steps need, the app writes to the record. There are no step outputs. Temporal's history gets ids and `due_at`, the step log ids and fixed codes. |
| **A1-12 · loops** | An execution carries the run's origin and is one deeper. The signal back doesn't change the run's own depth, so several app steps in a row are fine. ADR-026's limit of 20 an hour counts starts by events and by workflows together. |

### Retry (A1-9)

As ADR-024 D9 says, **Retry** starts a new run at the failed step, once per failed run. So the new run may book its own execution.

**Which step that is** *(ADR-024-E3)*: if the failed walk had already saved a step, Retry starts at that **saved** step, and the table below applies to the saved step's execution. SQL: E3-5 in [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md). A new booking runs the whole check of A1-10b again.

`app_execution.acted` is set before the first record or `kv` write and before the first `keyed` or `repeatable` call other than GET or HEAD, and when a `once` call gets its answer. ▲ **Closing by the worker**, also when time is up, sets it too if an answer is missing; a stop can't, and needn't, because a stopped run can't be retried. A database trigger refuses to set it back.

| The failed run's execution for this step | Retry |
|---|---|
| None, and the run never got here | As D9 says |
| Ended normally or unknown; only our own next walk failed | The new run takes that execution over and leaves by its way out, `on_unknown` included. Nothing is called |
| Failed or timed out, nothing done | The new run books a new one |
| Failed or timed out, `acted` | 409 `not_retryable`, reason `app_may_have_acted` |
| Purged | 409 `not_retryable` |

### The missing answer (A1-6) ▲

`app_execution.unanswered` says whether a `once` call is still without an answer. Call rows are purged after 7 days, so nothing reads them for this once the execution is closed. In each transaction that claims a call or stores its result, in this order: **lock the execution `FOR UPDATE`, change the call row, then recompute `unanswered` in a later statement.**

### The fence and the locks

- **Waiting makes no walks.** A continue-as-new during the wait goes back to `AppWaitState`, never to `NextStep`.
- ▲ **A `NextStep` without this step's signal id never leaves a `run_app` step.** The interpreter passes that id, the execution's, only after `AppWaitState` has said to go on. Without it, the walk books, or it returns the directive `app_wait`.
- **A booking walk always saves the `run_app` step,** and never takes a way out itself *(ADR-024-E2)*. If the app can't start, it stores an execution that is already closed, with its code, and nothing is sent. The leaving walk then takes `on_failed`. A repeat uses the stored execution, even if the app could start by now.
- **A booking walk that starts at the `run_app` step** is accepted only if there is no saved position, or the saved step is the one it came from (`from_step_id`), or it is this step. A save of any other step is refused. D6's third rule (a repeat of the same walk is accepted if it was scheduled later) doesn't apply to it. D6's exception does: an equal scheduled time with a lower attempt is refused. This holds however the run got here: as its first step, by a retry, or from another step. SQL: E2-3 in [ADR-024-E2](ADR-024-E2-late-attempts-the-fence-accepts.md).
- **A walk that starts at a condition and ends at the `run_app` step** keeps D6's rules for its first save. **A repeat doesn't choose again** *(ADR-024-E3)*: it returns the step that was saved first and writes nothing. `NextStep` looks for that twice, before it reads the ticket and again under the lock on `workflow_ref`. SQL: E3-2 in [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md).
- **Lock order:** record, the run's `workflow_ref` row, its AI agents' rows, the execution. It binds **every** place that closes such an execution, those in ADR-026 included (its D12, D13, D13a, D14). `NextStep` locks the record first, `FOR SHARE`, if the definition has a step that waits for a change of the record, because a ticket save locks the record and then the run.

```mermaid
sequenceDiagram
  participant I as Interpreter
  participant D as PostgreSQL
  participant A as nava-worker (app)
  participant X as Outside system
  I->>D: NextStep: move to the step, book the execution
  Note over I: waits for the signal, or until due_at
  A->>X: call through the connection
  X-->>A: answer
  A->>D: write the number to the record, as the app
  A->>D: close the execution, book the signal
  I->>D: AppWaitState: closed
  I->>D: NextStep: choose the way out
```

### When the app changes

A workflow is tied to the **installation**, in the new table `workflow_app_use`, but not to an app version.

| Event | Effect |
|---|---|
| Switched off, removed, or its connector switched off | Never refused; the dialog lists the workflows. A run that arrives stores a closed execution, sends nothing, and leaves by `on_failed` at once |
| Upgrade that removes the handler, changes its record type or drops an input value in use | Refused, 409 `workflow_uses_handler`, if a switched-on workflow uses it. Switching a workflow on makes the same check |
| Any other upgrade | New executions use it. Open ones keep their version |
| Installed again after removal | A new installation. The workflow must be published again |

### The form

`GET /workflow-step-types` returns one entry per handler that workflows may call: label, a JSON Schema for the inputs, and the results. `draft:check` gains codes for a missing way out, an unknown app or input, and a branch hidden from the app (RFC-056 §3).

## Consequences

- **Order of work:** first the step with `request` handlers, which needs no engine; then handlers with code. It waits for S87, S94's call path and ADR-026's tables. The Technical Lead decides in the plan whether it may come before the engine.
- **Two releases:** workers learn `app_wait` and `AppWaitState` first. Publishing opens one release later, behind E5's check that every running worker knows the new step.
- **Three new columns that ADR-026's tables should get from the start** if they aren't built yet: `acted`, `unanswered` on `app_execution`, `pool` on `app_engine_slot`, the table of slots. SP-1 should include them.
- **Main trade-off:** a run that failed after the app did something can't be retried with a click. The author has to draw what happens then.
- **Screens to design in Stitch** (UX Design Lead, before any frontend task): add a step; the step's form; the step on canvas and outline; run page; stop dialog; the workflow list's warning; and in the app's screens, the workflows that use it and the approver's view of a `request` handler with every input value. Details: RFC-056 §10.

## Tests and API scenarios

CI-W1 to CI-W11 are in RFC-056 §9, the API scenarios per operation in §4. ▲ Added:

| # | Test |
|---|---|
| **CI-W6** | `records:read` is removed from the app while the access rule stays: nothing is sent |
| **CI-W10** | A booking walk that is scheduled again after a suspension: accepted. A late attempt of it from before the suspension, while the run is still at the step: the position stays, nothing is booked again. **And the five cases (a) to (e) of ADR-024-E2, and (f) to (k) of ADR-024-E3** |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | A run that failed after the app did something can't be retried | Solution Architect | Second complaint |
| **R2** | An app that looked up the real outcome still ends in `on_unknown` | Solution Architect | An app does such a lookup |
| **R3** | Many agents may not see what follows an app step, because one hidden field hides it | UX Design Lead | Tenants report missing results |
| **R4** | In two steps a hidden value can still leave: one workflow copies it into a field that the app may see, a second one sends that field. It needs an app that may read these records, which takes a second admin while the two-person rule is on, and leaves an audited change on the ticket | Security & Multi-Tenancy Reviewer | A tenant asks for a warning, or fields get confidentiality levels |
| **R5** | A big import can push app steps past a short time limit: at 1 s each, about 3,600 executions an hour per tenant (calculated) | Technical Lead | `app_timeout` above 1% of app steps |
| **R6** | After a stop or `on_unknown`, nobody is told when a late answer arrives | Solution Architect | An admin asks for it |
| **R7** | A result can say something about another record that the app read | Security & Multi-Tenancy Reviewer | A tenant treats results as confidential |
| **R8** | An app with a mask can't be used after a branch on a field it may not see, even with no harm meant | Solution Architect | Tenants ask for it |

They are in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-1738-01 to -08. Security accepted R4 and R7 as owner.

**Evidence:** the policy, the unique key, `acted`'s and `unanswered`'s rights and both purge faults were tested on PostgreSQL 16.10; the fence rules in a model ([spikes](ADR-024/A1/spikes/README.md)). **Not verified:** the lock order (CI-W4), the `form` pool, A1-10b on a real definition, and the time that the columns add to a ticket save (SP-1).

## Rejected options

RFC-056 §5 has all of them. The ones that matter most:

| Option | Why |
|---|---|
| The step names a connection's operation, with the field mapping in the workflow (runner-up) | The mapping decides what leaves, so every publish would need a second admin. And a connection belongs to one app: whose account would the step use? |
| Only handlers with code | "Create a Jira issue" would need programming, and would wait for the engine |
| Free-text inputs | The author could redirect approved data. Trigger: a real need, then with a second admin at publish |
| Step outputs kept by the workflow | A second store of ticket content, with its own masks, purge and export |
| Retry with a warning | It asks a person to decide what we can't show them |
| A second admin for each publish | Safe too, but every later edit of a branch would wait for a second person |
| Refuse to switch off an app in use | It would delay an emergency stop |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SF-02
1. **Axis moved:** X2 (change cost), not measured: using another system in a workflow goes from "not possible" to one step and one publish.
2. **Pain points:** avoids CP-FW-02 (shallow workflow customisation), because a workflow can act in other systems without code. Risks repeating CP-SF-02 (governor limits): 10 app steps per workflow, 5 `request` executions at a time and 20 an hour per record are the same for everyone and published, but not measured. Owner: Solution Architect. Revisit with SP-1, or when a pilot tenant hits a limit.
3. **Measured by:** CI-W1, CI-W8, CI-W11 (planned).
4. **Parity:** I1 to I9 unchanged.
