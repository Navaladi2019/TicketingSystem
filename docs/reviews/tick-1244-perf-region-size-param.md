## Review: PR #1129, region perf harness size parameters (TICK-1244)

**Verdict:** APPROVED. Test harness only (`//go:build integration && perf`), no product code.

**Change:** `NAVA_PERF_REGION_CONC` (bench_conc record count, default 20,000) and `NAVA_PERF_REGION_BRANCH_CAP` (most records labelled `ou-9103`, default no cap) in `internal/server/records_perf_region_integration_test.go`. Above the cap, the other records of unit 9103 get `ou-9103-o`. This keeps the branch filter at a fixed number of matches (f) while the type grows to 200k and 400k. ADR-010-A5's driver F needs that: f ≤ 2,500, and without a cap 400k records would put about 4,400 on the branch.

**Checked**
- With the default values the data matches PR #1023. With the cap at 2^30 the `CASE` always takes `'ou-' || b.pre`. The added join on `s` covers the same bench_conc rows, and the ids are unique (`gen_random_uuid`), so no row is updated twice.
- `row_number() OVER (PARTITION BY org_unit_id)`: `pre` is unique per unit, so the partition for unit 9103 is exactly the branch.
- `regionBranchCheck` still guards the run: the field must be ready, there is one side row per record, and `hit > 0`. Its log line prints the record count and the hit count, so the run log shows the size that actually ran.
- `go vet -tags 'integration perf' ./internal/server/` passes at `d6057f4`. In GitHub CI, lint and vulncheck pass. The path filter skips unit and integration, and those jobs do not build perf-tagged files anyway.

**Findings (non-blocking)**
1. **Breaks under a mistyped env value (Preference to fix).** `perfRegionEnvInt` falls back to the default without a message when a value does not parse or is ≤ 0. For example, `NAVA_PERF_REGION_CONC=200k` runs 20,000 records. The same thing happens when `NAVA_PERF_REGION_CONC` is larger than the 400,000 seed tickets, because `LIMIT` returns fewer rows without an error. Suggestion: call `t.Fatalf` on a set but invalid value, and in `regionBranchCheck` assert `recs == perfRegionConc()`. Until then, whoever runs it confirms the `REGION branch field on bench_conc: … side rows` line against the intended size before quoting numbers.
2. **Preference.** Records that pass the cap are chosen by `ORDER BY id` over random uuids. Which records keep `ou-9103` changes between runs, but the count does not, so latency numbers are unaffected.
