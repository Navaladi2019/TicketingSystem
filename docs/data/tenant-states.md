# Tenant states, suspension, cancelling and the tenant list (TICK-1489, TICK-1522)

Scope: ADR-016 D1 and D3. Migration `20261220020000_tenant_suspension.sql`,
grants in `db/grants.yaml`, gate in `internal/db/catalog/tenantstate.go`.
PostgreSQL 16.10. This page covers the database only. Nothing changes
a state to `suspended` yet; `nava-worker` already reads it before each workflow
step (`docs/architecture/workflow-interpreter.md`, "Suspended tenants").

TICK-1522 (ADR-018 D1, D9, migration `20261222020000_tenant_abandon.sql`)
adds the final state `abandoned`: a customer setup that failed halfway and was
cancelled. See "Cancelling a setup" below.

```mermaid
erDiagram
    tenants ||--o{ tenant_email_domain : "claims"
    tenants ||--o{ tenant_identity_binding : "is bound to"
    tenants {
        uuid id PK
        text state "provisioning, active, suspended or abandoned"
        bigint state_version "1 at creation, +1 per state change, the ETag"
        text display_name
        timestamptz created_at
        boolean access_two_person "default true"
    }
    tenant_email_domain {
        text domain PK
        uuid tenant_id FK
    }
    tenant_identity_binding {
        uuid tenant_id PK
        text issuer PK
        text org_id PK
        text_array idp_aliases
    }
```

## Legal state changes

```mermaid
stateDiagram-v2
    [*] --> provisioning
    provisioning --> active: tenants_activate
    active --> suspended: tenants_suspend
    suspended --> active: tenants_reactivate
    provisioning --> abandoned: tenants_abandon
    abandoned --> [*]
```

The trigger `tenants_state_transition` (BEFORE UPDATE OF `state`,
`state_version`) allows these four and sets `state_version` to the old value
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

## Cancelling a setup (TICK-1522)

`abandoned` is final: nothing leaves it, and the row is kept so that an old
request, or one still running, cannot revive the setup (ADR-018 D1).

`internal/onboard` (`Abandoner`, TICK-1525) cancels in this order, under the
tenant's setup lock: the state and the binding in one transaction, then
Keycloak, then the domains in a second transaction. A cancelled tenant that
still has `tenant_email_domain` rows is one whose clean-up has not finished;
the tenant list shows that as `cleanup_pending`. Each transaction writes its
own platform audit entry; the second one's `freed_email_domains` names what it
freed.

The same OR as above would let `tenants_suspend`'s `USING` (`active`) with
`tenants_abandon`'s `WITH CHECK` (`abandoned`) cancel a live tenant. Only the
transition function refuses that, so the catalogue gate pins **its text**
(`catalog.StateTransitionSource`), not only that the trigger is enabled
(ADR-018 D9).

| Policy | On | `nava_onboard`, own tenant (`app.tenant_id`) |
| --- | --- | --- |
| `tenants_abandon` | `tenants`, UPDATE | USING `state = 'provisioning'`, CHECK `state = 'abandoned'` |
| `email_domain_release` | `tenant_email_domain`, DELETE | the tenant is `abandoned` (was `provisioning`) |
| `binding_release` | `tenant_identity_binding`, DELETE | the tenant is `abandoned` |
| `binding_onboard_select` | `tenant_identity_binding`, SELECT | own tenant; `tenant_id` is the only granted column |

`tenant_identity_binding_platform_audit_commit_check` fires on DELETE as well
as INSERT, so a binding's delete commits only with a `platform_audit_log`
entry for that tenant in the same transaction (`23514` otherwise), for every
role, superusers included (amends ADR-004-A3 A3-11).

The gate also pins the function's `prosecdef` (`false`, SECURITY INVOKER)
and `proconfig` (`search_path=pg_catalog, public`), so neither a definer's
rights nor a changed search path alters what the pinned text does.

Before the migration has run (`tenants_state_check` exists and does not admit
`abandoned`), the gate expects the three new policies absent and
`email_domain_release` in its provisioning form, and does not pin the
function. It fails closed: a dropped `tenants_state_check` keeps every pin on.

Cost: the same shape as TICK-1489's migration, minus the column: one scan of
`tenants` by the new CHECK under `ACCESS EXCLUSIVE`, catalogue-only changes on
`tenant_email_domain` and `tenant_identity_binding`, no rewrite. Not timed
separately; `lock_timeout` is 5 s. No index added: the cancel's statements use
`id = $1` or `tenant_id = $1` once per cancelled tenant, as
`email_domain_release` always did (`docs/data/identity.md`).

## Who can do what

| Role | Reads | Writes |
| --- | --- | --- |
| `nava_tenant_list` | every tenant: `id`, `state`, `state_version`, `display_name`, `created_at`; every `tenant_email_domain`: `tenant_id`, `domain` | nothing |
| `nava_onboard` | gains `tenants.state_version` and `tenant_email_domain.domain`, own tenant only; since TICK-1522 `tenant_identity_binding.tenant_id`, own tenant only | `state`, own tenant only, with a platform audit entry at COMMIT; since TICK-1522 DELETE of its own abandoned tenant's domains and binding |
| `nava_worker` | gains `tenants.state`, own tenant only | unchanged: nothing on `tenants` |
| `nava_app` | unchanged | unchanged: no UPDATE of `state` |

`nava_tenant_list` reads across tenants through `tenants_list` and
`email_domain_list`, both `FOR SELECT … USING (true)` and both on the
ADR-001 A.3 allow-list (signed off in ADR-016 D1). It is a member of no role.
PgBouncer caps it at 2 server connections. The accepted risk is
AR-TICK-1479-01.

The catalogue gate fails when either trigger is missing, disabled or changed,
when one of the pinned policies differs from its pin, or, since TICK-1522,
when the transition function's text differs from `StateTransitionSource`.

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
