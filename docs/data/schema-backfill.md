# Schema backfill job (ADR-009, S29)

When a published version adds a default, a background job writes that default
into every record of the type that lacks it. This note covers the job itself:
the `schema.backfill` workflow in `internal/schemabackfill` (PLAN-010 P10-03,
P10-05, P10-06; TICK-920). The tables are in
`db/migrations/20261127110300_schema_backfill_tables.sql` (P10-01), and the
record write is `pipeline.Write(OpMaterialize)` (P10-02).

## Who starts it

The publish that adds a default (P10-04) or the rollout migration (D15) writes
a `pending` `schema_backfills` row and an outbox row in one transaction. The
outbox row has `kind = schema.backfill`, payload `{entity_definition_id}`,
`target_seq` = the target version, and dedupe key
`schema-backfill:<def>:<version>`. The payload holds UUIDs only
(`outbox_payload_check`), so the version is in `target_seq`. The causation
audit id is on the job row.

The relay starts workflow `t:<outbox.tenant_id>:schema.backfill:<def>:<version>`
on task queue `schema-backfill`. Its input is the row's `outbox.Delivery`, with
no tenant. A redelivered row gets `WorkflowExecutionAlreadyStarted`, which
acknowledges it. The Authorizer lists the type as platform and start-only, and
the queue as a platform queue: only the relay can start it, never a child or a
continue-as-new.

## What it does

```mermaid
stateDiagram-v2
    [*] --> pending: publish / rollout
    pending --> pending: no pool-wide slot free, or another job of the tenant is active (23505), wait 10 s → 60 s
    pending --> filling: Slot holds a slot, then Admit (started_at, "backfill started" entry)
    filling --> running: Fill, one transaction (queue + flip), after the D9 barrier
    running --> running: Page × n, D10 pause between pages
    running --> done: End, no failure rows
    running --> failed_records: End, failure rows
    pending --> superseded: a newer job for the type
    filling --> superseded
    running --> superseded: checked before each page
    failed_records --> [*]: R6 check after 7 days
    done --> [*]
    superseded --> [*]
```

- **Tenant.** Every activity reads the job from the workflow id
  (`workerguard.TenantOf`) and checks it against the guard's tenant. Each
  query names `tenant_id = $1` and also runs under RLS as `nava_worker`. A job
  with no row under RLS is a non-retryable stop (`nava.schema_backfill.NoJob`).
- **Admission.** Two rules, both from D7. The pool-wide cap comes first: the
  job's `Slot` activity must hold one of `NAVA_SCHEMA_BACKFILL_CONCURRENCY`
  slots (see "Job cap" below). Then the `pending → filling` UPDATE is the
  admission. The partial unique index `schema_backfills_one_active_per_tenant`
  lets one job per tenant fill or run. No free slot, or a `23505` on that
  index, leaves the job pending and gives the slot back, and the workflow
  tries again after a Temporal timer.
- **Fill.** After the barrier, one transaction queues every record with
  `NOT (data ?& default_keys)`, using the job row's keys, and sets `running`.
- **Pages.** A page reads 100 pending ids with no row lock. Each id gets its
  own transaction with `SET LOCAL synchronous_commit = off`. That transaction
  deletes the pending row, which locks it so a second attempt finds nothing,
  rewrites the record through `OpMaterialize`, and adds one to `rewritten` or
  `skipped`, all committing together. A version conflict or deadlock rolls back
  and leaves the id pending for a later pass. A refusal or database error rolls
  back, then a separate transaction moves the id to `schema_backfill_failures`
  with the pipeline's code (`validation_failed`, ..., or `db_error`). No
  savepoints are used. When a pass finds no id after its cursor, the next pass
  starts from the first id. An empty queue ends the job. Between pages the
  ADR-006 D10 controller pauses, starting at and never halving below
  `NAVA_SCHEMA_BACKFILL_PAUSE_START` (default 500 ms; `0s` turns the pause
  off). A job records the value once when its pages start (a Temporal side
  effect), so a worker restarted with another value replays it unchanged
  (TICK-927, tuned from CI-12).
- **Supersede (D8).** Admission and every page check for a newer job of the
  type. If one exists, the job is set to `superseded`, its pending and failure
  rows are deleted, and the workflow ends.
- **R6.** After `failed_records`, the workflow sleeps 7 days
  (`NAVA_SCHEMA_BACKFILL_R6_AFTER`). If the job is then still `failed_records`
  and still the newest for its type, it increments
  `nava_schema_backfill_r6_tripped_total` and logs one WARN line with the
  tenant, the type key and the version.

## Audit

