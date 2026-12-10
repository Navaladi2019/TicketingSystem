# Nava Platform — Design System Component Sheets & Figma Export

Canonical UX source: Google Stitch project **Nava Platform — Unified UX** (`projects/4532982388408271109`), design system **Nava Core Workspace Design System** (`assets/17509370667136191771`).

> **Note on `.fig` format:** Neither Google Stitch nor this agent runtime emits proprietary binary `.fig` archives directly. Instead, this directory provides editable vector `.svg` component sheets (with named `<g id="...">` layer groups and embedded vector icons), W3C/Tokens Studio design token JSON for Figma Variables, and the raw Stitch HTML/PNG exports for plugins such as `html.to.design`.

## Files

| Artifact | Purpose | Source Stitch Screen ID |
| --- | --- | --- |
| `figma/base-ui-primitives.svg` | Vector component sheet: Buttons, Inputs/Toggles/Filter Chips, Nav/Tabs/Segmented Controls, Status Dots/Urgency/Badges/Avatars, Banners/Work Notes/Modals/Toasts, Queue Table Row & Record Property List | `f376cd64ec94442e80d8978c08ba761b` (`Design System / Base UI Primitives & Components`) |
| `figma/component-field-kit.svg` | Vector component sheet: Form Field Governance States, Composite Object Fieldset, Typed Document Attachment Slot, Workflow/Status Badges, 6-Slot Pinned Summary & Jump Chips, Conflict Diff & Advisory AI Cards | `cfbcd8f812154fdcae853e2d4e0f0d3e` (`Design System / Component & Field Kit`) |
| `figma/figma-variables.tokens.json` | W3C DTCG / Tokens Studio JSON (`core`, `color/light`, `color/dark`, `$themes`) aligned with `ui/tokens.css` and `docs/adr/ADR-007/E1/nava.tokens.DRAFT.json` | `assets/17509370667136191771` |
| `stitch/base-ui-primitives.html` | Raw Stitch HTML export (WCAG AA `#6B6F7B` muted-text override applied in SVG export) | `f376cd64ec94442e80d8978c08ba761b` |
| `stitch/base-ui-primitives.png` | High-resolution Stitch raster reference | `f376cd64ec94442e80d8978c08ba761b` |
| `stitch/component-field-kit.html` | Raw Stitch HTML export of owner's Domain & Field Kit | `cfbcd8f812154fdcae853e2d4e0f0d3e` |
| `stitch/component-field-kit.png` | High-resolution Stitch raster reference of owner's Domain & Field Kit | `cfbcd8f812154fdcae853e2d4e0f0d3e` |

## Importing into Figma

1. **Editable Vector Layers (no plugin required):** Drag and drop `figma/base-ui-primitives.svg` and `figma/component-field-kit.svg` directly onto a Figma canvas (or **File → Place**). Each section (`1-buttons-and-action-triggers`, etc.) and Material icon renders as named vector paths, rounded rects, and editable `Inter` text nodes (no icon-font install required).
2. **Design Tokens / Figma Variables:** Import `figma/figma-variables.tokens.json` via the **Tokens Studio for Figma** plugin (or map to Figma Variables using the `Light` and `Dark` `$themes` sets). CSS custom properties live in `ui/tokens.css`.
3. **Auto-Layout Frames via Plugin (optional):** Import `stitch/base-ui-primitives.html` and `stitch/component-field-kit.html` via the `html.to.design` Figma plugin.

## Accessibility & Token Alignment

- **WCAG 2.2 AA muted-text override:** Stitch's default Tailwind `outline` hex `#737784` fails 4.5:1 contrast on `#FFFFFF`. All text rendered with `text-outline` on light surfaces in `figma/*.svg` uses `#6B6F7B`; `ui/tokens.css` uses `--nava-color-text-3: #626976`.
- **`@nava/ui` mapping:** Primitives in these sheets map to `ui/src/components/ui/`: `button.tsx`, `input.tsx`, `input-group.tsx`, `field.tsx`, `select.tsx`, `combobox.tsx`, `checkbox.tsx`, `date-picker.tsx`, `tabs.tsx`, `sidebar.tsx`, `dialog.tsx`, `drawer.tsx`, `toast.tsx`, `tooltip.tsx`, `table.tsx`, and `data-table.tsx`.
