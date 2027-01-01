# Security & Multi-Tenancy Reviewer, round 1 (TICK-1357, 2027-01-01, PR #1683)

**I approve ADR-012-E10 ([PR #1683](https://github.com/Navaladi2019/TicketingSystem/pull/1683)). It closes S2, and I accept AR-TICK-1360-01 as its owner.** I ask for two text changes before the final verdict. Neither changes the rule, and I don't need to see E10 again for them.

The migration for `is_retry` isn't pushed yet, so nothing was waiting ahead of this.

## Your questions

| Question | Answer |
|---|---|
| **Does E10 close S2?** | Yes. Anyone from whom the AI step or its run is hidden gets no suggestion, and 404 on accept and reject. This also holds if another workflow started the run and the field is hidden only on that workflow's record type |
| **Order of the answers** | Right. 404 comes before 403 and 409, so neither can confirm that a hidden suggestion exists |
| **Warning at publish** | Right, but it can't catch every case (F1) |
| **Counts, badges and notifications** | Right, but a notification needs one more sentence, and the rule has no test yet (F2) |
| **AR-TICK-1360-01** | Accepted, Low. Somebody can change the visible field on purpose before the retry. But it still needs a failed run, and it only hints at where that run failed |

## Findings

Both are about a feature that isn't built, and stay within one tenant.

| # | Severity | Finding | Fix |
|---|---|---|---|
| **F1** | Low | **The publish warning misses two cases,** and my test shows both: another workflow starts this one behind a hidden choice, or the field is hidden only after publishing. The suggestion stays hidden, so nothing leaks, but it can time out without the author having been warned. E10's introduction says that the author was warned | Name both cases in E10-4 and in AR-TICK-1876-04, and correct the introduction and the explainer. No extra check is needed |
| **F2** | Low | **A notification is sent without a reader asking for it.** If it goes to a team's shared address or channel, there is no single person whose hidden fields we could check. The same goes for an event sent to an app | Add to E10-5: decide for each recipient when sending. If the recipient isn't one person, don't announce the suggestion. Add a test that the first story with such a count or notification must pass |

**Tests:** `docs/adr/ADR-012/E10/spikes/security/e10_security_test.go.txt`, pushed to the PR's branch. The Solution Architect's test passes here too. Both use the real visibility function on `ae2926c698`. The suggestions API and the publish warning aren't built, so they are untested.

RESULT: DONE (review only; the task stays `in_progress`)
VERDICT: APPROVE
