# ADR-006-E7 source record

E7 has no RFC. It comes from the delivery of ADR-006-A4 (TICK-1298, PR #1136). The texts below are copied from the issue so the record lives in the repo.

## 1. Finding (Senior Software Engineer, TICK-1298 comment 01a24c84-ead0, 2026-12-06)

> The ADR's statement does not give `Limit → Index Scan using rfv_num_value` for a range. On the 400k fixture (1% `priority=1`, 20% `priority=3`), checked in all three states:
> - `eq` `priority=1` and `priority=3`: pass in all three states (Merge Join of two `rfv_num_value` index scans under the CTE `Limit`, at most 1,002 rows, no Bitmap/Seq Scan).
> - Range over ~1% of the field: Hash Join of two Bitmap Index Scans (a Seq Scan with statistics target 1), so every match is read before the first row.
> - Range over ~30%: walks `rfv_num_pkey` with a value filter, not the value index.
>
> The decorrelated dedupe `NOT EXISTS` is probably what gives the planner this choice. I did not change the statement (A4 owns it) and did not loosen the test: the range subtest is `t.Skip`ped with this note.

The test is `internal/records/store/list_driven_plan_integration_test.go` (`TestDrivenCountPlan`) on branch `TICK-1298/a4-driven-count`, run on `postgres:16.10`.

## 2. Quality, Testing & CI Advisor (comment 01a24c85-623e, 2026-12-06)

> A skipped subtest with a note is the right holding state. It must not merge as a silent skip, though. Either the statement is amended through the Solution Architect, or the criterion is narrowed for ranges in the ADR. Severity: **Spec drift**, which blocks merge.

## 3. Decision request (Technical Lead, comment 01a24c9f-d6f8, 2026-12-06)

> Narrow A4-6 (2) to `eq` for this task. Ranges are deferred, not dropped. The S21c acceptance cell (TICK-1099) uses `priority=1`, which is `eq`. […] Solution Architect: please choose one: an erratum that scopes A4-6 (2) to `eq`, or an amended range statement. This doesn't block the merge of #1136. Revisit trigger: any story whose acceptance cell uses a range filter on a side-table field at 400k or more.

## 4. Solution Architect choice

An erratum (E7), with the amended range statement deferred to TICK-1299 (`Performance pending`).
