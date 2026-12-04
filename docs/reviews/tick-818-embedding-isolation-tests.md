## TICK-818: adversarial isolation tests for host apps, origins and forged headers (PR #1085)

QA review of PR #1085 at `fae9bf58` (`TICK-818/embedding-isolation-tests` into
`TICK-802/embedding-gate`), 2026-12-04. Specs read: ADR-007 D2, D3,
ADR-007-A1, RFC-017 §8 (CI-E2, CI-E3, CI-E4), and the TICK-818 scope items 1 to 6.
The PR adds tests only; no feature code changes.

**Verdict: APPROVE.** There are no Bug, Breaks-under, Missing-test or
Spec-drift findings. Two Preference notes follow at the end.

### CI on the PR (run 47381663930)

Every job is green: `lint` (the first full lint run, since the author's local
`task lint` was cut off), `unit`, `integration`, `integration-solo`,
`isolation`, `stack`, `coverage`, `commit-check-budget`, `full-suite`, and the
govulncheck jobs. The job logs show that each new test ran and passed:

- `isolation`:
  - `TestCIE2aHostEnabledOnlyInARefusesBEverywhere`
  - `TestCIE2bForeignAliasResolvesNoTenant`
  - `TestCIE3OriginTricksAreRefusedUnlessExactlyListed`
  - `TestCIE3FirstPartyIsNotOriginChecked`
  - `TestTick818AdminACannotReachBsEmbeddingClient`
  - `TestCIE4RunnerSendsForgedHeadersOnEveryPath`
  - `TestRegisteredPaths`, with the forged headers on every path
- `integration`: `TestTick818GateLookupPredicateWithRLSBypassed`

The full `task test` was not run locally. CI's `unit`, `integration` and
`isolation` jobs together cover it.

### Mutation runs, reproduced independently in GitHub Actions

I did not take the PR body's red runs on trust. I pushed a probe branch,
`probe/TICK-818-mutation` (since deleted). It was `fae9bf58` with both
protections removed:

- `internal/server/api.go:263`: `authn.Middleware(gate.Handler(limit.Handler(gated)))` became `authn.Middleware(limit.Handler(gated))`.
- `internal/platform/clientgate/clientgate.go:70`: `AND c.tenant_id = $2` was dropped.

I ran it with `gh workflow run ci --ref probe/TICK-818-mutation -f runner=github`
(run 47382180020). Results:

| Mutation | Test | Result with the mutation |
|---|---|---|
| Gate removed | `TestCIE2aHostEnabledOnlyInARefusesBEverywhere` | FAIL. B's token through `ci-e2-host-only-a` gets `GET /api/v1/me` = 200 with B's groups (`/b-only-marker`). This happens with no extra header, with A's host Origin, and with the forged `X-Client-Id: nava-web` + `X-Tenant-Id: A`. |
| Gate removed | `TestCIE3OriginTricksAreRefusedUnlessExactlyListed` | FAIL. `Origin "null"` gets 200 with tenant A's `/me`. |
| Gate removed | existing unit tests `TestClientGateRefusalsDrawNoLimiterTokenAndCarryCORS` and `TestClientGateWithoutAnyConfigurationRefuses` | FAIL. These are pre-existing; they show the mutation really took effect. |
| Predicate removed | `TestTick818GateLookupPredicateWithRLSBypassed` | FAIL at `:59`: tenant A's lookup of `only-b` returns B's enabled row. Also FAIL at `:71`: an unknown tenant finds `shared`. **It was the only dbtest to fail.** The existing PR #1081 tests pass on RLS alone, so before this PR nothing caught removal of the predicate. |

Both claims in the PR body are real. Each failure is the intended assertion,
not a setup error.

### Scope coverage

| Scope item | Test | Covered |
|---|---|---|
| 1 CI-E4 forged headers on every registry path | `ForgedHeaders()` + `withForgedHeaders` in both runner entry points; `TestCIE4RunnerSendsForgedHeadersOnEveryPath` checks that the headers are really sent | yes |
| 2a CI-E2 (a) | `TestCIE2a...`, every `/api/v1` tenant route from the contract × 3 header sets, with positive controls (A via the host, B first-party) | yes, shown red |
| 2b CI-E2 (b) | `TestCIE2b...`, a claimless token plus A's org with B's IdP, 401 `tenant_unresolved` on every route | yes |
| 3 A's admin vs B's `embedding_client` | `TestTick818Admin...`, 12 spellings × GET/PUT, a byte snapshot of B's rows, leak checks | yes |
| 4 Origin tricks | `TestCIE3OriginTricks...`, 17 spellings plus a duplicate Origin header | yes, shown red |
| 5 First-party not origin-checked (D3) | `TestCIE3FirstPartyIsNotOriginChecked`, with the reason documented in the test | yes |
| 6 `PGStore.Lookup` predicate with RLS bypassed | `TestTick818GateLookupPredicateWithRLSBypassed`, which first proves the pool sees all rows | yes, shown red |

### Findings

1. **Preference.** `internal/tenancy/isolation/ci_e_hostapp_isolation_test.go:503` `withForgedHeaders` matches keys by map lookup. A caller's `http.Header` literal with a non-canonical key (such as `"X-Tenant-ID"`) would not match `X-Tenant-Id`. Then `req.Header.Add` sends both values, and the path no longer "keeps its own value". No caller does this today. Canonicalising with `http.CanonicalHeaderKey` would close it.
2. **Preference.** In `TestTick818AdminACannotReachBsEmbeddingClient`, A's PUTs have no status assertion. The B-row snapshot and the leak checks are what catch a regression, and that is enough. An explicit "never 200 on B's row" would make a failure easier to read.

The PR author's findings 2 and 3 (the EXPLAIN on a copied query, and `embeddingclients.Store` relying on RLS alone) are tracked in TICK-1276, outside this PR.
