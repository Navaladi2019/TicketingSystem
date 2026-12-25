---
type: adr-erratum
id: ADR-022-E1
title: "Erratum E1 to ADR-022: what the server checks when runs are ended, when the loop is finished, and which time the history date counts from (D10, D13, R5)"
status: ACCEPTED
accepted: 2026-12-25 (Solution Architect verdict, TICK-1609, PR #1454)
date: 2026-12-25
issue: TICK-1609
rfc: none (corrects three statements; sources are the reviews of PR #1447 on TICK-1609)
supersedes: none
amends: "[[ADR-022-tenant-offboarding]] D10, D13 (`temporal_history_expires_by`) and R5"
deciders: "Solution Architect (author, verdict); Technical Architect (round 1 CHANGES: two additions to E1-3, both taken in rev 1)"
---

# ADR-022 erratum E1: ending a tenant's workflow runs

**What changes:** when we delete a customer, the report's date for "the last traces of its automations (background processes that move its tickets along) are gone" is no longer too early after an interrupted deletion. We also now say plainly what the key that stops those automations can do if it is stolen.
**Why:** the original text described a stricter check than our workflow server can make, a stopping rule that could never be met, and a date that could be wrong after an interrupted deletion. A customer relies on that date as proof.
**What you'll see when it's done:** the deletion report shows a date 7 days and 30 minutes after the moment we confirmed that nothing of the customer's was still running. If the deletion was interrupted and run again, the date may be later than needed. One rare case where it could still be too early is listed under "Known limit".
**Codes used below:**
- **Tenant** = one customer. **[ADR-022](ADR-022-tenant-offboarding.md)** = how a tenant is deleted. In it, **D9** lists the steps of the delete job (1 deletes queued workflow starts, 2 ends the runs, 3 cleans up the login system, 4 deletes the tables' rows, 5 blanks what is kept, 6 frees the email domains), **D10** is the rule for step 2, **D13** is the final transaction and the deletion report, and **R5** is the accepted risk of a stolen key, that is, the client certificate below. A tenant's state goes from **`closing`** (frozen, can be undone) to **`deleting`** (approved; the job runs only now) to `deleted`. **`tenant_offboarding`** = the table that holds the approvals and the report.
- **Temporal** = the workflow engine; a **run** is one workflow execution; to **terminate** a run is to stop it at once. Temporal keeps an ended run's **history** for 7 days, plus up to 30 minutes. **`t:<tenant>:`** = the start of every workflow id of that tenant; `<uuid>` is any tenant's id. **`outbox`** = our table of queued workflow starts and signals; the **relay** is the process that sends them. It **claims** a row for 30 s (its **lease**), and must send it within the first 15 s. **`workflow_ref`** = our table of runs started for a ticket; a workflow sets `closed_at` on its own row as it finishes.
- **`nava-offboard`** = the command that deletes a tenant, and the name on its client certificate for Temporal. **Adapter** = its Temporal client code, `internal/offboard/temporalruns`. **`EndAllRuns`** = its function for step 2, in `internal/offboard`; it returns `lastTerminate`, the time of its last terminate. **`nava-operator`** = our staff's own Temporal certificate, which may make about 50 kinds of call. **`temporal_history_expires_by`** = the date in the report.
- **AR-…** = rows in the [accepted-risks register](../security/accepted-risks.md); AR-TICK-38-04 is R5's. **TICK-1609** (PR #1447) = the task that builds step 2; **TICK-1610** = the task that builds the rest of the job. **PLAN-022** = [the plan](../delivery/plan-adr-022.md) for ADR-022; C1 and D-22-18 are its interface and its decision on step 2. **I1** = tenants are kept apart, **I6** = only the relay starts or signals workflows, **I7** = every step is safe to repeat ([ADR-001](ADR-001-platform-blueprint.md)).

> **Status: ACCEPTED**, rev 1 (2026-12-25), by the Solution Architect.
>
> **Rev 1, from the Technical Architect's critique.** Taken: the job waits out the relay's lease before step 2 (E1-5), and a run found at the final check sends the job back to step 2 (E1-6). The critique counted the 30 s from the commit of `closing`. E1-5 counts from the end of step 1, which is always later and needs no saved time.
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
| **E1-2 · when step 2 is finished** | A list is empty when Temporal lists no run and every id with an open `workflow_ref` row has had a terminate sent **by this call** of `EndAllRuns`. A run that had already ended counts as terminated. Two empty lists, at least 5 s apart, finish the step. There is no time limit: the job prints what is left each minute, and the operator may cancel and run it again. |
| **E1-3 · the history date** | `temporal_history_expires_by` = **the time step 2 last finished successfully** + 7 days + 30 minutes. A failed or cancelled step 2 sets no time. The job saves the time in `tenant_offboarding.report` as soon as the step finishes. If step 2 finishes again, in this attempt or a later one, the later time replaces it. |
| **E1-4 · R5** | A stolen certificate can end any tenant's `t:<uuid>:` runs and list their ids, types and times, for a tenant whose id the thief knows. It gives no history and no payloads. `nava-operator` can already do more. Severity stays Low (AR-TICK-38-04). |
| **E1-5 · wait for the relay** | Step 2 makes its first list at least **30 s after step 1 finished**, in every attempt of the job. A start that the relay had already claimed is by then with Temporal, where step 2 finds it, or was never sent. |
| **E1-6 · the last check** | If D13's check for 0 open runs finds one, the job goes back to step 2, which ends it and saves a new time (E1-3). Step 1 and its wait are not repeated. Steps 3 to 6 run again and find nothing left to do. After 3 returns the job stops with an error, as D13 already does for leftover rows. The report is written only when that check finds none. |

**Why E1-3 is safe.** When step 2 finishes, no run of the tenant is open, apart from the known limit below. None can start later. Every start except a child's goes through the relay (I6), background runs included: step 1 deleted the queued starts, the relay skips a tenant in `deleting`, any start it had already claimed was sent before the first list (E1-5), and a child run needs a running parent. That last point holds because no platform workflow sets `ParentClosePolicy: ABANDON`, the Temporal setting that lets a child outlive its parent; **a change that sets it must revisit E1-3**. So every run ended before that moment, and its history is gone 7 days and 30 minutes after it at the latest.

**Known limit.** Temporal updates its list of running workflows a moment after the run itself, and we have not measured that delay on our stack. A run with no `workflow_ref` row could be missing from both of step 2's lists. The check in E1-6 comes after steps 3 to 6 and catches it if it is listed by then. A run that stays unlisted through all three lists would be missed, and the date could be too early for that run. We accept this (`AR-TICK-1609-01`, low): it needs a delay longer than those steps take. Look again if Temporal's list is ever seen more than 5 s behind; a job sent back by E1-6 is one sign of that, and prints it.

**Example of the old rule failing.** The first attempt terminates one run on Monday, then loses its connection to Temporal. Another run is still open and ends by itself on Wednesday. The second attempt, on Thursday, finds nothing to terminate, so "last terminate" is still Monday. The report's date is then two days too early. This can happen because some runs have no `workflow_ref` row: those that seal the audit log, check due dates or fill in new fields and indexes on old tickets, and child runs. Under E1-3 the date counts from Thursday.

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
- **TICK-1610** implements E1-3, E1-5 and E1-6. Tests: step 2 makes no list in the first 30 s after step 1 (with a fake clock); a run that shows up only at the final check is ended, and the date counts from the second finish of step 2; and the interrupted case: the first attempt terminates a run and fails, another run without a `workflow_ref` row then ends by itself, and the second attempt terminates nothing. The date counts from the second attempt.
- **PLAN-022** (contract C1 and D-22-18) follows E1-3, E1-5 and E1-6 (Technical Lead).
- No API, table or permission change.

## Evidence

Read in the code, not run:

- **Server checks:** `checkOffboardTerminate` and `checkOffboardList` in `temporal-server/authz/authorizer.go` (PR #1447, `11aa3bbe`). CI on that commit passed, with both CI-12 tests, ADR-022's tests for this step. Tenant B's runs stayed open.
- **Runs without a `workflow_ref` row:** `internal/outbox/outbox.go` says these starts "are not tied to a record". `workflow_ref` rows are written only for a start on a record. The children are started in `internal/fieldindex/backfill/workflow.go`.
- **The relay's lease and send deadline:** `internal/relay/relay.go` (30 s by default; no command sets another value) and `Poll` in `internal/relay/dispatch.go` (half the lease). If the lease is ever raised, E1-5's wait must follow.
- **No `ABANDON`:** the Technical Architect searched `internal/`. That a child start still waiting when its parent is terminated is dropped is how Temporal is understood to work; it was not checked in the 1.29.7 source.
- **Retention of 7 days plus up to 30 minutes:** the Technical Architect's check for ADR-022, item U3 in `docs/adr/ADR-022/critique/technical-architect-round1.md`.

## Competitive Gate (ADR-008)

The check that a decision does not leave us behind competitors ([ADR-008](ADR-008-competitive-gate.md)).

**Result:** N/A. It corrects an internal deletion step; nothing a customer can compare changes.
