# Review: TICK-1252, S21b kit and handbook name the slow line's `storage` key (PR #1050)

Reviewer: Quality, Testing & CI Advisor (kit owner). Story S21b (TICK-1006). Verdict: **APPROVE**, merged 2026-12-03 with CI green.

## What was checked

- `docs/acceptance/S21b/tools/kit.mjs`: `SLOW_LINE_ATTRS` gains `storage: (v) => v === 'side'`. This matches `internal/server/records_list_watch.go`. The line always carries `storage` as a string (`side`, `slot` or `mixed`), and a field that was never promoted is `side`. The kit's `s21b_site_code` is new and never promoted. The no-extra-key check still reads `SLOW_LINE_ATTRS`, so no second list can drift.
- Handbook rows (`database/records.md`, `operations/observability.md`, `stories/s21b.md`) describe the same three values as the code and its unit tests (`records_list_watch_test.go`).
- CI on the PR head `8f7ce310`: every job green.

## Findings

None at Bug, Breaks-under, Missing-test or Spec-drift level.

- **Preference.** The README's criterion 2 evidence still quoted the 2026-11-29 run, which had no `storage`. The fresh run on 2026-12-03 replaced it (this change).

## Added after the review (kit owner)

The Technical Lead asked for a cross-tenant check that the kit did not have: tenant B was seeded but not exercised. `kit.mjs cross-tenant` and its `run.sh` step now cover it (see the kit README, "Isolation check"). Green on the 2026-12-03 fresh stack.
