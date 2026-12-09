---
title: "Design system: tokens and @nava/ui"
section: system
status: in-progress
sources: [docs/adr/ADR-013-console-frontend-stack.md, docs/adr/ADR-007-A2-requester-widget-v2.md, docs/delivery/plan-adr-013.md, docs/pins.md, tokens/src/nava.tokens.json, tokens/scripts/build.mjs, tokens/src/contrast.ts, ui/src/index.ts, ui/src/styles.css, ui/src/shadcn-tailwind.css, ui/components.json, ui/THIRD_PARTY.md, ui/e2e/csp.spec.ts, ui/e2e/settled.spec.ts, scripts/ci/check-ui-pins.mjs, stylelint.config.mjs, eslint.config.mjs]
adrs: [ADR-013, ADR-007-A2]
stories: [S46]
---

Delivered by [S46](../stories/s46.md) (P14-01, TICK-1373). Used by the console now; the requester widget moves onto the same tokens in S47 (ADR-007-A2).

## In plain words

Every screen draws from one shared look: one list of named colours, sizes and spacings, and one set of controls (buttons, inputs, menus, the side menu, tables). Both live in the `ui/` package, `@nava/ui`. A screen never picks a colour of its own; it names a token, so a theme or dark mode changes the whole app at once.

## The tokens: `@nava/tokens` (generated into `ui/`)

- The only file in the repository that may hold a colour literal. stylelint (`color-no-hex`, `color-named`) fails on one anywhere else.
- Every token is a CSS custom property named `--nava-*`: spacing (`--nava-space-4` to `-64`), radius, font size and weight, the font family (Inter, bundled), border width, motion, and the colours. Dark mode is the same names redefined under `prefers-color-scheme: dark`.
- The names come from the Penpot `Design System` file (sets `core`, `color/light`, `color/dark`). Penpot `a.b-c` becomes CSS `--nava-a-b-c`. **The names are the contract** shared with the widget and Epic 27: renaming or removing one is a breaking change (ADR-007-A2 A2-4).
- shadcn's semantic variables (`--background`, `--primary`, `--sidebar`, …) and Tailwind's `@theme inline` colours are only aliases of `--nava-*`. There is no second palette.

## The components: `@nava/ui`

`ui/src/index.ts` is the public surface (PLAN-014 contract C1): `Button`, `Input`, `InputGroup`, `Textarea`, `Label`, `Field`, `Select`, `Combobox`, `Checkbox`, `Calendar`, `DatePicker`, `Dialog`, `Drawer`, `Sheet`, `Popover`, `DropdownMenu`, `Tabs`, `Toast`, `Tooltip`, `Pagination`, `Timeline`, `Sidebar`, `Separator`, `Skeleton`, `Table`, and `DataTable` (the TanStack Table recipe with server cursor paging, `manualPagination` and `manualSorting`). `UiLabelsProvider` passes the console's translated labels in, so `ui/` holds no English strings.

The rules (ADR-013 D1):

1. **shadcn/ui on the UI SDK base, vendored.** The components are generated with `npx shadcn@4.24.1 add <item>` (style `ui-sdk-nova`, `ui/components.json`) and committed in `ui/src/components/ui/`. The generated file is committed unchanged first and adapted in a second commit, so a regeneration is a reviewable diff. The `shadcn` CLI is never a dependency. shadcn/ui is MIT; its notice is in `ui/THIRD_PARTY.md`.
2. **UI SDK is the primitive layer.** `@ui-sdk/react` and `@ui-sdk/core` stay on exactly `0.1.0-beta.24`, the same beta for both, reset after every `add`. Only `ui/` may import `@ui-sdk/*` (ESLint). `@ui-sdk/web` is not used. The agent bridge (`@ui-sdk/*/agent`, `@ui-sdk/*/observe`) is banned until Epic 27's security review. No Radix.
3. **Tailwind v4 at build time only** (`@tailwindcss/vite`): it emits static hashed CSS; no Tailwind runtime, no CDN. `shadcn/tailwind.css` is copied into `ui/src/shadcn-tailwind.css`.
4. **No `sidebar_state` cookie.** The side menu's open state lives in memory.
5. **CSP-clean.** Every component renders under the console's exact CSP (`style-src 'self'`) with zero `<style>` elements, because of the empty `csp-nonce` meta tag. Spike S2 proved it before anything was built on it, and `ui/e2e/csp.spec.ts` keeps it as a guard for every later `ui/` change.

## Pins

The exact versions are in [`docs/pins.md`](../../../pins.md#frontend-npm-workspaces) (section "Frontend"), locked in the root `package-lock.json`. `scripts/ci/check-ui-pins.mjs` (CI-C15, run by `make lint`) fails if the lockfile holds any other `@ui-sdk/*` version, or if `cn`, `class-variance-authority`, `lucide-react`, `tailwindcss`, `@tailwindcss/vite` or `tw-animate-css` is not an exact pin. UI SDK is a beta with no WCAG conformance claim or support policy (AR-TICK-1366-05): it is upgraded only by a gated PR.

The npm workspaces are `sdk/ts`, `widget`, `ui`, `forms-core` and `console`.

## Penpot

The source of the tokens and the component look is the Penpot library **`Design System`**, page `Final` (the UX Design Lead's file, also called `NAVA / Design System`). Its link goes here when TICK-1367 closes; until then, ask the UX Design Lead. The screens that use the library are in the files listed on [The console](console.md#the-screens-and-the-ux-boards).

## Related

- [The console](console.md), [ADR-013](../adr/adr-013.md) D1, [ADR-007-A2](../adr/adr-007-a2.md) (requester widget v2, one token set)
