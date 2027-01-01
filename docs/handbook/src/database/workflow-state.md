---
title: "Workflow state"
section: database
status: delivered
tables: [workflow_definitions, workflow_definition_versions, workflow_drafts, workflow_ref, workflow_cause, cascade_start, date_sweep_head, date_sweep_state, date_trigger_fired, workflow_walk_log]
adrs: [ADR-001, ADR-001-A5, ADR-012, ADR-019, ADR-021, ADR-021-E1, ADR-024, ADR-019-A3, ADR-024-E1, ADR-024-E2, ADR-012-A3, ADR-024-E4]
stories: [S11b, S36, S77, S78, S90, S80, S89, S37, S88]
sources: [docs/data/cascade-start.md, docs/data/purge-indexes.md, docs/data/workflow-definitions.md, db/audited-tables.yaml, docs/data/date-triggers.md, db/migrations/20261218140000_date_sweep.sql, db/migrations/20261218140100_date_sweep_validate.sql, db/grants.yaml, internal/datesweep/predicate.go, docs/data/platform-tables.md, db/migrations/20261227110000_workflow_ref_signal_seq.sql, db/migrations/20261227120000_workflow_ref_outcome.sql, db/migrations/20261227190000_workflow_ref_position.sql, db/migrations/20261229230000_workflow_drafts.sql, db/migrations/20261229230100_workflow_definitions_enabled.sql, db/migrations/20261229230200_workflow_definition_versions_names.sql, db/migrations/20261229230300_workflow_ref_retry.sql, db/migrations/20261229230600_workflow_ref_retry_of_index.sql, db/migrations/20261229230700_workflow_ref_open_index.sql, internal/workflowdefs/drafts.go, internal/workflowdefs/state.go, docs/spikes/tick1563-sp3.md, docs/data/entity-actions.md, db/migrations/20261230020000_workflow_ref_stop_starters.sql, db/migrations/20261230020100_workflow_walk_log.sql, internal/workerguard/position.go, db/migrations/20261231020200_workflow_ref_failed_index.sql, db/migrations/20261231020300_workflow_ref_open_retry_index.sql, db/migrations/20261231010500_workflow_ref_ai_applied.sql, internal/workflowruns/board.go]
tests: [TestP1902TriggerAndAuditChecks, TestP1902TableRules, TestP1902TenantIsolation, TestP1902CrossTenantForeignKeys, TestP1902PurgePolicyIsDeadPredicate, TestP1902Grants, TestP1902UpDownUp, TestP1902SweepPlans, TestTICK1345SeedUpDownUp, TestTICK1345SignalSeqGrants, TestTICK1676OutcomeUpDownUp, TestTICK1676OutcomeChecks, TestTICK1589PositionUpDownUp, TestTICK1882DraftsTenantIsolation, TestTICK1882Rights, TestTICK1882OnOff, TestTICK1882Limits, TestTICK1882RetryColumns, TestTICK1882OpenRunsPlan, TestTICK1882UpDownUp, TestTICK1882DownRefuses, TestTICK1644Pin, TestTICK1957WalkLogTenantIsolation, TestTICK1957Rights, TestTICK1957WalkLogLimits, TestTICK1957AppStopsOnlyOpenRuns, TestTICK1957OneAppUpdatePolicy, TestTICK1957PolicyIsPinned, TestTICK1957Starters, TestTICK1957PurgeTakesTheLog, TestTICK1957UpDownUp, TestWalkLog_WhenARowIsWritten, TestWalkLog_ARefusedSaveLogsNothing, TestRunCheckRolloutBooksOneCheckPerTenantWithWorkflows, TestRetryClaimRows, TestTICK1348AIApplied, TestWorkflowBoardPlans]
---

Workflow definitions, and the small tables that track workflow starts:

