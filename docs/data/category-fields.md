# Category fields: the two columns (S59, ADR-015)

Migrations: `db/migrations/20261211070000_entity_definition_versions_categories.sql`,
`20261211070100_entity_definition_versions_categories_validate.sql`,
`20261211070200_records_dormant_data.sql`.
Tests: `internal/db/dbtest/category_columns_test.go`.

```mermaid
erDiagram
    entity_definitions ||--|{ entity_definition_versions : "(tenant_id, definition_id)"
    entity_definitions ||--o{ records : "(tenant_id, entity_definition_id)"
    entity_definition_versions {
        uuid tenant_id PK
        uuid definition_id PK
        integer version PK
        json schema "every ticket's fields"
        json categories "NULL = no categories; at most 65,536 bytes"
        bytea categories_sha256 "SHA-256 of the categories bytes"
    }
    records {
        uuid tenant_id PK
        uuid id PK
        jsonb data "the current category's values"
        jsonb dormant_data "NULL, or set-aside values by category"
    }
```

| Point | How |
|---|---|
| Existing rows | NULL in every new column. No table rewrite. |
| `categories` | `json` plus a checksum, as `schema` is: stored byte for byte. Four checks: a JSON object, both columns NULL or both set, the checksum matches, at most 65,536 bytes. |
| Who writes `categories` | `nava_app`, on INSERT. `nava_onboard` could, through its whole-table INSERT on the tenant it is provisioning. No role updates a version. |
| Who writes `dormant_data` | `nava_app` and `nava_worker`. An update needs an audit entry in the same transaction (`records_audit_commit_check`). It is not a payload column, so it stays out of `metadata.PayloadColumns` and the entry's content. |
| Who reads them | `nava_app` and `nava_worker`. Not `nava_audit_reader`. |
| Tenant isolation | Both tables' forced RLS policies are per row and cover the columns. |
| Indexes | None. `dormant_data` is read by record id, on a category change only, at the version the write read, without a row lock (`store.ReadDormant`; the read and the update both check the version, so a stale save gets 412). |
| List page | Its materialized form names its columns, so `dormant_data` is not carried. |
| Down | Deletes every category definition and set-aside value for good. |

## Why one file per table

Adding a column takes `ACCESS EXCLUSIVE` on its table. A PATCH of a record
reads `records` and then the stored definition version; other requests read
the definition first. One transaction that held one table and waited for the
other could deadlock with a user's request, so each table has its own file.
The checks are added `NOT VALID` and validated in a third file, so the scan
does not block reads or publishes.
