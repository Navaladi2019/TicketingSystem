# Checks behind ADR-032

All were functional, on 2027-01-01, on PostgreSQL 16.10 in throwaway containers with simplified tables. No timings, no load. The reviewers' own small checks are described in their comments in [`../critique/`](../critique/).

| Folder | Question | Answer |
|---|---|---|
| [`rev-0/`](rev-0/) | Do two approvers, an edit and a stop at the same moment end correctly? | Yes. It missed two deadlocks that the Postgres specialist then found |
| [`rev-1/`](rev-1/) | Does the lock order ticket, run, request avoid them? Does the trigger refuse a move that skips the gate? | The old order deadlocked in 5 of 10 and 10 of 10 rounds, the new one in none of 120. The trigger refuses |
| [`final/`](final/) | Do the texts added after the re-check hold: tenant check, `search_path`, `now()`, unknown people? | Yes |
| [`builder/`](builder/) | Can a workflow and a rule be published in one transaction without deadlocks, and does a late error undo both? | Yes, if the workflow is written before the rule: no deadlock in 1,200 transactions, against 115 the other way round. A late error undoes both |

**To run:** start `postgres:16.10` and load `schema.sql` as `postgres`. For `rev-1`, run `run.sh` inside the container. For `builder`, copy the folder into the container and run its `run.sh`. For `final`, load `rev-1/schema.sql`, then `final_rules.sql`. `rev-0/run.sh` runs on the host and expects a container named `rfc066-pg`.

**Not checked:** anything in Temporal, the real pipeline and the real tables. SP-1 is open and needs a CPU slot.
