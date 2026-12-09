// CI-C3 at the source: the only code allowed to touch Web Storage, cookies or IndexedDB.
import { readdirSync, readFileSync } from "node:fs"
import { join, relative } from "node:path"
import { fileURLToPath } from "node:url"
import { describe, expect, it } from "vitest"

const src = fileURLToPath(new URL("../../src", import.meta.url))
const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))

const BANNED = /\b(localStorage|sessionStorage|indexedDB|openDatabase|caches\.open)\b|document\.cookie|cookieStore/
// The PKCE record (auth/session.ts) and the reload guard (main.tsx passes sessionStorage to reload-guard.ts).
const ALLOWED = new Set(["auth/session.ts", "main.tsx"])

describe("storage", () => {
  it("is touched only by the PKCE record and the reload guard", () => {
    const offenders = walk(src)
      .filter((f) => /\.(ts|tsx)$/.test(f))
      .map((f) => relative(src, f).replaceAll("\\", "/"))
      .filter((f) => !ALLOWED.has(f))
      .filter((f) => BANNED.test(readFileSync(join(src, f), "utf8")))
    expect(offenders).toEqual([])
  })

  it("never passes a token to a storage call in the files that may use storage", () => {
    for (const f of ALLOWED) {
      const code = readFileSync(join(src, f), "utf8")
      for (const [, call] of code.matchAll(/(?:sessionStorage|localStorage)\.setItem\(([^)]*)\)/g)) {
        expect(call, `${f}: ${call}`).not.toMatch(/token|access|refresh|\.id\b/i)
      }
    }
  })
})
