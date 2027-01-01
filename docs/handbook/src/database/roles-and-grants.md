---
title: "Roles and grants"
section: database
status: delivered
sources: [db/grants.yaml, db/audited-tables.yaml, db/pg_hba.conf, docs/data/roles-and-grants.md, docs/adr/ADR-001-platform-blueprint.md, docs/adr/ADR-004-A1-diff-read-role.md, docs/adr/ADR-004-A3-platform-audit-sink.md, internal/db/audited/check.go, internal/db/catalog/rekey.go]
adrs: [ADR-001, ADR-004, ADR-004-A1, ADR-004-A3, ADR-004-E10, ADR-010-A1, ADR-006-A3, ADR-016, ADR-018, ADR-017, ADR-017-E2, ADR-017-E3, ADR-012, ADR-021, ADR-024, ADR-023, ADR-019-A3, ADR-012-E6, ADR-012-A3]
stories: [S23, S33, S36, S63, S75, S70, S71, S85, S90, S80, S89, S37, S39]
tests: [TestTick1270PA9WritePrivilegeRules, TestTick1489CI1ListRoleReadsItsColumnsOnly, TestTick1489CI2OtherRolesSeeNoMore, TestTICK1534GrantsAreExactlyThese, TestTICK1534PinnedWritesOnExemptTables, TestTICK1639ConnectionReach, TestTICK1345SignalSeqGrants, TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes, TestTICK1664GrantsAreExactlyThese, TestCIRekeyFails, TestTICK1882Rights, TestTICK1644TenantIsolation, TestTICK1348Rights, TestTICK1348PurgeRoleLimits]
---

`db/grants.yaml` is the only place a privilege is granted. Two jobs read it:
`db-roles`, as the bootstrap superuser, creates each role with exactly the
attributes listed (always `NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`)
and revokes any membership; `migrate`, as `nava_migrator`, grants what each
role lists and revokes, and logs, anything else on an object it owns,
`PUBLIC` included. The database itself starts with `REVOKE ALL ... FROM
PUBLIC` (`00001_global_revokes.sql`).

A grant decides which columns a role may touch. Row-level security decides
which rows: every table is under `FORCE ROW LEVEL SECURITY`, so a grant here
reaches only the rows its [policies](rls.md) allow.

Column lists matter. `UPDATE` never includes a key or a column that is set
once at insert, so a record's number or a group's identity provider id cannot
be rewritten. Only `nava_audit_reader` may read `audit_log.diff` and
`diff_salt` (ADR-004-A1).

`audit_log.diff_nul_escaped` (ADR-004-E10, TICK-1170) is inserted by
`nava_app`, `nava_worker` and `nava_onboard` through the generated R10
`INSERT` grant, and by `nava_erasure` through its own list. `nava_app` and
`nava_worker` select it. `nava_audit_reader`'s `SELECT` list is now 31
columns (A1-1 as corrected by E8, plus this one). `nava_erasure` does not
select it. No role has `UPDATE` on it, and `audit_log_guard_update` also
refuses any change to it.

`records.org_unit_id` is one of those set-once columns (S31). `nava_app` and
`nava_worker` may insert and select it; no role but the owner may update it
(TICK-1120). On a database that held the grant, the migrate job's grant step
revokes it. `TestTICK1120NoRoleUpdatesRecordOrgUnit` proves both. A story that
ships a "move ticket" workflow step (ADR-010 D8) must add it back.

Only `nava_app` inserts into `acl_versions` (ADR-010-A1 A1-3, TICK-940).
`nava_worker` keeps `SELECT` on `acl_versions` but has no `INSERT`, is not in
the `acl_versions_insert` policy, and has no `EXECUTE` on any `acl%` check
function. The tenant-id trigger on `acl_versions` stays `SECURITY INVOKER`,
so it checks ids as the inserting role; it could not do that as
`nava_worker`, and `SECURITY DEFINER` is not used (I3). A worker path that
publishes access needs its own amendment. `TestTICK940WorkerCannotPublish`
proves the worker's insert fails.

