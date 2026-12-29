# Secret store and connector registry (TICK-1664)

Scope: ADR-023 D1, D3, D8, D10, D11, D14 and D16. Three migrations, listed in
[Migrations](#migrations); grants in `db/grants.yaml`, gate in `internal/db/catalog/rekey.go`.
PostgreSQL 16.10. The functions that write and read a secret are in
`internal/secret/store.go`, the key rotation in `cmd/nava-secrets` (TICK-1665).
The connector routes are in
`internal/server/adapters.go`, the registry in `internal/adapter/catalog` (TICK-1667).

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
        uuid id PK "UUIDv7, not secret"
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

**Never put secret content in `tenant_secret_key`.** `nava_rekey` can read every
column of it, including any added later, and the gate doesn't report that: CI-K3
pins the columns of `tenant_secret` only. A story that adds a column to
`tenant_secret_key` also pins that table's columns in
`internal/db/catalog/rekey.go`.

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

## Functions

Each works in the caller's open transaction and takes the tenant from it.

| Function (`internal/secret`) | What it does | Refuses with |
| --- | --- | --- |
| `Sealer.Put` | Stores version 1 with one wrap | `ErrNoSealingKey` when the service has no public key for the kind's pair |
| `Sealer.Replace` | Keeps the id, raises the version, swaps all wraps for one new one | `ErrNoSealingKey`, then `ErrIsolation`, then `ErrNotFound` |
| `Delete` | Deletes the wraps, then the secret. The row that used it goes first | `ErrIsolation`, then `ErrNotFound` |
| `Load` | Returns the encrypted secrets in the order asked for; decrypt them after the transaction with `internal/secret/open` | `ErrNotFound` for the whole call |

- `Put` makes the id, a UUIDv7. **Ids are not secret:** one shows roughly when the
  secret was stored and gives no access. The routes of
  the owning resource never return it (ADR-023 D4); the tenant's own audit log
  shows it as `subject_id`.
- An unknown id, another tenant's and one of another kind give the same
  `ErrNotFound`.
- `ErrIsolation` means that the transaction isn't `READ COMMITTED`. Under a
  stricter level, `Replace` and `Delete` would miss a wrap that a rotation has
  just added.
- The three writes need a principal in the context (`identity.NewContext`), or
  they return `ErrNoActor`. Each adds one audit entry with the kind and version.
- `Load` returns `ErrNotFound` for the whole call if one secret has no wrap that
  the role can see, and counts that secret in `nava.secrets.no_wrap`, by kind. It
  uses OpenTelemetry's global meter, and no service sets one yet: the first
  service that calls `Load` must call `otel.SetMeterProvider`, or nothing is
  counted.

## Key rotation

`nava-secrets` runs on the operator's host as `nava_rekey`. RFC-049 §4 has the
seven steps of a rotation; `rekey` is step 4, `drop` step 5 and `status` step 6.

| Command | What it does |
| --- | --- |
| `keygen` | Writes a new key pair to two new files. Needs two different `--holder` names unless `NAVA_ENV=dev` |
| `rekey` | Adds a wrap under the new key to every secret of the pair. Needs `NAVA_SECRETS_PRIVATE_FILE` |
| `drop` | Deletes a secret's old wrap, if the same version has one under the target key |
| `status` | Counts the wraps per key, and secrets or wraps that aren't as `--expect` says |

`rekey`, `drop` and `status` connect with `NAVA_SECRETS_DATABASE_URL`. Exit
codes: 0 done, 1 error, 2 refused input, 3 some secrets were skipped (run it
again), 4 `status` has a finding. The exact commands, what each exit code asks
for, and how to restore deleted wraps: [`secret-keys.md`](../operator/secret-keys.md).

```mermaid
sequenceDiagram
    participant N as nava-secrets
    participant P as PostgreSQL
    participant C as Customer's Replace
    N->>N: make the new wrap (no transaction open)
    N->>P: BEGIN READ COMMITTED, SET LOCAL limits
    N->>P: pg_advisory_xact_lock (one rotation change at a time)
    N->>P: INSERT the wrap
    alt the customer has the secret's row
        P-->>N: 55P03 after 200 ms
        N->>N: skip, try again in the next pass (3 at most)
        C->>P: goes on
    else
        N->>P: COMMIT
        C->>P: waits for this one secret only
    end
```

- **A customer waits** about 200 ms per secret at most, or about 5 s if
  `nava-secrets` freezes: then PostgreSQL ends its session.
- **Stopping it** at any point is safe. Running it again ends in the same state.
- **`status` findings:** `no_wrap` (the customer must enter the secret again),
  `no_expected_wrap` (rekey isn't finished), `wrong_pair` and `unexpected_key`.
  Give one `--expect` per pair in use.

## Indexes

Five, each one a key: the three primary keys, `tenant_secret (tenant_id, id,
version)`, which the foreign key needs, and `tenant_adapter (tenant_id, id)`.
The primary keys serve the lookup of one secret, its wraps and one connector,
and the rotation's paging over all secrets (`TestTICK1664Indexes` checks the
plans, as `nava_app` and `nava_rekey` with row-level security on). A write of a
secret and one wrap maintains three index entries.

## Migrations

Three files, one transaction each (TICK-1937).

| Migration | What it does | Locks until it commits | Down refuses |
| --- | --- | --- | --- |
| `20261228150000_secret_store_audit_check.sql` | Adds the audit subject types `tenant_secret` and `tenant_adapter`, `NOT VALID` | `ACCESS EXCLUSIVE` on `audit_log`; no scan | while an audit entry of one of them exists |
| `20261228150100_secret_store.sql` | Creates the three tables, their policies and triggers | `SHARE ROW EXCLUSIVE` on `tenants`; no scan | while a secret or a connector row exists |
| `20261228150200_secret_store_validate.sql` | Validates the check | `SHARE UPDATE EXCLUSIVE` on `audit_log` during the scan; writes go on | never: nothing to undo |

- **Why the first two are apart:** a change to a customer's settings or state
  writes `tenants` first and `audit_log` last. One transaction that locks
  `audit_log` and then `tenants` deadlocks with it, and PostgreSQL cancels one
  of the two. `TestTICK1937MigrateBesideASettingsChange` runs each migration,
  up and down, beside such a change.
- **A wait for a lock** ends after 5 s (`lock_timeout`), and the migrate job
  tries again.
- **A refused Down** stops at the file that refuses. The files after it are
  rolled back by then, which loses no data; run the migrate job to restore them.

## Adding a kind

Replace `tenant_secret_kind_check` as `NOT VALID` with `lock_timeout` set, and
validate it in the next migration.
