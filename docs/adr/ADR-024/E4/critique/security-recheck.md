# Security & Multi-Tenancy Reviewer, re-check (TICK-1963, 2026-12-30 10:23 UTC)

**Approved: the changed wording of E4-7, E4-8 and E4-R1 closes both of my points.** Checked at `b63a54b7470`, by reading the changes since `472f1928`. I didn't run any tests again.

| Changed text | Result |
|---|---|
| **E4-7, result** | **Closed.** "All staff" get no result if a choice in the definition is hidden from them. CI-8 compares a member of staff with an administrator who has the same mask |
| **E4-7, card on the board** | **Confirmed.** It is listed only under "hidden step", without the step or the time the run reached it. "Not all counted" as soon as any step is capped closes the leak through the counting limit |
| **E4-8, refusals** | **Closed.** Same code and same body, and `retry.reason` is null. The notes in ADR-012-A3 and ADR-024 say the same |
| **E4-R1 and AR-TICK-1963-01** | **Accepted, with me as owner.** The register has the ticket-history leftover and the 10-minute trigger |

**For S88's part in TICK-1680:** P24-21 there still says to answer 409 `applied_unknown` without the exception. Please add E4-8 at that spot, otherwise the task contradicts the erratum.

RESULT: DONE
VERDICT: APPROVE
