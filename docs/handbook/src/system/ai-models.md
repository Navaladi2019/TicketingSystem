---
title: "AI models and settings"
section: system
status: delivered
sources: [internal/ai/model/model.go, internal/ai/model/check.go, internal/ai/model/errors.go, internal/ai/model/openaicompat/openaicompat.go, internal/ai/model/fake/fake.go, internal/ai/settings/installation.go, internal/ai/settings/store.go, internal/ai/settings/tenant.go, internal/ai/settings/resolve.go, internal/ai/agent/turns.go, tools/navalint/modelcall/modelcall.go, internal/server/ai_models.go, internal/platform/telemetry/egress.go, api/paths/ai.yaml, docs/operator/ai-models.md, docs/quality/model-provider-spike.md, docs/delivery/plan-adr-012.md]
adrs: [ADR-012, ADR-012-E8]
stories: [S37]
operations: [listAIModels, createAIModel, getAIModel, putAIModel, getAIModelOptions, getAISettings, putAISettings]
tables: [ai_model_config, tenant_ai_settings]
packages: [internal/ai/model, internal/ai/model/openaicompat, internal/ai/model/fake, internal/ai/settings]
invariants: [I1, I2]
tests: [TestResolve, TestE8SettingsBetweenTwoTurns, TestE8OffBeforeARetry, TestE8DecisionWhileOff, TestE8OffDuringACall, TestE8OffAndOnAgain, TestAIModelVersions, TestAIModelRefusedWritesNothing, TestAIModelRefusedAddressesLookTheSame, TestAIModelPriceNeedsACurrency, TestAINeedsAPersonWhoIsAdmin, TestAITenantsAreIndependent, TestAIThroughAHostApplication, TestAIHostAppCannotChangeRegionOrPrice, TestAIHostAppCannotAcceptAMovedInstallationModel, TestAIHostAppCannotChangeTheRetention, TestAISettingsWithADroppedRegion, TestLoadInstallation, TestParseInstallationRefuses, TestRedirectNotFollowed, TestTenantURLRefused, TestTenantURLRebindingRefused, TestErrorKeepsNoCauseText, TestUsageOfEveryAttempt, TestNoUsageWhenNothingWasSent, TestProviderDataOnTheWire, TestContract]
---

