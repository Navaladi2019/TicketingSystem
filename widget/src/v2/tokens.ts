import { fallback } from "@nava/tokens/fallbacks";
// A plain string, so no published .d.ts names @nava/tokens (it is bundled, like forms-core).
type TokenName = keyof typeof fallback;

// v1 `--nava-*` names that stay as fallbacks for one major version (ADR-007-A2 A2-4 alias table).
// `--nava-color-bg` is deliberately absent: its meaning changed, so v2 elements paint on `surface` and never read it.
const V1_ALIAS: Partial<Record<TokenName, string>> = {
  "color-text": "color-text",
  "color-text-2": "color-muted",
  "color-danger": "color-error",
  "radius-md": "radius",
  "space-8": "spacing",
  "font-family-sans": "font-family",
};

/**
 * `var(--nava-<name>, <fallback>)`. With a v1 alias: `var(--nava-new, var(--nava-old, <default>))`.
 * The widget never declares `--nava-*` itself (spike T1): the host page's `:root` is the only source and these are only fallbacks.
 * `font-family-sans` defaults to `inherit` in the widget (ADR-007-A2 layout rule), not to the token's own value.
 */
export function tok(name: TokenName): string {
  const dflt = name === "font-family-sans" ? "inherit" : fallback[name];
  const old = V1_ALIAS[name];
  return old && old !== name ? `var(--nava-${name}, var(--nava-${old}, ${dflt}))` : `var(--nava-${name}, ${dflt})`;
}
