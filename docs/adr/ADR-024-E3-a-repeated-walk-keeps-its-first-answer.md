---
type: adr-erratum
id: ADR-024-E3
title: "Erratum E3 to ADR-024: a repeated walk keeps the answer that it saved first, so an app never acts for a branch the run didn't take"
status: ACCEPTED
date: 2026-12-28
accepted: 2026-12-28 (Solution Architect verdict, TICK-1892)
issue: TICK-1892
rfc: RFC-061 (docs/adr/ADR-024/E3/rfc/RFC-061-a-repeated-walk-keeps-its-first-answer.md)
supersedes: none
amends: "[[ADR-024-A1-workflow-step-calls-an-app]] A1-4, A1-9, 'The fence and the locks' and CI-W10; [[ADR-024-workflow-builder-and-run-view]] D6 (a check before the fence), D9 (where a retry starts) and CI-11; [[ADR-024-E2-late-attempts-the-fence-accepts]] E2-3 (a walk that starts at a condition), its third case, and E2-R1"
evidence: "docs/adr/ADR-024/E3/spikes/README.md; docs/adr/ADR-024/E3/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 APPROVE WITH CHANGES); Security & Multi-Tenancy Reviewer (round 1 APPROVE); CTO (no second round; all nine points go in)"
---

# ADR-024 erratum E3: a repeated walk keeps the answer that it saved first

**Status: ACCEPTED, 2026-12-28,** by the Solution Architect, after the comprehension check. Both reviewers approved RFC-061 with nothing blocking, the Technical Architect on condition of four changes. Those and the Security reviewer's five points are written in below.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I7 (nothing happens twice) is broken by the design as it stands, and holds with this change.

