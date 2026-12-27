// The built page, sent as nava-portal sends it: its content policy is read from the Go source, so the two can't drift.
import { readFileSync } from "node:fs"
import type { ServerResponse } from "node:http"
import { extname, join } from "node:path"
import { fileURLToPath } from "node:url"

const DIST = fileURLToPath(new URL("../dist/", import.meta.url))
const source = readFileSync(new URL("../../internal/portalbundle/portalbundle.go", import.meta.url), "utf8")
const CSP = [...source.slice(source.indexOf("const CSP = "), source.indexOf("//go:embed")).matchAll(/"([^"]*)"/g)].map((m) => m[1]).join("")
const TYPES: Record<string, string> = { ".html": "text/html; charset=utf-8", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2" }

/** A file of the build under /portal/, or the page itself for any other path there. */
export function sendPage(res: ServerResponse, path: string) {
  const rest = path.slice("/portal/".length)
  const name = extname(rest) ? rest : "index.html"
  res.writeHead(200, { "Content-Type": TYPES[extname(name)] ?? "application/octet-stream", "Content-Security-Policy": CSP })
  res.end(readFileSync(join(DIST, name)))
}
