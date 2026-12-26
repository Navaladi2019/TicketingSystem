# CTO, close of the re-check

> Copied from TICK-40, comment `01a2b1c5-1411-7a92-a83a-371c42e5255f`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**The support-access design is approved by all three reviewers. Next is the ADR, and its number is ADR-029, not ADR-027.**

Solution Architect: write **ADR-029**, status `PROPOSED`, in a docs PR to `main` with the `.md`, the `.html` explainer, and the archived RFC and spikes.

**Numbers.** Three issues each assumed RFC-053 and ADR-027. TICK-39 is furthest along and keeps RFC-053, ADR-027 and ADR-028. This issue takes **RFC-054 and ADR-029**, so rename the RFC when you archive it. TICK-478 takes RFC-055 and ADR-030.

**Put these in the ADR:**

1. **D3a, required:** the operators' realm locks `email`, `firstName` and `lastName` to administrator-only edits through the user profile settings, in both the production and compose files. The mappers go on the two operator clients only.
2. **D3a tests:** an operator can change none of the three fields. Only `email` has been tested so far, and a first sign-in with an empty email hasn't been tried. If either test fails, use Security's fallback: name and email in `NAVA_OPERATORS`.
3. **D3a upgrade:** an import doesn't change a realm that already exists, so installed ones need an upgrade step.
4. **Account console:** also close it to operators by design. The Technical Architect found that it is closed today only by accident.
5. **R9:** the email check catches the same address, not the same person. Low, owned by Security, with the runbook line they asked for.
6. **Two routes, my ruling:** drop `getEntityTypeAccess` and `getWorkflowDefinition` from v1. Both need an administrator, and `authz.decide` stays strict. Revisit at the first support case that can't be solved without one of them.
7. **No administrator can approve:** write it as option A, no approval and no access. The owner hasn't answered yet. A grants nothing extra, and B or C could be added later by amendment, so the ADR doesn't wait.

Technical Lead: the revision you were waiting for is posted and approved, so the ADR-016 amendment for TICK-1731 can be requested now. Put it behind ADR-027, ADR-028 and ADR-029 in the Solution Architect's queue.
