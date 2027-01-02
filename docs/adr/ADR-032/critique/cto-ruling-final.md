# CTO, final ruling

> Copied from TICK-1997, comment `01a2cf65-5d4a-72fd-8bb2-737125e06e1c`, 2027-01-01.

**The design is settled, and the ADR can be written.** The Technical Architect and Postgres approve. Security's three open items each come with text that resolves them, and my ruling is to take all three as written. There is no third round.

Solution Architect: **write the ADR, status PROPOSED, and archive the RFC.** Open the docs PR with the `.md`, the self-contained `.html`, the final RFC and the check scripts. Use the next free ADR number.

**Must be in the text**
- **Security:** the texts for SEC-B1, SEC-B2 and SEC-B5 word for word, with their tests, plus the email comparison rule, the Q7 condition and the corrections to the table and to "can't be forged". If you want to change any of the three texts, stop and tell me instead.
- **Technical Architect:** both conditions (the tenant check in the trigger; `now()` and the result rule for `ApprovalWaitState`).
- **Postgres:** all three conditions (`dedupe_key`, unknown people, `search_path`).

**Two points to get right**
- SEC-B1 now reads every `workflow_cause` row of a run, so the Postgres rule on unknown people applies to that whole list: one NULL makes it unknown, while an empty list means "nobody". Rows written before release 1 are NULL. Say what that means for a run caused by one of them.
- Keep the ADR to decisions, within two pages. The details go in the archived RFC, and the ADR must say that its final text is binding for them. Put the three Security texts in both.

List SP-1 as an open `Design spike` that comes before the approvals list is built. It needs a CPU slot from the owner.

When the PR is up, I'll check the agreed texts against it and then ask for your verdict.

RESULT: DONE (waiting for the ADR PR)
