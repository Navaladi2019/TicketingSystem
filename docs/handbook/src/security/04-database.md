---
title: "4. Database: RLS, owner and roles"
section: security
status: delivered
sources: [docs/security/isolation-suite.md, docs/adr/ADR-001-platform-blueprint.md, db/grants.yaml, db/global-tables.yaml, internal/tenancy/isolation/registry.go, docs/security/accepted-risks.md]
evidence: [docs/acceptance/s9-evidence/isolation-report-ci2-ci8.md]
adrs: [ADR-001, ADR-001-E3, ADR-012, ADR-017, ADR-019, ADR-021, ADR-017-E2, ADR-017-E3, ADR-023, ADR-024, ADR-012-E6, ADR-024-E1]
invariants: [I1, I3]
stories: [S2, S36, S68, S77, S70, S71, S85, S90, S80, S89, S37, S39]
tables: [records, outbox, workflow_ref, tenants, tenant_identity_binding, workflow_drafts, record_write_keys, entity_action_versions, workflow_walk_log, agent_run, agent_run_key, ai_suggestion]
packages: [internal/tenancy/isolation, internal/db/catalog, internal/db/dbtest]
tests: [TestCI2EveryRoleEveryTenantTable, TestFixturesMakeTheSuiteFail, TestRegisteredPaths, TestCI9FixturesMakePathsFail, TestExemptionsAreAllowListed, TestT11TenantTablesFailClosed, TestT09EveryTableForcesRLS, TestT09PolicyAllowListCatchesLeaks, TestTICK759PolicyGateCatchesPermissiveFlip, TestT09ForeignKeyIncludesTenant, TestT09TenantRowsInvisible, TestD28NoSuperuserOrBypassRLS, TestMigratorOwnsDatabaseAndIsGrantedToNoOne, TestAppCannotRunDDL, TestT10GateEmptySecurityDefinerExceptions, TestT10GatePassesSecurityInvokerView, TestP302ForeignKeysRejectCrossTenant, TestPortalPoliciesAllowListed, TestTICK1534AddressLookup, TestTICK1534PortalReach, TestTICK1534Purge, TestTICK1639AuditAtCommit, TestT09RelayAndPurgeScope, TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes, TestTICK1589StopBetweenTheMigrationsFailsTheCheck, TestCI13_PurgeKeepsASignalUntilItIsTaken, TestRekeyPoliciesAllowListed, TestCIRekeyFails, TestTICK1664GatePinsRekey, TestTICK1882DraftsTenantIsolation, TestTICK1882Rights, TestNoWriteRowsAreTheirTenantsOwn, TestTICK1644TenantIsolation, TestTICK1644CrossTenantForeignKeys, TestTICK1957AppStopsOnlyOpenRuns, TestTICK1957OneAppUpdatePolicy, TestTICK1957PolicyIsPinned, TestTICK1348TenantIsolation, TestTICK1348Rights, TestTICK1348PoliciesArePinned, TestTICK1348AppOnlyStopsOpenRuns, TestTICK1348OneAppUpdatePolicy, TestTICK1348KeyOnlyForAnOpenRun, TestTICK1348SuggestionStartsOpen, TestTICK1348PurgeOnlyEndedRunsPastRetention, TestTICK1348PurgeRoleLimits]
---

## Boundary

PostgreSQL is the floor under every caller: a handler, a worker activity, the
relay, purge, onboarding or a hand-written query. Whatever the Go code above
forgets, a role connected with tenant A's setting, or with no setting, reaches
**0 rows** of tenant B, or an error. No runtime role can switch the floor off.

## Enforcement point

ADR-001 invariants I1 (tenant wall in the database) and I3 (least-privilege
roles):

- Every tenant table has `tenant_id`, `ENABLE` **and** `FORCE ROW LEVEL
  SECURITY`, and a policy on
  `NULLIF(current_setting('app.tenant_id', true), '')::uuid`. `FORCE` makes the
  policies apply to the table owner as well.
