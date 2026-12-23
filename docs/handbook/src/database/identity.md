---
title: "Identity and directory"
section: database
status: delivered
tables: [principals, principal_preferences, groups, group_members, tenant_identity_binding, tenant_email_domain, pending_invite, tenant_admin_group, tenant_auditor_group, external_access_settings]
adrs: [ADR-001, ADR-004-E5, ADR-007, ADR-013-A1, ADR-017, ADR-012-A1, ADR-017-E1]
stories: [S24, S46, S58, S68, S53, S69]
sources: [db/migrations/20261210205000_principals_hide_outside_users.sql, internal/db/catalog/policy.go, db/migrations/20261210100000_principals_tenant_id_kind_key.sql, db/migrations/20261210100100_principal_preferences.sql, internal/tenantsettings/principal.go, db/migrations/20261208210000_principal_display_name.sql, internal/identity/keycloak/directory.go, internal/groupsync/apply.go, db/migrations/20261205172632_principal_kind.sql, db/migrations/20261205172634_principal_kind_validate.sql, docs/data/identity.md, docs/data/platform-tables.md, docs/data/groups-tombstone.md, docs/data/principal-tombstone.md, docs/data/access-change-request.md, internal/groupsync/added_at_integration_test.go, db/migrations/20261221170000_external_principals.sql, db/migrations/20261221170100_external_principals_validate.sql, internal/externalaccess/settings.go, internal/externalaccess/externalaccess.go]
---

These tables are a copy of the identity provider (Keycloak), plus the
bindings that turn a token into a tenant, plus each person's own preferences. Keycloak is the source of truth for
users and groups. Group sync (`nava_groupsync`) writes `principals`, `groups`,
`group_members`, and the org-unit tables (`org_units`, `org_unit_members`,
`org_unit_closure`, on their own [page](org-units.md) since S31) from the
Keycloak admin API, one transaction per tenant. The API reads them under RLS and takes Keycloak user and group ids
only from these rows.

- **Tenant resolution.** `tenant_identity_binding` maps a token's
  `(issuer, org_id)` to a tenant. It is read before a tenant is known, so its
  read policy, `binding_lookup`, is on the allow-list and has no tenant test
  (ADR-001 A.1). Since S31 `nava_worker` may read its `tenant_id` column
  only, to list the tenants the estimates job refreshes (TICK-1070,
  [record estimates](record-estimates.md)).
- **Tombstones, not deletes.** A group or principal removed in Keycloak keeps
  its row with `deleted_at` set (ADR-004-E5). Audit entries and records that
  name it keep a valid foreign key. `group_members` rows are inserted and
  deleted.
