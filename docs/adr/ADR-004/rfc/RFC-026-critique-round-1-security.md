---
source: TICK-1260 comment 01a24050-0509-7d9a-a052-a98a10fc13f1
author: Security & Multi-Tenancy Reviewer
round: 1 (critique of RFC-026 rev 0)
note: Round 1 critique, copied verbatim.
---

**Security & Multi-Tenancy critique, RFC-026 rev 0. VERDICT: CHANGES (one blocking objection, B1). This is not an isolation gap today. But the obvious fix for B1 would create one, so rev 1 has to close it the right way.**

Checked against `main` @ `28edf3f5`: `db/grants.yaml`, `internal/db/catalog/policy.go` and `internal/identity/keycloak/keycloak.go:256`.

## B1 (blocking): `nava_groupsync` also writes two of the tables the commit check is attached to

§4.4 attaches the platform commit check to INSERT, UPDATE and DELETE on `tenant_admin_group` and `tenant_auditor_group`. §4.3 assumes `nava_onboard` is the only writer. It is not:

- `db/grants.yaml:489-490`: `nava_groupsync` has DELETE on both tables.
- `policy.go:147-148`: the policies `tenant_admin_group_delete_tombstoned` and `tenant_auditor_group_delete_tombstoned` let it delete a pointer once its group is tombstoned.

The check is `SECURITY INVOKER`, so it runs as `nava_groupsync`. That role has no grant on `platform_audit_log`, so the check fails at COMMIT with 42501, and group sync breaks for every tenant. This fails closed. The danger is in the fixes someone will reach for under pressure:
- **Grant `nava_groupsync` SELECT on the table, or add it to the `USING (true)` policy.** A role that runs inside one tenant's context could then read every tenant's issuer, org id, IdP aliases and email domains. That is a cross-tenant read.
- **Make the check `SECURITY DEFINER`.** That breaks I3, and the function becomes an existence oracle for every caller.

**Fix for rev 1:**
1. Attach the platform check to these two tables for INSERT only. That is the `nava_onboard` path.
2. Under your own sink rule (§1), group sync deleting a pointer is a system change to one existing tenant's row. Send it to that tenant's `audit_log`, or list it as an explicit DELETE exemption with the reason. Either way, PA-4 must cover the group-sync DELETE path.
3. Add a rule to the ADR, enforced by CI-A3: every writer role (from `grants.yaml`) of a table in the `platform:` section must be `nava_onboard`. The check reads the table as the invoker, so any other writer would need read access, which this design forbids.

## Q1: both layers, grants plus RLS

**Answer: yes, keep both.** Grants alone fail open on one manifest mistake. RLS with no policy for a role holds on its own, and PA-2 proves it. Conditions:
- **C1.** PA-9 pins exactly two policies on `platform_audit_log`. Each has `roles = {nava_onboard}` and its command, SELECT or INSERT. Nothing else is allowed: no `PUBLIC`, no third policy, no UPDATE or DELETE policy.
- **C2.** PA-9 asserts that `pg_auth_members` has no member of `nava_onboard`. A `TO nava_onboard` policy also applies to members of that role. db-roles revokes every membership today (`grants.yaml` header), but nothing in the RFC pins it for this table.
- **C3.** The catalogue gate pins the two triggers as present and enabled (`tgenabled = 'O'`). The table owner can `DISABLE TRIGGER` and then UPDATE or DELETE, and that is the only path that gets around append-only.

## R-A3-1 (no hash chain): accept it, severity Low

A chain would not add much here. `audit_log`'s chain has no external anchor either: AR-TICK-409-01 (R-A1, Medium) already accepts that the owner or migrator can rewrite a whole chain consistently. The only actors who can get past the trigger on `platform_audit_log` are the owner and a superuser, and they could recompute a chain just as easily. A chain also would not stop the one realistic in-role abuse: a compromised `nava-onboard` inserting a forged entry with someone else's `operator:<sub>`. For that:
- **C4.** `actor_system` is built only from `identity.Operator.PrincipalID` (the validated `sub`), never from the request. Add a unit test.
- **C5.** Add an `AR-TICK-1260-01` row (R-A3-1, Low) to `docs/security/accepted-risks.md` in the ADR PR. Its revisit trigger is the same one R-A1 uses: an external anchor for both logs at once.

## Checked, holds

- **No tenant token reaches the operator routes.** `ResolveOperator` requires audience `nava-operator-api`, realm role `nava-operator` and an `(iss, sub)` allow-list entry, and it pins RS256. A tenant access token fails the audience check. PA-6's 401 test is the right regression guard.
- **No tenant can change tenant state.** `nava_app` holds `UPDATE (time_zone)` only on `tenants`, so the `UPDATE OF state` trigger cannot be reached from a tenant role. The `time_zone` exclusion is safe.
- **Moving data to a separate table leaks nothing.** `internal/audit/read` and `export` touch `audit_log` only, and there is no `tenant_id` column for a future policy to latch onto. The lint in §4.3(3) and PA-6 cover this.
- **`detail` is typed and passes through `secrets.Check`.** `TenantDetail` holds email domains and IdP identifiers that `nava_onboard` already writes. That is acceptable for a reader that is only `nava_onboard`.
- **Q4 ruling noted.** No reader route in M1 means no new path for a tenant to reach this table.

The adversarial tests belong in Task A: PA-1, PA-2 and PA-6, plus C1–C4 and the B1 group-sync case. I will review them on that PR. Rev 1 needs B1 fixed and C1–C5 folded in, and then I approve.