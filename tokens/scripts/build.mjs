// One JSON in, every output out (spike S2): CSS properties, the Tailwind v4 theme, the widget fallbacks,
// the name list and the resolved defaults. `build(json)` is pure; the CLI writes the files.
import { mkdirSync, readFileSync, writeFileSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"

const COLOUR_SETS = { light: "color/light", dark: "color/dark" }

function leaves(node, path = []) {
  if (node && typeof node === "object" && "$value" in node) return [[path, node]]
  return Object.entries(node).flatMap(([k, v]) => leaves(v, [...path, k]))
}

const px = (v) => `${v}px`
const rem = (v) => `${Number(v) / 16}rem`

function cssValue(group, token) {
  const v = token.$value
  switch (group) {
    case "space":
    case "radius":
    case "line-height":
    case "border-width":
      return px(v)
    case "font-size":
      return rem(v)
    case "motion":
      return `${v}ms`
    case "font-family":
      return `${v.join(", ")}, system-ui, sans-serif`
    case "shadow":
      return v.map((s) => `${s.inset ? "inset " : ""}${s.offsetX}px ${s.offsetY}px ${s.blur}px ${s.spread}px ${s.color}`).join(", ")
    default:
      return String(v)
  }
}

function resolve(src, mode) {
  const out = {}
  const add = (tree) => {
    for (const [path, token] of leaves(tree)) out[path.join("-")] = cssValue(path[0], token)
  }
  add(src.core)
  add(src[COLOUR_SETS[mode]])
  return out
}

const decls = (values, indent = "  ") =>
  Object.entries(values)
    .map(([n, v]) => `${indent}--nava-${n}: ${v};`)
    .join("\n")

export function build(src) {
  const light = resolve(src, "light")
  const dark = resolve(src, "dark")
  const names = Object.keys(light).sort()
  if (JSON.stringify(Object.keys(dark).sort()) !== JSON.stringify(names)) throw new Error("light and dark token names differ")
  const sorted = (o) => Object.fromEntries(names.map((n) => [n, o[n]]))
  const darkColours = Object.fromEntries(names.filter((n) => n.startsWith("color-")).map((n) => [n, dark[n]]))
  const header = "/* Generated from src/nava.tokens.json by scripts/build.mjs. Do not edit. */\n"

  const tokensCss = `${header}:root {\n${decls(sorted(light))}\n}\n\n[data-nava-theme="dark"] {\n${decls(darkColours)}\n}\n`

  const theme = []
  for (const n of names) {
    const v = `var(--nava-${n})`
    if (n.startsWith("color-")) theme.push(`  --color-nava-${n.slice(6)}: ${v};`)
    else if (n.startsWith("radius-")) theme.push(`  --radius-${n.slice(7)}: ${v};`)
    else if (n.startsWith("font-size-")) theme.push(`  --text-${n.slice(10)}: ${v};`)
    else if (n.startsWith("line-height-")) theme.push(`  --leading-${n.slice(12)}: ${v};`)
    else if (n.startsWith("shadow-")) theme.push(`  --shadow-${n.slice(7)}: ${v};`)
    else if (n === "font-family-sans") theme.push(`  --font-sans: ${v};`)
  }
  const tailwindCss = `${header}@theme inline {\n  --color-*: initial;\n${theme.join("\n")}\n}\n`

  const union = names.map((n) => `  | "${n}"`).join("\n")
  const entries = names.map((n) => `  "${n}": ${JSON.stringify(light[n])},`).join("\n")
  const fallbacksTs = `// Generated from src/nava.tokens.json by scripts/build.mjs. Do not edit.\nexport type TokenName =\n${union}\n\nexport const fallback: Record<TokenName, string> = {\n${entries}\n}\n`

  return {
    "dist/tokens.css": tokensCss,
    "dist/tailwind.css": tailwindCss,
    "dist/fallbacks.ts": fallbacksTs,
    "dist/names.json": `${JSON.stringify(names, null, 2)}\n`,
    "defaults.json": `${JSON.stringify({ light: sorted(light), dark: sorted(dark) }, null, 2)}\n`,
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const root = join(dirname(fileURLToPath(import.meta.url)), "..")
  const src = JSON.parse(readFileSync(join(root, "src/nava.tokens.json"), "utf8"))
  for (const [file, text] of Object.entries(build(src))) {
    mkdirSync(dirname(join(root, file)), { recursive: true })
    writeFileSync(join(root, file), text)
  }
}
