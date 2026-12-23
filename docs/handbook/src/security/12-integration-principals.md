---
title: "12. Integration principals: a host backend acts as itself in one tenant"
section: security
status: delivered
sources: [docs/adr/ADR-007-embedding-widget-and-sdk.md, docs/adr/ADR-007/spikes/s2-service-account-org.md, docs/data/identity.md, internal/server/operator_integration.go, internal/identity/keycloak/integrationclient.go, internal/groupsync/groupsync.go, internal/platform/clientgate/clientgate.go, internal/tenancy/isolation/ci_e5_integration_principal_isolation_test.go, db/grants.yaml, docs/security/accepted-risks.md]
evidence: [docs/acceptance/S24/README.md]
adrs: [ADR-007, ADR-001]
invariants: [I1, I2]
stories: [S24]
tables: [principals, embedding_client_registry, embedding_client]
packages: [internal/groupsync, internal/platform/clientgate, internal/tenancy/isolation]
tests: [TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath, TestCIE5IntegrationPrincipalACLAndMasks, TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal, TestCIE5IntegrationWritesAreAuditedAsItself, TestCIE5TenantBEnablingAsClientStaysInert, TestServiceAccountRecordedAsIntegrationPrincipal, TestServiceAccountNotInExactlyOneTenantIsRefused, TestServiceAccountJoiningSecondOrganizationIsTombstoned, TestServiceAccountKindMismatchIsTombstoned, TestRegistryChangeAppliesWithUnchangedSnapshot, TestRefusedIntegrationPrincipalRevives, TestRegisterIntegrationClientRefusesForeignMembershipAndAddsNothing, TestRegisterIntegrationClientForSecondTenantIs409AndAddsNoMembership, TestRegisterIntegrationClientConcurrentIdenticalRequestsReturnTheSecretOnce, TestIntegrationClientBindingAgainstKeycloak, TestServiceAccountTokenCannotActInAnyTenant]
---

Delivered by [S24](../stories/s24.md).

## Boundary

