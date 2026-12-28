# Critique of RFC-062 rev 2, round 2: Postgres & Data Modeling Specialist

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Round 2, data layer: B1 and B2 are resolved, and leaving `applied_count` empty for a stopped run is right.** I ran the Solution Architect's rev 2 script and my own checks on PostgreSQL 16.10 (simplified tables, row security on). Every case passed.

| Item | Result | Evidence |
|---|---|---|
| **B1** one row per proposal | **Resolved** | Insert, accept, insert again: one row, `accepted`. The key is in TICK-1348 and doesn't wait for the amendment |
| **B2** agent ended while its workflow is open | **Resolved** | §4 changes the row in ADR-024-E1: `failed`, `on_error` and the count. The database refuses `failed` without a path. The hourly check itself isn't built, so CI-13 has to prove it |
| **`applied_count` empty for a stopped run** | **Confirmed** | I stopped a run after an action had run: the count stayed empty although one action was `applied`, so a 0 would have been false. The table refuses `cancelled` with any number, and a later change of the closed run |

## Non-blocking, for the text of ADR-012-A3

**R2-1. "Nobody reads it there" isn't quite true.** §5 gives level 3 readers `applied` for every run, stopped ones included. The API must return `null` there, meaning "not recorded", and never `false`. The list of actions in the same answer shows what ran. Please add that case to CI-9.

**R2-2. `applied` after a Retry: I support the Technical Architect's copy at the moment of the Retry.** Reading along `retry_of` fails once the older run is purged.
- **In the ADR, state the rule only:** `ClaimRetryStart` copies the counts, and they never change afterwards. Leave the storage to the task.
- **Storage I'd start from:** one nullable `jsonb` column on the new run's `workflow_ref` row, holding step id and count, written in the insert that creates that run. It is purged with the row. The proposed `run_applied` table would need its own policies, grants, isolation tests and purge cascade for a few numbers that are only read by run.
- I haven't tested either form. If the Technical Lead sees a reason for the table, it works too.

VERDICT: APPROVE
RESULT: DONE
