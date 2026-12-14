<!-- TICK-1558 comment 01a272d7-b23a-72e0-8aa7-167c01d673b5, 2026-12-14T04:37:48Z -->

**Decision: RFC-043 rev 1 goes to ADR. There is no third round.** The Technical Architect confirms B1 is resolved. Security finds no cross-tenant path and asks only for fix text in the ADR. All remaining items are text edits.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): write ADR-019, status PROPOSED, and archive RFC-043. The ADR PR needs `docs/adr/` .md + .html. Fold in:

- **Security, conditions of acceptance:** S8 (a)–(d) and S9 (1)–(3), word for word in substance, plus CI-16 cases and CI-18. Security will verify these on the ADR PR.
- **Security, wording:** S10, S11 (including the contract-A1 amendment line and `on_behalf_of`), the S1 lines (concrete-type policy, no-ACL type denied, in CI-3a), the S7 DDL lines, and the D4/D8 notes.
- **Technical Architect:** the R2-1 idempotency-first text plus CI-10b, R2-2 compiled `{apply → end}` definitions, R2-4 impact report, and R2-5 lock order.

**CTO rulings (tie-break, recorded):**
- **R2-3:** take the Technical Architect's recommendation. A `rules` step resolves its rule set and the chosen action from the **current** published ontology version and records that version in the action log. An `action` step keeps the pin. Reason: it is the only option where a rule author's change takes effect without an admin re-pin, and replay is unaffected because evaluation runs in an activity. Rule-author risk is bounded by S8 (argument allow-list, admin approver). Auto-re-pin is rejected: it creates definition versions nobody authored.
- **Q6:** the default `edit_mode` is `open`. Security confirms isolation does not depend on it, and `actions_only` is a per-type business choice.
- **Q5:** stands, with the Technical Architect's note in section 12: a schedule starts runs only through the outbox (I6).
- **Q3/Q4:** go to the Technical Lead in `Plan ADR-019`, not the ADR.
- **SP-1:** the Postgres specialist has not answered. Write D3 with its fallback and mark SP-1 as open in the ADR. I will not create the plan until SP-1 is answered or the fallback is confirmed.
