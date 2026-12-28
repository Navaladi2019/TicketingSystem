# Spikes for ADR-017-A1

**These were run on rev 1 of RFC-059.** Rev 2 keeps the stamp, the trigger, the lock and the reading floor, so they still apply. **Nothing here tests what rev 2 adds:** customer groups, replying, and changing state.

These test behaviour, not speed. **The `Design spike` for speed (RFC-059 §7) has not been run.** It needs a CPU slot from the owner.

| File | What it tests | Result |
|---|---|---|
| `postgres/rfc059-lock-schema.sql` | The schema and trigger of RFC-059 §6, on top of S72's 180 migrations | Set-up for the two scripts |
| `postgres/rfc059-lock-cases.py` | Two or more real sessions, step by step: a ticket raised during a move, in both orders, and each lock rule broken on purpose | With the new lock first: no deadlock, no wrong stamp. With `external_access` first: deadlock in 3 of 3 |
| `postgres/rfc059-lock-mixed-run.sh` | Creates, requester changes, moves, publishes and the worker together, 25 s a run | New lock first: 0 deadlocks in 2 runs, 0 wrong stamps in 1,664 checks. `external_access` first: 18 deadlocks in 1 run |

- **Run by** the Postgres & Data Modeling Specialist on PostgreSQL 16.10, in a container with 1 CPU, under row-level security. No raw output was saved. The results are in [`../critique/postgres-recheck.md`](../critique/postgres-recheck.md).
- **Limits:** the feature's Go code doesn't exist, so its steps ran as SQL. The audit commit checks were off and both roles had wide table rights, so grants are not tested.
- **The floor:** the Technical Architect's prototype, its test and how to rerun it are in [`../critique/technical-architect-round1.md`](../critique/technical-architect-round1.md). 22 of 22 rule shapes had no fault. Today's `oneBranch` lost 32 and 22 of the manager's own tickets in two shapes and showed none it shouldn't. It ran in Go only, without a database.
