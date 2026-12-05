# Review: TICK-822, the operator registers an integration client (PR #1113)

Reviewer: Quality, Testing & CI Advisor. Head `d8d47e72`, base `TICK-804/integration-principal`.
CI run: `ci` 47524757399.

**Verdict: changes requested.** The route refuses every real tenant (B1). CI is red on
`integration-solo`, `lint` and `sdk`.

## CI result

| Job | Result | Cause |
|---|---|---|
| unit, integration, isolation, stack, commit-check-budget | pass | |
| integration-solo | **fail** | B1 (6 TICK-822 tests get 400 `/tenant_id unknown`), B4 (1 old test) |
| lint | **fail** | B3 |
| sdk | **fail** | B5 |
| coverage, full-suite | fail | follow from the failures above |

## Findings (most severe first)

### B1. Bug: every tenant is "unknown", so the route never succeeds
`internal/server/operator_integration.go`, `tenantGroups`: `SELECT state FROM tenants WHERE id = $1`
runs on `embeddingPool` (`nava_onboard`) with no `app.tenant_id` set. The policy
`tenants_onboard_select` (`db/migrations/00002_platform_tables.sql:39`) shows `nava_onboard` only
`id = current_setting('app.tenant_id')`, so the query finds no row and every request is
400 `/tenant_id unknown`. CI shows this in all six new tests (for example
`operator_integration_integration_test.go:129`, "want 201 with the secret and tenant").
**Fix:** run the tenant and group reads in one transaction that first runs
`SELECT set_config('app.tenant_id', $1, true)`.

### B2. Bug: the groups of an active tenant are not readable by `nava_onboard`
Even with B1 fixed, `SELECT keycloak_group_id FROM groups WHERE tenant_id = $1 AND id = ANY($2)`
returns nothing for normal groups. The only `nava_onboard` SELECT policies on `groups` are
`groups_select_onboard` (provisioning tenants only, `20261031160000_tenant_admin_group.sql:48`) and
`groups_select_onboard_auditors` (the `/auditors` path only, `20261104191200`). So any non-empty
`groups` will be 400 `not_in_tenant`, including the test's `a.adminGroup`.
**Fix:** a migration that adds a narrow SELECT policy for `nava_onboard` on `groups` of the
`app.tenant_id` tenant when it is `active`, plus `db/grants.yaml` (the columns are already granted).
It widens what `nava_onboard` can read, so the Postgres & Data Modeling Specialist should review the
policy and the Security & Multi-Tenancy Reviewer should look at it. Another option is to resolve the
groups in Keycloak under `/t/<tenant_id>`, but that adds a Keycloak dependency to a 400 path.

### B3. Bug (CI): navalint refuses the new test
`operator_integration_integration_test.go:138` and `:141` query `platform_audit_log` directly
(rule ADR-004-A3 A3-8). Read the entries the way the other audit tests in `internal/server`
already do. Do not add a lint exception.

### B4. Bug (CI): an old test still expects `kind: integration` to be 422
`operator_embedding_integration_test.go:137` (`TestRegisterEmbeddingClientRefusesTenantNamesInDisplayName`)
now gets 400 `/tenant_id required`. That test case is obsolete. Make it a browser body or an
integration body with a `tenant_id`, so it still tests the display-name rule.

### B5. Bug (CI): the generated TypeScript SDK is out of date
`check-sdk-generated`: run `task sdk:gen` and commit `sdk/ts/src/generated` (CI-E10).

### R1. Breaks under concurrent retries: the secret can be lost when nothing crashed
Two identical requests (same key and body, for example a client retry on timeout) run at the same
time. A creates the client and holds the secret. B adopts the client and inserts the registry row
first. A then gets 23505 with the same hash, so `inserted = false`, and both answer with
`secret_note`. Nothing crashed, but the operator has to rotate. **Fix:** return the secret when
`ic.Secret != ""` and drop `inserted &&`. A row with the same hash means the same operator, key and
body, and only the call that created the client has a secret. Test: two goroutines on the fake, one
of which adopts and inserts first. Exactly one response carries the secret.

### R2. Breaks when a membership was added by hand: the 409 leaves an active row that trusts it
Rule 8, second test. The service account was put into tenant A's org by hand, and the operator
registers for tenant B. `insertRegistration` commits an **active** `integration` row and an audit
entry that says `tenant_id = B` before `HasForeignMembership` returns 409. Every later sync then
records the hand-placed account in tenant A as `kind = integration`, which is what rule 8 forbids.
The audit trail also names the wrong tenant. Replays stay 409 forever and nothing cleans this up.
Rule 6 exists so that no membership is **added** before the row exists. A read-only check adds
nothing, so it can run before the insert. **Fix:** run `HasForeignMembership` before
`insertRegistration`. A new client has no memberships, so on the create path the check costs one
read. The Technical Lead should confirm this reading of rule 6 ("insert the registry row before you
check or add memberships"). If the rule must stay as written, retire the row on a foreign 409. Add
a test assertion that after the foreign-membership 409 there is no active registry row and no audit
entry for B.

### T1. Missing test: the Keycloak adapter has no test
`internal/identity/keycloak/integrationclient.go` (176 lines) has no test. The integration tests use
`fakeHostAdmin`, so CI does **not** run these paths against real Keycloak, whatever the hand-off says.
Not verified yet:
- the client registration service (onboarding account) accepts `serviceAccountsEnabled: true` with
  `publicClient: false`, and returns `secret` in the reply. A registration policy can drop or refuse
  these fields;
- the adopt path: a 400 "in use" reply, then a marked client is adopted and an unmarked client is
  `ErrClientConflict`;
- the service-account lookup by `service-account-<clientId>`;
- `TenantOrgID` with an exact alias search, and `BindServiceAccount` treating a 409 from org add as
  success when it runs twice;
- `HasForeignMembership` for another org and for a `/t/<other>` group.

Add a Keycloak-tagged test in `internal/identity/keycloak` next to the `EnsureHostClient` tests.
The fake proves the order of writes. Only this test proves the route works with Keycloak.

### S1. Spec drift: the gate scenario and the sync are not covered by this task's tests
The issue lists the gate scenario (403 `client_not_enabled`, 200 after the tenant PUT, 403 after
`disabled`) as one of this task's `//go:build integration` scenarios. The hand-off defers it to
TICK-813 and TICK-815. Those tests use a browser client. Nothing checks that an integration
client's `client_credentials` token (no `Origin`, `allowed_origins = []`) passes the gate. Add one
test with the integration body. The "runs (or schedules) the directory sync" outcome rests on the
periodic sync. That is acceptable if the Technical Lead agrees, and the runbook text should say how
long the account may wait.

### P1. Preference
- `validateRegistration` reuses `maxHostURIs` as the `groups` limit. A named constant is clearer.
- `RefusesBadTenantOrGroupsAndWritesNothing` passes today only because of B1. After the fix, check
  that it still asserts no write in the fake and no registry row for each case.

## What is good
- The order of writes matches rule 6. The crash-replay test asserts the registry row exists when
  the first membership is added, which is the right check.
- A second tenant with the same `client_id` is 409 before any Keycloak membership write, because
  the hash differs.
- Create-or-adopt with no delete compensation follows the TICK-814 pattern. The OpenAPI text covers
  the secret-once rule, retiring before delete or rename, and the ban on hand edits.
