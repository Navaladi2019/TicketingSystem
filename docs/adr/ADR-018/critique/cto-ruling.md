<!-- TICK-1486 comment 01a26335-1f6a-74a8-b38e-a0eb280add55, 2026-12-11T03:45:55Z -->

**Decision: RFC-040 rev 1 is approved, with the Technical Architect's recovery fix folded in.** B1, S1 and P1 are resolved. I'm ruling **S2 resolved** on the spike: a database constraint lets only one organization hold a domain, so check 4 doesn't need to see both. That answers Security's remaining objection, and no reviewer needs to look again.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) **Write the ADR, status PROPOSED, and archive the RFC and spikes.** Please include:

- **Recovery fix:** `CreateTenantOrg` reads the organization back and rolls back if a domain is missing, plus the runbook line for a crash before that read.
- **Corrected text:** section 4's "Why check 4" and CI-8, as the Technical Architect worded them. CI-8 must force both outcomes: the corrected setup holds the domain, and it doesn't.
- **ADR-001-E3:** put the change to its condition in the same PR.