- **When a membership started (S53).** `group_members.added_at timestamptz
  NULL DEFAULT now()` (TICK-1419, [ADR-012-A1](../adr/adr-012-a1.md) A6). A
  second admin may approve an access change request only if their admin
  membership is older than the request. Group sync inserts only new pairs and
  deletes only pairs no longer wanted, so an unchanged membership keeps its
  value (`TestA6AddedAtSurvivesResync`); removing and re-adding a member gives
  a newer value, which fails closed. Rows that existed before the migration read
  the migration time. A NULL refuses the approval. See
  [change requests](acl.md#change-requests-accesschangerequest-s53).
- **Integration principals (S24).** `principals.kind` is `user` (the
  default) or `integration`: a host backend's Keycloak service account,
  recorded with `federated_links = []` and no email only when its client is
  an active `integration` client in `embedding_client_registry` and the
  account is in exactly one tenant. `nava_groupsync` writes `kind` on INSERT
  only (no UPDATE grant), its INSERT policy refuses a third kind, `external`
  ([below](#outside-users-s69)), and a row of the other kind is tombstoned, never rewritten. Rules and runbook:
  [`docs/data/identity.md`](../../../data/identity.md#integration-principals-tick-821),
  boundary: [integration principals](../security/12-integration-principals.md).
- **Display names (S46).** `principals.display_name` (`text`, nullable,
  migration `20261208210000`, TICK-1375) is the name the console shows for a
  person. Group sync updates it when it changes in Keycloak (an unchanged
  row is not rewritten): the first and last name, else the `displayName`
  attribute, with control characters dropped and spaces collapsed, cut to
  200 code points. Unlike `tenants.display_name` there is no database CHECK:
  the Go code in `internal/identity/keycloak` enforces these rules. A candidate that holds `@` or equals the
  username is skipped, so an email or a login name never reaches a screen;
  with none left the column is `NULL`, and readers send `null` with no
  fallback. `nava_groupsync` gets the column in its column-level UPDATE
  grant; no policy changed and there is no index (read by primary key only).
  It is read by `GET /api/v1/me` and `GET /api/v1/principals` (see
  [the console](../system/console.md#api-the-console-reads)).
- **Personal preferences (S58).** `principal_preferences`
  holds what a person sets for themselves: today only `time_zone`, the zone
  the console shows them. One row per principal and tenant; no row and a
  `NULL` zone mean the same, "use the tenant's zone". Clearing sets `NULL`.
  It is a separate table so that the API still has no write on `principals`.
  - **People only.** The foreign key `(tenant_id, principal_id,
    principal_kind)` points at `principals (tenant_id, id, kind)`, and a CHECK
    pins `principal_kind` to `user`, so the database refuses a row for an
    integration principal. The key it needs,
    `principals_tenant_id_kind_key`, was built `CONCURRENTLY`. It also means a
    principal's `kind` cannot change while it has a preference.
  - **Access.** Forced RLS with the tenant predicate. Only `nava_app` has a
    grant: `SELECT`, `INSERT`, and `UPDATE` of `time_zone` and `updated_at`.
    No role may `DELETE`; a row goes only when its principal's row does. See
    [identity boundary](../security/07-identity-boundary.md#a-persons-own-preferences-s58).
  - **Not audited.** Only the person can write it and it is read only for
    display. A route that lets anyone else write it, or any other reader,
    ends that exemption ([ADR-013-A1](../adr/adr-013-a1.md)).
- **Onboarding.** `tenant_email_domain`, `pending_invite`, `tenant_admin_group`
  and `tenant_auditor_group` are written by onboarding, under policies pinned
  to the tenant while it is `provisioning`. A tenant's domains, and its
  binding, can be deleted only once its setup is
  [cancelled](tenancy.md#a-cancelled-setup-s75) (S75, story branch). The two group tables point at the
  tenant's admins and auditors groups. Group sync may delete a pointer only
  once the group it names is tombstoned.

## Outside users and group sync (S68)

[ADR-017](../adr/adr-017.md) adds a third `kind`, `external`: an outside
user, such as a tenant's customer, who has no Keycloak id
([below](#outside-users-s69)). **Group sync cannot see, change or create an
outside user.** A row with no
Keycloak id would stop its tenant's sync, and staff who leave would keep
their access.

Migration `20261210205000` (TICK-1510) splits the policies on `principals`.
`T` is the [tenant predicate](rls.md).

| Policy | Command, role | Predicate |
|---|---|---|
| `principals_select` | SELECT, `nava_app`, `nava_worker` | `T` |
| `principals_groupsync_select` | SELECT, `nava_groupsync` | `T AND kind <> 'external'` |
| `principals_insert` | INSERT, `nava_groupsync` | check `T AND kind <> 'external'` |
| `principals_update` | UPDATE, `nava_groupsync` | using and check `T AND kind <> 'external'` |

- The last three are pinned in `internal/db/catalog`, so the migrator fails if
  one of them changes. `principals_select` is an ordinary tenant policy; a
  test checks its two roles.
- The check on UPDATE also refuses turning a member of staff into an outside
  user. `nava_groupsync` has no UPDATE grant on `kind` either.
- The API and the workers see every row of their own tenant, as before.
- Group sync's own query also skips rows with no Keycloak id, so the new
  program works before the migration runs, and the old one works after it.

## Outside users (S69)

Built by [S69](../stories/s69.md) (TICK-1512, ADR-017 D1 and D14), migrations
`20261221170000` and `20261221170100`. The schema now accepts outside users,
but **no role can create one yet**: `principals_insert` is the only INSERT
policy and refuses the kind (`TestTICK1512NobodyCreatesAnExternalPrincipal`).
S70 adds the role that can.

| Rule | Enforced by |
|---|---|
| An outside user has no Keycloak id; everyone else has one | `principals_external_keycloak_check`: `(kind = 'external') = (keycloak_user_id IS NULL)` |
| `kind` is `user`, `integration` or `external`, never unset | `principals_kind_check`, `NOT NULL DEFAULT 'user'` |
| A tenant can hold any number of them | `principals_keycloak_user_key` treats NULLs as distinct |
| They have no groups, even if a `group_members` row exists | `pgstore.Principal`, `authz.PrincipalOf` |
| They are never an assignee | The record pipeline answers as for an unknown user (`TestExternalAssigneeAnswersAsAnUnknownUser`) |

`nava_worker` may now read `principals.kind`, so a caller it builds carries the
right kind.

**`external_access_settings`** holds what a tenant opens to its outside users:
at most one row per tenant, and **no row means everything is off**. S69 reads
this part of `doc`:

```json
{"enabled": false, "types": {"<entity type key>": {"read": ["<field>"], "write": ["<field>"]}}}
```

- **Read on every outside user's request, never cached** (`externalaccess.Load`).
  While `enabled` is false, no type is open. The two publish checks still apply
  ([metadata engine](../system/core-metadata.md#types-outside-users-can-reach-s69)).
- A key the code does not read is ignored; a value of the wrong type is an error.
- Only `nava_app` has a grant: `SELECT`, `INSERT`, and `UPDATE` of `version`
  and `doc`. No role may `DELETE`: access is switched off in `doc`. RLS is
  forced. No API writes it until S70.
- Every write needs an [audit entry](audit.md) with subject type
  `external_access_settings`, checked at commit
  (`TestTICK1512SettingsIsolationAndAudit`).

**No rollback after the first outside user:** see
[Upgrade: outside users](../operations/outside-users-upgrade.md#going-back).

## Diagram

<!-- gen:er area=identity -->

## Tables

<!-- gen:tables area=identity -->
