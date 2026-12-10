import { expect, test } from "vitest"
import { followSystemTheme } from "../../src/theme-mode"

function fakeWindow(dark: boolean) {
  const attrs = new Map<string, string>()
  let listener: () => void = () => {}
  const query = { matches: dark, addEventListener: (_: string, l: () => void) => (listener = l) }
  const win = {
    matchMedia: () => query,
    document: { documentElement: { setAttribute: (k: string, v: string) => attrs.set(k, v), removeAttribute: (k: string) => attrs.delete(k) } },
  } as unknown as Window
  return { win, attrs, flip: (d: boolean) => { query.matches = d; listener() } }
}

test("dark mode sets data-nava-theme and follows the system", () => {
  const f = fakeWindow(true)
  followSystemTheme(f.win)
  expect(f.attrs.get("data-nava-theme")).toBe("dark")
  f.flip(false)
  expect(f.attrs.has("data-nava-theme")).toBe(false)
})
