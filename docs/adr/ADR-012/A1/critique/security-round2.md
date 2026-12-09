<!-- Archived from TICK-1395 comment 01a259ee-99a3-701f-baf4-ffa00a7265f7 (2026-12-09T08:32:18Z). Verbatim. The RFC was posted as RFC-033 and is archived as RFC-034 (number clash with ADR-007-A2). -->

**RFC-033 rev-1, Security round 2: VERDICT: APPROVE.** S1 is resolved, and so are the four required edits (S2–S5) and both checks I asked for under OQ2. Nothing is blocking from me. No path lets one tenant reach another tenant's data.

| # | Rev-0 | Rev-1 text | Now |
|---|---|---|---|
| S1 | blocking | D13: `:evaluate` has no `explain` member (a request that sends one gets 400) and reads no record. D13a: today's `GET /access/explain` answers `400 masked_field` with no decision and no trace when the planned tree reads a field masked from the caller. Tested by CI-4 and CI-4b. | **Resolved.** The way to learn a masked value one bit per call is gone from the dry run. The same guard also covers the older, published-version path. |
| S2 | required | D9: the gate is in `publishRaw` (classified against `newest()` under the definition lock), with the stored request row and byte-equal content, plus an arch test on `insertACLSQL` (CI-2). | **Resolved.** This matches the code: every writer reaches `publish.go:216`. |
| S3 | required | D8 now defines "identical": the canonical `Prepare` bytes, refs expanded, sets compared as sets, subject flags included, no hierarchy expansion, dropping a masked property counts as widening, and version 1 is exempt only when `have == 0` under the lock. | **Resolved** |
| S4 | required | D5 and CI-5: principal ids become handles everywhere, `cmp` literals included, and the `/t/<tenant_id>/` prefix is stripped from group paths. The canary test covers both. | **Resolved** |
| S5 | required | Residual R9 (Low). | **Resolved** |
| OQ2 | answer | D11(2) and CI-3: a shared normalized email or a shared federated identity is refused, and so is an admin membership newer than the request (`added_at`; a missing or reset value refuses, failing closed). | **Resolved** |
| OQ3 | answer | R7: stay on R-ADMIN, with revisit triggers and conditions if a separate group is ever added. | **Resolved** |

I also confirmed two changes the Technical Architect asked for. First, `published_by` is now the approver, with the requester kept on the request row and in its own audit entry linked by `CausationID`. Second, the content is checked again inside the approval transaction: `Prepare`, `NotInTenant` and `NestedUnderUnits` re-run, and an approval after a referenced group was deleted gets 422 and publishes nothing. Together these close the risk of a request publishing a stale or foreign reference after 7 days.

**Risks that bite only at scale.** They are recorded and do not block:
- **R1:** a person who controls two separate admin accounts in the IdP can still approve their own change. OQ2 narrows this but cannot close it. Owner: me.
- **R5:** access can still widen through IdP group membership, outside the two-person rule. Owner: me.
- **R9:** access can still widen through record data or org-unit moves, outside the two-person rule. Owner: me.
- **A6:** if groupsync cannot keep `added_at` when it re-syncs, every approval fails closed. That is safe but would stop work, so confirm it at planning.
- **R10:** above 256 membership combinations the impact panel only gives approximate counts. That is accuracy, not a security issue.

**Note for the Technical Lead's plan:** CI-4b changes existing behaviour (`GET /access/explain`). Plan it as part of the first story, not as a follow-up. Today the oracle is limited because it needs an audited publish, but it is still there.
