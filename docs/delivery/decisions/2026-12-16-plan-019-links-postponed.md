## 2026-12-16: PLAN-019: typed links (S83, S84) are postponed; date starts, actions and rules go ahead
- **Decided by:** vknavaladi on TICK-1583 ("postpone links", option B).
- **Decision:** S83 (TICK-1572) and S84 (TICK-1573) are parked. S77 to S82 keep their order. The speed test of the links part of ADR-019-A2 (TICK-1592) isn't run. The owner accepts SP-2's least-busy misses: about 65 ms p95 for a team of 10, and 54.3 ms for a team of 50 at the large tenant, against a limit of 50 ms.
- **Deferred:** link types, link edits in actions, conditions on linked records, and the total limit on links one condition may read. Trigger: a customer needs a rule that a field on the record can't handle. Before S83 starts, the links part of ADR-019-A2 must pass its speed test and the owner must accept a total limit. Owner: the Technical Lead.
- **Until then:** today's plain `relates_to` links stay, and an administrator puts the fact a rule needs in a field on the record.
- **Dissent:** none.
