import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { checkContrast, contrastPairs } from "../src/contrast.ts"

const defaults = JSON.parse(readFileSync(new URL("../defaults.json", import.meta.url), "utf8"))

test("the defaults pass every contrast pair in both modes", () => {
  assert.deepEqual(checkContrast(defaults.light), [])
  assert.deepEqual(checkContrast(defaults.dark), [])
})

test("contrastPairs holds both groups of ADR-007-A2 § Theme", () => {
  assert.equal(contrastPairs.filter((p) => p.required === 4.5).length, 10)
  assert.deepEqual(
    contrastPairs.filter((p) => p.required === 3).map((p) => `${p.fg}/${p.bg}`),
    ["focus/surface", "focus/bg", "border-strong/surface", "border-strong/bg"],
  )
})

test("a known failing pair is returned with its ratio", () => {
  const failing = checkContrast({ ...defaults.light, "text-2": "#cccccc" })
  const hit = failing.find((f) => f.pair === "text-2/surface")
  assert.ok(hit)
  assert.equal(hit.ratio, 1.61)
})

test("the WCAG ratio of white on white is 1", () => {
  const failing = checkContrast({ ...defaults.light, "on-accent": "#ffffff", accent: "#ffffff" })
  assert.equal(failing.find((f) => f.pair === "on-accent/accent")?.ratio, 1)
})
