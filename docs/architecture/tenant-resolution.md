# Tenant resolution and the auth middleware (T17)

Scope: TICK-72. ADR-001 A.1 steps 2–5, PLAN-001 T17, TICK-93 (log ids,
baggage), TICK-69 security review (NULL links, missing row), T17a TICK-189
(tenant must be active), TICK-1494 (suspended tenant, ADR-016 D5).

Every `/api/v1` operation runs behind `internal/platform/auth`. It reads the
bearer token, calls `identity.IdentityResolver.Resolve`, and puts the
returned `identity.Principal` (tenant, principal, groups, IdP alias, client
id) in the request context. Handlers read it with `identity.FromContext` and
pass `TenantID` to `tenancy.InTenantTx`. Nothing reads a tenant from a header,
the query, the body or baggage.

`ClientID` is the verified token's `azp` (ADR-007 D2, TICK-811). `Resolve`
copies it after validation and never uses it in the tenant decision. No
header sets it. The client gate uses it only to refuse a request, and when it
lets an embedding client through it puts an `embedding.Client` in the context
(`internal/platform/embedding`, contract C1 of PLAN-008).

```mermaid
flowchart TD
  R[request] --> H{one Authorization:<br/>Bearer token?}
  H -- no --> I401[401 invalid_token]
  H -- yes --> V[keycloak.Adapter.Resolve:<br/>token validation, A.1 step 1]
  V -- refused --> I401
  V --> O{exactly one organization?}
  O -- no --> U401[401 tenant_unresolved]
  O -- yes --> B[Store.Binding iss, org id<br/>binding_lookup, no tenant set]
  B -- no row --> U401
  B -- 2+ rows / DB error --> E500[500 internal_error]
  B --> S[tenants.state of the bound tenant<br/>inside InTenantTx tenant]
  S -- DB error --> E500
  S --> C{idp claim absent,<br/>or a bound alias?}
  C -- no --> U401
  C -- yes --> P[Store.Principal tenant, sub<br/>inside InTenantTx tenant]
  P -- no row --> U401
  P --> L{federated_links known,<br/>all bound, enabled?}
  L -- no --> U401
  L -- yes --> A{tenant state?}
  A -- suspended --> F403[403 tenant_suspended]
  A -- provisioning or other --> U401
  A -- active --> OK[ctx += Principal → handler]
```

## Pieces

| Piece | Where |
| --- | --- |
| `identity.Store`, `Binding`, `PrincipalRecord`, `NewContext` / `FromContext` | `internal/identity` |
| A.1 steps 2–4 | `keycloak.Adapter.Resolve` (`Config.Store`) |
| PostgreSQL store, as `nava_app` | `internal/identity/pgstore` (query measured in [identity.md](../data/identity.md)) |
| Middleware, `nava.auth.requests{result}` | `internal/platform/auth` |
| `tenant_id`, `principal_id` on every log record after auth | `internal/platform/logging` |
| `nava.tenant_id` on the server span after auth (T17b) | `internal/platform/auth` |
| `GET /api/v1/me` | `internal/server/api.go` |
| Wiring, `NAVA_OIDC_ISSUERS` | `cmd/nava-core/identity.go` |
| Fake realm for tests outside the adapter | `internal/identity/keycloak/keycloaktest` |
| `embedding.Client`, `WithClient` / `FromContext` (C1) | `internal/platform/embedding` |

## Rules

- **Only an active tenant resolves (T17a).** `pgstore.Binding` reads the
  bound tenant's `tenants.state` right after the binding, as `nava_app`
  inside `InTenantTx(tenant)` (`tenants_tenant` shows only that row).
  `Resolve` decides on it last, after every other check. `suspended` is 403
  `tenant_suspended` (next rule); any other state but `active` is 401
  `tenant_unresolved` with the reason `tenant not active`. T21 onboarding invites the first admin and then
  activates the tenant in the same request; the admin can only sign in
  after accepting the invite and group sync recording the principal, so the
  first login lands after activation. If activation fails, the tenant stays
  `provisioning` and its logins are refused until the operator's retry
  activates it. No ADR exception is needed.
