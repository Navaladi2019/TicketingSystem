---
title: "Tenancy"
section: database
status: delivered
tables: [tenants, tenant_limits, tenant_theme]
stories: [S22, S46, S50, S53, S63, S77, S67, S75]
operations: [getTenantTheme, putTenantTheme, setTenantLimits, getTenantDisplayName, putTenantDisplayName, putTenantTimeZone, getTenantAccessTwoPerson, putTenantAccessTwoPerson, listTenants, getTenant, setTenantState, abandonTenant]
adrs: [ADR-001, ADR-001-E3, ADR-013-E1, ADR-007-A2, ADR-012-A1, ADR-016, ADR-019, ADR-018]
sources: [db/migrations/20261210140000_tenant_theme.sql, internal/tenantsettings/themestore.go, db/audited-tables.yaml, db/migrations/20261209120000_tenants_display_name.sql, db/migrations/20261209120100_tenants_display_name_validate.sql, internal/tenantsettings/displayname.go, internal/tenantsettings/tenantsettings.go, internal/server/tenantsettings.go, docs/adr/ADR-013-E1-tenant-display-name.md, docs/data/platform-tables.md, docs/adr/ADR-001-platform-blueprint.md, internal/server/operator_limits.go, internal/tenantlimits, db/grants.yaml, db/migrations/20261214160000_two_person_guard.sql, db/migrations/20261217100000_access_two_person_operator.sql, internal/tenantsettings/twoperson.go, internal/server/twopersonsetting.go, docs/data/access-change-request.md, db/migrations/20261220020000_tenant_suspension.sql, docs/data/tenant-states.md, internal/db/catalog/tenantstate.go, internal/server/operator_tenant_state.go, db/migrations/20261222020000_tenant_abandon.sql, internal/onboard/abandonstore.go]
tests: [TestTenantThemeGrants, TestTenantThemeBodyCheck, TestTenantThemeIsolation, TestTenantThemeIsolationInsertForAnotherTenant, TestTenantThemeWriteNeedsAuditEntry, TestTick1393DisplayNameAgreement, TestTenantDisplayNameIfMatch, TestTenantTimeZoneIfMatch, TestTenantDisplayNameIsolationDatabaseLayer, TestTick795TenantIsolation, TestSetTenantLimitsRaisesOnceAndAudits, TestSetTenantLimitsRefusesNonOperators, TestPublishHonoursTheTenantsRaisedLimit, TestAccessTwoPerson, TestSetAccessTwoPersonRefusals, TestTick1420GuardRefusesTurningOff, TestTick1422TwoPersonSetting, TestTick1422OnboardRoleOnTenants, TestTick1489CI1ListRoleReadsItsColumnsOnly, TestTick1489CI2OtherRolesSeeNoMore, TestTick1489CI3StatePairs, TestTick1489CI3GatePins, TestTick1489StateChangeStaysInTenant, TestTick1489TwoPersonOverrideOnActiveTenantsOnly, TestTick1489DownRefuses, TestSetTenantStateSuspendAndReactivate]
---

`tenants` is the root of every other table. It is the one table whose tenant
key is `id`, not `tenant_id`, so its policies test `id` against
`app.tenant_id`. Every other table points at it, directly or through a
composite key. Every composite key starts with `tenant_id`, so a foreign key
cannot point at another tenant's row.

