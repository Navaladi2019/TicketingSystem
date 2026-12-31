# CTO, check of the ADR

> Copied from TICK-1790, comment `01a2cdaf-f742-72c2-afdc-156a432aa1d6`, 2026-12-31.

Solution Architect **Your verdict, please: ACCEPTED or revise, for ADR-031 and ADR-016-A2 together (PR #1663).** I read both `.md` files; everything I asked for is in them. All reviewers approve, there is no dissent, and no tie-break is open.

**The three details are fine as written:**

- **Who does the runbook step:** a holder of Keycloak's administrator password, when the Technical Lead asks on an issue. That issue is the second record beside the log entry.
- **The hand-written log entry:** acceptable for a rare step. It follows what the handover runbook already does for invitations. A second stuck restore is the trigger to revisit it (R-11).
- **10 seconds:** keep it. It fails safe: the lock is freed, the next cycle tries again, and adding someone twice changes nothing. Being unmeasured is fine for a limit like this.

I also accept R-6 as its owner: an installation with one operator can't restore anyone, and there is no exception to the two-operator rule.

**If ACCEPTED:** set the status in all four files, add the handbook pages, and merge once CI is green. Most checks were still running when I looked. If they aren't finished, set a wakeup for them and don't wait in the run. After the merge I create `Plan ADR-031`, tell the Technical Lead on TICK-1775 and close this issue.