Each rewritten record gets one `update` entry from the pipeline
(`actor_system = schema-backfill`). Its causation is the publish entry at that
entry's depth + 1; a rollout job has none, so the pipeline mints a new origin.
The job writes two entity-type entries of its own: "started" in the admission
transaction, and "finished" with the counts in the end or supersede
transaction. Both follow the numbering-mode pattern: domain `config`, action
`update`, subject the entity definition, and a diff of
`{"backfill": {state, target_version, counts}}` with `content_sha256` of the
after document. No version moves.

## History

Every workflow and activity argument, result and heartbeat holds references
only (worker guard, CI-7). The results are optional pointers to the job's
definition id (`Admitted`, `Ended`, `Next`, `FailedRecords`). The counters are
written only to the job row, never returned. The barrier's heartbeat holds
transaction ids.

## Job cap (D7, TICK-1208)

At most `NAVA_SCHEMA_BACKFILL_CONCURRENCY` tenants (default 4) have a job
`filling` or `running` at once **across the whole worker pool**, not per
replica. The others stay `pending`.

```mermaid
sequenceDiagram
    participant W as schema.backfill workflow
    participant S as Slot activity (own connection, PgBouncer nava_slots, session mode)
    participant A as Admitted activity
    participant PG as PostgreSQL
    W->>S: start (heartbeat timeout 10 s)
    S->>PG: pg_try_advisory_lock(SlotLockClass, k), k = 0..N-1
    alt no slot free
        S-->>W: {} (job stays pending)
        W->>W: timer 10 s → 60 s, start Slot again
    else slot k held
        S->>PG: Admit: pending → filling (one tx, RLS)
        loop every 1 s until admitted
            W->>A: Admitted?
            A->>PG: read job state (RLS)
        end
        W->>W: barrier, fill, pages, end
        loop every 3 s while held
            S->>PG: SELECT 1, read job state, heartbeat
        end
        W->>S: cancel (release)
        S->>PG: close connection (PgBouncer runs DISCARD ALL: lock freed)
    end
```

- **The slot.** It is a session advisory lock, `pg_try_advisory_lock(SlotLockClass, k)`.
  `SlotLockClass` (`internal/schemabackfill/slot.go`) is the one place the key
  is defined. The key is the class and a slot
  number only, so a job that finds every slot taken learns that and nothing
  else (the erratum to PLAN-010 D-10-4: no cross-tenant query or tenant data;
  a cluster-wide advisory slot is allowed).
- **The slot connection is session-pooled.** A session advisory lock belongs
  to the server connection, not to the client. `Slot` opens a connection of
  its own on `NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL`, which is PgBouncer's
  `nava_slots` entry with `pool_mode=session`, never the `nava` transaction
  pool. Through the transaction pool the lock would stay on a server
  connection that goes back to the pool. `Close` would not free it, and the
  next job landing on that connection would take the same slot again (locks
  are re-entrant per session). In session mode the client keeps one server
  connection, and when it goes PgBouncer's `server_reset_query`
  (`DISCARD ALL`, which unlocks every advisory lock) frees the slot. The
  worker refuses to start without the setting, or with one that names
  `NAVA_DATABASE_URL`'s entry. `nava_slots` allows at most 8 server
  connections (`max_db_connections`): the held slots plus room for waiting
  jobs' tries (docs/budgets.md "Connection sizing").
- **Release.** The slot is freed on every way a job ends. The workflow
  cancels `Slot` after `End`, after a supersede, and on an error (a deferred
  release). `Slot` also lets go by itself once the job is no longer `filling`
  or `running`. A cancelled or failed run frees it when the next heartbeat
  finds the run gone (within 0.8 × 10 s). A dead worker frees it when its
  client connection drops: PgBouncer releases the server connection with
  `DISCARD ALL`. The heartbeat timeout then retries `Slot`
  elsewhere.
- **Order.** A freed slot goes to the next waiting job whose admit timer
  fires. Strict oldest-first order is deferred (AR-TICK-1208-01).
- **Same value everywhere.** Advisory locks belong to one database. Every
  replica must use the same platform database and set the same
  `NAVA_SCHEMA_BACKFILL_CONCURRENCY`.
- **Metric.** `nava_schema_backfill_admit_waits_total{reason}` counts
  admission attempts that left a job pending: `slot` means every slot was
  taken, `tenant` means another job of the tenant was active.

## Worker

`cmd/nava-worker` runs a second worker on `schema-backfill` and passes
`NAVA_SCHEMA_BACKFILL_CONCURRENCY` to the activities as `Slots`. The worker's
own activity slots are left at the SDK default and are not the cap, because a
held `Slot` is a long-running activity. The D9 barrier is `internal/fieldindex/barrier`, and the D10 pause is
`fieldindex.Pacer`. Both were moved out of the field-index backfill with no
change in behaviour.
