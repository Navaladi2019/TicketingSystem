# Embedding clients: host-app registry and tenant opt-in

S23 P8-05 (TICK-810). ADR-007 D2 and D13, PLAN-008 contract C4. This page also answers RFC-017 Q2.
Migrations: `20261203233500` (audit subject), `20261203233600` (validate),
`20261203233700` (tables), `20261204130000` (`registration_hash`, TICK-1263).

```mermaid
erDiagram
    tenants ||--o{ embedding_client : "opts in"
    principals ||--o{ embedding_client : "created_by (tenant_id, created_by)"
    embedding_client_registry ||--o{ embedding_client : "client_id (NO ACTION)"
    embedding_client_registry {
        text client_id PK "Keycloak client id = token azp"
        text display_name
        text kind "browser | integration"
        text state "active | retired"
        timestamptz created_at
        text created_by "operator subject"
        text registration_hash "nullable, 64 lowercase hex; operator only"
    }
    embedding_client {
        uuid tenant_id PK "RLS, embedding_client_key"
        text client_id PK "FK registry"
        uuid id "audit subject_id, not indexed"
        text_array allowed_origins "default {}"
        text state "enabled | disabled"
        numeric rate_limit_share "(0,1], default 0.50"
        bigint version "default 1"
        uuid created_by
        timestamptz created_at
        timestamptz updated_at
    }
```

## Who may do what

| Table | Role | Privileges | Guard |
| --- | --- | --- | --- |
| `embedding_client_registry` | `nava_onboard` | SELECT, INSERT (6 columns, `registration_hash` included) | grant only (platform table, no RLS) |
| `embedding_client_registry` | `nava_app` | SELECT `client_id, display_name, kind, state` (never `registration_hash`) | grant only |
| `embedding_client` | `nava_app` | SELECT; INSERT (6 columns); UPDATE `allowed_origins, state, rate_limit_share, version, updated_at` | FORCE RLS, one policy per command on `app.tenant_id` |
| either | any other role | nothing | grant |

No role may DELETE from either table. A tenant disables a client with `state = 'disabled'`. Registry rows are never removed or renamed.

## RFC-017 Q2: operator write path

**Decision: the existing operator pattern. Nothing is added to the A.3 allow-list.** The operator route `POST /api/v1/operator/embedding-clients` (TICK-814) runs on nava-onboard behind the operator token, the same way the tenant-limits route does (AR-TICK-916-01). It writes through the `nava_onboard` pool.

The registry holds no tenant data, so it is listed in `db/global-tables.yaml`. It has no `tenant_id`, no RLS and no policy. `db/grants.yaml` alone decides who reaches it, and the catalogue gate (CI-4) pins that file to the catalogue. An allow-listed policy would only matter on a table under RLS.

## Operator replay: `registration_hash` (TICK-1263)

The operator POST decides "is this request my replay" from the registry row, not from the Keycloak client (TICK-814 review R2). Its INSERT writes `registration_hash`, the lowercase hex sha-256 of the request. On `23505` (`embedding_client_registry_pkey`) the same request reads `SELECT registration_hash ... WHERE client_id = $1`: equal is a replay (201), different is 409 `embedding_client_exists`. Rows registered before the column, and seed rows, hold NULL, which never matches, so a replay of them answers 409.

The CHECK `embedding_client_registry_registration_hash_check` admits NULL or exactly 64 characters of `[0-9a-f]`. There is no index: the column is read by primary key only. Tenants cannot read it (`nava_app` keeps its four public columns; `TestTick1263NavaAppCannotReadRegistrationHash` and an isolation path pin that).

## Audit

`embedding_client` is audited under the new subject type `embedding_client`. The `subject_id` is the row's `id`, and the versions are the row's `version`. A tenant has many clients, so using the tenant id as the subject (as `tenant_limits` does) would merge their version chains.

The commit check is attached (`attached: true`, `embedding_client_audit_commit_check`, migration `20261204100200`): TICK-815's PUT route writes its config entry (`create` or `update`) in the write transaction, and its GET writes a `read` entry. The registry is a platform table, so it is outside `db/audited-tables.yaml`. The operator POST (TICK-814) owns its audit record.

## Indexes and the hot path

The client gate runs this read on every embedded request:
`SELECT state, allowed_origins, rate_limit_share FROM embedding_client WHERE client_id = $1`.
RLS adds `tenant_id = app.tenant_id`, so the read is one probe of
`embedding_client_key (tenant_id, client_id)`. `TestTick810ClientGateLookupUsesTheKey` pins that plan.

There is no other index. The FK on `client_id` needs no referencing index, because registry rows are never deleted and no role can update `client_id` on either table. Each insert or update of `embedding_client` maintains one btree. Its p95 at scale is measured in ADR-007 spike S4, not here.
