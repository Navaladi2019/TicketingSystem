# ADR-019 annex: tables, migrations, grants and code changes

This annex holds the detail behind [ADR-019](../ADR-019-tenant-ontology.md) D3, D11 and D12. The ADR decides; if the two differ, the ADR wins. Codes are explained there. Sources: the [Postgres specialist's two checks](critique/postgres-record-links-live.md) ([first one](critique/postgres-recheck.md)), the [Technical Architect](critique/technical-architect-d11-recheck.md) and [Security](critique/security-adr-recheck.md).

**Rules for every new table here:** `tenant_id` comes first in every key and index. RLS is enabled and forced, with one policy per command. Every foreign key includes `tenant_id`, because PostgreSQL's foreign-key checks ignore RLS and a plain key would accept another tenant's id.

**Amended by [ADR-019-A3](../ADR-019-A3-actions-on-the-record-type.md):** `action_run` stores the version of the record type's document where section 3 says "ontology version", and link types, if they return, get their own publish route (section 1 says "when an ontology is published").

## 1. Links (D3)

### Tables

| Table | Columns and rules |
|---|---|
| `record_links` (exists, S12) | Key stays `(tenant_id, id)`. New: `single_source`, `single_target`, `created_by_system`. `created_by` becomes nullable. The `link_type IN ('relates_to')` check goes. |
| `record_link_types` (new) | `(tenant_id, key, single_source, single_target)`, primary key `(tenant_id, key)`, plus a unique key on all four columns for the foreign key to point at. Written when an ontology is published. A check refuses the key `relates_to`, which is reserved. |
| `record_links_removed` (new) | `(tenant_id, id, source_record_id, target_record_id, removed_at)`, where `id` is the removed link's id. Insert-only. Primary key `(tenant_id, id)`, one index from each end, foreign keys to `records`. |

Checks on `record_links`:
- **Flags:** both `NULL` for `relates_to`, both set for every other type. A foreign key on `(tenant_id, link_type, single_source, single_target)` points at `record_link_types`. It doesn't apply to `relates_to`, because its flags are `NULL`.
- **Author:** exactly one of `created_by` and `created_by_system` is set.

| Writer | `created_by` | `created_by_system` |
|---|---|---|
| Person | their principal | `NULL` |
| AI | its agent principal (ADR-012 D9) | `NULL` |
| Workflow | `NULL` | `workflow` |

### Indexes on `record_links`

| Index | Replaces |
|---|---|
| `record_links_source_type`, unique `(tenant_id, source_record_id, link_type, target_record_id)` | `record_links_source` |
| `record_links_target_type` `(tenant_id, target_record_id, link_type, source_record_id)` | `record_links_target` |
| `record_links_relates_to_pair`, unique unordered pair `WHERE link_type = 'relates_to'` | `record_links_pair` |
| `record_links_single_source`, unique `(tenant_id, link_type, target_record_id) WHERE single_source` | new |
| `record_links_single_target`, unique `(tenant_id, link_type, source_record_id) WHERE single_target` | new |

### Removing a link

Only an action's `unlink` edit removes a link. One transaction deletes the row, inserts it into `record_links_removed`, and writes a `delete` audit entry for the link's id. An action runs its unlinks before its links, so it can replace a single parent.

**Why a second table:** history finds a link's audit entries by the link's id, and today it gets that id from the live row. A "removed" flag on the live row would keep the type "in use" and would need a condition in all five indexes.

**Who reads it:** only record history, through the same function in `internal/records` as live links. That function checks the other end with the reader's **current** rights. If the reader can't read it, or it was purged, both the "linked" and the "unlinked" entries are left out. `GET …/links` and `linked` never read this table.

### Migration order

1. **One transaction:** create `record_link_types` and `record_links_removed`. Add the three columns, the foreign key and the new checks (`NOT VALID`). Make `created_by` nullable. Add policies and grants. Adding the foreign key together with its empty columns meets the `fk_validate_force_rls` rule.
2. **Build the five indexes** with `CREATE INDEX CONCURRENTLY`, in a `NO TRANSACTION` file.
3. **Drop the three old indexes** concurrently, then validate the checks.

Existing `relates_to` rows need no backfill, and the insert that `main` runs today still works after step 1.

### Code that changes with it

- **`readableLinks`** (`internal/server/records_comments.go`) is replaced by the shared function in `internal/records`.
- **`InsertLink`** (`internal/records/store/comments.go`) treats every unique violation as "already linked". It must check the constraint name, so a second parent returns `link_cardinality`. `relates_to` keeps its 409. An exact repeat of a directed link writes nothing.
- **`LinkBetween`** ignores direction, so only `relates_to` uses it.
- **Flags** are copied from `record_link_types`, not from a workflow's pinned ontology version. If the type is gone, the step is rejected.
- **`recordFilter`** (`internal/audit/read/read.go`) also reads `delete` entries for links.
- **API:** `RecordLink` requires `created_by` and allows only `relates_to`. Both change in D14's first release, before any workflow writes a link.
- **Purge** removes a record's rows from both link tables, from both ends. The purge job also needs audit entries for the link rows it deletes, or an audit exemption for its role; the live `record_links` already has this need.
- **Tests that pin today's rules:** `comments_record_links_test.go` (index list) and `comments_paths.go` (worker denied).

## 2. Starting on a date (D11)

### Tables

| Table | Columns and rules |
|---|---|
| `date_sweep_head` | `(tenant_id PK, version, next_outbox_id, next_at)`. One row per tenant, never deleted. |
| `date_sweep_state` | `(tenant_id, definition_id, sweep_from, swept_through, last_completed_at)`, primary key on the first two. Foreign key `(tenant_id, definition_id)` → `workflow_definitions`. Publishing creates, resets or deletes it. |
| `date_trigger_fired` | `(tenant_id, record_id, definition_id, due_value, outcome, created_at)`, primary key on the first four. Foreign keys `(tenant_id, record_id)` → `records` and `(tenant_id, definition_id)` → `workflow_definitions`, so an insert with tenant A's `tenant_id` and tenant B's record or definition is refused (CI-10). `due_value` is a `date`. `outcome` is `started`, `skipped` (`when` was false) or `refused` (the start would have been a loop). |

- `date_trigger_fired` takes 208 bytes a row with its key (measured). At 800,000 contracts firing once a year, that is about 166 MB a year per trigger (calculated). Rows stay as long as the record does; purging earlier would let a date that is changed away and back fire twice.
- `due_value` is record data and could be a birth date. It is erased with the record, and it never goes into an outbox key or payload.

### The chain of runs

- **Booking.** A run's first activity locks the head (`FOR UPDATE`). If `next_outbox_id` is not the run's own outbox id, it books nothing. Otherwise it books the next run and repoints the head in the same transaction. The activity has no attempt limit, and its backoff is capped at one minute.
- **Start.** Publishing a date trigger locks the head in the publish transaction and books a run only if `next_outbox_id` is `NULL`.
- **End.** A run that holds the head and finds no current definition with a date trigger sets `next_outbox_id` and `next_at` to `NULL`. Publishing takes the same lock, so a publish that races the last run either keeps the chain or starts a new one.
- **Restart.** `POST /api/v1/workflows/date-sweep:restart` is for tenant admins, audited, and allowed only while the chain is dead. It books a new run and repoints the head under the lock, so a late old run books nothing.
- **Outbox row.** `date.sweep` has its own enqueue function. Its payload is `{}`, and it is listed in `kindPayloadKeys`, because unlisted kinds get a weaker check.
- **Authorizer.** `date.sweep` joins `platformWorkflowTypes` **and** `startOnlyWorkflowTypes` (`temporal-server/authz/policy.go`), on `nava-tq`. No run can then start another one outside the lock.

### Alerts

| Alert | Fires when | Source |
|---|---|---|
| Chain dead | `next_at` is more than 10 minutes overdue | `nava-purge`, which sees only `tenant_id` and `next_at` |
| Sweep stuck | A definition has had no completed sweep for 3 hours, even if the chain is alive | `nava-worker`, from `last_completed_at`, with no tenant label |
| Check down | Either number stops being reported for 5 minutes | Prometheus |

### The sweep's query

- **Tenant:** taken only from the worker guard. Each query also names `tenant_id`.
- **One activity** works out "today", finds, fires and advances. It returns nothing and puts no dates in heartbeats, because the worker guard lets an activity return only UUIDs.
- **Compare the bare column with computed bounds.** Dates are stored as midnight UTC. Turn the tenant's "today" into a date, apply the offset, then convert to midnight UTC. Arithmetic on the column reads the whole table (228 buffers instead of 4).
- **Leave out fired records in the query** (`NOT EXISTS` on `date_trigger_fired`). A run that hits its size limit then continues instead of rereading the same page.
- **Read the field's `storage` and its due records in one snapshot:** one statement, or a `REPEATABLE READ` read-only transaction. The transaction that queues a start stays `READ COMMITTED`.
- **Page by `(date, record_id)`.**
- **Indexes:** none are new. `rfv_ts_value` and `records_px_ts_1_plain` each answered a three-day window from the index alone, in 4 and 5 buffers.

### Also in the migration

- `workflow_definition_versions_trigger_on_check` allows only `record.created` and `record.updated`. Widen it in D14's first release.
- An architecture test fails if anything but the sweep calls `cascade.ClaimRootStart`.

## 3. Audit entries for actions (D12)

- `audit_log`'s checks gain the subject type `action_run` and the action `run`. `subject_id` is the record's id, so the existing `audit_log_subject` index finds a record's actions, and erasing a record finds them too.
- `diff` holds the action, ontology version, inputs, changed link ids and matched rule. For each input it also lists the fields that input sets or is compared with, so the masker needs no old ontology version. `decisions` resolves link ids through the shared link function (section 1), so a link with a hidden end is left out.
- The existing column grants, salt, hash and erasure apply to `diff` unchanged.

## 4. Grants

| Table | `nava_app` | `nava_worker` | Other |
|---|---|---|---|
| `record_links` | adds delete | select, insert, delete | |
| `record_link_types` | select, insert, update, delete | select | |
| `record_links_removed` | select, insert | insert | |
| `date_sweep_head` | select, insert, update | select, update | `nava_purge`: select on `tenant_id`, `next_at` |
| `date_sweep_state` | select, insert, update, delete | select, update | |
| `date_trigger_fired` | select, insert | select, insert | |

`nava_worker` still only reads `workflow_definitions`. Deleting purged or erased records' rows belongs to the record purge and erasure jobs, which add their own grants. Every new table is listed in `db/audited-tables.yaml`: the link tables as audited, the sweep tables as exempt, like `cascade_start`. `record_links_removed` uses `subject_type: record_link`, the same as `record_links`, not a new subject type: the one `delete` entry for the link id then covers both the deleted live row and the inserted removed row at commit.

## 5. Added to SP-2 (speed, needs a CPU slot)

- Both link directions at 800,000 records with one large tenant.
- A sweep day with 10,000 due records.
- Changing a link type's cardinality, or removing the type. PostgreSQL then looks for links of that type with no index led by `link_type`. It happens only at publish, so no index is added before this is measured.
