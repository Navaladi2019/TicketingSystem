<!-- Archived from TICK-1738 comment 01a2b28b-1893-7614-bd07-554c9ec274dc, 2026-12-26T13:29:49Z. Mention links are shown as plain names. -->

**VERDICT: CHANGES.** Postgres & Data Modeling, Q4. The policy, the two indexes and the missing foreign key all hold. **Two points block, both because rows are purged while a run can still need them.** Each can lead to a second Jira issue or a wrong "it worked". Both fixes are small.

**How I checked:** I ran the section 4 DDL on PostgreSQL 16.10 with 200,000 event rows and 100,000 workflow rows, 100 tenants, half the rows in one tenant, and forced row security. It ran in a container with 1 CPU and 1 GB on a shared laptop, with cut-down tables and no PgBouncer. This tests function and page counts, not speed. The scripts and output are attached.

## Blocking

### PG-1 · "Unknown" turns into "it worked" after 7 days (S6 row 2, S9)
- **Cause:** S6 reads the call row to see whether a `once` call is still `started`. Call rows are purged after 7 days (ADR-023-A1). A failed run can be retried for 30 days.
- **Failing case:** an app swallows `outcome_unknown` and ends normally. Our own next walk then fails. An admin clicks **Retry** on day 8, and the new run takes over the execution.
- **Tested:** the way out was `on_unknown` before the call-row purge and **`next`** after it.
- **A second gap:** `nava_app` has no rights on call rows (RFC-051 §3), so the run page can't work out `may_have_sent` from them.
- **Fix:** add `app_execution.unanswered boolean NOT NULL DEFAULT false`.
  - The worker recomputes it ("does any call row say `started`?") in every transaction that claims a call or stores its result, while the execution is open. A stop then freezes the right value.
  - S6, S9 and the run page read only this column, never the call rows.
  - `nava_worker` gets UPDATE on it. `nava_app` only reads it.

### PG-2 · A purged execution is booked a second time (S4)
- **Cause:** "insert the execution, or find the one this run already has" can't tell "never booked" from "booked and purged". Executions go 32 days after creation, whatever state the run is in.
- **Failing case:** the app creates the issue, then the tenant is suspended for 33 days, which holds `NextStep`. When the tenant returns, `NextStep` finds no row.
- **Tested:** the repeated booking gave `INSERT 0 0` before the purge and **`INSERT 0 1`** after it. That is a new execution, so a second call.
- **Fix, for S4 and S5:** `NextStep` may insert only in the transaction that **moves** the saved position to this step. If the position is already this step, or `workflow_ref.app_execution_id` is set, a missing row is final. The run fails with a fixed code such as `app_result_expired`, and Retry answers 409 `not_retryable`.
- The Technical Architect's F1 fix needs the same rule: `AppWaitState` must have an answer for "no row".

**Tests:** add both cases to CI-W5, with the purge run as `nava_purge`.

## What you asked

| Item | Result | Evidence |
|---|---|---|
| **Policy `app_execution_app_stop`** | **Confirmed** | `nava_app` could only close an open workflow execution of its own tenant as `cancelled`. Another outcome, `acted`, `result`, an event's row, a closed row and another tenant's row were all refused or not found |
| **Unique `(tenant_id, run_id, step_id)`** | **Confirmed.** It also serves the stop, so that needs no index of its own | The stop's lookup read 4 buffers |
| **Count index for S12** | **Confirmed, if the query is written as in PG-3** | 8 buffers |
| **No foreign key to `workflow_ref`** | **Confirmed.** `workflow_ref.app_execution_id` must not have one either | With a key, purging the run failed with a foreign key error. The rows are purged at different times |
| **Cost for ticket saves with event handlers** (section 7, point 4) | **Almost nothing in storage** | Row size 174 → 175 bytes, table size unchanged, and no entries in the two new indexes. Time per save is still for SP-1 |
| **Cost per workflow execution** | About 235 bytes for the two new indexes | 8.8 MB and 14 MB for 100,000 rows |

## Non-blocking, please include in rev 1

| # | Finding | Change |
|---|---|---|
| **PG-3** | `trigger_kind IN ('event','workflow')` can't use either partial index: **7,570 buffers**, a full table scan. A `trigger_kind = $1` parameter in a generic plan does the same | Write the count as `UNION ALL`, one arm per kind, with the kind as a fixed text and `LIMIT 21` outside. Check the plan in CI-W8 |
| **PG-4** | **Publish and upgrade at the same moment both pass.** Tested: the installation was on version 2, and a newly published workflow used the handler that version 2 had removed. A foreign key doesn't prevent it. It isn't blocking, because the run takes `handler_changed` | Publish locks the installation row `FOR SHARE`, then reads its version. The upgrade locks it `FOR NO KEY UPDATE`, then reads `workflow_app_use` in a separate statement. Both orders gave the right result |
| **PG-5** | Only switched-on workflows block an upgrade. So: switch the workflow off, upgrade, switch it on, and it is broken | Switching on runs the same handler check under the same lock |
| **PG-6** | The CHECK must also keep the new columns empty for other kinds | `CASE WHEN trigger_kind = 'workflow' THEN num_nulls(record_id, origin_id, run_id, step_id, definition_version_id, due_at) = 0 ELSE num_nonnulls(run_id, step_id, definition_version_id, due_at, result) = 0 END` |
| **PG-7** | `nava_app` may insert executions. It couldn't forge a workflow one in my test, but only because its INSERT right left out the new columns | State that `nava_app` gets no INSERT on the new columns, and add it to CI-W9 |
| **PG-8** | `workflow_app_use` lists no foreign keys (also SEC-N7) | `(tenant_id, installation_id)` and `(tenant_id, definition_version_id)`. The second points to the existing unique key `(tenant_id, id)` |

On SEC-N3: our migrations write one policy per command, so nothing widens the stop policy today. I agree the ADR should say it stays the only UPDATE policy for `nava_app` on this table.

**Rollout:** if `app_execution` already holds rows by then, adding the columns doesn't rewrite the table. Add the CHECK as `NOT VALID` and validate it afterwards, and build both indexes `CONCURRENTLY`, each in its own migration.

**Not tested:** the `unanswered` column, the rule in PG-2's fix, deadlocks (CI-W4), and anything about speed.

**For the re-check I need only PG-1 and PG-2 resolved.**

RESULT: DONE
VERDICT: CHANGES
