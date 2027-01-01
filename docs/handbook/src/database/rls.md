---
title: "Row-level security"
section: database
status: delivered
sources: [docs/handbook/src/database/schema.json, internal/db/catalog/policy.go, docs/adr/ADR-001-platform-blueprint.md, db/audited-tables.yaml]
adrs: [ADR-001, ADR-004, ADR-016, ADR-017, ADR-018, ADR-017-E2, ADR-012, ADR-021, ADR-023, ADR-024, ADR-019-A3, ADR-012-E6, ADR-012-A3, ADR-024-E1]
stories: [S36, S63, S68, S75, S70, S85, S90, S80, S89, S37]
packages: [internal/db/catalog]
---

Every table runs under `ENABLE` and `FORCE ROW LEVEL SECURITY`, so its
policies apply to the owner as well. Almost every policy is the same tenant
predicate, so it is written once below, and the per-table table only names the
policies that use it.

The catalogue gate (`internal/db/catalog`, run at the end of every migrator
run) enforces the rules this page shows. It fails when a policy is `FOR ALL`
or `TO PUBLIC`, when a policy name is used on two tables, or when a policy is
not exactly the tenant predicate and is not one of the pinned exceptions
below. An exception that differs from its pinned text by one character also
fails the gate.

Three of the pinned policies are on `principals`: they add
`kind IN ('user', 'integration')` to the tenant predicate, so that group sync
never reaches an outside user or an installed app
([why](identity.md#outside-users-and-group-sync-s68), S68).

On `tenants`, S63 adds two pinned policies,
`tenants_suspend` and `tenants_reactivate`, and two that cross tenants,
`tenants_list` and `email_domain_list`, for `nava_tenant_list` only. Which
change of state is legal is decided by a
[trigger](tenancy.md#states-and-suspension-s63), not by policies.

S75 adds `tenants_abandon` on `tenants`, and `binding_release`
and `binding_onboard_select` on `tenant_identity_binding`, all for
`nava_onboard` on its own transaction's tenant. `email_domain_release` now
needs the tenant to be `abandoned`, not `provisioning`
([why](tenancy.md#a-cancelled-setup-s75)).

S70 adds three pinned policies on `principals`, `principals_external_select`,
`principals_external_insert` (both `nava_portal`) and
`principals_external_update` (`nava_app`), which reach outside users only.
`group_members_insert` and `org_unit_members_insert` are now pinned too: they
refuse an outside user as a member. Seven of its policies cross tenants:
`portal_address_lookup`, which shows `nava_portal` the live hosts, and six for
`nava_purge` on expired sign-in rows
([list](../security/04-database.md#enforcement-point)).

[ADR-017-E5](../adr/adr-017-e5.md) adds two pinned `UPDATE` policies for
`nava_portal`: `principals_external_address_update` and
`external_identity_address_update`. They let it save a changed address, only of
someone who signs in through a company, and only the columns `email` and
`email_domain` (`TestTICK1836PortalUpdatesCompanyAddressesOnly`).

[S80](../stories/s80.md) adds two policies on `entity_action_versions`, one to
read and one to insert. Both are the plain tenant predicate.

[S85](../stories/s85.md) adds four policies that cross tenants, all for
`nava_rekey`, the key rotation's role: `tenant_secret_rekey_select`, and
`tenant_secret_key_rekey_select`, `_insert` and `_delete`. CI-K3 fails when any
other policy names that role.

S36 (PRs #1518 and #1540) adds `workflow_ref_update_app`, the
plain tenant predicate for `nava_app`, and changes three pinned `nava_purge`
policies. `outbox_purge` and `outbox_purge_select` now keep a signal until its
run took it or closed. `workflow_ref_purge_select` is now `USING (true)`,
because those two must look the run up; `workflow_ref_purge` still limits
deletes to runs closed more than 30 days ago
([list](../security/04-database.md#enforcement-point)).

[S89](../stories/s89.md) (PR #1599) narrows `workflow_ref_update_app`: `USING`
its own tenant's open runs, `WITH CHECK` still open without an outcome, or
closed now as `stopped`
([why](workflow-state.md#step-log-starters-and-the-right-to-stop-s89)). It also
adds `workflow_walk_log` with a read policy for `nava_app` and `nava_worker`,
and insert and update policies for `nava_worker`. All three are the plain
tenant predicate.

[S37](../stories/s37.md) (PR #1634) adds the policies of the nine
[AI tables](ai.md). Most are the plain tenant predicate. The others:

- **Pinned, inside the tenant:** `agent_run_insert` and `ai_suggestion_insert`
  (`nava_worker` adds only open rows), `agent_run_app_stop` and
  `ai_suggestion_app_decide` (`nava_app` stops an open run now, or decides an
  open suggestion before it expires), and `agent_run_key_open_run`, the only
  `RESTRICTIVE` policy: no key for an ended run.
- **Across tenants:** twelve for `nava_purge`. Eleven cover only ended runs
  whose retention is over; `tenant_ai_settings_purge_select` shows it every
  tenant's retention days ([list](../security/04-database.md#enforcement-point)).

S90 (PR #1556) adds `workflow_drafts` with four policies, one each for
`SELECT`, `INSERT`, `UPDATE` and `DELETE`. All are the plain tenant predicate,
for `nava_app` only, and none crosses tenants.

The `audit_log` policies are built when the migrator runs, from
`db/audited-tables.yaml` (ADR-004 R12), so no migration file holds them. They
appear here because this page reads a migrated database's catalogue
(`schema.json`), not the migration SQL. A partition has no policies of its
own: a query through the parent uses the parent's, and the `DEFAULT`
partition, queried directly, admits no runtime role.

<!-- gen:rls -->
