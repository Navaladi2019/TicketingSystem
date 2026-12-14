# Two-person access change requests (TICK-1419)

Design: ADR-012-A1 A1-8, A1-12, Consequences, A6
(`docs/adr/ADR-012-A1-ai-drafted-access-two-person.md`). Plan: PLAN-013-A1
(`docs/delivery/plan-adr-012-a1.md`, D-13A1-6, D-13A1-7). Schema:
`db/migrations/20261214103000_access_change_request.sql` and its validate
step `20261214103100`. Tests: `internal/db/dbtest/access_change_request_test.go`,
`internal/groupsync/added_at_integration_test.go`, isolation registry entries
in `internal/tenancy/isolation/registry.go`.

## Model

```mermaid
erDiagram
    tenants ||--o{ access_change_request : "tenant_id"
    entity_definitions ||--o{ access_change_request : "(tenant_id, definition_id), kind acl only"
    principals ||--o{ access_change_request : "requested_by, decided_by"
    access_change_request ||--o| acl_versions : "(tenant_id, change_request_id)"
    principals ||--o{ group_members : "principal_id"

    access_change_request {
        uuid tenant_id PK
        uuid id PK
        text kind "acl | setting"
        uuid definition_id "acl only"
        int base_acl_version "acl only"
        jsonb rules "acl only, canonical"
        jsonb masks "acl only, canonical"
        bool setting_value "setting only"
        jsonb reasons "array"
        uuid requested_by
        uuid ai_run_id "no FK until TICK-1432"
        text state "pending | approved | rejected | withdrawn"
        timestamptz created_at
        timestamptz expires_at "set by the writer"
        uuid decided_by
        timestamptz decided_at
        int applied_version "approved acl only, single use"
    }
    acl_versions {
        uuid change_request_id "new, NULL unless from a request"
    }
    group_members {
        timestamptz added_at "new, DEFAULT now()"
    }
    tenants {
        bool access_two_person "new, NOT NULL DEFAULT true"
    }
```

## Constraints

| Constraint | Rule |
|---|---|
| `access_change_request_acl_columns_check` | `acl`: `definition_id`, `base_acl_version`, `rules`, `masks` set, `setting_value` NULL. `setting`: the reverse. |
| `access_change_request_applied_check` | `applied_version` is set exactly when `state = 'approved' AND kind = 'acl'`. |
| `access_change_request_applied_key` (unique, partial) | `(tenant_id, definition_id, applied_version) WHERE applied_version IS NOT NULL`: a published version comes from at most one request. |
| `access_change_request_decision_check` | `decided_by` and `decided_at` are set together, exactly when `state <> 'pending'`. |
| `access_change_request_expires_check` | `expires_at > created_at`. Bounds (1 h to 30 d, default 7 d) are the writer's platform config. |
| `access_change_request_reasons_check` | `reasons` is a JSON array. |
| `kind_check`, `state_check`, `base_version_check` | Closed vocabularies; `base_acl_version >= 0`. |

Expired and stale are not states: they are computed at read and decide time
from database `now()` and the current ACL version (A1-8).

## Access

- `nava_app`: SELECT, INSERT, and UPDATE of `state`, `decided_by`,
  `decided_at`, `applied_version` only. No DELETE (a request is withdrawn).
  The keys and the stored content cannot change after filing. No other role
  has any privilege. RLS is enabled and forced, one policy per command,
  canonical tenant predicate on `tenant_id`.
- `nava_app` also reads and updates `tenants.access_two_person` (the publish
  gate, the setting route and a setting request's approval). That update is
  audited as `tenant_setting`, so it is a `mirror_exempt` column of the
  platform `tenants` entry, like `time_zone` and `display_name`.
- Every tenant-scoped query leads with `tenant_id`: the primary key serves
  get and lock by id, `access_change_request_list (tenant_id, state,
  created_at)` serves the list, and the single-use key serves lookups by
  definition.

## Audit

The commit check is attached with the new subject type
`access_change_request` (subject id the request id). Every INSERT, and every
UPDATE of a decision column, must have an audit entry about the request in
the same transaction. So the service writes one entry on create and one on
each decision (approve, reject, withdraw). An approval also writes its
`acl_policy` publish entry, with `CausationID` the request entry (A1-8). The
DB enforces the request entries; it does not enforce the causation link.

## Columns on existing tables

All three are catalogue-only changes. A NULL column, or a non-volatile
default stored as the attribute's missing value, rewrites no table; the lock
is a brief ACCESS EXCLUSIVE under `lock_timeout = 5s`.

- `acl_versions.change_request_id`: the FK is added in the same `ALTER TABLE`
  as the column, so every existing row is NULL and `MATCH SIMPLE` checks none.
  This is the TICK-715 exemption (`docs/data/fk-validate-force-rls.md`).
- `group_members.added_at timestamptz NULL DEFAULT now()` (A6): existing rows
  read the migration time, earlier than any request, so existing admins can
  approve. groupsync's `applyMembers` inserts only new pairs and deletes only
  pairs no longer wanted, so an unchanged membership keeps its value.
  Removing and re-adding a member gives a newer value, which fails closed.
  `TestA6AddedAtSurvivesResync` pins this. A NULL refuses the approval.
- `tenants.access_two_person boolean NOT NULL DEFAULT true` (A1-12, OQ1): on
  for every tenant, existing ones included.

## Index cost

No benchmark: the table is written about once per widening access change and
holds at most a few thousand rows per tenant. Each insert maintains three
B-trees: the primary key, the list index, and the single-use key. The
single-use key holds only approved `acl` rows. Nothing on the record write or
read path changes: the new columns on `acl_versions`, `group_members` and
`tenants` have no index. The approval reads `added_at` through the existing
primary key `(tenant_id, group_id, principal_id)`.

## Down

Down drops the table and the three columns, and restores the old subject
list as a NOT VALID CHECK. It is safe only while no audit entry has subject
type `access_change_request`. Such a row would stay, but a later VALIDATE (a
dump and restore) would refuse it.
