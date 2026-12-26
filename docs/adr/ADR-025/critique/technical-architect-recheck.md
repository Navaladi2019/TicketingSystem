<!-- Archived from TICK-703, comment 01a2adb9-1260-7783-b9f4-d2419db67bd0, 2026-12-25T15:01:56Z -->

## Re-check — TA-1 (Technical Architect)

**TA-1 is resolved. VERDICT: APPROVE.**

| Part of TA-1 | Rev 1 | Resolved? |
|---|---|---|
| An empty `app.token_hash` setting on a reused connection matched an empty-hash row in any tenant | D5's lookup policy is removed (§6: "There are no others"). Without the `app.token_hash` setting, the failing scenario cannot happen. The lookup now runs under the normal tenant predicate `NULLIF(current_setting('app.tenant_id', true), '')::uuid`, which already handles `''`. That is the path my spike's T1 and T4 exercised: no tenant set returned 0 rows, and tenant A returned none of B's rows. | Yes, by construction |
| An empty or short hash could be stored | `CHECK (octet_length(token_hash) = 32)` is kept (§6). My run 3 showed that the CHECK refuses it (`23514`). | Yes |
| CI-P4 hid the bug because it ran on a fresh connection | CI-P4 now runs through PgBouncer, on a connection that has just served another tenant, and also tests the 32-byte refusal. | Yes |

**Why D4 doesn't bring the problem back:**
- The tenant id taken from the token reaches the database only through `tenancy.InTenantTx`, whose `tenantID` parameter is a `uuid.UUID` (`internal/tenancy/tenancy.go:100`). So the token text cannot reach the `BEGIN; set_config(...)` string unparsed.
- A relabelled token looks in the wrong tenant and finds no row, because the hash covers the tenant id (D11). The Postgres specialist tested this case.
- The two new purge policies DM-6 signed off read no setting. They are `nava_purge`-only, with `expires_at < now() - interval '24 hours'`, so they cannot match a tenantless request.

**How I checked:** I read rev 1's §6, D4, D5, D11 and CI-P4 against the round 1 spike. Nothing was re-run: the mechanism TA-1 concerned is gone, and what replaced it is the platform's existing tenant predicate.

VERDICT: APPROVE
