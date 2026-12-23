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

The generic plan stays on `_commit_key` on a never-analysed table, so the check function needs no `force_custom_plan`. Write cost: two B-tree inserts per entry, at tens of entries a day. S67 shipped a reader of one tenant's history without its own index; when to add one (with `CREATE INDEX CONCURRENTLY`) is in the [decision](../delivery/decisions/2026-12-21-s67-history-index-deferred.md).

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

## Writer: `platform.AppendPlatform` (A3-12, A3-13; TICK-1267)

`internal/audit/platform` is the one production writer. `AppendPlatform(ctx, tx pgx.Tx, PlatformEntry) (uuid.UUID, error)` writes one entry inside the caller's transaction, which runs as `nava_onboard` (only `cmd/nava-onboard` holds that pool). It never reads `app.tenant_id`.

```mermaid
flowchart LR
    tok[operator token] -->|ResolveOperator| op[identity.Operator<br/>validated sub]
    op -->|OperatorActor| actor[Actor<br/>sealed]
    onb[onboarding flow] -->|Onboarding| actor
    actor --> e[PlatformEntry]
    det[RegistryDetail / TenantDetail<br/>Change before, after] --> e
    e --> v{validate<br/>enums, key, actor}
    v -->|ErrInvalidEntry| x1[refused, no SQL]
    v --> p[jsondiff RFC 6902] --> s{secrets.Check<br/>config domain}
    s -->|ErrSecretInDiff| x2[refused, no SQL]
    s --> sz{detail <= 64 KB} -->|ErrInvalidEntry| x3[refused, no SQL]
    sz --> ins[INSERT in caller tx]
    ins -->|23505 on _commit_key| dup[ErrDuplicateEntry]
```

- **Actor (A3-13).** `Actor` is sealed (unexported field). The only constructors are `OperatorActor(identity.Operator)`, which stores `operator:<PrincipalID>` and refuses an empty sub, one over 255 bytes, or one with control, space or invalid UTF-8 characters, and `Onboarding()`, which stores `onboarding`. The zero `Actor` is refused. No request field can set the actor.
- **Detail (A3-12).** `Change{Before, After Detail}`. `Detail` is sealed to `RegistryDetail{client_id, display_name, kind, state}` and `TenantDetail{state, issuer, org_id, idp_aliases, email_domains, freed_email_domains, admin_group_id, auditor_group_id}`; a nil side is `{}` (create, delete), and the zero `Change` stores NULL. Only those two types (value or non-nil pointer) are encoded: a type declared elsewhere that embeds one, and so satisfies `Detail`, is refused before SQL. The detail type must match the subject type. It is stored as the `jsondiff` patch and passes `secrets.Check` on the config domain, so secret shapes (AWS keys, JWTs, PEM, tokens) and URL userinfo are refused. No field holds an email address, a secret or a token; a reflection test enforces it.
- **Errors.** `ErrInvalidEntry` (caller bug), `*secrets.ErrSecretInDiff`, `ErrDuplicateEntry` (joined to the 23505). Every refusal happens before any statement reaches the transaction.

## Who may name the table (A3-8)

The navalint analyzer `platformaudit` (`tools/navalint/platformaudit`) reports the identifier `platform_audit_log` in any Go string constant outside:

| Package | Why |
|---|---|
| `internal/audit/platform` and `internal/audit/platform/platformtest` (with tests) | the writer, and T-A3-1's fixture helper; no other subpackage |
| `cmd/nava-onboard` (with tests) | the only `nava_onboard` pool |
| `internal/db/catalog` (with tests) | the C1–C3 pins |
| `_test.go` files of `internal/db/dbtest` | the migration's own schema tests (PA-1 to PA-3, PA-10), as for `setconfig` |

Comments, SQL migrations and YAML manifests are not checked. `internal/audit/read` and `internal/audit/export` stay `audit_log`-only. `scripts/ci/lint-fixture.sh` proves the analyzer fires in the real `go vet` run.
