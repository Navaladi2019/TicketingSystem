---
title: "Workflow state"
section: database
status: delivered
tables: [workflow_definitions, workflow_definition_versions, workflow_ref, workflow_cause, cascade_start, date_sweep_head, date_sweep_state, date_trigger_fired]
adrs: [ADR-001, ADR-001-A5, ADR-019]
stories: [S11b, S77, S78]
sources: [docs/data/cascade-start.md, docs/data/purge-indexes.md, docs/data/workflow-definitions.md, db/audited-tables.yaml, docs/data/date-triggers.md, db/migrations/20261218140000_date_sweep.sql, db/migrations/20261218140100_date_sweep_validate.sql, db/grants.yaml, internal/datesweep/predicate.go]
tests: [TestP1902TriggerAndAuditChecks, TestP1902TableRules, TestP1902TenantIsolation, TestP1902CrossTenantForeignKeys, TestP1902PurgePolicyIsDeadPredicate, TestP1902Grants, TestP1902UpDownUp, TestP1902SweepPlans]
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
  `workflow_definition_versions_trigger`. Both tables are audited under the
  `workflow_definition` subject type.
- **`workflow_ref`**: one row per start queued in the outbox, linking the
  outbox row to its record. The final activity sets `closed_at`, and
  `nava_purge` deletes rows closed more than 30 days ago. While a run waits on
  its record's `record_changed` signal, `record_changed_signal_id` holds that
  signal's id (S11b). The event sink signals only those runs, found through
  the index `workflow_ref_waiting`.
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
log, because the write that queued the start is audited.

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

For a date trigger it then calls `datesweep.EnsureChain`, which creates the tenant's `date_sweep_head` or books a new run if its chain had ended. A trial run (`dry_run=true`) writes none of this.

## Diagram

<!-- gen:er area=workflow-state -->

## Tables

<!-- gen:tables area=workflow-state -->
