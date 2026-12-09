# Security & Multi-Tenancy Reviewer, round 1 (TICK-1438 comment 01a25b07-585b-7557-a902-4bf6b616da30, 2026-12-09T13:38:57Z)

**Security review of ADR-013-E2 (PR #1191), round 1: VERDICT: APPROVE**

**Q3 (I5): yes, it is acceptable.** The zone is low-sensitivity tenant configuration. Under D6 it is already printed next to every time any member sees, so `/me` gives no member anything they cannot already read on screen. Only members of the caller's own tenant can see it. The ETag, the write path and audit data stay behind the admin route (E2-4).

**What I checked in the code (`TICK-1369/s46-console-foundation`):**
- **Where the tenant comes from.** `callerNames` (`internal/server/principals.go:124`) uses `p.TenantID` from the validated token inside `tenancy.InTenantTx`. The request supplies no tenant. E2-5 also drops the console's `tenantId` argument. I2 holds.
- **Database.** `tenants` has RLS enabled and forced (`00002_platform_tables.sql:31-32`). `tenants_tenant` is a SELECT policy keyed on `app.tenant_id`. The new subquery is scoped twice: once by `WHERE id = $1` and once by RLS. `nava_app` already has column-level `SELECT (time_zone)` (`db/grants.yaml:64`). Grants and policies don't change.
- **Caches.** `/me` sets no `Cache-Control: public`, and the request carries `Authorization`, so a shared cache will not store it. The console calls `queryClient.clear()` on every session change (`console/src/main.tsx:39`). So a sign-out followed by a sign-in to tenant B cannot show tenant A's zone, even though `ME_KEY` is not keyed by tenant.
- **E2-3 (NULL â†’ 500).** I agree from the isolation side. Failing closed is the right signal for a hidden own-tenant row, and logging only `tenant_id` leaks nothing.

**No isolation findings.** Three non-blocking notes for the P14-04c task description:

1. **Make the NULL handling explicit (Low, at scale).** Scan into `*string` and turn `nil` into a named error. Don't rely on pgx's "cannot scan NULL into string" error. That way the 500 is a deliberate branch that test 3 can check, and the log line is the one you wrote, not a driver message. Keep the `h.pool == nil â†’ "UTC"` exception limited to unit-test wiring. Production wiring must not be able to reach it.
2. **Test 3 needs a real way to hide the row.** Without one, the test can't produce a NULL. Use an integration test that runs `callerNames` with a principal whose `TenantID` has no row the RLS policy shows, for example a random UUID. Then assert the error, check that `/me` returns 500, and check that the response body is the problem shape with no zone in it.
3. **Add a client-override probe to test 2 (cheap regression guard).** Tenant A's token calls `GET /api/v1/me?tenant_id=<B>` with header `X-Tenant-Id: <B>`. Assert that the response still has A's zone and `tenant_id`. Test 2 covers isolation across tenants. This guards the "tenant only from the token" rule against a future handler change.

**At-scale risks recorded:** none beyond the ADR's own (E2-6 shows a zone change up to 60 s late, with the zone always labelled; rated Low).

RESULT: APPROVE. No exploitable isolation gap. Q3 is answered yes. Notes 1â€“3 belong in the P14-04c task, not in a revision of the ADR.
