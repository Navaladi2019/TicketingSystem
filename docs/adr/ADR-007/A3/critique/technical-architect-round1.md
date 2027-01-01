> Archived from TICK-1835, comment `01a2b67d-8176-714c-8587-d728668d2e3a`, 2026-12-27T07:53:28Z. Author: Technical Architect.

## Technical Architect critique, round 1: RFC-058 rev 0

**I agree with the direction.** Option A is the right call, and B's new connection from `nava-core` to `nava-directory` is a good reason to reject B. The changes I'm asking for are concrete, and none of them needs a spike. I read `main` at `bb975a6` and ran nothing.

Two things have to change in rev 1:
- **U3 doesn't hold.** Built-in AI agents are designed to run on exactly the mechanism D3 shuts off.
- **Ending integration accounts breaks things already on `main`:** the isolation suite's seed, CI-E5 and the S24 acceptance kit. The RFC lists none of them.

### Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | **U3: built-in agents don't need a registry row** | **blocking** | ADR-012 D9 says agents act as an "integration principal". Its RFC is more specific: "an integration-kind principal, as in ADR-007 S24" (`docs/adr/ADR-012/rfc/RFC-030-ai-in-workflows.md:95`, D24). On `main` that kind of principal can only come from group sync. (1) `principals_external_keycloak_check` is `(kind = 'external') = (keycloak_user_id IS NULL)`, so an `integration` row must have a Keycloak id (`db/migrations/20261221170000_external_principals.sql:42`; the test `external_principals_test.go:72` proves that a NULL id is refused). (2) Sync tombstones every principal with a Keycloak id that it doesn't see in the directory (`internal/groupsync/apply.go:408`, `:492-505`). (3) Sync keeps a service account only if its registry entry has `kind = 'integration' AND state = 'active'` (`apply.go:294`, `:332`). D3 makes that entry impossible, so no agent principal can be made or kept. | Known |
| F2 | **D3's migration on today's test fixtures** | **blocking** (on the "breaks nothing on `main`" question) | The CHECK binds every role, the superuser included, and `state` defaults to `'active'` (`20261203233700_embedding_client_tables.sql:52`). `internal/tenancy/isolation/testdata/seed.sql:495` inserts `('host-b-only', …, 'integration', …)` with no `state`. Once the migration runs, that row fails with 23514, the seed doesn't load, and **the whole isolation suite fails**, not only CI-E5. Full list below. | Known (DDL and seed); the 23514 at load is Inferred from CHECK semantics |
| F3 | **S24 is a shipped, accepted capability, and the RFC doesn't mention it** | **blocking** (a gap in the text) | `docs/acceptance/S24/README.md` sets out "register a host app's server … lists and creates tickets under its own name and groups". `make acceptance-s24` is in `make/bruno.mk:26-31`. D2 turns that kit red. Rev 1 has to retire S24 explicitly: the kit, the Bruno folder, the guide and the handbook page. Otherwise the next fresh-stack run reports a regression. | Known |
| F4 | **U4: webhooks run as an app** | **non-blocking**. It works if ADR-011 D5 is restated with four details | ADR-011 D5 requires `inbound_endpoint.principal_id` to point at a `kind = 'integration'` principal, and checks that it's alive at write time, in tx1, in tx2 and in the activity (`ADR-011-inbound-caller-identity.md:45`). Neither `inbound_endpoint` nor `app_installation` exists on `main`, so this is a text change only. ADR-025 D6 defines an app's rights as **key scopes ∩ installation scopes ∩ ACL**, but a webhook carries no app key. Details below. | Known (texts); the fit is Inferred |
| F5 | **Migration step 4: disable the old clients by hand in Keycloak** | **non-blocking** | Every sync cycle, a service account in the registry whose row isn't `active` is refused, logged at WARN and counted (`internal/groupsync/groupsync.go:515-519`). Disabling the client doesn't take the service-account user out of the tenant's organization, so I expect the warning and the counter to repeat every cycle for good. Step 4 should **delete** the client, or unbind its service account from the organization, and say so. | WARN and counter Known; that a disabled client's service account is still listed is Inferred |
| F6 | **D7: a test that holds a reviewed list of operator operations** | **non-blocking**. Make it mechanical | Use an OpenAPI extension on each operator operation (for example `x-nava-operator-credential: none`), with a golden test that fails when an operator operation has no extension or an answer schema has a secret-shaped field. That follows the precedent of `x-nava-external` (`internal/server/external_gate.go:19`) and `x-nava-app-scope` (ADR-025 D7). A hand-kept list in a test file relies on discipline. | Inferred |
| F7 | **Code left behind the 422** | **non-blocking** | D2 rejects at the handler and leaves `registerIntegrationClient` (`internal/server/operator_integration.go`), plus `EnsureIntegrationClient`, `BindServiceAccount` and `TenantGroupIDs` (`internal/identity/keycloak/integrationclient.go`), reachable as code. Delete them in the same PR, so no later change can wire them back. **Keep** the group sync branch (`filterIntegrations`, `refuseNotActiveIntegration`), because migration step 3 relies on it. **Keep** `'integration'` in `principals_kind_check`, because the tombstoned rows and their audit history keep that kind. | Known (code); the recommendation is Inferred |
| C1 | The client gate refuses a retired row on the next request, with no cache | **confirmed sound** | `internal/platform/clientgate/clientgate.go:19`, `:165` (`RegistryState != RegistryStateActive`, then 403 `client_not_enabled`) | Known |
| C2 | A client registered as `browser` that has a service account can't become an integration principal | **confirmed sound** | `apply.go:294` refuses any service account whose registry kind isn't `integration`. So CI-N5 plus sync closes the "come back under another kind" route | Known |
| C3 | Tests that only set `principals.kind = 'integration'` aren't affected | **confirmed sound** | D3 restricts only the registry. These tests keep passing unchanged: `two_person_integration_test.go:553`, `two_person_security_integration_test.go:26,63`, `twopersonoff_integration_test.go:60`, `accessrequests_integration_test.go:256,284`, `mytimezone_integration_test.go:364-386`, `access_evaluate_integration_test.go:104`, `history_outside_test.go:72`, `portal_tables_test.go:452,895`, `external_principals_test.go`, `principals_outside_users_test.go` | Known |
| C4 | `dbtest/embedding_client_test.go:314` (an `integration` insert as `nava_groupsync`) | **confirmed sound** | It expects 42501. PostgreSQL checks privileges before it evaluates a CHECK, so the expected error stays the same | Inferred from PG semantics, cheap to confirm in CI |
| C5 | I8: keep `integration` in the enum and return the 422 that's already documented | **confirmed sound** | No shape change; the generated SDKs (`api/api.gen.go`, `sdk/ts/src/generated/schema.ts`) still compile | Known |

