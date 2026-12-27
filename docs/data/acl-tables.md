# ACL and share tables (P3-30, TICK-615)

PLAN-003 S10, D-3-2; ADR-001 I5 (one authorization layer, inside the query).
Migrations: `db/migrations/20261108124249_acl_tables.sql`, and
`db/migrations/20261108184658_record_shares_typed_principals.sql` (P3-30a,
TICK-625: typed principal columns). Tests:
`internal/db/dbtest/acl_tables_test.go`,
`internal/db/dbtest/record_shares_typed_test.go` and the isolation registry
(`internal/tenancy/isolation/acl_paths.go`).

## Model

```mermaid
erDiagram
    entity_definitions ||--o{ acl_versions : "ACL per publish"
    records ||--o{ record_shares : "shared with"
    principals |o--o{ acl_versions : "published_by"
    principals |o--o{ record_shares : "granted_by"
    principals |o--o{ record_shares : "user_id"
    groups |o--o{ record_shares : "group_id"
    acl_versions {
        uuid tenant_id PK
        uuid entity_definition_id PK
        int version PK
        jsonb rules "CHECK acl_rules_valid (TICK-629)"
        jsonb masks "CHECK acl_masks_valid (TICK-629)"
        uuid published_by
        timestamptz published_at
    }
    record_shares {
        uuid tenant_id PK
        uuid record_id PK
        text principal_kind PK
        uuid principal_id PK "generated: COALESCE(user_id, group_id)"
        uuid user_id FK
        uuid group_id FK
        uuid granted_by
        timestamptz granted_at
    }
```

Every foreign key is composite, `(tenant_id, …)`, so it holds the tenant even
though PostgreSQL checks it as the owner, past RLS.

`rules` and `masks` have the shape `internal/authz` decodes, enforced by
`acl_versions_rules_check` and `acl_versions_masks_check` (TICK-629; the
accepted shape and its cost are in
[`acl-versions-shape-check.md`](acl-versions-shape-check.md)).

A share names its principal in `user_id` (FK to `principals`) or `group_id`
(FK to `groups`). `record_shares_principal_check` holds exactly one of them
set, the one `principal_kind` names. So a group id written as a user, a user
id written as a group, an id the tenant does not have, and another tenant's
user or group are all refused (23503 for the foreign keys, 23514 for the
check). `principal_id` is a stored generated column,
`COALESCE(user_id, group_id)`, that no writer can set (428C9). It keeps the
primary key and the list-join index on one principal column. P3-30 had a
single unchecked `principal_id`; P3-30a (TICK-625) replaced it while the table
was still empty, which closed AR-S10-01.

No index backs `record_shares_user_fkey` or `record_shares_group_fkey` from
the parent side. Only a delete of a `principals` or `groups` row would use
one, and neither is ever deleted: both are tombstoned (ADR-004-E5).

## Access and grants

| Role | acl_versions | record_shares |
|---|---|---|
| nava_app, nava_worker | SELECT, INSERT | SELECT, INSERT |
| every other role | nothing | nothing |

Both tables are immutable: publishing an ACL inserts version n + 1; an unshare
is not in S10. `ENABLE` + `FORCE` RLS, one policy per command
(`_select`, `_insert`) testing `app.tenant_id`.

## Access patterns and indexes

| Query | Index | Plan |
|---|---|---|
| Newest ACL of a type (P3-31) | `acl_versions_pkey` | backward PK scan, `LIMIT 1` |
| Shares of one record (record view) | `record_shares_pkey` prefix `(tenant_id, record_id)` | PK range scan |
| Records shared with the caller's principal ids (list, P3-34) | `record_shares_principal (tenant_id, principal_id)` | bitmap scan, then `records_pkey` probes |
| `record_shares` → `records` FK | `record_shares_pkey` prefix | — |

## Evidence: the list-join index

Setup: PostgreSQL 16.10 (`postgres:16.10`, the compose image) in Docker 29.9.2
on a 12th Gen Intel Core i7-1260P laptop (16 threads, Docker VM 19.4 GiB),
`max_parallel_workers_per_gather = 0`, superuser (no RLS; this compares index
shapes only). 1,000,000 records over 50 tenants, one holding 400,000;
2,000,000 shares, 2,000 principal ids per tenant. Query: the big tenant's
newest 50 records shared with 4 principal ids (one user, three groups), which
reach 1,573 records. The script ran from `scratch/acl-tables-bench/`, which
TICK-625 removed; the figures below are the record. P3-30a keeps the same
`(tenant_id, principal_id)` key, so they still apply.

| Index | Size | Execution (2 runs, warm) | Buffers | 20,000-share insert |
|---|---|---|---|---|
| `(tenant_id, principal_id)` | 18 MB | 12.0, 13.0 ms | 7,973 | 304 ms |
| `(tenant_id, principal_id, record_id)` | 129 MB | 12.4, 16.5 ms | 6,506 | 298 ms |

The covering index makes the share lookup index-only (30 buffers instead of
1,497), but 6,476 of the buffers in both plans are the `records_pkey` probes,
so the total time does not improve. B-tree deduplication collapses the
two-column index's repeated `(tenant, principal)` keys, which is why it is a
seventh the size. Kept: the two-column index, as PLAN-003 states it. Revisit
in P3-36 if the list query's shape changes.

