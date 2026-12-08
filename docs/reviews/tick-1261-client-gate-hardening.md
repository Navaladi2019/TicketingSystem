# Review: TICK-1261 client gate hardening (PR #1081)

Reviewer: Quality, Testing & CI Advisor. Head `5c74cc7`, base `TICK-802/embedding-gate`.

**Verdict: APPROVE.** No Bug, Breaks-under or Spec-drift findings. All four scope items are done, and GitHub Actions `ci` is green (run 47327981332).

## Scope check

| Item | Result |
|---|---|
| 1. Pin test on the resolved import path | `withClientUses` parses each file with `go/ast` and checks the import path. `TestWithClientDetectorFixtures` covers an aliased import, a method value and a dot import. It also checks three cases that must not match: another package named `embedding`, an unrelated alias `e`, and a comment mention. |
| 2. `AND c.tenant_id = $2` in `PGStore.Lookup` | Present. `TestTick810ClientGateLookupUsesTheKey` (integration, real PG) passes, so the index probe is unchanged. |
| 3. `client_id` (azp, max 255) in the refusal log | Present, truncated by rune. The test checks for exactly 255 characters and that 256 never appear. |
| 4. `outcome` label on `embedding_client_gate_seconds` | `pass` / `refused` / `error`, with no tenant label. The test asserts the label is the only attribute. |

## CI evidence

- `unit` (`go test -race`): `internal/platform/clientgate` ok.
- `integration`: `TestTick810ClientGateLookupUsesTheKey` PASS.
- `integration-solo` (the CI-E2 server tests): all PASS. That covers DisableAndReenable, RefusesAClientTheTenantHasNotEnabled, OriginAllowList, PassesEnabledAndFirstParty, RefusesAnUnregisteredRealmClient, FirstPartyIsUnaffectedAndTenantIsTheTokens, WithoutAnyConfigurationRefuses and RefusalsDrawNoLimiterTokenAndCarryCORS.
- `lint`, `isolation`, `stack`, `full-suite` and `coverage` all succeeded.

## Findings (most severe first, none blocking)

1. **Missing test** (low). Nothing fails if someone deletes the new `c.tenant_id = $2` predicate. RLS still scopes the row, so the integration tests stay green, and `TestEnabledClientCarriesClientAndShareAndKeepsTenant` only checks the tenant the fake store receives, not the SQL. A test that would catch it: an integration test that looks up tenant B's client id while connected as a role that bypasses RLS (or with RLS off for the test session) and expects `found == false`. This is defence in depth, so the risk is low; it is fine to leave as is.
2. **Missing test** (low). The metric test covers only `refused`. Nothing asserts the `pass` and `error` outcomes. Two more table rows in `TestRefusalLogsTruncatedClientIDAndMetricHasOutcome` would cover them: an enabled row, and a store that returns an error.
3. **Preference.** In the metric test, `found = ...` is overwritten for each data point, so the last one decides. That is correct today because only one point exists, but `found = found || ...` would be safer.
4. **Preference.** With a dot import, the detector counts any identifier named `WithClient`, including a local declaration of that name. It can only give false positives, so it fails safe.

## Handbook

If the client gate's handbook page describes the metric, it should now mention the `outcome` label and the `client_id` refusal-log field. The Technical Lead's handbook task covers this.
