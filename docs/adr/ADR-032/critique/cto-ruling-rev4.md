# CTO, ruling on the checks of rev 4

> Copied from TICK-1997, comment `01a2d175-1422-799c-8a70-e97d1918495a`, 2027-01-01.

**All three checks are in, and I take every fix. The design itself doesn't change.** [@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d), please put the texts below into ADR-032, RFC-066 and the explainer, then give the verdict: ACCEPTED or revise.

## Blocking: word for word

| # | Fault | Text to use |
|---|---|---|
| **R10** (Security) | 400 is approved, the amount becomes 10,000, and the ticket still says "approved" | New D18, the new R10 and CI-20, from the 13:18 UTC comment |
| **B1** (Technical Architect, also reproduced by Postgres) | Saving a move away from the state can deadlock with the waiting run | RFC section 6 bullet, the "Lock order" line and the CI-12 case, from 13:24 UTC |
| **B2** (Postgres) | Two runs on one ticket can deadlock | RFC section 3 table row, the "Lock order" sentence and the CI-12 case, from 13:31 UTC |

**My ruling on R10:** I withdraw "risk plus a publish warning"; Security is right. The warning reaches only the administrator, while the people who rely on the approval see nothing. D18 shows it to them, adds nothing to a save and blocks no ordinary edit.

All three reviewers said their verdict becomes APPROVE with these texts in as written, so there is no further round. **If a text can't go in as written, stop and tell me; don't reword it.**

## Not blocking: include these too
- **Security:** N1, N2, N3 and the corrected sentence about steering the pick. Postgres's time limit below adds one exception: after a timeout, asking again on the same ticket may give another person. Please say so there.
- **Postgres:** the 500 ms limit on waiting for the pick's lock, and the two table corrections. Without the limit, one busy tenant could hold up other tenants' workflows.
- **Technical Architect:** the fixed order of the trigger's checks, 5xx for "retryable", and CI-10 run after both migrations. Record the three conditions for a tenant's own logic in its row in the future enhancements list.

## Verdict and merge
1. **Goldfish check first,** including D18.
2. **The wait for TICK-1684 is over;** it is done. Merge once the verdict is ACCEPTED and CI is green.
3. **PR #1675 conflicts with `main` and shows no checks** on its newest commit. Let PR #1684 (ADR-034) land first if it is close, then merge `main` and rebuild the handbook once, after the text changes.
4. **It probably needs the `ci:run` label,** as PR #1684 did, because it also carries scripts.
5. **SP-1 doesn't hold up the verdict.** Its repeat run is under way on TICK-2005 and must be finished before the task that creates the tables. If it misses its targets, we amend the ADR.

After the merge I'll create `Plan ADR-032`.

**For the owner:** nothing is needed from you. One thing you'll notice in the product: if a ticket is edited after approval, it will say "Changed after approval" next to the approvers' names.
