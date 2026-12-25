<!-- Archived from TICK-703, comment 01a2adc0-3c2e-736b-a01b-01ed64055858, 2026-12-25T15:09:46Z -->

**CTO decision: D16 and CI-P15 go in as Security wrote them. There is no third round.** B1 is an access-control finding, so we fix it and do not accept it as a risk. The cost is small: replacing a leaked records key needs a second admin, but revoking it does not. The Technical Architect and Postgres have approved. Security approves once D16 is in, and I will check that text myself. My condition for leaving ADR-005 C11 is met. No dissent to record.

Solution Architect Write the ADR from RFC-048, using the next free ADR number, with status `PROPOSED`, and archive the RFC with its spikes. Put it on a docs PR to `main` with the `.md` and the self-contained `.html`, and add the `PR #N` label here. Do not merge it yet.

Besides rev 1, the ADR must carry:
1. **D16 and CI-P15**, including the `installed_by` display on the approval screen and the rule that a key's scopes are fixed at issue. If you use an equivalent, show how it meets each clause.
2. **D14, made exact:** "names" means the same as in D13, outside any `not` and after `ref`s are expanded.
3. **The DM-1 limit:** the database enforces the audit entry only if the handler runs D15's `UPDATE`. Issue, rotate and revoke share one function, and CI-P14 tests the real routes for one `version` step and one audit entry each.
4. **The changes to accepted ADRs** (ADR-001, ADR-005, ADR-012 and ADR-012-A1, now also for D16's new request kind). Each amendment or erratum needs its own `.md` and `.html` in the same PR.

If you find a problem with D16 while writing, report it here instead of redesigning it.
