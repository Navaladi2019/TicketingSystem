// Negative tests for the console's lint gates (TICK-1377): each must turn red on what it bans.
import assert from "node:assert/strict"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import { ESLint } from "eslint"

const root = fileURLToPath(new URL("../..", import.meta.url))
const eslint = new ESLint({ cwd: root, overrideConfigFile: join(root, "eslint.config.mjs") })
const rules = async (filePath, code) => (await eslint.lintText(code, { filePath }))[0].messages.map((m) => m.ruleId)

for (const [name, filePath, code] of [
  ["literal JSX text", "console/src/x.tsx", "export const a = <p>Hello there</p>"],
  ["a literal in a JSX expression", "console/src/x.tsx", 'export const a = <p>{"Hello"}</p>'],
  ["a literal aria-label", "console/src/x.tsx", 'export const a = <button aria-label="Close" />'],
  ["a literal title", "console/src/x.tsx", 'export const a = <button title="Close" />'],
  ["a literal placeholder", "console/src/x.tsx", 'export const a = <input placeholder="Search" />'],
  ["literal text inside @nava/ui", "ui/src/x.tsx", "export const a = <span>Toggle sidebar</span>"],
]) {
  test(`lint fails on ${name}`, async () => {
    assert.ok((await rules(filePath, code)).includes("no-restricted-syntax"))
  })
}

test("lint accepts catalog strings, class names and non-text attributes", async () => {
  const code = 'export const a = (t) => <button className="px-2" aria-label={t("x")} type="button">{t("y")}</button>'
  assert.deepEqual(await rules("console/src/x.tsx", code), [])
})

for (const [name, code] of [
  ["fetch", 'fetch("/api")'],
  ["window.fetch", 'window.fetch("/api")'],
  ["XMLHttpRequest", "new XMLHttpRequest()"],
  ["WebSocket", "new WebSocket('ws://x')"],
  ["navigator.sendBeacon", "navigator.sendBeacon('/x')"],
]) {
  test(`lint fails on ${name} outside the OIDC module`, async () => {
    assert.ok((await rules("console/src/api/x.ts", code)).some((r) => r?.startsWith("no-restricted-")))
  })
}

test("lint lets the OIDC module call fetch", async () => {
  assert.deepEqual(await rules("console/src/auth/oidc.ts", 'export const a = () => fetch("/console/config.json")'), [])
})

test("lint bans everything but bare fetch even in the OIDC module", async () => {
  for (const code of ['window.fetch("/x")', "new XMLHttpRequest()", "new WebSocket('ws://x')", "navigator.sendBeacon('/x')"]) {
    assert.ok((await rules("console/src/auth/oidc.ts", code)).some((r) => r?.startsWith("no-restricted-")), code)
  }
})

test("lint still bans fetch in the session module next to the OIDC module", async () => {
  assert.ok((await rules("console/src/auth/session.ts", 'fetch("/x")')).includes("no-restricted-globals"))
})

// P14-01 carry-over: the console uses the Design System names from tokens/dist/tokens.css only.
test("console CSS and code use only --nava-* names that tokens/dist/tokens.css defines", () => {
  const defined = new Set([...readFileSync(join(root, "tokens/dist/tokens.css"), "utf8").matchAll(/(--nava-[a-z0-9-]+)\s*:/g)].map((m) => m[1]))
  const walk = (dir) =>
    readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))
  const unknown = []
  for (const file of walk(join(root, "console/src")).filter((f) => /\.(css|tsx?)$/.test(f))) {
    for (const [, name] of readFileSync(file, "utf8").matchAll(/(--nava-[a-z0-9-]+)/g)) if (!defined.has(name)) unknown.push(`${file}: ${name}`)
  }
  assert.deepEqual(unknown, [])
})

test("the Inter licence ships next to the font files", () => {
  const files = readdirSync(join(root, "console/src/assets/fonts"))
  assert.ok(files.includes("OFL-1.1.txt"))
  assert.ok(files.some((f) => f.endsWith(".woff2")))
})
