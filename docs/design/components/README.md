# Nava Platform — Design System Component Sheets & Figma Export

Canonical UX source: Google Stitch project **Nava Platform — Unified UX** (`projects/4532982388408271109`), design system **Nava Core Workspace Design System** (`assets/17509370667136191771`).

Canonical app token source on `main`: `tokens/` (`tokens/src/nava.tokens.json`, built into `tokens/defaults.json` and `tokens/dist/tokens.css`).

> **Note on `.fig` format:** Neither Google Stitch nor this agent runtime emits proprietary binary `.fig` archives directly. Instead, this directory provides editable vector `.svg` component sheets (with named `<g id="...">` layer groups and embedded vector icons), W3C/Tokens Studio design token JSON for Figma Variables, and the raw Stitch HTML/PNG exports for plugins such as `html.to.design`.

## Files

| Artifact | Purpose | Source Stitch Screen ID |
| --- | --- | --- |
| `figma/base-ui-primitives.svg` | Vector component sheet aligned to `tokens/defaults.json`: Buttons, Inputs/Toggles/Filter Chips, Nav/Tabs/Segmented Controls, Status Dots/Urgency/Badges/Avatars, Banners/Work Notes/Modals/Toasts, Queue Table Row & Record Property List | `f376cd64ec94442e80d8978c08ba761b` (`Design System / Base UI Primitives & Components`) |
| `figma/component-field-kit.svg` | Vector component sheet aligned to `tokens/defaults.json`: Form Field Governance States, Composite Object Fieldset, Typed Document Attachment Slot, Workflow/Status Badges, 6-Slot Pinned Summary & Jump Chips, Conflict Diff & Advisory AI Cards | `cfbcd8f812154fdcae853e2d4e0f0d3e` (`Design System / Component & Field Kit`) |
| `figma/figma-variables.tokens.json` | W3C DTCG / Tokens Studio JSON (`core`, `color/light`, `color/dark`, `$themes`) matching `tokens/src/nava.tokens.json` and `tokens/defaults.json` | `assets/17509370667136191771` |
| `stitch/base-ui-primitives.html` | Raw Stitch HTML visual reference (colours may differ from `tokens/defaults.json`) | `f376cd64ec94442e80d8978c08ba761b` |
| `stitch/base-ui-primitives.png` | High-resolution Stitch raster visual reference (colours may differ from `tokens/defaults.json`) | `f376cd64ec94442e80d8978c08ba761b` |
| `stitch/component-field-kit.html` | Raw Stitch HTML visual reference of owner's Domain & Field Kit (colours may differ from `tokens/defaults.json`) | `cfbcd8f812154fdcae853e2d4e0f0d3e` |
| `stitch/component-field-kit.png` | High-resolution Stitch raster visual reference of owner's Domain & Field Kit (colours may differ from `tokens/defaults.json`) | `cfbcd8f812154fdcae853e2d4e0f0d3e` |

## Importing into Figma

1. **Editable Vector Layers (no plugin required):** Drag and drop `figma/base-ui-primitives.svg` and `figma/component-field-kit.svg` directly onto a Figma canvas (or **File → Place**). Each section (`1-buttons-and-action-triggers`, etc.) and Material icon renders as named vector paths, rounded rects, and editable `Inter` text nodes (no icon-font install required).
2. **Design Tokens / Figma Variables:** Import `figma/figma-variables.tokens.json` via the **Tokens Studio for Figma** plugin (or map to Figma Variables using the `Light` and `Dark` `$themes` sets). The app's generated CSS custom properties, Tailwind v4 theme, and widget fallbacks live under `tokens/` (`tokens/dist/tokens.css`, `tokens/dist/tailwind.css`, `tokens/dist/fallbacks.ts`), generated from `tokens/src/nava.tokens.json`.
3. **Visual Reference via Plugin (optional):** `stitch/base-ui-primitives.html` and `stitch/component-field-kit.html` can be inspected or imported via `html.to.design`, keeping in mind that these raw Stitch exports are visual references only and their colours may differ from `tokens/defaults.json`.

## Accessibility & Token Alignment

- **WCAG 2.2 AA muted-text token (`color-text-3`):** Stitch's original Material `outline` hex `#737784` fails 4.5:1 text contrast on `#ffffff`, so `tokens/defaults.json` sets `--nava-color-text-3: #6b6f7b` (`5.02:1` on `#ffffff` surface, `4.55:1` on `#f2f4f6` surface-sunken) and reserves `#737784` for `color-border-strong` (3:1 UI control border contrast). Both `figma/*.svg` and `figma/figma-variables.tokens.json` use `#6b6f7b` for `text-3`.
- **SVG colour and radius alignment:** Every colour in `figma/base-ui-primitives.svg` and `figma/component-field-kit.svg` comes from `tokens/defaults.json`. Light-mode surfaces, borders, text, and semantic tones use `light` values; dark-chrome elements (the top navigation bar chips, dark header search, and dark toast) use `dark` values (`#eceef1` `color-text`, `#2a2f37` `color-border`, `#aec6ff` `color-accent-text`) over `#191c1e` (`color-scrim`). Structural radii use `4`, `6`, `8`, and `12` (`radius-sm`/`md`/`lg`/`xl`), circles/pills use half-dimension `rx`, and the focused input halo in `figma/base-ui-primitives.svg` uses `rx="10"` (`radius-lg` `8` + 2px outer offset).
- **`@nava/ui` mapping:** Primitives in these sheets map to `ui/src/components/ui/` (`button.tsx`, `input.tsx`, `input-group.tsx`, `field.tsx`, `select.tsx`, `combobox.tsx`, `checkbox.tsx`, `date-picker.tsx`, `tabs.tsx`, `sidebar.tsx`, `dialog.tsx`, `drawer.tsx`, `toast.tsx`, `tooltip.tsx`, `table.tsx`) and `ui/src/components/data-table.tsx`. See `docs/handbook/src/system/design-system.md` for the full token and component contract.
