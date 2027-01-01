---
type: adr
id: ADR-024
title: "Workflow builder and run view: draw and publish a workflow on screen, see what each run did, and stop or retry it"
status: ACCEPTED
date: 2026-12-25
issue: TICK-1563
rfc: RFC-050 rev 1 (docs/adr/ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "ADR-001-A5 A5-6 (a third constructor, ClaimRetryStart, for a person's retry only); ADR-001 A.2 and ADR-001-A2 D9e (nava-worker may call DescribeWorkflowExecution, with the same id prefix rule) and A.3 (an update policy for nava_app on workflow_ref); ADR-004 (subject type workflow_run, actions stop and retry); ADR-012 (what S38 must do when a run is stopped, D11); ADR-021 (saved positions and R10, through erratum ADR-021-E1)"
deciders: "Solution Architect (author); Technical Architect, Security & Multi-Tenancy Reviewer and UX Design Lead (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES, re-check one item left, N1); CTO (ruled on N1, the fence, stop and retry, the board index and who sees runs, 2026-12-25)"
---

# ADR-024: workflow builder and run view

**Status: ACCEPTED, 2026-12-25** by the Solution Architect, after the CTO closed the debate and the comprehension check. The CTO read this text, agreed with four additions beyond the rulings, and tightened the update policy. The CTO's five rulings and the reviewers' last points are written in below. SP-3, the storage test, hasn't run yet (TICK-1654). It decides one index and must pass before the step log is built.

> **Amended by [ADR-032](ADR-032-approvals-on-tickets.md)** (ACCEPTED, 2027-01-01; not built yet). D9: a retry carries the people behind the failed run, plus whoever retried. D14: `on_rejected` also covers a move that needs approval. D15: a new port, `Approvals`, and the step `request_approval`. "Wait for an event" accepts only `record_changed`.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: I9 is amended (D9), the others hold.

> **Amended by [ADR-034](ADR-034-one-main-workflow-per-record-type.md)** (ACCEPTED, 2027-01-01; not built yet). D2: the canvas also draws the states and moves of a kind of ticket. Lines that go back must no longer run through boxes.

> **Erratum [ADR-024-E1](ADR-024-E1-stop-ends-agent-run.md) (ACCEPTED 2026-12-26).** D11: a stop also ends the open `agent_run` rows of the stopped run, with a new right for `nava_app`, and `closed_at` must be the current time in both policies. D7: a run whose saved step is an `end` step is closed as `completed`, even if Temporal says it failed.

> **Amended by [ADR-024-A1](ADR-024-A1-workflow-step-calls-an-app.md)** (ACCEPTED 2026-12-26): a new step type, `run_app`, starts an installed app and waits for it. D6: one more fence rule, for a walk that books its own first step. D9: a retry never repeats what the app may have done. D11: a stop also closes the run's app execution. D15: the interpreter gets a fourth port, `AppCalls`.

> **Erratum [ADR-024-E2](ADR-024-E2-late-attempts-the-fence-accepts.md) (ACCEPTED 2026-12-28).** D6: the fence stays, but it accepts some late attempts, which only save the same step again. D7: only the hourly check sets and clears `needs_attention_at`. CI-11 and CI-14 gain cases.

> **Erratum [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md) (ACCEPTED 2026-12-28).** D6: a repeat of a walk that has saved returns the saved step and writes nothing; it never reaches the fence. D9: a retry starts at the step that the failed walk saved, if it saved one. CI-11 changes in eight expectations.

> **Erratum [ADR-024-E4](ADR-024-E4-a-failed-run-hides-the-choice.md) (ACCEPTED 2026-12-30).** D8: the page of a **failed** run ends before the first step that is, or lies behind, a choice hidden from the reader. A retried run shows no steps and no result to anyone from whom any choice in the workflow is hidden. The board counts a failed run only under "Failed". CI-8 gains cases.

> **Erratum [ADR-019-E2](ADR-019-E2-limits-version-check-switched-off-null.md) (ACCEPTED 2026-12-30).** D5: a named action that starts a switched-off workflow still saves; the workflow doesn't start. The check and publish refuse `null` in a condition (built 2026-12-31, TICK-1966).

> **Erratum [ADR-019-E3](ADR-019-E3-refused-action-and-rules-reads.md) (ACCEPTED 2026-12-31).** D8: a `rules` step counts as reading every field, on the run page too, which is stricter than RFC-050. So does every `action` step.

> **Amended by [ADR-024-A2](ADR-024-A2-all-workflow-activity-on-a-ticket.md) (ACCEPTED 2027-01-01; not built yet).** D6: a workflow's change stores which run and step made it, and a run stores which run started it. D8: one rule for who sees these links, and a policy test becomes a hidden choice for everyone with any hidden field, on the run page too. A new page shows all workflow activity on a ticket.

> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** D8, for every step type: a step whose declared fields are hidden from the reader, or can't be resolved, is a hidden choice, however many ways out it has. A run that such a step started is hidden, and leaving such a step doesn't show. D9: Retry is refused if it would start at an AI step whose agent was already created, or if we can't tell whether an AI step's action ran. CI-8 gains cases.

> **Number.** The RFC and the comments on TICK-1563 say "ADR-023". [ADR-023](ADR-023-adapters-and-secrets.md) (connectors and stored secrets) took that number first, so this is ADR-024.

**What changes:** an administrator draws a workflow (a series of automatic steps) on a screen instead of sending us a hand-written file. Staff who can open a ticket, or any other record, can see whether its workflow is running and how it ended. An administrator can stop a running workflow, or retry a failed one.
**Why:** today there is no workflow screen at all. When a workflow run fails, we store nothing that says so: it looks as if it is still running. Nobody but our own operators can stop one.
**What you'll see when it's done:** as an administrator, you draw "new network incident, assign to the network team, wait two days, escalate", check it, and publish it, so that it starts to run. On a ticket, staff see whether its workflow is running, waiting, stopped or failed, or how it ended, such as "Finished: Approved". An administrator also sees the step, the reason, and buttons to stop or retry.

**Codes used below:**
- **Tenant** = one customer. **Definition** = a published workflow. **Run** = one execution of it for one record. **`workflow_ref`** = our table with one row per run. **Mask** = the fields a reader may not see.
- **Temporal** = the engine that keeps long runs alive. **Interpreter** = our Temporal workflow that executes definitions. **`NextStep`** and **`ApplyStep`** = its two activities: the first decides what comes next, the second writes to the record. **Walk** = one `NextStep` call: it passes conditions and branches until it reaches a step that waits, writes or ends. **Attempt** = one try of an activity. **Way out** = the edge a step leaves by, such as `next` or `on_rejected`. **Continue-as-new** = a long run starting again under the same id with a fresh history.
- **Position** = the step a run is on, saved in `workflow_ref` ([ADR-021](ADR-021-customer-pods.md), not built). **Fence** = the check that refuses a late write. **Outbox** = the table a change uses to book follow-up work. **Relay** = the process that sends it. **Write key** = the unique value that stops the same change being saved twice.
- **Action** = a named change with conditions, and **pin** = the version of the actions a workflow was published against ([ADR-019-A3](ADR-019-A3-actions-on-the-record-type.md)). **Loop limit** = the rule that stops workflows from starting each other without end; a **loop stop** is a run it ended.
- **Step types today:** `condition`, `branch`, `timer`, `wait_signal`, `update_record` (writes fields) and `end`. S80 to S82 add `action` (runs an action) and `rules` (picks a team or person from a table).
- **Start row** = the outbox row that starts a run. It is waiting, sent, or dead (given up after too many tries). **`signal_seq`** = the counter that numbers the messages sent to a run (TICK-1345).
- **Tenant admin** = the customer's administrator. **Auditor** = a customer's role that may read the audit log. **Requester** = the person who raised the ticket. **Outside user** = someone without a staff account ([ADR-017](ADR-017-outside-users.md)).
- **`nava-core`**, **`nava-worker`** = our API service and our workflow service. **`nava_app`**, **`nava_worker`** = their database roles.
- **Guard** = the check that lets only ids into Temporal's history. **`GetVersion`** = Temporal's switch that keeps runs started under old code on the old path. **Replay** = Temporal re-running workflow code over a run's history. **Suspended** = a tenant whose work is paused by our operators. **Purge** = the job that deletes expired rows; a run goes 30 days after it closes.
- **Board** = the screen that counts one workflow's runs per step. **Stitch** = the tool our screens are designed in.
- **D-n** decisions, **CI-n** tests, **R-n** risks. **SP-1 to SP-3** = spikes (small experiments). **S38**, **S80 to S82** = stories: AI agent steps; actions and rules. **RFC §n** = a section of the [archived RFC](ADR-024/rfc/RFC-050-workflow-builder-and-run-view.md), which holds the detail. This ADR wins where they differ.

## Decision

| # | Decision |
|---|---|
| **D1 · one format** | The screen reads and writes our own format, `nava.workflow/v1`. Beside `body`, each version stores `layout`, `name`, `labels` (one per step) and `result_labels` (one per result key, so two `end` steps can't name the same result differently). None of them changes what runs. |
| **D2 · canvas** | `@xyflow/react` 13.1.0 (React Flow) in one console component, `WorkflowCanvas`, with `@dagrejs/dagre` 3.1.5 for the layout. Both are MIT-licensed. |
| **D3 · outline** | Everything the canvas does can also be done by keyboard in a tree view (RFC §4, "Outline"). |
| **D4 · forms from the server** | `GET /workflow-step-types` returns the form of each step that publish accepts today. |
| **D5 · drafts and checks** | One saved draft per workflow. `draft:check` writes nothing and gives a code for each problem. Publishing answers 409 if the workflow or its actions changed meanwhile. A definition can be switched off: nothing new starts, and open runs go on. **Added:** the check warns `result_hidden_for_some`: "Some people who can open this record won't see the result." |
| **D6 · position and log** | The position says where a run is. `workflow_walk_log`, one row per walk, says how it got there. Both hold ids, fixed codes and times, never field values. [A fence](#the-fence-d6) refuses late attempts in both. |
| **D7 · outcome** | `workflow_ref` gains `outcome` (`completed`, `failed`, `stopped`), the failed step and a fixed code. An hourly check finds [dead runs](#dead-runs-d7). |
| **D8 · who sees what** | Staff see a run's name, state and result. Tenant admins also see steps, times and the reason of a failure (a fixed code). A step after a choice the reader can't check is hidden. [Rules](#who-sees-what-d8). |
| **D9 · retry** | A person who is a tenant admin and can read the record retries a failed run, once per run, from the failed step *(ADR-024-E3: or from the step that the failed walk had already saved)*, with the first run's write key. Never after a loop stop, and not at an AI step whose agent was already created *(ADR-012-A3)*. [Locks and rights](#stop-and-retry-d9-d11). |
| **D10 · AI drafting** | Later, with its own amendment. AI may fill a draft; a person publishes. |
| **D11 · stop** | The same people may stop an open run. PostgreSQL marks it stopped, and every later write is refused. Nothing is undone, and stopping is final. Temporal isn't called. |
| **D12 · business result** | An `end` step may carry a result such as `approved`. It shows on the ticket and the run page. If it is hidden from the reader, the answer is the same as for an `end` step without a result. |
| **D13 · one package per step type** | Schema, form, ways out, handler, guard rule, suspension rule and the fields its decision reads are registered in one place; a test fails if one is missing. **Added:** the decision code receives **only** the fields it lists, so an unlisted read finds nothing. The part that workflow code imports never ranges over a Go map, because map order is random and would break replay; a lint rule or test enforces it. The checklist names the guard's `directiveOK`, which a new kind of instruction must extend. |
| **D14 · a refused `update_record`** | It may take an optional way out, `on_rejected`. A loop stop, a refused right or a technical fault still fails the run. |
| **D15 · four design rules** | No ticket words in the format or API. D13. The interpreter reaches records only through its three ports: `RecordReader`, `RecordWriter` and `DefinitionStore`. Calls to other applications go through the connector ports that TICK-20 will build, never straight from a step. |

### The fence (D6)

A **late attempt** is a try that Temporal has given up on, but whose database commit still arrives. The rule is the chain of steps, not the clock, because the clock between two walks can go backwards.

`workflow_ref` stores `walk_step_id` (the step the walk began at), `walk_scheduled_at` and `walk_attempt` (the activity's `ScheduledTime` and `Attempt`) beside the position. The position update applies only if the run is open **and** one of these holds:

| Accept if | Covers |
|---|---|
| There is no saved position | The first walk |
| The saved step is the one this walk starts from: `from_step_id`, or the walk's own first step if it has none | Every next walk. A continue-as-new |
| It is the same walk (same `walk_step_id`), and (`ScheduledTime`, `Attempt`) isn't older than the stored pair | A repeat, also one scheduled again after a suspension |

- **One exception to the second row:** the walk begins at the stored `walk_step_id`, with an **equal** `ScheduledTime` and a lower `Attempt`: refused. Without it, a late attempt would pass when a walk ends at the step where it began. Equal times mean one and the same activity, so this can't refuse a real walk.
- **Some late attempts are accepted, and do no harm** *(ADR-024-E2)*. One can pass after a newer save if its walk started at the step that is saved now and also saves that step. This happens after a continue-as-new, or when a first walk was scheduled again after a suspension. Such a walk can't choose another step, because `NextStep` at a step that waits, writes or ends returns that step without evaluating anything (for `run_app`, ADR-024-A1 has its own rule). Only `walk_scheduled_at` and `walk_attempt` change, and the next real walk is still accepted. **So nothing may treat these two columns as proof of the newest attempt, or show them.** One rare case does harm: a clock set back by more than a suspension lasted (E2-R1 in [ADR-024-E2](ADR-024-E2-late-attempts-the-fence-accepts.md)).
- **A repeat doesn't choose again** *(ADR-024-E3)*. Before the fence, `NextStep` checks whether this walk has saved already. If so, it returns the saved step and writes nothing. So the table's third row never decides alone any more, and the rare case above no longer fails a run once TICK-1843 ships this. SQL: E3-2 in [ADR-024-E3](ADR-024-E3-a-repeated-walk-keeps-its-first-answer.md).
- **Why it holds:** definitions have no loops, so once the run has left a step, the saved step never equals the start of an older walk again. While the run is still at the step, the bullet above applies. Times are compared only between walks that start at the same step. SQL and eleven cases: [the check](ADR-024/spikes/solution-architect/adr/rights-and-fence-check.md).
- **The log is written only if the position update changed a row.** If it changed none: run closed → `run_closed`, not retried; late attempt → a retryable error that Temporal no longer waits for; no row → `NextStep` fails, as today.
- **`from_step_id` and `from_exit` in `StepRef` are a second change to workflow code.** They need no `GetVersion`, because replay compares an activity's id and type, not its input. They must ship in the **same release** as the saved position. Otherwise a walk without them would be refused.
- **A run open at the upgrade** gets its first log row in the middle. If the first row isn't the start step and the run isn't a retry, the page says "Earlier steps not recorded".

### Dead runs (D7)

Every hour, per tenant, a check looks for runs that ended without telling us:

```sql
closed_at IS NULL AND (needs_attention_at IS NOT NULL  -- ADR-024-E2
  OR COALESCE(wait_until, walk_scheduled_at, created_at) < now() - interval '1 hour')
```

| Temporal says | We do |
|---|---|
| Running | Nothing. If its workflow task keeps failing, set `needs_attention_at`, unless it is set already, and alert our operators. The plan sets after how many failures. If it no longer fails, clear it. Only this check writes the column *(ADR-024-E2)* |
| Failed or timed out | Close as `failed`, without a step. *(ADR-024-E1: as `completed`, if the saved step is an `end` step of the run's own version)* |
| Terminated or cancelled | Close as `stopped` |
| Completed | Close **without an outcome**: "result not recorded" |
| Doesn't know the id, and the start is still waiting to be sent | Leave the run alone |
| Doesn't know the id, and the start was sent, is dead, or is already purged | Close **without an outcome**. We can't know that it failed |

- **The check never gets a Temporal client.** It gets a small port that builds the id from the verified tenant and a row read in that tenant's transaction, and returns only the status.
- **`nava-worker` gains `DescribeWorkflowExecution`,** and our Temporal server checks the `t:<tenant>:` prefix, as it does for `nava-core`. That proves the id belongs to *a* tenant, not which one, so the port is what keeps tenants apart. This is a policy PR with a Security review.
- **Stopped runs count as failed in Temporal's own metrics.** Alerts filter on our `outcome`, or count `run_closed` separately.

### Stop and retry (D9, D11)

| Rule | Detail |
|---|---|
| **`ApplyStep`** | Right after the record lock and before the write, it reads its run's row `FOR SHARE`. It writes only if the row **exists and is open**. Missing counts as closed: a run stopped while its tenant is suspended could be purged before the tenant comes back. `run_closed` isn't retried |
| **Stop** | Locks the run row, sets `closed_at` and `outcome = 'stopped'`, and writes the audit entry, in one transaction. An already closed run: 409 `run_closed`. *(ADR-024-E1: it also ends the rows of the run's AI agents, and says in which order to lock them)* |
| **Retry** | Locks the **record** first, then reads the failed run, checks it, and books the new start |
| **Rights** | `nava_app` gets `UPDATE (closed_at, outcome)` on `workflow_ref`, plus TICK-1345's `signal_seq`. Its policy allows only its own tenant's **open** runs, and the only way it can close one is as `stopped`. It can't set an outcome on a run that stays open, because a wrong `failed` would put a running workflow among the failed runs |
| **Audit** | `stop` and `retry` on `workflow_run`: the person, the run ids and the record. No workflow or step, because audit lists aren't filtered by D8 |

```sql
CREATE POLICY workflow_ref_app_update ON workflow_ref FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND closed_at IS NULL)
  WITH CHECK (tenant_id = <tenant setting>
    AND ((closed_at IS NULL AND outcome IS NULL)
      OR (closed_at IS NOT NULL AND outcome = 'stopped')));  -- ADR-024-E1: closed_at = now()
```

**How retry locks a closed run without wider rights: it doesn't lock that row.** PostgreSQL applies the update policy to `FOR UPDATE` and `FOR SHARE` too, so with this policy a closed run can't be row-locked by the API. Three things do the job instead:
1. **The record's lock** makes retries of the record's runs wait for each other, and for any `ApplyStep` still writing. `ClaimRetryStart` takes it exactly as `ClaimStart` does.
2. **A closed run doesn't change.** Every close carries `closed_at IS NULL`, so a plain read after the record lock is final.
3. **The unique index on `(tenant_id, retry_of)`** lets only one retry in, even if a later change forgets the lock.

I ran this on PostgreSQL 16.10: tenant A can't stop, lock or read tenant B's run; the API can't reopen or change a closed run; of two retries at once, one starts; a late `ApplyStep` and a retry don't deadlock ([script and output](ADR-024/spikes/solution-architect/adr/rights-and-fence-check.md)).

- **`ClaimRetryStart` amends ADR-001-A5 (A5-6).** To "claim" a start is to book it once for a record, workflow and origin (the change that set off the chain), which is how the loop limit works (I9). A save uses `ClaimStart` and keeps the origin. The date sweep uses `ClaimRootStart` and begins a new one. A retry uses `ClaimRetryStart` and also begins a new one, only for a person, once per failed run, and never after a loop stop (code `loop_limit`). A guard test allows it only in this route. The change to A5-6 is recorded here and as a note in [ADR-001-A5](ADR-001-A5-i9-cycle-suppress-start.md), without a separate amendment document.
- **A retry copies its chain of starters** (see D8), and for each AI step that the failed run passed, how many of its actions ran. If that isn't known: 409 `applied_unknown`, and nothing starts *(ADR-012-A3 P16)*. If the failed step is hidden from the admin, a refusal gives no reason, and both cases answer `not_retryable` *(ADR-024-E4)*.
- **For S38 (AI child runs), as acceptance conditions:** a stop locks the parent and then looks for its children in a **second** statement. Whatever starts a child first reads the parent `FOR SHARE` and refuses if it isn't open. A stop also cancels an external agent's task, and a suggestion of a stopped run can't be accepted.

### Who sees what (D8)

**A choice** is a condition, a branch, the trigger (what starts the workflow, with its optional condition), or a step with several ways out. **It is hidden from a reader if it depends on a field their mask hides.** If we can't tell which fields it depends on, it is hidden too. **That holds however many ways out the step has,** except for `update_record` without `on_rejected`, which counts as depending on nothing (accepted risk R9) *(ADR-012-A3)*. The table in RFC §4 ("Who sees what") lists the exact cases, and it stands.

| If a hidden choice is | Then |
|---|---|
| On any path from the definition's start to a step | That step is hidden, also in a retried run that began later. So are a result on it, and its failure code |
| The trigger | The whole run is hidden: missing from lists and counts, and 404 |
| Anywhere in the definition | "Waiting" shows as "Running", and end times are left out |

A reader must first be able to read the record. Otherwise the answer is the 404 of an unknown run. Added or changed since the RFC:

- **The person who raised the request gets no answer about its runs in this release.** `GET /records/{entity}/{id}/runs` answers them 403, and `GET /workflow-runs/{id}` the 404 of an unknown run. A tenant admin or auditor who raised the request does get an answer, since the board shows them the run anyway.
- **Chain of starters:** one workflow can start another. Each run stores the definition version and step of **every** run above it, not only the last, because older runs are purged. If any of those steps or runs is hidden from a reader, the run is hidden. **So it is if any of those steps is itself a choice hidden from them** *(D8-a, ADR-012-A3)*.
- **At a hidden choice** *(D8-b, ADR-012-A3)*: from the moment such a step is reached, the run page shows it and "Further steps hidden", and the board counts the run under "hidden step". Neither changes when the run goes on, and the step's failure code is hidden too. **A failed run is different** *(ADR-024-E4)*: its page doesn't show that step, and the board counts it only under "Failed". Retried runs have a rule of their own there.
- **Needs attention** (Temporal keeps failing to continue the run; see [Dead runs](#dead-runs-d7)): admins see it, if the run isn't hidden from them. Everyone else sees "Status unknown".
- **Auditors get a new right:** they see what a tenant admin sees of runs and the board, only for records they can read. They can't stop, retry or edit.

### Storage

| Item | Rule |
|---|---|
| **Open runs** | A partial index `WHERE closed_at IS NULL`, on `(tenant_id, definition_id, outbox_id)` or with `step_id` before `outbox_id`; SP-3 chooses. It ships in **phase 1**, because the hourly check needs it |
| **Failed runs** | A partial index on `(tenant_id, definition_id, outbox_id) WHERE outcome = 'failed'` |
| **Counts** | A capped count says "Not all counted", never "20+". SP-3 also reports how many of the runs read were visible to the limited reader |
| **`workflow_walk_log`** | As in RFC §4: forced row security, deleted with its run 30 days after it closes, listed in `db/tenant-tables.yaml` |

### Texts

| Where | Text |
|---|---|
| Button, on the run page only, for tenant admins, while the run is open | **Stop run** |
| Dialog | **Stop this workflow run?** "{workflow} will make no more changes to {record number}. Changes already made stay, and other workflows it started keep running. A stopped run can't be resumed or retried." |
| Dialog buttons | **Keep running** (has the focus; Esc does the same), **Stop run** (red) |
| Done · already ended | "Run stopped." · "This run had already ended. Nothing was changed.", then the page reloads |
| Request failed | "We couldn't confirm that the run stopped. Try again.", with the same `Idempotency-Key` |
| Late accept of an AI suggestion | "This suggestion can't be accepted because its workflow was stopped." |
| Ticket: a **Workflows** card under **Dates**, one row per run, newest first | "Finished: Approved", "Finished", "Stopped", "Failed". One neutral style, red only for "Failed". No hint of a hidden result |

The run page links to the audit log for who stopped it.

## Context it rests on

- **SP-1:** React Flow draws 200 steps with no violation of our console's security policy. The Workflow Builder SDK causes 48.
- **SP-2:** a failed run closes its row only if the error code is a UUID. The replay test sees mistakes here only if two failed histories are recorded **before** the code changes. Both are in the [spike folder](ADR-024/spikes/README.md).
- **TICK-1345** (signal numbers) and **TICK-1589** (saved positions) come first. S80 to S82 come before the builder.

## Consequences

| Phase | Content | Waits for |
|---|---|---|
| **1. Run view and stop** | D6, D7, D8, D11, D12's display, both activities' closed check, the hourly check, the open-runs index | TICK-1345, TICK-1589; SP-3 before the log and the index; Stitch design (TICK-1655) |
| **2. Builder** | D1–D5, D12–D14 | S80 to S82; Stitch |
| **3. Board and retry** | D9, the board, the failed-runs index | Phase 1; S81 for `action` and `rules` steps |
| **4. AI drafting** | D10 | Its own amendment |

*Order changed 2026-12-27 (PLAN-024): the builder no longer waits for S80 to S82, nor for the run view. S81 and S82 add their steps as D13 packages.*

- **TICK-1589 grows:** outcome and codes, the two failed histories first, the fence with `walk_step_id`, `from_*`, `definition_id`, and the closed check. [ADR-021-E1](ADR-021-E1-position-fence-and-failed-runs.md) says so in ADR-021.
- **Order at the upgrade:** stop all old workers first; open runs wait in Temporal and the outbox meanwhile. The stop route ships in the same release as the closed check, or later, so no old worker is left when it opens. The retry route opens one release after relays and workers understand the new start row.

**Acceptance tests:** CI-1 to CI-16 in RFC §8, which cover the builder, the check, the position and log, outcome, hiding, retry, stop and the hourly check. Changed as follows; the others stand.

| CI | Now also proves |
|---|---|
| **5** | A decision that reads a field it doesn't list finds nothing |
| **7** | A late `ApplyStep` and a retry at once: no deadlock. No reason is given when the failed step is hidden |
| **8** | A retry of a run started by a hidden step stays hidden. A has a hidden trigger and starts B, B starts C: C is hidden. A hidden result and no result give the same answer. The requester gets 403 on `/runs`. **And the cases for D8-a and D8-b in ADR-012-A3, and those for failed and retried runs in ADR-024-E4** |
| **11** | The eleven fence cases: a next walk and a continue-as-new, each with a clock that went backwards; the same walk scheduled again after a suspension; every late attempt refused, except the three cases of ADR-024-E2, which change only `walk_scheduled_at` and `walk_attempt` *(from TICK-1843 on, the third writes nothing: ADR-024-E3)*. **Without the fence it must fail** |
| **13** | A stopped run whose row was purged during a suspension writes nothing. `run_closed` isn't retried |
| **14** | A run that died on a writing step is found. An unknown id: start waiting → untouched; start sent, dead or purged → closed without an outcome. A flagged run that recovers into a long wait loses the flag *(ADR-024-E2)* |
| **Isolation suite** | Tenant A can't stop, lock, retry or read tenant B's run. `nava_app` can't reopen a closed run, close one as anything but `stopped`, set an `outcome` on a run that stays open, or write any other column |

## API test scenarios

Routes: RFC §5. For all: another tenant's key or id is 404, an outside user is 403, invalid input writes nothing, a replay with the same `Idempotency-Key` writes once.

| Operation | Scenarios |
|---|---|
| Definition list, versions, step types, board | 200; 403 for staff who are neither tenant admin nor auditor; step types: no step that publish refuses |
| Draft read, save, delete, `draft:check`, `draft:publish`; the existing publish; switch on or off | 200; stale `If-Match` 412; 409 `version_changed`, `actions_changed`, draft kept; 422 with a step key and code; non-admin 403 before the body is read |
| `GET /records/{entity}/{id}/runs` | 200 trimmed by D8; requester 403; unreadable record 404 |
| `GET /workflow-runs/{id}` | 200; an unreadable record, a hidden run, an unknown id, and the requester get the same 404 |
| `POST /workflow-runs/{id}:stop` | 200; 409 `run_closed`; not a person 403; hidden, unreadable or unknown: the same 404, nothing written |
| `POST /workflow-runs/{id}:retry` | As stop, with 409 `not_retryable`, `already_retried`, `workflow_off` |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | The log and indexes add work to every walk. If SP-3 misses its limits for writes (RFC §9), we take the smaller index, and then leave out the log | Postgres & Data Modeling Specialist | SP-3 misses a limit |
| R2 | React Flow asks us to keep its small attribution link unless we subscribe. We keep it | Solution Architect | The owner wants it removed |
| R3 | The canvas invites workflows too big to understand | Technical Lead | Tenants approach 200 steps |
| R4 | A retry acts on a record that changed since the failure; earlier conditions aren't checked again | Solution Architect | A retry causes a wrong change |
| R5 | A state such as "failed", or a refused retry, can hint at a hidden branch | Security & Multi-Tenancy Reviewer | A tenant treats that hint as confidential |
| R6 | A stopped run may sleep in Temporal for up to 30 days, and then counts as failed in its metrics | Technical Lead | Stopped runs are over 5% of open ones in Temporal |
| R7 | An admin can't see or stop a run hidden from them. They can switch the workflow off; our operators can end the run | Security & Multi-Tenancy Reviewer | It happens once |
| R8 | A run ended or stuck from outside during a long wait shows "waiting" until that wait ends, at most 30 days | Technical Lead | Operators end runs regularly |
| R9 | 30 days after a run closes, nobody can tell which workflow was stopped or retried | Security & Multi-Tenancy Reviewer | An auditor needs it |
| R10 | Many agents may never see a result, because one hidden field can hide it. The warning in D5 tells the author | Solution Architect | Tenants report missing results |

R4 to R9 are in the [accepted-risks register](../security/accepted-risks.md) as `AR-TICK-1563-01` to `-08`, with two more: a workflow author can already copy a hidden value into a visible field, and `draft:check` counts open runs on records the admin can't read.

**Not verified:** SP-3's limits; the hourly check's load on Temporal; the full CI-11 with a real late commit.

## Rejected options

| Option | Why |
|---|---|
| Workflow Builder SDK as the editor | 48 security-policy violations, an older React Flow, 425 kB against 171 kB, and a second format |
| Its engine, or any second engine | It writes record data into Temporal's history; ours holds ids only |
| GoRules for decisions | Needs native code and an operating system base we don't use. Look again when our tables can't express a rule |
| Temporal's history or web screen as the run view | Ids only, no per-tenant access, gone after its retention time |
| Stop by cancelling in Temporal | A write in progress could still be saved after the admin saw "stopped" |
| Fence on the clock alone | The clock can go backwards between walks, and a healthy run would fail |
| Closing an unknown run as `failed` (`history_expired`) | We can't know that it failed (CTO) |
| Listing ended runs in Temporal | The call can't be limited to one tenant |
| One index for open and failed runs together | Counting failed runs read 721 pages instead of 405 |
| Letting the API lock closed runs | Needs an update policy on closed runs, which would also allow changing them |

**Dissent:** none open. The Technical Architect proposed `failed` with `history_expired`, and listing Temporal's ended runs; both were ruled out as above.

## Competitive Gate (ADR-008)

**Result:** PASS with accepted risk CP-SN-05
1. **Axis moved:** X2 (change cost): from a hand-written file sent to the API to a publish on screen. Not measured.
2. **Pain points:** avoids CP-FW-02 (shallow workflow customisation): workflows are drawn, checked, stopped and retried by the tenant's own admin. Risks repeating CP-SN-05 (steep learning curve): the outline, a reason for every problem and server-built forms are the answer. Owner: UX Design Lead. Revisit when a first-time admin can't publish a simple workflow without help.
3. **Measured by:** CI-1 to CI-3 (planned).
4. **Parity:** I1–I8 are unchanged. I9 is amended by D9: a person's retry begins a new count, once per failed run, never after a loop stop.
