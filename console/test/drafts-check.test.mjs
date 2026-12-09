// S57 (TICK-1444): the drafts bundle check turns red on what it bans, and passes on a clean release build.
// The fixtures are real Vite builds of a tiny app that mirrors src/main.tsx.
import assert from "node:assert/strict"
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import { build } from "vite"

import { check, MARKER } from "../scripts/check-no-drafts.mjs"

const DRAFT = `export const tag = () => { const s = document.createElement("span"); s.setAttribute("${MARKER}", ""); return s }`
const GUARDED = `if (import.meta.env.VITE_NAVA_DRAFTS) { const d = await import("./src/drafts/tag.js"); document.body.append(d.tag()) }`
const STATIC = `import { tag } from "./src/drafts/tag.js"\ndocument.body.append(tag())`

async function fixture(main, flag) {
  const root = mkdtempSync(join(tmpdir(), "drafts-check-"))
  mkdirSync(join(root, "src", "drafts"), { recursive: true })
  writeFileSync(join(root, "src", "drafts", "tag.js"), DRAFT)
  writeFileSync(join(root, "main.js"), main)
  writeFileSync(join(root, "index.html"), '<script type="module" src="/main.js"></script>')
  await build({
    root,
    configFile: false,
    logLevel: "silent",
    define: { "import.meta.env.VITE_NAVA_DRAFTS": flag ? '"1"' : "undefined" },
    build: {
      outDir: "out",
      rollupOptions: { output: { chunkFileNames: (c) => (c.moduleIds.some((m) => m.includes("/src/drafts/")) ? "assets/drafts/[name]-[hash].js" : "assets/[name]-[hash].js") } },
    },
  })
  return { root, out: join(root, "out") }
}

test("a release build that imports drafts statically fails the check", async () => {
  const { root, out } = await fixture(STATIC, false)
  try {
    const findings = check(out)
    assert.ok(findings.some((f) => f.includes(MARKER)), findings.join("\n"))
  } finally {
    rmSync(root, { recursive: true })
  }
})

test("a release build with the drafts import behind the flag passes the check", async () => {
  const { root, out } = await fixture(GUARDED, false)
  try {
    assert.deepEqual(check(out), [])
    assert.ok(check(out, true).length > 0, "the expect mode must fail where there are no drafts")
  } finally {
    rmSync(root, { recursive: true })
  }
})

test("the same app built with the flag has a drafts/ chunk: the check fails it as a release and passes it as a drafts build", async () => {
  const { root, out } = await fixture(GUARDED, true)
  try {
    const findings = check(out)
    assert.ok(findings.some((f) => f.includes("drafts/ chunk")), findings.join("\n"))
    assert.ok(findings.some((f) => f.includes(MARKER)))
    assert.deepEqual(check(out, true), [])
  } finally {
    rmSync(root, { recursive: true })
  }
})
