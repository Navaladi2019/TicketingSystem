---
title: "Host apps (embedding clients)"
section: database
status: delivered
tables: [embedding_client_registry, embedding_client, platform_audit_log]
adrs: [ADR-007, ADR-007-A1, ADR-007-A3]
stories: [S23, S24]
sources: [docs/data/embedding-clients.md, db/migrations/20261203233700_embedding_client_tables.sql, db/migrations/20261204130000_embedding_client_registry_registration_hash.sql, db/migrations/20261204100500_embedding_client_audit_commit_check.sql, db/migrations/20261229174000_retire_integration_clients.sql, db/grants.yaml, db/global-tables.yaml, internal/platform/clientgate/clientgate.go]
tests: [TestTick810ClientGateLookupUsesTheKey, TestTick1263NavaAppCannotReadRegistrationHash, TestTICK1898RetireIntegrationClients, TestTICK1898NoRoleActivatesAnIntegrationClient]
---

Two tables hold the host apps of [S23](../stories/s23.md) (ADR-007 D2, D13): one row per host app the operator registered, and one row per tenant that switched it on. Design note: [`docs/data/embedding-clients.md`](../../../data/embedding-clients.md).

- **`embedding_client_registry`** is a platform table (`db/global-tables.yaml`): no `tenant_id`, no RLS. It holds no tenant data, so `db/grants.yaml` alone decides who reaches it. `nava_onboard` is its only writer (INSERT and SELECT, through the operator route); `nava_app` may read the four public columns `client_id, display_name, kind, state`, never `registration_hash`; since S24 `nava_groupsync` may read `client_id, kind, state`, to confirm a service account against it ([integration principals](../security/12-integration-principals.md)). `kind` is `browser` or `integration` (a customer's server, [S24](../stories/s24.md), withdrawn); `state` is `active` or `retired`. `display_name` is readable by every tenant, so the operator route refuses one that carries a tenant-derived name.
- **Integration rows can only be `retired`** ([ADR-007-A3](../adr/adr-007-a3.md)). The CHECK `embedding_client_registry_integration_retired_check` (`kind <> 'integration' OR state = 'retired'`) binds every role: an insert or update that breaks it is `23514`, also for the owner. Migration `20261229174000` adds it and retires every active integration row in the same transaction, with one `platform_audit_log` entry each (`actor_system = 'migration:adr-007-a3'`, `action = 'state_change'`). Rows retired earlier are left alone. Down drops the CHECK and leaves the rows retired. An account's tenant isn't in this table: it is in the `platform_audit_log` entry of its registration.
- **`registration_hash`** (TICK-1263) is the sha-256 of the operator's request. A second POST with the same `client_id` is a replay (201) when the hash matches and 409 `embedding_client_exists` otherwise. NULL (seed rows, rows before the column) never matches.
- **`embedding_client`** is a tenant table under ENABLE + FORCE RLS, one policy per command, `TO nava_app`, each testing `app.tenant_id`. The key `(tenant_id, client_id)` is the one index. `nava_app` selects, inserts and updates its own rows and never deletes: a tenant disables a host app with `state = 'disabled'`. `rate_limit_share` is in `(0, 1]`, default 0.50. `version` drives the PUT's `If-Match`.
- **Audit.** `embedding_client` is audited under subject type `embedding_client`, subject id = the row's `id` (one tenant has many clients). The commit check is attached: the PUT writes a `create` or `update` entry and the GET a `read` entry in the same transaction. The registry is audited in [`platform_audit_log`](audit.md#platform-audit-log), not in a tenant's chain.
- **Hot path.** The client gate reads one row per embedded request (`clientgate.LookupQuery`): a join of the two tables on `client_id`, with `tenant_id = $2` written out as well as enforced by RLS. It is one probe of `embedding_client_key` plus one of the registry's primary key (`embedding_client_registry_pkey`), both pinned by `TestTick810ClientGateLookupUsesTheKey` on the shipped query (TICK-1276).
- **No deletes anywhere.** Registry rows are never removed or renamed, retired ones included: group sync needs them to tell a program's account from a person. So the foreign key on `client_id` needs no referencing index.

## Diagram

<!-- gen:er area=embedding -->

## Tables

<!-- gen:tables area=embedding -->
