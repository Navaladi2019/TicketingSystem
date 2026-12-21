// WCAG 2.x contrast pairs of ADR-007-A2 § Theme, after ADR-007-E1 (`border` is decorative and has no pair).
export interface ContrastPair {
  fg: string
  bg: string
  required: number
}

export interface ContrastFailure {
  pair: string
  ratio: number
  required: number
}

const aa = (fg: string, bg: string): ContrastPair => ({ fg, bg, required: 4.5 })
const ui = (fg: string, bg: string): ContrastPair => ({ fg, bg, required: 3 })

export const contrastPairs: readonly ContrastPair[] = [
  aa("on-accent", "accent"),
  aa("on-accent", "accent-hover"),
  aa("accent-text", "surface"),
  aa("accent-text", "bg"),
  aa("accent-text", "accent-subtle"),
  aa("text", "surface"),
  aa("text", "bg"),
  aa("text", "accent-subtle"),
  aa("text-2", "surface"),
  aa("text-2", "bg"),
  aa("danger", "surface"),
  ui("focus", "surface"),
  ui("focus", "bg"),
  ui("border-strong", "surface"),
  ui("border-strong", "bg"),
]

function channel(hex: string, at: number): number {
  const c = parseInt(hex.slice(at, at + 2), 16) / 255
  return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

function luminance(colour: string): number {
  let hex = colour.replace(/^#/, "").toLowerCase()
  if (hex.length === 3) hex = [...hex].map((c) => c + c).join("")
  if (!/^[0-9a-f]{6}$/.test(hex)) throw new Error(`not a #rgb or #rrggbb colour: ${colour}`)
  return 0.2126 * channel(hex, 0) + 0.7152 * channel(hex, 2) + 0.0722 * channel(hex, 4)
}

/** WCAG 2.x contrast ratio of two hex colours, rounded to two decimals. */
export function contrastRatio(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x)
  return Math.round(((hi + 0.05) / (lo + 0.05)) * 100) / 100
}

/**
 * `values` is one mode's resolved values keyed by token name without the `color-` prefix or with it
 * (`accent` or `color-accent`). Returns the pairs below their required ratio.
 */
export function checkContrast(values: Readonly<Record<string, string>>): ContrastFailure[] {
  const get = (name: string): string => {
    const v = values[name] ?? values[`color-${name}`]
    if (v === undefined) throw new Error(`missing colour ${name}`)
    return v
  }
  const failures: ContrastFailure[] = []
  for (const { fg, bg, required } of contrastPairs) {
    const ratio = contrastRatio(get(fg), get(bg))
    if (ratio < required) failures.push({ pair: `${fg}/${bg}`, ratio, required })
  }
  return failures
}
