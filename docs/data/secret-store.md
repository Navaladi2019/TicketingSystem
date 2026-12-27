# Secret store and connector registry (TICK-1664)

Scope: ADR-023 D1, D3, D8, D10, D11, D14 and D16. Migrations
`20261227030000_secret_store.sql` and `20261227030100_secret_store_validate.sql`,
grants in `db/grants.yaml`, gate in `internal/db/catalog/rekey.go`.
PostgreSQL 16.10. This page covers the database only. The functions that write
and read these tables come with TICK-1665, the connector routes with TICK-1667.

A customer's key for an outside system is stored encrypted in `tenant_secret`.
The key that encrypted it is stored in `tenant_secret_key`, itself locked with a
master key that is never in the database. One such locked copy is a **wrap**.
`tenant_adapter` records which built-in connectors a customer has switched on.

```mermaid
erDiagram
    tenants ||--o{ tenant_secret : "tenant_id"
    tenants ||--o{ tenant_adapter : "tenant_id"
    tenant_secret ||--o{ tenant_secret_key : "tenant_id, id, version"
    tenant_secret {
        uuid tenant_id PK, FK
        uuid id PK "random"
        text kind "inbound_hmac or ai_model_key"
        int version "from 1, up on every replacement"
        bytea ciphertext "29 to 16412 bytes"
        timestamptz created_at
        timestamptz replaced_at "null until replaced"
    }
    tenant_secret_key {
        uuid tenant_id PK, FK
        uuid secret_id PK, FK
        text kek_id PK "which master key locked it"
        int secret_version FK
        bytea wrapped_dek "48 to 4096 bytes, 1168 today"
    }
    tenant_adapter {
        uuid tenant_id PK, FK
        text adapter_key PK "such as webhook.generic"
        uuid id UK "the audit entry's subject"
        boolean enabled
        int adapter_version "the version in use"
        jsonb config "an object, at most 16 KiB as text"
        bigint version "for If-Match"
        timestamptz created_at
        timestamptz updated_at
    }
```

## Who may do what

| Role | `tenant_secret` | `tenant_secret_key` | `tenant_adapter` |
| --- | --- | --- | --- |
| `nava_app` | INSERT, DELETE, UPDATE of `ciphertext`, `version`, `replaced_at`; SELECT of all but `ciphertext` | INSERT, DELETE; SELECT of all but `wrapped_dek` | SELECT, INSERT, UPDATE of `enabled`, `adapter_version`, `config`, `version`, `updated_at` |
| `nava_rekey` | SELECT of `tenant_id`, `id`, `kind`, `version` | SELECT, INSERT, DELETE | nothing |

No other role holds anything here. The rights of `nava_inbound` come with
TICK-1317, `nava_worker`'s with TICK-1670 and `nava_offboard`'s with TICK-1606.

- `nava_app` works in its own tenant only: every table is under `ENABLE` and
  `FORCE ROW LEVEL SECURITY` with the tenant predicate.
- `nava_rekey` reaches every tenant through four allow-listed policies:
  `tenant_secret_rekey_select` and `tenant_secret_key_rekey_select`, `_insert`
  and `_delete`. It runs only while an operator rotates a master key.
- **The gate (CI-K3)** runs after every migration. It fails when `nava_rekey`
  holds anything on `tenant_secret` but those four columns, lacks one of them,
  or is named by a fifth policy. It compares real privileges with a list in the
  code, so widening `db/grants.yaml` as well doesn't get past it.

## Rules the database keeps

| Rule | How |
| --- | --- |
| A wrap opens the version it was made for | The foreign key includes `version`, so a late wrap of a replaced value gets `23503` |
| A secret isn't deleted before its wraps | No cascade: `23503`. Order: owners, wraps, secret |
| `Replace` and `Delete` of one secret take turns | Their first statement is `SELECT version … FOR UPDATE`; the `UPDATE` grant on three columns is enough for it |
| A rotation waits for a running `Replace` | The foreign key check locks the secret's row, so `nava_rekey` needs no lock right of its own |
| Every change of a secret or a connector has an audit entry | `audit_commit_check` at COMMIT. The entry for a secret holds `kind` and `version` only |

`tenant_secret_key` needs no audit entry (`db/audited-tables.yaml` has the
reason). `version` and `updated_at` of `tenant_adapter` are set by the
application, not by a trigger.

## Indexes

Five, each one a key: the three primary keys, `tenant_secret (tenant_id, id,
version)`, which the foreign key needs, and `tenant_adapter (tenant_id, id)`.
The primary keys serve the lookup of one secret, its wraps and one connector,
and the rotation's paging over all secrets (`TestTICK1664Indexes` checks the
plans, as `nava_app` and `nava_rekey` with row-level security on). A write of a
secret and one wrap maintains three index entries.

## Adding a kind

Replace `tenant_secret_kind_check` as `NOT VALID` with `lock_timeout` set, and
validate it in the next migration.
