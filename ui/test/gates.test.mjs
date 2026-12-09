// Negative tests for CI-C2 and CI-C15: each gate must turn red on the thing it bans.
import assert from "node:assert/strict"
import { execFileSync, spawnSync } from "node:child_process"
import { cpSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import { fileURLToPath } from "node:url"
import { ESLint } from "eslint"
import stylelint from "stylelint"

const root = fileURLToPath(new URL("../..", import.meta.url))
const script = join(root, "scripts/ci/check-ui-pins.mjs")

function pinsAfter(mutate) {
  const dir = mkdtempSync(join(tmpdir(), "ui-pins-"))
  const workspaces = JSON.parse(readFileSync(join(root, "package.json"), "utf8")).workspaces
  for (const path of ["package.json", "package-lock.json", ...workspaces.map((w) => `${w}/package.json`)]) {
    mkdirSync(join(dir, path, ".."), { recursive: true })
    cpSync(join(root, path), join(dir, path))
  }
  const edit = (path, change) => {
    const json = JSON.parse(readFileSync(join(dir, path), "utf8"))
    change(json)
    writeFileSync(join(dir, path), JSON.stringify(json))
  }
  mutate(edit)
  return spawnSync(process.execPath, [script, dir], { encoding: "utf8" })
}

test("CI-C15 passes on the repository", () => {
  execFileSync(process.execPath, [script, root])
})

for (const [name, mutate, want] of [
  ["a bumped @ui-sdk/react in the lockfile", (edit) => edit("package-lock.json", (l) => (l.packages["node_modules/@ui-sdk/react"].version = "0.1.0-beta.25")), /@ui-sdk\/react is 0\.1\.0-beta\.25/],
  ["a caret pin on @ui-sdk/react", (edit) => edit("ui/package.json", (p) => (p.dependencies["@ui-sdk/react"] = "^0.1.0-beta.24")), /want exactly/],
  ["a caret pin on tailwindcss", (edit) => edit("ui/package.json", (p) => (p.devDependencies.tailwindcss = "^4.3.5")), /want an exact version/],
  ["@ui-sdk/web", (edit) => edit("package-lock.json", (l) => (l.packages["node_modules/@ui-sdk/web"] = { version: "0.1.0-beta.24" })), /@ui-sdk\/web/],
]) {
  test(`CI-C15 fails on ${name}`, () => {
    const result = pinsAfter(mutate)
    assert.equal(result.status, 1)
    assert.match(result.stderr, want)
  })
}

const eslint = new ESLint({ cwd: root, overrideConfigFile: join(root, "eslint.config.mjs") })
const ruleIds = async (filePath, code) => (await eslint.lintText(code, { filePath }))[0].messages.map((m) => m.ruleId)

for (const [filePath, code, want] of [
  ["console/src/x.ts", 'import "@ui-sdk/react/button"', "no-restricted-imports"],
  ["ui/src/x.ts", 'import "@ui-sdk/react/agent"', "no-restricted-imports"],
  ["ui/src/x.ts", 'import "@ui-sdk/core/observe"', "no-restricted-imports"],
  ["console/src/x.ts", 'import "axios"', "no-restricted-imports"],
  ["ui/src/x.ts", 'fetch("/api")', "no-restricted-globals"],
  ["console/src/x.ts", "new WebSocket('ws://x')", "no-restricted-globals"],
  ["console/src/x.ts", "new EventSource('/x'); new XMLHttpRequest()", "no-restricted-globals"],
  ["console/src/x.ts", 'window.fetch("/api")', "no-restricted-properties"],
]) {
  test(`CI-C2 rejects ${code} in ${filePath}`, async () => {
    assert.ok((await ruleIds(filePath, code)).includes(want))
  })
}

test("CI-C2 lets ui/ import @ui-sdk", async () => {
  assert.deepEqual(await ruleIds("ui/src/x.ts", 'import "@ui-sdk/react/button"'), [])
})

test("stylelint rejects #fff outside tokens.css", async () => {
  const lint = async (codeFilename) =>
    (await stylelint.lint({ code: "a { color: #fff; }\n", codeFilename: join(root, codeFilename), configFile: join(root, "stylelint.config.mjs") })).errored
  assert.equal(await lint("ui/src/x.css"), true)
})
