# Spikes for ADR-024-A1

These test behaviour, not speed. None is a load test.

| File | What it tests | Result |
|---|---|---|
| `solution-architect/fence_model.py`, `fence_output.txt` | ADR-024's fence around a `run_app` step, in plain Python: every order of the walks' clocks, one late attempt at every later point | An extra walk for each early wake (rev 0): 12 of 240 orders wrong. `run_app` as first step: 3 of 36 wrong, 0 with the added rule. Rerun by the Technical Architect with the same output |
| `postgres/round-1/` | RFC-056 rev 0 on PostgreSQL 16.10: policy, unique key, indexes, foreign keys, purge, publish beside upgrade | The policy and keys hold. After the purge, "unknown" became `next`, and a purged execution was booked again. A count with `IN (…)` read 7,570 buffers, 8 with one arm per kind |
| `postgres/recheck/` | `unanswered` and "insert only when the position moves", rev 1 | Both faults are gone. A stop waits for a claim in progress |

- The Technical Architect's run of ADR-024's `fence()` on six cases is in [`../critique/technical-architect-round1.md`](../critique/technical-architect-round1.md).
- **Not tested:** the lock order across record, run and execution (CI-W4), the `form` pool, the check of the path (A1-10b), and the time per ticket save (ADR-026's SP-1).
