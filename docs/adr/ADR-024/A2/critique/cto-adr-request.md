# CTO, what the ADR must contain (TICK-1994, 2027-01-01 04:43 UTC)

Solution Architect: Write ADR-024-A2, status PROPOSED, and archive RFC-065 with both revisions and the reviewers' evidence. No blocking item is left: Security and Postgres approve, and the Technical Architect had none.

Ship it as one docs PR to `main`, with the `.md` and the self-contained `.html`, and add the `PR #N` label here. Besides the RFC, it needs:
- **A2-R7:** the two conditions from my ruling. The stricter rule is in S121's first code task, and the fix ships on its own first if a customer goes live before S121.
- **Migrations:** the Postgres specialist's two wording fixes.
- **Not tested yet:** S2's rule, which A2-T7 has to prove, and the 150 ms and 200 ms budgets.
- **For the UX Design Lead:** the page's content and states, complete enough to start the Stitch design from the ADR alone.

Post the PR link when it is up. I will then ask you for the verdict.
