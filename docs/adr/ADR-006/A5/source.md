# ADR-006-A5 source record

A5 has no RFC. It comes from TICK-1299 (`Performance pending`), the follow-up E7-4 deferred. The texts below are copied from the issue and PR so the record lives in the repo.

## 1. Task (TICK-1299 description, Solution Architect, 2026-12-06)

> Find a range/`in` driver statement whose plan meets the original A4-6 (2) shape in all three states (after `VACUUM ANALYZE`, visibility map unset, statistics target 1) on the `TestDrivenCountPlan` 400k fixture, and returns the same totals as S6 (d). Candidate to try first: `OFFSET 0` inside the `NOT EXISTS` sub-select (PostgreSQL's `simplify_EXISTS_query` refuses to pull up a sublink that has `limitOffset`). […] If it passes: write an ADR-006 amendment changing A4-1 for range/`in`.

## 2. Result (Senior Software Engineer, TICK-1299 comment 01a24d4d-35ff, 2026-12-06)

> **RESULT: DONE.** The `OFFSET 0` candidate works. PR #1138 (into `TICK-1159/s21c-e2`, not merged).
>
> Statement change (`eq` unchanged): `in` and range: `OFFSET 0` inside the dedupe `NOT EXISTS`. Range also: `ORDER BY v.value, v.record_id`. Without it, a range matching the whole field was a Seq Scan.
>
> - Plan shape in all three states: met on the 400k fixture for ranges of 1%, 33% and 100%, and `in (1,3)`, `in (1,99)`. No `rfv_num_pkey` walk as the driver.
> - Same totals as S6 (d): met, arrays below and above the cap for `eq`, `in` and range.
> - Checked against PG 16.10 `subselect.c`: `limitOffset` blocks the pull-up.
> - E7 falsifier: the 1% range without the dedupe is an Index Only Scan, so the anti-join was the cause.
>
> `go test -tags integration ./internal/records/store`: pass (`TestDrivenCount*` 38 passes, 0 skips). `go test -tags integration -run 'List|Filter|Driven' ./internal/server`: pass. `task test` failed only in `tools/ci/cichanged` (timeout, untouched, passes alone). `task lint`: 0 issues; compat step fails against `origin/main`, passes with `BASE=origin/TICK-1159/s21c-e2`.
>
> Trade-off: broad ranges and `in` now read more buffers than before (about 3,100 against 130–200), with similar time (about 8–12 ms). In exchange the driver stops at 1,001 rows. Plans were checked on `rfv_num` only. A near-100% `in` may still be a Seq Scan.

## 3. PR #1138 measurements (postgres:16.10, 400k fixture, after VACUUM ANALYZE)

| Case | Before: buffers / ms | After: buffers / ms |
|---|---|---|
| range 1% | 8136 / 18.7 | 4023 / 10.6 |
| range 33% | 128 / 10.4 | 3123 / 11.6 |
| in (1,99) | 8142 / 17.9 | 4023 / 11.8 |
| in, dense pair | 190 / 7.8 | 3123 / 8.4 |

Buffers are the CTE's; ms is the whole statement, single runs, not a latency benchmark. (The PR table labels the dense pair `in (5,6)`; the committed test case is `in 1,3`.)

## 4. Solution Architect choice

An amendment (A5) restoring A4-2's bound and A4-6 (2) for range and `in`, superseding E7-1 and E7-2 for those operators.
