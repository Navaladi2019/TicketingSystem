---
title: "12. Integration principals: closed, and what keeps them closed"
section: security
status: delivered
sources: [docs/adr/ADR-007-A3-operators-create-no-ticket-sign-in.md, docs/adr/ADR-007-embedding-widget-and-sdk.md, docs/data/identity.md, db/migrations/20261229174000_retire_integration_clients.sql, internal/server/operator_embedding.go, internal/identity/keycloak/hostclient.go, internal/groupsync/groupsync.go, internal/platform/clientgate/clientgate.go, internal/tenancy/isolation/ci_e5_integration_principal_isolation_test.go, api/operator_credential_test.go, tools/realm-upgrade/realm-upgrade.mjs, db/grants.yaml, docs/security/accepted-risks.md]
evidence: [docs/acceptance/S24/README.md]
adrs: [ADR-007, ADR-007-A3, ADR-001]
invariants: [I1, I2, I3]
stories: [S24]
tables: [principals, embedding_client_registry, embedding_client, platform_audit_log]
operations: [registerEmbeddingClient]
packages: [internal/groupsync, internal/platform/clientgate, internal/tenancy/isolation]
tests: [TestRegisterIntegrationClientIsRefusedAndWritesNothing, TestRegisterEmbeddingClientRefusesIntegrationFirst, TestRegisterRetiredIntegrationIDAsBrowserIs409, TestEnsureHostClientCreatesTheS1Shape, TestEnsureHostClientNeverAdoptsAnUnmarkedOrDifferentClient, TestEnsureHostClientAgainstKeycloak, TestRetiredIntegrationAccountReadsNoTicket, TestTICK1898RetireIntegrationClients, TestTICK1898RetireWithNoIntegrationClient, TestTICK1898NoRoleActivatesAnIntegrationClient, TestClientGateRefusesARetiredIntegrationClient, TestIntegrationRefusal, TestRetiredServiceAccountIsNotRecorded, TestRegisteredServiceAccountIsRefused, TestRecordedIntegrationPrincipalIsClosed, TestServiceAccountRecordedAsPersonIsClosed, TestRegistryChangeAppliesWithUnchangedSnapshot, TestIntegrationPrincipalSync, TestServiceAccountUsernameSquat, TestServiceAccountTokenCannotActInAnyTenant, TestCheckIntegrationClientsUntilTheLastIsDeleted, TestNoOperatorOperationHandsOutACredential, TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath, TestCIE5IntegrationPrincipalACLAndMasks, TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal, TestCIE5IntegrationWritesAreAuditedAsItself, TestCIE5TenantBEnablingAsClientStaysInert]
---

**This way in is closed ([ADR-007-A3](../adr/adr-007-a3.md), TICK-1898).** An **integration account** was a sign-in for a customer's own server, registered by our staff ([S24](../stories/s24.md)). Whoever registered it saw its password. Once the customer switched the account on, that person could read the customer's tickets without approval, end time or log.

**On `main`, not yet on every installation.** The accounts of an installation are closed once the migration has run there, and gone once the [retirement runbook](../../../operator/retire-integration-accounts.md) has passed its last step.

## Boundary

- **No new account.** No operator route, and no database role, can add an active integration account or revive a retired one.
- **An old account reads and writes nothing,** also when someone still has its password and its client is still in Keycloak.
- **Accounts that aren't people still can't cross tenants.** The kind `integration` stays in `principals` for closed accounts and their history, and CI-E5 still runs against such an account.

## What keeps the old accounts closed

| Guard | What it does |
|---|---|
| **The API** | `POST /api/v1/operator/embedding-clients` answers `kind: integration` with 422 `invalid_embedding_client`, pointer `/kind`, rule `not_available`. It calls no Keycloak and writes nothing |
| **The database check** | `embedding_client_registry_integration_retired_check`: `kind <> 'integration' OR state = 'retired'`. It binds every role, the table's owner included, so a bug in `nava-onboard` or a takeover of it can't get past it |
| **The client gate** | Reads the registry on every request. A retired client gets 403 `client_not_enabled`, even with a token issued before, and even if the customer had enabled it ([host apps](11-host-apps.md)) |
| **Enabling** | `GET` and `PUT /api/v1/embedding-clients/{client_id}` answer 404 for a retired account, so the customer's administrator can't switch it on again |
| **Group sync** | Its next cycle closes the account's `principals` row and drops its groups. From then on a token gets 401 `tenant_unresolved`. It never records the account as a person, because the retired registry row says whose it is. It logs a warning and counts the refusal in `groupsync_integration_principals_refused` |
| **Host apps get no service account** | Registering a host app (`kind: browser`) creates a public client with service accounts off, and refuses to take over any client that differs. So that route isn't a second way to a program's sign-in |
| **The upgrade check** | `realm-upgrade.mjs --check-integration-clients` fails while one of these clients is left in Keycloak |

**So never delete a retired registry row.** It is how group sync knows that `service-account-<clientId>` belongs to a program. Keycloak 26.8.1 doesn't say so itself.

