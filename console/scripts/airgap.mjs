#!/usr/bin/env node
// CI-C10 (ADR-013 D4, PLAN-014 P14-06): the air-gap guard. The built console and widget bundles may
// load nothing from another host and may not evaluate strings as code:
//   - no http(s):// or protocol-relative // URL in a CSS url(), a CSS @import, a dynamic import(), or a
//     src attribute or property (src="...", src: "...", .src = "..."), except the configured issuer;
//   - no eval(...) and no new Function(...).
// A plain string such as the SVG namespace "http://www.w3.org/2000/svg" is not a load and is allowed.
//
// Usage: node console/scripts/airgap.mjs [--allow <origin>]... <dir>...
// Exit 0 when clean, 1 with one line per finding, 2 on bad usage.
import { readdirSync, readFileSync, statSync } from "node:fs"
import { extname, join, relative } from "node:path"
import { fileURLToPath } from "node:url"

const SCANNED = new Set([".js", ".mjs", ".cjs", ".css", ".html"])
const EXTERNAL = String.raw`(?:https?:)?\/\/[^\s"'\x60)]+`
const RULES = [
  ["CSS url() loads from another host", new RegExp(String.raw`url\(\s*["']?(${EXTERNAL})`, "gi")],
  ["CSS @import loads from another host", new RegExp(String.raw`@import\s+(?:url\(\s*)?["']?(${EXTERNAL})`, "gi")],
  ["dynamic import() from another host", new RegExp(String.raw`\bimport\(\s*["'\x60](${EXTERNAL})`, "g")],
  ["src from another host", new RegExp(String.raw`\bsrc\s*[=:]\s*["'\x60](${EXTERNAL})`, "gi")],
]
const CODE_RULES = [
  ["eval()", /(?<![\w$.])eval\s*\(/g],
  ["new Function()", /\bnew\s+Function\s*\(/g],
]

const walk = (dir) => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))

/** Every finding in `dirs`, one "file:line: rule: match" string each. */
export function scan(dirs, allow = []) {
  const findings = []
  for (const dir of dirs) {
    for (const file of walk(dir).filter((f) => SCANNED.has(extname(f)))) {
      const text = readFileSync(file, "utf8")
      const at = (i) => text.slice(0, i).split("\n").length
      const name = relative(process.cwd(), file).replaceAll("\\", "/")
      const seen = new Set() // `@import url(...)` matches two rules; report the load once
      for (const [rule, re] of RULES) {
        for (const m of text.matchAll(re)) {
          const url = m[1]
          if (allow.some((a) => url === a || url.startsWith(a.endsWith("/") ? a : `${a}/`))) continue
          const where = `${at(m.index)}:${url}`
          if (seen.has(where)) continue
          seen.add(where)
          findings.push(`${name}:${at(m.index)}: ${rule}: ${url}`)
        }
      }
      if (extname(file) !== ".css") for (const [rule, re] of CODE_RULES) for (const m of text.matchAll(re)) findings.push(`${name}:${at(m.index)}: ${rule}: ${text.slice(m.index, m.index + 40).replace(/\s+/g, " ")}`)
    }
  }
  return findings
}

function main(argv) {
  const allow = []
  const dirs = []
  for (let i = 0; i < argv.length; i++) {
    if (argv[i] === "--allow") allow.push(argv[++i] ?? "")
    else dirs.push(argv[i])
  }
  if (dirs.length === 0 || allow.includes("")) {
    console.error("usage: airgap.mjs [--allow <origin>]... <dir>...")
    return 2
  }
  for (const d of dirs) {
    if (!statSync(d, { throwIfNoEntry: false })?.isDirectory()) {
      console.error(`airgap: ${d}: no such directory (build it first)`)
      return 2
    }
  }
  const findings = scan(dirs, allow)
  for (const f of findings) console.error(`airgap: ${f}`)
  if (findings.length > 0) {
    console.error(`airgap: ${findings.length} finding(s): the bundle must load nothing from another host and evaluate no strings (CI-C10, ADR-013 D4)`)
    return 1
  }
  console.log(`airgap: ${dirs.join(", ")}: clean`)
  return 0
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) process.exitCode = main(process.argv.slice(2))
