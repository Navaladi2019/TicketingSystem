# Check: one key per agent run (ADR-012-E6)

**Question:** do row security, grants and foreign keys alone give the rules of E6-1, E6-4 and E6-5?
**Answer:** yes, on PostgreSQL 16.10 with simplified tables. Run by the Solution Architect on 2026-12-26 (TICK-1348).

- `schema.sql.txt`: the tables, grants and policies.
- `checks.sql.txt`: 13 checks in one session, each with its expected result.
- `output.txt`: the raw output (`SET` and `RESET` lines removed).

To run it again, start an empty `postgres:16.10` container and pipe both files into `psql -U postgres`.

**Found on the way**
- `nava_purge` can clear `agent_turn.content` without the right to read it, because the condition "content isn't NULL" sits in the policy, not in the statement.
- The purge needs no tenant setting. Its policy on `agent_run` shows it only runs whose time is up, and the other policies build on that.

**Not covered:** the real tables, two sessions at once (Security ran that separately, see [the review](../../critique/security-round1.md)), the converter, and the cost of a replay or of a purge on large tables.
