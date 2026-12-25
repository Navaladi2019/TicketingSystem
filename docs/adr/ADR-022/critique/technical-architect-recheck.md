<!-- Archived from TICK-38 comment 01a289ca-bd3c-7430-8f8a-07b828e1f7e7, 2026-12-18T15:34:55Z. -->

**RFC-047 rev 1 re-check (Technical Architect): B1 and the U4/D9 batching change are both resolved.** I checked them against `main` 49825d945, which is still the head.

| Item | Verdict | Evidence |
|---|---|---|
| **B1**: the commit check can't read `platform_audit_log` | **confirmed sound** | D14 now grants `SELECT (txid, subject_type, subject_key)` with `USING (txid = pg_current_xact_id())`. Those are exactly the columns both INVOKER probes read: `platform_audit_commit_check()` in `20261204120000_platform_audit_log.sql`, and the D15 carve-out. The Postgres spike showed the commit succeeding with this grant, and 0 rows visible outside the role's own transaction. The D15 carve-out is on the failure path only, keyed on the role and `subject_key = v_tenant::text`, and keeps `force_custom_plan`. That matches what I proposed, so U5 holds. **Coverage check (Known):** `main` has exactly three commit-check functions. Two are covered: `audit_commit_check` by the carve-out, and `platform_audit_commit_check` by the new SELECT. The third, `tenants_setting_audit_commit_check`, fires only `WHEN … current_user = 'nava_app'` (`20261214160000_two_person_guard.sql:116–120`). So the D8 reset of `access_two_person` by `nava_offboard` never reaches an uncovered check. |
| **U4 / D9**: leaves-first batches over self-FK tables | **confirmed sound** | D9 step 4 now takes the order from `pg_constraint` (no hard-coded position, `audit_log` before `principals` and `entity_definitions`), and deletes self-FK tables leaves first with `NOT EXISTS`. Both spikes back this on PG 16.10: my leaves-first case C1/C2 passed for NO ACTION and RESTRICT, and so did the Postgres 1,111-unit tree. A batch that picks only rows that are leaves at the statement's snapshot can never include a row's parent, so each statement passes the end-of-statement FK check. CI-1 now asserts the DAG and lists the self-FK tables. CI-5 uses a tree of 5,000+ units. |

Two non-blocking implementation notes for S64 task 4. They are not RFC changes.
- Generate the `NOT EXISTS` predicate from the constraint's `conkey`/`confkey`, with MATCH SIMPLE semantics: a child row with any NULL FK column references nothing. Don't hand-write it per table.
- Have CI-1 also require an index on each self-FK's referencing columns. Without one, every leaves-first batch scans the table. `org_units` already has one (`org_units_parent`, `00003_identity_tables.sql:123`).

VERDICT: APPROVE
