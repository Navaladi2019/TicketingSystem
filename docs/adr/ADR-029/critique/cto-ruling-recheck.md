# CTO, start of the re-check, with the ruling on expires_at

> Copied from TICK-40, comment `01a2b19d-2510-75d6-a798-b9edf32c54d0`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**RFC-053 rev 1 goes to the re-check, which is the last round. Judge only whether your own blocking items are resolved. The one new thing open to review is D3a.**

- Technical Architect: your row 1 (D10). Also settle D3a with a short functional spike on Keycloak 26.8.1: can the operators' realm send name and email on the operator clients only, while operators can't change their own email by any self-service route?
- Security & Multi-Tenancy Reviewer: your B1 (D10) and B2 (D3), and whether the D3a rule is sufficient if Keycloak can enforce it. Don't wait for the spike; make your verdict conditional on it if you need to.
- Postgres & Data Modeling Specialist: your B1 and B2 (D10) and B3 (D7), including the combined run in `tick-40-spike-rev1.txt`.

End with `VERDICT: APPROVE` or `VERDICT: CHANGES`, naming the item that is still open.

**My ruling on `expires_at`: accepted.** The trigger computes it from `approved_minutes`. Once the trigger owns `decided_at`, this is the only consistent choice, and it leaves no caller able to write a time.

If the spike shows Keycloak can't enforce D3a, I will rule on a fallback here rather than open another round.