```mermaid
flowchart TD
  op["operator: POST kind=integration"] --> r422["422 at /kind, nothing written"]
  sql["any database role:<br/>active integration row"] --> chk["refused by the database"]
  old["old account signs in at Keycloak<br/>(client not deleted yet)"] --> closed{"group sync has<br/>closed the account?"}
  closed -- yes --> x401["401 tenant_unresolved"]
  closed -- not yet --> gate["client gate: registry row is retired"]
  gate --> x403["403 client_not_enabled"]
```

## No other staff route may open the same door

ADR-007-A3 also sets a general rule: no staff route may hand out a credential that reads a customer's tickets, except support access that the customer approved. Every operation under `/api/v1/operator/` says so in the API definition, with `x-nava-operator-credential`. `TestNoOperatorOperationHandsOutACredential` (CI-N6) fails when the mark is missing, or when an answer can hold something that looks like a secret.

**Three operations are still marked open:** `registerEmbeddingClient` (for `kind: browser`), `createExternalConnection` and `putExternalConnection`. Through them an operator can set a sign-in address of their own. [ADR-007-A4](../adr/adr-007-a4.md) decides how that closes; it isn't built yet (AR-TICK-1835-03).

## Proving tests

| Attack or mistake | Test |
|---|---|
| CI-N1: registering an account: complete, without a tenant, with another tenant's group, and repeated with the same key | `TestRegisterIntegrationClientIsRefusedAndWritesNothing`, `TestRegisterEmbeddingClientRefusesIntegrationFirst` |
| CI-N2: a database role adds an active account or revives a retired one | `TestTICK1898NoRoleActivatesAnIntegrationClient` |
| CI-N3: the upgrade misses an account, logs it twice or leaves a migration policy behind | `TestTICK1898RetireIntegrationClients`, `TestTICK1898RetireWithNoIntegrationClient` |
| CI-N3: a token issued before the upgrade; the account comes back as a person | `TestIntegrationPrincipalSync` (real Keycloak), `TestRetiredServiceAccountIsNotRecorded`, `TestRecordedIntegrationPrincipalIsClosed` |
| CI-N3: a client is left in Keycloak | `TestCheckIntegrationClientsUntilTheLastIsDeleted` (real Keycloak) |
| CI-N4: a retired account in the admins group reads a ticket, also after an administrator tries to enable it | `TestRetiredIntegrationAccountReadsNoTicket` |
| CI-N5: a retired id comes back as a host app | `TestRegisterRetiredIntegrationIDAsBrowserIs409` |
| CI-N5: a host app's client has a service account, or an existing client is taken over | `TestEnsureHostClientCreatesTheS1Shape`, `TestEnsureHostClientNeverAdoptsAnUnmarkedOrDifferentClient`, `TestEnsureHostClientAgainstKeycloak` (real Keycloak) |
| A retired client on every operation, with and without an `Origin` | `TestClientGateRefusesARetiredIntegrationClient` |
| Group sync records a registered service account, whatever Keycloak says about it | `TestRegisteredServiceAccountIsRefused`, `TestIntegrationRefusal`, `TestServiceAccountRecordedAsPersonIsClosed` |
| The registry changes while Keycloak doesn't | `TestRegistryChangeAppliesWithUnchangedSnapshot` |
| A person whose username looks like a service account | `TestServiceAccountUsernameSquat` (real Keycloak) |
| A platform service account (`nava-platform`, `nava-onboarding`) acts in a tenant | `TestServiceAccountTokenCannotActInAnyTenant` (real Keycloak) |

**CI-E5 keeps running** (`internal/tenancy/isolation`). It proves that an account that isn't a person can't reach a second tenant. Its client is now registered as `browser`; the account under test is still of kind `integration`.

| Attack | Test |
|---|---|
| The account of tenant A on every registered cross-tenant HTTP path | `TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath` |
| Reading a record its groups have no access to, or a masked field | `TestCIE5IntegrationPrincipalACLAndMasks` |
| A header or parameter that names another principal or tenant | `TestCIE5NoHeaderOrParameterActsAsAnotherPrincipal` |
| A write audited as a person, or without the client | `TestCIE5IntegrationWritesAreAuditedAsItself` |
| Tenant B enables the same `client_id` | `TestCIE5TenantBEnablingAsClientStaysInert` |

## Accepted risks

<!-- gen:accepted-risks ids=AR-TICK-1733-01,AR-TICK-792-02,AR-TICK-1835-01,AR-TICK-1835-02,AR-TICK-1835-03,AR-030,AR-038,AR-TICK-792-03 -->

**AR-TICK-1733-01 and AR-TICK-792-02 close on an installation when step 6 of the [runbook](../../../operator/retire-integration-accounts.md) has passed there.** A rollback opens AR-TICK-1733-01 again, because an older `nava-onboard` can register accounts. We can't tell whether an old password was misused: these accounts' changes are in the audit log, but their reads weren't logged.

`nava-onboarding` keeps `manage-users` (AR-030). It came in for these accounts, and removing a cancelled customer's users still needs it ([cancel a failed setup](../operations/cancel-setup.md)).

## Related

- [Retiring host backends](../operations/host-backends.md), with the three runbooks.
- [Identity boundary](07-identity-boundary.md), how group sync closes accounts.
- Sync rules in full: [`docs/data/identity.md`](../../../data/identity.md#integration-principals-tick-821).
