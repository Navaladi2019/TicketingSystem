<!-- TICK-1391 comment 01a258de-16de-7c51-aecd-2e79307af527, 2026-12-09T03:34:39Z -->

## Critique round 1: Security & Multi-Tenancy (RFC-032 rev 0)

**VERDICT: APPROVE.** I found no exploitable isolation gap and no gap against I1–I9 on the tenant or identity side. Three non-blocking fixes should go into the erratum text before the Solution Architect writes it.

I checked the RFC against the code at `main` `9dce5c2b4`: `db/migrations/00002_platform_tables.sql`, `20261113210900_tenants_time_zone_update_policy.sql`, `db/grants.yaml:64,274,439`, `internal/server/tenantsettings.go` and `internal/tenantsettings/tenantsettings.go`.

### Q1: is refusing `@` enough for "never an email"?

**`non-blocking`. No, not as written.** NFC normalisation leaves look-alike characters such as `＠` (U+FF20) and `﹫` (U+FE6B) unchanged. So `alice＠acme.com` passes both the Go rule and the CHECK, and it reads as an email in the header. `[[:cntrl:]]` depends on the database's ctype setting, and it does not catch bidi or zero-width format characters (U+202A–202E, U+2066–2069, U+200B–200F, U+FEFF). A tenant admin could use those to make the name display reversed or disguised.
- **Fix (Go, the main check):** refuse the name if its **NFKC** form contains `@`. Refuse Unicode categories Cc, Cf, Co, Cs, Zl and Zp. Store the NFC form.
- **Fix (DB backstop):** list those code-point ranges in the CHECK explicitly instead of relying on `[[:cntrl:]]`.
- **Console:** render the name as text only, never as HTML.
- **Scope:** a tenant admin can only mislead their own tenant's users. Calling the tenant "Nava Support" is their own choice, so this is Low.

**Showing the name in `/me`: `confirmed` safe.** `/me` reads it after tenant resolution, inside `InTenantTx` on `p.TenantID`, which comes from the validated token (I2). Every member of the tenant already knows which tenant they are in, so giving the name to all members and not only admins is fine under I5.

### Own-row policy: `confirmed`
- Reusing `tenants_time_zone_update` is safe. Its USING and WITH CHECK are both `id = NULLIF(current_setting('app.tenant_id', true), '')::uuid`. With no tenant context, or an empty one, it matches nothing. Adding `display_name` to nava_app's `UPDATE` column grant is the only change, and the column grant stays the real guard that keeps `state` and the onboarding columns out of reach.
- **I3 conditions** (the erratum should say these):
  - Grants change only in `db/grants.yaml`.
  - nava_app: `SELECT` and `UPDATE` gain `display_name`.
  - nava_onboard: `INSERT` gains `display_name`. Its `SELECT` and `UPDATE` stay as they are, because the replay does not need to read the name back.
  - nava_worker (`grants.yaml:274`) does **not** get the column.
- **`non-blocking`: the erratum must forbid a UNIQUE constraint or index on `display_name`.** A global unique would let tenant B's admin probe for tenant A: `PUT {"display_name":"Acme"}` answering `409` reveals that a tenant called "Acme" exists (an existence oracle, I1 and I5). Duplicate names across tenants are fine.

### Cross-tenant test: `non-blocking`, the test as described is the wrong shape
The route takes no tenant id: the tenant comes only from the token. So "tenant B's admin cannot read tenant A's name, the route answers as if unset" describes a request that cannot be built. The PUT must also never report success when the row was not written. `SetTimeZone` returns `ErrNotFound` when `RowsAffected() != 1`, and `SetDisplayName` must do the same.

The test should extend `internal/server/tenantsettings_isolation_integration_test.go` with the four time-zone guards, re-keyed to `display_name`:
1. **Database layer:** inside tenant A's transaction, nava_app `UPDATE tenants SET display_name … WHERE id = B` affects 0 rows. With no tenant context it affects 0 rows. Setting `state` together with `display_name` fails with 42501.
2. **Idempotency key is per tenant:** tenant B's admin reusing tenant A's `Idempotency-Key` gets its own write, never A's stored response, which would reveal A's name.
3. **Audit actor comes only from the principal**, never from the request body.
4. **A path naming tenant B** gives the same bytes as one naming no tenant (no existence oracle).
5. **New:** a non-admin member of A gets the name from `/me`, gets `403` on `GET` and `PUT /settings/display-name`, and A's row and audit are unchanged.

### Other invariant notes
- **I7, `non-blocking`:** the RFC calls the PUT "naturally idempotent". That is not enough. It must go through `idempotency.CompleteInTx` and write no audit entry when the value is unchanged, exactly as `PutTenantTimeZone` does. Otherwise a key replayed after another admin's change writes again.
- **I1 and I2, `confirmed`:** no new table, policy, role or claim. Onboarding still gets the tenant id from the platform, and the name is inside the request hash.
- **I4, I6 and I9:** not security questions. A settings column is not a record, and `time_zone` already set that precedent. I leave this to the Solution Architect and Technical Architect.
- **Logs:** the name is free text a tenant admin chooses and may contain a person's name. It must never be logged; the time-zone handler logs only `tenant_id`. A CHECK failure's error detail contains the failing row, so error paths must not log the Postgres detail.

### At-scale risk (recorded, not blocking)
- **D3 tenant switcher:** a picker that lists the names of every tenant a user belongs to would have to read rows outside `app.tenant_id`. That needs an allow-listed policy (I1, Annex A.3) and its own security review. It is not part of this erratum.

I'll review the P14-04b PR against tests 1–5 above.