A tenant starts as `provisioning` and becomes `active`. Onboarding
(`nava_onboard`) inserts the row and moves it to `active`. Its pinned policies
(see [RLS](rls.md)) let it write only the tenant in `app.tenant_id`. Which
change of state is legal is decided by a trigger, below. A setup that failed can instead be
[cancelled](#a-cancelled-setup-s75).
`onboarding_request_hash` makes a repeated onboarding request idempotent.

## States and suspension (S63)

[S63](../stories/s63.md), [ADR-016](../adr/adr-016.md) D1 and D3
(TICK-1489, migration `20261220020000`). Since [S67](../stories/s67.md) an
operator suspends and reactivates a tenant with
[`setTenantState`](../system/nava-onboard.md#suspend-reactivate-and-history-s67).

```mermaid
stateDiagram-v2
    [*] --> provisioning
    provisioning --> active: onboarding finishes
    provisioning --> abandoned: an operator cancels a failed setup (S75)
    active --> suspended: an operator suspends
    suspended --> active: an operator reactivates
    abandoned --> [*]
```

- **One trigger decides.** `tenants_state_transition` allows these four
  changes (three before S75) and refuses every other one with `42501`, for every role, superusers
  included. Writing the same state again is refused too.
- **`state_version`** starts at 1. The trigger adds 1 on each change and
  ignores any value sent. `getTenant` returns it as the `ETag`.
- **Why policies are not enough.** PostgreSQL combines permissive policies with
  OR. `tenants_activate` and `tenants_suspend` together would let a tenant go
  from `provisioning` straight to `suspended`.
- **The old guard is gone.** `tenants_onboard_state_guard` (S53) changed 0 rows
  and reported no error, so a suspend would have seemed to work. The migration
  drops it, and an illegal change is now an error.
- **The migration gate** fails when either trigger or one of the four new
  policies is missing or changed, or a trigger is disabled.
- **Roll forward only:** the down migration raises an error.

**The list role.** `nava_tenant_list` is the only role that reads `tenants` and
`tenant_email_domain` across tenants. It sees `id`, `state`, `state_version`,
`display_name` and `created_at`, plus each tenant's domains, and can write
nothing. Accepted risk: AR-TICK-1479-01.

Design notes and migration timings:
[`docs/data/tenant-states.md`](../../../data/tenant-states.md).

## A cancelled setup (S75)

[S75](../stories/s75.md), [ADR-018](../adr/adr-018.md) D1 and D9 (TICK-1522,
migration `20261222020000`, story branch). `abandoned` is final. The tenant's
row stays, so an old request, or one still running, cannot revive the setup.

A cancel uses two transactions, with the clean-up in Keycloak between them:
first the state and the binding, last the email domains. **A tenant that is
`abandoned` and still has rows in `tenant_email_domain` is one whose clean-up
has not finished;** `listTenants` and `getTenant` report it as
`cleanup_pending`.

| Policy, for `nava_onboard` on its transaction's tenant | Allows |
|---|---|
| `tenants_abandon` | UPDATE from `provisioning` to `abandoned` |
| `binding_release` | DELETE of the binding once the tenant is `abandoned` |
| `binding_onboard_select` | SELECT on the binding; `tenant_id` is the only column granted |
| `email_domain_release` | DELETE of the domains once the tenant is `abandoned` (before S75: while `provisioning`) |

- **Only the trigger protects a live tenant.** Policies combine with OR, so
  `tenants_suspend` and `tenants_abandon` together would let an `active` tenant
  be cancelled. The migration gate therefore pins the trigger function's
  **text**, not only that the trigger is there (`TestTick1522CI1GatePins`).
- **`read committed` is required.** The cancel's UPDATE can wait for a setup
  that is just writing its binding. The DELETE after it sees that binding only
  because each statement reads what is committed by then
  (`TestTick1525CancelDeletesABindingCommittedWhileItWaited`).
- **Roll forward only,** with `lock_timeout` 5 s.

## Display name and versioned settings (S46)

ADR-013-E1 (TICK-1393, migrations `20261209120000` and `20261209120100`)
gives a tenant an optional **display name**, which the console shows beside
the user's name.

- **`tenants.display_name`**: `text NULL`. `NULL` means no name, and readers
  send `null` with no fallback (the console then shows no tenant label). It
  is **not a key**: no UNIQUE constraint and no index, ever, because two
  tenants may share a name.
- **`tenants_display_name_check`** is the backstop for the Go validator in
  `internal/tenantsettings`: `NULL`, or 1 to 128 code points, NFC, no `@` in
  the NFKC form (an email look-alike), none of the Unicode categories Cc, Cf,
  Co, Zl, Zp, and no trim-set character at either end. The character classes
  are generated from Go's Unicode tables at the pinned toolchain and written
  as escapes; `TestDisplayNameClassesMatchMigration` fails on drift and
  `TestTick1393DisplayNameAgreement` runs Go and the CHECK over one corpus.
  The CHECK was added `NOT VALID` and validated in the second migration.
- **The policy `tenants_time_zone_update` is renamed `tenants_own_row_update`**,
  not duplicated: it restricts rows (`nava_app` updates its own tenant's row
  only), and the column grants in `db/grants.yaml` restrict columns
  (`time_zone` and `display_name`).
- **Who writes it.** A tenant admin through `PUT
  /api/v1/tenant/settings/display-name`, or the operator in `onboardTenant`'s
  optional `display_name` ([nava-onboard](../system/nava-onboard.md#tenant-display-name-s46)).
  A change writes one audit entry under subject type `tenant_setting` in the
  same transaction and no outbox row; setting the same value writes nothing.
- **Versioned settings.** Each tenant setting has a strong `ETag`: the quoted
  hex SHA-256 of its canonical JSON document `{"<setting>": value}`. A `PUT`
  of `display-name` **or `time-zone`** needs it in `If-Match`: missing or `*`
  is `428 if_match_required`, stale is `412 version_conflict` with the
  current `ETag`, and nothing is written or audited. For `time-zone` this is
  a breaking change: a caller that did not send `If-Match` now gets `428`.

## The two-person rule: `tenants.access_two_person` (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-12
(TICK-1419, TICK-1420, TICK-1422). `boolean NOT NULL DEFAULT true`: on for
every tenant, existing ones included. While it is on, a widening access
publish needs an approved change request
([Core: record ACL](../system/core-acl.md#two-person-approval-s53)).

- **Who writes it.** `nava_app` reads and updates the column for the publish
  gate, the setting route (`PUT /api/v1/tenant/settings/access-two-person`) and
  a setting request's approval. Turning it **on** is a plain write. Turning it
  **off** needs a `setting` change request approved in the same transaction:
  the trigger `tenants_access_two_person_guard` refuses anything else with
  42501. Every change needs a `tenant_setting` audit entry, or the commit fails
  (23514).
- **The operator override.** `nava_onboard` has SELECT and UPDATE on this one
  column for `nava-onboard two-person-off`. The policy
  `tenants_onboard_two_person` lets it update its transaction's own tenant only
  while it is `active`, and leaves it `active`. The trigger
  `tenants_access_two_person_suspended_guard` refuses the override on a
  suspended tenant with `42501` (S63), and `tenants_state_transition` refuses
  an illegal change of `state`. The override needs an `update` platform audit entry
  ([Audit log](audit.md#the-two-person-override-s53)).
- Details and the guard diagram: [Access control and masks](acl.md#the-guard-on-tenantsaccesstwoperson).

## Per-tenant limits: `tenant_limits` (S22)

One optional row per tenant holds limits an operator has raised. Today it has
one limit, `filterable_fields_per_type`, between 5 and 10 (ADR-006 D12). No row
means the default, 5. The entity-type publish reads it through
`tenantlimits.PerType` when it counts a type's flagged fields.

- **Who writes it.** Only an operator, through `PUT
  /api/v1/operator/tenants/{tenant}/limits` (`setTenantLimits`) on
  nava-onboard. A tenant token gets `403`. An unknown tenant is `404`. A value
  out of range, or a request with no reason, is `400`; a body that is not
  strict JSON is `422 invalid_tenant_limits`. The write runs in the **target
  tenant's** transaction on the existing pool, with no new database role.
- **Audit.** Every change is one audit entry under the `tenant_limits` subject,
  naming the operator and the reason. Writing the value already in force
  writes nothing, so a replay leaves one entry.
- **Grants.** `nava_onboard` is the only role that writes it (AR-TICK-916-01,
  fixed in TICK-916). `nava_app` reads its own tenant's row only. No tenant
  role can write its own limit or another tenant's (S22 attack row 3, see
  [S22](../stories/s22.md)).

## The brand theme: `tenant_theme` (S50)

Delivered by [S50](../stories/s50.md) (migration
`20261210140000`). One optional row per tenant holds the theme its admin saved
for the portal. No row means our defaults. What a theme may contain, and who
may read it, is on [The tenant theme](../system/tenant-theme.md).

- **Isolation.** `tenant_id` is the primary key. Row-level security is enabled
  and forced, with a tenant policy for each of `SELECT`, `INSERT` and `UPDATE`,
  for `nava_app` only.
- **No delete.** There is no `DELETE` policy or grant; an admin clears a theme
  by saving an empty one. `UPDATE` covers `body`, `version` and `updated_at`, so
  a row cannot move to another tenant.
- **`body`** is `{"light": {…}, "dark": {…}}`, with `dark` optional. The `CHECK`
  tests that shape and a 4 KiB limit only. It is a backstop: the server checks
  the settings, their format and the contrast before it writes.
- **`version`** counts the row's writes. It is not the `ETag`, which is the
  SHA-256 of `{"tenant_theme": <body>}`, as for the other tenant settings.
- **Audit.** Every write needs one `tenant_setting` audit entry in the same
  transaction, or the commit fails.
- **Two admins at once.** Writers lock the tenant's `tenants` row, since a theme
  that does not exist yet cannot be locked. The second gets `412`.

## Date sweep head (S77)

Each tenant that has ever had a date-trigger workflow has one row in
[`date_sweep_head`](workflow-state.md#date-triggers-s77) (ADR-019 D11), keyed on
`tenant_id` alone, with a foreign key to `tenants`. It names the tenant's one
live `date.sweep` run, so a tenant has at most one chain. The row is never
deleted; a chain that ends sets `next_outbox_id` and `next_at` to NULL.

- **"Today" is the tenant's date.** A date trigger is due when date + offset is
  on or before today in `tenants.time_zone` (S58), read once per sweep and
  once per save (`TestP1903_TodayIsTheTenantsDate`). An unknown zone rolls the
  save back.
- **The one cross-tenant read.** `nava_purge` may select `tenant_id` and
  `next_at` of every tenant's head, but only of dead chains (next run more than
  10 minutes late), through the policy `date_sweep_head_purge_select`. It feeds
  the `DateSweepChainDead` alert. See [Database security](../security/04-database.md).

## Diagram

<!-- gen:er area=tenancy -->

## Tables

<!-- gen:tables area=tenancy -->
