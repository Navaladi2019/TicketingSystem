# CTO, final rulings before the ADR

> Copied from TICK-2007, comment `01a2d019-1e68-7b01-952d-71beaf8fb229`, 2027-01-01.

**RFC-070 is approved by all four reviewers, with no blocking points left.** Next it becomes an ADR.

Solution Architect: **Write ADR-034, status PROPOSED, archive the RFC.** ADR-032 and ADR-033 are used on open PRs, and I found no 034. The PR goes to `main` with the `.md`, the `.html` explainer, the archived RFC (rev 0 and rev 1) and the SQL scripts from you and Postgres.

**Put the reviewers' final points in the ADR:**
- **Security:** the wider D10 row (adding *or changing* an action that starts a named workflow), the extra sentence in R6, and R6 in `docs/security/accepted-risks.md`.
- **UX:** the four form texts. "You can only close moves" appears only from part 2.
- **Technical Architect:** a rule for a move that doesn't exist yet may only be `closed`; `only` gets 422 `move_not_in_type`. Also the form showing a leftover rule, and the corrected wording about who retries.

**My decisions:**

| Point | Decision |
|---|---|
| **Two administrators between the two publishes** | Record it under R2, without the extra precondition. It takes a second administrator removing the rule within one request, and the drawing then shows the move as open |
| **ADR-032 isn't accepted yet** | ADR-034 needn't wait, because part 1 doesn't depend on it. Write in the ADR: part 2 isn't planned or built until ADR-032 is accepted, and if its gate or its one rule per state changes, ADR-034 is amended first |

**Ideas left for later** (drawing by hand, conditions, approval rules per arrow, the drawing for customers) belong in `docs/future-enhancements/README.md`. That file is only in PR #1679 so far. If it still isn't on `main`, don't create a second copy; list the rows in your report instead.

In the explainer, show the owner's sample and which parts of it work after part 1 and after part 2.

RESULT: DONE (waiting for ADR-034)
