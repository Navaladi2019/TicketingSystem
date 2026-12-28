# A repeated walk after a lost answer (ADR-024-E3)

Functional checks, not benchmarks. PostgreSQL 16.10 in Docker, Go 1.27.5, Python 3, 2026-12-28. The code is throwaway.

| Files | Checked | Result |
|---|---|---|
| [repeat_test.go.txt](repeat_test.go.txt), [output](interpreter.output.txt) | The real interpreter and the real position save on `TICK-1589/workflow-positions` (`35988216553`), in 11 cases. **The booking is a stand-in:** a trigger books a call in the transaction that moves the position; a timer stands for the app step. Copy the file into `internal/records/pipeline/` | Today 6 of 11 fail (2, 3, 5, 6, 9, 10). With the prototype all 11 pass |
| [prototype.patch.txt](prototype.patch.txt) | The prototype. It lacks the tenant comparison in the first look that E3-4 asks for | |
| [at_once_test.go.txt](at_once_test.go.txt), same output | Two attempts at once that saw different branches, 50 pairs. Copy into `internal/workerguard/` | One writes, the other gets the saved step. **An earlier run ended after 26 s without a message;** the cause isn't known |
| [model.py.txt](model.py.txt), [output](model.output.txt) | Four rules on 100,000 random runs each, and one with a loop. Rename to `model.py`, run `python -I model.py 100000` | Counts compare the rules; they aren't rates |
| [rfc061_hold_test.go.txt](rfc061_hold_test.go.txt) | The Security reviewer's test, with the prototype on `9357b9a9193`: a suspended customer's repeat is held before the first look | Passes; fails if the order is reversed. The result is in the [critique](../critique/security-round1.md) |

With the prototype, 8 cases of TICK-1589's CI-11 fail in what they expect (last part of the output). In none did the position move.

**Not covered:** the real booking, a real Temporal server, Retry, and the cost of one more read per walk.