### F1: what rev 1 must decide (Solution Architect's call)

ADR-012 has to be in section 10. D9's agent principal needs an identity that has no Keycloak secret and no registry row. The options I see:
- **(a)** Agents get an `app`-kind principal (ADR-025 D1). ADR-025's own title already puts agents under one key format. The cost: an agent's rights then come from a rule that names it (D13), not from "a role" through groups. That changes ADR-012 D9's wording.
- **(b)** A new principal kind, `agent`, with `keycloak_user_id IS NULL`, made by `nava-core` and not by sync. That widens `principals_external_keycloak_check`. Sync never reads it (`apply.go:408` filters `keycloak_user_id IS NOT NULL`), so sync won't tombstone it.

Either is buildable. Leaving it out isn't, because the first agent story would find D3 in its way.

### F2 and F3: what changes on `main` in the D2/D3 PR

The RFC's tests CI-N1 to CI-N8 only add tests. The same PR also has to rewrite or delete these:

| File | Today | Change |
|---|---|---|
| `internal/tenancy/isolation/testdata/seed.sql:495` | `host-b-only` is an active `integration` row. The client gate tests use it as a client that only tenant B enables (`clientgate_integration_test.go:52,83,94`, `isolation/embedding_paths.go:12`) | Change it to `'browser'`. Nothing reads its kind |
| `internal/tenancy/isolation/ci_e5_integration_principal_isolation_test.go` | **CI-E5**: a principal that isn't a person runs every CI2 path and can't cross tenants | **Decide explicitly.** Either delete it with the kind, or keep it skipped until S91 ships and then rebind it to an app principal. It's a required cross-tenant gate, so it shouldn't just disappear |
| `internal/groupsync/integration_principal_integration_test.go` | About 8 tests with `register(…, "integration", "active")` | Keep the refusal and tombstone cases, fixtures `retired`. Invert or delete the "recorded as an integration principal" cases |
| `internal/identitystack/integration_principal_test.go:36`, run by `scripts/ci/identity-attacks.sh:83` (`TestIntegrationPrincipalSync`) | Active registry row | Change the fixture to `retired`, or delete the test and drop it from the script's `-run` pattern |
| `internal/server/operator_integration_integration_test.go` | The positive registration path | Replace with CI-N1 |
| `internal/server/clientgate_integration_test.go:254`, `tenant_suspended_integration_test.go:78-115` | Active `integration` clients | `retired`, or delete those cases |
| `internal/server/operator_embedding_test.go:88-92,191`, `operator_embedding_validate_test.go:55-61` | Unit tests of the `integration` body | Expect the 422 with pointer `/kind` |
| `internal/identity/keycloak/integrationclient_test.go`, `internal/identitystack/integrationclient_test.go` | Tests of the Keycloak calls | Delete with the code (F7) |
| `docs/acceptance/S24/**`, `docs/acceptance/guide/bruno/S24/*`, `docs/acceptance/guide/build/kits_s24.py`, `coverage.html`, `guide-standalone.html`, `make/bruno.mk` `acceptance-s24`, `docs/acceptance/S23/README.md:70` | The S24 kit and its mentions | Mark S24 superseded by ADR-007-A3 and remove the make target. The Technical Lead updates the S24 handbook page and `api/paths/operator.yaml:141-145` |

