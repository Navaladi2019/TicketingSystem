---
title: "Retiring host backends (integration accounts)"
section: operations
status: delivered
sources: [docs/operator/retire-integration-accounts.md, docs/operator/customer-handover.md, docs/operator/support-app-keys.md, db/migrations/20261229174000_retire_integration_clients.sql, api/paths/operator.yaml, internal/groupsync/groupsync.go, tools/realm-upgrade/realm-upgrade.mjs]
adrs: [ADR-007, ADR-007-A3]
stories: [S24]
operations: [registerEmbeddingClient]
tables: [embedding_client_registry, embedding_client, principals, platform_audit_log]
tests: [TestRegisterIntegrationClientIsRefusedAndWritesNothing, TestTICK1898RetireIntegrationClients, TestCheckIntegrationClientsUntilTheLastIsDeleted]
---

**Staff can't register a program's sign-in any more, and the accounts registered earlier are switched off ([ADR-007-A3](../adr/adr-007-a3.md)).** A **host backend** is a customer's own server that calls the API with no user present. [S24](../stories/s24.md) let an operator register an **integration account** for it, and that operator saw its password.

**What replaces it:** an app that the customer's administrator installs, with a key only they see. Apps can work with tickets once S91 ships. Until then no program has a sign-in of its own to tickets. A web page that calls the API for a signed-in user isn't affected: see [registering a host app](host-apps.md).

## The three runbooks

| Runbook | When |
|---|---|
| [Retire the old integration accounts](../../../operator/retire-integration-accounts.md) | Once per installation, with the upgrade to the release that contains TICK-1898 |
| [The handover check](../../../operator/customer-handover.md) | Before a new customer's first real ticket, and once for each live customer: are the administrators and the sign-in server really theirs? |
| [When a customer sends us an app key](../../../operator/support-app-keys.md) | Whenever one arrives. Never ask for one |

## Retiring the old accounts, in short

Follow the runbook, not this list. It has the commands, the queries and the messages to customers.

1. **List the accounts** as the database superuser. **If a real customer has enabled one, stop and tell the CTO.**
2. **Stop the old `nava-onboard`.** It could still create an account in Keycloak.
3. **Migrate, then start the new release.** Migration `20261229174000` retires every active account in one transaction.
4. **Check** that each account is `retired`, with one platform log entry by `migration:adr-007-a3` for each that was active.
5. **Delete the old clients in Keycloak by hand,** as Keycloak's own administrator.
6. **Run `realm-upgrade.mjs --check-integration-clients`** until it prints `no integration clients left` and exits 0. Only then does the installation count as upgraded.

**Never delete a row of `embedding_client_registry`,** not even a retired one. Without it, group sync would treat an account that is still in Keycloak as a person.

**Rolling back** leaves the accounts retired, but an older `nava-onboard` can register new ones again. Roll back only with a date for going forward.

## When something is refused

| Answer or sign | Meaning | What to do |
|---|---|---|
| 422 `invalid_embedding_client`, pointer `/kind`, rule `not_available` | Someone tried to register `kind: integration`. Nothing was written | Nothing to correct: the customer installs an app once S91 ships |
| 403 `client_not_enabled` for a program that used to work | Its account is retired | The same. The customer's administrator can't switch it on again |
| 401 `tenant_unresolved` for the same program, a few minutes later | Group sync has closed the account | The same |
| 404 `embedding_client_not_registered` when an administrator tries to enable it | The account is retired | The same |
| 409 `embedding_client_exists` when registering a host app | The id belongs to a retired account, or is taken | Pick another `client_id` |
| `groupsync_integration_principals_refused` keeps rising, with a warning that names the client | A retired account's client is still in Keycloak | Do steps 5 and 6 |

What still guards the old accounts is on [integration principals](../security/12-integration-principals.md).