A **host backend** (a host app's server, no user present) reaches tenant data only as **its own integration principal**, in **exactly one tenant**, with **exactly its own groups' rights**. It can never act as a person, never name the tenant itself, and never reach a second tenant. It is a principal like any other after sign-in: the same tenant resolution (I2), the same RLS (I1), the same record ACL and masks, the same client gate as a browser host app.

## How the one tenant is enforced

There is no new branch in tenant resolution (spike S2). The tenant still comes only from the token's signed `organization` claim through `tenant_identity_binding` ([tenant resolution](02-tenant-resolution.md)). What S24 adds keeps that claim to one organization and keeps the principal row honest:

1. **Registration binds one tenant, before any membership.** `POST /api/v1/operator/embedding-clients` with `kind: integration` (operator token only) writes the Keycloak client, then the registry row, then the service account's organization and group memberships. A read-only check runs first: a service account already in another tenant's organization or `/t/` group is 409 and adds nothing (no registry row, no audit entry naming the other tenant). The same `client_id` for a second tenant is 409 before any membership write.
2. **Keycloak issues one organization or none.** A `client_credentials` token carries the `organization` claim only when the service account is in exactly one organization. In two, or when it asks for another tenant's `organization:<alias>`, the token has no claim and the API answers 401 `tenant_unresolved`, naming no tenant (kit S24.25, S24.33).
3. **Group sync records the principal only when everything agrees.** A user named `service-account-<clientId>` is a claim, not proof (Keycloak 26.8.1 sends no service-account marker). Sync confirms it against `embedding_client_registry` and records `kind = 'integration'`, `federated_links = []`, no email, only when the client is an active `integration` client, the account is in exactly one organization, that organization is bound to the tenant, and it is in no other tenant's `/t/` group. Otherwise it records nothing, tombstones an earlier row, warns with tenant and client id, and adds to `groupsync_integration_principals_refused`. A changed registry (a client retired) forces an apply on the next cycle.
4. **`kind` never changes.** `nava_groupsync` writes `principals.kind` on INSERT only (no UPDATE grant; its INSERT policy refuses the third kind, [`external`](../database/identity.md#outside-users-s69)). A row recorded with the other kind is tombstoned, never rewritten. `nava_groupsync` may read only `client_id, kind, state` of the registry.
5. **The tenant still opts in.** The client gate needs an `enabled` `embedding_client` row of the principal's tenant, exactly as for a browser host app ([host apps](11-host-apps.md)). A server sends no `Origin`, so `allowed_origins = []` and there is no origin check (AR-TICK-792-03). A disable is read on the next request, so even a token issued while enabled is refused.
6. **It acts as itself.** The audit actor is the integration principal and `via_client_id` is its client id. No header or parameter makes it act as another principal (CI-E5).

```mermaid
flowchart TD
  op["operator POST kind=integration, tenant_id A"] --> pre{"service account already in<br/>another tenant? same id for B?"}
  pre -- yes --> r409["409, nothing written"]
  pre -- no --> w["KC client -> registry row -> org A + groups"]
  w --> sync{"group sync: active integration client,<br/>one org bound to A, no other /t/ group?"}
  sync -- no --> ref["no row / tombstone, warn, counter"]
  sync -- yes --> p["principals: kind=integration, links []"]
  p --> tok{"client_credentials token:<br/>exactly one organization?"}
  tok -- no --> x401["401 tenant_unresolved"]
  tok -- yes --> gate{"client gate: A enabled it?"}
  gate -- no --> x403["403 client_not_enabled"]
  gate -- yes --> h["handler as the integration principal:<br/>RLS, ACL, masks; audit via_client_id"]
```

## Proving tests

| Attack | Test |
|---|---|
| The integration principal of A on every registered cross-tenant HTTP path | `TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath` (CI-E5, `internal/tenancy/isolation`) |
| Reading a record its groups have no access to, or a masked field | `TestCIE5IntegrationPrincipalACLAndMasks`: 404 like any principal, the field left out |
| A header or parameter that names another principal or tenant | `TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal` |
| A write audited as a person, or without the client | `TestCIE5IntegrationWritesAreAuditedAsItself` |
| Tenant B enables the same `client_id` | `TestCIE5TenantBEnablingAsClientStaysInert`: B's row grants A's principal nothing |
| The service account in a second organization or another tenant's group | `TestServiceAccountNotInExactlyOneTenantIsRefused`, `TestServiceAccountJoiningSecondOrganizationIsTombstoned`, `TestRefusedIntegrationPrincipalRevives` |
| A person whose username looks like a service account; a kind flip | `TestServiceAccountUsernameSquat` (CI-5, real Keycloak), `TestServiceAccountKindMismatchIsTombstoned` |
| Retiring the client while Keycloak is unchanged | `TestRegistryChangeAppliesWithUnchangedSnapshot` |
| Registering a client whose account is already in another tenant; the same id for a second tenant | `TestRegisterIntegrationClientRefusesForeignMembershipAndAddsNothing`, `TestRegisterIntegrationClientForSecondTenantIs409AndAddsNoMembership` |
| Two identical concurrent registrations lose or duplicate the secret | `TestRegisterIntegrationClientConcurrentIdenticalRequestsReturnTheSecretOnce` |
| Keycloak membership writes and checks against a real Keycloak | `TestIntegrationClientBindingAgainstKeycloak` (`internal/identitystack`, full CI only: label `ci:full`) |
| A platform service account (`nava-platform`, `nava-onboarding`) acting in a tenant | `TestServiceAccountTokenCannotActInAnyTenant`: they are in no organization, so no claim |

The kit samples the same attacks on a real stack ([S24 kit](../../../acceptance/S24/README.md), criterion 4 and the isolation check).

## The secret

The one-time `client_secret` is returned only by the call that created the Keycloak client, with `Cache-Control: no-store`, and never stored or logged by the platform. A replay gets `secret_note` instead. Rotation is a Keycloak runbook step ([rotate the secret](../operations/host-backends.md#3-rotate-the-secret)); it changes no membership. A leaked secret gives the holder exactly this principal's rights in its one tenant until it is rotated and the tenant admin disables the client.

## Accepted risks

<!-- gen:accepted-risks ids=AR-030,AR-038,AR-TICK-792-03 -->

In short: the onboarding account now holds `manage-users` (needed to add an organization member), which a stolen onboarding secret could misuse against an allow-listed operator (AR-030); group sync reads organizations realm-wide (AR-038); and a server caller has no origin check (AR-TICK-792-03).

## Related

- [Host apps: client gate and origin check](11-host-apps.md), the gate a backend passes too.
- [Identity boundary](07-identity-boundary.md), how sync tombstones and revives principals.
- [Registering a host backend](../operations/host-backends.md).
- Sync rules in full: [`docs/data/identity.md`](../../../data/identity.md#integration-principals-tick-821). [ADR-007](../adr/adr-007.md) D4, D13.
