---
title: "Connectors"
section: system
status: delivered
sources: [internal/adapter/adapter.go, internal/adapter/catalog/catalog.go, internal/adapter/catalog/store.go, internal/adapter/webhook/webhook.go, internal/adapter/webhook/generic/generic.go, internal/adapter/webhook/webhooktest/webhooktest.go, internal/server/adapters.go, internal/preupgrade/adapters.go, api/paths/adapters.yaml, docs/delivery/plan-adr-023.md]
adrs: [ADR-023]
stories: [S85]
operations: [listAdapters, putAdapter]
tables: [tenant_adapter]
packages: [internal/adapter, internal/adapter/catalog, internal/adapter/webhook, internal/adapter/webhook/generic]
invariants: [I1, I4]
tests: [TestWebhooksConform, TestValidateRules, TestValidateA2ABearerNeedsDoorbellOnly, TestAdaptersListDefaults, TestAdaptersNeedAPersonWhoIsAdmin, TestAdapterPutThroughAHostApplicationIsRefused, TestAdapterPutRefusedWritesNothing, TestAdapterPutIfMatch, TestAdapterPutReplayWritesOnce, TestAdaptersTenantsAreIndependent]
---

A **connector** (in the code, an adapter) links the platform to one kind of outside system. Connectors are compiled in; nothing is loaded at run time. Each tenant switches them on for itself and stays on the version it uses. Built by [S85](../stories/s85.md) ([ADR-023](../adr/adr-023.md) D15 to D17).

| Key | Type | What it does |
|---|---|---|
| `webhook.generic` | `inbound.webhook` | Reads an incoming webhook. Off by default. Nothing receives webhooks yet: that is S34 |

## What a tenant sets

`tenant_adapter` has one row per tenant and connector: on or off, the version, and a configuration. **No row means the connector's default.** Nothing is cached, so a change counts from the next read on every server.

```mermaid
flowchart LR
  A["Tenant admin<br/>PUT /api/v1/adapters/{key}"] --> C{"In this release?<br/>Configuration fits?<br/>If-Match current?"}
  C -- no --> R["refused, nothing written"]
  C -- yes --> T[("tenant_adapter<br/>+ one audit entry")]
  T --> E["catalog.Enabled<br/>read by the code that uses the connector"]
```

- **Who:** only a tenant administrator who is a person. An app gets 403.
- **Not through a host app:** `putAdapter` refuses an administrator whose token comes through one, also when switching off. A script on that page could copy the token, and the change would outlast it.
- **No secret in the configuration.** A schema that marks one stops the server at start-up. A value that looks like a credential is refused.
- The error codes are on [API errors](api-errors.md#connector-and-secret-codes-s85), the audit entries on [Audit log](../database/audit.md#connectors-and-secrets-s85).

<!-- gen:operations ids=listAdapters,putAdapter -->

## For code that uses a connector

| Function (`internal/adapter/catalog`) | What it does |
|---|---|
| `Enabled` | Returns the tenant's version and configuration, and whether the connector is on. It never writes. An unknown connector, a version the release lacks and a failed query are errors, never "off" |
| `EnsurePinned` | Stores the default as the tenant's own setting, so that a later release can't change its version. Call it when an admin creates the first thing that uses the connector |

## Adding a connector or a version

1. Implement the port, for example `internal/adapter/webhook`, and add it to `catalog.Webhooks()` with samples.
2. The conformance suite runs for every entry (`TestWebhooksConform`). It refuses one that has no samples, imports a package that isn't on its list, or reads the clock.
3. `nava-core` runs `catalog.Validate()` at start-up and doesn't start with a wrong catalogue. The webhook scheme `a2a-bearer`, a fixed secret, is only for a connector whose content is never used (`TestValidateA2ABearerNeedsDoorbellOnly`).

**Removing a version:** `nava-db precheck` lists each tenant that still uses it, so that the operator moves them before the upgrade ([nava-db](nava-db.md)). How to remove a whole connector isn't decided yet.

[Back to the system map](index.md)
