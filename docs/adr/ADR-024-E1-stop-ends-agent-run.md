---
type: adr-erratum
id: ADR-024-E1
title: "Erratum E1 to ADR-024: a stop also ends the agent run, and a finished run isn't shown as failed"
status: PROPOSED
date: 2026-12-26
issue: TICK-1719
rfc: "none (a gap found by the Technical Lead on TICK-1339, and question C3 of PLAN-024)"
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D7 (dead runs) and D11 (stop, rights of nava_app); [[ADR-012-E4-agent-plain-ids-and-adk-ceiling]] E4-3; RFC-030 D37 (5) and (6)"
evidence: "docs/adr/ADR-024/E1/spikes/rights-and-locks/README.md; docs/adr/ADR-024/E1/spikes/stopped-agent-wakes/README.md"
deciders: "Solution Architect (author); Technical Architect and Security & Multi-Tenancy Reviewer (review pending)"
---

# ADR-024 erratum E1: a stop also ends the agent run

**Status: PROPOSED, 2026-12-26.** Waits for the Technical Architect and the Security & Multi-Tenancy Reviewer.

**What changes:** when an administrator stops a workflow, the AI agent working for it is marked as ended too, in the same step. And a workflow that finished its work is never shown as failed only because its last bookkeeping step failed.
**Why:** today's design ends the agent's entry in the list of running workflows, but not the agent's own record. That record would stay open, and the ticket text saved with it would never be deleted.
**What you'll see when it's done:** nothing yet, because neither part is built. Once they are, a stopped workflow's agent shows as cancelled, and its saved text is deleted on the customer's normal schedule.

**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D7** = its rule for how a run ends, with an **hourly check** for runs that ended without telling us. **D11** = its rule for stopping a run. **[ADR-012-E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)** = how agent runs are addressed; **E4-3** is its rule for creating one. **RFC-030 D37** = the [rule](ADR-012/rfc/RFC-030-ai-in-workflows.md) for the converter. **PLAN-024 C3** = the plan's question on the hourly check.
- **Tenant** = one customer. **Run** = one execution of a workflow for one record. **Interpreter** = the Temporal workflow that executes it; **Temporal** = our workflow engine. **`nava.agent`** = the child workflow that the interpreter, its **parent**, starts for our own AI agent. **Outside agent** = a customer's own agent, called by the interpreter itself, so it has no child workflow.
- **`workflow_ref`** = the table with one row per running workflow, parent or agent. **Its `outcome`** = `completed`, `failed` or `stopped`. **`agent_run`** = the table with one row per agent run, of either sort. **`agent_run.workflow_id`** = the parent's workflow id. An `agent_run` is **open** while its status is `starting`, `running` or `waiting`, and **ended** once it is `succeeded`, `failed` or `cancelled`.
- **`agent_payload`** and **`agent_turn`** = the agent's stored text. **Purge** = the job that deletes expired rows. **Converter** = our code that keeps that text out of Temporal's history and loads it when needed. **History** = Temporal's record of a workflow, which it re-runs the code against when the workflow wakes. **ADK** = the library that runs the agent's loop.
- **`nava_app`**, **`nava_worker`** = the database roles of the API and of the workers. **`FOR SHARE`** = a row lock that lets others read but not change. **`CloseWorkflowRef`** = the existing activity that closes a `workflow_ref` row.
- **TICK-1348, 1353, 1354** = the tasks for the AI tables, the converter and the agent loop. **TICK-1677** = the run view story: **P24-04** is its hourly check, **P24-06** its stop route.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead. Tenant isolation (I1, I2): `nava_app` gets one new right, held to its own tenant by row security. Nothing happens twice (I7): kept, because one transaction ends both rows. The others aren't touched.

## Decision

| # | Decision |
|---|---|
| **E1-1 · both rows or neither** | No transaction closes a `nava.agent` row of `workflow_ref` without also ending its `agent_run`. This binds the three places that close one: the agent's own finish, the stop and the hourly check. Each closes the `workflow_ref` row with `closed_at IS NULL`. If that changes no row, another place was first, and it writes nothing more. `CloseWorkflowRef` refuses the kind `nava.agent` with an error that isn't retried. |
| **E1-2 · outside agents** | Such a run has no `workflow_ref` row of its own. So whatever closes the **parent's** row also ends the parent's open outside-agent runs, in the same transaction: as `cancelled` if the parent was stopped, otherwise as `failed`. This includes the interpreter's own last step. |
| **E1-3 · the stop** | One transaction, in this order: (1) lock the parent's row; if it isn't open, 409 `run_closed`. (2) In a new statement, lock the open `workflow_ref` rows of its agents, found by `agent_run.workflow_id`. (3) Lock the open `agent_run` rows. (4) Set `closed_at` and `outcome = 'stopped'` on the first two, `closed_at` and `status = 'cancelled'` on the third, and write the audit entry. An agent being created meanwhile isn't missed: E4-3 creates it while holding the parent's row `FOR SHARE`, so the stop waits for it. |
| **E1-4 · lock order** | The record, if it is locked at all; then the parent's `workflow_ref` row; then agents' `workflow_ref` rows by rising id; then `agent_run` rows by rising id. **Parent first, not lowest id first:** ids come from the clocks of several machines, so an agent's id can be lower than its parent's. Whoever holds an agent's row never asks for its parent's. |
| **E1-5 · rights and table rules** | See the SQL below. |
| **E1-6 · an agent that wakes after the stop** | It can sleep in Temporal for up to 30 days, and its text may be gone by then.<br/>• **Text still there:** its next activity finds the run ended, writes nothing, calls no model and returns `run_closed`, which isn't retried. The workflow ends.<br/>• **Text gone:** if a stored text is **missing**, the converter reads the run's `agent_run` row in the same tenant. If the run has ended, the workflow ends as completed, with an empty result, no failed task and no alert. Our own outermost interceptor ends it, because ADK would turn the converter's error into an ordinary one and carry on.<br/>• **Everything else fails closed with the alert, as in D37 (5):** an open run, no `agent_run` row, a database that can't be reached, or a wrong tenant or hash. |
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
    AND status = 'cancelled' AND closed_at IS NOT NULL);
