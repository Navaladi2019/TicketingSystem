---
title: "11. Host apps: client gate and origin check"
section: security
status: delivered
sources: [docs/adr/ADR-007-embedding-widget-and-sdk.md, docs/adr/ADR-007-A1-org-alias-mandatory.md, internal/platform/clientgate/clientgate.go, internal/platform/cors/cors.go, internal/platform/embedding/embedding.go, internal/platform/ratelimit/ratelimit.go, internal/server/api.go, internal/server/embeddingclients.go, docs/reviews/tick-818-embedding-isolation-tests.md, docs/security/accepted-risks.md, docs/adr/ADR-007-A2-requester-widget-v2.md, internal/server/records_transitions.go, internal/tenantsettings/theme/theme.go, docs/embedding/widget-v2.md, widget/src/v2/base.ts, widget/src/v2/request.ts, widget/src/v2/my-requests.ts, widget/test/v2-security.test.ts, widget/test/v2-request-security.test.ts, internal/embedbundle/embedbundle.go]
evidence: [docs/acceptance/S23/README.md, docs/reviews/tick-818-embedding-isolation-tests.md]
adrs: [ADR-007, ADR-007-A1, ADR-007-A2, ADR-001, ADR-012-E7, ADR-017]
invariants: [I1, I2]
stories: [S23, S50, S51, S69, S70]
tables: [embedding_client, embedding_client_registry, tenant_theme]
packages: [internal/platform/clientgate, internal/platform/cors, internal/platform/embedding, internal/tenancy/isolation]
tests: [TestFirstPartyPassesWithNoLookupAndNoClient, TestEmptyClientIDIsRefusedNotFirstParty, TestUnknownClientFailsClosed, TestRefusedStates, TestOriginNotListedIsRefused, TestOnlyTheGateSetsTheClient, TestEnabledClientCarriesClientAndShareAndKeepsTenant, TestClientIDComesFromVerifiedAzp, TestCORSHeadersOnEveryStatus, TestCORSPreflightSkipsAuthn, TestCIE2aHostEnabledOnlyInARefusesBEverywhere, TestCIE2bForeignAliasResolvesNoTenant, TestCIE3OriginTricksAreRefusedUnlessExactlyListed, TestCIE3FirstPartyIsNotOriginChecked, TestCIE4RunnerSendsForgedHeadersOnEveryPath, TestTick818AdminACannotReachBsEmbeddingClient, TestCIE16SignInPairIsTheCallersOwn, TestCIE16PutBodyCarryingAnotherTenantsPair, TestCIE16IdPHintReadsNoBindingTable, TestE14, TestClientGateFrontsTheTransitionsRoutes, TestClientGateFrontsTheThemeRead, TestTenantThemeIsolation, TestTenantThemeCorpusRefused, TestTransitionsOfAnotherTenantsRecordAreNotFound, TestTransitionsHonourAMaskOnState, TestEmbedV2CannotTunnelPastAuthn, TestPortalClientIDPairings, TestPortalHalfUsedUpStaffStillGetThrough, TestOnlyPortalsessionAssignsThePortalClientID, TestValidateRegistrationRefusesThePortalClientID, TestFirstPartyClientsRefusesThePortalClientID, TestTick1730ApprovalThroughAHostApplicationIsRefused, TestTick1730RejectThroughAHostApplication]
---

Delivered by [S23](../stories/s23.md).

## Boundary

