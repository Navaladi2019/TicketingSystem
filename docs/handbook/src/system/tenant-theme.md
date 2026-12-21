---
title: "The tenant theme"
section: system
status: in-progress
sources: [docs/adr/ADR-007-A2-requester-widget-v2.md, docs/adr/ADR-007-E1-a2-border-contrast-pair.md, docs/adr/ADR-007-E2-hover-contrast-pair.md, console/src/portal/theme.ts, internal/tenantsettings/theme/theme.go, internal/tenantsettings/theme/contrast.go, internal/tenantsettings/themestore.go, internal/server/tenanttheme.go, cmd/nava-themecheck/main.go, docs/quality/release-checklist.md, tokens/test/theme-corpus.json, tokens/test/theme-fixtures.json, tokens/src/contrast.ts]
normative: docs/adr/ADR-007-A2-requester-widget-v2.md
adrs: [ADR-007-A2, ADR-007-E1, ADR-007-E2]
stories: [S50, S52]
operations: [getTenantTheme, putTenantTheme]
tables: [tenant_theme]
packages: [internal/tenantsettings/theme, internal/tenantsettings, cmd/nava-themecheck]
invariants: [I1, I2, I4, I7, I8]
tests: [TestTenantThemeSetAndRead, TestTenantThemeAuth, TestClientGateFrontsTheThemeRead, TestTenantThemeCorpusRefused, TestTenantThemeContrastPairs, TestTenantThemeHoverContrast, TestTenantThemeIfMatchAndReplay, TestTenantThemeIsolation, TestTenantThemeIsolationInsertForAnotherTenant, TestTenantThemeWriteNeedsAuditEntry, TestTenantThemeConcurrentChangesFromOneETag, TestSpikeS3Corpus, TestPairsMatchTokens, TestLightNeverFillsDark, TestEveryPairFailsInBothModes, TestFailingThemeExitsOneAndNamesTenantAndPair]
---

Delivered by [S50](../stories/s50.md). The screens that set and show it, and the hover pair, are [S52](../stories/s52.md), on its story branch.

## Purpose

A tenant admin can give the hosted portal the tenant's own colours, corner radius and font. The server accepts only a short list of settings in a fixed format, and refuses colours that make text hard to read. An admin sets it on the [Portal theme](console-admin.md#portal-theme-s52) screen, and the [portal applies it](console-portal.md#the-tenants-theme-s52) after sign-in. The embedded widget ignores it, because the host page themes the widget.

<!-- gen:operations ids=getTenantTheme,putTenantTheme -->

## Who can read and write it

| | Who | Notes |
|---|---|---|
| `GET` | any signed-in user of the tenant | The portal needs it to show a requester the right colours. No role check; the only `403` is the [client gate's](../security/11-host-apps.md), for a host app that is not enabled or a web origin that is not listed |
| `PUT` | a tenant admin | anyone else gets `403 forbidden`, and nothing is written |

The tenant is always the token's; nothing in the request names one. There is no read before sign-in. A tenant that never saved a theme reads `{"light": {}}`, which means our defaults.

## What can be set

```json
{"light": {"color-accent": "#0b5cad", "radius-md": "6px", "font-family-sans": "inter"},
 "dark":  {"color-accent": "#7db7ff", "color-on-accent": "#0b0f14"}}
```

| Setting | Accepted value |
|---|---|
| `color-accent`, `color-accent-hover`, `color-accent-subtle`, `color-accent-text`, `color-on-accent`, `color-focus`, `color-bg`, `color-surface`, `color-text`, `color-border` | `#rgb` or `#rrggbb`, stored in lower case; no transparency and no colour functions |
| `radius-sm`, `radius-md`, `radius-lg` | `px` from 0 to 32, or `rem` from 0 to 2 |
| `font-family-sans` | `inter`, `system-sans`, `system-serif` or `system-mono` |

Everything else (status colours, spacing, font sizes, motion) is fixed. A `PUT` replaces the whole theme; `{"light": {}}` clears it. Leaving out `dark` keeps dark mode on our defaults: light values never fill it.

Values are plain ASCII and may hold none of `(`, `\`, `;`, `{`, `}`, `@` or `/*`. With no `(`, CSS such as `url(` or `var(` cannot be written. **This format is the only control against CSS injection** (`AR-TICK-1397-01`, [Host apps](../security/11-host-apps.md#s50-transitions-and-the-theme)). Spike S3's corpus, `tokens/test/theme-corpus.json`, stays as a regression test.

## The contrast check

After the format check, the tenant's values are laid over the `@nava/tokens` defaults, and each mode is checked against the [contrast pairs](design-system.md#the-contrast-pairs). The first failing pair is the answer:

```json
{"code": "theme_contrast",
 "errors": [{"pointer": "/light", "rule": "contrast", "mode": "light",
             "pair": "on-accent/accent", "ratio": 1.07, "required": 4.5}]}
```

The Go list must equal `tokens/src/contrast.ts` (`TestPairsMatchTokens`). A grey `color-bg` can fail on `border-strong/bg`, although the tenant cannot set `border-strong`. That is intended ([ADR-007-E1](../adr/adr-007-e1.md)).

A setting the tenant leaves out uses our default; no colour is worked out from another. So a `#ffd400` accent with black text fails on `on-accent/accent-hover` at 2.38:1, because our default hover colour is dark blue. Setting `color-accent-hover` as well, for example to `#e6bf00`, passes ([ADR-007-E2](../adr/adr-007-e2.md)).

## Order of checks on PUT

| # | Check | Answer |
|---|---|---|
| 1 | the API middleware: signed in, client gate, rate limit, `Idempotency-Key`, strict JSON | `401`, `403`, `429`, `400`, `422 theme_invalid` |
| 2 | tenant admin | `403 forbidden` |
| 3 | `If-Match` missing or `*` | `428 if_match_required` |
| 4 | the format | `422 theme_invalid`, naming `mode`, `token` and `reason`, never the value |
| 5 | the contrast | `422 theme_contrast` |
| 6 | lock the tenant's row, compare the `ETag` | `412 version_conflict` with the current `ETag` |

A refusal writes nothing. A change writes the row and one `tenant_setting` audit entry in one transaction. Saving the theme already in force writes neither. Storage is on [Tenancy](../database/tenancy.md#the-brand-theme-tenant_theme-s50).

## When our defaults change

A new default colour can break a saved theme that passed before. So before each `@nava/tokens` release, `cmd/nava-themecheck` runs the contrast check again:

- In CI (the `tokens` job), over `tokens/test/theme-fixtures.json`.
- By a person, over a dump of production themes. The step is in [`docs/quality/release-checklist.md`](../../../quality/release-checklist.md).

Exit 1 names each failing tenant and pair, never a colour, and **blocks the release**. The defaults are fixed instead, because there is no way to notify tenants.

**One exception: the pair `on-accent/accent-hover`** ([ADR-007-E2](../adr/adr-007-e2.md), E2-5). A theme saved before that pair existed can fail it. It stays saved and in use, but it still blocks the release. The defaults are not changed for it, because no usable hover colour suits both our white button text and a tenant's dark one. The Technical Lead asks the tenant's admin to set `color-accent-hover`.

## Related

- [Design system](design-system.md), the tokens and their defaults.
- [ADR-007-A2](../adr/adr-007-a2.md) (A2-5), [ADR-007-E1](../adr/adr-007-e1.md) and [ADR-007-E2](../adr/adr-007-e2.md).
