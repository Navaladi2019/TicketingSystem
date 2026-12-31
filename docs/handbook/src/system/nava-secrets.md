---
title: "nava-secrets"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-secrets/main.go, cmd/nava-secrets/rotate.go, cmd/nava-secrets/status.go, cmd/nava-secrets/keygen.go, deploy/compose/nava-secrets/Dockerfile, docs/operator/secret-keys.md, docs/data/secret-store.md]
adrs: [ADR-023]
stories: [S85]
tables: [tenant_secret, tenant_secret_key]
packages: [cmd/nava-secrets]
invariants: [I3, I7]
tests: [TestKeygenNeedsTwoHolders, TestKeygenNeverOverwrites, TestRunStoppedAnywhereAndRepeated, TestRotationUnderUse, TestTransactionOrderAndLimits, TestT29DeadSession, TestStatus, TestRefusesWrongRoleAndNewerDatabase]
---

The operators' command that makes and changes the master keys of the [secret store](../security/15-stored-secrets.md). It isn't a service: it runs only when an operator starts it, and then exits.

| | |
|---|---|
| Compose | profile `secrets`, image `nava/nava-secrets`. No key file is mounted by itself; the operator mounts the ones a step needs |
| Network | `internal` |
| Listeners | none |
| DB role | `nava_rekey` through PgBouncer, with a pool of 2 |
| Introduced by | S85 (TICK-1665, TICK-1668) |

**How to use it:** follow [`docs/operator/secret-keys.md`](../../../operator/secret-keys.md). The S85 kit runs that page's commands as they are written.

## Commands

A **wrap** is a secret's own key, locked with a master key.

| Command | What it does |
|---|---|
| `keygen` | Writes a new key pair to two new files, and never overwrites one. Outside development it needs two different `--holder` names |
| `rekey` | Adds a wrap under the new key to every secret of the pair. The only command that needs a private file (`NAVA_SECRETS_PRIVATE_FILE`) |
| `drop` | Deletes a secret's wrap under the old key, only if the same version has one under the new key |
| `status` | Counts the wraps per key and reports what isn't as `--expect` says. It opens nothing |

`rekey`, `drop` and `status` connect with `NAVA_SECRETS_DATABASE_URL`.

| Exit code | Meaning |
|---|---|
| 0 | Done |
| 1 | Error, for example no database, or a kind of secret this version doesn't know |
| 2 | Refused input, nothing changed |
| 3 | Finished, but some secrets were skipped. The log gives a reason for each |
| 4 | `status` has a finding |

## Beside customers' requests

- **One secret per transaction,** one transaction at a time. A customer who changes the same secret waits about 200 ms at most, or about 5 s if the command freezes (`TestT29DeadSession`).
- **A secret that a customer is changing** is skipped and tried again, three times at most.
- **Stop it at any point and run it again:** the end state is the same (`TestRunStoppedAnywhereAndRepeated`).

## Boundary it enforces

**I3.** `nava_rekey` reaches the wraps of every tenant, but never an encrypted value: it has no right to read that column, and the catalogue check CI-K3 fails if it ever gets one ([Database](../security/04-database.md)). With a stolen password for this role, someone can delete or swap wraps, which stops secrets from opening. The runbook says how to restore them.

[Back to the system map](index.md)
