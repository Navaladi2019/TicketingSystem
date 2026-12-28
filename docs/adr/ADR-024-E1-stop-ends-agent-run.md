---
type: adr-erratum
id: ADR-024-E1
title: "Erratum E1 to ADR-024: a stop also ends the agent run, and a finished run isn't shown as failed"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1719, PR #1471)
issue: TICK-1719
rfc: "none (a gap found by the Technical Lead on TICK-1339, and question C3 of PLAN-024)"
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D7 (dead runs) and D11 (stop, rights of nava_app, policy on workflow_ref); [[ADR-012-E4-agent-plain-ids-and-adk-ceiling]] E4-3; RFC-030 D37 (5) and (6)"
evidence: "docs/adr/ADR-024/E1/spikes/rights-and-locks/README.md; docs/adr/ADR-024/E1/spikes/stopped-agent-wakes/README.md"
deciders: "Solution Architect (author); Technical Architect (round 1 APPROVE, with text changes to E1-6); Security & Multi-Tenancy Reviewer (round 1 APPROVE, on two changes, included as written)"
---

# ADR-024 erratum E1: a stop also ends the agent run

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the Technical Architect and the Security & Multi-Tenancy Reviewer approved, their changes went in, and the comprehension check.

> **Extended by [ADR-024-A1](ADR-024-A1-workflow-step-calls-an-app.md)** (ACCEPTED 2026-12-26): E1-1 to E1-4 hold for a run's app execution too. It is locked last: record, run, agents, execution.

> **Completed by [ADR-012-E6](ADR-012-E6-one-key-per-agent-run.md) (ACCEPTED 2026-12-26):** E1-7: a text that comes late is stored only until the run's key is deleted. After that, the database refuses it. A missing key has the same outcome as a missing text (E1-6), and `nava.RunClosed` is never stored in `agent_payload`.

**What changes:** when an administrator stops a workflow, the AI agent working for it is marked as ended too, in the same step. And a workflow that finished its work is never shown as failed only because its last bookkeeping step failed.
**Why:** today's design ends the agent's entry in the list of running workflows, but not the agent's own record. That record would stay open, and the ticket text saved with it would never be deleted.
**What you'll see when it's done:** nothing yet, because neither part is built. Once they are, a stopped workflow's agent shows as cancelled, and its saved text is deleted on the customer's normal schedule.

**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D7** = its rule for how a run ends, with an **hourly check** for runs that ended without telling us. **D11** = its rule for stopping a run. **[ADR-012-E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)** = how agent runs are addressed; **E4-3** is its rule for creating one. **RFC-030 D37** = the [rule](ADR-012/rfc/RFC-030-ai-in-workflows.md) for the converter. **PLAN-024 C3** = the plan's question on the hourly check.
- **Tenant** = one customer. **Run** = one execution of a workflow for one record. **Interpreter** = the Temporal workflow that executes it; **Temporal** = our workflow engine. **`nava.agent`** = the child workflow that the interpreter, its **parent**, starts for our own AI agent. **Outside agent** = a customer's own agent, called by the interpreter itself, so it has no child workflow.
- **`workflow_ref`** = the table with one row per running workflow, parent or agent. **Its `outcome`** = `completed`, `failed` or `stopped`. **`agent_run`** = the table with one row per agent run, of either sort. **`agent_run.workflow_id`** = the parent's workflow id. An `agent_run` is **open** while its status is `starting`, `running` or `waiting`, and **ended** once it is `succeeded`, `failed` or `cancelled`.
- **The record** = the ticket, or other item, that the workflow works on; a write to it locks its row first. **Saved step** = the step a run is on, kept in its `workflow_ref` row. **`end` step** = the last step of a workflow. **Definition version** = the published version of the workflow that the run follows. **D7's table** = ADR-024's list of what the hourly check does for each answer from Temporal.
- **`agent_payload`** and **`agent_turn`** = the agent's stored text. **Purge** = the job that deletes expired rows. **Converter** = our code that keeps that text out of Temporal's history and loads it when needed. **History** = Temporal's record of a workflow, which it re-runs the code against when the workflow wakes. **ADK** = the library that runs the agent's loop; its **add-on** connects it to Temporal. **Activity** = one piece of work outside the workflow code, such as a model call or a write. **Interceptor** = our code that wraps every workflow or activity. **Guard** = our check of what may enter a history. **Continue-as-new** = Temporal's restart of a long workflow with a short history.
- **`nava_app`**, **`nava_worker`** = the database roles of the API and of the workers. **`FOR SHARE`** = a row lock that lets others read but not change. **`CloseWorkflowRef`** = the existing activity that closes a `workflow_ref` row.
- **TICK-1348, 1353, 1354** = the tasks for the AI tables, the converter and the agent loop. **TICK-1677** = the run view story: **P24-02** is its tables, **P24-04** its hourly check, **P24-06** its stop route. **S40** = the story that lets tenants publish AI steps.

