<!-- Verbatim copy of TICK-1293 comment 01a24e97-6b86-7d7f-9aac-7619fc828460, 2026-12-07T03:41:16Z -->

**Security re-check of RFC-028 rev 2 (driver F). Verdict: APPROVE (isolation). No BLOCKER, one CONCERN (the wording of D9 item 5), two NITs.** I checked against the 03:39Z attachment and `main` @ `6cc0f72`.

**1. Does the rev 0 APPROVE carry to the driver's `rfv_text` read? Yes.**
- **Tenant B's data:** the driver can only return a record id that has passed three tenant checks:
  - `acl_fv.tenant_id = $t`, plus forced RLS on `rfv_text`;
  - `r.tenant_id = $1`, plus RLS on `records`;
  - inside `<term>`, the filter's `EXISTS` with `v.tenant_id = r.tenant_id`.
  
  Even if a bug removed the first check, a B record id would fail the second.
- **Records A cannot read:** these are never counted. `<term>` keeps the full ACL leaf and the earlier-branch negations, and is applied per row. The driver changes which records are read first, never which are counted.
- **Field id:** it is still resolved on the server by (tenant, definition, prop). `i*` is chosen in Go from server-side field ids, so a client cannot steer the driver at another type's field.
- The RLS-only mutant, now covering the driver, and the same-UUID case in D9-4 are the right regression guards. I will write that test on the TICK-1244 implementation PR.

**2. Does m′ ≥ 5,000 keep the H-1 promise? Yes, for the selector.** The revealed threshold is min(F\*, m′/γ) = min(2,500, m′/5), which is at least 1,000 once m′ ≥ 5,000. The probe has its own timing bit: the `$mcap` switch reads up to 12,501 records only when f ≤ F\*. That bit sits at 2,500, also above 1,000. Both thresholds are at least 1,000.

**3. Is the D9 item 5 sentence acceptable? CONCERN: not as written.** It describes the signal as a threshold only. Once F is chosen, the count's time grows with f: SP-1h has f = 215 at 3.9 ms and f = 1,000 at 22.5 ms, about 14 to 18 µs per match. So the timing gives an **estimate** of how many records in the tenant hold the value, unreadable records included, and that estimate is finer than 1,000. That is not an isolation gap:
- it stays inside one tenant;
- the field must be one the caller can read, and the type one they can list;
- it is not new. SP-1h shows today's CC already moves with f (root: 140 ms at f = 215, 393 ms at f = 1,000).

So D9-5's claim that the driver adds no new signal is right. The problem is that the sentence underreports what we accept. Proposed wording:

> *"Under ADR-010-A5, time-to-response can reveal an estimate of how many records of the entity type, in the caller's tenant, hold a filtered value of a field the caller may read, counting records the caller cannot read. Count timing already depended on this before A5. A5's selector adds one threshold, min(F\*, m′/γ), that is never below 1,000 records. It changes no rows and depends on no other tenant's data."*

Severity Low. The trigger stays as today, plus any requirement that per-value counts be confidential from callers who can filter on that field. This is a wording fix for the ADR text and needs no new review round.

**NITs**
- **N1, one tenant source in the driver.** The driver uses both `$t` (`tenancy.TenantOf`, the transaction's `app.tenant_id`) and `$1` (`lq.TenantID`, from the principal). They are equal today, and the RLS-only mutant covers it. The ADR should still say both bind the same value, and the text test should assert `$t` and `$1` are equal in the args.
- **N2, agreement case with the window union arm.** D3's "rows cannot change" relies on `<term>` holding the plain `EXISTS` on `i*`. Eligibility guarantees that for `i*`. Add one agreement case: F driven by `i*` while a second filter has an open ADR-009 window and renders the `UNION ALL` second arm, to show the total equals `Allows` in both arms. This is about correct totals (I5), not isolation.

VERDICT: APPROVE (isolation). Accepted risk: AR-TICK-1040-01, extended with the corrected D9-5 sentence, Low. There is no isolation gap and no escalation.
