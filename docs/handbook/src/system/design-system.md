---
title: "Design system: tokens, components and the form model"
section: system
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/adr/ADR-007-A2-requester-widget-v2.md, docs/delivery/plan-adr-013.md, docs/pins.md, tokens/src/nava.tokens.json, tokens/scripts/build.mjs, tokens/src/contrast.ts, tokens/scripts/check-names.mjs, tokens/package.json, tokens/README.md, make/tokens.mk, console/src/theme-mode.ts, forms-core/src/index.ts, forms-core/package.json, widget/src/render.ts, widget/scripts/build.mjs, ui/src/index.ts, ui/src/styles.css, ui/src/shadcn-tailwind.css, ui/components.json, ui/THIRD_PARTY.md, ui/e2e/csp.spec.ts, ui/e2e/settled.spec.ts, scripts/ci/check-ui-pins.mjs, stylelint.config.mjs, eslint.config.mjs, ui/src/forms/index.ts]
adrs: [ADR-013, ADR-007-A2, ADR-007-E1, ADR-007-E2, ADR-015]
stories: [S46, S47, S51, S52, S60, S70]
---

Delivered by [S46](../stories/s46.md) (P14-01, TICK-1373). [S47](../stories/s47.md) added `@nava/tokens` (TICK-1403) and `@nava/forms-core` (TICK-1381).

## In plain words

Every screen draws from one shared look: one list of named colours, sizes and spacings, and one set of controls (buttons, inputs, menus, the side menu, tables). The list is the package `@nava/tokens`; the controls are `@nava/ui`. A screen never picks a colour of its own; it names a token, so a theme or dark mode changes the whole app at once.

## The tokens: `@nava/tokens`

One JSON file, `tokens/src/nava.tokens.json`, holds every value. It is the only file that may hold a colour literal; stylelint (`color-no-hex`, `color-named`) fails on one in the `ui/` styles. Never edit a generated file: change the JSON, run `task tokens:build`, and commit both.