## The own-tickets floor

An outside user (`principals.kind = 'external'`, ADR-017 D1 and D8) sees only
the tickets it requested, whatever the access document says. The floor is in
the planner (`internal/authz/plan.go`), not in the document, so no admin can
switch it off and a policy written for staff opens nothing to an outsider.

A customer's floor is `requester_id = me`. A guest's, and that of an outside
user whose sign-in method is not known, is `requester_id = me AND
created_by = me` (ADR-017-E4 E4-1;
[how it holds together](../architecture/record-acl.md)).

| Caller's kind | What `plan()` returns |
| --- | --- |
| `user`, `integration` | the document's policies, as before |
| `system` (a workflow or tool, in memory only, never stored) | the same |
| `external` | `floor AND` each policy; nothing for `internal`, or with no id |
| unset or anything else | nothing |

```mermaid
flowchart LR
  D[policy document] --> P["plan(): fold each policy for the caller"]
  P --> K{kind}
  K -->|staff, system| R[renderings]
  K -->|external| F["floor AND policy"] --> R
  K -->|unset, unknown| N[no policy]
  R --> A["Allows, explainer, workflow policy test"]
  R --> L["list: one branch, floor AND (P1 OR P2 …)"]
```

The floor goes on before anything looks for a policy that is always true, so
`AllRows` is never set for an outside user. A list merges the policies into one
term and walks `records_list_requester`; it has no branches and no org-unit
driver.

Two rules follow from the kind elsewhere: an outside user carries no groups
wherever a caller is built (`pgstore.Principal`, `authz.PrincipalOf`), and the
record pipeline refuses one as an `assignee_id` with the same error as an
unknown user id.

## Outside users' fields and types (TICK-1514)

On top of the floor, an outside user reads and writes only what the tenant
listed in `external_access_settings` (ADR-017 D9), read on every request:

| Rule | Where |
| --- | --- |
| A field is readable (writable) only when it is on the type's `read` (`write`) list **and** every mask admits the caller | `authz.Readable`, `authz.Writable`; the lists are bound by `BindExternal` in `ACL.published`, so reads, filters, sorts, writes, capabilities and the history masks all follow |
| The fields mapped to `assignee_id` and `assignment_group_id` are never readable or writable; the one mapped to `requester_id` is never writable (a create defaults it to the caller) | `BindExternal` |
| A category field is hidden when its selector is not on the read list | `BindExternal` |
| An outside user whose policy has no lists bound reads and writes nothing | `externalAdmits` (fail closed) |
| A type not listed, or any type while `enabled` is false, answers as an unknown type (404) and is left out of `GET /entity-types` | `server.currentType`, `exposedType`, `Store.ListOnly` |
| The record columns that name no person (`created_at`, `updated_at`, `number`) are always readable, so a list can sort and page by `created_at` and `updated_at`; masks on them still apply | `authz.SystemColumns`, `BindExternal` |
| A linked record of a hidden type reads like a missing record: dropped from links and history, never a 500 | `ACL.CanRead` (`ErrNotVisible`), `CanWrite`/`CanTransition` (`ErrForbidden`) |
| A record is shaped by its own version's mapping: the old assignee and group fields are removed, the old requester field stays only with the caller's own id, and the assignment group is never shown | `server.dropPeopleFields` |
| The settings row is read with an explicit tenant filter (`tenancy.TenantOf`), held by row-level security too; no tenant set is an error | `externalaccess.Load` |
| The external gate lets `user` and `integration` through, checks `external` against the marked operations, and refuses any other kind (empty, `system`, unknown) with 403 `forbidden` | `server.externalGate` |
| `getEntityType` names only the properties the caller may read or write: in the schema (allow-listed top-level keywords only; `schema_sha256` hashes the bytes returned), inside each kept property (known keywords only; an `x-nava-rule` on a hidden field is dropped; a `$ref` is replaced by a pruned copy of its target, or dropped when that is a hidden property), `fixed_columns`, the layout (an emptied section and its step go), the categories and `form_schema` (both dropped when the selector is hidden); no `backfill`. `states` stays whole: it names states and transitions, not fields | `server.outsideVersion`, `metadata.VisibleSchema` (E1-6) |
| History: each entry keeps only readable fields, minus every field any version of the type mapped to the assignee or group; a requester field is null unless it is the caller's own id; an entry with nothing visible is dropped **before** paging | `server.outsideHistory`, `entitytypes.Store.PersonFields` (E1-7) |
| Person ids: an outside caller sees `actor_id`/`author_id` only for their own entries; anyone else's is null with a label (`actor_label`/`author_label`): the tenant's display name, else `Support` (another outside person too, until S70 gives them their own label). Staff get every id and a null label. An outside user never holds `internal` | `server.personLabels`, `authz.ACL.CanInternal` (E1-6, E1-7) |

```mermaid
flowchart LR
  R[request] --> T{type exposed?<br/>Settings.Type}
  T -- no --> U[404 as unknown type]
  T -- yes --> P[ACL.published]
  P --> B["BindExternal: lists minus assignee, group;<br/>requester read-only"]
  B --> M[Readable / Writable = list AND masks]
```
