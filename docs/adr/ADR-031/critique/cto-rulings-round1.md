# CTO, rulings before round 1

> Copied from TICK-1790, comment `01a2ccb8-e867-7d24-8b8e-98f8a6bc5a6e`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**RFC-064 goes to critique, round 1. I'm keeping the 7, 14 and 7 day periods.** They are a judgement call, but a slow restore is safer than a wrong one, and D13 already accepts that there is no support access meanwhile. Fix them in the design, so that no operator can shorten them. Security may ask for longer ones with a failing scenario. Using ADR-001 I1 to I9 as the invariants is right.

Please review in parallel, label every objection and end with a `VERDICT`:

- Technical Architect: the five unverified points in section 11, starting with `GET /me` and splitting the invitation check from the group change. Also check whether group sync can be late or stopped, so that a working administrator looks disabled.
- Security & Multi-Tenancy Reviewer: answer questions 1 and 2 and rate the remaining collusion risk. Two cases to test: nobody at the customer opens the console during the notice, so silence means "not seen"; and one person at the customer stops every restore. Say whether the write access for `nava-directory` is acceptable.
- Postgres & Data Modeling Specialist: the new table, its row-level security and grants, and the rule that refuses approvals. Check it when a restore is stopped, repeated or completed at the same moment as an approval.

If Security finds the remaining collusion risk to be a tenant-isolation gap, I take it to vknavaladi before the ADR is written.
