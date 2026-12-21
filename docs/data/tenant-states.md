# Tenant states, suspension and the tenant list (TICK-1489)

Scope: ADR-016 D1 and D3. Migration `20261220020000_tenant_suspension.sql`,
grants in `db/grants.yaml`, gate in `internal/db/catalog/tenantstate.go`.
PostgreSQL 16.10. This page covers the database only. Nothing changes
a state to `suspended` yet; `nava-worker` already reads it before each workflow
step (`docs/architecture/workflow-interpreter.md`, "Suspended tenants").

```mermaid
erDiagram
    tenants ||--o{ tenant_email_domain : "claims"
    tenants {
        uuid id PK
        text state "provisioning, active or suspended"
        bigint state_version "1 at creation, +1 per state change, the ETag"
        text display_name
        timestamptz created_at
        boolean access_two_person "default true"
    }
    tenant_email_domain {
        text domain PK
        uuid tenant_id FK
    }
```

## Legal state changes

```mermaid
stateDiagram-v2
    [*] --> provisioning
    provisioning --> active: tenants_activate
    active --> suspended: tenants_suspend
    suspended --> active: tenants_reactivate
```

The trigger `tenants_state_transition` (BEFORE UPDATE OF `state`,
`state_version`) allows these three and sets `state_version` to the old value
plus 1, whatever the statement sent. Everything else raises `42501` for every
role, superusers included: a same-state update, a direct write of
`state_version`, and any way back to `provisioning`. A test that needs a
provisioning tenant must create one.

Policies alone cannot hold this. Permissive policies combine with OR, so
`tenants_activate`'s `USING` with `tenants_suspend`'s `WITH CHECK` would let
`provisioning` become `suspended`.

The same OR would let `nava_onboard` set `access_two_person` on a suspended
tenant. The trigger `tenants_access_two_person_suspended_guard` refuses that
with `42501`; the operator override is for active tenants.

`tenants_onboard_state_guard` (TICK-1422) is gone. It skipped any write of an
active tenant's `state` by `nava_onboard`, so a suspend would have changed 0
rows and reported no error. The refusal is now an error.

## Who can do what

| Role | Reads | Writes |
| --- | --- | --- |
| `nava_tenant_list` | every tenant: `id`, `state`, `state_version`, `display_name`, `created_at`; every `tenant_email_domain`: `tenant_id`, `domain` | nothing |
| `nava_onboard` | gains `tenants.state_version` and `tenant_email_domain.domain`, own tenant only | `state`, own tenant only, with a platform audit entry at COMMIT |
| `nava_worker` | gains `tenants.state`, own tenant only | unchanged: nothing on `tenants` |
| `nava_app` | unchanged | unchanged: no UPDATE of `state` |

`nava_tenant_list` reads across tenants through `tenants_list` and
`email_domain_list`, both `FOR SELECT … USING (true)` and both on the
ADR-001 A.3 allow-list (signed off in ADR-016 D1). It is a member of no role.
PgBouncer caps it at 2 server connections. The accepted risk is
AR-TICK-1479-01.

The catalogue gate fails when either trigger is missing, disabled or changed,
or when one of the four policies differs from its pin.

## Migration cost

| Measure | Value |
| --- | --- |
| Rows | 10,000 tenants, 10,000 email domains |
| Whole migration, three runs | 12.5, 12.9 and 17.6 ms |
| Table rewritten | no (`pg_relation_filenode` unchanged) |

Conditions: `postgres:16.10` container with `fsync=off` on a Docker host with
16 CPUs and 24 GiB, other tests running. With `fsync=on`, add the time to flush one commit.
`tenants` is locked `ACCESS EXCLUSIVE` for that time, for every tenant: the
new CHECK scans the table once, and the column's constant default needs no
rewrite. `lock_timeout` is 5 s, so a blocked migration gives up and is retried
rather than queueing every reader behind it.

It is roll forward only; Down raises an error.

## Indexes

None added. `tenants_suspend` and `tenants_reactivate` are used with
`id = $1`, the primary key. The list's query, its paging and its plan belong
to P16-03, which writes them.
