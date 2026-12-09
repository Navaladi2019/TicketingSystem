<!-- Archived from TICK-1448 comment 01a25bb9-8f3a-7ef3-8f9a-0a97daf43429 (2026-12-09T16:53:37Z) -->

**Security review of ADR-013-A1 (PR #1196, rev 0): `VERDICT: APPROVE`, with four conditions to write into A1-2 and A1-3 before ACCEPTED.**

I checked it against `main` ae9f429c9 (`00003_identity_tables.sql`, `20261205172632_principal_kind.sql`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/identity/identity.go`, `internal/groupsync/apply.go`). The threat model is an attacker holding a valid token for tenant A. I found no request in this design that reaches tenant B's row. The tenant comes only from the token. RLS is forced on `app.tenant_id`. The FK `(tenant_id, principal_id) → principals (tenant_id, id)` cannot point across tenants. The route takes no ids.

## Q1: no audit entry for your own display zone

**Accepted.** It changes no tenant data, no access and no business time. It is the same class as a UI preference. Two conditions keep the exemption true. Please put both in the `db/audited-tables.yaml` reason:
- **Only the person can write it.** If a later route lets an admin set someone else's zone, that route is audited, and this exemption is reopened.
- **It is display only.** Its only effect is presentation (A1-5). If anything reads it for a non-display purpose, the exemption ends.

## Q2: the write path, checked against I1, I2 and I5

| # | Point | Status | Sev. | Fix (lowest layer) |
|---|---|---|---|---|
| S1 | **I5 within a tenant.** RLS only fences the tenant. Nothing in the database stops a handler bug in tenant A from writing or reading another principal's row in A. This is by design, since there is no `app.principal_id` (ADR-001 A.3). Not cross-tenant. | will bite at scale | Low | A1-3 should say the store functions take `identity.Principal` (or are called only with `p.PrincipalID`), never an id from the path, body or query. The OpenAPI body is `additionalProperties: false`, so a body carrying `principal_id` or `tenant_id` gets `400`. |
| S2 | **The "kind `user` only" check has no input today.** `identity.Principal` has no kind, and the resolver never reads it (`identity.go:45-48`). The handler would have to query `principals.kind`, and a forgotten query fails open. | will bite at scale | Low | Enforce it in the database. Make the INSERT and UPDATE `WITH CHECK` `tenant_id = app.tenant_id AND EXISTS (SELECT 1 FROM principals p WHERE p.tenant_id = principal_preferences.tenant_id AND p.id = principal_preferences.principal_id AND p.kind = 'user')`. `nava_app` already has SELECT on `principals`, under its tenant policy. The handler maps the violation to `403`. |
| S3 | **The policy and grant shape for the upsert** (shared with the Postgres & Data Modeling Specialist). | design rule | n/a | `nava_app` needs SELECT, INSERT and UPDATE policies on `app.tenant_id`. `ON CONFLICT DO UPDATE` needs SELECT and checks UPDATE `USING`. UPDATE needs both `USING` and `WITH CHECK`. The column grant is `UPDATE: [time_zone, updated_at]`, so `tenant_id` and `principal_id` can never be updated. Clearing the zone sets NULL, so there is no DELETE grant or policy. Grant nothing on this table to any other role. |
| S4 | **A1-5 can be enforced by grants, not only by review.** Business time must never read the viewer's zone. | design rule | n/a | `nava_worker` (Temporal) and `nava_relay` get **no** grant on `principal_preferences`. Then no workflow or activity can read a display preference, and replay determinism cannot depend on one. The A1-6c recipient-zone emails need this only when emails exist. They should read the zone in the request path and pass it as input. Revisit then. |

Other points I checked, all fine:
- **ETag (I4).** It is derived only from the caller's own value, so it reveals nothing across tenants or principals. The If-Match check must happen inside the write statement itself, not as a read followed by a write. If-Match equal to the null ETag → INSERT … ON CONFLICT DO UPDATE … WHERE `time_zone IS NULL`. A non-null If-Match → `UPDATE … WHERE time_zone = $expected`. In both, 0 rows → `412`. Otherwise two first-time PUTs race. The Technical Architect owns the final shape.
- **Stored string.** The shape CHECK `^[A-Za-z][A-Za-z0-9_+./-]{0,63}$` blocks markup and control characters. A1-6a returns a stale zone as is. That is safe if the console renders it as text, which is React's default. No `dangerouslySetInnerHTML`.
- **Lifecycle.** Group sync soft-deletes principals (`apply.go:494`). It never deletes the row, so the FK cannot block deprovisioning. The resolver refuses a disabled principal, so it cannot write.
- **Cross-tenant `Me`.** The 4th subquery's `$1/$2` are the token's tenant and principal, and RLS also fences it. Tenant switch = a new token = a new `Me`.

## Required tests (add to Delivery 2 and 3; I review them on the implementation PR)

1. **Cross-tenant probe.** Use A's token on `PUT` and `GET /me/time-zone` with `X-Tenant-Id: B`, `?tenant_id=B` and a body carrying `tenant_id: B`. Only A's row changes. B's row and ETag stay byte-identical.
2. **Same-tenant probe (S1).** P1 and P2 are in tenant A. P1's PUT, with a body carrying `principal_id: P2`, gets `400`, and P2's row is unchanged.
3. **Kind check at the database layer (S2).** As `nava_app` with `app.tenant_id = A`, a raw INSERT for an integration principal is refused by RLS. The integration-token `PUT` gets `403`.
4. **Grants (S3 and S4).** In the grants manifest test, `nava_worker`, `nava_relay` and `nava_groupsync` have no privilege on `principal_preferences`. `nava_app` has no DELETE, and no UPDATE on `tenant_id` or `principal_id`.
5. **Forced RLS.** The table appears in the existing "every tenant table has RLS forced and is not owned by an app role" sweep.

## Accepted-risk rows for `docs/security/accepted-risks.md`

- **AR-TICK-1448-1 (Low):** the principal predicate on `principal_preferences` is enforced by the application only (S1). Revisit if `app.principal_id` is ever introduced.
- **AR-TICK-1448-2 (Low):** changes to your own display zone are not audited (Q1), on the two conditions above.

At-scale risks recorded: S1 and S2. Neither blocks, if S2's `WITH CHECK` and the tests above land with the implementation.
