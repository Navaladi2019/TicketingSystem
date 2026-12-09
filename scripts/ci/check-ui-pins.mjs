// CI-C15 (ADR-013 D1): the UI SDK stays on one exact beta and the shadcn/Tailwind toolchain is
// pinned exactly. Usage: node scripts/ci/check-ui-pins.mjs [repo root]
import { readFileSync } from "node:fs"
import { join } from "node:path"

const UI_SDK = "0.1.0-beta.24"
const EXACT_PINS = ["cn", "clsx", "class-variance-authority", "lucide-react", "tailwindcss", "@tailwindcss/vite", "tw-animate-css"]
const EXACT = /^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$/
const FIELDS = ["dependencies", "devDependencies", "peerDependencies", "optionalDependencies"]

const root = process.argv[2] ?? "."
const read = (path) => JSON.parse(readFileSync(join(root, path), "utf8"))
const problems = []

for (const [path, entry] of Object.entries(read("package-lock.json").packages)) {
  // An npm: alias installs under another path and records the real package in entry.name.
  const name = entry.name ?? path.split("node_modules/").pop()
  if (!path.includes("node_modules/") || !name.startsWith("@ui-sdk/")) continue
  if (name === "@ui-sdk/web") problems.push("package-lock.json: @ui-sdk/web is not used in M1")
  else if (entry.version !== UI_SDK) problems.push(`package-lock.json: ${name} is ${entry.version}, want ${UI_SDK}`)
}

for (const dir of [".", ...read("package.json").workspaces]) {
  const manifest = read(join(dir, "package.json"))
  for (const field of FIELDS) {
    for (const [name, spec] of Object.entries(manifest[field] ?? {})) {
      const where = `${dir}/package.json: ${field}.${name} "${spec}"`
      if (name === "@ui-sdk/web") problems.push(`${where}: @ui-sdk/web is not used in M1`)
      else if (name.startsWith("@ui-sdk/") && spec !== UI_SDK) problems.push(`${where}: want exactly ${UI_SDK}`)
      else if (EXACT_PINS.includes(name) && !EXACT.test(spec)) problems.push(`${where}: want an exact version`)
      if (name === "shadcn") problems.push(`${where}: the shadcn CLI runs with npx only, never as a dependency`)
    }
  }
}

for (const problem of problems) console.error(`check-ui-pins: ${problem}`)
if (problems.length) process.exit(1)
console.log("check-ui-pins: ok")
