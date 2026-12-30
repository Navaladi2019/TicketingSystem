---
title: "nava-onboard"
section: system
status: delivered
sources: [compose.yaml, cmd/nava-onboard/main.go, db/grants.yaml, api/paths/operator.yaml, internal/server/operator_fieldindex.go, internal/fieldindex/promote/promote.go, internal/onboard/store.go, internal/onboard/idp.go, docs/operator/onboarding.md, internal/operatorcli/run.go, internal/onboard/acl.go, internal/authz/upgrade.go, cmd/nava-onboard/twoperson.go, internal/onboard/twoperson.go, db/migrations/20261217100000_access_two_person_operator.sql, internal/server/operator_tenants.go, internal/operatorcli/tenants.go, internal/platform/config/onboard.go, internal/server/operator_tenant_state.go, internal/audit/platform/tenantentries.go, internal/operatorcli/tenantstate.go, docs/operator/operators-realm.md, internal/consolebundle/consolebundle.go, internal/consolebundle/operatorbundle/operatorbundle.go, operator-console/src, internal/server/operator_abandon.go, internal/onboard/abandon.go, internal/onboard/onboard.go, internal/operatorcli/tenantabandon.go, internal/server/operator_portal_addresses.go, internal/portaladdress/portaladdress.go, internal/server/operator_external_connections.go, docs/operator/company-connections.md, internal/onboard/actions.go]
adrs: [ADR-001, ADR-001-E3, ADR-004-A3, ADR-006, ADR-006-A3, ADR-010, ADR-010-A6, ADR-010-A7, ADR-012-A1, ADR-013, ADR-016, ADR-018, ADR-018-E1, ADR-017, ADR-017-E3, ADR-019, ADR-019-A3]
stories: [S62, S63, S53, S67, S65, S75, S70, S71, S80]
operations: [listTenants, getTenant, setTenantState, listTenantAudit, abandonTenant, listPortalAddresses, createPortalAddress, retirePortalAddress, listOperatorExternalConnections, createExternalConnection, putExternalConnection]
packages: [cmd/nava-onboard, internal/onboard, cmd/nava-operator, internal/operatorcli, internal/consolebundle, internal/portaladdress, internal/sharedissuer]
invariants: [I2]
tests: [TestOnboardIgnoresSuppliedTenantID, TestOnboardDeploymentSeparation, TestForgedIssuerTokenRejectedByOnboard, TestPromoteFieldAssignsTheLowestFreeSlot, TestPromoteFieldTenantQuotaAndNotPromotable, TestPromoteFieldRefusalsWriteNothing, TestPromoteFieldReplayWritesOnce, TestPromoteFieldCrossTenantAndNonOperator, TestDemoteField, TestGetFieldIndexShowsThePromotionState, TestPlainHTTPRefusedUnlessLoopback, TestRedirectNotFollowed, TestNoSecretInOutputOnAnyPath, TestServerErrorThenResumeWithSameKey, TestDefaultIncidentRulesAreTheContractsDefault, TestReconcileDefaultACLsCountsTheUpgrade, TestReconcileLimitsTheRequesterOnOnboardingsOwnDefault, TestReconcileLeavesEveryOtherVersionAlone, TestReconcileListsOnlyTheFieldsTheSchemaHas, TestReconcileWaitsForAnAdminsPublish, TestTick1422OperatorOverride, TestTick1422OnboardRoleOnTenants, TestTick1422OnboardCannotCarryStateWithTheOverride, TestParseTwoPersonOff, TestChooseOperator, TestDisableTwoPersonRefusesBadInput, TestListTenantsPagesWithoutGapOrRepeat, TestListTenantsFilters, TestTenantListRoutesRefuseNonOperators, TestGetTenant, TestTenantListAnswersOnlyTheListedFieldsAndWritesNothing, TestTenantListLogsTheOperatorNotTheTenant, TestTenantListPoolIsReadOnly, TestTenantListControlCharactersInNames, TestSetTenantStateRefusals, TestSetTenantStateRetryWritesNothing, TestSetTenantStateTwoAtOnce, TestTenantStateRoutesRefuseNonOperators, TestListTenantAudit, TestOnboardReplayOfASuspendedTenantIsRefused, TestEachRealmsTokenIsRefusedAtTheOtherService, TestOperatorWebSharesTheListenerWithTheAPI, TestOperatorWebNeedsOneIssuer, TestOnlyNavaOnboardEmbedsTheOperatorWeb, TestServesThePlaceholderWithTheExactCSP, TestOperatorEdgeNetwork, TestAbandonTenantOrderOfRefusals, TestAbandonTenantRepeatWritesNothing, TestAbandonTenantIncompleteThenRepeat, TestOnboardOldKeyOfAbandonedTenantIs409, TestSetTenantStateAbandoned, TestTick1524LostLockStopsTheSetup, TestTick1524CancelOverlappingBindLeavesNoBinding, TestCI8OrganizationWithoutItsDomainLive, TestOnboardCheck4, TestOnboardDomainLinkedLogsTheHolder, TestPortalAddressLifeCycle, TestPortalAddressRefusals, TestPortalAddressesOffAndBroken, TestExternalConnectionLifeCycle, TestExternalConnectionRefusals, TestExternalConnectionConcurrent, TestExternalConnectionLooksUpOutsideTheTransaction, TestExternalConnectionsOffAndBroken, TestDefaultActionsAreWrittenOnce, TestDefaultActionsLeaveADocumentAlone, TestDefaultActionsUseTheTypesOwnFields, TestDefaultActionsAssign, TestOnboardPublishesTheDefaultActionsBeforeActivation]
---

