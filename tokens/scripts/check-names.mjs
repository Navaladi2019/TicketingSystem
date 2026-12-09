// "Names are the contract" (ADR-007-A2 A2-4): a removed or renamed token name needs a major version bump.
// Usage: node scripts/check-names.mjs <base-ref>   (compares dist/names.json and package.json against the ref)
import { execFileSync } from "node:child_process"
import { readFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"

export function checkNames({ before, after, beforeVersion, afterVersion }) {
  const removed = before.filter((n) => !after.includes(n))
  const major = (v) => Number(v.split(".")[0])
  return { removed, ok: removed.length === 0 || major(afterVersion) > major(beforeVersion) }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const root = join(dirname(fileURLToPath(import.meta.url)), "..")
  const ref = process.argv[2]
  if (!ref) throw new Error("usage: check-names.mjs <base-ref>")
  const show = (path) => {
    try {
      return execFileSync("git", ["show", `${ref}:${path}`], { cwd: root, encoding: "utf8", stdio: ["ignore", "pipe", "ignore"] })
    } catch {
      return null
    }
  }
  const beforeNames = show("tokens/dist/names.json")
  if (beforeNames === null) {
    console.log(`no tokens/dist/names.json at ${ref}: nothing to compare`)
  } else {
    const r = checkNames({
      before: JSON.parse(beforeNames),
      after: JSON.parse(readFileSync(join(root, "dist/names.json"), "utf8")),
      beforeVersion: JSON.parse(show("tokens/package.json")).version,
      afterVersion: JSON.parse(readFileSync(join(root, "package.json"), "utf8")).version,
    })
    if (!r.ok) {
      console.error(`token names removed or renamed without a major version bump: ${r.removed.join(", ")}`)
      process.exit(1)
    }
    console.log("token names ok")
  }
}
