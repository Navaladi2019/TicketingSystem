---
title: "Turn on categories"
section: operations
status: delivered
sources: [docs/adr/ADR-015-category-fields.md, internal/platform/config/config.go, internal/server/operator.go, compose.yaml, scripts/acceptance/s59.sh, console/src/admin/CategoriesTab.tsx, console/src/i18n/en.json]
adrs: [ADR-015]
stories: [S59, S61]
tests: [TestLoadCategoriesEnabled, TestCategoriesSwitchOffRefusesAndWritesNothing]
---

Category fields ([ADR-015](../adr/adr-015.md), [S59](../stories/s59.md)) are off unless the operator turns them on. The switch is one environment variable on `nava-core`, `NAVA_CATEGORIES_ENABLED` (ADR-015 D12).

| Value | Meaning |
|---|---|
| unset, empty or `false` | Off (the default). A create or publish whose definition sets `categories` is refused with `422 categories_not_enabled`, and nothing is written. |
| `true` | On. Tenant admins may publish categories. |
| anything else | `nava-core` does not start: `NAVA_CATEGORIES_ENABLED: want true or false`. |

Off, everything else still works: saves and reads of tickets of a type that already has categories, and a publish that leaves `categories` out, which keeps the stored ones. `nava-worker` does not read the variable.

**What an administrator sees.** Tenant admins set categories up in the console: **Admin**, a ticket type, the **Categories** tab ([S61](../stories/s61.md), on its story branch until it merges). The tab is there whether the switch is on or off, because the server doesn't tell the console in advance. While it is off, **Publish new version** answers "Categories are not turned on for this installation" and "Ask your operator to enable categories before publishing." Nothing is saved, and what was typed stays on the page. After you turn the switch on, they must change something on the tab before they publish: the server repeats its stored refusal for an unchanged request.

## Why it waits for the new build

A build from before S59 does not know the `categories` column. If it publishes a new version of a type that has categories, it **drops them**: the new version has none, and the type's tickets are then checked against the shared fields only. So the switch goes on only when no old build can publish.

## Turn it on

1. **Confirm every `nava-core` and `nava-worker` runs the new build**, the one with migration `20261211070200_records_dormant_data` applied. On the Compose stack:

   ```sh
   docker compose ps --format '{{.Service}} {{.Image}}' | grep -E 'nava-(core|worker)'
   ```

   Both images must carry the new build's tag (`NAVA_IMAGE_TAG`). Do not go on while any instance, in any replica set or region, still runs an older one.
2. **Set the variable on `nava-core`.** In `.env` or the deployment's environment: `NAVA_CATEGORIES_ENABLED=true`. `compose.yaml` passes it through, default `false`.
3. **Restart `nava-core`**, every instance, **on the image step 1 confirmed**. In `compose.yaml` the image is `nava/nava-core:${NAVA_IMAGE_TAG:-dev}` and the service has a `build:` section: without the tag, the restart recreates `nava-core` on `:dev`, which may be another (older) build. Pin the tag, or set `NAVA_IMAGE_TAG` in `.env`, and leave the other services alone with `--no-deps`:

   ```sh
   NAVA_IMAGE_TAG=<tag from step 1> docker compose up -d --no-deps nava-core
   ```

4. **Check it** with one publish, in the console's **Categories** tab or through the API: a create or publish of a type whose `definition` sets `categories` now answers 201 instead of `422 categories_not_enabled`. Use a test type, or a type the tenant admin meant to give categories anyway. Do **not** run the S59 or S61 kit (`scripts/acceptance/s59.sh`, `s61.sh`) on a stack with real tenants: each needs a fresh acceptance stack, seeds demo data, publishes test types and restarts `nava-core`.

## Turn it off

Set `NAVA_CATEGORIES_ENABLED=false` and restart `nava-core` the same way (pinned tag, `--no-deps`). Types that already have categories keep them: their tickets are still checked by category, values are still set aside and returned. Only new categories cannot be published. This is safe at any time.

## Going back

**Going back to a build from before S59 is unsafe once any type has categories.** The old build would:

- drop `categories` the next time anyone publishes that type, so its tickets lose their category rules;
- check the type's tickets against the shared fields only, so a required category field is no longer enforced and a ticket can carry another category's fields;
- not move values on a category change: values already set aside in `records.dormant_data` stay there and never come back.

Turning the switch off does not make a rollback safe. If one is unavoidable, first list the types that have categories (the query below; row-level security returns only the tenants your session admits) and agree with their tenants that nobody publishes them until the new build is back.

```sql
SELECT DISTINCT d.tenant_id, d.key
FROM entity_definitions d
JOIN entity_definition_versions v
  ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE v.categories IS NOT NULL;
```

The migration's `Down` deletes every category definition and every set-aside value for good: see [Entity definitions](../database/entity-definitions.md#categories-categories-s59).
