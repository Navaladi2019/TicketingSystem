# ADR-007-A3 spikes

PostgreSQL 16.10 in throwaway containers, 2026-12-27. The registry and platform log tables are the real migrations at `bb975a6`; the tables around them are stubs. Functional checks, not benchmarks. The repo's own test suite wasn't run.

| File | Question | Result |
|---|---|---|
| `postgres/rfc-058-u1-spike.md` | Can one transaction retire the accounts, log it and add the check? Which error does each role get? | Not in the order of RFC-058 rev 0 (`42501`, `55006`, `23514`). Yes in the reordered version. The error codes are those of CI-N2 |
| `solution-architect/setup.sql`, `run.sql`, `output.txt` | Does it still work when the temporary log policies allow only the migration's own entries? | Yes: 3 of 3 rows retired, 3 entries, no policy left. Older entries were invisible, and entries for another subject or actor were refused (`42501`) |

`solution-architect/rfc-058-narrow-policies-spike.md` is the same script and output in one file, as posted on TICK-1835. To repeat it, run `setup.sql` with `psql -U postgres`, then `run.sql` with `-d nava`.

**The log entries must use the actor `migration:adr-007-a3` and the action `state_change`.** The policies refuse anything else, and the whole migration rolls back.

Security's test of the original finding is archived with ADR-016-A1's review, on TICK-1733.
