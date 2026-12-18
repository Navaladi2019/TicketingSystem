// The tenant theme in the browser (ADR-007-A2 § Theme). The value grammar is a copy of the server's
// (internal/tenantsettings/theme), kept equal by tokens/test/theme-corpus.json. Values reach the page only
// through CSSStyleDeclaration.setProperty on one rule of a constructed style sheet: never as CSS text.
import defaults from "@nava/tokens/defaults.json"

export type Mode = "light" | "dark"
export type ThemeValues = Record<string, string>

export const COLOUR_GROUPS = {
  accent: ["color-accent", "color-accent-hover", "color-accent-subtle", "color-accent-text", "color-on-accent"],
  surface: ["color-bg", "color-surface", "color-text", "color-border", "color-focus"],
} as const
export const RADIUS_TOKENS = ["radius-sm", "radius-md", "radius-lg"] as const
export const FONT_TOKEN = "font-family-sans"

/** The fonts a tenant may pick, each a self-hosted or system stack. A tenant never sends a stack. */
export const FONT_STACKS: Readonly<Record<string, string>> = {
  inter: "Inter, system-ui, sans-serif",
  "system-sans": "system-ui, sans-serif",
  "system-serif": "ui-serif, Georgia, serif",
  "system-mono": "ui-monospace, monospace",
}

const COLOURS: readonly string[] = [...COLOUR_GROUPS.accent, ...COLOUR_GROUPS.surface]
export const THEME_TOKENS: readonly string[] = [...COLOURS, ...RADIUS_TOKENS, FONT_TOKEN]

/** Why a value is refused: the server's `theme_invalid` reasons. */
export type Reason = "unknown_token" | "non_ascii" | "forbidden_character" | "grammar" | "range" | "unknown_font"

/** The value to use (colours lower-cased), or why it is refused. */
export function checkValue(token: string, value: string): { value: string; reason?: undefined } | { value?: undefined; reason: Reason } {
  if (!THEME_TOKENS.includes(token)) return { reason: "unknown_token" }
  if (!/^[\x20-\x7e]*$/.test(value)) return { reason: "non_ascii" }
  if (/[(\\;{}@]|\/\*/.test(value)) return { reason: "forbidden_character" }
  if (COLOURS.includes(token)) return /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(value) ? { value: value.toLowerCase() } : { reason: "grammar" }
  if (token === FONT_TOKEN) return Object.hasOwn(FONT_STACKS, value) ? { value } : { reason: "unknown_font" }
  const radius = /^([0-9]{1,2}(?:\.[0-9]{1,3})?)(px|rem)$/.exec(value)
  if (!radius) return { reason: "grammar" }
  return Number(radius[1]) <= (radius[2] === "px" ? 32 : 2) ? { value } : { reason: "range" }
}

/** The allow-listed values that pass the grammar; anything else is dropped. */
export function validValues(values: Readonly<ThemeValues>): ThemeValues {
  const out: ThemeValues = {}
  for (const token of THEME_TOKENS) {
    const raw = Object.hasOwn(values, token) ? values[token] : undefined
    const checked = typeof raw === "string" ? checkValue(token, raw).value : undefined
    if (checked !== undefined) out[token] = checked
  }
  return out
}

/** A mode's `@nava/tokens` defaults with the tenant's valid values over them. */
export function resolvedValues(mode: Mode, values: Readonly<ThemeValues>): ThemeValues {
  return { ...(defaults[mode] as ThemeValues), ...validValues(values) }
}

type Style = Pick<CSSStyleDeclaration, "setProperty" | "removeProperty">

const cssValue = (token: string, value: string) => (token === FONT_TOKEN ? (FONT_STACKS[value] ?? value) : value)

/** Sets the valid tenant values on `style` and clears the other brand tokens. */
export function applyTheme(style: Style, values: Readonly<ThemeValues>): void {
  const valid = validValues(values)
  for (const token of THEME_TOKENS) {
    const value = valid[token]
    if (value === undefined) style.removeProperty(`--nava-${token}`)
    else style.setProperty(`--nava-${token}`, cssValue(token, value))
  }
}

/** Sets a whole resolved mode (defaults included) on `style`: the preview, whatever mode the page is in. */
export function applyResolved(style: Style, resolved: Readonly<ThemeValues>): void {
  for (const [token, value] of Object.entries(resolved)) {
    if (/^(color|radius)-|^font-family-sans$/.test(token)) style.setProperty(`--nava-${token}`, cssValue(token, value))
  }
}

/**
 * A constructed style sheet (CSP allows no inline styles) with one empty rule per selector, and each rule's
 * style to set values on. Selectors are always our own text.
 */
export function themeSheet(selectors: readonly string[], doc: Document = document): { styles: CSSStyleDeclaration[]; remove: () => void } {
  const sheet = new CSSStyleSheet()
  const styles = selectors.map((selector, i) => (sheet.cssRules[sheet.insertRule(`${selector} {}`, i)] as CSSStyleRule).style)
  doc.adoptedStyleSheets = [...doc.adoptedStyleSheets, sheet]
  return { styles, remove: () => void (doc.adoptedStyleSheets = doc.adoptedStyleSheets.filter((s) => s !== sheet)) }
}