Which AI model does which job for a customer, whether the customer uses AI at all, and the one piece of code that calls a model. Built by [S37](../stories/s37.md) ([ADR-012](../adr/adr-012.md) D7; PRs #1443, #1474, #1643). **No customer's agent calls a model yet:** S38 has the code that does, and publishing an AI step is refused until S40.

```mermaid
flowchart LR
  OP["Operator's file<br/>NAVA_AI_CONFIG_FILE"] --> IN["Regions, installation models,<br/>currency"]
  AD["Tenant admin<br/>/api/v1/ai/..."] --> DB[("ai_model_config<br/>tenant_ai_settings")]
  IN --> AD
  IN --> RS
  DB --> RS{"Checked when a run starts,<br/>and before every request"}
  RS -- "AI off, no model,<br/>or wrong region" --> NO["refused, never<br/>another model instead"]
  RS -- ok --> PT["model.Provider<br/>(the port)"]
  PT --> M["The model"]
```

## What a customer's administrator sets

| Setting | Rule |
|---|---|
| **Model for a job** | One per job. The only job so far is `triage`. Either a model of the installation, by name, or an address and model name at the customer's own provider |
| **Region of the model** | Entered for the customer's own address, and not verified. For an installation model the server fills it in; sending one is 422 |
| **Price** | Optional, only for the customer's own address, and only if the installation has a currency. Millionths of the currency per million tokens. Both prices or neither |
| **AI on or off** (`opt_in`) | Off until someone switches it on. Checked before every request to a model |
| **Allowed region** (`residency`) | Empty is no limit. With a limit, a model in another region, or without one, is refused. Checked before every request |
| **Days that AI texts are kept** | 30 by default, 0 to 36,500. Then [the purge](nava-purge.md#the-ais-texts-and-keys-s37) removes them |

**When AI is switched off, or limited to another region, running agents stop at their next request** ([ADR-012-E8](../adr/adr-012-e8.md)). "A request that is already on its way can still finish, for up to about two minutes."

- **The step leaves by `on_error`,** with the reason `not_opted_in` or `no_model` (`TestE8SettingsBetweenTwoTurns`). Each retry is checked too (`TestE8OffBeforeARetry`).
- **A suggestion that waits stays open.** People can still accept or reject it, and an accepted action runs (`TestE8DecisionWhileOff`).
- **A late reply is stored and used** (`TestE8OffDuringACall`).
- **Off and on again between two requests changes nothing** (`TestE8OffAndOnAgain`). An agent that was refused has ended and doesn't come back.
- **To find when a request was sent:** `agent_turn.created_at` is when the reply was stored. The request was sent at about `created_at` minus `latency_ms`. So a turn stored 55 s after "off" can be one that was already on its way.

- **A change makes a new version.** The old one is kept with its author, and a run keeps the version it started with (`TestAIModelVersions`). `GET` shows the newest 100.
- **No price means unknown, not free.** A free model has the price 0.
- **There is no monthly cost limit yet.** The database has a column for it, but no route sets it.
- **No key can be entered yet.** A body with `credential` is 422 `secret_store_not_available`. S86 adds keys, and deleting a model.
- **Who:** a tenant administrator who is a person (`TestAINeedsAPersonWhoIsAdmin`). Another tenant's model is 404 (`TestAITenantsAreIndependent`).

<!-- gen:operations ids=listAIModels,createAIModel,getAIModel,putAIModel,getAIModelOptions,getAISettings,putAISettings -->

The codes are on [API errors](api-errors.md#ai-model-and-settings-codes-s37), the audit entries on [Audit log](../database/audit.md#ai-models-and-settings-s37), the tables on [AI tables](../database/ai.md).

### Through a host app

A script on a host app's page can copy the administrator's token. So through a host app, nobody can change where data goes, which model answers, the stored price or how long texts stay.

- **Refused with 403:** a new model; another job, address, model name, installation model, region or price; switching AI on; another allowed region or retention.
- **Also refused:** saving the same installation model again after the operator moved it to another region, because that would store the new region (`TestAIHostAppCannotAcceptAMovedInstallationModel`).
- **Another model name is refused** because that model can cost more than the stored price says, and `max_cost` counts with the stored one (`TestAIHostAppCannotChangeRegionOrPrice`).
- **Allowed:** switching AI off, and saving the same values again.

### The address

- **Only public `https` addresses,** on port 443 or 8443. The name is looked up when the model is saved. A private address and a name that doesn't exist get the same answer (`TestAIModelRefusedAddressesLookTheSame`); the time it takes may still hint at a name (AR-TICK-1350-01).
- **Checked again on every call,** on the address actually used, so changing the DNS entry later doesn't help (`TestTenantURLRebindingRefused`). A redirect is never followed (`TestRedirectNotFollowed`). Saving sends no request, so a redirect shows only on a call.

## What the operator sets

One YAML file lists the regions, the installation's models and the currency. `nava-core` and `nava-worker` must read the same file through `NAVA_AI_CONFIG_FILE`. A missing or wrong file stops the start. Without the setting, a customer can only use a model at its own provider. How to write it, and what happens when an entry is removed: [the operator page](../../../operator/ai-models.md).

- **Customers see names and regions,** never an address, the provider's name for the model or the operator's price.
- **An installation model may be on a private address.** Only the operator can enter one.
- **If the operator removes a region** that a customer is limited to, the customer can still switch AI off (`TestAISettingsWithADroppedRegion`).

## For code that calls a model

| Function | When | What it does |
|---|---|---|
| `settings.Installation.Resolve` | when a run starts | Returns the model and its version, or why not: AI off, no model, wrong region, or no longer offered |
| `settings.Installation.Model` | before every call to an installation model (TICK-1354) | Checks that the model is still offered in that region |
| `agent.Turns.Ask` | each turn | Reads `opt_in` and `residency` with the run's plan, and sends nothing if they don't allow the run's own model |
| `model.Provider.Chat` | each call | Sends one turn. `openaicompat` is the one adapter; `fake` is scripted, for tests and the local stack |

**Only `internal/ai/agent` may call `Chat`,** because it makes that check. Only it and `cmd/` may import the adapters `openaicompat` and `a2a`. The lint rule `modelcall` (`tools/navalint/modelcall`) refuses anything else outside tests.

Rules for the caller and the port. One suite, `TestContract`, runs against every implementation and checks the token limits, the error codes, the cost and `ProviderData`:

- **Limits per call:** about 32,000 input tokens (estimated), 4,096 output tokens, an answer of 1 MiB, 120 seconds.
- **Errors never hold the provider's text,** only a code (`TestErrorKeepsNoCauseText`).
- **Cost:** nil when the model has no price. With a price, a call that was never sent or got an error status cost 0 (`TestUsageOfEveryAttempt`, `TestNoUsageWhenNothingWasSent`).
- **`ToolCall.ProviderData` must go back unchanged** with its tool call on every later turn. Gemini refuses the turn without it (`TestProviderDataOnTheWire`). It is the provider's text: never log or show it.
- **Never send tools and an output schema together.** The port doesn't refuse it, so the caller must take care. Gemini repeated its tool call and never answered. Send the schema in a last request without tools.

## Which models are tested

**Only Gemini** (`gemini-3.8-flash`, about 100 calls, 2026-12-26). A customer who connects any other model, a self-hosted one included, uses an untested one. TICK-1722 tests self-hosted models. Results: [the SP-1 report](../../../quality/model-provider-spike.md). How well a model answers isn't tested at all yet; that comes with [ADR-012-A4](../adr/adr-012-a4.md).

[Back to the system map](index.md)