- **Owner vs app.** `nava_migrator` owns the schema and is granted to no one;
  runtime roles (`nava_app`, `nava_worker`, `nava_relay`, `nava_purge`,
  `nava_onboard`, `nava_tenant_list`, `nava_groupsync`, `nava_portal`, `nava_rekey`, `nava_erasure`, `nava_audit_reader` and
  the others) own nothing, cannot run DDL, and none has `SUPERUSER` or
  `BYPASSRLS`.
- **Per-service roles.** `db/grants.yaml` lists each role's table and column
  grants; `migrate` grants exactly those and revokes anything else.
- A policy that does not test `app.tenant_id` must be on the ADR-001 Annex A.3
  allow-list (`catalog.AllowList()`, `internal/db/catalog/policy.go`), and has
  a fixed `FOR`, `TO` and predicate. It has 41 policies; these are the
  only places a role can reach rows across tenants:
  - `outbox_relay_select`: `SELECT` by `nava_relay`, `USING (true)`.
  - `outbox_relay_update`: `UPDATE` by `nava_relay`, `USING` pending rows
    (`dispatched_at IS NULL AND dead_at IS NULL`), `WITH CHECK (true)`.
  - `binding_lookup`: `SELECT` by `nava_app`, `nava_groupsync` and `nava_worker`
    (`catalog.BindingLookupRoles`), `USING (true)`.
  - `binding_onboard`: `INSERT` by `nava_onboard`, `WITH CHECK` the tenant is
    `provisioning`.
  - `idempotency_purge` and `idempotency_purge_select`: `DELETE` and `SELECT`
    by `nava_purge`, `USING` the key is expired (`expires_at < now()`).
  - `outbox_purge` and `outbox_purge_select`: `DELETE` and `SELECT` by
    `nava_purge`, `USING` dispatched more than 7 days ago or dead more than
    30 days ago. Since [S36](../stories/s36.md) (PR #1540) a
    dispatched signal to an interpreter run must also have been taken by its
    run, or the run must be closed. A signal whose run is not found is kept.
    Proof: `TestCI13_PurgeKeepsASignalUntilItIsTaken`.
  - `workflow_ref_purge`: `DELETE` by `nava_purge`, `USING` closed more than 30
    days ago.
  - `workflow_ref_purge_select`: `SELECT` by `nava_purge`. Since S36
    `USING (true)`, because the outbox policies above look up the run, open or
    not. Column grants limit it to `tenant_id`, `outbox_id`, `closed_at` and
    `signal_taken_seq`. So `workflow_ref_purge` alone keeps purge from deleting
    an open run (AR-TICK-1589-02). Proof: `TestT09RelayAndPurgeScope`,
    `TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes`.
  - `workflow_ref_update_app` ([S89](../stories/s89.md), PR #1599) stays inside
    the tenant but is narrower than its predicate: `nava_app` reaches only open
    runs, and may leave one open or close it now as `stopped`. Proof:
    `TestTICK1957AppStopsOnlyOpenRuns`, `TestTICK1957PolicyIsPinned`. A second
    update policy would widen it; `TestTICK1957OneAppUpdatePolicy` fails then.
  - `audit_chain_head_purge_select`: `SELECT` by `nava_purge`, `USING` the R17
    predicate (shared with the `chain:reseed` gate).
  - `date_sweep_head_purge_select` ([S77](../stories/s77.md), ADR-019 D11):
    `SELECT` by `nava_purge` of `tenant_id` and `next_at` only, `USING` the
    chain is dead (`next_at < now() - interval '10 minutes'`,
    `datesweep.DeadPredicate`, shared with the date-sweep restart route). It
    feeds the `DateSweepChainDead` alert. Proof:
    `TestP1902PurgePolicyIsDeadPredicate`, `TestP1902Grants`.
  - `record_counters_purge` and `record_counters_purge_select`: `DELETE` and
    `SELECT` by `nava_purge`, `USING` a period counter more than 2 days past
    its `period_end` (ADR-005 §4.3; never an open, in-grace or NULL row).
  - `platform_audit_log_onboard_select`: `SELECT` by `nava_onboard`,
    `USING (true)`. The platform audit sink has no tenant column
    (ADR-004-A3, TICK-1266), so there is no tenant to test.
  - `platform_audit_log_onboard_insert`: `INSERT` by `nava_onboard`,
    `WITH CHECK (true)`, on the same tenantless table.
  - `tenants_list` and `email_domain_list` ([S63](../stories/s63.md),
    ADR-016 D1): `SELECT` by `nava_tenant_list`, `USING (true)`, for the
    operator's list of tenants. Column grants limit the role to each tenant's
    id, name, state, version, creation date and email domains. Only
    `nava-onboard` holds its password, and it reads in read-only transactions
    (AR-TICK-1479-01). Proof: `TestTick1489CI1ListRoleReadsItsColumnsOnly`,
    `TestTenantListPoliciesAllowListed`.

  - `portal_address_lookup` ([S70](../stories/s70.md), ADR-017 D7): `SELECT` by
    `nava_portal`, `USING (retired_at IS NULL)`. It gives the host and tenant id
    of every live support address, because the tenant is not known yet when a
    visitor arrives. Proof: `TestTICK1534AddressLookup`,
    `TestPortalPoliciesAllowListed`.
  - `external_challenge_purge`, `external_bot_proof_purge`,
    `external_session_purge` and, since [S71](../stories/s71.md),
    `external_login_state_purge`, each with its `_select` pair (ADR-017-E2
    E2-1): `DELETE` and `SELECT` by `nava_purge`, `USING` created more than 24
    hours ago for challenges and `expires_at < now()` for the others. Proof:
    `TestTICK1534Purge`.

  - `tenant_secret_rekey_select`, and `tenant_secret_key_rekey_select`,
    `_insert` and `_delete` ([S85](../stories/s85.md), ADR-023 D14): by
    `nava_rekey`, `USING (true)` or `WITH CHECK (true)`, so that an operator can
    change a master key for every tenant. The role never reaches an encrypted
    value: the check CI-K3 (`internal/db/catalog/rekey.go`) allows it exactly
    four columns of `tenant_secret` and no fifth policy. Proof:
    `TestRekeyPoliciesAllowListed`, `TestCIRekeyFails`,
    `TestTICK1664GatePinsRekey`. Who can write, read and rotate a secret is on
    [Stored secrets](15-stored-secrets.md#who-holds-which-key).

  - Twelve for `nava_purge` on the [AI tables](#ai-tables-s37)
    ([S37](../stories/s37.md), ADR-012-E6 E6-5). `agent_run_purge_select` shows
    it the ended runs whose tenant's retention is over; ten more, on
    `agent_payload`, `agent_run_key`, `agent_turn`, `agent_action` and
    `ai_suggestion`, ask for such a run; `tenant_ai_settings_purge_select`
    (`USING (true)`) shows each tenant's retention days. Proof:
    `TestTICK1348PurgeOnlyEndedRunsPastRetention`, `TestTICK1348PurgeRoleLimits`.

  So `nava_purge` reaches every tenant, but deletes only expired rows.
  The policy gate expects the S36 policies as soon as the column
  `signal_taken_seq` exists, so a database that stopped between the two S36
  migrations fails it on purpose; the next run finishes the job
  (`TestTICK1589StopBetweenTheMigrationsFailsTheCheck`).
  `PinnedTenantPolicies()` adds a state test to the tenant predicate for the
  onboarding and group-sync policies (for example the tenant is `provisioning`,
  or its group is tombstoned). For group sync on `principals` it adds
  `kind IN ('user', 'integration')`, which hides outside users
  ([S68](../stories/s68.md)) and [installed apps](../database/identity.md#installed-apps-and-their-keys).
  The reverse holds for `nava_portal`, which reaches only `kind = 'external'`
  (S70, `TestTICK1534PortalReach`), and for `nava_app`'s updates, which reach
  only `external` and, since TICK-1684, `app`. Neither ever reaches staff.
  `nava_onboard` may write and read audit entries of a live tenant only for
  limits and for company connections (`audit_log_connection_onboard_insert` and
  `_select`, S71, `TestTICK1639AuditAtCommit`).
  A cancel of a failed setup (S75) may delete only its own
  tenant's binding and domains, and only once that tenant is `abandoned`
  ([Tenancy](../database/tenancy.md#a-cancelled-setup-s75)).
  The policy gate also checks each policy's mode. Every platform policy must
  be PERMISSIVE unless it is listed in `catalog.RestrictivePolicies()` (one
  since S37, `agent_run_key_open_run`; CTO sign-off to change). A RESTRICTIVE policy that turns PERMISSIVE
  would widen access, because PERMISSIVE policies combine with OR; a listed
  RESTRICTIVE policy that is dropped is reported missing.
- **Workflow drafts ([S90](../stories/s90.md)).** `workflow_drafts` has the plain tenant
  predicate for `nava_app` and no rights for any other role, so S90 adds no
  policy that crosses tenants (`TestTICK1882DraftsTenantIsolation`,
  `TestTICK1882Rights`). A `no_write` row in `record_write_keys` is as private
  as every other row there (`TestNoWriteRowsAreTheirTenantsOwn`).
- Unique keys and foreign keys include `tenant_id`, so a row of tenant A can
  never reference a row of tenant B.
- `pgbouncer.get_auth(text)` is the one `SECURITY DEFINER` exception: the
  infrastructure function in `db/grants.yaml`, granted only to
  `pgbouncer_auth`, which returns no row for a superuser, `BYPASSRLS` or
  `REPLICATION` role. `main` has no views. The proof is CI-1
  (`ci1SecurityDefiner`), which fails on any other `SECURITY DEFINER` function.

The policy text of every table is on [Row-level security](../database/rls.md),
and every role's grants are on [Roles and grants](../database/roles-and-grants.md).

```mermaid
sequenceDiagram
    participant R as Any runtime role (tenant A set, or none)
    participant P as PostgreSQL
    R->>P: SELECT / UPDATE / DELETE on a tenant table
    P->>P: FORCE RLS: tenant_id = app.tenant_id (owner included)
    P-->>R: tenant A's rows only, or 0 rows with no tenant
    R->>P: INSERT a row with tenant_id = B
    P-->>R: WITH CHECK violation
    R->>P: ALTER TABLE ... DISABLE ROW LEVEL SECURITY
    P-->>R: 42501 (not the owner)
```

### Field-index tables (S21)

On the `TICK-739/filterable-fields` branch, not yet on `main`, the five
field-index tables (`record_index_fields` and the four `rfv_*` side tables)
follow the same rules: `ENABLE` and `FORCE` RLS, one policy per command and
role using the canonical tenant predicate, no UPDATE grant on any side table,
and column-level UPDATE on the registry only for `state`, `progress`,
`requested_version` and `updated_at` for `nava_app`, and only `state`,
`progress` and `updated_at` for `nava_worker` (ADR-006 D14). The records trigger that
writes them is `SECURITY INVOKER`, so it runs under the writer's RLS. The FKs
to `records` and the registry are what stop a tenant A row from naming tenant
B's field id: RLS `WITH CHECK` sees only `tenant_id`. `TestP701Grants` pins the
grants; S21 attack rows 3, 3b and 4 attack them. See [Field
index](../database/field-index.md) and the [S21 attack
paths](../stories/s21.md#attack-paths).

### Action documents (S80)

`entity_action_versions` follows the same rules: forced RLS and the plain tenant predicate for both its policies, with nothing added to the allow-list (`TestTICK1644TenantIsolation`). Its foreign keys include the tenant, and so does a workflow's pin to a document (`TestTICK1644CrossTenantForeignKeys`). No role can change or delete a published version.

### AI tables (S37)

The nine [AI tables](../database/ai.md) (PR #1634) follow the same rules: forced RLS, and the tenant in every key and foreign key (`TestTICK1348TenantIsolation`). On top of that, inside one tenant:

| Role | Can't | Proof |
|---|---|---|
| `nava_app` | read a run's key or `agent_payload`, a suggestion's content, or an action's `target` and `idempotency_key` (since [S39](../stories/s39.md) it reads turns and the rest of an action); start a run; end one except by stopping it now | `TestTICK1348Rights`, `TestTICK1348AppOnlyStopsOpenRuns` |
| `nava_worker` | write a person's decision; store a key for a run that has ended | `TestTICK1348SuggestionStartsOpen`, `TestTICK1348KeyOnlyForAnOpenRun` |
| `nava_purge` | read a text or a key; touch an open run | `TestTICK1348PurgeRoleLimits` |

Only `nava_worker` reads a run's key. The policy that refuses a key for an ended run is our only RESTRICTIVE one: it narrows the insert policy instead of adding to it. All these policies are pinned (`TestTICK1348PoliciesArePinned`), and a second update policy for `nava_app` fails `TestTICK1348OneAppUpdatePolicy`.

## Proving tests

| Claim | Test |
|---|---|
| Every role, every tenant table, every granted statement, in the no-tenant, empty-tenant and after-`SET LOCAL` states, directly and through PgBouncer, reaches 0 rows of B; with tenant A set, only A's rows | `TestCI2EveryRoleEveryTenantTable` (the owner included) |
| Tenant tables are found fail-closed (every platform table not in `db/global-tables.yaml`), and each needs seed rows for both tenants | `TestT11TenantTablesFailClosed` |
| Every table forces RLS; the policy allow-list catches a leaking policy; a PERMISSIVE/RESTRICTIVE flip is drift | `TestT09EveryTableForcesRLS`, `TestT09PolicyAllowListCatchesLeaks`, `TestTICK759PolicyGateCatchesPermissiveFlip`, `TestExemptionsAreAllowListed` |
| Foreign keys include the tenant | `TestT09ForeignKeyIncludesTenant`, `TestP302ForeignKeysRejectCrossTenant` |
| No superuser or `BYPASSRLS` role; the migrator is granted to no one; the app cannot run DDL | `TestD28NoSuperuserOrBypassRLS`, `TestMigratorOwnsDatabaseAndIsGrantedToNoOne`, `TestAppCannotRunDDL` |
| One `SECURITY DEFINER` exception (`pgbouncer.get_auth`); no views on `main` | `TestT10GateEmptySecurityDefinerExceptions`, `TestT10GatePassesSecurityInvokerView` |
| System roles (relay, purge, onboard, backup) reach only what their row of ADR-001 allows (CI-9) | DB paths in `TestRegisteredPaths` |

## Fixture that turns it red

`TestFixturesMakeTheSuiteFail` applies each fixture and requires a PASS line
to turn FAIL: `NO FORCE` on `records` (caught on the owner line), RLS disabled
on `outbox`, a fail-open policy, and a session-wide `SET` through PgBouncer.
`TestCI9FixturesMakePathsFail` widens one system role's grant or policy at a
time (a `records` column granted to the relay, a data column granted to purge,
a purge policy that stops testing expiry, an onboarding policy without its
state test) and requires its path to fail.

## Accepted risks

AR-001 and AR-002 are the two High and Medium residuals of ADR-001 that touch
this layer: a stolen `nava-worker` certificate can set any `app.tenant_id`, so
RLS cannot stop it, and Temporal histories in the shared cluster are not
encrypted. AR-S31-02 and AR-S31-03 are about the S31 upgrade
([Migration history](../database/migrations.md#upgrading-to-s31)).

<!-- gen:accepted-risks ids=AR-001,AR-002,AR-003,AR-029,AR-031,AR-032,AR-041,AR-S31-02,AR-S31-03,AR-TICK-1479-01,AR-TICK-1589-01,AR-TICK-1589-02,AR-TICK-1957-01,AR-TICK-1348-01,AR-TICK-1348-02,AR-TICK-1348-03 -->

## Related

- [Transaction](03-transaction.md), where the setting is applied.
- [Temporal](05-temporal.md), the other side of AR-001 and AR-002.
- [Row-level security](../database/rls.md), [Roles and grants](../database/roles-and-grants.md).
