# Review: TICK-1292 / PR #1131: MCV statistic so the planner estimates the group ACL leaf

Reviewer: Quality, Testing & CI Advisor · Base: `main` · Head reviewed: `56644830`

Spec: TICK-1292 (tuning, `Performance pending`). Plans and numbers: TICK-1291. Evidence: `docs/data/tick-1292-acl-group-estimate.md`. Security review: `VERDICT: APPROVE` (Security & Multi-Tenancy Reviewer, on the issue).

## Verdict

APPROVE. No Bug or Breaks-under findings.

## What was checked

- **Migration** `20261206140000_records_acl_group_mcv.sql`: `CREATE STATISTICS IF NOT EXISTS ... (mcv) ON entity_definition_id, assignment_group_id`, then a column-list `ANALYZE`. The Down drops it. It takes SHARE UPDATE EXCLUSIVE, so it doesn't block reads or writes, and it adds nothing to the write path. It is idempotent. The SQL text, ACL predicate and RLS are unchanged, so CI-6 still holds.
- **Two columns, not three.** The first version, with `tenant_id`, moved CI-5's pinned count plan, because a statistic applies to any clause list that touches two of its columns. On `(entity_definition_id, assignment_group_id)` it applies only when a group clause is present. CI-5 passes on `ce9df0e8` and `56644830`. Type ids are generated per tenant, so no precision is lost.
- **Regression test** `TestTICK1292GroupACLEstimateAndPage` (`internal/db/dbtest`) asserts both the statistic's definition, read from `pg_statistic_ext`, and its effect: the group estimate is within 2x of the true count, and the AND page reads `rfv_ts_value` → `records_pkey`, not `records_list_group`. The data is written and analysed in a transaction that rolls back. The author reports it red before the migration and green after.
- **Isolation**: the Security reviewer's adversarial test `TestTICK1292RecordsStatisticsHiddenFromRuntimeRoles` covers all 10 runtime roles. It has a non-vacuous control: a superuser read must see tenant B's group. I didn't repeat the isolation review.
- **TICK-1049 control** (`records_acl_single_group_integration_test.go`): the scalar assertions still run with the statistic, as production does. Only the array-form control drops it (`DROP STATISTICS` + `ANALYZE`) and puts it back with `defer`. `etCluster` gives each test its own freshly migrated database, and this test isn't parallel, so the drop can't leak into other tests. The control again reproduces TICK-1049 (2,977 and 1,060 rows read and sorted). Without the drop, it couldn't: the statistic fixes the very plan the control is there to show.
- **Full-scale result** (S21 400k, CPU slot granted by the owner): Alice's AND page drops from 12,306 to 2,440 buffers and from 30.1 to 4.3 ms (EXPLAIN median). Her AND-cell p95 drops from 76–109 ms to 41–70 ms under 8-client load, under half the 150 ms limit. The admin control doesn't move.

## Findings

1. **Spec drift** (low, documented): the full-scale run used the earlier three-column statistic. The doc explains why the two-column version gives the same estimate on S21 (one tenant holds 400,000 of 400,050 incidents), and the dbtest asserts the two-column plan flip. Re-measuring isn't needed. The next kit run on `main` will measure the two-column version anyway.
2. **Preference**: the test recreates the statistic with its own copy of the DDL (`CREATE STATISTICS records_acl_group_mcv (mcv) ON entity_definition_id, assignment_group_id FROM records`). If the migration's column list changes, the `equivalence` and `timings` subtests would run on the stale definition. Reading the definition with `pg_get_statisticsobjdef` before the drop would remove the duplicate.
3. **Preference**: the migration header has a stray `Evidence:` at the end of a line, with the path missing. The path is `docs/data/tick-1292-acl-group-estimate.md`.
4. **Outside this change**: the `priority=1` kit cells at 258–398 ms p95, with and without the statistic. The author flagged them for the Technical Lead.

## CI

- `052d65e`, `13da3db`: `integration-solo` red because the three-column statistic moved CI-5 and the TICK-1049 control. Caused by the PR, and fixed.
- `ce9df0e8`: CI-5 fixed. The TICK-1049 control was still red, and `TestExportAppliesTheCallersFieldMasks` failed: a chance substring match on the masked cost, not caused by this change. That flake is tracked in TICK-1304.
- `56644830`: run 47753080205, 13 passed, 10 skipped, 0 failed. Includes `integration-solo` (12m05s) and `coverage`.
