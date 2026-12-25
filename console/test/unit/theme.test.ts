/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// The client's copy of the theme grammar (ADR-007-A2 § Theme) and how values reach setProperty. The corpus is
// the server's (tokens/test/theme-corpus.json), so both agree on every item.
import { describe, expect, it } from "vitest"

import corpus from "../../../tokens/test/theme-corpus.json"
import { applyTheme, checkValue, THEME_TOKENS } from "~/portal/theme"

/** A style stand-in that records what reached setProperty. */
function style() {
  const set = new Map<string, string>()
  return { set, setProperty: (n: string, v: string) => void set.set(n, v), removeProperty: (n: string) => (set.delete(n), "") }
}

describe("theme grammar", () => {
  it("has a corpus to check against", () => {
    expect(corpus.filter((c) => !c.accept).length).toBeGreaterThan(100)
    expect(corpus.filter((c) => c.accept).length).toBeGreaterThan(10)
  })

  it("accepts and refuses exactly what the server's corpus says", () => {
    const wrong = corpus.filter((c) => (checkValue(c.token, c.value).value !== undefined) !== c.accept)
    expect(wrong).toEqual([])
  })

  it("never passes a refused corpus item to setProperty", () => {
    for (const c of corpus.filter((x) => !x.accept)) {
      const s = style()
      applyTheme(s, { [c.token]: c.value })
      expect([...s.set.values()], JSON.stringify(c)).toEqual([])
    }
  })

  it("applies only allow-listed tokens, lower-cases colours and maps a font name to its stack", () => {
    const s = style()
    applyTheme(s, { "color-accent": "#ABC", "radius-md": "8px", "font-family-sans": "system-serif", "color-danger": "#000000", __proto__x: "1px" })
    expect(Object.fromEntries(s.set)).toEqual({ "--nava-color-accent": "#abc", "--nava-radius-md": "8px", "--nava-font-family-sans": "ui-serif, Georgia, serif" })
    expect(THEME_TOKENS).toHaveLength(14)
  })

  it.each([
    ["inter", "Inter, system-ui, sans-serif"],
    ["system-sans", "system-ui, sans-serif"],
    ["system-serif", "ui-serif, Georgia, serif"],
    ["system-mono", "ui-monospace, monospace"],
  ])("maps the font name %s to our stack before setProperty", (name, stack) => {
    const s = style()
    applyTheme(s, { "font-family-sans": name })
    expect(Object.fromEntries(s.set)).toEqual({ "--nava-font-family-sans": stack })
  })

  it("clears what an earlier theme set", () => {
    const s = style()
    applyTheme(s, { "color-accent": "#000000", "color-bg": "#ffffff" })
    applyTheme(s, { "color-bg": "#000000" })
    expect(Object.fromEntries(s.set)).toEqual({ "--nava-color-bg": "#000000" })
  })
})
