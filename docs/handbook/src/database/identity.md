---
title: "Identity and directory"
section: database
status: delivered
tables: [principals, principal_preferences, groups, group_members, tenant_identity_binding, tenant_email_domain, pending_invite, tenant_admin_group, tenant_auditor_group, external_access_settings, portal_address, external_customer, external_customer_domain, external_identity, external_invitation, external_challenge, external_code_day, external_bot_proof, external_session, external_consent, external_connection, external_login_state]
adrs: [ADR-001, ADR-004-E5, ADR-007, ADR-013-A1, ADR-017, ADR-012-A1, ADR-017-E1, ADR-017-E2, ADR-017-E3, ADR-017-E5]
stories: [S24, S46, S58, S68, S53, S69, S70, S71, S72]
sources: [db/migrations/20261210205000_principals_hide_outside_users.sql, internal/db/catalog/policy.go, db/migrations/20261210100000_principals_tenant_id_kind_key.sql, db/migrations/20261210100100_principal_preferences.sql, internal/tenantsettings/principal.go, db/migrations/20261208210000_principal_display_name.sql, internal/identity/keycloak/directory.go, internal/groupsync/apply.go, db/migrations/20261205172632_principal_kind.sql, db/migrations/20261205172634_principal_kind_validate.sql, docs/data/identity.md, docs/data/platform-tables.md, docs/data/groups-tombstone.md, docs/data/principal-tombstone.md, docs/data/access-change-request.md, internal/groupsync/added_at_integration_test.go, db/migrations/20261221170000_external_principals.sql, db/migrations/20261221170100_external_principals_validate.sql, internal/externalaccess/settings.go, internal/externalaccess/externalaccess.go, db/migrations/20261224100000_portal_tables.sql, db/migrations/20261224100100_portal_tables_validate.sql, db/migrations/20261224110000_external_session_length.sql, internal/portal/store.go, internal/portaladdress/portaladdress.go, db/migrations/20261225100000_external_connection.sql, db/migrations/20261225100100_external_connection_validate.sql, db/migrations/20261228141500_external_identity_removed_domain.sql, db/migrations/20261231200200_app_principals.sql]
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
- **Integration principals (S24, closed by [ADR-007-A3](../adr/adr-007-a3.md)).**
  `principals.kind` is `user` (the default), `integration` (once the Keycloak
  service account of a customer's server) or `external`
  ([below](#outside-users-s69)). No integration client can be active any more
  (`embedding_client_registry_integration_retired_check`,
  [host apps](embedding.md)), so group sync records no new `integration` row
  and closes the ones it finds: `enabled = false`, `deleted_at` set, no groups.
  The rows stay for the history. `nava_groupsync` writes `kind` on INSERT only
  (no UPDATE grant), its INSERT policy refuses `external`, and a row of the
  other kind is tombstoned, never rewritten. Rules:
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
  [cancelled](tenancy.md#a-cancelled-setup-s75) (S75). The two group tables point at the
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
| `principals_groupsync_select` | SELECT, `nava_groupsync` | `T AND kind IN ('user', 'integration')` |
| `principals_insert` | INSERT, `nava_groupsync` | check `T AND kind IN ('user', 'integration')` |
| `principals_update` | UPDATE, `nava_groupsync` | using and check `T AND kind IN ('user', 'integration')` |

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
`20261221170000` and `20261221170100`. **Only `nava_portal` can
create an outside user** (since S70, policy `principals_external_insert`).
`principals_insert`, group sync's policy, refuses the kind
(`TestTICK1512NobodyCreatesAnExternalPrincipal`).

| Rule | Enforced by |
|---|---|
| An outside user has no Keycloak id, and nor has an app (S91); everyone else has one | `principals_external_keycloak_check`: `(kind IN ('external', 'app')) = (keycloak_user_id IS NULL)` |
| `kind` is `user`, `integration`, `external` or `app`, never unset | `principals_kind_check`, `NOT NULL DEFAULT 'user'` |
| A tenant can hold any number of them | `principals_keycloak_user_key` treats NULLs as distinct |
| They are in no group and no org unit | Since S70 `group_members_insert` and `org_unit_members_insert` refuse the kind, for every role (`TestTICK1534OutsideUsersJoinNoGroup`); `pgstore.Principal` and `authz.PrincipalOf` give them no groups either |
| They are never an assignee | The record pipeline answers as for an unknown user (`TestExternalAssigneeAnswersAsAnUnknownUser`) |

`nava_worker` may now read `principals.kind`, so a caller it builds carries the
right kind.

**`external_access_settings`** holds what a tenant opens to its outside users:
at most one row per tenant, and **no row means everything is off**. `doc` also
holds the sign-in methods, who may register, blocked domains, the support name
and the page's texts (S70, `externalaccess.Settings`). This part opens types and
fields:

```json
{"enabled": false, "types": {"<entity type key>": {"read": ["<field>"], "write": ["<field>"]}}}
```

- **Read on every outside user's request, never cached** (`externalaccess.Load`).
  While `enabled` is false, no type is open. The two publish checks still apply
  ([metadata engine](../system/core-metadata.md#types-outside-users-can-reach-s69)).
- A stored key the code does not read is ignored; the API refuses an unknown key.
- `nava_app` has `SELECT`, `INSERT`, and `UPDATE` of `version` and `doc`;
  `nava_portal` has `SELECT` (S70). No role may `DELETE`: access is switched off
  in `doc`. RLS is forced. Administrators write it with
  `PUT /api/v1/tenant/settings/external-access` (S70).
- Every write needs an [audit entry](audit.md) with subject type
  `external_access_settings`, checked at commit
  (`TestTICK1512SettingsIsolationAndAudit`).

## Sign-in tables (S70)

Built by [S70](../stories/s70.md) (TICK-1534, [ADR-017](../adr/adr-017.md) D3, D4
and D7, [E2](../adr/adr-017-e2.md)). Columns are in the tables below; the full
grant list and every rule are in
[`docs/data/identity.md`](../../../data/identity.md#portal-tables-tick-1534).

| Table | One row is | Kept |
|---|---|---|
| `portal_address` | a tenant's support address. One live per tenant; a host is never reused | for ever |
| `external_customer`, `external_customer_domain` | a customer company, and an email domain accepted for it | until the administrator removes the domain; a company is only switched off |
| `external_identity` | how one outside user proves who they are, in one tenant. State `unused`, `pending`, `active` or `retired` | until erasure |
| `external_invitation` | an invited address. One open per address | until erasure |
| `external_challenge` | a request for a code. Holds an HMAC of the code | 24 hours, because it counts the ten codes a day |
| `external_bot_proof` | a used puzzle, as a hash | until it expires |
| `external_session` | a session, as a hash of the cookie's secret | until it expires, at most 168 hours |
| `external_code_day` | how many codes a tenant sent on one day. No address | for ever |
| `external_consent` | which consent text a person accepted, and when | until erasure |

- **"Until erasure" means for ever today:** the erasure job is not built yet
  (Epic 30).
- **An identity never points at staff.** Its foreign key includes the kind
  `external` (`TestTICK1534IdentityNeverPointsAtStaff`). People are never linked
  or merged by email.
- **One person per address,** even when two first sign-ins arrive at once
  (`TestTICK1534TwoFirstSignIns`).
- **The database keeps the clock.** No role may set `created_at` on a challenge
  or a session, so nobody can stretch a limit or a session
  (`TestTICK1536SessionCap`).
- **Removing an accepted domain** ends the sessions of everyone at it who has no
  personal invitation, and moves them back to `pending`. Accepting it again
  brings nobody back
  ([decision](../../../delivery/decisions/2026-12-11-s70-registration-domains-puzzle.md)).
- **It also clears `external_identity.customer_id`** for the company's people at that domain, unless a personal invitation names the company. Adding the domain again doesn't bring it back. The migration `20261228141500_external_identity_removed_domain.sql` did the same once, for domains removed before that release ([ADR-017-A1](../adr/adr-017-a1.md), TICK-1918).
- **`nava-core` may change three columns of an outside user:** `enabled`, `email`
  and `display_name` (`principals_external_update`), and never of staff
  (`TestTICK1534AppUpdatesOutsideUsersOnly`).
- **Clean-up** is [nava-purge](../system/nava-purge.md#sign-in-rows-s70)'s.

**No rollback after the first outside user:** see
[Upgrade: outside users](../operations/outside-users-upgrade.md#going-back).

### Guests (S72)

[S72](../stories/s72.md) adds no table and no column. A guest is a `principals` row named `Guest`, with no email, and an `external_identity` row with `method = 'guest'`.

| State | Meaning |
|---|---|
| `unused` | Started, no ticket yet. The code opens nothing |
| `active` | The ticket was saved, in the same transaction. The code works while that ticket is live |
| `retired` | A customer claimed the ticket. The code is dead for good |

- **`subject` holds an HMAC of the code,** made with the tenant's id, so the same code hashes differently in each tenant. Replacing or cancelling a code writes a new value here and deletes the guest's sessions.
- **`nava_worker` reads `tenant_id`, `principal_id` and `method`,** never `subject` (`TestTICK1724WorkerReadsTheMethodOnly`). A workflow step that tests an access rule needs to know who is a guest.
- **Unused guests are never cleaned up** (AR-TICK-176-07).

## Company sign-in tables (S71)

Built by [S71](../stories/s71.md) (TICK-1639, [ADR-017](../adr/adr-017.md) D11,
[E3](../adr/adr-017-e3.md)).

| Table | One row is | Kept |
|---|---|---|
| `external_connection` | the link between one tenant's support page and one sign-in system: a customer company's, or the tenant's own with no customer company. It holds the name of the client secret, never the secret | for ever; it is disabled, not deleted |
| `external_login_state` | one sign-in under way at a company: hashes of its state and browser, and the nonce and PKCE code verifier, which are not hashed | it works for 10 minutes at most; the row stays until the next [purge](../system/nava-purge.md#sign-in-rows-s70), hourly by default |

- **One enabled connection per customer company** (`external_connection_one_enabled`),
  so a mail domain leads to one place. The tenant's own connections have no such limit.
- **Only `nava_onboard` writes a connection,** each change with its audit entry.
  `nava_app` reads it for the session check and the administrator's list, but not
  the issuer, client id or secret's name.
- **`external_identity.connection_id`** now has a foreign key to the connection the
  person signs in through.
- **The saved address is the one in use now.** A company sign-in replaces
  `principals.email` and `external_identity.email_domain` when they changed
  ([E5](../adr/adr-017-e5.md)). An emailed-code person's and a guest's never change
  that way (`TestTICK1836PortalUpdatesCompanyAddressesOnly`).
- **No way back once a connection was made:** the Down migration refuses, because
  audit entries are never rewritten (`TestTICK1639Down`).

## Diagram

**No rows yet:** `app_installation` and `scoped_token` belong to S91 (installed apps). Nothing creates an installation or a key until S91 is finished. `nava-core` already checks `app_installation` before an AI model change. What they hold: [`docs/data/app-installations.md`](../../../data/app-installations.md).

<!-- gen:er area=identity -->

## Tables

<!-- gen:tables area=identity -->