The promoted filter slots `records.px_*` (S21d story branch, TICK-1216) are
selected by `nava_app` and `nava_worker` through their table-level `SELECT`,
and updated only by `nava_worker`, for the promote and demote sweeps.
`nava_app` changes them only through the records BEFORE trigger, which
recomputes every slot from `data` on each write. On `record_index_fields`,
`nava_app`'s `INSERT` is narrowed to the eight columns publish writes (never
`storage` or `slot`) and it gains `UPDATE (slot)` for the operator promotion,
limited by the `record_index_fields_slot_guard` trigger; `nava_worker` gains
`UPDATE (storage, slot)` (TICK-1217). `TestTICK1216PxGrants` and the S21 D14
attack row pin both. See [Field index](field-index.md#promoted-slots-s21d-story-branch).

**Tenant list and suspension (S63, TICK-1489, ADR-016).**

| Role | What it gained |
|---|---|
| `nava_tenant_list` (new) | Reads five columns of `tenants` and two of `tenant_email_domain`, for every tenant. No write, no other table, member of no role. Used only by [`nava-onboard`](../system/nava-onboard.md)'s two list routes |
| `nava_onboard` | `SELECT` on `tenants.state_version` and `tenant_email_domain.domain`, its transaction's tenant only |
| `nava_worker` | `SELECT` on `tenants.state`, its own tenant only, to [hold a suspended tenant's workflows](../workflows/nava-interpreter.md#a-suspended-tenants-run-is-held-s63) |

**Cancelling a failed setup (S75, TICK-1522, ADR-018 D9).**
`nava_onboard` gains `SELECT (tenant_id)` and `DELETE` on
`tenant_identity_binding`. Its [policies](tenancy.md#a-cancelled-setup-s75)
limit both to its transaction's tenant, and the delete to an `abandoned` one.
It cannot read which organization the binding names.

**Outside users' sign-in (S70, TICK-1534, ADR-017 D3).**

| Role | What it gained |
|---|---|
| `nava_portal` (new) | The [sign-in tables](identity.md#sign-in-tables-s70), column by column; its tenant's id, state and name; its outside-access settings; and outside users in `principals`, to read and create. No staff, ticket, comment or audit access. Used only by [`nava-portal`](../system/nava-portal.md) |
| `nava_app` | Customer companies, invitations and identities for the administrator's routes; `UPDATE` of `enabled`, `email` and `display_name` on outside users only; reads and ends sessions, and updates when they were last used |
| `nava_onboard` | Gives and retires support addresses, its transaction's tenant only |
| `nava_purge` | Reads the key and the expiry of three tables, and deletes [expired rows](../system/nava-purge.md#sign-in-rows-s70) |
| `nava_erasure` | May delete a person's identities, invitations, sessions and consents. The job that does it is not built yet (Epic 30) |

**Company sign-in (S71, TICK-1639).** No new role. `nava_onboard` writes
`external_connection`, and reads which connection an identity came through
(`tenant_id` and `connection_id` of `external_identity`, nothing else); `nava_portal` reads it and writes `external_login_state`;
`nava_app` reads a connection without its issuer, client id, secret's name,
version or date; `nava_purge` deletes expired sign-in states
(`TestTICK1639ConnectionReach`). `nava_portal` may also update `principals.email`
and `external_identity.email_domain`, only of people who sign in through a
company ([ADR-017-E5](../adr/adr-017-e5.md), TICK-1836).

**Removed domains (TICK-1918, [ADR-017-A1](../adr/adr-017-a1.md)).** No new role. `nava_app` may also update `external_identity.customer_id`, its own tenant's rows only, so that removing a company's email domain also ends its people's link to the company (`TestTICK1534GrantsAreExactlyThese`). The company's own audit entry counts them.

`nava_portal` can only insert into `external_bot_proof`: a replay shows as zero
inserted rows, so it never needs to read. `TestTICK1534GrantsAreExactlyThese`
holds the whole list.

**Workflow positions (S36, PRs #1518, #1529 and #1540).** No new role.

| Role | What it gained |
|---|---|
| `nava_app` | `UPDATE (signal_seq)` on `workflow_ref`, its own tenant's rows, to number a signal (`TestTICK1345SignalSeqGrants`) |
| `nava_worker` | `UPDATE` on `workflow_ref` of `signal_seq`, the outcome columns and the saved position, but never `position_tracked`; `SELECT` on `target_key` and `target_seq` of `outbox` |
| `nava_purge` | `SELECT` on `kind`, `target_key` and `target_seq` of `outbox`, and on `signal_taken_seq` of `workflow_ref`, to tell whether a run took a signal. It now sees open runs of every tenant but still can't delete them (`TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes`). Never a payload or a record id |

**Seeing and stopping a run (S89, PR #1599).** No new role (`TestTICK1957Rights`).

| Role | What it gained |
|---|---|
| `nava_app` | `UPDATE (closed_at, outcome)` on `workflow_ref`, limited by the policy to stopping an open run of its tenant; `SELECT` on `workflow_walk_log` |
| `nava_worker` | `UPDATE (needs_attention_at)` on `workflow_ref`; `SELECT`, `INSERT` and `UPDATE (steps)` on `workflow_walk_log`; `SELECT (dispatched_at, dead_at)` on `outbox`, for the hourly check |

**Secrets and connectors (S85, TICK-1664, ADR-023 D3, D14).**

| Role | What it gained |
|---|---|
| `nava_rekey` (new) | Reads four columns of `tenant_secret` (tenant, id, kind, version), and reads, adds and deletes wraps in `tenant_secret_key`, for every tenant. Never an encrypted value. Used only by [`nava-secrets`](../system/nava-secrets.md), which an operator starts |
| `nava_app` | Writes all three tables for its own tenant, but has no `SELECT` on `ciphertext` or `wrapped_dek`. It can't delete a connector setting |

No other role holds anything there: `nava_inbound` gets its rights in S34, `nava_worker` in S86, and the job that removes a customer in S64. The check **CI-K3** pins what `nava_rekey` holds on `tenant_secret` in the code, so changing `db/grants.yaml` alone isn't enough. It doesn't cover new columns of `tenant_secret_key` ([rule](secret-store.md#rules-for-the-next-change)).

**Workflow drafts and the on/off switch (S90, PR #1556).** Only `nava_app` gained anything (`TestTICK1882Rights`):

| Table | What it gained |
|---|---|
| `workflow_drafts` | Read, insert and delete its own tenant's drafts, and update all but `tenant_id`, `key`, `id`, `created_by` and `created_at` |
| `workflow_definitions` | `UPDATE (enabled, switched_off_at)`. Each switch needs an audit entry in the same transaction |

**Action documents (S80, PR #1528).** No new role. On `entity_action_versions`, `nava_app` may read and insert, and `nava_worker` may read. No role may update or delete a version. The new column `workflow_definition_versions.action_version` is covered by the rights these roles already have on that table.

**AI tables (S37, PR #1634).** No new role (`TestTICK1348Rights`, `TestTICK1348PurgeRoleLimits`).

| Role | What it gained |
|---|---|
| `nava_app` | Writes the settings, the models and the agent versions; of a stored model it may change only `state`. Reads runs, and suggestions without `payload`. Stops an open run, decides an open suggestion |
| `nava_worker` | Reads the configuration; writes runs, turns, actions, suggestions, texts and keys. The only role that reads a run's key |
| `nava_purge` | Reads the ids and each tenant's retention days; empties three text columns; deletes texts and keys. Never reads one |

No role may delete a run, turn, action or suggestion.

Since [S39](../stories/s39.md) (PR #1689) `nava_app` also reads turns, and actions without `target` and `idempotency_key` ([why](ai.md#what-the-api-reads-s39)).

**Installed apps (TICK-1684, PR #1655).** No new role. `nava_app` reads and writes `app_installation` and `scoped_token`, and creates and updates `principals` of kind `app`; `nava_worker` reads seven columns of `app_installation` ([the tables](identity.md#installed-apps-and-their-keys)).

## Roles

<!-- gen:grants -->

## Audited and exempt tables

Every tenant table is either audited, with a commit-check trigger that makes a
write fail unless it wrote its audit entry in the same transaction, or exempt
with a reason (`db/audited-tables.yaml`, ADR-004 R12). The gate fails on a
table that is neither.

Of the outside users' tables, `external_customer`, `external_customer_domain`,
`portal_address` and `external_connection` are audited. The eight that `nava_portal` writes are exempt
(ADR-017-E2 E2-2), so there **a test, not the database**, catches an administrator's
route that forgets its entry: `TestTICK1534PinnedWritesOnExemptTables` pins the
columns `nava_app` may write (AR-TICK-1517-01).

<!-- gen:audited -->

## Platform tables and CI-A3 (S33 story branch)

A table under `platform:` in `db/audited-tables.yaml` belongs to no tenant,
so its writes are audited in [`platform_audit_log`](audit.md#platform-audit-log),
not in a tenant's chain (ADR-004-A3). S23 put `embedding_client_registry`
there; S33 (TICK-1270) adds `tenants`, `tenant_identity_binding`,
`tenant_email_domain`, `tenant_admin_group` and `tenant_auditor_group`. The
catalogue gate counts a `platform:` table as covered, on a fully or partly
migrated database alike.

**`nava_onboard` is the platform writer.** It is the only role that may
insert into `platform_audit_log`, and the only role allowed a write that a
platform commit check sees: on `tenants` `INSERT (id, state,
onboarding_request_hash)` and `UPDATE (state)`; `INSERT` and,
since S75, `DELETE` on `tenant_identity_binding`; `INSERT` and `DELETE` on `tenant_email_domain`;
`INSERT (tenant_id, group_id)` on both group pointer tables. Each such write
needs its entry in the same transaction.

**`mirror_exempt`.** A write privilege that no platform trigger checks is
allowed only with a `mirror_exempt` entry `{role, privilege, reason, columns}`
in the manifest. An `UPDATE` entry must list the columns it covers in
`columns:` and covers only those. The manifest fails to load if the list is
missing or empty, if a name is not a lower-case identifier, or if `columns:`
appears on an `INSERT` or `DELETE` entry (TICK-1286). Today they are:
`nava_groupsync` `DELETE` on `tenant_admin_group` and `tenant_auditor_group`
(Keycloak is the source, and the delete may also come through
`REFERENCES groups ON DELETE CASCADE`); `nava_app` `UPDATE` on `tenants`
with `columns: [time_zone, display_name, access_two_person]` (audited as
`tenant_setting` in the tenant's own log); and `nava_onboard` `UPDATE` on
`tenants` with `columns: [access_two_person]`, the
[two-person override](audit.md#the-two-person-override-s53), which has its own
commit check.

**CI-A3 (`internal/db/audited`, `checkPlatformWrites`)** reads the triggers
from the manifest and the privileges from the catalogue, per runtime role,
membership and `PUBLIC` included, and fails when:

- **(i)** a role other than `nava_onboard` holds a write privilege a trigger
  checks (A3-10 rule (i));
- **(ii)** a role holds a write privilege no trigger checks and has no
  `mirror_exempt` entry with a non-empty reason (A3-10 rule (ii));
- any runtime role, `nava_onboard` included, holds `TRUNCATE` on a platform
  table, since `TRUNCATE` fires no row trigger (TICK-1284);
- a role can `UPDATE` a column outside every trigger's `UPDATE OF` list
  unless a reasoned `mirror_exempt` `UPDATE` entry for that role names it in
  `columns:`. `UPDATE` is judged per column, so `nava_onboard` with
  `UPDATE (state, onboarding_request_hash)` would fail on the second column
  (TICK-1284), and granting `nava_app` `UPDATE` on another `tenants` column
  fails until that column is added to its entry (TICK-1286). The error names
  only the uncovered columns.

`TestTick1270PA9WritePrivilegeRules` grants each forbidden privilege in turn
and shows CI-A3 fail, and the real manifest and grants pass.
