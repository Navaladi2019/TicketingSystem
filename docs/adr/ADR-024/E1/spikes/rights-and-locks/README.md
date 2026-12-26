# Rights and lock order for ending `agent_run` (ADR-024-E1)

A functional check, not a benchmark. PostgreSQL 16.10 in Docker, 1 CPU, 2026-12-26. Script: [check.sql](check.sql), [run.sh](run.sh) (`sh run.sh`). Output: [output.txt](output.txt). In the output, an `ERROR` line can appear a line or two late, because errors and results arrive on separate channels.

| # | Checked | Result |
|---|---|---|
| 1 | An ended status without `closed_at`, and `closed_at` on an open status | Both refused by the table check |
| 2 | As `nava_app`: set `failed`, `succeeded` or `running`; close without a status; choose another closing time, on either table; write another column; reopen or cancel an ended run; touch tenant B's run; act with no tenant set | All refused, or 0 rows |
| 2g | As `nava_app`: cancel a waiting and a `starting` run | Both cancelled; a second try changes 0 rows |
| 3 | Stop, the agent's own finish and the hourly check at once: 40 runs, two agents each, the sessions meeting at each run | 0 deadlocks. Every agent has both rows closed, with matching outcomes, and each of the three won some of the races |
| 4 | Control: the agent's finish takes `agent_run` first | Deadlocks, so the race in 3 does overlap and the order matters |
| 5 | A stop while an agent is being created | The stop waits, then finds the new agent and ends it |
| 6 | Creating an agent after the stop | The parent isn't open, so nothing is inserted |
| 7 | An agent's write is held between its check of `agent_run` and its commit, with `FOR SHARE`, while a stop runs | The stop waits, and the write comes first |
| 8 | Control: the same without `FOR SHARE` | The write lands after the stop |

Cases 7 and 8 and the closing time follow Security's review, which found both.

**Not covered:** the tables are cut down to the columns used here, and the hourly check is a script that closes a row as `failed`. TICK-1348, TICK-1354 and TICK-1677 repeat this on the real tables.
