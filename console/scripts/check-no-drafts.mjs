#!/usr/bin/env node
// S57 (TICK-1443, TICK-1444): the drafts exist only in the drafts build. A release build of the console
// must carry no trace of them, because they hold mock data and fake AI output.
//   node console/scripts/check-no-drafts.mjs <dist>             the release build: fail on a drafts/ chunk or the data-nava-draft marker
//   node console/scripts/check-no-drafts.mjs --expect <dist>    the drafts build: fail when either is missing (proves the check can see them)
// Exit 0 when the check holds, 1 with one line per finding, 2 on bad usage.
import { readdirSync, readFileSync } from "node:fs"
import { extname, join, relative, sep } from "node:path"
import { fileURLToPath } from "node:url"

export const MARKER = "data-nava-draft"
const TEXT = new Set([".js", ".mjs", ".cjs", ".css", ".html", ".json", ".map"])
const walk = (dir) => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))

/** What a build under `dir` holds of the drafts: chunk files under a drafts/ folder, and files that carry the marker. */
export function inspect(dir) {
  const files = walk(dir)
  const chunks = files.map((f) => relative(dir, f).split(sep).join("/")).filter((f) => /(^|\/)drafts\//.test(f))
  const marked = files.filter((f) => TEXT.has(extname(f)) && readFileSync(f, "utf8").includes(MARKER)).map((f) => relative(dir, f).split(sep).join("/"))
  return { chunks, marked }
}

/** Findings for a release build (`expect` false) or a drafts build (`expect` true). */
export function check(dir, expect = false) {
  const { chunks, marked } = inspect(dir)
  if (expect) return [...(chunks.length ? [] : ["no drafts/ chunk in the drafts build: the check cannot see drafts"]), ...(marked.length ? [] : [`no ${MARKER} marker in the drafts build: the check cannot see drafts`])]
  return [...chunks.map((c) => `${c}: a drafts/ chunk in a release build`), ...marked.map((f) => `${f}: carries ${MARKER} in a release build`)]
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const args = process.argv.slice(2)
  const expect = args[0] === "--expect"
  const dir = expect ? args[1] : args[0]
  if (!dir || args.length !== (expect ? 2 : 1)) {
    console.error("usage: check-no-drafts.mjs [--expect] <dist>")
    process.exit(2)
  }
  const findings = check(dir, expect)
  for (const f of findings) console.error(f)
  if (findings.length) process.exit(1)
  console.log(expect ? "drafts build: drafts chunk and marker present" : "release build: no trace of drafts")
}
