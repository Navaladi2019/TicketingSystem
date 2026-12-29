---
title: "nava-db (db-roles, migrate: one-shot)"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-db/main.go, db/grants.yaml, deploy/compose/nava-db/Dockerfile, internal/preupgrade/markers.go, internal/preupgrade/adapters.go]
adrs: [ADR-001, ADR-004, ADR-023]
packages: [cmd/nava-db, internal/preupgrade]
invariants: [I3]
tests: [TestD28NoSuperuserOrBypassRLS, TestDBRolesRolesHaveNoDangerousAttributes, TestMigratorOwnsDatabaseAndIsGrantedToNoOne]
stories: [S85]
---

One binary, `cmd/nava-db`, run as two one-shot compose services from the `nava/nava-db` image. Both exit when done; nava-core never migrates.

| | db-roles | migrate |
|---|---|---|
| Command | `nava-db roles` | `nava-db migrate` |
| Network | none (`network_mode: none`) | `internal` |
| Connects | over the Unix socket in the `pgsocket` volume | `postgres:5432` directly (PgBouncer refuses `nava_migrator`) |
| DB role | the bootstrap superuser (the only service holding its password, as a file under `/run`) | `nava_migrator`, owner of database `nava` |
| Runs after | `postgres` is healthy | `db-roles` completed |
| Listeners | none | none |

`db-roles` converges every role in `db/grants.yaml` (no `SUPERUSER`, `CREATEDB`, `CREATEROLE` or `BYPASSRLS`, no memberships), the databases and their owners, and PgBouncer's lookup function. `migrate` applies the migrations under goose's session lock, then the generated audit-log policies and grants (`db/audited-tables.yaml`), then the grant manifest, then the catalogue gate.

`nava-db precheck` is a third, read-only command an operator runs by hand before an upgrade, as the bootstrap superuser (row-level security hides other tenants from every other role). It is not part of `migrate`. Run it from the new release. It makes two checks, reports both, and exits 1 if either finds anything:

| It lists | What to do |
|---|---|
| Each stored entity-type version that uses `x-nava-filterable` or `x-nava-searchable` where `metadata.Compile` now refuses it (TICK-893) | Review each one before upgrading |
| Each tenant whose stored [connector](connectors.md) version the new release lacks, also when the connector is off ([S85](../stories/s85.md), TICK-1667) | Move the tenant to a version that the new release has, before upgrading. Otherwise its connector answers only errors |

Introduced by PLAN-001 T03.

## Boundary it enforces

**I3, least-privilege roles, from one manifest.** Every grant comes from `db/grants.yaml`. `TestD28NoSuperuserOrBypassRLS` and `TestDBRolesRolesHaveNoDangerousAttributes` prove no runtime role gains a dangerous attribute; `TestMigratorOwnsDatabaseAndIsGrantedToNoOne` proves the owner role is never shared.

[Back to the system map](index.md)
