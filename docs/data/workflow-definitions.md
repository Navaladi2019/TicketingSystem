# Workflow definitions, workflow_cause and the waiting state (P3-40)

TICK-709, S11b (TICK-337). The shapes are the S11b interface contract (D-3-29,
`docs/delivery/decisions/2026-11-11-d-3-29-s11b-interface-contract.md`).
Migrations: `db/migrations/20261113123300` to `20261113123400`, and `20261113200000` (`workflow_cause_ref_newest`, TICK-785).

## Model

```mermaid
erDiagram
    tenants ||--o{ workflow_definitions : owns
    entity_definitions ||--o{ workflow_definitions : "entity_definition_id"
    principals |o--o{ workflow_definitions : "created_by (NULL = seeded)"
    workflow_definitions ||--|{ workflow_definition_versions : "definition_id"
    entity_definitions ||--o{ workflow_definition_versions : "trigger_entity_definition_id"
    principals |o--o{ workflow_definition_versions : "published_by (NULL = seeded)"
    workflow_definitions ||--o{ cascade_start : "definition_id (P3-40 FK)"
    records ||--o{ workflow_ref : "record_id"
    tenants ||--o{ workflow_cause : owns

    workflow_definitions {
        uuid tenant_id PK
        uuid id PK
        text key "UNIQUE (tenant_id, key)"
        uuid entity_definition_id FK
        int current_version "nava_app UPDATE"
        boolean enabled "nava_app UPDATE"
        timestamptz switched_off_at "nava_app UPDATE"
        uuid created_by FK
        timestamptz updated_at "nava_app UPDATE"
    }
    workflow_definition_versions {
        uuid tenant_id PK
        uuid definition_id PK
        int version PK
        uuid id "UNIQUE (tenant_id, id)"
        json body "exact bytes"
        bytea body_sha256 "CHECK = sha256(body)"
        jsonb step_ids "key -> uuid, signal:name -> uuid"
        text trigger_on "record.created | record.updated"
        uuid trigger_entity_definition_id FK
        uuid published_by FK
        int action_version FK "the pin, NULL = none (TICK-1644)"
    }
    workflow_cause {
        uuid tenant_id PK
        uuid outbox_id PK
        uuid ref_outbox_id
        uuid causation_origin_id
        smallint causation_depth "CHECK >= 0"
        timestamptz created_at "index (tenant_id, ref_outbox_id, created_at, outbox_id)"
    }
    workflow_ref {
        uuid tenant_id PK
        uuid outbox_id PK
        uuid record_id
        timestamptz closed_at "nava_worker UPDATE"
        uuid record_changed_signal_id "new; nava_worker UPDATE"
        text outcome "TICK-1676; nava_worker UPDATE"
        uuid failed_step_id "TICK-1676; nava_worker UPDATE"
        text failure_code "TICK-1676; nava_worker UPDATE"
        uuid step_id "TICK-1589: the saved position, see platform-tables.md"
    }
```

Every key, index and foreign key leads with `tenant_id`. All three new tables
are `ENABLE` + `FORCE` RLS, with one canonical-predicate policy per command.