The operator onboarding API, `POST /api/v1/operator/tenants`, in its own process. It also lists, suspends and reactivates tenants, cancels failed setups (S75), and since S65 serves the operators' web app on the same listener. It is the only process that holds the onboarding service account's secret and the `nava_onboard` and `nava_tenant_list` database URLs.

| | |
|---|---|
| Networks | `internal`, `operator-edge` (S65) |
| Listeners | `:8081` operator web app and API (`NAVA_ONBOARD_ADDR`), `:9090` admin |
| Host port | `127.0.0.1:18082` (`NAVA_OPERATOR_PORT`, S65); admin by tunnel 19091 |
| DB roles | `nava_app` (token checks, registry reads), `nava_onboard` (onboarding writes) and `nava_tenant_list` (the tenant list, 2 connections, S63), all through PgBouncer |
| Talks to | keycloak (organisation and admin group, Admin API); pgbouncer; otel-collector. Never the `operator` network |
| Introduced by | PLAN-001 T21b (TICK-234) |

It publishes its own port, apart from the tenant ingress (nava-core's port): `nava-core` answers every operator route `501`. The port is bound to `127.0.0.1`, on its own network `operator-edge`, which no other service joins.

## Operator routes

Every route needs an operator token (realm `nava-operators` since S67, realm
role `nava-operator`, audience `nava-operator-api`); a tenant token is `403`,
a suspended tenant's too. The tenant is the path's, never
the body's.

| Operation | Route | What it does | Since |
|---|---|---|---|
| `onboardTenant` | `POST /api/v1/operator/tenants` | creates a tenant, its organisation and admin group | S4 |
| `listTenants` | `GET /api/v1/operator/tenants` | lists every tenant, newest first | S63 |
| `getTenant` | `GET /api/v1/operator/tenants/{tenant}` | one tenant, with its version as `ETag` | S63 |
| `setTenantState` | `PUT /api/v1/operator/tenants/{tenant}/state` | suspends or reactivates a tenant | S67 |
| `abandonTenant` | `POST /api/v1/operator/tenants/{tenant}/abandon` | cancels a setup that never finished | S75 |
| `listTenantAudit` | `GET /api/v1/operator/tenants/{tenant}/audit` | who changed a tenant, when and why, newest first | S67 |
| `listPortalAddresses`, `createPortalAddress`, `retirePortalAddress` | `/api/v1/operator/portal-addresses` | a tenant's [support address](#support-addresses-s70) | S70 |
| `listOperatorExternalConnections`, `createExternalConnection`, `putExternalConnection` | `/api/v1/operator/external-connections` | a [company's sign-in system](#company-connections-s71) for a tenant | S71 |
| `setTenantLimits` | `PUT /api/v1/operator/tenants/{tenant}/limits` | raises the per-type limit of flagged fields, 5 to 10, with a reason; one audited `tenant_limits` row | S22 |
| `promoteField` | `POST /api/v1/operator/tenants/{tenant}/entity-types/{type}/fields/{field}/promote` | moves a flagged scalar `num`, `text` or `ts` field into the lowest free slot of its type; `202 promoting` | S21d |
| `demoteField` | `POST .../fields/{field}/demote` | moves a promoted field back to its side table; `202 demoting` | S21d |
| `getFieldIndex` | `GET .../fields/{field}` | the field's registry row `{field, value_type, state, storage, slot}`; never a slot value; `404` once an unflag has deleted it | S21d |

**Promote and demote (S21d, ADR-006-A3 A3-3, TICK-1218).** Both run on this
process's `nava_app` pool, in one `InTenantTx` for the path's tenant
(`internal/fieldindex/promote`). The body names a reason; the request needs an
`Idempotency-Key`. One transaction claims the key (under a UUIDv5 principal
derived from the operator), takes the tenant's `field_index.promote` advisory
lock, locks the registry row, checks the published definition, picks the slot,
writes the outbox row for the workflow, and writes one config audit entry
(actor `operator:<subject>`, the row before and after, the reason). A refused
request rolls back and writes nothing, its key claim included. Refusals: unknown tenant, type or field `404`; not flagged
`400 field_not_filterable`; `bool` or array `422 field_not_promotable`; wrong
state `409 field_index_busy`; 10 promoted in the tenant, then no free slot of
the type's value type, `422 index_quota_exceeded`; a body with a duplicate
member or invalid UTF-8 `422 invalid_field_index_change`. The same key and
body replays the stored `202`; the same key with another body is `409
idempotency_key_reuse`. The workflow side is [Field-index
workflows](../workflows/field-index-backfill.md#promote-and-demote-s21d-story-branch).

## List and look up tenants (S63)

[S63](../stories/s63.md), [ADR-016](../adr/adr-016.md) D1 and D2 (TICK-1491,
`internal/server/operator_tenants.go`).

<!-- gen:operations ids=listTenants,getTenant -->

- **Paging.** `limit` is 50 by default and at most 200. `after` is the last
  tenant id seen; `next_after` is absent on the last page. The order is
  creation date, then id, so tenants created at the same instant are neither
  skipped nor repeated.
- **Filters.** `state`, and `domain` as an exact match, ignoring case. A domain nobody owns
  gives an empty list.
- **Refusals.** A bad `limit`, `state`, `domain` or id is `400
  validation_failed`. An `after` that names no tenant is `400 invalid_cursor`.
  An unknown tenant is `404`. A tenant token is `403`. `nava-core` answers `501`.
- **Own pool.** Only these two routes use `NAVA_TENANT_LIST_DATABASE_URL`, and
  each read is a read-only transaction. The setting is **required**:
  `nava-onboard` refuses to start without it, and its one-off commands
  (`reconcile-*`, `two-person-off`) need it too. `nava-core` never gets it.
- **Log.** Each read logs one line with the operator and the outcome, plus the
  tenant id on a lookup; never a tenant's name or domain.

## Suspend, reactivate and history (S67)

[S67](../stories/s67.md), [ADR-016](../adr/adr-016.md) D4 and D8 to D10
(TICK-1495, `internal/server/operator_tenant_state.go`). What a suspension
stops: [Suspend a tenant](../operations/suspend-tenant.md#what-stops-and-what-does-not).

<!-- gen:operations ids=setTenantState,listTenantAudit -->

Both run as `nava_onboard` in the path tenant's own transaction. The change
locks the tenant's row, updates `state` alone and writes one audit entry. A
refusal writes nothing. The checks run in this order:

| Check | Refusal |
|---|---|
| The body is strict JSON: no member twice, valid UTF-8 | `422 invalid_tenant_state_change` |
| The tenant exists | `404 not_found` |
| `If-Match` is sent | `428 if_match_required` |
| The body: state, reason code, `reference`; `confirm_domain` only on a suspend | `422 invalid_tenant_state_change` |
| The tenant is not `abandoned` (S75) | `409 tenant_abandoned` |
| The tenant is not `provisioning` | `409 tenant_provisioning` |
| `If-Match` is the current version and the tenant is not yet in the target state, or it is a retry (below) | `412 version_conflict`, with the current `ETag` |
| On a suspend, `confirm_domain` is one of this tenant's domains (its id, if it has none) | `422 invalid_tenant_state_change` at `/confirm_domain` |
| `reference` does not look like a secret | `422 invalid_tenant_state_change` at `/reference` |

- **A retry is safe.** The same request again finds the tenant already in the
  target state, one version on. It gets `200` and writes nothing. There is no
  `Idempotency-Key`.
- **History.** `limit` is 50 by default and at most 200. An `after` that is not
  an entry of this tenant is `400 invalid_cursor`. `before_state` is worked out
  from the change, because the stored entry holds only the new state.
- **Signals.** A change adds 1 to `operator_tenant_state_changes_total{to}` and
  logs one WARN line, "tenant state changed". A retry does neither.
- **Onboarding again.** Repeating the onboarding request of a suspended tenant
  is `409 onboarding_tenant_suspended`. Keycloak is not called and nothing
  changes.
- **`nava-core` answers `501`** on both routes.

## Cancel a failed setup (S75)

[S75](../stories/s75.md), [ADR-018](../adr/adr-018.md) (TICK-1524, TICK-1525,
`internal/onboard/abandon.go`). What an operator does:
[Cancel a failed setup](../operations/cancel-setup.md).

<!-- gen:operations ids=abandonTenant -->

The checks run in this order, and none of these refusals changes anything:

| Check | Refusal |
|---|---|
| The body: `confirm_domain`, `reason_code`, optional `reference` | `422 invalid_abandon_request` |
| A connection slot is free | `503 retry_later` |
| No setup or cancel of this tenant is running (its lock, taken without waiting) | `409 tenant_busy` |
| The tenant exists | `404 not_found` |
| It is `provisioning`, or already `abandoned` (a repeat) | `409 tenant_not_abandonable` |
| While `provisioning`: `confirm_domain` is one of its domains | `422 invalid_abandon_request` at `/confirm_domain` |
| While `provisioning`: Keycloak can be read, and nothing is tied to something outside the tenant | `503 retry_later`, `409 abandon_conflict` |

Then it marks the tenant `abandoned` and deletes its binding,
[cleans up Keycloak](keycloak.md#removing-a-failed-setup-s75), and frees the
email domains, in that order. A failure on the way is `503 abandon_incomplete`,
or `409 abandon_conflict` for a tie found late. The domains then stay reserved
until a repeat finishes. There is no `Idempotency-Key` and no `If-Match`,
because repeating is safe.

- **In the list.** `listTenants` and `getTenant` show `abandoned`, and
  `cleanup_pending` while such a tenant still has domains.
- **The old request key is refused** with `409 onboarding_abandoned`, with the
  same body or a corrected one. Keycloak is not called.
- **`nava-core` answers `501`.** A tenant token is `403`.

**Checks added to setup.** A setup may still be running when its cancel
arrives, so `onboardTenant` now also checks:

| When | Check | If it fails |
|---|---|---|
| Before it looks for the organization, and again before it creates one | The setup's lock is still held | It stops with a `500`; the same key resumes |
| Right after it creates the organization | Read it back: it holds every domain asked for | Rolled back, `409 domain_claimed` |
| While it writes the binding | The tenant is still `provisioning`; its row is locked, so a cancel waits | If cancelled: `409 onboarding_abandoned`, and the organization and IdP this run created are deleted |
| Before it invites the admin ("check 4") | Keycloak finds this tenant's organization, and no other, for each domain | `409 domain_claimed` |

The read-back and check 4 are needed because Keycloak, asked for two
organizations with one domain at the same instant, accepts both but creates one
**without the domain**.

When Keycloak causes a `domain_claimed`, a WARN line "onboard: email domain held
by another organization" gives the `tenant_id` and, when a holder was found, the
`holder_alias`, which contains the holder's tenant id. It never gives the
domain. [What to do then](../operations/cancel-setup.md#if-the-new-setup-is-refused).

## Support addresses (S70)

[S70](../stories/s70.md), [ADR-017](../adr/adr-017.md) D7 (TICK-1537, `internal/portaladdress`). The operator gives a tenant the address `<slug>.<NAVA_PORTAL_DOMAIN>` where its customers sign in.

<!-- gen:operations ids=listPortalAddresses,createPortalAddress,retirePortalAddress -->

- **One live address per tenant.** A second is `409 tenant_has_address`.
- **An address is never given out twice,** not even to the same tenant: `409 host_taken`.
- **Repeating is safe.** A repeated create or retire answers 200 and writes nothing, so there is no `Idempotency-Key`.
- **Retiring names the tenant in the body,** because the role sees only the tenant it is working for. A host of another tenant is 404.
- **Without `NAVA_PORTAL_DOMAIN`** the three routes answer `501`. `nava-core` always does.
- Each change is in the [platform audit log](../database/audit.md#outside-access-entries-s70). `nava-operator` has no command for this yet.

## Company connections (S71)

[S71](../stories/s71.md), [ADR-017-E3](../adr/adr-017-e3.md) (TICK-1639). The operator connects a company's sign-in system to one tenant's support page. How to: [Run the support page](../operations/support-portal.md#connect-a-companys-sign-in-system-s71).

<!-- gen:operations ids=listOperatorExternalConnections,createExternalConnection,putExternalConnection -->

- **A connection is disabled, never deleted,** and never moves to another company. Once someone has signed in through it, its issuer and client id are fixed (`409 connection_in_use`).
- **One enabled connection per customer company,** also when two are created at once (`TestExternalConnectionConcurrent`).
- **Repeating a create is safe:** it answers 200 and writes nothing. A change needs `If-Match`.
- **Only the secret's name is stored,** never the secret. The audit entry says that the name changed, not what it is.
- **The issuer's name is looked up outside the transaction,** so a slow name server holds no database connection (`TestExternalConnectionLooksUpOutsideTheTransaction`).
- `nava-core` answers `501` on these routes. It serves the administrator's read-only list, `listExternalConnections`, without the issuer, client id or secret's name.

## The operator web app (S65)

[S65](../stories/s65.md), [ADR-016](../adr/adr-016.md) D11 (TICK-1498,
TICK-1499). `nava-onboard` serves the app `operator-console/` at `/`, on the
same origin as `/api/v1/operator/*`. Only `nava-onboard` embeds it
(`internal/consolebundle/operatorbundle`); `nava-core` serves neither the app
nor the operator routes.

- **Serving.** The same code as the tenant console (`internal/consolebundle`,
  with the config path and client id as parameters): ADR-013 D4's
  Content-Security-Policy, its cache rules and its fallback page. Asset file
  names carry a content hash; the `console` CI job checks it.
- **Configuration.** `/operator-console/config.json` gives `{issuer,
  client_id: "nava-operator-web", build_id}`. The issuer is the one realm
  `NAVA_OPERATORS` names; `nava-onboard` **refuses to start** if its entries
  name more than one.
- **Sign-in.** Keycloak client `nava-operator-web` in `nava-operators`
  ([Keycloak](keycloak.md#the-operators-realm-s67)): code flow with PKCE,
  password, operator role, one-time code. Tokens stay in the browser's memory.
- **Network.** In compose, `nava-onboard` joins `internal` and
  `operator-edge`, and publishes `127.0.0.1:${NAVA_OPERATOR_PORT:-18082}`. It
  never joins `operator`, whose Temporal screen asks for no login. The
  no-egress overlay (`deploy/compose/compose.internal.yaml`) makes
  `operator-edge` internal too.
- **Production.** Expose it only to the operators' network, over TLS, and
  restrict its outbound traffic (AR-TICK-1479-07, ADR-016 R7). Steps:
  [`docs/operator/operators-realm.md`](../../../operator/operators-realm.md#the-operator-web-app-in-production).

## Which accounts it trusts (S67)

This is the only service that trusts two realms ([Keycloak](keycloak.md#the-operators-realm-s67)):

| Setting | Value |
|---|---|
| `NAVA_OIDC_ISSUERS` | the customers' realm `nava` and the operators' realm `nava-operators` |
| `NAVA_ONBOARD_ISSUER` | the customers' realm: new tenants are bound to it |
| `NAVA_OPERATORS` | one entry per operator, issuer and user id, all in the operators' realm |

It **refuses to start** when `NAVA_OPERATORS` names the customers' realm.
Moving an installation over: [Upgrade: move operators](../operations/move-operators.md).

## Sign-in settings it requires

`onboardTenant` checks the customer's sign-in settings before it saves
anything (TICK-1485). A missing or blank one is `422 invalid_idp_config`, and
nothing is saved.

| Provider | Required settings |
|---|---|
| `oidc` | `clientId`, `authorizationUrl`, `tokenUrl`, `jwksUrl` |
| `saml` | `entityId`, `idpEntityId`, `singleSignOnServiceUrl`, `signingCertificate` |

The platform itself sets `validateSignature=true`, `syncMode=IMPORT` and, for
`oidc`, `useJwksUrl=true`, whatever the request says.

Keycloak can still refuse settings that pass this check. That is also `422
invalid_idp_config`, but the tenant row and its email domains are already
saved. A corrected request then gets `409 idempotency_key_reuse` (same key) or
`409 domain_claimed` (new key) until the failed setup is
[cancelled](#cancel-a-failed-setup-s75) (S75).

## The operator's command: `nava-operator` (S62)

`nava-operator tenant create` ([S62](../stories/s62.md)) is the main way to call
`onboardTenant`. It runs on the operator's machine, not in the stack, and is
only a client: it calls Keycloak's token endpoint (client `nava-operator-cli`)
and the operator API. `tenant list` and `tenant show` (S63), and `tenant
suspend`, `tenant reactivate` and `tenant history` (S67), and `tenant abandon`
(S75), call the routes above. It opens no database and no Keycloak admin API, and no other operator
route has a command yet. It is not part of `nava`,
which is offline by contract.

- **Sign-in (S67):** user name, password and one-time code, at the realm
  `nava-operators`. The code is typed with no echo or read from
  `NAVA_OPERATOR_TOTP`. It is never a flag.
- **Reaching this process:** on the local stack it is published on
  `127.0.0.1:18082` (S65), so the operator passes
  `--api-url http://127.0.0.1:18082`. Elsewhere, through the operators' own
  network over TLS.
- **Token safety:** plain `http` is refused unless the host is loopback, and a
  redirect is never followed.
- **Secrets:** passwords, tokens and the customer's `clientSecret` are never
  flags, never written to disk and never printed, including when a server
  echoes one back.
- **Names are untrusted:** a tenant's admin sets its name, so the table strips
  control characters from it. `--output json` prints it as sent.
- **Retries:** the `Idempotency-Key` is printed before the call, and the command
  never retries by itself. The operator reruns it with that key.

Flags, variables and exit codes: [`docs/operator/onboarding.md`](../../../operator/onboarding.md#onboard-with-nava-operator-the-main-way).

## Platform audit entries (S33 story branch)

Every onboarding step that changes a row writes one
[`platform_audit_log`](../database/audit.md#onboarding-entries-s33-story-branch)
entry in its own transaction, as `nava_onboard`, subject `tenant`, key the
tenant id, actor `onboarding` (ADR-004-A3 A3-15, TICK-1270): `Begin`
`create`; `Bind` `update`; the admins and auditors pointers (and the
`reconcile-auditors` P5-23 run) `update`; `Activate` `state_change`.
A [cancel](../database/audit.md#cancel-entries-s75) writes its own entries, as
the operator (S75). A step whose guarded statement changed no row, as
on a replay of `onboardTenant`, writes nothing (A3-14). A COMMIT that changes
a lifecycle row without its entry fails with `23514 platform_audit_missing`.
Operators read one tenant's entries with
[`listTenantAudit`](#suspend-reactivate-and-history-s67) (S67). Entries about
host apps have no read route yet (ADR-004-A3 Task C). See [S33](../stories/s33.md).

## Tenant display name (S46)

`onboardTenant` takes an optional `display_name` (ADR-013-E1, TICK-1393),
validated as the tenant admin's `PUT /api/v1/tenant/settings/display-name`
validates it (NFC, trimmed, 1 to 128 code points, no `@`, no control or
format character); a refused value is `422` on `/display_name` and is never
echoed. Absent means no name. The `create` entry of the platform audit log
carries it as `TenantDetail.display_name`. See
[Tenancy](../database/tenancy.md#display-name-and-versioned-settings-s46).

## First-party clients (S46)

Since S46 (PR #1173) `nava-onboard` **refuses to start without
`NAVA_FIRST_PARTY_CLIENTS`**. It uses the list to refuse registering a host
app or an integration client under a platform client's id (`409
embedding_client_exists`). The value must be **identical** on `nava-core` and
`nava-onboard`: they read it separately, so an id missing from
`nava-onboard`'s list could be registered as a host app and would then pass
`nava-core`'s first-party gate with no tenant opt-in. See
[Host apps](../security/11-host-apps.md).

## Default access rules and `reconcile-default-acl`

Onboarding publishes a default access policy for the `incident` type only
(`onboard.DefaultIncidentRules`, `PublishIfNone`); `request` and `change` get
none and fail closed until an admin publishes one. The rules
([Core: ACL](core-acl.md)):

| Rule | Who | Grants |
|---|---|---|
| `default-admins` | the tenant's admins group | read, write and work notes on every incident |
| `default-service-desk` | the `service-desk` group, when the tenant has one | read, write and work notes on incidents assigned to one of the caller's groups |
| `default-requester` | the requester | read of their own incidents in every state |
| `default-requester-new` | the requester | write of their own incident while `state` is `new`, and only `fields: ["short_description", "description"]` (ADR-010-A7) |
| `default-requester-reopen`, `default-requester-cancel` | the requester | `transition` rules: Reopen and Cancel ([ADR-010-A6](../adr/adr-010-a6.md)) |

So the admins and the service desk set the assignee, team and priority; a
requester cannot route their own incident. Fields the tenant's incident schema
does not have are left out of the list (`WithoutUnknownFields`). When none is left the rule itself is dropped: such a tenant gets no `default-requester-new`, so its requesters cannot raise incidents until an admin publishes a rule, and a reconcile leaves it `unchanged`.

**Existing tenants.** `nava-onboard reconcile-default-acl <tenant-id>...`
([operator guide](../../../operator/onboarding.md)) runs one tenant at a time,
each in its own tenant transaction, and is safe to repeat:

| Tenant state | What it does | Counted as |
|---|---|---|
| No incident ACL | Publishes the default | `published` |
| The current version is onboarding's own default and nobody replaced it | Publishes the next version with `fields` added to `default-requester-new`, nothing else changed (`PolicyStore.LimitWriteFields`) | `upgraded` |
| An admin published the current version, or already limited | Left alone | `unchanged` |
| Incident schema has neither field | Left alone, with a warning | `unchanged` |
| Any error (no admins group, ...) | Logged with the tenant id; the others still run; exit non-zero | `failed` |

**Ownership is proved by the audit entry** (A7-8). `acl_versions` stores no
publisher system, and a NULL `published_by` does not prove onboarding published
a version (AR-TICK-1546-02), so the upgrade reads the exact `config` / `publish`
audit entry for that version and upgrades only when onboarding wrote it. An
admin who publishes in between wins: the stale publish is a `ConflictError`,
counted as `unchanged`.

**Upgrade every `nava-core` first.** An older binary cannot read a document
with `fields` and refuses every incident request. Incidents whose requester
already chose the routing are not repaired (AR-TICK-1546-01).

## Ready-made actions and `reconcile-default-actions` (S80)

[S80](../stories/s80.md) ([ADR-019-A3](../adr/adr-019-a3.md) A3-11, TICK-1647). Incident, request and change come with the actions ["Assign to team" and "Assign to person"](../workflows/named-actions.md#the-two-ready-made-actions).

- **New tenants** get them during onboarding, before the tenant becomes active. If they can't be written, the setup fails and can be repeated (`TestOnboardPublishesTheDefaultActionsBeforeActivation`).
- **Existing tenants** get them from a command, run once after the release that ships S80:

```sh
docker compose exec -T nava-onboard nava-onboard reconcile-default-actions <tenant-id> [<tenant-id>...]
```

| A record type that | Result | Counted as |
|---|---|---|
| has no action document | Both actions are published as version 1 | `published` |
| has one, even an empty one | Never changed, so repeating the command is safe (`TestDefaultActionsLeaveADocumentAlone`) | `unchanged` |
| has no team field or no person field, or doesn't exist in this tenant | Skipped, with a warning in the log | `skipped` |
| fails | Logged with the tenant and the type. The rest still run, and the command exits non-zero | `failed` |

The last log line counts record types, not tenants. A suspended tenant gets the actions too. The audit entry names the writer: `onboarding` or `reconcile-default-actions`. Operator guide: [onboarding.md](../../../operator/onboarding.md).

## Turning the two-person rule off for a one-admin tenant (S53)

Story [S53](../stories/s53.md), [ADR-012-A1](../adr/adr-012-a1.md) A1-12 and
OQ1 (TICK-1422). A tenant with one admin has nobody to approve a widening
access change while its two-person rule is on. The platform operator turns the
rule off from the `nava-onboard` image:

```sh
nava-onboard two-person-off --tenant <tenant uuid> --reason "<one line>" [--operator <subject>]
```

- **It refuses unless the tenant has exactly one admin who is a person**
  (`onboard.ErrNotOneAdmin`; an integration in the admins group approves
  nothing, so it is not counted). The reason must be one line of at most 500 characters.
- **`--operator`** names one of the configured operators (`NAVA_OPERATORS`).
  With one configured, it may be left out; with several, it is required. It
  is the caller's own claim: the command does not authenticate it (low risk,
  noted below).
- **It writes a platform audit entry** with action `update`, actor
  `operator:<subject>`, `access_two_person: false` and the reason, in the same
  transaction as the change; the database refuses the commit without it
  ([Audit log](../database/audit.md#the-two-person-override-s53)).
- **Two roles, two transactions.** `nava_onboard` cannot read the admins, so
  the command counts them as `nava_app` (`NAVA_DATABASE_URL`), then writes as
  `nava_onboard` (`NAVA_ONBOARD_DATABASE_URL`), which, for this command,
  updates only `tenants.access_two_person` of an `active` tenant (policy
  `tenants_onboard_two_person`). The role also holds `UPDATE (state)` on
  `tenants` for onboarding; the trigger `tenants_state_transition` refuses any
  illegal change of state, and `tenants_access_two_person_suspended_guard`
  refuses the override on a suspended tenant
  ([Tenancy](../database/tenancy.md#states-and-suspension-s63)). An admin added
  between the two is missed: accepted risk `AR-TICK-1422-01`.
- There is no API route for it. Turning the rule back **on** is the tenant
  admin's own `PUT /api/v1/tenant/settings/access-two-person`.

Tests: `TestTick1422OperatorOverride`, `TestTick1422OnboardRoleOnTenants`,
`TestTick1422OnboardCannotCarryStateWithTheOverride`, `TestParseTwoPersonOff`,
`TestChooseOperator`.

## Boundary it enforces

**I2.** Only allow-listed operators from the pinned issuer may onboard, and a tenant id in the request is ignored: `TestOnboardIgnoresSuppliedTenantID`, `TestForgedIssuerTokenRejectedByOnboard`, and `TestOnboardDeploymentSeparation` for the separate process.

[Back to the system map](index.md)