| Generated output | Import | Who uses it |
|---|---|---|
| `tokens/dist/tokens.css` | `@nava/tokens/tokens.css` | The console: every token as a CSS property |
| `tokens/dist/tailwind.css` | `@nava/tokens/tailwind.css` | The console: the Tailwind v4 theme, all aliases of the properties |
| `tokens/dist/fallbacks.ts` | `@nava/tokens/fallbacks` | [Widget v2](../operations/requester-widget.md#styling): the light values, for a host page that sets no token. v1's `<nava-records>` does not use it |

The build also writes `dist/names.json` (the list of names) and `defaults.json` (every value, light and dark).

**Names.** The JSON path `a.b-c` becomes the CSS property `--nava-a-b-c`. The sets `core`, `color/light` and `color/dark` are not part of the name: `color.accent-hover` in `color/light` is `--nava-color-accent-hover`.

**The names are the contract.** Tenants and host pages will set them, so removing or renaming one needs a major version of `@nava/tokens`. Changing a value is a minor one. The CI job `tokens` (`make tokens-check`) fails on a name removed without a major version, and on generated files that do not match the JSON.

**Dark mode** is the same colour names with other values, under `[data-nava-theme="dark"]` on the page's root element. The console sets that attribute from the operating system's setting (`console/src/theme-mode.ts`).

shadcn's own variables (`--background`, `--primary`, `--sidebar`, …) are aliases of `--nava-*`. There is no second palette.

### The contrast pairs

`tokens/src/contrast.ts` lists the colour pairs that must stay readable (WCAG 2 AA, [ADR-007-E1](../adr/adr-007-e1.md), [ADR-007-E2](../adr/adr-007-e2.md)). The tests check each one in light and dark. The server ([The tenant theme](tenant-theme.md#the-contrast-check)) and the [Portal theme](console-admin.md#portal-theme-s52) screen check a tenant's colours against the same 15 pairs.

| Foreground | On | At least |
|---|---|---|
| `on-accent` | `accent`, `accent-hover` (S52) | 4.5:1 |
| `accent-text` | `surface`, `bg`, `accent-subtle` | 4.5:1 |
| `text` | `surface`, `bg`, `accent-subtle` | 4.5:1 |
| `text-2` | `surface`, `bg` | 4.5:1 |
| `danger` | `surface` | 4.5:1 |
| `focus` | `surface`, `bg` | 3:1 |
| `border-strong` | `surface`, `bg` | 3:1 |

`border` is decorative only (dividers, card edges, table rules) and has no pair; a control's outline uses `border-strong`. The list covers one hover colour, `accent-hover`, the main button's background under the mouse. It covers no other hover background, such as an outline button's ([accepted in ADR-007-E2](../adr/adr-007-e2.md#accepted-risk)). A filled button must use a hover token, never a see-through version of a colour, because no pair can check that.

## The form model: `@nava/forms-core`

`forms-core/` turns an entity type's JSON Schema into form fields: which control a property gets, its choices, its SHOW/HIDE rule (`x-nava-rule`), and which required fields the form cannot draw. It also maps the server's error pointers to fields.

S47 moved this code out of the widget so that the widget and the console share it. Each draws the fields its own way: the widget with plain HTML elements, the [portal](console-portal.md#the-form) with React. The package imports no React, DOM or UI library (lint rule), compiles no schema and uses no `eval`. It is private and source-only; the widget's build bundles it in, so the widget is still one file.

### Categories in `forms-core` (S60)

[S60](../stories/s60.md) added the rules for a type whose form [changes with its category](../adr/adr-015.md). They are pure functions over what `getEntityType` returns. A type without categories gets the same answers as before.

| Function | Answers |
|---|---|
| `formSchemaOf` | Which schema to draw: `form_schema`, else `schema` |
| `parseCategories` | The selector field and each category's required fields and retired mark. Without a valid `field` or `items` the type counts as having none; a malformed item is skipped, and a malformed `required` list reads as empty. |
| `categoryFieldKeys` | Which fields belong to a category: those with a show rule on the selector |
| `requiredNames` | The required fields: the schema's own plus the chosen category's |
| `categoryChoices` | The categories to offer: no retired one, unless the ticket is already in it |
| `categoryLocked` | Whether a saved category is fixed (`x-nava-immutable`) |
| `errorTarget` | Whether a `422` goes on a field or, when the field is not drawn, in the general message |

The workspace's [ticket page](console-workspace.md#changing-the-category-s60) uses all of them, and the [create form](console-portal.md#types-with-categories-s60) all but the last two. The widget applies only the show rules, through its own renderer. What each form sends is decided in that form, not here. Tests: `forms-core/test/model.test.ts`.

### Form layout in `forms-core` (S55)

[S55](../stories/s55.md) added the rules for drawing a type's [layout](core-metadata.md#form-layout-s54) ([ADR-014](../adr/adr-014.md) L4). They are pure functions. The caller passes `visible`, which says whether this person may see a field now. It combines the field masks with the category rules.

| Function | Answers |
|---|---|
| `parseLayout` | The layout, or null when there is none or it can't be read. Members it doesn't know are ignored. |
| `layoutView` | What the ticket page draws: the pinned fields, the sections in order, then "Other" with every field no list names |
| `portalView` | What the portal asks for: one entry per step, or one page without steps. Pinned portal fields go first in the first step. Null when the layout has no `portal`. |
| `hiddenByRules` | The fields the category rules hide for the values typed so far |

- **A field that isn't visible is never in the result**, and neither is its name. It doesn't move to "Other".
- **A section or step with no field left is dropped.** It comes back when a field in it shows again.
- A name the schema doesn't have is ignored.
- A section title is text an administrator typed. Draw it as text, never as HTML.

The portal form, the ticket page and the Layout tab's preview call the same functions. Tests: `forms-core/test/layout.test.ts`.

## The components: `@nava/ui`

`ui/src/index.ts` is the public surface (PLAN-014 contract C1): `Button`, `Input`, `InputGroup`, `Textarea`, `Label`, `Field`, `Select`, `Combobox`, `Checkbox`, `Calendar`, `DatePicker`, `Dialog`, `Drawer`, `Sheet`, `Popover`, `DropdownMenu`, `Tabs`, `Toast`, `Tooltip`, `Pagination`, `Timeline`, `Sidebar`, `Separator`, `Skeleton`, `Table`, and `DataTable` (the TanStack Table recipe with server cursor paging, `manualPagination` and `manualSorting`). `UiLabelsProvider` passes the console's translated labels in, so `ui/` holds no English strings.

The rules (ADR-013 D1):

1. **shadcn/ui on the UI SDK base, vendored.** The components are generated with `npx shadcn@4.24.1 add <item>` (style `ui-sdk-nova`, `ui/components.json`) and committed in `ui/src/components/ui/`. The generated file is committed unchanged first and adapted in a second commit, so a regeneration is a reviewable diff. The `shadcn` CLI is never a dependency. shadcn/ui is MIT; its notice is in `ui/THIRD_PARTY.md`.
2. **UI SDK is the primitive layer.** `@ui-sdk/react` and `@ui-sdk/core` stay on exactly `0.1.0-beta.24`, the same beta for both, reset after every `add`. Only `ui/` may import `@ui-sdk/*` (ESLint). `@ui-sdk/web` is not used. The agent bridge (`@ui-sdk/*/agent`, `@ui-sdk/*/observe`) is banned until Epic 27's security review. No Radix.
3. **Tailwind v4 at build time only** (`@tailwindcss/vite`): it emits static hashed CSS; no Tailwind runtime, no CDN. `shadcn/tailwind.css` is copied into `ui/src/shadcn-tailwind.css`.
4. **No `sidebar_state` cookie.** The side menu's open state lives in memory.
5. **CSP-clean.** Every component renders under the console's exact CSP (`style-src 'self'`) with zero `<style>` elements, because of the empty `csp-nonce` meta tag. Spike S2 proved it before anything was built on it, and `ui/e2e/csp.spec.ts` keeps it as a guard for every later `ui/` change.

## Forms shared by the console and the support page (S70)

`@nava/ui/forms` (`ui/src/forms`, TICK-1538) holds what both apps need to show a ticket: `SchemaForm`, `ValueText`, and the time and theme code. It moved out of `console/src`. `SchemaForm`'s optional `offForm` prop is for a refusal about a field that is not on the form; only the support page passes it.

## Pins

The exact versions are in [`docs/pins.md`](../../../pins.md#frontend-npm-workspaces) (section "Frontend"), locked in the root `package-lock.json`. `scripts/ci/check-ui-pins.mjs` (CI-C15, run by `make lint`) fails if the lockfile holds any other `@ui-sdk/*` version, or if `cn`, `class-variance-authority`, `lucide-react`, `tailwindcss`, `@tailwindcss/vite` or `tw-animate-css` is not an exact pin. UI SDK is a beta with no WCAG conformance claim or support policy (AR-TICK-1366-05): it is upgraded only by a gated PR.

The npm workspaces are `tokens`, `sdk/ts`, `widget`, `ui`, `forms-core`, `console`, `operator-console` and `portal` (S70).

## Where the look comes from

The token values and the component look come from the Stitch project [`Nava Platform — Unified UX`](https://stitch.withgoogle.com/projects/4532982388408271109), design system `Nava Core Workspace Design System`. It is private. The field and component kit is [Component & Field Kit](https://stitch.withgoogle.com/projects/4532982388408271109?node-id=cfbcd8f812154fdcae853e2d4e0f0d3e). Penpot is no longer used.

## Related

- [The console](console.md), [The requester portal](console-portal.md), [ADR-013](../adr/adr-013.md) D1, [ADR-007-A2](../adr/adr-007-a2.md) (requester widget v2, one token set)
