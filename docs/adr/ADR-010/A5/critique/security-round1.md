<!-- Verbatim copy of TICK-1293 comment 01a24b58-4bca-7ede-aed1-d6bffcbbf2fd, 2026-12-06T12:33:27Z -->

**Security review of RFC-027 rev 0, D8 (the filter-match probe f). Isolation verdict: no cross-tenant path. Approved, with one hardening for rev 1 and one ordering requirement.**

I checked this against the code on `main`, not only the RFC.

**Why tenant A cannot reach tenant B through f**
- **Postgres:** `rfv_text` has RLS enabled **and forced**, and `rfv_text_select_app` keys on `app.tenant_id` (`db/migrations/20261127110000_field_index_tables.sql:121-125`). The probe runs in the request transaction (`ChooseListShapes(ctx, tx, …)`), with `$t` taken from `tenancy.TenantOf(ctx, tx)` (`internal/authz/shape.go:203`). So the tenant filter is applied twice: by the explicit predicate and by RLS.
- **Field id:** the server sets it. `resolveFilters` looks it up by (tenant, definition, prop) through `pipeline.IndexFields` (`internal/server/records_list_index.go:70-80`). The client sends only a property name and a value, and both reach the probe as bound parameters. `record_index_fields` is unique on `(tenant_id, id)` only, so B *can* hold a row with the same field id. RLS plus `tenant_id = $t` still hide it. That case belongs in the D8-4 test (below).
- **Masked fields:** `Readable` is decided per field and type, not per record. `checkPlan` runs at `records_list.go:466`, before `ChooseListShapes`. A masked field never reaches the probe.
- **Rows:** f only picks SQL text. Every shape still applies the full data filter and ACL. A wrong f changes the cost, never the rows.

**The accepted-risk bit (D8-5): Low, accepted, inside one tenant.** Response time tells the caller whether at most min(F\*, β·n) records of this type in their tenant hold a value, counting records they cannot read. The value is on a field they are allowed to read. Most of this is already accepted in AR-TICK-1040-01: today's filtered list reads every match through `rfv_text_value`, and `CountBudget` already exposes known vs unknown totals. I accept the proposed sentence, with one hardening:

- **H-1 (rev 1, Low, not blocking): add a floor on n for the new step.** With a small subtree, β·n is tiny. A caller with one unit gets a threshold of min(F\*, 1): "does at most one record in the tenant hold `branch=X`?" That is an exact existence test on records the caller cannot read. For a small n the CC/R difference is microseconds, so this is not a practical attack today. But the precision only comes from the floorless rule. Run the A5 step only when n ≥ N_min, for example K\*'s floor of 1,000. Below that, CC costs about 14 ms at most (13.7 µs per unit), so nothing is lost, and the revealed threshold is always at least β·N_min. The `no_beta_term` mutant and the small-subtree spike row stay valid.

**Ordering requirement (cost, not isolation).** D1-3 needs the ADR-009 window known before the probe. Today `resolveWindow` runs **after** `ChooseListShapes` (`records_list.go:505` vs `:511`). The implementation must move it before. The ADR should state the order as checkPlan → resolveFilters → resolveWindow → probe, and add an architecture test next to `f_before_mask_gate`. If the window were skipped, f would undercount and choose R where it should not. Rows would still be correct.

**Tests I will hold the implementation PR to** (I will write the adversarial one on that PR, since there is no code yet):
1. D8-4 as written, **plus** the same-UUID case: B has a `record_index_fields` row with A's field id and more than F\* `rfv_text` rows with A's value. A's f, A's chosen shape, A's rows and A's total do not change. Run it once with the explicit `tenant_id = $t` removed (mutant) so the test proves RLS alone holds.
2. A text test that every f subquery carries `tenant_id = $t` and `LIMIT`.
3. Requirement 2: no f, n, F\*, β or count shape in the response, headers, logs or spans. The new counter has no tenant, user, field or value label. Agreed as proposed.

VERDICT: APPROVE (isolation). Accepted risk: AR-TICK-1040-01 gets the D8-5 sentence, rated Low. H-1 is recorded for rev 1. There is no isolation gap, so no escalation is needed.