**What changes:** a workflow (a series of automatic steps on a ticket) chooses its next step and stores the choice. If that work has to be repeated, it now returns the stored choice. Until now it would have chosen again.
**Why:** the message that tells the workflow which path was chosen can get lost. If somebody edits the ticket meanwhile, the second try can choose the other path. By then an app (a small program that a customer adds to our product) may already have been asked to act for the first path, so it does something that the workflow didn't decide.
**What you'll see when it's done:** nothing on screen, because steps that call an app aren't built yet. A test drops an answer on purpose, edits the ticket, and shows that the workflow and the app follow the same path.
**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view; **D6** = its rule for saving, **D9** = Retry. **[A1](ADR-024-A1-workflow-step-calls-an-app.md)** = its amendment for steps that call an app: **A1-4** = the call is booked once, **A1-8** = whatever closes a run closes its call, **A1-9** = the table of what Retry does, **A1-10b** = the check that the app may know which path was taken. **[E2](ADR-024-E2-late-attempts-the-fence-accepts.md)** = its erratum on late attempts: **E2-3** = the rule for a booking walk that starts at the app step, **E2-R1** = its accepted risk: a healthy run fails if a computer's clock is set back by more than a suspension lasted (AR-TICK-1891-01 in our [register](../security/accepted-risks.md)). **[ADR-026](ADR-026-apps-platform.md)** = the apps platform. **[ADR-021](ADR-021-customer-pods.md)** = moving a customer to another copy of the platform. **RFC-061** = [the proposal for this erratum](ADR-024/E3/rfc/RFC-061-a-repeated-walk-keeps-its-first-answer.md). **E3-*n*** = a decision here, **E3-R*n*** = a risk.
- **Record** = a ticket, or another item that a workflow runs on. **Run** = one execution of a workflow for one record. **Definition** = the workflow as an administrator drew it; **publish** stores it as a new **version**. **Temporal** = our workflow engine. **`workflow_ref`** = our table with one row per run. **Position** = the step a run is on, saved there in `step_id`. **Walk** = one logical call of the activity `NextStep`, which chooses the next step and saves it; its answer is a **directive**. A walk **begins** at one step, passes conditions, and **saves** a step. **Attempt** = one try of a walk. **Late attempt** = one that Temporal has given up on, but whose save still arrives; also called a dead attempt.
- **Repeat** = any attempt of a walk after one of its attempts has saved. After a **suspension** (a customer's work is paused) Temporal schedules the same walk as a new activity; that is a repeat too. **Continue-as-new** = a long run starting again under the same id with a short history.
- **`walk_step_id`** = the column with the step where the walk that saved last began. **`from_step_id`** = the step that a walk comes from; the first walk of a run, and the first after a continue-as-new, has none. In SQL, `$from` and `$walk` are the arriving attempt's `from_step_id` and first step. **`failed_step_id`** = the step where the work that failed the run began.
- **Fence** = D6's condition that refuses outdated saves. Its **three rows** accept: (1) nothing saved yet; (2) the saved step is the one this walk comes from or, if it comes from none, begins at; (3) the same walk again, not older by the clock.
- **`run_app`** = the step that calls an app. **Execution** = the stored row of one call, in `app_execution`; closed ones are purged (deleted) after a time. **Booking walk** = the walk that saves this step and stores the execution. **Leaving walk** = the later one that moves on. **`on_failed`** = the path that a run takes if the app failed or can't start. **Signal id**, **`due_at`** = what the run waits for, and until when; both belong to the execution. **`app_wait`** = the directive to wait for the app. **`app_result_expired`** = A1's failure code for a run whose execution is gone.
- **Access rule** = what lets an app read tickets at all; without one it can read none. **Hidden field** = a field that an app may not see on a ticket that it can read. **Template** = the form of the request that an app sends; **input** = a value that the workflow's author chose for it.
- **CI-11**, **CI-W10** = planned tests of the fence, for ordinary steps and for `run_app`. **TICK-1589** = the task that builds the fence and the saved position; its code is on a branch, not on `main`. **TICK-1843**, **TICK-1844**, **TICK-1752** = tasks that build the booking; stop and Retry for app steps; and the function that starts an app.

## Decision

| # | Decision |
|---|---|
| **E3-1 · the first save stands** | If this walk has saved already, `NextStep` returns the directive of the **saved** step. It writes nothing: no position, no execution, no entry in the run's step log. |
| **E3-2 · how a walk knows** | The saved step isn't where this walk comes from, **and** the walk that saved it began where this one begins. No new column, no clock, no attempt number, no change to workflow code. [SQL](#the-check-e3-2) |
| **E3-3 · a saved `run_app` step** | **The answer is built from the stored execution, and only from it:** `app_wait` with that row's signal id and `due_at`, never computed again. This is the row that A1-4 names: the run's own, or the one that a retry took over from the failed run (A1-9). This holds for every walk that finds the run at this step already, recognised by E3-2 or not. **If the row is gone, the run fails with `app_result_expired` and books nothing.** The run is then closed as failed in the usual way. |
| **E3-4 · two looks, in this order** | (1) Is the customer suspended? Then refuse the attempt, and the run waits until the customer is active again, as before. (2) Load the workflow's version for the verified tenant (the customer that our worker guard has confirmed for this activity). (3) **First look,** without a lock. (4) Only then read the ticket and choose. (5) **Second look,** in the save's transaction, on the `workflow_ref` row locked `FOR UPDATE`: before anything is written, and before "the record has moved" is reported. **Both looks compare the tenant with the verified one,** as the save does, besides row-level security. That comparison is in the code before the query, so the SQL below doesn't show it. The lock order stays: record, then run. |
| **E3-5 · where Retry starts** | If the failed walk had saved, Retry starts at the step it **saved**; otherwise at the failed step, as D9 says. [SQL](#where-retry-starts-e3-5), decided from the closed row alone. A1-9's table then applies to the execution of the step where Retry starts: if the app ended normally, or we can't tell, the new run takes that execution over; if it failed and had done nothing, a new one is booked; if it may have acted, or the row is purged, Retry is refused. **If that books a new execution, the whole A1-10b check runs again,** over every path from the workflow's start. |
| **E3-6 · where it ships** | E3-1 to E3-4 in TICK-1843, before the first real booking; E3-5 in TICK-1844. **The fence's `WHERE` doesn't change,** so TICK-1589 carries on. `run_app` can't be published until every worker knows it (A1, "Two releases"), so no older worker can meet a booked call. |

### The check (E3-2)

```sql
-- true: answer with step_id and write nothing
closed_at IS NULL AND walk_step_id = $walk AND step_id <> COALESCE($from, $walk)
```

```mermaid
flowchart TD
  A["NextStep attempt"] --> S["Suspended? Load the version"]
  S --> B{"Has this walk saved?<br/>(first look)"}
  B -- yes --> R["Answer with the saved step,<br/>write nothing"]
  B -- no --> C["Read the ticket, choose a step"]
  C --> D["Lock the record if needed, then the run"]
  D --> E{"Has this walk saved?<br/>(second look)"}
  E -- yes --> R
  E -- no --> F["The fence as before:<br/>save and book, or refuse"]
```

For an attempt that the run still waits for, this is true only if its walk has saved already. The table below has the cases that look alike.

**Why a first save is never taken for a repeat.** Before a walk's first save, there are three possibilities: nothing is saved (a run's first walk), the saved step is the one it comes from, or, after a continue-as-new, the one it begins at. The check is false for all three. Definitions have no loops, so no other walk begins at the same step. **Publish refuses a loop, and so does the worker** each time it loads a version (`internal/workflowdefs/reader.go`, through `def.Parse` and `cycle()`).

| Could be mistaken | What happens |
|---|---|
| The first walk after a continue-as-new; E2's first two cases (a late attempt of a walk without `$from` that begins and ends at the saved step) | They have no `$from` and begin at the saved step, so the check is false. As before |
| E2's third case (a late attempt of a walk that came from another step, after a continue-as-new whose clock was set back) | It **is** a repeat. It now writes nothing at all; before, it changed two columns |
| A late booking attempt after the run has left the app step | If the leaving walk was the last to save, it looks like a repeat of that walk and writes nothing. Otherwise the fence refuses it (E2-3). Nobody waits for its answer |
| A repeat that begins and ends at the same step | Not recognised, and needn't be: it can't choose. For `run_app`, E2-3 accepts its save, and E3-3 gives the answer |
| A run started by Retry | It has a row of its own with nothing saved, so it decides afresh. That is why E3-5 is needed |

**If the app already has the call** when the repeat arrives, nothing special happens: the run waits for that call, as it would have if the answer had arrived.

**The fence's third row** never decides alone any more: a repeat that E3-2 doesn't recognise finds the step it comes from or begins at, which is row 2. The third row stays as a second safeguard.

### Where Retry starts (E3-5)

```sql
CASE WHEN walk_step_id = failed_step_id AND step_id IS DISTINCT FROM failed_step_id
     THEN step_id          -- the failed walk had saved
     ELSE failed_step_id   -- it hadn't; or no walk failed, but a write (`ApplyStep`) or a wait at the saved step
END
```

Without this, a run whose walk booked a call and then failed would be retried at the condition. A1-9 would find no execution for that step and allow it, and the app could be called twice. E3-1 alone doesn't prevent that, because a walk can save and then still fail, for example if the database fails during the rest of its ten tries (`ActivityMaxAttempts`). That is rare, and E3-5 covers it.

## Consequences

- **Two failures of healthy runs go away.** *First,* E2-R1 closes when TICK-1843 ships, because a repeat doesn't depend on the clock. Until then, AR-TICK-1891-01 stays open.
  *Second,* a run no longer fails if the ticket can't be read when the repeat comes. That has a cost: E3-R3.
- **Other effects of the same transaction are covered too.** Only the app call had the real problem. A wait for a change of the ticket had a small one: its signal could wake a later wait too early. AI agent steps don't have it, because a second activity starts the agent after the answer has arrived.
- **Cost:** one more read of `workflow_ref` by its key, in a transaction of its own, per `NextStep` attempt. Not measured. The Technical Architect finds it worth it, because the alternative is a path that runs only after a failure.
- **Not verified:** the real booking, which isn't built; Retry; a move to another copy of the platform, which restarts at the saved step. By reading, that is like a continue-as-new.

## Tests

| Test | Gains | Task |
|---|---|---|
| **CI-W10,** with the real booking | **(f)** The answer is lost, then the ticket is edited: exactly one execution, on the branch the run took. Also with an app on both branches; after a suspension; with the clock set back; for a late attempt; and after a leaving walk that passes a condition to a second app step. **Without E3-1 it must fail.** **(g)** The answer is lost, then the app's access rule is removed before its call starts: nothing is sent, also if the template uses only inputs and no ticket field, because the app reads the ticket when it starts and can't. **(h)** The app has finished before the repeat arrives. **(i)** The execution is purged before the repeat arrives: `app_result_expired`, nothing booked. **(j)** The repeat's signal id and `due_at` are the stored ones. **(k)** The ticket is gone when the repeat arrives: the run goes on, and an app that hasn't started sends nothing | TICK-1843 |
| **CI-11** | Eight expectations change ([list](ADR-024/E3/spikes/interpreter.output.txt), last part): six dead attempts are told that their walk has saved already, instead of being refused as late, and E2's third case (two rows) writes nothing. The first walk after a continue-as-new isn't taken for a repeat. Two attempts at once that saw different branches | TICK-1843 |
| **Order and tenant (E3-4)** | A suspended customer's repeat is held before the first look ([the reviewer's test](ADR-024/E3/spikes/rfc061_hold_test.go.txt)). Both looks refuse a tenant other than the verified one | TICK-1843 |
| **The early wake** | The saved step waits for a change of the ticket, and the edit's signal arrives before the repeat: that step wakes once, on that signal | TICK-1843 |
| **Statement count** | The first look adds one statement and one transaction to a `NextStep` attempt, and nothing more | TICK-1843 |
| **A clean CI run** | `internal/workflow/interp` and the test with two attempts at once pass in CI before the merge. In the experiments the second one once ended after 26 s without a message. **The PR must explain that;** a deadlock would point to E3-4's lock order | TICK-1843 |
| **No loops** | The tests that refuse a loop, at publish and in the worker, name this erratum | TICK-1843 |
| **Retry (E3-5)** | The failed walk had booked a call: Retry starts at the app step, and A1-9's table decides. It hadn't saved: Retry starts at the condition. A new booking is refused if a path is hidden from the app by then | TICK-1844 |
| **Move** | A run restarted at its saved step isn't taken for a repeat | The task that builds moving customers (ADR-021) |

