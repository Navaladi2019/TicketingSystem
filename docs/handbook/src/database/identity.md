---
title: "Identity and directory"
section: database
status: delivered
tables: [principals, groups, group_members, tenant_identity_binding, tenant_email_domain, pending_invite, tenant_admin_group, tenant_auditor_group]
adrs: [ADR-001, ADR-004-E5, ADR-007]
stories: [S24, S46]
sources: [db/migrations/20261208210000_principal_display_name.sql, internal/identity/keycloak/directory.go, internal/groupsync/apply.go, db/migrations/20261205172632_principal_kind.sql, db/migrations/20261205172634_principal_kind_validate.sql, docs/data/identity.md, docs/data/platform-tables.md, docs/data/groups-tombstone.md, docs/data/principal-tombstone.md]
---

These tables are a copy of the identity provider (Keycloak), plus the
bindings that turn a token into a tenant. Keycloak is the source of truth for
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
- **Integration principals (S24).** `principals.kind` is `user` (the
  default) or `integration`: a host backend's Keycloak service account,
  recorded with `federated_links = []` and no email only when its client is
  an active `integration` client in `embedding_client_registry` and the
  account is in exactly one tenant. `nava_groupsync` writes `kind` on INSERT
  only (no UPDATE grant), `principals_kind_check` admits the two values, and a
  row of the other kind is tombstoned, never rewritten. Rules and runbook:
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
- **Onboarding.** `tenant_email_domain`, `pending_invite`, `tenant_admin_group`
  and `tenant_auditor_group` are written by onboarding, under policies pinned
  to the tenant while it is `provisioning`. The two group tables point at the
  tenant's admins and auditors groups. Group sync may delete a pointer only
  once the group it names is tombstoned.

## Diagram

<!-- gen:er area=identity -->

## Tables

<!-- gen:tables area=identity -->
