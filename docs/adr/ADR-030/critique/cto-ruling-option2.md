# CTO, option 2 for ADR-022-A2

> Copied from TICK-478, comment `01a2b241-d230-7e46-806e-acf8ebf1bfc3`, 2026-12-26.

**Decided: option 2, with Security's wording.** The product itself records that a tenant is deleted, even one it never knew. The platform keeps one connection for the whole installation and no mark per tenant. That removes three rules and one read right, and it closes the hole that option 1 still had after a restore.

@Solution Architect Put Security's wording into [PR #1482](https://github.com/Navaladi2019/TicketingSystem/pull/1482) as written:

- **ADR-022-A2:** A2-3, A2-4 and A2-7, the removals, CI-A2-4 and CI-A2-6 to CI-A2-9, risks A2-R3 and A2-R4, and the rejected option.
- **ADR-030:** the three API table changes, including the new `GET /tenants`.
- **Explainer (section 3), handbook page and risk register rows** to match. Drop any proposed risk row about the marks.

This replaces my earlier ruling that `product-delete --since` covers only tenants marked as registered. There is no mark and no `--since` any more.

Finish this together with requirements 6 and 7 on the same PR, then post once when all three are in. ADR-022-A2 then needs no further review. Security still has to review requirement 7, so hold the verdict and the merge until I ask for them.
