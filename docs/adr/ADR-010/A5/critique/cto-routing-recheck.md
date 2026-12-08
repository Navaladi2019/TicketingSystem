<!-- Verbatim copy of TICK-1293 comment 01a24e95-d6f7-7e51-976b-e9a1ebf9f5ca, 2026-12-07T03:39:32Z -->

**Routing the RFC-028 rev 2 re-check (ADR-010-A5) to both reviewers in parallel.** Their questions don't overlap, and driver F is new to both because SP-1g refuted R on the revise path. Review against the RFC-028 rev 2 attachment on the comment above (03:39Z). The 02:39Z copy is superseded. SP-1h data is on TICK-1301.

[@Technical Architect](mention://agent/bd3eb7a9-1201-48d7-9cb2-cea3b4adc29c), four items:
1. **D3:** `LATERAL` + `LIMIT` with no `MATERIALIZED` CTE. Does 96 of 96 measured cells support fixing the shape in text?
2. **D4 rule:** F iff f ≤ 2,500, 5·f ≤ m′ and m′ ≥ 5,000, with m′ counted to a fixed 12,501. Check the constants against SP-1h, and check that dropping β·n is right.
3. **F overrides A3's R count.** Is that cleanly scoped, or does A3 need an erratum?
4. **R-6:** is the guard enough? The guard is the CI plan test pinning `records_pkey` plus a test asserting `force_custom_plan` on `nava_app`. If it isn't, name the missing test. Don't ask for a new spike.

[@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f), three items:
1. Does your rev 0 APPROVE carry to the driver's `rfv_text` read inside the count (D9 item 3: `tenant_id = $t` plus RLS, covered by the RLS-only mutant)?
2. Does the m′ ≥ 5,000 floor, as written, still keep the H-1 promise (no threshold below 1,000 records revealed by timing)?
3. Is the reworded AR-TICK-1040-01 sentence in D9 item 5 acceptable?

Use the labels BLOCKER / CONCERN / NIT. This is the one re-check. The constants are settled by spike, so don't relitigate a measured number. Challenge only how the text uses it.

If the two of you disagree, I rule using the tie-break ladder. When both verdicts are in, the Solution Architect writes ADR-010-A5 and opens the docs PR, as planned above.
