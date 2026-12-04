# platform_audit_log: the platform audit sink

TICK-1266 (S23, PLAN-005-A3 T-A3-1). Implements [ADR-004-A3](../adr/ADR-004-A3-platform-audit-sink.md) A3-2 to A3-7, A3-9, A3-10 (Task A part) and A3-11 for `embedding_client_registry`. DDL: RFC-026 rev 1 §4.1. Migration: `db/migrations/20261204120000_platform_audit_log.sql`.

## Model

```mermaid
erDiagram
    embedding_client_registry ||..o{ platform_audit_log : "subject_key = client_id (no FK), checked at COMMIT"
    tenants ||..o{ platform_audit_log : "subject_key = id::text (no FK; Task B)"
    platform_audit_log {
        uuid id PK
        timestamptz occurred_at "DEFAULT now(), pinned by the insert assert"
        xid8 txid "DEFAULT pg_current_xact_id(), pinned"
        text action "create | update | state_change | delete"
        text subject_type "embedding_client_registry | tenant"
        text subject_key "1-255 chars"
        text actor_system "operator:<sub> | onboarding"
        text source "onboarding | system"
        text request_id "nullable, non-empty"
        json detail "nullable, <= 64 KB"
    }
    embedding_client_registry {
        text client_id PK
        text display_name
        text kind
        text state
    }
```

No `tenant_id` and no FK to `tenants`: an entry outlives an offboarded tenant. It is a global table (`db/global-tables.yaml`) but still under ENABLE + FORCE RLS.

## Indexes (A3-3)

| Index | Backs | Serves |
|---|---|---|
| `platform_audit_log_pkey (id)` | PK | — |
| `platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action)` | idempotency of an entry per transaction | the commit-check probe `txid = $1 AND subject_type = $2 AND subject_key = $3`, an Index Only Scan on its first three columns |

No other index. Evidence (postgres 16.10, i7-1260P, 16 threads, 40 GB RAM; [spike](../adr/ADR-004/spikes/postgres/rfc-026/pg-q2-commit-check-and-indexes.md)):

| Rows (≈ years) | Heap | `_pkey` | `_commit_key` | Probe |
|---|---|---|---|---|
| 10⁴ (1) | 2.0 MB | 408 kB | 872 kB | Index Only Scan, 0.024 ms, 2 buffers |
| 10⁵ (10) | 20 MB | 4.2 MB | 8.6 MB | Index Only Scan, 0.021 ms, 3 buffers |

The generic plan stays on `_commit_key` on a never-analysed table, so the check function needs no `force_custom_plan`. Write cost: two B-tree inserts per entry, at tens of entries a day. A subject-history reader (Task C, backlog) adds its own index with `CREATE INDEX CONCURRENTLY` once its `EXPLAIN` asks.

## Guards

| Layer | Object | Effect |
|---|---|---|
| Grants | `db/grants.yaml` | `nava_onboard`: SELECT, INSERT on the writer columns (not `occurred_at`, `txid`). No other role holds anything. |
| RLS | `platform_audit_log_onboard_select`, `_onboard_insert` | both `TO nava_onboard`, `true`; on the A.3 allow-list. A stray grant still reads 0 rows. |
| Insert assert | `platform_audit_log_insert_assert` (BEFORE INSERT, row) | `occurred_at = now()` and `txid = pg_current_xact_id()` for every role, superuser included; else 42501. |
| Append-only | `platform_audit_log_append_only` (BEFORE UPDATE OR DELETE OR TRUNCATE, statement) | 42501 for every role, owner and superuser included. |
| Pins | `internal/db/catalog` `ciPlatformAudit` (CI and every `nava-db migrate`) | C1 exactly the two policies; C2 no member of `nava_onboard`; C3 both guards enabled (`tgenabled = 'O'`); ENABLE + FORCE RLS. |

## Commit check (A3-9, A3-11)

`platform_audit_commit_check(subject_type, key_column)`: deferred, `SECURITY INVOKER`. At COMMIT it requires an entry with this transaction's `txid`, the subject type and `subject_key = key::text` (DELETE reads `OLD`); otherwise `23514`, constraint = the trigger name, message `platform_audit_missing`. One entry covers every checked row of that subject in the transaction, whatever its action. Attached to `embedding_client_registry` (INSERT, UPDATE, DELETE, key `client_id`) and listed under `platform:` in `db/audited-tables.yaml`, from which CI-A3 (`internal/db/audited`) reads each trigger's events, `UPDATE OF` and `WHEN`.

The probe reads the log as the committing role, so a checked write commits only as `nava_onboard` or a superuser.

## Contract for T-A3-2 and TICK-814

- Table `platform_audit_log`, columns as above; constraint `platform_audit_log_commit_key`.
- A registry write with no entry fails at COMMIT with SQLSTATE `23514`, constraint `embedding_client_registry_platform_audit_commit_check`.
- Fixture helper `internal/audit/platform/platformtest`:
  - `Append(ctx, tx pgx.Tx, subjectType subjects.PlatformType, subjectKey, action string) error` writes the entry as `nava_onboard` inside `tx` and restores the previous role.
  - `Exec(ctx, db Beginner, subjectType, subjectKey, action, sql string, args ...any) (pgconn.CommandTag, error)` runs one statement with its entry in a transaction of its own.
  - `RegisterClient(ctx, db Beginner, clientID, displayName, kind, createdBy string) error`.
- Subject list `subjects.Platform()` (`embedding_client_registry`, `tenant`), mirrored by `platform_audit_log_subject_type_check`.

## Locks and migration

Creating the table locks nothing existing. Attaching the registry trigger takes SHARE ROW EXCLUSIVE on `embedding_client_registry` under `lock_timeout = '5s'`; the registry is empty until TICK-814. The migration has a Down section. Test helpers must never `TRUNCATE` the sink: the guard refuses it (no current helper does).