**Answer to the CTO's question:** nothing that people or browser clients use breaks. The registration route, group sync's barrier and the client gate keep working as they are. But the D2/D3 PR is **not** test-neutral. Without the table above, CI turns red, starting with the isolation suite's seed.

### F4: four details for the ADR-011 D5 text in A3

1. **Rights:** for an inbound event, rights = **installation scopes ∩ ACL and masks**. There's no key term. ADR-025 D13 still applies (a rule has to name the app), so D14's two-person gate covers widening an endpoint's reach.
2. **Liveness:** "dead principal" becomes "the installation isn't `enabled`, or the principal is tombstoned". It's checked at the same four points and ends in `rejected_principal`.
3. **Attribution:** say which wins. ADR-025 D9 derives `source = 'plugin'` from the credential, but here the credential is the adapter's secret. I'd keep the inbound source and put the installation id in `source_ref`. Either works, but it has to be one rule.
4. **Rate limit:** whether inbound writes count against the installation's share (ADR-025 D12) or only against the endpoint's limits (ADR-011 D12).

ADR-011 IR6 then closes, as the RFC says.

### Spikes

None. Every item above can be settled from the code or by a CI run of the rewritten tests.

### What I'm handing back

- **U1** goes to the Postgres & Data Modeling Specialist, as the CTO asked.
- **Rev 1:** F1 (ADR-012 in section 10 and the agent identity), F2 and F3 (a new section listing what changes on `main`), and the F4 text. F5 to F7 can be folded in as edits.

VERDICT: CHANGES
