---
title: "15. Stored secrets: who can lock and unlock"
section: security
status: delivered
sources: [docs/adr/ADR-023-adapters-and-secrets.md, internal/secret/secret.go, internal/secret/seal.go, internal/secret/key.go, internal/secret/value.go, internal/secret/store.go, internal/secret/open/open.go, internal/secret/open/deps_test.go, internal/platform/idempotency/secret.go, cmd/nava-core/secrets.go, internal/db/catalog/rekey.go, deploy/compose/key_mounts_test.go, docs/operator/secret-keys.md, docs/data/secret-store.md]
adrs: [ADR-023]
invariants: [I1, I2, I3]
stories: [S85]
tables: [tenant_secret, tenant_secret_key, idempotency_keys]
packages: [internal/secret, internal/secret/open, internal/platform/idempotency]
tests: [TestOnlyListedProgramsUnlock, TestCheckDeps, TestMovedSecretDoesNotOpen, TestTamperedSecretDoesNotOpen, TestPlantedRowIsCorrupt, TestValueNeverPrints, TestValueNeverLogs, TestValueDoesNotEncode, TestStoreNotFoundIsUniform, TestTICK1664TenantIsolation, TestTICK1664GrantsAreExactlyThese, TestCIRekeyFails, TestPrivateKeyMounts, TestPrivateKeyMountsFixtures, TestNavaCoreGetsPublicKeysOnly, TestEverySecretRouteIsRegistered, TestSecretRouteWithoutSafeBodyStoresOnlyTheStatus, TestSecretRouteHashIsKeyed, TestSecretRouteWithoutPepperIsRefused]
---

## Boundary

Customers' passwords and keys for outside systems are stored encrypted. Someone with only the database, or a backup of it, can't read them. Someone in tenant A can't use a secret of tenant B, even if its row is copied into A's data.

## How a value is locked

```mermaid
flowchart LR
  V["the value"] -- "locked with a random key of its own (AES-256-GCM)" --> S[("tenant_secret")]
  D["that random key"] -- "locked with a master public key" --> W[("tenant_secret_key<br/>one row = a wrap")]
  P["master private key<br/>a file, never in the database"] -. opens .-> W
```

- **Two master key pairs.** `inbound` is for what outside systems use to reach us, `outbound` for what we use to reach them. Each half is its own file. The wrap uses HPKE with ML-KEM-768 and X25519.
- **Bound to its place.** The tenant, the secret's id and its version are part of both locks, and the kind is part of the value's. A row copied to another tenant, id or version doesn't open (`TestMovedSecretDoesNotOpen`).
- **Ids are not secret.** They are UUIDv7 and give no access. An unknown id, another tenant's and one of another kind all give the same "not found" (`TestStoreNotFoundIsUniform`).

## Who holds which key

| Program | Can lock | Can unlock | Database |
|---|---|---|---|
| `nava-core` | both pairs | nothing | Writes secrets of its transaction's tenant. Can't read an encrypted column |
| `nava-inbound` (S34, not built yet) | nothing | `inbound` only | |
| `nava-worker` (from S86) | nothing | `outbound` only | No rights on these tables until then |
| `nava-secrets` (an operator's command) | the pair being rotated | the same pair, only during `rekey` | `nava_rekey`: every tenant's wraps, never a value |

Two people also keep offline copies of both pairs. **Never keep a copy with a database backup:** together they open every secret.

## Enforcement points

- **The library is split in two** (`TICK-1663`). `internal/secret` locks, and any program may use it. `internal/secret/open` unlocks, and `TestOnlyListedProgramsUnlock` lists what every program under `cmd/` contains. It fails when any but the three above contains `open`, or when one of the three also contains an engine that could run tenant code (D9).
- **Key files.** `TestPrivateKeyMounts` reads `compose.yaml` and every overlay. It fails when a service that isn't on its list gets a private file. For `nava-core` only the two public files and the pepper pass.
- **Database rights.** `nava_app` has no `SELECT` on `ciphertext` or `wrapped_dek`. The check CI-K3 runs after every migration and compares what `nava_rekey` really holds on `tenant_secret` with a list in the code, so a wider `db/grants.yaml` doesn't get past it ([Database](04-database.md)).
- **A value can't be printed.** The type `secret.Value` prints as redacted in text, logs and errors, and refuses to be encoded.

**Rule for `tenant_secret_key`:** `nava_rekey` can read every column of that table, including one added later, and CI-K3 doesn't report it; only `TestTICK1664GrantsAreExactlyThese` does. Never put secret content there. A story that adds a column also pins the table's columns in `internal/db/catalog/rekey.go`.

## Routes that carry a secret

A stored reply to an `Idempotency-Key` could keep a secret. So a route whose request or answer holds one is registered with `idempotency.SecretRoutes` (D7):

- **The request's hash is keyed** with a pepper from a file, so it can't be used to test a guess.
- **Only a reply without the secret is stored.** If the handler gives none, only the status is kept, and a repeat gets no body.
- **Without a pepper** the route answers 422 `secret_store_not_available`, and the handler doesn't run.

The API contract marks such fields with `x-nava-secret: true`, and `TestEverySecretRouteIsRegistered` compares the marks with the registered routes. **No route is registered yet**; S34 brings the first. What a test can't see is a handler that passes the real reply to be stored. Each new route needs its own test for that.

## Proving tests

| Claim | Test |
|---|---|
| Only the listed programs can unlock, and none beside tenant code | `TestOnlyListedProgramsUnlock`, `TestCheckDeps` |
| A moved, changed or planted row doesn't open | `TestMovedSecretDoesNotOpen`, `TestTamperedSecretDoesNotOpen`, `TestPlantedRowIsCorrupt` |
| Tenant A reaches none of B's secrets | `TestTICK1664TenantIsolation`, `TestStoreNotFoundIsUniform`, and the paths in the isolation suite |
| Each role holds exactly its rights | `TestTICK1664GrantsAreExactlyThese` |
| A value doesn't reach logs, text or JSON | `TestValueNeverPrints`, `TestValueNeverLogs`, `TestValueDoesNotEncode` |
| A stored reply holds no secret | `TestSecretRouteWithoutSafeBodyStoresOnlyTheStatus`, `TestSecretRouteHashIsKeyed`, `TestSecretRouteWithoutPepperIsRefused` |

## Fixture that turns it red

`TestCheckDeps` gives `nava-core` the unlocking package and must be refused, `TestPrivateKeyMountsFixtures` does the same with wrong compose files, and `TestCIRekeyFails` with wider rights for `nava_rekey`.

## What it doesn't stop

- **A private file together with a copy of the database** opens that pair's secrets, also those in old backups. Rotating doesn't change that for a copy already taken, so the customers' credentials have to be changed at their providers.
- **The login `nava_rekey` can delete or swap wraps** for every tenant, and no audit entry is written. The secrets stop opening; none is revealed. The runbook restores them from a backup.

<!-- gen:accepted-risks ids=AR-TICK-1325-01,AR-TICK-1325-02,AR-TICK-1325-03,AR-TICK-1325-04,AR-TICK-1325-05,AR-TICK-1325-06,AR-TICK-1325-07,AR-TICK-1666-01,AR-TICK-1669-01 -->

## Related

- [nava-secrets](../system/nava-secrets.md), the key command.
- [Secrets and connectors](../database/secret-store.md), the tables.
- [`docs/operator/secret-keys.md`](../../../operator/secret-keys.md): rotate, recover, restore.