No API operation is added. `POST /workflow-runs/{id}:retry` keeps its answers; TICK-1844's scenarios gain the three cases above.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **E3-R1** | The check depends on workflows without loops. A loop needs a code change in publish and in the worker | Solution Architect | Anyone proposes loops. Then each walk needs an id of its own |
| **E3-R2** | A run can go on with a choice that was saved before a long suspension, although the ticket has changed since | Solution Architect | A customer reports it |
| **E3-R3** | **If the ticket is gone when the repeat comes, the run now goes on and the booked call stays open. As designed until now, the run would fail, and a call that hadn't been sent would be closed** (A1-8). An app that hasn't started is refused, because it can't read the ticket; that closes the call, and the run takes `on_failed`. One that has started can still send, as it could if the answer had arrived. No data is exposed | Solution Architect | An app acts for a deleted ticket |
| **E3-R4** | **A gap that was there before, recorded here and not fixed:** A1-10b is checked at booking only. If a field that a branch looks at is hidden from the app after booking and before its call starts, the chosen input is still sent, because the app can still read the ticket. **The fix, repeating the check when the app starts, belongs to TICK-1844:** TICK-1752 builds the function that starts an app, but before workflows can call one, and TICK-1844 extends that function for calls from workflows | Security & Multi-Tenancy Reviewer | TICK-1844 starts, or a customer with `run_app` changes an app's hidden fields |

