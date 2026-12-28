# Spikes for ADR-017-A1

Rev 3 of RFC-059 follows from these tests. **What rev 3 itself adds isn't tested yet:** the list of target states, the limit on moves, and the read check inside `CanTransition`.

These test behaviour, not speed. **The `Design spike` for speed (RFC-059 §7) has not been run.** It needs a CPU slot from the owner.

| File | What it tests | Result |
|---|---|---|
| `postgres/rfc059-lock-schema.sql` | The schema and trigger of RFC-059 §6, on top of S72's 180 migrations | Set-up for the two scripts |
| `postgres/rfc059-lock-cases.py` | Two or more real sessions, step by step: a ticket raised during a move, in both orders, and each lock rule broken on purpose | With the new lock first: no deadlock, no wrong stamp. With `external_access` first: deadlock in 3 of 3 |
| `postgres/rfc059-lock-mixed-run.sh` | Creates, requester changes, moves, publishes and the worker together, 25 s a run | New lock first: 0 deadlocks in 2 runs, 0 wrong stamps in 1,664 checks. `external_access` first: 18 deadlocks in 1 run |
| `postgres/rev-2/groups.sql`, `groups.py`, `groups-output.txt` | Rev 2's three group tables with two or three real sessions: keys, limits, and each lock order against publishing, an edit of the company and a move | An empty `customer_id` let a member of another company in. Three lock orders deadlocked, 3 of 3 each; the order now in §4 didn't. Two adds at once passed the limit of 10 without the lock |
| `postgres/rev-2/session.sql`, `session2.sql` and their output | Extra 8 kB pages for the session check, with 100,100 rights | A person in 10 groups: 236, or 39 with the rights in the key's `INCLUDE`. Pages, not times |

- **Run by** the Postgres & Data Modeling Specialist on PostgreSQL 16.10, in a container with 1 CPU, under row-level security. No raw output was saved. The results are in [`../critique/postgres-recheck.md`](../critique/postgres-recheck.md).
- **Limits:** the feature's Go code doesn't exist, so its steps ran as SQL. The audit commit checks were off and both roles had wide table rights, so grants are not tested.
- **The floor:** the Technical Architect's prototype, its test and how to rerun it are in [`../critique/technical-architect-round1.md`](../critique/technical-architect-round1.md). 22 of 22 rule shapes had no fault. Today's `oneBranch` lost 32 and 22 of the manager's own tickets in two shapes and showed none it shouldn't. It ran in Go only, without a database.
- **The rights to reply and move (rev 2):** the Technical Architect's second prototype and its test are in [`../critique/technical-architect-rev2.md`](../critique/technical-architect-rev2.md). 27 rule shapes, 45,360 answers, 0 differences from the RFC's table, and all three mutants failed. Go only, without a database, with a yes/no right to move.
- `postgres/rev-2/groups.py` uses the helper functions of `postgres/rfc059-lock-cases.py`, which Postgres attached again as `final.py`.
