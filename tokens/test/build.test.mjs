import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { build } from "../scripts/build.mjs"

const src = JSON.parse(readFileSync(new URL("../src/nava.tokens.json", import.meta.url), "utf8"))
const out = build(src)

test("tokens.css has :root light values and a dark theme block", () => {
  assert.match(out["dist/tokens.css"], /:root \{[^}]*--nava-color-bg: #f8f9fb;/)
  assert.match(out["dist/tokens.css"], /\[data-nava-theme="dark"\] \{[^}]*--nava-color-bg: #/)
  assert.match(out["dist/tokens.css"], /--nava-space-8: 8px;/)
})

test("nothing declares --nava-* on :host (A2-4)", () => {
  for (const text of Object.values(out)) assert.doesNotMatch(text, /:host/)
})

test("tailwind.css is a Tailwind v4 @theme block over the --nava-* variables", () => {
  const css = out["dist/tailwind.css"]
  assert.match(css, /@theme inline \{/)
  assert.match(css, /--radius-md: var\(--nava-radius-md\);/)
  assert.match(css, /--color-nava-accent: var\(--nava-color-accent\);/)
})

test("fallbacks.ts maps every token name to its light default", () => {
  const names = JSON.parse(out["dist/names.json"])
  assert.equal(names.length, 64)
  assert.deepEqual(names, [...names].sort())
  assert.match(out["dist/fallbacks.ts"], /export const fallback: Record<TokenName, string> = \{/)
  for (const n of names) assert.ok(out["dist/fallbacks.ts"].includes(`"${n}":`), n)
})

test("defaults.json holds resolved light and dark values", () => {
  const d = JSON.parse(out["defaults.json"])
  assert.equal(d.light["color-bg"], "#f8f9fb")
  assert.notEqual(d.dark["color-bg"], d.light["color-bg"])
  assert.equal(d.dark["space-8"], "8px")
})

test("the build is deterministic", () => {
  assert.deepEqual(build(src), out)
})
