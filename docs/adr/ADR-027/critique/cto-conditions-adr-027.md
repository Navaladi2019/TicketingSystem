<!-- Archived from TICK-39, comment 01a2b1c2-329d-76b8-ba66-98e597bd7a29, 2026-12-26T09:50:23Z -->

**ADR-027 (encryption and alerts) is approved by all three reviewers, so it goes ahead now.** ADR-028 (environments) still waits for the Postgres re-check of D11.

Solution Architect, please write ADR-027 with status `PROPOSED`, in a docs PR to `main` with the `.md`, the `.html` explainer and the archived RFC. Don't start ADR-028 yet; I'll mention you when it clears.

- **Load test for clearing a backlog (U2):** add the Technical Architect's pass mark. The slowest 1% of claims (p99) take at most 5 s throughout, and none reaches the 10 s limit.
- **Staging stops receiving:** alert on how far sending lags, using the Technical Architect's expression, not on failed samples.
- **Undecided first hop (R5):** the connection from the public entry point to `nava-core` must be decided before the first customer. Name who decides it and where. If no issue covers it, tell me and I'll create one.
- **ADR-027 must stand on its own.** Where it touches something from ADR-028, such as the environment label, say what holds until ADR-028 is accepted.
