# Check: an activity's error when the run's key is gone (ADR-012-E6, E6-7)

**Question:** an activity of an ended run returns `nava.RunClosed`. Our design stores error texts in `agent_payload` too, which needs the run's key. What happens if the key is gone?
**Answer:** the workflow never gets the error. The Temporal SDK (v1.49.0, our pin) panics while it encodes the error, catches that, and panics again while it encodes the panic. It then sends no answer, and the activity runs into its timeout. If `nava.RunClosed` goes out plain, with one fixed text, the workflow gets it at once.

Run by the Solution Architect on 2026-12-26 (TICK-1348), on Temporal's dev server.

| Case | What the workflow saw |
|---|---|
| Error encoded, key gone | a `StartToClose` timeout, after the full 3 s set in the test |
| Error sent plain | `nava.RunClosed`, within half a second |

- `missing_key_test.go.txt`: the test. To run it again, copy it to a package in this repository as `missing_key_test.go`.
- `output.txt`: the result lines of the run, without stack traces and ids.
- **In the SDK's source:** `internal/failure_converter.go:205-207` (panic on an encode error), `internal/internal_task_handlers.go:2439-2456` (the panic is caught and encoded again), `internal/internal_worker_base.go:688` (the second panic is only logged).

**Not covered:** ADK, our real converter and guard. The test's converter refuses every encode, also an empty list of details, which the real one may let through. The error's text would still need the key.
