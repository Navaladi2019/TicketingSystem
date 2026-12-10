# @nava/tokens

The platform's design tokens: one JSON file, `src/nava.tokens.json`, built into CSS properties, a Tailwind v4 theme and widget fallbacks. Change the JSON, run `task tokens:build`, and commit the generated files with it.

## Rules

- **The names are the contract** (ADR-007-A2 A2-4). Removing or renaming one needs a major version. Changing a value is a minor one.
- **`color-border` is decorative only** (ADR-007-E1 E1-2). Use it for dividers, card and panel edges, and table rules. Any line that marks a control or its state (inputs, selects, checkboxes, radios, chips, outlined buttons, dialog edges) uses `color-border-strong`, `color-focus` or `color-danger`.
- **Readable colours** (ADR-007-E1 E1-1). `src/contrast.ts` lists the colour pairs that must pass, and the tests check them in light and dark.

More: `docs/handbook/src/system/design-system.md`.
