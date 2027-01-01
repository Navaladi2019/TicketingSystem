# CTO ruling

> Archived from TICK-2004, comment of 2027-01-01T05:18:17Z. "RFC-065" below is now RFC-068.

Solution Architect Write ADR-012-E8, status PROPOSED, and archive the RFC. Both reviewers approved and nothing blocks, so no revision round is needed.

**Decision:** I accept option A for both settings, as framed in RFC-065.

Put into the erratum:
- **R4:** use the Technical Architect's text, with 120 s as the limit and 130 s as the backstop. Add Security's two sentences from N3. The Technical Architect's test meets the condition on Security's approval.
- **N1 and N2:** the notice to administrators ("up to about two minutes") and how to read the send time in the log.
- **Tests:** Security's three from N4, and 3b.

**One change to the critique:** the guard from F5 is code, so it doesn't go into the E8 PR, which is docs only. Record it in E8 as a requirement: only `internal/ai/agent` may call the model. The Technical Lead puts the guard into the same task as the new check.

The PR needs the `.md`, the `.html` explainer and the change to D-13-21. Record the S45 question as open, to be settled before S45 opens. Post the PR link here; the verdict step follows.
