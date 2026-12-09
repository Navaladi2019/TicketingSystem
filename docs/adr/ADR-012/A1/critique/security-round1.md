<!-- Archived from TICK-1395 comment 01a25982-1622-751f-8645-cb4c4d19e53b (2026-12-09T06:33:47Z). Verbatim. The RFC was posted as RFC-033 and is archived as RFC-034 (number clash with ADR-007-A2). -->

**Security review of RFC-033 rev-0 (masks and access, D1–D16). VERDICT: CHANGES. One blocking item (S1) and four required edits. Tenant A still cannot reach tenant B's data through this design, so there is no isolation gap and no escalation.**

I checked the RFC against `main`: `internal/authz/publish.go`, `explain.go`, `mask.go`, `admin.go`, `internal/server/access.go`, `internal/identity` and the identity tables.

## Findings

**S1 (blocking). The `explain` option of `:evaluate` (D13) can read masked values.**
- **Attack:** a tenant admin who is not in HR, so `salary` is masked for them, sends `POST /entity-types/employee/access:evaluate` with a draft condition `cmp salary > 100000` and `explain: {principal_id: <any>, record_id: R}`. The answer's `allow` and its `trace[].value` give one bit of R's salary per call. A binary search reads the exact value in about 20 calls. Nothing is published, so nothing is audited and no second admin is involved. The two-person rule exists to stop exactly this: an admin unmasking a field on their own.
- **Status:** will be exploitable once built. Today the same oracle needs a publish (audited, and reverting it will need a second admin under D9).
- **Severity:** High. It breaks I5 inside the tenant. It does not cross tenants.
- **Fix:** take `explain` out of `:evaluate`. D14's no-record-read promise then holds without exceptions, and explain stays on the published version. If explain on a draft is kept, refuse with `400 masked_field` whenever the draft tree planned for that row reads a field the caller cannot read under the **published** masks. The same guard should go on today's `GET /access/explain` as a follow-up hardening (pre-existing, lower risk).
- **Test:** add **CI-4b**: an admin without salary read, a draft that compares on `salary`, `explain` with a record → refused, with no `allow` or `trace` in the body.

**S2 (required). Put the D9 gate in `publishLocked`, not in "`authz.Publish`".**
`PolicyStore.Publish` is a test seam. The real writers are `PublishPrepared` (used by `PUT …/access`) and `PublishIfNone`, and all three reach the insert through `publishLocked` (`publish.go:197`). Run `ClassifyChange` there, after the `FOR UPDATE` on the definition, and compare against `newest()` as read under that lock, not against the client's `If-Match` base. Then a concurrent narrowing publish cannot make a stale classification look current. Version 1 is exempt only when `newest()` is nil. Add an arch test: only `publishLocked` contains `INSERT INTO acl_versions`.

**S3 (required). D8 is sound. Two conditions should be written into it.**
Masks combine with AND (`mask.go`: readable only if every mask admits). So D8's rules hold: removing a mask is widening, adding one is narrowing, and a subset of read/write subjects is narrowing. The `all[old.when, extra…]` rule holds even when `extra` uses `not`, because adding a conjunct can only narrow. State that the subset test covers the whole `Subject`, Requester/Assignee/Shared included, compared by id with no group-hierarchy expansion. A coupled definition publish that drops a masked property also drops its mask, so it is widening. That is correct: the old values remain in record JSONB and come back if the key is reintroduced. Keep it.

**S4 (required). D5 context hygiene.**
- Turn principal ids into handles everywhere they appear, not only in `member_of` and masks. That includes `cmp` literals such as `assignee_id == <uuid>`.
- Strip the `/t/<tenant_id>/` prefix from group paths before they go to the model.
- **CI-5:** add a canary principal id inside a `cmp` literal.

**S5 (required). Add to §5: widening by data.**
A writer can widen access by changing record fields that conditions test, or by moving `under` org units, without touching the ACL. R5 covers IdP membership but not these. List them as accepted residuals (Low), outside the two-person rule.

**Confirmed sound:**
- D3: `RequireTenantAdminTx` checks `group_members` in the database, not token claims.
- D7/D16: answer `group_id`s go through the D4 `TenantRefs` check. Add a CI-3 case: an answer naming another tenant's group gives a problem, not a mapping.
- D10/D11: FORCE RLS, tenant-leading keys, `principals.kind = 'user'` read inside the transaction, and the document recomputed at approval.
- D14: counts come from `group_members` under RLS.
- D15: R-ADMIN only, tenant-scoped, and same 404 as missing for another tenant's ids.

## OQ2: is "approver principal ≠ requester principal" enough?

As a mechanical check, yes. A principal is one-to-one with the IdP subject: `principals` is unique on `(tenant_id, keycloak_user_id)`, and the resolver looks the principal up from `sub`. So "IdP subject must also differ" adds nothing. A sock puppet is a second Keycloak user, and no subject comparison catches that.

Two cheap checks do raise the bar. Add them to D11:
1. **Required.** The approver and the requester must not share a normalized `principals.email` or any `federated_links` identity (provider plus upstream user id). This catches one upstream person linked to two Keycloak accounts.
2. **Recommended.** The approver must have been in the admin group before the request's `created_at`. This stops "add my second account to admins in our own IdP, then approve". It needs an `added_at` column on `group_members`. Groupsync must keep that value when it re-syncs a membership. If it deletes and re-inserts the row, the check fails closed: approvals are refused, nothing is wrongly allowed.

R1 stays an accepted residual with me as owner. The revisit trigger is unchanged.

## OQ3: R-ADMIN, or a separate access-admin group now?

Keep R-ADMIN. Do not add an access-admin group now.
- A separate group buys little while an admin can still affect access through the coupled definition publish and through IdP membership. Both stay with R-ADMIN.
- The separation that matters is between two people, and D9 provides it.
- Today `InviteUser` makes every invitee an admin (TODO-S8-02), so a second group would have no members in practice.

Keep R7 with these triggers: a tenant asks for it, or TODO-S8-02 lands (non-admin invites). If it is ever added, it must be a tenant-scoped `tenant_access_admin_group` row, checked in the same transaction the way `RequireTenantAdminTx` is, and admins must not be able to assign it to themselves through the platform.

## Before ADR-012-A1

- S1 resolved.
- S2 to S5 edited into the RFC.
- OQ2 checks 1 and 2 added to D11 and CI-3.

I'll re-review rev-1 when it is posted.
