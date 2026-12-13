<!-- TICK-1546 comment 01a26728-0586-71ed-b312-df983b080874, 2026-12-11T22:10:05Z -->

**Security critique of ADR-010-A7 (PR #1290): APPROVE, with two required test additions and one precise query.**

I read the ADR on the PR branch and checked it against `internal/authz/publish.go`, `internal/onboard/acl.go`, `internal/records/pipeline/pipeline.go:838-900` and the `acl_versions` migrations.

## Q1: can the 422 disclose anything?

**No, as long as the order in A7-3 is kept: row check first, field check second, both before any lookup.**

- **Who can get a 422:** only a caller whose row check (a) already passed, so a caller who may write this row. The 422 names only fields from the caller's own request body. Unknown property names fail schema validation earlier.
- **Coverage depends on the after row:** the caller can see whether a different policy matched their chosen values. Example: `assignment_group = X` is covered if the caller is in group X. That tells them their own group membership, nothing more. Under the default ACL no policy looks at another row or another principal.
- **Cross-tenant:** a tenant-B id in `assignee` or `assignment_group` gets the same 422 as any other value, before `checkCreate` resolves the id. A `PATCH` on a tenant-B record id is a 404 under RLS before any ACL code runs. I1 is unchanged.
- **One improvement:** today `canWrite` runs before the group and unique lookups, but a requester whose row check passes still reaches `checkCreate`. They can use `assignment_group` as an in-tenant existence oracle: an unknown id gets a 422 problem, a real one gets 201. Because A7 puts the field check at the same point (`pipeline.go:892` / `:1077`), it closes that oracle for requesters. **Required:** the field check must stay before `checkCreate` and before reference resolution. A sibling function called later would reopen the oracle.

**Required tests (add to "Tests" item 1, all on real PostgreSQL):**
1. Requester `POST` with `requester` = another user **and** `assignee` set → **403**, not 422. This pins the 403-before-422 order. The current table tests each condition alone.
2. Requester A `PATCH` on requester B's `new` incident in the same tenant, with `assignee` → the same status the caller gets today without `assignee` (404 if not readable, else 403). Never 422.
3. Tenant-A requester `POST` with `assignment_group` = a real **tenant-B** group id, then with a random UUID → the same `422 field_not_writable` for both, and no group-lookup problem code. Also tenant-A token `PATCH` on a tenant-B incident id → 404. Put these in `internal/tenancy/isolation/` as regression guards next to `acl_attack_paths.go`.

## Q2: does any other system publisher leave `published_by` NULL?

**Not in production today.** The writers of `acl_versions`:

| Writer | `published_by` | Audit source / actor |
|---|---|---|
| `PublishIfNone` from onboarding and reconcile (`onboard/acl.go:152`) | NULL | `onboarding` / system `onboarding` |
| Publish route (`server/access.go:311`) | principal | `user` |
| `Publish` test seam via `authz/acltest` (only the isolation harness imports it) | NULL | `system` / system `acltest` |
| Raw INSERTs in `tenancy/isolation/testdata/seed.sql` and `scratch/` benches | test data only | n/a |

No migration inserts into `acl_versions`. An approved AI draft goes through the publish route with the approving principal (source `user`), so it is never NULL.

**Required for A7-8:** `published_by IS NULL` alone is not enough. `publishRaw` does not store `by.System` on the row (no `published_by_system` column, unlike `entity_definition_versions` after TICK-1172), so the CI database already has NULL rows that came from `acltest`. Also, `acl_versions_audit_commit_check` only checks that *some* `acl_policy` entry exists in the transaction, not its source. So the ownership test must join the exact entry: same tenant, `subject_type = 'acl_policy'`, `subject_id = entity_definition_id`, `action = publish`, `version_after = current version`, `source = 'onboarding'` and `actor_system = 'onboarding'`. Run it inside the tenant transaction under the definition row lock, as A7-8 says. Add a reconcile test with a NULL `acltest`-published current version, asserting it is counted unchanged.

**Suggestion (non-blocking, at scale):** add `acl_versions.published_by_system` with the same closed vocabulary and `num_nonnulls` CHECK as `entity_definition_versions`. Then the ownership test reads one row, and a future system publisher (a plugin or a change set, whose audit sources already exist) cannot be mistaken for onboarding.

## Other points checked, no change needed
- `fields` is in Go only and stays out of `CompileRead` and all SQL predicates (A7-4). The read path and Go/SQL agreement are unchanged.
- The union coverage is allow-only, and a policy that matches only the before row does not cover (A7-2). Both are correct.
- Reconcile uses `expected = current`, so an admin publish wins. A re-run is a no-op.
- Residual AR-TICK-1546-01 (Low, wrong routing within one tenant, no cross-tenant read) is rated correctly.

VERDICT: APPROVE. There is no isolation gap. The three tests above and the exact audit join must be in `Plan ADR-010-A7`. Recorded at-scale risk: NULL `published_by` is ambiguous without `published_by_system`.