> **Amended by [ADR-012-A3](ADR-012-A3-one-exit-from-an-ai-step.md) (PROPOSED 2026-12-28).** The table of the hourly check: an agent that was terminated or cancelled while its workflow is still open is `failed`, so that the workflow has a path to follow. Every `failed` also stores the path `on_error` and how many actions ran.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead. Tenant isolation (I1, I2): `nava_app` gets one new right, held to its own tenant by row security. Nothing happens twice (I7): kept, because one transaction ends both rows. The others aren't touched.

## Decision

| # | Decision |
|---|---|
| **E1-1 · both rows or neither** | No transaction closes a `nava.agent` row of `workflow_ref` without also ending its `agent_run`. This binds the three places that close one: the agent's own finish, the stop and the hourly check. Each closes the `workflow_ref` row with `closed_at IS NULL`. If that changes no row, another place was first, and it writes nothing more. `CloseWorkflowRef` refuses the kind `nava.agent` with an error that isn't retried. |
| **E1-2 · outside agents** | Such a run has no `workflow_ref` row of its own. So whatever closes the **parent's** row also ends the parent's open outside-agent runs, in the same transaction: as `cancelled` if the parent was stopped, otherwise as `failed`. This includes the interpreter's own last step. |
| **E1-3 · the stop** | One transaction, in this order: (1) lock the parent's row; if it isn't open, 409 `run_closed`. (2) In a new statement, lock the open `workflow_ref` rows of its agents, found by `agent_run.workflow_id`. (3) Lock the open `agent_run` rows. (4) Set `closed_at` and `outcome = 'stopped'` on the first two, `closed_at` and `status = 'cancelled'` on the third, and write the audit entry. An agent being created meanwhile isn't missed: E4-3 creates it while holding the parent's row `FOR SHARE`, so the stop waits for it. |
| **E1-4 · lock order** | The record, if it is locked at all; then the parent's `workflow_ref` row; then agents' `workflow_ref` rows by rising id; then `agent_run` rows by rising id. **Parent first, not lowest id first:** ids come from the clocks of several machines, so an agent's id can be lower than its parent's. Whoever holds an agent's row never locks its parent's. So the hourly check closes **one `workflow_ref` row per transaction**, with the `agent_run` rows that end with it (E1-1, E1-2), and reads the parent's state without a lock. |
| **E1-5 · rights and table rules** | See the SQL below. |
| **E1-6 · an agent whose run has ended** | [Details below](#an-agent-whose-run-has-ended-e1-6). It writes nothing and calls no model, and its workflow ends without an alert. It can sleep in Temporal for up to 30 days first, and its text may be gone by then. |
| **E1-7 · purge by state** | An activity that was running during the stop can still store a text afterwards. So the purge looks at the run's state each time, not at a moment: a text is due when every run that uses it has ended and its time is up. A text stored late goes in the next pass. |
| **E1-8 · finished isn't failed** (PLAN-024 C3) | The hourly check closes an interpreter run as `completed`, not `failed`, if Temporal says failed or timed out **and** the saved step is an `end` step of the run's own definition version. All its steps succeeded, and only the closing failed. If that version can't be read, or for any other status, D7's table stands. |

```sql
-- agent_run (TICK-1348)
CONSTRAINT agent_run_closed CHECK
  ((closed_at IS NOT NULL) = (status IN ('succeeded', 'failed', 'cancelled')))

CREATE INDEX agent_run_open ON agent_run (tenant_id, workflow_id) WHERE closed_at IS NULL;

GRANT UPDATE (status, closed_at) ON agent_run TO nava_app;
CREATE POLICY agent_run_app_stop ON agent_run FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND closed_at IS NULL)
  WITH CHECK (tenant_id = <tenant setting>
    AND status = 'cancelled' AND closed_at = now());

-- workflow_ref (P24-02): ADR-024's policy, with closed_at = now() instead of IS NOT NULL
CREATE POLICY workflow_ref_app_update ON workflow_ref FOR UPDATE TO nava_app
  USING      (tenant_id = <tenant setting> AND closed_at IS NULL)
  WITH CHECK (tenant_id = <tenant setting>
    AND ((closed_at IS NULL AND outcome IS NULL)
      OR (closed_at = now() AND outcome = 'stopped')));
```

- **The check** exists because the purge reads `closed_at` and everyone else reads `status`. The two must not differ.
- **`closed_at = now()`:** otherwise a bug in the API could write a time in the past, and the purge would delete the text at once, or `infinity`, and it would never be deleted. The stop must use SQL `now()`, not a time from Go.
- **The index** lets the stop find a run's agents without reading the whole table.

### An agent whose run has ended (E1-6)

**Which run.** Every check below reads the agent's **own** `agent_run` row, by its id. The id comes from the agent's own workflow id (E4-3), and the tenant from the verified header. Neither comes from a stored reference, and the row is never looked up by `workflow_id`, because that is the parent's and can match a sibling. **Ended means `closed_at IS NOT NULL`.** No row counts as not ended for the converter, and as closed for a write.

| When | Rule |
|---|---|
| **It writes** | Every transaction that writes for an agent (a change to a record, a staged action, a suggestion) first reads its `agent_run` row `FOR SHARE`, after the record lock and any `workflow_ref` lock. It writes only if the row exists and is open. This also binds the tools for outside agents, which have only this row. A stop then waits for a write in progress, or the write doesn't happen. |
| **It starts any activity** | Our own activity interceptor looks first. If the run has ended, the activity doesn't start and returns the error type `nava.RunClosed`, with one fixed text and no retry. The check sits there, not in each activity, because ADK's add-on wraps the errors of its model call and would retry them. The type goes on the guard's list of allowed errors (`failureTypeAllowed`). Otherwise the guard replaces it with `nava.Opaque` and raises an alert. That list needs Security's review. |
| **It gets `nava.RunClosed`** | Our workflow interceptor ends the workflow as completed, with an empty result. |
| **A stored text is missing** | The converter reads the row. If the run has ended, the workflow ends in the same way, with no failed task. |
| **The missing text is part of its input** | After a continue-as-new, the saved conversation is an input (E4-1), and Temporal decodes inputs before any interceptor runs. Then the converter returns an error, and Temporal closes the workflow as failed at once: no retry, no alert. Nothing reads that status, because the rows are closed. |
| **Anything else** | Fails closed with the alert, as in D37 (5): an open run in any of its three statuses, no `agent_run` row, a database that can't be reached, or a reference whose tenant or checksum is wrong. The last one alerts even if the run has ended. |

- **How the workflow is ended.** The agent's code runs in a coroutine beside the root, and the root waits for "done" or "run ended". So it ends even if ADK swallows the error and waits for something else.
- **The parent** takes the outcome only from `agent_run` (E4-4), by the id it already holds, never from the child's status or its empty result. If the parent was stopped too, its own activities return `nava.RunClosed` as well.
- **A metric counts these quiet ends.** Otherwise nobody would notice a purge that deletes text too early.

**What the hourly check writes for a `nava.agent` row** (E4-3 names two of these; D7 decides `outcome`):

| Temporal says | `workflow_ref.outcome` (empty = closed, but we can't know how it ended) | `agent_run.status` |
|---|---|---|
| Failed or timed out | `failed` | `failed`, alert |
| Terminated or cancelled, and the parent is closed | `stopped` | `cancelled` |
| Terminated or cancelled, and the parent is **open** *(ADR-012-A3)* | `failed` | `failed`, with the path `on_error`, alert |
| Completed, but the rows are open | empty | `failed`, alert |
| Doesn't know it, and the parent is open | row left alone | left alone |
| Doesn't know it, and the parent is closed | empty | `cancelled` if the parent was stopped, otherwise `failed` with an alert |

```mermaid
sequenceDiagram
  participant U as Administrator
  participant API as API
  participant DB as Database
  participant A as Sleeping agent
  U->>API: Stop run
  API->>DB: lock parent, then its agents, then agent_run
  API->>DB: close all of them, audit, commit
  Note over DB: the purge deletes the text on schedule
  A->>DB: wakes later, asks for its text
  DB-->>A: text gone, run ended
  A->>A: ends, no write, no alert
```

## Evidence

- **[Rights and locks](ADR-024/E1/spikes/rights-and-locks/README.md), PostgreSQL 16.10:** `nava_app` can only cancel open runs of its own tenant, and only with the current time. In 40 rounds of stop, finish and hourly check at once, with two agents each, nothing deadlocked, and no agent was left with one row open. With the wrong order, the same test deadlocks. With `FOR SHARE`, a stop waited for a write in progress; without it, the write landed after the stop.
- **[An agent whose run has ended](ADR-024/E1/spikes/stopped-agent-wakes/README.md), real ADK and Temporal:** ten cases. With its text or without, freshly replayed or still in memory, stopped before a tool call or before a model call: no failed task, alert, write or model call. An open run whose text was gone still failed closed, also with an ended sibling.

**Not verified:** the same on the real tables, which don't exist yet, and with the real interpreter as parent. E1-2, E1-7 and E1-8 are reasoned, not run.

## Tests

| # | Test | Where |
|---|---|---|
| 1 | Stop a run whose agent waits for an approval: both `workflow_ref` rows are `stopped`, `agent_run` is `cancelled`, there is one audit entry | P24-06 |
| 2 | The same with a retention of 0 days: the next purge pass deletes the text. A text stored after the stop goes in the pass after it | TICK-1348 |
| 3 | The ten cases of the spike, on the real code: no failed task, alert, write or model call. Then the parent wakes too: its activities return `nava.RunClosed` and write nothing, and the empty result isn't taken for a success. **Run again at every upgrade of the Temporal SDK or of ADK's add-on** | TICK-1353, TICK-1354 |
| 4 | Fails closed, with the alert: a text is missing and the run is `starting`, `running` or `waiting`; the same while a sibling agent has ended; the database is down; the run has ended **and** the tenant or hash is wrong | TICK-1353 |
| 5 | Stop, finish and hourly check at once, many rounds: one wins, no deadlock, never one row open and the other closed. Must fail with the lock order reversed. Includes an hourly check that closes an agent and its parent, in two transactions, while the parent is being stopped | P24-06; hourly check part P24-04 |
| 6 | Stop while an agent is being created: the agent is ended too, or never created | P24-06 |
| 7 | `nava_app` can't set another status, reopen a run, write another column, set a `closed_at` other than the transaction's `now()` (both tables), or read, lock or change another tenant's run | TICK-1348, P24-02, isolation suite |
| 8 | `closed_at` without an ended status, and the reverse: refused by the table | TICK-1348 |
| 9 | `CloseWorkflowRef` called from `nava.agent`: refused, nothing written | TICK-1354 |
| 10 | A parent with an open outside-agent run is stopped, fails, or is closed by the hourly check: that run ends too | The task that adds outside agents |
| 11 | Every row of the hourly check's table above. An interpreter run on an `end` step that failed in Temporal: `completed`. On another step, or with a version that can't be read: `failed` | P24-04 |
| 12 | Hold an agent's write between its check and its commit, then stop the run: the write commits before the stop, or not at all. Must fail when `FOR SHARE` is removed | TICK-1354, and the task that adds outside agents |

**API scenarios added to `POST /workflow-runs/{id}:stop`:** 200 with an open agent ends all rows; the same `Idempotency-Key` again writes nothing more; 409 `run_closed` leaves `agent_run` as it was; another tenant's run is 404 and none of its rows change. Accepting a suggestion of the stopped run is refused and writes nothing.

If P24-06 merges before the AI tables exist, the later of TICK-1354 and P24-06 adds the agent part of the stop and its tests. Until S40, the publish check refuses workflows with AI steps, and S40 may not open it before this is in.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E1-R1 | The database lets the API cancel any open agent run of its own tenant, also one whose workflow wasn't stopped. Only the stop route's code prevents that. A policy that looks at the parent too would need a second table read in row security | Security & Multi-Tenancy Reviewer | A second API route writes `agent_run`, or any other policy lets `nava_app` update it. PostgreSQL joins such policies with OR, so a new one must name its own kind of run in both `USING` and `WITH CHECK` |
| E1-R2 | The quiet end rests on SDK behaviour that isn't documented: a live worker doesn't compare a completed workflow with its history. If that changes, stopped agents retry without an end until someone terminates them. They still write nothing. Test 3 catches it before an upgrade. The replay gate for a new version always compares, so it takes only histories of agents that ended by themselves | Technical Architect | Any upgrade of the Temporal SDK |

## Rejected options

| Option | Why |
|---|---|
| Let the hourly check end `agent_run` later | It looks only at open `workflow_ref` rows, and the stop has just closed them |
| A database trigger on `workflow_ref` | It can't tell `succeeded` from `failed` reliably, and an outside agent has no row there to trigger on |
| Lock all rows by rising id, parent included | Ids come from several clocks, so the parent isn't always the lowest |
| Terminate the agent in Temporal at the stop | A new right for the API over Temporal, and a second system that can fail after the database has committed. D11 already rejected it for the parent |
| Keep the text until the agent has ended in Temporal | Text would stay up to 30 days longer than the customer chose |
| Fail such workflows with the worker setting `FailWorkflow` | It would also end healthy agents on any passing fault or bad release |

| Let each activity check whether its run has ended | ADK's add-on wraps the error of its model call. In the spike that gave three tries, alerts, and a workflow closed as failed |

**Dissent:** none.

## Response, round 1

| Finding ([Technical Architect](ADR-024/E1/critique/technical-architect-round1.md)) | Answer |
|---|---|
| 2. The hourly check could break the lock order | **Accepted** in E1-4 and test 5 |
| 4, 5. "Ended" and the lookup were wrong in the spike | **Accepted** in E1-6 and test 4. The spike is corrected |
| 6. The input is decoded before the interceptors | **Accepted, with another fix.** "The input holds references only" can't hold: after a continue-as-new, E4-1 passes the saved conversation as an input. The converter returns an error there, which ends the workflow at once. Tested |
| 7. An activity's "run closed" inside ADK | **Accepted and tested.** The mapping alone wasn't enough: the guard rewrote the error type, and ADK's add-on wrapped it. Hence the check in our activity interceptor and the entry on the guard's list |
| 8. ADK could block after the error | **Accepted**, as proposed |
| 9. The parent wakes with an empty result | **Accepted** in E1-6 and test 3 |
| Condition for E1-R2 | **Accepted.** The line for `docs/pins.md` goes to TICK-1353 |

| Finding ([Security](ADR-024/E1/critique/security-round1.md)) | Answer |
|---|---|
| 1. The API could choose any closing time | **Accepted as written**, and applied to `workflow_ref` too, which had the same gap |
| 2. An agent could still write just after the stop | **Accepted as written** in E1-6, with test 12 |
| Which run is checked, the empty result, a metric, E1-R1's trigger | **Accepted** |

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects the inner workings of features that aren't built. Parity: I1–I9 unchanged.
