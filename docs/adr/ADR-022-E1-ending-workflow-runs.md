---
type: adr-erratum
id: ADR-022-E1
title: "Erratum E1 to ADR-022: what the server checks when runs are ended, when the loop is finished, and which time the history date counts from (D10, D13, R5)"
status: PROPOSED
date: 2026-12-25
issue: TICK-1609
rfc: none (corrects three statements; sources are the reviews of PR #1447 on TICK-1609)
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D10, D13 (`temporal_history_expires_by`) and R5"
deciders: "Solution Architect (author, verdict); Technical Architect (critique)"
---

# ADR-022 erratum E1: ending a tenant's workflow runs

**What changes:** when we delete a customer, the report's date for "the last traces of its automations are gone" can no longer be too early. We also now say plainly what the key that stops those automations can do if it is stolen.
**Why:** the original text described a stricter check than our server can make, a stopping rule that could never be met, and a date that could be wrong after an interrupted deletion. A customer relies on that date as proof.
**What you'll see when it's done:** the deletion report shows a date 7 days and 30 minutes after the moment we confirmed that nothing of the customer's was still running. If the deletion was interrupted and run again, the date may be later than needed, never earlier.
**Codes used below:**
- **Tenant** = one customer. **[ADR-022](ADR-022-tenant-offboarding.md)** = how a tenant is deleted. In it, **D9** lists the steps of the delete job (step 1 deletes queued workflow starts, step 2 ends the runs, step 4 deletes the tables), **D10** is the rule for step 2, **D13** is the final transaction and the deletion report, and **R5** is the accepted risk of a stolen key.
- **Temporal** = the workflow engine; a **run** is one workflow execution; to **terminate** a run is to stop it at once. Temporal keeps an ended run's **history** for 7 days, plus up to 30 minutes. **`t:<tenant>:`** = the start of every workflow id of that tenant; `<uuid>` is any tenant's id. **`outbox`** = our table of queued workflow starts and signals. **`workflow_ref`** = our table of runs started for a ticket; a workflow sets `closed_at` on its own row as it finishes.
- **`nava-offboard`** = the command that deletes a tenant, and the name on its client certificate for Temporal. **Adapter** = its Temporal client code, `internal/offboard/temporalruns`. **`EndAllRuns`** = its function for step 2, in `internal/offboard`. **`temporal_history_expires_by`** = the date in the report.
- **AR-TICK-38-04** = R5's row in the [accepted-risks register](../security/accepted-risks.md). **TICK-1609** (PR #1447) = the task that builds step 2; **TICK-1610** = the task that builds the rest of the job. **I1** = tenants are kept apart, **I7** = every step is safe to repeat ([ADR-001](ADR-001-platform-blueprint.md)).

> **Status: PROPOSED** (2026-12-25), waiting for the Technical Architect's critique.
>
> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9: I1 holds (E1-1; the Security & Multi-Tenancy Reviewer found no isolation gap on TICK-1609) and I7 holds (E1-2). The others are unchanged.

## What was wrong

| ADR-022 said | In fact |
|---|---|
| D10: the server refuses to terminate an id that doesn't start with `t:<tenant>:` | The certificate names no tenant, so the server can't know which one is being deleted. It checks only that the id starts with some well-formed `t:<uuid>:` |
| D10: repeat until two lists, from Temporal and from `workflow_ref`, both return none | Never true. Only the workflow sets `closed_at`, so the row of a terminated run stays open |
| D13: the history date counts from the last terminate | Too early if a run ended by itself after that. See the example under E1-3 |
| R5: the stolen certificate affects "availability only" | It can also list runs: ids, types and times |

## Correction

| # | Rule |
|---|---|
| **E1-1 · who checks what** | **The server** accepts two calls from this certificate. Terminate: only for an id that starts with `t:<uuid>:`, a lower-case canonical UUID. List: only the exact query `WorkflowId STARTS_WITH 't:<uuid>:' AND ExecutionStatus = 'Running'`. **`EndAllRuns` and the adapter** check that every id belongs to the tenant being deleted, before any call. A foreign id stops the job; it is never skipped. |
| **E1-2 · when step 2 is finished** | A list is empty when Temporal lists no run and every id with an open `workflow_ref` row has been terminated **by this call** of `EndAllRuns`. Two empty lists, at least 5 s apart, finish the step. There is no time limit: the job prints what is left each minute, and the operator may cancel and run it again. |
| **E1-3 · the history date** | `temporal_history_expires_by` = **the time step 2 last finished successfully** + 7 days + 30 minutes. A failed or cancelled step 2 sets no time. The job saves the time in `tenant_offboarding.report` as soon as the step finishes. If step 2 finishes again in a later run of the job, the later time replaces it. |
| **E1-4 · R5** | A stolen certificate can end any tenant's `t:<uuid>:` runs and list their ids, types and times, for a tenant whose id the thief knows. It gives no history and no payloads. `nava-operator` can already do more. Severity stays Low (AR-TICK-38-04). |

**Why E1-3 is safe.** When step 2 finishes, no run of the tenant is open. None can start later: step 1 deleted the queued starts, the process that sends them skips a tenant in `deleting`, and a child run needs a running parent. So every run ended before that moment, and its history is gone 7 days and 30 minutes after it at the latest.

**Example of the old rule failing.** The first attempt terminates one run on Monday, then loses its connection to Temporal. Another run is still open and ends by itself on Wednesday. The second attempt, on Thursday, finds nothing to terminate, so "last terminate" is still Monday. The report's date is then two days too early. This can happen because audit sealing, date sweeps, index and schema backfills, and child runs have no `workflow_ref` row. Under E1-3 the date counts from Thursday.

## Options considered

| Question | Option | Verdict |
|---|---|---|
| History date | **Time step 2 last finished** | **Chosen.** One value, no special cases. Later than the last terminate by at least 5 s, and by more after an interruption |
| | Latest terminate across all attempts, or the finish time if there was none | Rejected: the example above |
| | Read each run's close time from Temporal | Rejected. The certificate may list only running workflows; it would need a wider permission |
| Which tenant | **Check in `EndAllRuns` and the adapter** | **Chosen**, as R5 already accepted |
| | A short-lived certificate for each tenant, so the server can check | Deferred until R5's trigger, a second use of this certificate |

## Consequences

- **PR #1447 needs no change for this.** Its code already follows E1-1 and E1-2, and `EndAllRuns` keeps its signature. TICK-1610 takes the time when the call returns without an error, and doesn't use the returned `lastTerminate` for the date.
- **TICK-1610** implements E1-3. Test: the first attempt terminates a run and fails, a run without a `workflow_ref` row then ends by itself, and the second attempt terminates nothing. The date counts from the second attempt.
- **PLAN-022** (contract C1 and D-22-18) follows E1-3 (Technical Lead).
- No API, table or permission change.

## Evidence

Read in the code, not run:

- **Server checks:** `checkOffboardTerminate` and `checkOffboardList` in `temporal-server/authz/authorizer.go` (PR #1447, `11aa3bbe`). CI on that commit passed, with both CI-12 tests, ADR-022's tests for this step. Tenant B's runs stayed open.
- **Runs without a `workflow_ref` row:** `internal/outbox/outbox.go` says these starts "are not tied to a record". `workflow_ref` rows are written only for a start on a record. The children are started in `internal/fieldindex/backfill/workflow.go`.
- **Retention of 7 days plus up to 30 minutes:** the Technical Architect's check for ADR-022, item U3 in `docs/adr/ADR-022/critique/technical-architect-round1.md`.

## Competitive Gate (ADR-008)

The check that a decision does not leave us behind competitors ([ADR-008](ADR-008-competitive-gate.md)).

**Result:** N/A. It corrects an internal deletion step; nothing a customer can compare changes.
