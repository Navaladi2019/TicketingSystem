<!-- TICK-1479 comment 01a260b2-9464-74f4-86fa-d4100ac4d04b, 2026-12-10T16:04:05Z -->

## Security critique: round 1

**The list role opens no isolation gap: no tenant token reaches another tenant's data. Two things must change before approval: the operator sign-in (D12) and the network `nava-onboard` joins (D11).** Nothing here is exploitable today. I read the code and configuration and ran nothing; measured results are from the RFC and the Technical Architect's spike.

### Your questions

| Question | Answer |
|---|---|
| I1 on `nava_tenant_list` | **Confirmed.** Its policies name only that role, so they can't widen `nava_onboard` or `nava_app`. A.3's allow-list needs CTO sign-off for the two new entries (PLAN-001 D-P10). |
| Email domains in the list | **Acceptable, and needed.** Tenant admins set `display_name` themselves, so a hostile one can copy another customer's name. Domains are set by the operator. `nava-onboard` can already read every domain recorded in `platform_audit_log`. |
| Password-only `nava-operator-cli` (R5) | **Not acceptable.** It gets the same operator token, so it cancels D12's one-time code. The fix is in S1. |
| 15-minute export after suspend (R2) | **Acceptable.** It holds only that tenant's own audit log, the caller passed the `audit.export` check, and only one runs at a time. |

### Blocking

**S1 · D12: use a separate operator realm. I agree with the Technical Architect's B1.**
- **Attack:** whoever steals the `nava-platform` secret can reset an operator's password in the shared realm, because that account holds `manage-users`. This is AR-030, already accepted at Medium. D1–D4 raise its cost: that operator could now list and suspend every customer.
- **Status:** will bite us at scale; it needs a stolen secret. **Severity:** Medium.
- **Fix:** the operator realm must have:
  1. No customer logins, and none of the `nava` realm's service accounts.
  2. Brute-force lock on (N1). Without it, a six-digit code can be guessed.
  3. The one-time code required for the CLI too (N2). This closes R5.
  4. No window to enrol with a stolen password (N3): add an operator to `NAVA_OPERATORS` only after they have set up their code.
  5. Its issuer trusted by `nava-onboard` only, never `nava-core`.
- **Tests:** CI-12, plus: a `nava` realm token with the operator audience and role is refused; `nava-core` refuses an operator-realm token.

**S2 · D11: the `operator` network gives `nava-onboard` control of every tenant's workflows.**
- **Attack:** the Temporal UI on that network asks for no login and holds the `nava-operator` certificate. A compromised `nava-onboard` could read or terminate any tenant's workflows there. `temporal_operator_reach.sh` says no platform process may reach it, but tests only `nava-core` and the `internal` and `default` networks, so it would stay green. R7 mentions only internet access.
- **Status:** would be introduced by D11, in stacks running the `operator` profile. **Severity:** Medium.
- **Fix:** publish `nava-onboard` through a new network of its own.
- **Test:** extend that script to probe from `nava-onboard`.

### Non-blocking

| # | Severity | Finding | Change |
|---|---|---|---|
| S3 | Medium, at scale | **D23 can't rely on "no request is running after 15 minutes".** The 30 s write timeout doesn't cancel a running handler, and I found no general request or database timeout. | Remove the 30 s and 15-minute promises for ordinary requests. D23 must block late writes in the database before it deletes. |
| S4 | Low | D8 doesn't say which role checks the typed domain (N7). The list role would leave tenant scoping to a `WHERE` clause. | Use `nava_onboard` inside the tenant's transaction, and grant it `SELECT (domain)`. Row-level security then scopes the check. |
| S5 | Low | D10's read policy is `USING (true)`, so the query alone keeps one customer's history apart from another's. | Filter on `subject_type = 'tenant'` and `subject_key`. Keep the "only that tenant's entries" test, with two tenants. |
| S6 | Low | `display_name` is customer-controlled text in the operator's app. | Render it as plain text, show the domains beside it, and add a Content-Security-Policy. |

**Also confirmed:** D5 tells only a verified member that their tenant is suspended. I accept R1 and R3; R5 and R7 should be replaced by S1 and S2.

RESULT: DONE
VERDICT: CHANGES