| Role | workflow_definitions | workflow_definition_versions | workflow_cause | workflow_ref (new) |
| --- | --- | --- | --- | --- |
| `nava_app` | SELECT, INSERT, UPDATE (`current_version`, `updated_at`, `enabled`, `switched_off_at`) | SELECT, INSERT | SELECT, INSERT | none |
| `nava_worker` | SELECT | SELECT | SELECT, INSERT | UPDATE `record_changed_signal_id` (plus the existing `closed_at`), since TICK-1676 `outcome`, `failed_step_id`, `failure_code`, and since TICK-1589 the [saved position](platform-tables.md#the-saved-position) |
| others | none | none | none | unchanged |

No role has DELETE on any of the three tables, and no role has UPDATE on a version or a cause.

## Decisions beyond the contract

- **Nullable `created_by` / `published_by`.** This follows `entity_definition_versions.published_by` (P3-02). A NULL is a seeded definition (the demos, and future templates). A set value is held to its own tenant by the composite FK. P3-41's publish route always sets it.
- **Audit.** Both definition tables are `audited` under a new subject type, `workflow_definition` (`20261113123310`/`0123320`), and P3-41's publish writes the config entry. `audit_commit_check` is attached to both by P3-41b (`20261113180000`); a fixture that needs a raw row writes its own audit entry or turns the trigger off for its own seed transaction. `workflow_cause` is exempt: it copies the causation of an outbox row whose write is already audited.
- **No FK from `workflow_cause` to `outbox` or `workflow_ref`.** Both of those tables are purged, and a NO ACTION key would make the purge fail. `workflow_cause` has no purge yet. It should be purged with `workflow_ref` (30 days after close); that task is open.
- **`step_ids` is `jsonb`, `CHECK (jsonb_typeof = 'object')`.** It is read whole and never hashed. Validating its contents (UUIDv4 values) stays in `AssignStepIDs` (P3-41).
- **`action_version` (TICK-1644, ADR-019-A3).** The version of the trigger type's action document that this workflow version is pinned to. It is empty on every version published before `20261230010200`, and nothing sets it in S80. Its foreign key goes through `trigger_entity_definition_id`, so a pin can't name another type's or another tenant's document. See [entity-actions.md](entity-actions.md#the-pin).

## Evidence

Run with `sh scratch/p340-workflow-definitions/run.sh` (raw output is in `scratch/p340-workflow-definitions/out.txt`).

- **Hardware:** postgres:16.10 in Docker Desktop (16 vCPU, 24.5 GiB VM) on an Intel i7-1260P with 39.7 GB RAM; warm cache, no parallel workers.
- **Data:** 2,000 tenants and 20,000 definitions (10 per tenant), with 3 versions each (60,000 version rows). There are 2,000,000 `workflow_ref` rows (1,000 per tenant over 200 records). 5% of them are open and 50,000 wait on `record_changed`.

| Query (per record write, P3-42) | Without the index | With the index |
| --- | --- | --- |
| (1) Trigger lookup: current versions matching `(tenant, entity, op)` | 0.308 ms, 52 buffers. The plan probes every definition of the tenant through `workflow_definitions_key_key`, then probes the version PK for each (10 loops), so it grows with definitions per tenant. | 0.139 ms, 16 buffers. An index-only scan on `workflow_definition_versions_trigger` (0 heap fetches), then one PK probe per matching version. |
| (2) Open refs on a record that wait on `record_changed` | 0.110 ms, 8 buffers. `workflow_ref_record` plus a filter over every ref of the record (5 here). | 0.104 ms, 7 buffers. `workflow_ref_waiting`, no filter. |

Storage at this shape:

- `workflow_definition_versions_trigger` is 6.5 MiB (the table is 52 MiB and its PK 4.5 MiB). It costs one extra index entry per publish, and publishes are rare.
- `workflow_ref_waiting` is 856 KiB for 50,000 waiting rows. `workflow_ref` itself is 223 MiB, its PK 129 MiB, and `workflow_ref_record` 63 MiB.

**Write cost of `workflow_ref_waiting`.** `closed_at` and `record_changed_signal_id` are in its predicate. Any UPDATE that changes either one is therefore no longer HOT. That covers every `CloseWorkflowRef` and every set or clear of the waiting state, and each such update writes new entries in `workflow_ref_pkey` and `workflow_ref_record` as well as the partial index. At this shape, (2) gains 0.006 ms per write. The index pays off only for a record with many refs inside the 30-day purge window. The contract specifies it, so it ships. Dropping it is a single `DROP INDEX CONCURRENTLY` if P3-42's load shows the HOT loss matters more.

## Newest-cause check (TICK-785)

`causeSQL` (`internal/workerguard/cause.go`) reads one cause row by primary key, and an `EXISTS` asks whether the same run has a later row by `(created_at, outbox_id)`. Before this change, no index served that `EXISTS`, so it read every cause row of the tenant. `workflow_cause_ref_newest (tenant_id, ref_outbox_id, created_at, outbox_id)` turns it into one index-only range probe of the run's own rows. `tenant_id` leads, and the row comparison is an index condition.

Run with `sh scratch/tick785-workflow-cause-newest/run.sh` (raw output is in `scratch/tick785-workflow-cause-newest/out.txt`).

- **Hardware:** postgres:16.10 in Docker Desktop (16 vCPU, 24.5 GiB VM) on an Intel i7-1260P with 39.7 GB RAM; warm cache, no parallel workers, JIT off.
- **Data:** 2,100,000 rows: 1,000 tenants × 200 runs × 10 causes, plus one heavy tenant with 2,000 runs × 50 causes (100,000 rows). The query is planned as a non-owner role under FORCE RLS with `force_custom_plan`, as `nava_worker` runs it.

| Probe (heavy tenant) | Without the index | With the index |
| --- | --- | --- |
| Newest cause (`newer = false`, the hot path) | 19.0 ms, 2,076 buffers. A bitmap scan of `workflow_cause_pkey` on `tenant_id`, then 100,000 rows removed by filter. | 0.05 ms, 8 buffers. An index-only scan of `workflow_cause_ref_newest`, 0 heap fetches. |
| Stale cause (`newer = true`, a replayed delivery) | 7.0 ms, 796 buffers. The same bitmap scan, stopping at the first newer row. | 0.07 ms, 9 buffers. |

The cost without the index grows linearly with the tenant's cause history. With the index, the cost depends only on how many causes the run has.

**Cost:**

- **Storage:** 155 MB at 2.1M rows, against 219 MB for the heap and 131 MB for the PK. That is about 74 bytes per row, because three uuids and a timestamptz is a wide key.
- **Writes:** each delivery that resumes a run inserts one cause row, which now carries one more index entry. The insert-only workload has no UPDATEs, so no HOT loss. 100,000 inserts in one transaction took 504 / 595 ms without the index and 913 / 993 ms with it, measured warm and alternating. That is about 4 µs more per cause row, against the 7 to 19 ms the read cost before.
- **Build:** 4.8 s at 2.1M rows, `CONCURRENTLY`, so it takes no lock that blocks writes.

The index cannot replace the PK. `ResolveCause` reads its row by `(tenant_id, outbox_id)`, and the PK enforces uniqueness. The table has no purge yet (see above), so this index grows with the table until that task lands.

## Drafts, on/off, retry and the open-runs index (TICK-1882)

ADR-024 D1, D5, D9 and "Storage". Tests: `internal/db/dbtest/workflow_drafts_test.go`.

```mermaid
erDiagram
    tenants ||--o{ workflow_drafts : owns
    principals ||--o{ workflow_drafts : "created_by, updated_by"
    workflow_drafts |o..o| workflow_definitions : "same key, no FK"
    workflow_ref |o..o| workflow_ref : "retry_of, no FK"

    workflow_drafts {
        uuid tenant_id PK
        text key PK "the workflow's key"
        uuid id "new for every new draft; ETag = id + version"
        json body "object, up to 1,048,576 bytes; may be invalid"
        json layout "object, up to 262,144 bytes"
        text name "1 to 200 characters"
        jsonb labels "object, up to 65,536 bytes"
        jsonb result_labels "object, up to 65,536 bytes"
        int base_version "0 = never published"
        bigint version "set by the API"
        uuid created_by FK
        uuid updated_by FK
    }
    workflow_definitions {
        boolean enabled "true for every older row"
        timestamptz switched_off_at "empty while on"
    }
    workflow_definition_versions {
        json layout "the four columns: limits as in a draft"
        text name "empty for older versions"
        jsonb labels
        jsonb result_labels
    }
    workflow_ref {
        uuid retry_of "the failed run"
        uuid write_key_run_id "whose write key the first step uses"
        uuid start_step_id "where this run starts"
    }
```

- **Drafts.** One per workflow key. A draft exists before its workflow does, so there is no foreign key to `workflow_definitions`. Sizes are `octet_length` of the column's text. The API sets `version` and `updated_at`. Only `nava_app` has rights: it reads, inserts and deletes, and updates every column but `tenant_id`, `key`, `id`, `created_by` and `created_at`. Drafts are not audited, because they change nothing that runs. The primary key is the only index.
- **On/off.** `CHECK (enabled = (switched_off_at IS NULL))`. `nava_app` updates both columns, and `audit_commit_check` refuses a switch without an audit entry. `PUT .../state` switches (TICK-1883). A save, the date sweep and the "sweep stuck" gauge leave out a workflow that is off; see [on and off](../architecture/workflow-definition.md#on-and-off-adr-024-d5).
- **Names and layout of a version.** Written at publish, then unchangeable like the rest of the row.
- **Retry.** All three columns are set, or none is. `workflow_ref_retry_of`, unique on `(tenant_id, retry_of)`, lets one failed run have one retry. There is no foreign key, because the failed run is purged first. `nava_app` inserts them; no role updates them. The retry route writes them (TICK-1968).
- **Open runs.** `workflow_ref_open` on `(tenant_id, definition_id, step_id, outbox_id) WHERE closed_at IS NULL`. `draft:check` counts through it, and the board reads by step.
- **The board (TICK-1969).** `workflow_ref_failed` on `(tenant_id, definition_id, outbox_id) WHERE outcome = 'failed'` gives the failed runs of a workflow. `workflow_ref_open_retry` on `(tenant_id, definition_id, outbox_id) WHERE closed_at IS NULL AND retry_of IS NOT NULL` gives the retried runs that a reader with a hidden choice finds under "hidden". `TestWorkflowBoardPlans` checks, over 20,000 open runs on 20 steps, that no statement of the board scans the table and that a count reads at most 1,001 runs of a step.

**Evidence for the index** is [SP-3](../spikes/tick1563-sp3.md): 800,000 runs, PostgreSQL 16.10 on 4 vCPU and 8 GB. Counting the open runs of one definition with 100,772 of them has a p95 of 27 ms (147 ms without `step_id`). The price: 280 more bytes of WAL for each walk than the index without `step_id`, 20.9 MB of index, and almost no HOT update of a position, because `step_id` is in the key. `TestTICK1882OpenRunsPlan` checks, as `nava_app` under forced row security over 40,000 runs, that the count is an index-only scan of this index: 1,017 buffers for 1,000 open runs. The table was new, so each row was also looked up in the heap.

| Migration | What it does | Locks (`lock_timeout` 5 s) |
| --- | --- | --- |
| `20261229230000_workflow_drafts.sql` | Creates `workflow_drafts` | `SHARE ROW EXCLUSIVE` on `tenants` and `principals`, for the foreign keys |
| `20261229230100_workflow_definitions_enabled.sql` | Adds `enabled` and `switched_off_at`; the audit trigger covers them | `ACCESS EXCLUSIVE` on `workflow_definitions` |
| `20261229230200_workflow_definition_versions_names.sql` | Adds `layout`, `name`, `labels`, `result_labels` | `ACCESS EXCLUSIVE` on `workflow_definition_versions` |
| `20261229230300_workflow_ref_retry.sql` | Adds the three retry columns | `ACCESS EXCLUSIVE` on `workflow_ref` |
| `20261229230400_record_write_keys_way_out.sql` | See [record-write-keys-per-principal.md](record-write-keys-per-principal.md#the-way-out-of-a-step-tick-1882) | `ACCESS EXCLUSIVE` on `record_write_keys` |
| `20261229230500_workflow_drafts_checks_validate.sql` | Validates the CHECKs added above | `SHARE UPDATE EXCLUSIVE` on the four tables for the scans: reads and writes go on |
| `20261229230600_workflow_ref_retry_of_index.sql`, `20261229230700_workflow_ref_open_index.sql` | Build the two indexes `CONCURRENTLY` | `SHARE UPDATE EXCLUSIVE` on `workflow_ref`: reads and writes go on |
| `20261231020200_workflow_ref_failed_index.sql`, `20261231020300_workflow_ref_open_retry_index.sql` | Build the board's two indexes `CONCURRENTLY` | `SHARE UPDATE EXCLUSIVE` on `workflow_ref`: reads and writes go on |

The `ACCESS EXCLUSIVE` locks are held for catalogue changes only: no statement rewrites a table or scans one. Each file locks one existing table that a save or a publish writes, so none can deadlock with them.

**Down** refuses with SQLSTATE 55006 while a draft, a workflow that is switched off, a retry or a `no_write` key exists. It drops layouts, names, labels and the `way_out` of saved changes without asking. The files are undone one by one, newest first. So a refusal leaves the later files undone, and the next migrate run puts them back.

## FORCE RLS makes a bare `VALIDATE CONSTRAINT` of a foreign key vacuous

This was found while proving the `cascade_start` FK pair, on postgres:16.10:

- When the caller owns both tables, PostgreSQL validates a FK with one SQL anti-join (`RI_Initial_Check`).
- That query is subject to the **referencing** table's RLS, and FORCE applies it to the owner.
- `nava_migrator` has no policy on any tenant table, so the scan sees no rows, and the key is marked valid over orphans.

| FORCE RLS on | Orphan row | VALIDATE result |
| --- | --- | --- |
| Referencing table | yes | **passes, `convalidated = true`** |
| Referenced table only | none | **fails**: every row looks orphaned (a false positive) |
| Both tables, with a temporary `TO nava_migrator USING (true)` SELECT policy on each | yes / none | fails / passes (correct) |
| `CHECK` constraint on a FORCE RLS table | violating row | fails (correct: a heap scan) |

`20261113123340` therefore creates those two temporary policies, validates and drops them in one transaction.
`TestP340CascadeStartDefinitionKeyOverExistingClaims` pins this: an orphan claim must stop the migration.

Two earlier FK validations have the same shape and were probably validated vacuously:

- `group_members_group_live_fkey` (`20261104013500`)
- `records_assignment_group_fkey` (`20261104043100`)

They are reported to the Technical Lead (TICK-337) and are not changed here.