```

- **The check** exists because the purge reads `closed_at` and everyone else reads `status`. The two must not differ.
- **The index** lets the stop find a run's agents without reading the whole table.

**What the hourly check writes for a `nava.agent` row** (E4-3 names two of these; D7 decides `outcome`):

| Temporal says | `workflow_ref.outcome` | `agent_run.status` |
|---|---|---|
| Failed or timed out | `failed` | `failed`, alert |
| Terminated or cancelled | `stopped` | `cancelled` |
| Completed, but the rows are open | none | `failed`, alert |
| Doesn't know it, and the parent is open | row left alone | left alone |
| Doesn't know it, and the parent is closed | none | `cancelled` if the parent was stopped, otherwise `failed` with an alert |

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

- **[Rights and locks](ADR-024/E1/spikes/rights-and-locks/README.md), PostgreSQL 16.10:** `nava_app` can only cancel open runs of its own tenant. In 40 rounds of stop, finish and hourly check at once, with two agents each, nothing deadlocked, and no agent was left with one row open. With the wrong order, the same test deadlocks.
- **[A stopped agent wakes](ADR-024/E1/spikes/stopped-agent-wakes/README.md), real ADK and Temporal:** with its text gone, the workflow completed with no failed task, alert, write or model call. An open run with its text gone still failed closed.

**Not verified:** the same on the real tables, which don't exist yet. E1-2, E1-7 and E1-8 are reasoned, not run.

## Tests

| # | Test | Where |
|---|---|---|
| 1 | Stop a run whose agent waits for an approval: both `workflow_ref` rows are `stopped`, `agent_run` is `cancelled`, there is one audit entry | P24-06 |
| 2 | The same with a retention of 0 days: the next purge pass deletes the text. A text stored after the stop goes in the pass after it | TICK-1348 |
| 3 | The agent of a stopped run wakes, with its text and without: it ends with no failed task, alert, write or model call. Run again at every upgrade of the Temporal SDK | TICK-1353, TICK-1354 |
| 4 | A text is missing and the run is open, or the database is down and the run has ended: fails closed, with the alert | TICK-1353 |
| 5 | Stop, finish and hourly check at once, many rounds: one wins, no deadlock, never one row open and the other closed. Must fail with the lock order reversed | P24-06; hourly check part P24-04 |
| 6 | Stop while an agent is being created: the agent is ended too, or never created | P24-06 |
| 7 | `nava_app` can't set another status, reopen a run, write another column, or read, lock or change another tenant's run | TICK-1348, isolation suite |
| 8 | `closed_at` without an ended status, and the reverse: refused by the table | TICK-1348 |
| 9 | `CloseWorkflowRef` called from `nava.agent`: refused, nothing written | TICK-1354 |
| 10 | A parent with an open outside-agent run is stopped, fails, or is closed by the hourly check: that run ends too | The task that adds outside agents |
| 11 | Every row of the hourly check's table above. An interpreter run on an `end` step that failed in Temporal: `completed`. On another step, or with a version that can't be read: `failed` | P24-04 |

**API scenarios added to `POST /workflow-runs/{id}:stop`:** 200 with an open agent ends all rows; the same `Idempotency-Key` again writes nothing more; 409 `run_closed` leaves `agent_run` as it was; another tenant's run is 404 and none of its rows change. Accepting a suggestion of the stopped run is refused and writes nothing.

If P24-06 merges before the AI tables exist, the first of TICK-1354 and P24-06 to find both in `main` adds the agent part of the stop and its tests. **Publishing workflows with AI steps stays off until then.**

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E1-R1 | The database lets the API cancel any open agent run of its own tenant, also one whose workflow wasn't stopped. Only the stop route's code prevents that. A policy that looks at the parent too would need a second table read in row security | Security & Multi-Tenancy Reviewer | A second API route writes `agent_run` |
| E1-R2 | The quiet end rests on SDK behaviour that isn't documented: a live worker doesn't compare a completed workflow with its history. If that changes, stopped agents retry without an end until someone terminates them. They still write nothing. Test 3 catches it before an upgrade. Histories that ended this way can't be used in the replay gate for a new version, which always compares | Technical Architect | Any Temporal SDK upgrade |

## Rejected options

| Option | Why |
|---|---|
| Let the hourly check end `agent_run` later | It looks only at open `workflow_ref` rows, and the stop has just closed them |
| A database trigger on `workflow_ref` | It can't tell `succeeded` from `failed` reliably, and an outside agent has no row there to trigger on |
| Lock all rows by rising id, parent included | Ids come from several clocks, so the parent isn't always the lowest |
| Terminate the agent in Temporal at the stop | A new right for the API over Temporal, and a second system that can fail after the database has committed. D11 already rejected it for the parent |
| Keep the text until the agent has ended in Temporal | Text would stay up to 30 days longer than the customer chose |
| Fail such workflows with the worker setting `FailWorkflow` | It would also end healthy agents on any passing fault or bad release |

**Dissent:** none so far.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects the inner workings of features that aren't built. Parity: I1–I9 unchanged.
