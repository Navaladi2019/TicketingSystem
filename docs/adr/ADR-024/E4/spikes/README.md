# What the run page gives away (ADR-024-E4)

A functional check of `Reader.Page`, not a benchmark. Code: PR #1606 at `85a5430b2c9`, Go 1.27.5, Windows, 2026-12-30. No database: the runs and log rows are made in the test.

| File | Content |
|---|---|
| [e4_test.go.txt](e4_test.go.txt) | My tests |
| [security_failedrun_test.go.txt](security_failedrun_test.go.txt) | The Security & Multi-Tenancy Reviewer's two tests from TICK-1958, unchanged |
| [security_e4_7_test.go.txt](security_e4_7_test.go.txt) | Security's test of retried runs in every state, from TICK-1963, unchanged. It uses the helpers in `e4_test.go.txt` |
| [trial.patch.txt](trial.patch.txt) | A trial version of E4-1 to E4-4 and E4-7. Not the code to merge |
| [before.output.txt](before.output.txt) | These tests on the PR's code |
| [after.output.txt](after.output.txt) | The package's whole test suite with the trial version |

**To repeat:** copy the three test files to `internal/workflowruns/` without `.txt`, apply the patch, and run `go test ./internal/workflowruns/ -v`.

| Checked | PR's code | With the trial version |
|---|---|---|
| Failed while deciding a hidden choice, after it, and closed by the hourly check on either side: same page? | No | Yes |
| The same with the hidden choice as the first step | No | Yes |
| The code of a failure that can be that of a hidden step | Shown | Not shown |
| A failure at a visible step | Shown | Shown |
| **Retried run:** started at the hidden choice, in the walk before it, after it, and a retry of a retry: same page? | No | Yes |
| **Retried run, finished:** same result? | No | Yes |
| **Retried run, open, failed, stopped or finished,** started at four different steps (Security's test): same page? | No | Yes |
| **Open or stopped run:** stuck at the choice, or past it: same page? | No | **No. Accepted as E4-R1** |

In `after.output.txt`, `TestE4OpenPagesDiffer` therefore fails on purpose. Two cases of the PR's own `TestPageSteps` fail as well: "failed past a hidden choice" and "failed at a hidden choice, before the log had it". They expect the old page. Security named the same two.

**Not covered:** the board and Retry, which aren't built, and a real engine that fails. The test makes the rows that the engine would write.
