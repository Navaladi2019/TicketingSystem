## Review: PR #1144, ADR-010-A5 rerun at 200k/400k (TICK-1244)

**Verdict:** APPROVED. Docs and perf-tagged test code only (`//go:build integration && perf`).

**Change:** results in `docs/quality/acl-perf-region.md` and on the handbook benchmarks page; an admin row on the root branch-only set; strict size env values; `regionBranchCheck` now requires the record count to equal the size that was asked for.

**Checked**
- PR #1129 review finding 1 is fixed. A size env value that is set but invalid now panics instead of falling back. `regionBranchCheck` fails when `recs != perfRegionConc()`, so a seed too small for the requested size fails the run.
- The admin persona uses the existing `admin-large` token, as the E48 benches do. `perfRegionPersonas` adds it only to the root set filtered by branch. No other row changes name or content.
- Handbook: `python -I docs/handbook/build/build.py` runs without errors. The rebuilt benchmarks page equals the committed one, except for the generated-at footer hash. The YAML row and the HTML row agree.
- The docs table matches the numbers posted on TICK-1244. The host is labelled as not the reference host, the Postgres memory settings are given, and the exact command is recorded.
- `go vet -tags 'integration perf' ./internal/server/` passes at `3ca3ff0`.

**Against the issue's Pass clause**
- p95 ≤ 150 ms at 400k: **met** (18.2 ms agents, 13.4 ms count-only, 6.0 ms admin).
- The count reads O(matches): **met for the region arm**. Its plan drives from `rfv_text_value` (215 rows) and `records_pkey`, with no unit loop and no type-wide bitmap. The agents' group arm (`records_list_group`) still reads that group's records (24,118 at 400k). ADR-010-A5 does not cover that arm, and the row stays far inside the budget. It is recorded in the results, so it is not a miss.

**Findings (non-blocking)**
1. **Spec drift risk (route to the Solution Architect, not this PR).** Root `state=new`, count-only, roughly doubles from 200k to 400k (17.7 to 33.3 ms). `state` is a fixed column, so A5 does not apply to it. It is well under 150 ms, but it scales with the type. If the SA wants it tracked, it is a `Performance pending` item.
2. **Preference.** `perfRegionEnvInt` uses `panic` rather than `t.Fatalf`. The effect is the same, because the run stops before seeding, but the panic prints a goroutine trace instead of a test failure line.
3. **Preference.** The admin row runs paired with an agent's base request, like the other rows. Its pair ratio means nothing; only its p95 does. The row is information only, so this is harmless.
