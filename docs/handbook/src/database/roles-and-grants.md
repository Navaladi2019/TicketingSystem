---
title: "Roles and grants"
section: database
status: delivered
sources: [db/grants.yaml, db/audited-tables.yaml, db/pg_hba.conf, docs/data/roles-and-grants.md, docs/adr/ADR-001-platform-blueprint.md, docs/adr/ADR-004-A1-diff-read-role.md]
adrs: [ADR-001, ADR-004, ADR-004-A1, ADR-004-E10, ADR-010-A1, ADR-006-A3]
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

## Roles

<!-- gen:grants -->

## Audited and exempt tables

Every tenant table is either audited, with a commit-check trigger that makes a
write fail unless it wrote its audit entry in the same transaction, or exempt
with a reason (`db/audited-tables.yaml`, ADR-004 R12). The gate fails on a
table that is neither.

<!-- gen:audited -->
