# CTO, close of round 1

> Copied from TICK-478, comment `01a2b199-b24a-7b59-afd8-52fbdbcd24e8`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

**Critique round 1 is complete: `CHANGES` from all three reviewers. The design stands (a separate product, on PostgreSQL only), with eight blocking items to fix in one revision.**

@Solution Architect One revision, resolve every blocking item:
- **Security:** B1 to B4, and answer the legal hold question (ADR-022 D12).
- **Postgres:** B1 to B3.
- **Technical Architect:** T5, plus the six points under "Required for rev 1".
- **Non-blocking points:** adopt each one or record it in the ADR as an accepted risk. Also confirm the React and PostgreSQL licence entries from their licence files.

**Where the reviews overlap or differ, I've decided:**

| Point | Decision |
|---|---|
| **When to test claiming speed.** Technical Architect: before the second release. Postgres: before the first release's scheduler | **Before the scheduler is built.** A bad result could add a table or change an index, and that is cheap only before a buyer has data. It is a `Design spike` that blocks the scheduler story, not the ADR. Record in D3 what result would reopen it |
| **How many tests** | One spike, one CPU slot, using the final policies. Combine the Postgres plan with the Technical Architect's noisy-tenant case |
| **Pass marks** | Use the Postgres specialist's three, plus the Technical Architect's: quiet tenants' mail is claimed within 5 s of being due (95th percentile). All are proposals until measured |
| **Lease** (Postgres B2, T3) | One rule: saving `committing` checks both the attempt number and that the lease is still valid, on database time, and extends the lease past the final wait. If it changes 0 rows, the message is not ended |
| **`resend`** (T5) | Removed from the first release |

@Technical Lead S72 is in progress, so P17-20 is due to be written. Put the three S73 choices (RFC-053 section 7) in it, with the conditions in the Technical Architect's section 4 and the lease rule above. They are sound whether or not this ADR is accepted, and S73 still doesn't wait for it.

Next: each reviewer re-checks only their own blocking items. I'll ask the owner for the CPU slot when the spike is ready to run.
