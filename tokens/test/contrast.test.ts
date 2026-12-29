import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { checkContrast, contrastPairs, contrastRatio } from "../src/contrast.ts"

const defaults = JSON.parse(readFileSync(new URL("../defaults.json", import.meta.url), "utf8"))

test("the defaults pass every contrast pair in both modes", () => {
  assert.deepEqual(checkContrast(defaults.light), [])
  assert.deepEqual(checkContrast(defaults.dark), [])
})

test("contrastPairs holds both groups of ADR-007-A2 § Theme", () => {
  assert.equal(contrastPairs.filter((p) => p.required === 4.5).length, 11)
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

test("button text must stay readable on hover (ADR-007-E2)", () => {
  const yellow = { ...defaults.light, accent: "#ffd400", "on-accent": "#000000" }
  assert.deepEqual(checkContrast(yellow), [{ pair: "on-accent/accent-hover", ratio: 2.38, required: 4.5 }])
  assert.deepEqual(checkContrast({ ...yellow, "accent-hover": "#e6bf00" }), [])
})

test("the light notice colours are the design system's", () => {
  const names = ["color-warning", "color-warning-subtle", "color-warning-border", "color-danger", "color-danger-subtle"]
  assert.deepEqual(names.map((n) => defaults.light[n]), ["#8a5a00", "#fff5dc", "#f0d9a0", "#b42318", "#fdecea"])
})

test("notice text and the solid red button's text stay readable in both modes (TICK-1903)", () => {
  for (const mode of [defaults.light, defaults.dark]) {
    for (const [fg, bg] of [["warning", "warning-subtle"], ["danger", "danger-subtle"], ["text-inv", "danger"], ["text-inv", "danger-hover"]]) {
      const ratio = contrastRatio(mode[`color-${fg}`], mode[`color-${bg}`])
      assert.ok(ratio >= 4.5, `${fg}/${bg}: ${ratio}`)
    }
  }
})
