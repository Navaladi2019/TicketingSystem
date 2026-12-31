---
title: "Migration history"
section: database
status: delivered
stories: [S31, S85, S90]
sources: [db/migrations, db/migrations/README.md, docs/data/entity-versions-org-unit-id-reserved.md, docs/handbook/src/database/migration-history.json, docs/handbook/build/build.py, docs/data/secret-store.md]
adrs: [ADR-001, ADR-010, ADR-023]
---

Migrations live in `db/migrations` and run with goose, as `nava_migrator`,
in the one-shot `migrate` job. Every table, index, policy and grant on the
other database pages is the state after the last of them. Dropped objects
appear only here, in the migration that dropped them.

## Two naming eras

- **`00001` to `00012`**: five-digit sequential versions, from the first
  platform tables to TICK-285. No new migration may take one.
- **`YYYYMMDDHHMMSS_<name>.sql`**: a 14-digit UTC timestamp, from
  `20261028175712` on (TICK-288). Timestamps from two branches do not
  collide. Before a pull request merges, each migration it adds must be newer
  than the newest one on `main`, or be re-stamped (`db/migrations/README.md`).

## Online steps

Migrations run against a live database, so the slow parts are split off:

- **`NOT VALID`, then `*_validate`.** A new `CHECK` or foreign key is added
  `NOT VALID`, which takes a brief lock and checks only new rows. A second
  migration, whose name ends in `_validate`, runs `VALIDATE CONSTRAINT` in its
  own transaction. That scan takes `SHARE UPDATE EXCLUSIVE`, so reads and
  writes go on while it runs. The exceptions are migrations that also create
  temporary policies for the scan, for example `20261121000300`, which holds
  `ACCESS EXCLUSIVE` on `records` for it (112 ms at 1,000,000 rows,
  `docs/data/org-units.md`); `20261113123340_cascade_start_definition_fkey_validate`
  does the same. The table pairs them both ways.
- **`CONCURRENTLY`.** An index on a large table is built with `CREATE INDEX
  CONCURRENTLY`, alone in a `-- +goose NO TRANSACTION` file. A failed build
  leaves an invalid index, which the file drops and rebuilds when it runs
  again.
- **`drops`** marks a migration that removes a table, index, policy, column,
  constraint, function or trigger.

## Upgrading to S31

The S31 upgrade can refuse stored data in two places. Check a database
**before** the upgrade, on the release before S31, as a superuser. The SQL is in
one file, which the tests run:
[entity-versions-org-unit-id-reserved.md](../../../data/entity-versions-org-unit-id-reserved.md#pre-upgrade-check-and-repair-tick-1125).

| Migration | Refuses when | Before the upgrade | If it stopped the upgrade |
|---|---|---|---|
| `20261120235900`, S31's first | A stored entity-type version has a top-level property `org_unit_id` (23514) | Run the [check](../../../data/entity-versions-org-unit-id-reserved.md#check). A row: follow the [order of work](../../../data/entity-versions-org-unit-id-reserved.md#order-of-work), which stops `nava-core` and `nava-worker`; the [repair](../../../data/entity-versions-org-unit-id-reserved.md#repair) is its step 3. 10,000 versions or more, or 256 MiB or more: stop and ask the Technical Lead | Nothing of S31 is applied, and the old release keeps working. The same order of work |
| `20261121000100` | A stored access document names, under `under`, an id that is not a live org unit of its tenant (`AR-S30-01`) | Run the AR-S30-01 query of the same [check](../../../data/entity-versions-org-unit-id-reserved.md#check). A row: do not migrate, ask the Technical Lead | `20261120235900` and `20261121000000` stay applied. Access publishing works; the old group sync deletes no removed org unit until the upgrade finishes. Run the AR-S30-01 query again and ask the Technical Lead. Do not delete `acl_versions` rows, whatever the error's HINT says: the newest row is the access in force |

- **The repair refuses** some types (R1 to R11 in
  [what the repair refuses](../../../data/entity-versions-org-unit-id-reserved.md#what-the-repair-refuses)).
  R1 is a field mask that names the property: never tell the tenant's admin to
  drop the mask, because that shows the value to everyone it was hidden from.
- **A stop after `20261121161036`** blocks access publishing for every tenant
  with `42501`. Run `migrate` again
  ([if the upgrade stops later](../../../data/entity-versions-org-unit-id-reserved.md#if-the-upgrade-stops-later)).
  A successful upgrade has the same gap for about a second (0.7 to 1.0 s in
  three runs, PostgreSQL 16.10, 100,000 records).
- **Accepted risks:** `AR-S31-02` (one tenant can stop the upgrade),
  `AR-S31-03` (the publishing gap) and `AR-S31-04` (no mask for the old name
  after a repair), in the [register](../security/accepted-risks.md).

## Rolling back S85

The rollback of `20261228150100_secret_store.sql` drops the three tables of
[S85](../stories/s85.md).

- **It refuses** while a secret or a connector setting is stored. Fix forward with a new migration instead.
- **On a live system it can deadlock** with a request that uses `tenants` and one of the three tables. PostgreSQL then cancels one of them: repeat the rollback, or the request fails once. Stop `nava-core` first to avoid it (AR-TICK-1937-01).
- **If a rollback is refused half-way,** no data is lost. Run the migrate job to restore what was already rolled back.

The upgrade itself has no such deadlock: it locks `audit_log` and `tenants` in separate transactions (TICK-1937, `TestTICK1937MigrateBesideASettingsChange`).

## Upgrading to S90

`20261229230000` to `20261229230700` change nothing that is stored, and no
existing row can make them stop. Order: run the migrations, then replace
**every** relay, worker and API process before anyone publishes a step with
`on_rejected` ([why](../workflows/nava-interpreter.md#a-refused-change-that-goes-on-s90)).
Going back is refused while a draft, a workflow that is off, a retry or a
`no_write` key exists ([Workflow state](workflow-state.md#drafts-on-and-off-and-retries-s90)).

## Upgrading to S80

`20261230010000` to `20261230010300` change nothing that is stored. Run the
migrations, replace every service, then run
[`nava-onboard reconcile-default-actions`](../system/nava-onboard.md#ready-made-actions-and-reconcile-default-actions-s80)
once. Going back is refused while an action document, an action's audit entry
or a workflow's pin exists
([Entity definitions](entity-definitions.md#action-documents-entityactionversions-s80)).
On a live system the rollback can deadlock with a request. PostgreSQL then
cancels one of them, and the rollback can be run again.

## Every migration

"Introduced by" names the story, tasks and pull request of the commit that
first added the file to `main`. The build takes these from
`docs/handbook/src/database/migration-history.json`, so it needs no git
history. After a migration merges to `main`, refresh the file with
`python -I docs/handbook/build/build.py --capture-migrations`. That command
needs `origin/main`. The build fails when the file and `db/migrations` list
different files. The summary is the first sentence of the file's header
comment.

<!-- gen:migrations -->
