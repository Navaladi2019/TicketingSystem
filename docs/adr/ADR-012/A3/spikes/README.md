# One exit from an AI step (ADR-012-A3)

Functional checks, not benchmarks. PostgreSQL 16.10 in Docker, 2026-12-28, tables reduced to the columns that matter. The code is throwaway.

| Files | Checked | Result |
|---|---|---|
| [rev-2/schema.sql](rev-2/schema.sql.md), [cases.sh](rev-2/cases.sh.md), [output](rev-2/output.txt.md) | With row security on: 120 sequences of up to three proposals, with path and count; a repeated insert after an accept; changes to a closed run; the rights of `nava_app`; expiry against accept, 10 overlaps; an accept that begins before `expires_at` and commits after it; an action being saved while the run is closed as failed; the cap of 30 days | All as expected |
| [rev-0/schema.sql](rev-0/schema.sql.md), [cases.sh](rev-0/cases.sh.md), [output](rev-0/output.txt.md) | The first version, without row security. **Its suggestion table had a primary key that hid a missing unique key** (Postgres finding B1), so use rev 2 | All as expected, for what it tested |
| [postgres/review.sql](postgres/review.sql.md), [review-locks.sh](postgres/review-locks.sh.md) | The Postgres reviewer's own checks in round 1 | In the [critique](../critique/postgres-round1.md) |

To run rev 2: create a database `s` in a throwaway PostgreSQL 16 container, copy the code blocks out as `schema.sql` and `cases.sh`, load the first and run the second inside the container.

**Not covered:** the ADK host (only its source was read), Temporal, `applied` in a condition, the copy at Retry, the two rules added to ADR-024 D8, the changed row of the hourly check, and speed.
