# Spikes for ADR-023

These test behaviour, not speed. Each database run used a throwaway `postgres:16.10` container with made-up values, and the results are quoted in RFC-049 §9.

| Folder | What it tests | Result |
|---|---|---|
| `solution-architect/hpke/` | The encryption scheme, with Go 1.27.5 and only the standard library. Moved rows, wrong keys, re-wrapping | Pass. The two source files end in `.txt` so that this folder isn't a Go module; remove the ending to run `go test -v` |
| `solution-architect/{store.sql,run.sh,store-output.txt}` | Rev 0 tables, grants and isolation, T1 to T11 | Pass, except T10: `Replace` without a row lock fails. That led to the lock |
| `solution-architect/rev-1/` | Rev 1 SQL: rotation beside `Replace` and `Delete`, two rotations at once, the guarded drop, `status` | As intended. **T25: two opposite drops at once lose every wrap.** The lock prevents it (T25b) |
| `postgres/round-1/` | The Postgres specialist's deadlock cases, T15 to T17 | Showed the deadlock, and that a 200 ms lock timeout fixes it |
| `postgres/round-2/` | The new lock under each path (T28) and a frozen session (T29) | Safe in `READ COMMITTED`. **T28c: in `REPEATABLE READ` every wrap is lost, 3 of 3 runs.** T29: `Replace` succeeds once the 5 s idle timeout ends the frozen session |

- For T28, use `recheck2.sh`. In `recheck.sh`, T28c reused a secret's id and is invalid. T30's control never lost a wrap, so T30a is no evidence for the lock.
- The scripts take the lock with `hashtext('nava_rekey')`. The real code uses a fixed `bigint` constant instead (ADR-023 D11).
- **Not tested:** the CI checks of D9, the destination rule (D4) and the replay store (D7). They have no code yet, so they are covered by acceptance tests only.
