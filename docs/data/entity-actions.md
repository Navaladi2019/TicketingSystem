# Action documents: versions, the workflow pin and the audit values (TICK-1644)

Each record type has one document that lists its actions and routing rules. Every publish stores a new numbered version, and a version never changes. A workflow version can be pinned to the document version it was published against.

- **Design:** [ADR-019-A3](../adr/ADR-019-A3-actions-on-the-record-type.md), "The table" and "The pin"; [ADR-019](../adr/ADR-019-tenant-ontology.md) D12 and [annex section 3](../adr/ADR-019/annex-tables-and-migrations.md#3-audit-entries-for-actions-d12). The ADR wins over this page.
- **Migrations:** `db/migrations/20261227110000_entity_action_versions.sql`, and `20261227110100` which validates its two audit checks.
- **Tests:** `internal/db/dbtest/entity_action_versions_test.go`, and the entries in `internal/tenancy/isolation/registry.go`.

## Model

```mermaid
erDiagram
    entity_definitions ||--o{ entity_action_versions : "(tenant_id, entity_definition_id)"
    principals |o--o{ entity_action_versions : "(tenant_id, published_by)"
    entity_action_versions |o--o{ workflow_definition_versions : "(tenant_id, trigger_entity_definition_id, action_version)"

    entity_action_versions {
        uuid tenant_id PK
        uuid entity_definition_id PK
        int version PK "from 1"
        json doc "the published bytes"
        bytea doc_sha256 "CHECK = sha256(doc)"
        uuid published_by "NULL = onboarding or the operator command"
        timestamptz published_at "DEFAULT now()"
    }
    workflow_definition_versions {
        uuid tenant_id PK
        uuid definition_id PK
        int version PK
        uuid trigger_entity_definition_id "NOT NULL"
        int action_version "the pin; NULL = none"
    }
```

## The table

| Constraint | Rule |
|---|---|
| `entity_action_versions_pkey` | One row per type and version. Two publishes of the same version: the second gets `23505` |
| `entity_action_versions_entity_definition_fkey`, `_published_by_fkey` | The type and the publisher belong to the same tenant |
| `entity_action_versions_version_check` | `version >= 1` |
| `entity_action_versions_doc_check` | The document is a JSON object |
| `entity_action_versions_doc_sha256_check` | `doc_sha256` is the SHA-256 of the stored text |
| `entity_action_versions_doc_size_check` | The same text is at most 262,144 bytes. It counts bytes, not characters |

- **`doc` is `json`, not `jsonb`.** `jsonb` would reorder keys and drop spaces, so the hash would no longer be of what was published.
- **The primary key is the only index.** Reading the current version (`ORDER BY version DESC LIMIT 1` for one type), reading one version, and the pin's foreign key all look up `(tenant_id, entity_definition_id, …)`. Nothing deletes a type, a person's row or a version, so the referencing side of the foreign keys needs no index. No timed run was made for this table.
- **`workflow_definition_versions` got no new index either.** Finding the workflow versions pinned to a type is the publish report's query. The task that builds the report shows its plan.

## The pin

`workflow_definition_versions.action_version` points to a version of the document of the workflow's own trigger type.

| Pin | Result |
|---|---|
| Empty | Accepted. Every version published before this change has none, and nothing sets one in S80 |
| A version of the workflow's own type | Accepted |
| A version that only another type or another tenant has, or that doesn't exist | Refused, `23503` on `workflow_definition_versions_action_version_fkey` |

- PostgreSQL skips a foreign key when one of its columns is empty. `tenant_id` and `trigger_entity_definition_id` are `NOT NULL`, so only an empty pin skips the check.
- **PostgreSQL can't see that a pin is missing.** The step that needs one fails without a retry (ADR-019-A3).

## Who may do what

Row-level security is enabled and forced, with one select policy and one insert policy, both on the usual tenant test.

| Role | `entity_action_versions` |
|---|---|
| `nava_app` | SELECT, INSERT |
| `nava_worker` | SELECT |
| Everyone else | Nothing |

No role can update or delete a version: the grants and the policies are both missing. There is no trigger for it. Removing a tenant needs a grant for `nava_offboard`, which TICK-1606 (S64) adds.

## Audit

| Entry | `subject_type` | `action` | `subject_id` | Written by |
|---|---|---|---|---|
| A version was published | `entity_actions` | `publish` | The type's id | The transaction that publishes. Without it the commit fails with `23514` on `entity_action_versions_audit_commit_check` |
| An action ran on a record | `action_run` | `run` | The record's id | The task that runs actions; nothing writes it yet |

- The database accepts each value in its own list and doesn't tie subject type and action together, as for the other types.
- The lists in Go are `subjects.EntityActions`, `subjects.ActionRun` and `audit.ActionRun`. `TestP510bSubjectTypesMirrorRegistry` compares them with the database.

**The inputs of actions must be erased with their record.** An `action_run` entry keeps the values someone entered in `diff`, and those can be personal data. `subject_id` is the record's id, so an erasure that goes by record finds these entries through `audit_log_subject`. Any erasure code must include `action_run`, not only `record`.

## Locks and rollback

Each wait for a lock is limited to 5 s by `lock_timeout`. The locks are held until the migration commits.

| Statement | Lock | What waits |
|---|---|---|
| Drop and re-add two checks on `audit_log` | `ACCESS EXCLUSIVE` on `audit_log` and its partitions | Every audited write, and reads of the log |
| Create the table | `SHARE ROW EXCLUSIVE` on `entity_definitions` and `principals` | Their writes; reads go on |
| Add the pin and its key | `ACCESS EXCLUSIVE` on `workflow_definition_versions` | Its reads and writes |
| Validate the two checks (second migration) | `SHARE UPDATE EXCLUSIVE` on `audit_log` | Nothing that reads or writes rows |

- No table is rewritten, and the first migration reads no rows of `audit_log`. The second reads the whole log once per check.
- **The pin and its key are one `ALTER TABLE`.** The new column is empty in every row, so there is nothing for the key to check (see [fk-validate-force-rls.md](fk-validate-force-rls.md)).
- **Rolling back** is refused with `55006` while a pin, a document version, or an audit entry with `entity_actions`, `action_run` or `run` exists.
- **The subject list is replaced as a whole.** If two stories both replace it, the one merged second must list the values of both.