- **`workflow_definitions`** and **`workflow_definition_versions`** (S11b,
  P3-40): a tenant's published workflow definitions on an entity type. Each
  version is immutable and keeps the exact body bytes (`body_sha256` is
  checked), the step ids the server assigned (`step_ids`) and its trigger
  (`trigger_on` `record.created`, `record.updated` or, since S77,
  `date.due`, and
  `trigger_entity_definition_id`). `workflow_definitions.current_version` is
  the version new runs start on. The records pipeline's event sink finds the
  definitions a write fires through the index
  `workflow_definition_versions_trigger`, and leaves out those that are
  [switched off](#drafts-on-and-off-and-retries-s90). Both tables are audited under the
  `workflow_definition` subject type.
- **`workflow_drafts`** (S90): the one saved, unpublished version of a
  workflow. See [below](#drafts-on-and-off-and-retries-s90).
- **`workflow_ref`**: one row per start queued in the outbox, linking the
  outbox row to its record. The final activity, a person's stop or
  the hourly check sets `closed_at`, and `nava_purge` deletes rows closed more than 30 days ago, once none of the
  run's own signals is due for purge. Since S36 the row also holds the run's signal counter, its
  position and [how it ended](#where-a-run-is-and-how-it-ended-s36). While a run waits on
  its record's `record_changed` signal, `record_changed_signal_id` holds that
  signal's id (S11b). The event sink signals only those runs, found through
  the index `workflow_ref_waiting`.
- **`workflow_walk_log`** (S89): the steps each run took. See
  [below](#step-log-starters-and-the-right-to-stop-s89).
- **`workflow_cause`** (S11b, D-3-29): the causation (origin and depth) of
  each delivered start or signal row, written in the same transaction as the
  outbox row. A workflow's record write takes its causation only from its
  run's newest row (index `workflow_cause_ref_newest`), never from the
  workflow's input.
- **`cascade_start`**: the start key of a cascade (ADR-001-A5). A write
  caused by a workflow carries the origin of the chain that caused it. A
  definition starts at most once per `(tenant, origin, record)`: the start
  claims its row with `INSERT ... ON CONFLICT DO NOTHING`, so a cycle cannot
  start the same workflow twice. It is insert-only. Since S11b,
  `definition_id` is a foreign key to `workflow_definitions`, added `NOT VALID`
  and validated in a separate migration.

`workflow_ref`, `workflow_cause` and `cascade_start` are exempt from the audit
log, because the write that queued the start is audited. The exceptions
are a person's [stop](audit.md#stopping-a-workflow-run-s89) and
[retry](audit.md#retrying-a-workflow-run-s88), which have their own entries.
`workflow_walk_log` is exempt because it holds only ids and times.
`workflow_drafts` is exempt because a draft changes nothing that runs; publishing it writes the
entry.

## Where a run is and how it ended (S36)

[S36](../stories/s36.md) adds these columns to `workflow_ref`
(ADR-012 D11, ADR-021, ADR-024 D6 and D7; PRs #1518, #1529 and #1540). What
writes them is on
[the interpreter page](../workflows/nava-interpreter.md#the-saved-position-s36).

| Columns | Hold | Written |
|---|---|---|
| `signal_seq` | the number of the last signal booked for the run | by whoever [signals the run](../workflows/outbox-relay-worker.md#signal-numbers-s36) |
| `step_id`, `cause` | the step the run is at, the delivery that brought it there | by each `NextStep` |
| `definition_version_id` | the version the run follows | when the run starts, and by each `NextStep` |
| `wait_until` | when the wait ends; empty for a step that doesn't wait | by `NextStep`, when the step changes |
| `signal_taken_seq` | the number of the last signal the run used or dropped | by `NextStep`; never goes down |
| `walk_step_id`, `walk_scheduled_at`, `walk_attempt` | the `NextStep` call that saved the position. **Don't show the last two or read them as the newest attempt** ([ADR-024-E2](../adr/adr-024-e2.md)) | by `NextStep` |
| `definition_id` | the workflow definition | at the start; a run open at the upgrade gets it from its next `NextStep` |
| `position_tracked` | `true` if the run started on this release, so that every signal it took is recorded | at the start, never updated |
| `outcome` | `completed`, `failed` or `stopped`; only on a closed row | by the close |
| `failed_step_id`, `failure_code` | the step and a [fixed word](../workflows/nava-interpreter.md#how-a-run-ends-s36); only with `failed`, and either may be empty | by the close |

To see where the open runs are, and why others failed (as a role that may read
the tenant's rows):

```sql
SELECT record_id, step_id, wait_until, signal_taken_seq, signal_seq,
       closed_at, outcome, failed_step_id, failure_code
  FROM workflow_ref ORDER BY created_at DESC LIMIT 10;
```

- **A closed row without an outcome** means "result not recorded": the run
  closed before S36, or the [hourly check](../workflows/run-check.md) closed it
  because Temporal called it completed or didn't know it. Never read it as
  `completed`.
- **Two CHECKs** enforce the rules for the three outcome columns
  (`TestTICK1676OutcomeChecks`). They don't list the failure codes, so a new
  word needs no migration.
- **No foreign keys** on the new columns: what the ids name can be purged first.
- **Grants.** `nava_app` may update `signal_seq`, through the policy
  `workflow_ref_update_app` (`TestTICK1345SignalSeqGrants`), and since S89 it
  may also [stop an open run](#step-log-starters-and-the-right-to-stop-s89). `nava_worker` may
  update every new column but `position_tracked`.
- **`fillfactor` is 80** on pages written from now on, to leave room for the
  position updates.
- **Migrations:** `20261227110000` (counter; open runs start at their record's
  version), `20261227120000` and `20261227120100` (outcome, then its CHECKs
  validated), `20261227190000` (position). Locks and plans:
  `docs/data/platform-tables.md`.

## Drafts, on and off, and retries (S90)

[S90](../stories/s90.md) (ADR-024 D1, D5, D9; TICK-1882, PR #1556). Design
note: `docs/data/workflow-definitions.md`.

| Where | Columns | Hold |
|---|---|---|
| `workflow_drafts` (new) | `key`, `body`, `layout`, `name`, `labels`, `result_labels` | the draft as the admin saved it. The body may be no valid workflow |
| | `id`, `version` | together the `ETag`. Every new draft gets a new `id`, so the `ETag` of a discarded draft never fits a later one |
| | `base_version` | the published version it was made from; 0 = never published |
| `workflow_definitions` | `enabled`, `switched_off_at` | whether new starts are allowed, and since when not. Every older workflow is on |
| `workflow_definition_versions` | `layout`, `name`, `labels`, `result_labels` | what the builder shows of a version; empty for older ones. They change nothing that runs |
| `workflow_ref` | `retry_of`, `write_key_run_id`, `start_step_id` | for a [retried run](../workflows/nava-interpreter.md#the-start-of-a-retried-run-s90): the failed run, the run whose write key the first step uses, and that step. All three are set or none is. The [retry route](#the-board-and-retry-s88) writes them |

- **One draft per key,** shared by the tenant's admins. There is no foreign key
  to `workflow_definitions`, because a draft exists before its workflow does.
- **Size limits,** as CHECKs: body 1,048,576 bytes, layout 262,144, labels and
  result labels 65,536 each, name 200 characters (`TestTICK1882Limits`). The
  limit of 500 drafts per tenant is in the code, not in the table.
- **Rights.** Only `nava_app` reaches drafts, in its own tenant
  (`TestTICK1882Rights`, `TestTICK1882DraftsTenantIsolation`). It never updates
  `tenant_id`, `key`, `id`, `created_by` or `created_at`.
- **A switch needs its audit entry:** `audit_commit_check` covers `enabled` and
  `switched_off_at`, so without an `enable` or `disable` entry the transaction
  fails at commit (`TestTICK1882OnOff`).
- **One retry per failed run:** the unique index `workflow_ref_retry_of`
  (`TestTICK1882RetryColumns`).
- **`workflow_ref_open`** is the index that `draft:check` and
  [the board](#the-board-and-retry-s88) find open runs with, on
  `(tenant_id, definition_id, step_id, outbox_id)` where the run isn't closed.
  `draft:check` counts at most 1,000 of them, by version. SP-3 timed a different query on
  this index, the exact count per step that the board uses for exact numbers: p95 27 ms for
  100,772 open runs, among 800,000 runs on 4 vCPU with PostgreSQL 16.10
  (`docs/spikes/tick1563-sp3.md`). The price is 280 more bytes of WAL for
  each step a run takes than without `step_id`, and almost no HOT updates of a
  position.
- **Migrations:** `20261229230000` to `20261229230700`. The last two build the
  indexes `CONCURRENTLY`. No statement rewrites a table (`TestTICK1882UpDownUp`).
- **Down refuses** while a draft, a workflow that is off, a retry or a
  [`no_write` key](records.md#the-way-out-of-a-workflow-step-s90) exists
  (`TestTICK1882DownRefuses`).

To see which workflows are off and which have a draft (as `nava_app`, in the
tenant):

```sql
SELECT coalesce(d.key, w.key) AS key, d.current_version, d.enabled,
       d.switched_off_at, w.base_version, w.updated_at AS draft_saved_at
  FROM workflow_definitions d
  FULL JOIN workflow_drafts w ON w.tenant_id = d.tenant_id AND w.key = d.key
 ORDER BY 1;
```

## Step log, starters and the right to stop (S89)

[S89](../stories/s89.md) (ADR-024 D6 to D8; TICK-1957, PR #1599). Who writes
these: [the interpreter](../workflows/nava-interpreter.md#the-step-log-and-the-starters-s89)
and [the hourly check](../workflows/run-check.md).

| Where | Columns | Hold |
|---|---|---|
| `workflow_walk_log` (new) | `run_id`, `walk_step_id` | the run, and the step the walk began at. With the tenant they are the key |
| | `at`, `steps` | when, and every step the walk passed; the last is where the run stands |
| | `from_step_id`, `from_exit` | the step it left and the way out. Both empty on a run's first walk |
| `workflow_ref` | `starter_version_ids`, `starter_step_ids` | the runs that led to this one, topmost first: the version and the step of each. **Empty array:** no workflow started it. **NULL:** not known, and then the API hides the run |
| | `needs_attention_at` | since when Temporal has kept failing to continue the run. Only the hourly check writes it |

- **Ids and times only.** No value of a ticket is in the log.
- **The log goes with its run:** the foreign key to `workflow_ref` has
  `ON DELETE CASCADE` (`TestTICK1957PurgeTakesTheLog`).
- **Runs from before S89** have NULL starters, so nobody sees them in the API.

**What `nava_app` may do to a run** (`TestTICK1957AppStopsOnlyOpenRuns`). The
policy `workflow_ref_update_app` reaches only open runs of its own tenant.
After the update the run must be either still open without an outcome, or closed
now with the outcome `stopped`. So the API can't reopen a run, change how one
ended, or mark one as finished. It can't lock a closed run either.

**Known gap in the migration's own check.** It would accept a second, wider
update policy for `nava_app` on this table, and PostgreSQL would then allow
what either policy allows. Only `TestTICK1957OneAppUpdatePolicy` notices
([decision](../../../delivery/decisions/2026-12-30-s89-accepted-risks.md)).

| Role | Rights |
|---|---|
| `nava_app` | `workflow_ref`: UPDATE (`signal_seq`, `closed_at`, `outcome`). `workflow_walk_log`: SELECT |
| `nava_worker` | also UPDATE (`needs_attention_at`) on `workflow_ref`. `workflow_walk_log`: SELECT, INSERT, UPDATE (`steps`). `outbox`: also SELECT (`dispatched_at`, `dead_at`) |

**Migrations:** `20261230020000` to `20261230020300`. The last one books the
first hourly check for each tenant that has a workflow
(`TestRunCheckRolloutBooksOneCheckPerTenantWithWorkflows`).

To see the steps of the newest run (as a role that may read the tenant's rows):

```sql
SELECT l.at, l.from_step_id, l.steps
  FROM workflow_walk_log l
 WHERE l.run_id = (SELECT outbox_id FROM workflow_ref
                    WHERE kind = 'nava.interpreter' ORDER BY created_at DESC LIMIT 1)
 ORDER BY l.at;
```

## What the AI already did (S37)

[S37](../stories/s37.md) (PR #1634) adds `workflow_ref.ai_applied` ([ADR-012-A3](../adr/adr-012-a3.md) P16): for each AI step, how many of its actions the failed run had applied. It is copied to the run that retries it, once, by the insert. Empty means that the run isn't a retry, or that the failed run passed no AI step; on a run that isn't a retry the database refuses a value (`TestTICK1348AIApplied`). **Nothing writes it yet:** that comes with S88. The agent's own tables are on [AI tables](ai.md).

## The board and Retry (S88)

[S88](../stories/s88.md) (ADR-024 D8, D9; PRs #1636 and #1642) adds no table or column. A retry inserts a row with `retry_of`, `write_key_run_id` and `start_step_id`, and copies the failed run's version and starters (`TestRetryClaimRows`). No role updates the three.

| Index on `workflow_ref` | Covers | For |
|---|---|---|
| `workflow_ref_failed` | `(tenant_id, definition_id, outbox_id)` where `outcome = 'failed'` | "Failed" on the board, and the number in the workflow list |
| `workflow_ref_open_retry` | the same columns, for open runs with `retry_of` | open retried runs, which a reader with a hidden choice finds under "Hidden step" |

**How the board counts:**

- **At most 1,001 runs are read** for each step, and for the failed ones. If there are more than 1,000, the answer is "not all counted", without a number.
- **Exact numbers from the index alone** go to a reader who may read every ticket of the type and has no field masked in any type, if nothing in the current version is hidden from them. Being an administrator isn't the test. With `version`, the limit applies to everyone.
- **One read-only snapshot** per request, so the numbers add up.
- **No statement scans the table** in `TestWorkflowBoardPlans` (20,000 open runs at 20 steps). The exact count of failed runs can still scan it when they are a large part of the table and much of it changed since the last vacuum.

**Migrations:** `20261231020000` and `20261231020100` ([the audit action](audit.md#retrying-a-workflow-run-s88)), `20261231020200` and `20261231020300` (the indexes, built `CONCURRENTLY`).

To see each retried run beside the one it retries (as a role that may read the tenant's rows):

```sql
SELECT n.outbox_id AS retry, n.retry_of AS failed_run, f.failure_code, n.outcome, n.created_at
  FROM workflow_ref n
  LEFT JOIN workflow_ref f ON f.tenant_id = n.tenant_id AND f.outbox_id = n.retry_of
 WHERE n.retry_of IS NOT NULL ORDER BY n.created_at DESC LIMIT 10;
```

## Date triggers (S77)

[S77](../stories/s77.md) (ADR-019 D11, TICK-1575, migration
`20261218140000_date_sweep.sql` and its validate step `20261218140100`) adds
three tables for [the date sweep](../workflows/date-sweep.md). Design note:
`docs/data/date-triggers.md`.

| Table | One row per | Holds |
|---|---|---|
| `date_sweep_head` | tenant | `version`, and the only valid next `date.sweep` run: `next_outbox_id` and `next_at`, both NULL (the chain ended) or both set. No foreign key to `outbox`, whose rows are purged. Never deleted |
| `date_sweep_state` | date-trigger workflow | `sweep_from` (NULL = no floor), `swept_through` (NULL = never swept), `last_completed_at`. The publish creates, resets or deletes it ([rules](#what-a-publish-writes-s78)); the sweep moves only the last two |
| `date_trigger_fired` | (record, workflow, date value) | `outcome` `started`, `skipped` or `refused`. The once-per-date key: a record fires again only for a new date |

- **Keys.** Every key leads with `tenant_id`, and every foreign key
  (`records`, `workflow_definitions`, `tenants`) is composite with it and has
  no `ON DELETE` rule: whoever erases a record deletes its fired rows first.
- **`date.due`.** `workflow_definition_versions_trigger_on_check` now also
  accepts `date.due` (it mirrors `def.Triggers()`). Added `NOT VALID`, then
  validated under `SHARE UPDATE EXCLUSIVE`, so publishes continue.
- **RLS.** Enabled and forced on all three, one policy per granted command with the
  tenant predicate (`date_sweep_head` has no DELETE policy,
  `date_trigger_fired` no UPDATE or DELETE policy). The one exception is `date_sweep_head_purge_select`:
  `nava_purge` may read `tenant_id` and `next_at` of **dead** heads of every
  tenant (`next_at < now() - interval '10 minutes'`, the text
  `datesweep.DeadPredicate`, shared with the restart route), for the
  `DateSweepChainDead` alert. `TestP1902PurgePolicyIsDeadPredicate` compares
  the two.
- **Grants** (`db/grants.yaml`, pinned by `TestP1902Grants`):

| Table | `nava_app` | `nava_worker` | `nava_purge` |
|---|---|---|---|
| `date_sweep_head` | SELECT, INSERT, UPDATE (`version`, `next_outbox_id`, `next_at`) | SELECT, UPDATE (the same columns) | SELECT (`tenant_id`, `next_at`) |
| `date_sweep_state` | SELECT, INSERT, UPDATE (`sweep_from`, `swept_through`, `last_completed_at`), DELETE | SELECT, UPDATE (`swept_through`, `last_completed_at`) | none |
| `date_trigger_fired` | SELECT, INSERT | SELECT, INSERT | none |

- **Audit.** All three are exempt in `db/audited-tables.yaml`, like
  `cascade_start`: the restart route writes its own entry
  ([`restart` on `date_sweep`](audit.md#date-sweep-restart-s77)), and a
  refused loop is a `cascade_cycle` entry.
- **No new index.** The sweep reads due dates on `rfv_ts_value` or a
  promoted `px_ts_*` slot index, and the "already fired" check is a probe of
  `date_trigger_fired_pkey`. Plans: `docs/data/date-triggers.md`.
- **Size.** About 200 bytes per fired row; rows live as long as the record.
- **Down migration** fails while a version uses `date.due` or an audit entry
  uses `restart` or `date_sweep`.

## What a publish writes (S78)

In the publish's own transaction, after the version row (`workflowdefs.Store.dateState`, `TestWorkflowPublishDateState`):

| The new version has | `date_sweep_state` |
|---|---|
| a date trigger that is new, or with another `field` or `offset` | `sweep_from` and `swept_through` = the tenant's today, or both NULL with `include_already_due=true`. `last_completed_at = now()` either way, so a sweep already running sees the reset and does not finish over it |
| the same `field` and `offset` | unchanged |
| no date trigger | row deleted |

For a date trigger it then calls `datesweep.EnsureChain`, which creates the tenant's `date_sweep_head` or books a new run if its chain had ended. A trial run (`dry_run=true`) writes none of this. Since S90, switching a date workflow on again [may reset the state too](../workflows/date-sweep.md#switch-one-off-and-on-again-s90).

## The action document a workflow is pinned to (S80)

[S80](../stories/s80.md) adds `workflow_definition_versions.action_version`: the version of the record type's [action document](entity-definitions.md#action-documents-entityactionversions-s80) that a workflow version was published with (ADR-019-A3 A3-5). Its foreign key goes through the tenant and `trigger_entity_definition_id`, so a pin can only name a document of the workflow's own record type (`TestTICK1644Pin`). **It is empty in every row for now.** S82 fills it, when workflows can use actions.

## Diagram

<!-- gen:er area=workflow-state -->

## Tables

<!-- gen:tables area=workflow-state -->
