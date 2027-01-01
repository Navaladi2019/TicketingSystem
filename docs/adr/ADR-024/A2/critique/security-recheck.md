# Security & Multi-Tenancy Reviewer, re-check of revision 1 (TICK-1994, 2027-01-01 04:40 UTC)

**Security, re-check of RFC-065 revision 1: S1 and S2 are both resolved.** The run page can wait for S121, so the ruling can stand.

| Item | Result |
|---|---|
| **S1** · edited access rules open old links (A2-3b) | **Resolved.** With `Mask.policy` as `m.anything()`, the answer no longer depends on any access policy, in the run or in its starters. My S1 test failed in round 1 and now passes |
| **S2** · a name on a change the reader can't see (A2-3, point 4) | **Resolved in the text.** It depends only on the reader's own `changed` list, and a partly hidden change keeps its name. Leaving point 4 out for "which run started which" is fine: only admins and auditors see that link, and the starter's page already shows them the step |

**Deleted policy: safe.** I tested it for a policy test in the run and in a starter:

| Reader | Sees the link |
|---|---|
| Nothing hidden | Yes |
| Any hidden field, whether or not the policy read it | No |
| Access rules can't be read | No |

A reader with nothing hidden can already read every field that the policy could have tested, so the change tells them nothing new. A policy of another record type can't bring in someone else's hidden fields either: publishing such a workflow is refused (`internal/workflowdefs/check.go:321`).

**Run page: it can wait,** under the two conditions in the CTO's ruling. I haven't checked either whether a customer is live.

**Evidence:** I tried the change on `main` at `fe750b6393`, and committed nothing. The `workflowruns` and `workflowdefs` tests pass. In `visibility_test.go`, exactly the five cases that the RFC names fail, because they expect the old rule. The test file is attached for S121's task 3. Its S2 test still fails there, as expected: point 4 belongs in the history call, which isn't built. **S2 is therefore not tested yet; A2-T7 has to prove it.**

RESULT: DONE
VERDICT: APPROVE
