---
title: "Secrets and connectors"
section: database
status: delivered
tables: [tenant_secret, tenant_secret_key, tenant_adapter]
adrs: [ADR-023]
stories: [S85]
sources: [docs/data/secret-store.md, db/migrations/20261228150000_secret_store_audit_check.sql, db/migrations/20261228150100_secret_store.sql, db/migrations/20261228150200_secret_store_validate.sql, db/grants.yaml, internal/db/catalog/rekey.go, internal/secret/store.go, internal/adapter/catalog/store.go]
invariants: [I1, I3, I4]
tests: [TestTICK1664WrapFollowsItsVersion, TestTICK1664AuditAtCommit, TestTICK1664Indexes, TestTICK1664GatePinsRekey, TestStoreIsolationLevel, TestTICK1937MigrateBesideASettingsChange]
---

Three tables from [S85](../stories/s85.md). The full reference, with the store's functions and their errors, is [`docs/data/secret-store.md`](../../../data/secret-store.md).

| Table | One row is |
|---|---|
| `tenant_secret` | a customer's password or key for an outside system, encrypted |
| `tenant_secret_key` | a **wrap**: that secret's own key, locked with a master key. Usually one per secret, two during a [key rotation](../system/nava-secrets.md) |
| `tenant_adapter` | a customer's setting of one [connector](../system/connectors.md). No row means the default |

How the locks work, and who can open them: [Stored secrets](../security/15-stored-secrets.md).

## Rules the database keeps

- **A wrap fits one version.** Its foreign key includes the version, so a wrap for a value that was replaced meanwhile is refused (`TestTICK1664WrapFollowsItsVersion`).
- **Nothing cascades.** Delete what uses the secret, then its wraps, then the secret.
- **A change commits only with its audit entry,** for `tenant_secret` and `tenant_adapter`. `tenant_secret_key` is exempt ([Audit log](audit.md#connectors-and-secrets-s85)).
- **`Replace` and `Delete` need `READ COMMITTED`.** Under a stricter level they would miss a wrap that a rotation has just added, so the functions refuse it (`TestStoreIsolationLevel`).

## Rules for the next change

- **Never put secret content in `tenant_secret_key`.** `nava_rekey` can read all its columns for every tenant, including new ones. The check after each migration (CI-K3) doesn't report that; only `TestTICK1664GrantsAreExactlyThese` does. If you add a column, also pin the table's columns in `internal/db/catalog/rekey.go`.
- **A new kind of secret** replaces `tenant_secret_kind_check` as `NOT VALID`; the next migration validates it.

## Diagram

<!-- gen:er area=secret-store -->

## Tables

<!-- gen:tables area=secret-store -->
