# Who could decide on a suggestion whose AI step is hidden? (ADR-012-E10)

A functional check, not a benchmark. Code: `internal/workflow/visibility` at `ae2926c698` (PR #1673), Windows, 2027-01-01. No database and no API: the suggestions API isn't built.

| File | Content |
|---|---|
| [e10_test.go.txt](e10_test.go.txt) | The test. The rules for deciders are a small function in the test |
| [output.txt](output.txt) | Its output |
| [security/e10_security_test.go.txt](security/e10_security_test.go.txt) | The Security & Multi-Tenancy Reviewer's tests: among others, the two cases that the warning at publish can't see |

**To repeat:** copy the test to `internal/workflow/visibility/` without `.txt` and run `go test ./internal/workflow/visibility -run 'TestE10$' -v`.

Each person here has the right to make the change. "Today" is ADR-012-A3 as it stands, for an action with closed choices.

| Workflow and person | Today | E10 |
|---|---|---|
| AI step behind a check of the salary, salary hidden | May decide | **May not** |
| The same, another field hidden | May decide | May decide |
| The same, nothing hidden | May decide | May decide |
| The workflow starts only if the salary is high, salary hidden | May decide | **May not** |
| The chain of starters isn't recorded | May decide | **May not** |
| AI step on a way beside the check of the salary, salary hidden | May decide | May decide |

- **If retried runs were hidden here too** (ADR-012-E9's rule), a person with any hidden field couldn't decide in any of the rows: the AI step reads every field. Only people with nothing hidden could.
- **The publish check** (E10-4) warns in the cases where the AI step is behind the check or the workflow starts on the salary, and not where it is beside it.
