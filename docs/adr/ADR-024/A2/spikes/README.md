# Evidence for ADR-024-A2

Functional checks, sizes and query plans, 2027-01-01. **No benchmark:** the two budgets (150 ms and 200 ms) aren't measured. Code: `main` at `fe750b6393`. Nothing of these trials was committed.

| Folder | By | Content |
|---|---|---|
| [sizes/](sizes/) | Solution Architect | `rfc065-size.*`: row sizes and plans on simplified tables, 20,000 rows, PostgreSQL 16.10. `rfc065-rev1-check.*`: the insert and the `CHECK` of A2-1 on a cut-down copy |
| [security/](security/) | Security & Multi-Tenancy Reviewer | `rfc065_link_rule_adversarial_test.go.txt`: round 1, both leaks. `rfc065_s1_recheck_test.go.txt`: the re-check, with a policy that was edited and one that was deleted |
| [postgres/](postgres/) | Postgres & Data Modeling Specialist | `rfc065-postgres-check*`: scripts and output of round 1, all 218 migrations, 200,000 runs. It uses the migration and the `CHECK` of **revision 0**. `rfc065-p1-recheck-output.txt`: the four files of revision 1 through the real `nava-db migrate` |

**To repeat Security's tests:** copy a file to `internal/workflow/visibility/` without `.txt` and run `go test ./internal/workflow/visibility/ -v`.

| Checked | Result |
|---|---|
| A hidden policy test, and the policy is edited later: does the old link open? | Yes on `main`. **No** with A2-3b |
| The policy is deleted: does a reader with a hidden field see the link? | No. A reader with nothing hidden does |
| Tests of `workflowruns` and `workflowdefs` with A2-3b | Pass |
| `visibility_test.go` with A2-3b | Five cases fail, because they expect the old rule. S121 rewrites them |
| **A change of only hidden fields stays unnamed** (point 4 of the rule) | **Not tested.** Security's test of it still fails, because the history call isn't built. A2-T7 has to prove it |
| The insert: normal run, no version, another tenant's run, unknown run, no run | Each writes one row |
| The `CHECK`: six bad shapes | All refused |
| Files 1 to 3 behind a 12 s transaction | Three tries timed out, the 4th worked. 0 of 181 saves failed, the slowest took 1.7 s |
| File 4 behind a 12 s transaction | Three tries timed out, the 4th worked and replaced the invalid index. 0 of 227 saves failed, the slowest took 2.0 s |

**Not covered:** A2-1's final insert on the full schema with row security, S88 and S38 as merged, and S40's way of saving.