They are in the [accepted-risks register](../security/accepted-risks.md) as AR-TICK-1892-01 to -04.

## Rejected options

| Option | Why |
|---|---|
| Close the booked call when the repeat takes another branch | Too late if the app already has it: a request that was sent can't be taken back |
| Book in a second activity, once the answer has arrived (runner-up) | It closes the gap, but adds an activity to every app step, and a healthy run can still fail in the two ways named under "Consequences" (a clock set back, a ticket that can't be read) |
| Refuse a repeat that chooses another step | An edit at the wrong moment would fail a healthy run |
| Give each walk an id of its own | A column, a new input and care with replay, for loops that we refuse. The first choice if loops come |
| Look only in the save's transaction | The run would still fail if the ticket can't be read |

**Evidence:** the gap was reproduced with the real interpreter, TICK-1589's save and PostgreSQL 16.10; only the booking was a stand-in. Of 11 cases, 6 went wrong with the design as it was, and none with a prototype. In a model, no first save was taken for a repeat in 100,000 random runs ([spikes](ADR-024/E3/spikes/README.md)).

**Dissent:** none.

## Competitive Gate ([ADR-008](ADR-008-competitive-gate.md))

**Result:** N/A. It corrects the inner workings of a feature that isn't built. Parity: I1–I9 unchanged.