- **A suspended tenant is 403, for its real members only (ADR-016 D5).** A
  token that passes every other check gets `ErrTenantSuspended`, answered 403
  `tenant_suspended` with fixed text and no `WWW-Authenticate` (a new token
  would not help). A token that fails any other check gets the same 401, and
  logs the same reason, as while the tenant is active. The state is read on
  every request, so a suspension or reactivation takes effect on the next one.
  On operator routes such a token is a tenant token like any other: 403
  `forbidden`.
- **Fail closed.** `federated_links IS NULL` (sync has not recorded the
  links) and no `principals` row for `sub` are both 401
  `tenant_unresolved`, as are a disabled principal and a link to an IdP not
  bound to the tenant. With `NAVA_OIDC_ISSUERS` or `NAVA_DATABASE_URL`
  unset, nava-core refuses every token.
- **401 or 403 vs 500.** A refusal wraps `ErrInvalidToken`,
  `ErrTenantUnresolved` or `ErrTenantSuspended`. A store failure, or more than
  one binding row (impossible under `UNIQUE (issuer, org_id)`), wraps none and is answered 500, so a
  database outage never makes clients drop good tokens.
- **What is logged.** A refusal logs `code` and the resolver's fixed reason
  (`tenant_unresolved: federated links unknown`), never the token or a claim
  value. `tenant_id` and `principal_id` are log fields only, never metric
  attributes.
- **What is on the span (T17b, TICK-190).** Checked against the TICK-94
  item 3 span id policy and the T01g allow-list (`spanAttributeAllowed`,
  TICK-105):
  - **Tenant id: yes.** It is platform-generated and resolved server-side,
    and `nava.tenant_id` is already on the allow-list. After resolution the
    middleware sets it on the server span; a refused request has none.
  - **Principal id: no.** The policy keeps ids that identify a person off
    spans ("principal id goes in logs only"), so there is no
    `nava.principal_id` key and the allow-list would drop one. Adding it
    needs a new ruling on TICK-94 item 3.

## Tests

| Criterion | Test |
| --- | --- |
| Zero / two orgs, unbound `idp`, foreign link, NULL links, no row → 401 | `keycloak.TestResolveRefusals`, `TestContract`; against PostgreSQL `dbtest.TestT17RefusalsAgainstPostgres`; over HTTP `server.TestMeThroughKeycloakAdapter` |
| Suspended tenant → 403 on the next request, 200 after reactivation, for a user, a widget and an integration token; tenant B unaffected | `server.TestSuspendedTenantIsRefusedUntilReactivated` |
| Suspended tenant, token failing another check → the same 401 as for an active tenant | `keycloak.TestResolveSuspensionHiddenFromFailingTokens`; over HTTP and PostgreSQL `server.TestSuspensionIsHiddenFromTokensThatFailAnotherCheck` |
| Suspended tenant's token → 403 `forbidden` on every operator route | `server.TestSuspendedTenantTokenIsForbiddenOnEveryOperatorRoute` |
| Binding to a provisioning tenant → 401 `tenant not active`; active resolves | `keycloak.TestResolveTenantNotActive`; against PostgreSQL `dbtest.TestT17aRefusesNonActiveTenant`, `dbtest.TestT17aStoreReadsTenantState` |
| Forged tenant in query, header, body, baggage only touches A | CI-2 paths in `internal/tenancy/isolation/registry.go`, run by the HTTP runner; `server.TestMeIgnoresForgedTenant`; `auth.TestForgedBaggageIsNotInTheContext` |
| Handler log line carries both ids; no token in logs | `auth.TestHandlerLogCarriesTenantAndPrincipal`, `auth.TestRefusalLogsNoToken` |
| Error mapping, `WWW-Authenticate`, no echo | `server.TestMeRefusals` |
| Exported server span has `nava.tenant_id` after a 200, none after a 401, never a principal id | `auth.TestServerSpanCarriesTenantOnlyAfterAuth` |
| No tenant or principal on `nava.auth.requests` | `auth.TestMetricHasNoTenantAttribute` |
| `ClientID` is the token's `azp`; a forged `X-Client-Id` or `Nava-SDK` header does not change it | `auth.TestClientIDComesFromVerifiedAzp` |
| `azp` changes only `ClientID`: the same tenant and the same refusals for `nava-web` and `host-x` | `keycloak.TestResolveClientIDLeavesTenantDecision` |
