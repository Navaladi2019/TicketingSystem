# Review: TICK-823, the integration principal in the isolation suite (PR #1116)

Reviewer: Quality, Testing & CI Advisor. Head reviewed: `27837483`. Base: `TICK-804/integration-principal`.
Specs read: TICK-823 scope items 1 to 6, ADR-007 D4, RFC-017 CI-E5.

## Verdict

The test code is approved. **Do not merge yet: CI is red.** The failure comes from the story branch, not from this PR (finding 1).

## What the Technical Lead asked me to check

| Check | Result |
| --- | --- |
| Item 5's RLS-alone subtest is real | **Yes.** `ci5WantOnlyA` (`ci_e5_integration_principal_isolation_test.go:531`) runs `SELECT tenant_id FROM embedding_client WHERE client_id = $1` and `... FROM principals WHERE keycloak_user_id = $1`, with no `tenant_id` predicate. It connects as `nava_app` through `suite.pool(t, "nava_app", PgBouncerLogin)`. `db/grants.yaml` sets `pgbouncer_login: true` for `nava_app`, so `roleConfig` points the connection at the suite's PgBouncer. `nava_app` has `LOGIN` only: it is not the table owner and has no `BYPASSRLS`. Both tables have `FORCE ROW LEVEL SECURITY`. The scope comes from `tenancy.InTenantTx(tenant A)`. Setting `embedding_client_select` to `USING (true)` makes the query return both tenants' rows, so the subtest goes red. That matches the PR's demo. |
| Item 1's path list is generated, not hand-copied | **Yes.** The sweep has two sources. (a) `Paths()` is the CI-2 registry in `registry.go`: every HTTP path that is not pending and does not use a custom token. (b) `tenantRoutes(t)` reads every `/api/v1/` operation, except operator routes, from the embedded OpenAPI contract (`api.SpecFile`). The server's routes are generated from that contract, and the request validator refuses any path not in it, so the contract is the route table. Floors at 0 registry paths, at fewer than 10 routes, and at fewer than 100 requests stop an empty sweep from passing. |
| Every GitHub Actions job is green, `tools/ci/cichanged` included | **No.** `tools/ci/cichanged` passes in CI (16.5 s). `unit` fails, and `coverage` and `full-suite` fail because of it (finding 1). `lint`, `integration`, `integration-solo`, `isolation` (which runs the new `TestCIE5*` tests), `stack` and `commit-check-budget` pass. |

## Findings (most severe first)

1. **Bug (story branch, blocks merge): two migrations are stamped earlier than `main`'s newest migration.** In the `unit` job, `db` `TestNewMigrationsLaterThanBase` fails: `20261205064000_principal_kind.sql` and `20261205064100_principal_kind_validate.sql` are not later than `main`'s `20261205120000_tenant_platform_audit_commit_checks.sql`. Both files came from TICK-821 (#1100) and are already on `TICK-804/integration-principal`. PR #1116 does not touch them. `coverage` fails only because `unit` uploaded no profile, and `full-suite` fails because the other two did. Fix: on the story branch, rename both files to current timestamps with `goose create`, keeping their order (`db/migrations/README.md`). Then update this PR's branch from the story branch and re-run CI. Neither migration is on `main` yet, so renaming them is safe. Every other PR into this story branch will hit the same failure until the files are renamed.
2. **Missing test (minor): the RLS-alone subtest has no control of its own.** `ci5WantOnlyA` asserts "exactly tenant A's row" but does not first check, past RLS, that tenant B's row exists for each query. The rows are there today: `seedIntegrationActor` inserts both tenants' rows in single statements, and the test checks tenant B's `embedding_client` row as superuser at the start. If a later edit to the seed dropped B's rows, the subtest would still pass and prove nothing. A two-line superuser `count(*) = 2` control inside `ci5WantOnlyA` would close this. It can wait for a later change.
3. **Preference: the list of tenant B ids in item 1 is typed by hand** (`ids` at line 166). The routes are generated, but a new tenant B fixture id would not be swept until someone adds it to this list. That is acceptable: the routes are where drift would hide.

## Item-by-item notes

- Item 2: `ci8Same` compares a record the principal cannot see with a random UUID, byte for byte, on GET, history and PATCH. There is a positive control (the admin can read `cost`) and a check that masked fields are absent from both the read and the list. Good.
- Item 3: the plain create with impersonation headers must return 201 (`mustStore`), so a route that refused every request could not pass. Refusals are also checked for writing nothing (count before and after). Good.
- Item 4: exactly one audit entry per action, with actor, `via_client_id` and envelope version 2 all asserted. Good.
- Item 5 at the HTTP level: disabling tenant A's row gives 403 `client_not_enabled` while tenant B's row stays enabled, with a re-enable control. Tenant B's origin is refused. Good.
- Item 6: `TestHasForeignMembershipFailsClosedOnDeniedGroupsRead` first proves the fake would report the foreign group when the read is allowed. Then it requires `err != nil` on both 403 and 401. The fake's suffix match (`GET /users/u1/groups`) reaches the groups read. Good.
- Handbook: `docs/security/isolation-suite.md` gains a CI-E5 section, and the PR says the handbook may need an update. The Technical Lead's handbook task should pick that up.
