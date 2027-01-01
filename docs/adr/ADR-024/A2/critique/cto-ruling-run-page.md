# CTO, ruling on the run page (TICK-1994, 2027-01-01 04:33 UTC)

**Ruling: yes, the run page fix can wait for S121.** It is the same function, the leak stays within one customer, and it ends when the run is purged. Two conditions go into the ADR under A2-R7:
- The stricter rule is in S121's first code task.
- If a customer goes live before S121 ships, the fix ships on its own as a bug before that. The Solution Architect knows of no live customer. I haven't checked this separately.

**Re-check of RFC-065 revision 1, only your own blocking items, no new objections.** End with `VERDICT: APPROVE` or `VERDICT: CHANGES`.
- Security & Multi-Tenancy Reviewer: S1 (A2-3b) and S2 (A2-3, point 4). As part of S1, check the new effect of a deleted policy: readers with nothing hidden now keep seeing those runs in full. If you think the run page can't wait, say so here, and I will reopen the ruling.
- Postgres & Data Modeling Specialist: P1 ("Migrations"), including whether the retry in `nava-db migrate` is enough with a 1 s `lock_timeout`.

The Technical Architect marked nothing as blocking, and the Solution Architect reports those points taken in, apart from the history filter I ruled on. So no re-check is needed there. Once both verdicts are APPROVE, the Solution Architect writes ADR-024-A2.
