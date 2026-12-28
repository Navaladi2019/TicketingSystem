# Late attempts and the booking walk (ADR-024-E2)

Functional checks, not benchmarks. PostgreSQL 16.10 in Docker, Python 3, Go 1.27.5, 2026-12-28. "S" is a step, "P" the step before it, "T" and "F" steps after it. `(10,2)` = scheduled at 10, attempt 2.

| Files | Checked | Result |
|---|---|---|
| [full_row.sql](full_row.sql), [output](full_row.output.txt) | TICK-1589's whole position write; the row compared before and after an accepted late attempt | A, B, C: only `walk_scheduled_at` and `walk_attempt` change, and the next real walk is accepted. D, E: the two variants of residual E2-R1 |
| [model.py](model.py), [output](model.output.txt) | Every order of the clocks, one late attempt at every later point | Part 1: 276 of 2,316 late attempts accepted, 0 move the step. Part 1b: E2-R1. Part 2: four readings of ADR-024-A1's rule |
| [booking.py](booking.py), [output](booking.output.txt) (`python -I booking.py model.py`) | Four conditions for the booking walk, if it saves `run_app` itself (design A) or `on_failed`'s target (design B) | "rev 1" is the condition of E2-3 |
| [booking.sql](booking.sql), [output](booking_sql.output.txt) | The booking walk with stored executions and E2-3's condition | One execution per run in every order; a save of another step is refused |
| [concurrent.sh](concurrent.sh), [output](concurrent.output.txt) | Two booking attempts at once | With `FOR UPDATE`: both accepted, one execution. Without it: the second hits the unique key and fails with an error |
| [rfc060_test.go.txt](rfc060_test.go.txt), [output](interpreter.output.txt) | The real interpreter (commit `f3fc7346c5`; copy the file into `internal/workflow/interp/`) | After a continue-as-new, the first `NextStep` has the same version, record and cause, and starts at the saved step |

**Not covered:** `SavePosition` itself, which isn't written yet; `from_step_id` in the interpreter; the step log; the hourly query of E2-4; a real late commit. Nothing of ADR-024-A1 is built, so its checks test the design.