A token issued to a **host app** (a Keycloak client that is not one of the platform's own) reaches tenant data only if **that tenant** enabled that host app, and, when the request comes from a browser, only from a web origin the tenant listed. The host app never chooses the tenant: the tenant still comes only from the token's signed `organization` claim through the binding ([tenant resolution](02-tenant-resolution.md), I2). The gate can only refuse; it never sets or changes the tenant.

## Enforcement point

The request chain of a tenant route is `cors -> authn -> external gate -> clientgate -> ratelimit -> idempotency` (`internal/server/api.go`).

- **`internal/platform/cors`** is outermost, so every answer, 401, 403 and 429 included, is readable by the browser. Echoing the `Origin` is not an access decision: a preflight carries no token and touches no database. `Access-Control-Allow-Credentials` is never set: the API uses bearer tokens, not cookies.
- **`identity.Principal.ClientID`** is the verified token's `azp`, set only by the resolver (`TestClientIDComesFromVerifiedAzp`).
- **`internal/platform/clientgate`**:
  1. A `ClientID` in `NAVA_FIRST_PARTY_CLIENTS` passes with no lookup. nava-core refuses to start with that list empty. nava-onboard reads the same list and refuses to register a host app under one of those ids (409 `embedding_client_exists`).
  2. An empty `ClientID` is refused outright. Any other client needs an `enabled` `embedding_client` row **of the principal's tenant** whose registry entry is `active`; otherwise 403 `client_not_enabled`. This is also what stops the [retired integration accounts](12-integration-principals.md) at once. The gate fails closed: a realm client that is neither first-party nor registered and enabled is refused, even with the API audience.
  3. With an `Origin` header, the origin must be exactly on `allowed_origins`; otherwise 403 `origin_not_allowed`. With no `Origin` (a server caller) there is no origin check (AR-TICK-792-03).
  4. The row is read on every request, no cache, so a disable takes effect on the next request. Only the gate writes the request's `embedding.Client` (contract C1, `TestOnlyTheGateSetsTheClient`).
- **The rate limiter** then draws one token from the tenant's bucket and one from the `(tenant, client)` sub-bucket sized by `rate_limit_share`, both or neither, so a throttled host app never spends the tenant's tokens.
- **The tenant admin routes** `GET`/`PUT /api/v1/embedding-clients/{client_id}` check the tenant-admin right first, inside the transaction, before any lookup. Another tenant's `client_id` is the same 404 as an unknown one, and a non-admin gets the same 403 whether the row exists or not. `organization_alias` and `idp_hint` are derived from the caller's tenant id and read from no table; `PUT` refuses them as input with 400 `unknown_field`.

```mermaid
flowchart TD
  r["request: Bearer token, maybe Origin"] --> c["cors: echo Origin, Vary: Origin"]
  c --> a{"authn: token -> Principal<br/>(tenant from organization, ClientID = azp)"}
  a -- no tenant --> x1["401 tenant_unresolved"]
  a --> fp{"ClientID first-party?"}
  fp -- yes --> rl
  fp -- no --> row{"embedding_client of this tenant:<br/>enabled, registry active?"}
  row -- no --> x2["403 client_not_enabled"]
  row --> o{"Origin present and not listed?"}
  o -- yes --> x3["403 origin_not_allowed"]
  o -- no --> rl{"tenant bucket + client sub-bucket"}
  rl -- empty --> x4["429 rate_limited"]
  rl --> h["handler, InTenantTx(principal tenant)"]
```

## Proving tests

| Attack | Test |
|---|---|
| A host app enabled only in tenant A, used with a tenant B token | `TestCIE2aHostEnabledOnlyInARefusesBEverywhere` (CI-E2a): 403 on every registered path, no body names A |
| A's organization alias with B's IdP | `TestCIE2bForeignAliasResolvesNoTenant` (CI-E2b): no `organization` claim, 401 |
| Origin tricks: case, trailing slash, port, scheme, suffix, `null` | `TestCIE3OriginTricksAreRefusedUnlessExactlyListed` (CI-E3); first-party is not origin-checked, `TestCIE3FirstPartyIsNotOriginChecked` |
| Forged tenant and client headers on every path | `TestCIE4RunnerSendsForgedHeadersOnEveryPath` (CI-E4) |
| Admin A reading or changing B's row | `TestTick818AdminACannotReachBsEmbeddingClient`, `TestCIE16PutBodyCarryingAnotherTenantsPair` |
| The sign-in pair names another tenant or reads a binding table | `TestCIE16SignInPairIsTheCallersOwn`, `TestCIE16IdPHintReadsNoBindingTable` (CI-E16) |
| Unknown, disabled, retired or empty client; unlisted origin | `TestUnknownClientFailsClosed`, `TestRefusedStates`, `TestEmptyClientIDIsRefusedNotFirstParty`, `TestOriginNotListedIsRefused` |
| S50: a host app that is not enabled, or an unlisted origin, on the transitions routes or the theme read | `TestClientGateFrontsTheTransitionsRoutes` (CI-E), `TestClientGateFrontsTheThemeRead`: 403 `client_not_enabled` or `origin_not_allowed` |
| A browser cannot read a refusal | `TestCORSHeadersOnEveryStatus`, `TestCORSPreflightSkipsAuthn` |
| Keycloak issues a token naming an organization the user is not in | `TestE14` (CI-E14a to d, CI-E15, `internal/identitystack`), **full CI only**: label a PR `ci:full` when it touches `internal/identity/`, `internal/identitystack/`, `deploy/compose/keycloak/` or `scripts/ci/identity-attacks.sh` |

The isolation tests live in `internal/tenancy/isolation` and run in the `isolation` CI job. The review of the suite is [`docs/reviews/tick-818-embedding-isolation-tests.md`](../../../reviews/tick-818-embedding-isolation-tests.md).

## S50: transitions and the theme

Delivered by [S50](../stories/s50.md). The new routes sit behind the same request chain, so the gate needed no change. What S50 changes for a host app:

- **A host app's token can now change a record's state.** Through `POST …/transitions` it can make the moves its user may make, such as reopen or cancel. That raises what a stolen token can do, so RR1 (`AR-TICK-792-01`) was **re-rated** by [ADR-007-A2](../adr/adr-007-a2.md). Requester portals often load chat, analytics or tag-manager scripts, so a hostile script on the page is now an expected case. It stays **Medium**, because the old limits hold: a token of 5 minutes or less, our audience only, the client gate, the origin list, ACLs and masks. The host page must use a strict CSP or SRI, and `getToken` must return a fresh token each time and never store it. If a tenant reports a compromised script, the iframe is the planned answer.
- **A tenant's theme is text we will put into a page.** CSP does not check style sheets built in JavaScript, so the server's [value format](../system/tenant-theme.md#what-can-be-set) is the **only** control against CSS injection: `AR-TICK-1397-01`, **Low**. Only a tenant admin can save a theme, only that tenant's users read it, and only the hosted portal applies it ([S52](../stories/s52.md), story branch). The portal and the admin preview check each value again and set it with `setProperty`, never as CSS text ([how](../system/console-portal.md#the-tenants-theme-s52)). Review the risk if the format ever allows `(` or a new kind of setting.

| Attack | Test |
|---|---|
| Tenant A lists or makes moves on tenant B's record | the missing-record 404: `TestTransitionsOfAnotherTenantsRecordAreNotFound` |
| List or make moves on another requester's record in the same tenant | the missing-record 404: `TestTransitionsOfAnotherRequestersRecordAreNotFound` |
| Use a transition to get around a field mask on `state` | `TestTransitionsHonourAMaskOnState` |
| Read or write another tenant's theme | `TestTenantThemeIsolation` |
| Save CSS as a theme value | `TestTenantThemeCorpusRefused`, over the S3 corpus |
| Get CSS past the browser's own check (S52) | `console/test/unit/theme.test.ts`, over the same corpus |
| Tenant A's theme stays on screen after a sign-out or tenant switch (S52) | `console/test/component/theme-isolation.test.tsx`; with a real sign-in as tenant B, `console/e2e/theme-stack.spec.ts` (**full CI only**) |

## S69: the reserved client id `nava-portal`

[S69](../stories/s69.md), [ADR-017](../adr/adr-017.md) D16. Outside users
come through a support page of our own ([S70](../stories/s70.md)), under the client id `nava-portal`. The
gate ties the id and the kind of caller together:

| Caller | Client id | Answer |
|---|---|---|
| Outside user | `nava-portal` | Passes with no lookup, on **half** the tenant's request rate, so customers can't use up the staff's share |
| Outside user | any other | 403 `client_not_enabled` |
| Staff or integration | `nava-portal` | 403 `client_not_enabled` |

Nobody else can take the id (`TestPortalClientIDPairings`,
`TestPortalHalfUsedUpStaffStillGetThrough`):

- a Keycloak token that carries it is 401 `invalid_token`;
- registering a host app or backend with it is 422 `invalid_embedding_client` at `/client_id`;
- `nava-core` and `nava-onboard` refuse to start when `NAVA_FIRST_PARTY_CLIENTS` contains it.

## S51: the requester screens on a host page

[S51](../stories/s51.md) (story branch) puts three more of our elements on a host app's page ([how to embed them](../operations/requester-widget.md)). They use the same API, gate and origin list, so the server's boundary did not move. The risk is in the browser: the elements run in the host's page, where any script can read the user's token (RR1, `AR-TICK-792-01`).

**What the host page must do:**

- **A strict CSP and SRI.** The CSP keeps other scripts out, and its `connect-src` limits where a stolen token could go. SRI refuses a changed copy of our script, but does nothing about other scripts, so ADR-007-A2's minimum of one or the other is best read as both.
- **`getToken` returns a fresh token on each call and never stores one**: not in `localStorage`, `sessionStorage` or a cookie. A token lives 5 minutes or less.
- **On sign-out or a user switch, set `getToken = undefined`**, then the next user's function.

**What the elements do:**

| Attack or mistake | What happens | Test |
|---|---|---|
| Another user signs in while a comment, action or new request waits for a token | It is refused, never sent as the next user, also during the retry after a `401` | `widget/test/v2-request-security.test.ts`, `v2-security.test.ts` |
| Sign-out while a read is running | The element is already empty; the answer is dropped | `v2-behaviour.test.ts` |
| HTML in a title, comment, field, label or button name | Shown as text; no element is created | `v2-request-security.test.ts` |
| A token quoted in an error | `nava-error` and the page get fixed text instead | `v2-security.test.ts` and the browser test of the same name |
| An `href-template` that runs script, or leaves the site by accident | No link is made | `v2-security.test.ts` and the browser test of the same name |
| An agent opens the page, so the API sends them work notes | They are not drawn. Comments are always posted as public | `v2-request-security.test.ts` |
| A commenter passes for staff | Nobody is labelled as staff: "You", the author's name, or "User". A chosen name can still mislead (`AR-TICK-1409-01`) | `v2-request-security.test.ts` |
| A path under `/embed/v2/` used to reach the API without a token | Refused | `TestEmbedV2CannotTunnelPastAuthn` |

One event outlives a sign-out: `nava-created` still fires if the record was saved, with its ids only.

## What a host app's token cannot do: approve wider access

A tenant admin's token that came through a host app cannot approve an access change request. `authz.checkApprover` refuses it with `403 forbidden` when the client gate recorded an `embedding.Client`, for `browser` and `integration` host apps alike, and nothing is written. Otherwise a script on the host page could take the token (RR1, `AR-TICK-792-01`) and act as the second admin of the [two-person rule](09-acl-masks-read.md#two-person-approval-s53). Filing, rejecting and withdrawing a request still work from a host app, because none of them widens access; the approver is not shown which application filed a request. Tests: `TestTick1730ApprovalThroughAHostApplicationIsRefused`, `TestTick1730RejectThroughAHostApplication`. Decided in [ADR-012-E7](../adr/adr-012-e7.md). This holds only while no host app is listed in `NAVA_FIRST_PARTY_CLIENTS` and `nava-web` has exact redirect addresses on our own origin.

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-792-01,AR-TICK-792-02,AR-TICK-792-03,AR-S23-01,AR-TICK-843-01,AR-TICK-843-02,AR-TICK-843-03,AR-TICK-843-04,AR-TICK-843-05,AR-TICK-1397-01,AR-TICK-1409-01 -->

In short: the host page can read the embedded user's token (RR1); the theme's value format is the only control against CSS injection (`AR-TICK-1397-01`); a user who can edit their own name can choose a misleading one, such as "Support", on their comments (`AR-TICK-1409-01`); a request with no `Origin` skips the origin check; sub-buckets are per replica (RR4); and the ADR-007-A1 sign-in residuals RR-A1-1 to RR-A1-4 and RR-A1-6 are UX costs (a prompt, a 401 on a first brokered sign-in), never a token for a tenant the user is not in.

## Related

- [Tenant resolution](02-tenant-resolution.md), the step that sets `Principal.ClientID`.
- [API errors and the request chain](../system/api-errors.md#request-chain-cors-and-the-client-gate).
- [Host apps in the database](../database/embedding.md) and [registering a host app](../operations/host-apps.md).
- [Integration principals](12-integration-principals.md): the retired sign-ins of customers' servers, and what keeps them closed (S24, ADR-007-A3).
- [ADR-007](../adr/adr-007.md), [ADR-007-A1](../adr/adr-007-a1.md).
