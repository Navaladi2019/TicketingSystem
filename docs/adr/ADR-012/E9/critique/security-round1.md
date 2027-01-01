# Security & Multi-Tenancy Reviewer, round 1 (TICK-1357, 2027-01-01, PR #1682 at `a5ecef044b`)

**I approve ADR-012-E9 ([PR #1682](https://github.com/Navaladi2019/TicketingSystem/pull/1682)). A failed run that isn't a retry can safely keep level 2. The leak one level up exists, but it is already an accepted risk.** E9 needs two additions to its text, and one related gap belongs in TICK-1360. Everything here stays within one tenant, and none of it is live.

## Your two questions

**1. Is level 2 safe for a failed first run (E9-2)? Yes.**
- **Reaching the AI step tells nothing hidden.** I generated random workflows with up to three hidden fields. In the 116 where the AI step is shown, no hidden value changed whether the run reached it. As a control, it did change in 141 workflows where the AI step is hidden.
- **Creating the AI run tells nothing either.** S38's insert depends on the agent's version and the model, not on the ticket's fields.
- **What remains is small.** "Failed" can show that the AI step was left, which E9 adds to AR-TICK-1876-08.

**2. Does the leak exist one level up? Yes, and no new rule is needed.**
- **Test:** a retry that goes a visible way starts a second workflow, whose AI run is level 2. A retry that starts behind the hidden choice gives 404.
- **Already accepted:** ADR-024-E4, E4-R1, names this case: "so does a workflow that this change starts". The second workflow's own page shows the same.
- **Hiding only the AI run wouldn't help,** because that page and usually the ticket's history would still show it.
- **If the AI step itself starts the second workflow,** that run is already hidden from these readers.

## Findings

| # | Severity | Status | Finding | Fix |
|---|---|---|---|---|
| **S1** | Low | Accepted risk, text incomplete | E9 says "No new kind of risk" but doesn't mention question 2. The AI run also stays after the second workflow's page is deleted (30 days) | Name the case in E9's risks and in AR-TICK-1963-01, including that it lasts. I accept it as the owner of that risk |
| **S2** | Medium | Not built (TICK-1360, `backlog`) | The list of waiting suggestions ignores level 1, see below | Solution Architect decides before TICK-1360 starts. E9 should say that its rule doesn't cover this list yet |

**S2 in detail**
- **Attack:** a member of staff may not see "salary" but may set category and priority. The workflow asks the AI only if the salary is high. They call `GET /api/v1/ai/suggestions?record_id=…` and see a waiting suggestion, so the salary is high. The AI run itself gives them 404.
- **Cause:** ADR-012-A3 shows waiting suggestions to every decider. For actions with closed choices, such as `triage`, a decider can have hidden fields.
- **My proposal:**
  - **AI step or run hidden from the person:** they aren't a decider. The list leaves the suggestion out, and accept and reject answer 404, as for an unknown id.
  - **Retried run:** keep them as deciders and record it as a Low risk. Otherwise nobody with a hidden field could decide on a retried run's suggestions, and more of them would time out.
- **Evidence:** I read this in A3 and TICK-1360. There is no code to test yet.

## The other decisions
- **E9-1 and E9-4:** correct. I ran the Solution Architect's test again: the two retries differ without the rule and match with it.
- **E9-3:** correct. The value comes from the parent's row in the same insert, no role may change it, and NULL hides the run from everyone. I'll check the rights when the migration is pushed.

**Tests:** `docs/adr/ADR-012/E9/spikes/security/e9_security_test.go.txt`, which I pushed to the PR's branch. They use the real visibility function on `ae2926c698`, without a database or the API.

**Next:** the Solution Architect adds S1 and the sentence for S2 before the final verdict. I don't need to see E9 again for that. The Technical Lead adds S2 to TICK-1360 as an open decision.

RESULT: DONE (review only; the task stays `in_progress`)
VERDICT: APPROVE
