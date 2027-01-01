# Can the AI run API tell what the run page hides? (ADR-012-E9)

A functional check, not a benchmark. Code: `ae2926c698` (PR #1673, `main` with S88 plus the AI step's definition), Windows, 2027-01-01. No database: the runs and log rows are made in the test, in the form that `internal/workflow/interp` and `internal/workerguard` write them (a walk that fails stores the step where it began, and no log row).

| File | Content |
|---|---|
| [e9_test.go.txt](e9_test.go.txt) | The test. It has its own small function for the level, because TICK-1357 hasn't built the real one |
| [output.txt](output.txt) | Its output |
| [security/e9_security_test.go.txt](security/e9_security_test.go.txt) | The Security & Multi-Tenancy Reviewer's tests: random workflows for E9-2, and a workflow started by a retried run |

**To repeat:** copy the test to `internal/workflowruns/` without `.txt` and run `go test ./internal/workflowruns -run 'TestE9$' -v`.

| Checked, for a reader from whom field `b` is hidden | Result |
|---|---|
| Two failed runs, one that failed deciding on `b` and one that failed behind it: same page? | Yes |
| Their retries: can the AI run API tell the two apart without E9-1? | **Yes: level 2 for one, 404 for the other** |
| The same with E9-1 | No: 404 for both |
| A reader from whom nothing is hidden, a retried run | Level 3, as before |
| A first run that reached the AI step: open, stopped, finished, failed on leaving the step, failed later after `on_rejected` | Level 2 in all five |
| Every way from the start to a step that is shown to this reader: does one pass a hidden choice? | No |

**Not covered:** the real API and database, and the column `is_retry`. None of them is built.
